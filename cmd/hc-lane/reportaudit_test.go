package main

// ht-group-lead-hardening C-2 — 감사 레인(audit-*)의 report 판정은 보고서 맨 끝 hc-findings 목록이 판정 수와 맞을 때만 사건을 쓴다.
// 결함 장부가 사람 글 머리를 짐작해 읽던 것(목록이 없거나 수가 달라 못 읽음·잘못 셈)을 적는 자리에서 막는다

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const tick3 = "```"

func auditReportBody(lines ...string) string {
	return "# 감사 a1\n\n판정: 본문\n\n" + tick3 + "hc-findings\n" + strings.Join(lines, "") + tick3 + "\n"
}

// 레인 이름과 판정 글의 차수 ID가 다르면(손으로 띄운 감사·읽기 사본 시험) 관문은 원격에 올라갈 그 보고 audit-<ID>.md를 본다 —
// 레인 이름의 다른 파일을 보고 맞는 보고서의 판정을 거절하던 것(전체 검증 TestHcLane/readcopy 14)
func TestAuditGateUsesMsgID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HC_AUDIT_REPORT", "")
	dir := filepath.Join(home, ".local/share/hc-fill/reports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "audit-r.md"), []byte("보고\n"), 0o644); err != nil { // 레인 이름 쪽: 목록 없음
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "audit-a1b2.md"), []byte(auditReportBody()), 0o644); err != nil {
		t.Fatal(err)
	}
	var e bytes.Buffer
	if rc := auditGate("판정", "audit-r", "감사 완료 a1b2 높음 0·중간 0·낮음 0", &e); rc != 0 {
		t.Errorf("글의 ID 보고서(빈 목록)가 맞는데 거절: rc %d %q", rc, e.String())
	}
	e.Reset()
	if rc := auditGate("판정", "audit-r", "감사 완료 a1b2 높음 0·중간 1·낮음 0", &e); rc != 2 || !strings.Contains(e.String(), "audit-a1b2.md") {
		t.Errorf("글의 ID 보고서와 수가 다른데: rc %d %q", rc, e.String())
	}
}

// 감사 atprtzs L10: 실제 감사 틀 꼴 「감사 완료 <40자 sha> 높음 n·…」이나 글의 ID 보고 파일이 없으면 레인 이름 보고서(audit-<레인 접미>.md)를 본다
func TestAuditGateFallsBackToLane(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HC_AUDIT_REPORT", "")
	dir := filepath.Join(home, ".local/share/hc-fill/reports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "audit-r.md"), []byte("보고 — 목록 없음\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha := "16a704d8" + strings.Repeat("0", 32) // 40자 sha 꼴(비밀 꼴 검사에 걸리지 않게 실행 중에 만든다)
	for _, m := range []string{"감사 완료 " + sha + " 높음 0·중간 0·낮음 1", "감사 완료 nofile1 높음 0·중간 0·낮음 1"} {
		var e bytes.Buffer
		if rc := auditGate("판정", "audit-r", m, &e); rc != 2 || !strings.Contains(e.String(), "audit-r.md") || !strings.Contains(e.String(), "울타리 없음") {
			t.Errorf("%q: 레인 이름 보고서로 되돌아가 거절해야 — rc %d %q", m, rc, e.String())
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "audit-r.md"), []byte(auditReportBody("낮음\t-\t제목\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	var e bytes.Buffer
	if rc := auditGate("판정", "audit-r", "감사 완료 "+sha+" 높음 0·중간 0·낮음 1", &e); rc != 0 {
		t.Errorf("레인 이름 보고서가 맞음: rc %d %q", rc, e.String())
	}
}

func TestAuditGate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HC_AUDIT_REPORT", "")
	const lane, aid = "audit-atp1abc-x1y2z3", "atp1abc-x1y2z3"
	rp := filepath.Join(home, ".local/share/hc-fill/reports", lane+".md")
	if err := os.MkdirAll(filepath.Dir(rp), 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(s string) {
		t.Helper()
		if err := os.WriteFile(rp, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	msg := func(h, m, l string) string {
		return "감사 완료 " + aid + " 높음 " + h + "·중간 " + m + "·낮음 " + l
	}
	gate := func(st, ln, m string) (int, string) {
		var e bytes.Buffer
		return auditGate(st, ln, m, &e), e.String()
	}
	one := []string{"중간\tcmd/x/y.go:120\t제목 하나\n", "낮음\t-\t제목 둘\n"}

	// ① 목록이 판정과 맞음 → 통과
	put(auditReportBody(one...))
	if rc, e := gate("판정", lane, msg("0", "1", "1")); rc != 0 || e != "" {
		t.Errorf("맞는 목록: rc %d %q", rc, e)
	}
	// ② 울타리 없음 → 거절, 기대·실제를 적는다
	put("# 감사 a1\n\n### 중간 1 — 제목\n")
	if rc, e := gate("판정", lane, msg("0", "1", "1")); rc != 2 || !strings.Contains(e, "기대: 높음 0·중간 1·낮음 1 / 실제 hc-findings: 울타리 없음") {
		t.Errorf("울타리 없음: rc %d %q", rc, e)
	}
	// ③ 수가 다름 → 거절
	put(auditReportBody(one...))
	if rc, e := gate("판정", lane, msg("0", "2", "1")); rc != 2 || !strings.Contains(e, "기대: 높음 0·중간 2·낮음 1 / 실제 hc-findings: 높음 0·중간 1·낮음 1(2줄)") {
		t.Errorf("수가 다름: rc %d %q", rc, e)
	}
	// 탭 3칸이 아닌 줄 → 거절(몇째 줄인지)
	put(auditReportBody("중간 cmd/x/y.go:120 제목 하나\n"))
	if rc, e := gate("판정", lane, msg("0", "1", "0")); rc != 2 || !strings.Contains(e, "1번째 줄이 탭 3칸 꼴") {
		t.Errorf("꼴이 깨진 줄: rc %d %q", rc, e)
	}
	// ④ 빈 울타리 + 0·0·0 → 통과
	put(auditReportBody())
	if rc, e := gate("판정", lane, msg("0", "0", "0")); rc != 0 {
		t.Errorf("빈 울타리 0·0·0: rc %d %q", rc, e)
	}
	// ⑤ 감사 레인이 아닌 판정·판정 수 없는 글·판정 아닌 상태는 보지 않는다
	put("목록 없음\n")
	for _, c := range [][3]string{{"판정", "lr", msg("0", "1", "1")}, {"판정", lane, "감사 진행 중"}, {"중간", lane, msg("0", "1", "1")}} {
		if rc, e := gate(c[0], c[1], c[2]); rc != 0 {
			t.Errorf("검사 밖 %q: rc %d %q", c, rc, e)
		}
	}
	// 보고서가 없으면 지금 동작(통과), HC_AUDIT_REPORT를 적었는데 없으면 거절
	if err := os.Remove(rp); err != nil {
		t.Fatal(err)
	}
	if rc, e := gate("판정", lane, msg("0", "1", "1")); rc != 0 {
		t.Errorf("보고서 없음: rc %d %q", rc, e)
	}
	t.Setenv("HC_AUDIT_REPORT", filepath.Join(home, "없는.md"))
	if rc, e := gate("판정", lane, msg("0", "1", "1")); rc != 2 || !strings.Contains(e, "없는.md") {
		t.Errorf("적은 보고서 없음: rc %d %q", rc, e)
	}
	// HC_AUDIT_REPORT가 앞선다
	other := filepath.Join(home, "other.md")
	if err := os.WriteFile(other, []byte(auditReportBody(one...)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HC_AUDIT_REPORT", other)
	if rc, e := gate("판정", lane, msg("0", "1", "1")); rc != 0 {
		t.Errorf("HC_AUDIT_REPORT 보고서: rc %d %q", rc, e)
	}
}

// 실행 파일로: 거절이면 종료 2이고 사건을 쓰지 않는다, 고친 뒤 같은 줄은 한 줄
func TestReportAuditGateBinary(t *testing.T) {
	d := t.TempDir()
	bin := buildLane(t, d)
	st := d + "/st"
	const lane = "audit-atp1abc-x1y2z3"
	rp := filepath.Join(d, ".local/share/hc-fill/reports", lane+".md")
	if err := os.MkdirAll(filepath.Dir(rp), 0o755); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "HOME="+d, "XDG_STATE_HOME="+st, "HC_TERMINAL_ID=", "HC_LANE="+lane, "HC_LANE_MACHINE=m",
		"HC_LANE_JOB=", "HC_LANE_OWNER=", "HC_AUDIT_REPORT=", "HC_FILL_DATA="+d+"/fill")
	run := func() (int, string) {
		c := exec.Command(bin, "report", "판정", "-", "감사 완료 atp1abc-x1y2z3 높음 0·중간 0·낮음 1")
		c.Dir, c.Env = d, env
		var e strings.Builder
		c.Stderr = &e
		err := c.Run()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), e.String()
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0, e.String()
	}
	nlines := func() int {
		b, _ := os.ReadFile(st + "/hc-lane/events.tsv")
		return strings.Count(string(b), "\n")
	}
	if err := os.WriteFile(rp, []byte(auditReportBody()), 0o644); err != nil {
		t.Fatal(err)
	}
	if rc, e := run(); rc != 2 || nlines() != 0 || !strings.Contains(e, "실제 hc-findings: 높음 0·중간 0·낮음 0(0줄)") {
		t.Fatalf("빈 목록 + 낮음 1: rc %d 사건 %d %q — 종료 2·사건 없음이어야", rc, nlines(), e)
	}
	if err := os.WriteFile(rp, []byte(auditReportBody("낮음\t-\t제목\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if rc, e := run(); rc != 0 || nlines() != 1 {
		t.Fatalf("고친 뒤: rc %d 사건 %d %q", rc, nlines(), e)
	}
}
