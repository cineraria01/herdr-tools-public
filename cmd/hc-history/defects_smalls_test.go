package main

// ht-defect-smalls — 결함 장부 첫 실물(2026-12-03 「열림 13」)에서 본 잘못 셋의 합격 기준:
// 실물 후보 파일 머리 「#cand v1 <회차 epoch>」·12칸 줄을 읽는다(결함 e67e2409), 번호 목록 꼴 감사 보고서를 읽고 판정 수와 견준다
// (결함 a5a8c34d), 손잡이 defect_projects 밖 프로젝트의 감사 지적·흔들림은 장부에 안 들고 이미 든 줄은 「범위 밖」으로 닫힌다

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// candLine12: 실물 후보 줄 12칸 — 키 · 서명 · 규칙 · 레인 최대 횟수 · 레인 수 · 위험 · 상태 · 처음 · 마지막 · 도구 · 기계 · 견본
func candLine12(key, sig, last string) string {
	return strings.Join([]string{key, sig, "R2", "3", "1", "-", "-", last, last, "herdr-balance", "m1", "견본 " + sig}, "\t") + "\n"
}

// 실물 머리 줄 「#cand v1 1796260554」 + 12칸 줄 — 견본은 맨 끝 칸만, 도구·기계 칸은 증거에. 회차가 2시간 넘게 묵으면 「묵음」 한 뿌리가 더 든다
func TestSelfcheckCandRoundHead(t *testing.T) {
	const round = int64(1796260554)
	body := "#cand v1 " + strconv.FormatInt(round, 10) + "\n" + candLine12("06e0ee", scSig, "2026-12-01T04:00:00Z")
	ss := selfcheckSightings("loop", body, round+600)
	if len(ss) != 1 {
		t.Fatalf("한 봄(못 읽음 아님): %+v", ss)
	}
	s := ss[0]
	if s.sig != scSig || s.tool != "herdr-balance" || s.at != unix("2026-12-01T04:00:00Z") {
		t.Errorf("봄: %+v", s)
	}
	if !strings.HasSuffix(s.evidence, "견본: 견본 "+scSig) || !strings.Contains(s.evidence, "도구 herdr-balance · 기계 m1") {
		t.Errorf("증거(견본은 끝 칸만, 도구·기계 칸): %q", s.evidence)
	}
	// 묵은 회차: 줄은 그대로 읽고 「묵음」 한 뿌리 — 같은 회차는 다시 읽어도 같은 봄, 회차가 바뀌면 새 봄
	stale := selfcheckSightings("loop", body, round+3*3600)
	if len(stale) != 2 || stale[1].sig != "(cand.tsv 묵음)" || stale[1].at != round+3*3600 || !strings.Contains(stale[1].title, "묵음") {
		t.Fatalf("묵음 한 뿌리: %+v", stale)
	}
	if again := selfcheckSightings("loop", body, round+4*3600); again[1].obs != stale[1].obs {
		t.Errorf("같은 회차는 같은 봄: %q %q", again[1].obs, stale[1].obs)
	}
	if fresh := selfcheckSightings("loop", strings.Replace(body, "1796260554", "1796261554", 1), round+5*3600); fresh[1].obs == stale[1].obs {
		t.Errorf("다른 회차는 다른 봄")
	}
	// 머리 꼴이 아닌 것은 못 읽음 — 회차 자리가 수가 아님·판이 다름
	for name, head := range map[string]string{"회차가 수 아님": "#cand v1 abc", "판 다름": "#cand v2 1796260554", "붙어 씀": "#cand v11796260554"} {
		if ss := selfcheckSightings("loop", head+"\n"+candLine12("06e0ee", scSig, "1700000000"), round); len(ss) != 1 || ss[0].sig != "(cand.tsv 못 읽음)" {
			t.Errorf("%s: %+v", name, ss)
		}
	}
	// 10칸(옛 꼴 — 도구·기계 칸 없음)은 줄 꼴 못 읽음
	ten := strings.Join([]string{"06e0ee", scSig, "R2", "3", "1", "-", "-", "1700000000", "1700000000", "견본"}, "\t") + "\n"
	if ss := selfcheckSightings("loop", "#cand v1 1796260554\n"+ten, round); len(ss) != 1 || ss[0].sig != "(cand.tsv 못 읽음)" || !strings.Contains(ss[0].title, "줄 꼴") {
		t.Errorf("10칸: %+v", ss)
	}
}

// audNum: 실물 감사 보고서 atpfwji(ego-login-check 1차)의 꼴 — 「## 지적」 아래 번호 목록 「1. **낮음** · `파일:줄` · 글」
const audNum = "# 감사 atpfwji-5utq36 — ego-login-check (1차)\n\n판정: **높음 0 · 중간 0 · 낮음 3**\n\n## 돌린 것\n" +
	"1. **낮음** · 돌린 것 절의 번호 목록은 지적이 아니다\n2. go test 통과\n\n## 지적\n\n" +
	"1. **낮음** · `cmd/ego-login-check/main.go:41` · 로그인 확인이 끝난 뒤 임시 폴더가 남는다\n" +
	"2. **낮음** · `docs/ego/login.md:12` · 문서의 종료 코드 표가 옛 판\n" +
	"3. **낮음** · 자체 점검에 운영 장면 「두 번」이 없다\n\n## 확인한 것\n1. 시험 통과\n"

func TestParseAuditNumberedList(t *testing.T) {
	fs, ok := parseAudit(audNum)
	if !ok {
		t.Fatal("번호 목록 꼴을 읽어야")
	}
	var got []string
	for _, f := range fs {
		got = append(got, f.sev+"|"+f.title+"|"+f.file+"|"+map[bool]string{true: "고침", false: "남음"}[f.fixed])
	}
	want := []string{
		"낮음|로그인 확인이 끝난 뒤 임시 폴더가 남는다|cmd/ego-login-check/main.go|남음",
		"낮음|문서의 종료 코드 표가 옛 판|docs/ego/login.md|남음",
		"낮음|자체 점검에 운영 장면 「두 번」이 없다||남음",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("지적:\n%s\n바람:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// 읽은 수가 판정 수와 다르면 못 읽음(목록 일부만 읽혔다)
	if _, ok := parseAudit(strings.Replace(audNum, "낮음 3**", "낮음 4**", 1)); ok {
		t.Error("판정 낮음 4인데 셋만 읽으면 못 읽음")
	}
	if _, ok := parseAudit(strings.Replace(audNum, "판정: **높음 0 · 중간 0 · 낮음 3**", "", 1)); ok {
		t.Error("번호 목록 꼴은 판정 줄과 견줄 수 없으면 못 읽음")
	}
	// 앞 차수를 되짚는 절의 번호 목록은 고쳐진 것이고 판정 수에 세지 않는다
	prev := strings.Replace(audNum, "## 확인한 것", "## 앞 지적의 고침\n1. **중간** · `a.go:1` · 옛 것\n\n## 확인한 것", 1)
	if fs, ok := parseAudit(prev); !ok || len(fs) != 4 || !fs[3].fixed {
		t.Errorf("앞 지적 절: %v %+v", ok, fs)
	}
	// hc-fill lowsparse.go가 본 목록 꼴(굵게 안에 파일) — 「1. **낮음 · `파일:줄`** — 글」·「2. **중간 2** — 글」
	if fs, ok := parseAudit("판정: **높음 0 · 중간 1 · 낮음 1**\n\n## 지적\n1. **낮음 · `cmd/a.go:3`** — 끝 줄이 빠진다\n2. **중간 2** — 수를 두 번 센다\n"); !ok ||
		len(fs) != 2 || fs[0].title != "끝 줄이 빠진다" || fs[0].file != "cmd/a.go" || fs[1].sev != "중간" || fs[1].title != "수를 두 번 센다" {
		t.Errorf("굵게 안에 파일: %v %+v", ok, fs)
	}
	// 판정 수 대조는 번호 목록 꼴에만 — 절 머리 꼴은 수가 달라도 읽은 지적을 버리지 않는다. 묶음 머리(「L-1·L-2·L-3 [낮음]」)는 코드마다 하나
	// (ht-group-lead-hardening D-1 — 전에는 하나로 읽어 수가 달랐다, TestParseAuditGroupedHead)
	if fs, ok := parseAudit("판정: **높음 0 · 중간 0 · 낮음 3**\n\n## 지적\n### L-4 [낮음] 새 것\n### L-1·L-2·L-3 [낮음] 앞 차수 그대로\n"); !ok || len(fs) != 4 {
		t.Errorf("절 머리 꼴: %v %+v", ok, fs)
	}
}

// 작업 중 발견해 함께 고침 — 실물 보고서(이 기계 reports/ 139개 가운데 못 읽던 셋)의 꼴: 판정 줄 앞 글(「판정: 감사 완료 — 높음 0 …」),
// 괄호 안 코드 머리(「### [중간 M-1] 제목」)
func TestParseAuditFoundForms(t *testing.T) {
	if fs, ok := parseAudit("# 감사 x\n\n판정: 감사 완료 — 높음 0 · 중간 0 · 낮음 0\n\n## 확인한 것\n- 됨\n"); !ok || len(fs) != 0 {
		t.Errorf("판정 줄 앞 글: %v %+v", ok, fs)
	}
	fs, ok := parseAudit("판정: **높음 0 · 중간 1 · 낮음 1**\n\n## 지적\n\n### [중간 M-1] 첫 레인 노트가 빠진다\n- `cmd/hc-history/notes.go:12`\n" +
		"### [낮음 L-3] (앞 차수 L-2 그대로) 후보가 좁다\n")
	if !ok || len(fs) != 2 || fs[0].sev != "중간" || fs[0].title != "첫 레인 노트가 빠진다" || fs[0].file != "cmd/hc-history/notes.go" ||
		fs[1].sev != "낮음" || fs[1].title != "후보가 좁다" {
		t.Errorf("괄호 안 코드 머리: %v %+v", ok, fs)
	}
}

// qRow: 대기열 queue.tsv 한 줄(이름·프로젝트만 뜻이 있다)
func qRow(name, proj string) string {
	return strings.Join([]string{name, proj, "/b/" + name + ".md", "-", "-", "done", "m1", "t1", "-", "1796000000", "-", "tc1", "normal", "-", "auto", "-", "r-" + name}, "\t") + "\n"
}

// 범위: 손잡이 defect_projects(기본 herdr-tools) 밖 프로젝트 레인의 감사 지적·흔들리는 시험은 장부에 안 든다. 범위를 몰랐던 옛 scan이 넣은 줄은
// 다음 scan에서 「범위 밖」, 같은 뿌리가 범위 안 레인에서 보이면 다시 열림. 손잡이에 그 프로젝트를 넣으면 든다. 레인 없는 출처(손으로)는 그대로
func TestDefectScanScope(t *testing.T) {
	db := setup(t)
	home := os.Getenv("HOME")
	d := home + "/.local/share/hc-fill"
	base := time.Now().Add(time.Hour)
	ts := func(m int) string { return base.Add(time.Duration(m) * time.Minute).UTC().Format(time.RFC3339) }
	ev := func(at, lane, sha string) string {
		return "ctl\t" + fEv + "\t" + at + "\tctl\tt9\t" + lane + "\t착지\t" + sha + "\t착지\t-\t-\t-\t-\t-\n"
	}
	j := func(at, q, lane, res, why string) string {
		return "ctl\t" + fMj + "\t" + at + "\t" + q + "\t" + lane + "\tid\tj\t" + at + "\t1\t-\t-\t" + res + "\t-\t" + why + "\t/c\n"
	}
	au := func(id, lane string) string {
		return strings.Join([]string{id, lane, "1", "t1@1", shaA, "ctl", "t1", "taken", "1", "pass", "0", "10", "1", "1", "0", "-", "-"}, "\t") + "\n"
	}
	ingest := func(in string, a ...string) {
		t.Helper()
		if o, e, rc := call(t, in, append([]string{"ingest"}, a...)...); rc != 0 {
			t.Fatalf("ingest %v: %d %s %s", a, rc, o, e)
		}
	}
	scan := func() {
		t.Helper()
		if o, e, rc := defectCall(t, "scan"); rc != 0 {
			t.Fatalf("scan: %d %s %s", rc, o, e)
		}
	}
	rows := func() map[string]string {
		m := map[string]string{}
		for _, r := range askJSON(t, "SELECT source, sig, status FROM defects") {
			m[r["source"].(string)+" "+r["sig"].(string)] = r["status"].(string)
		}
		return m
	}
	ingest("수집: 1/1대\n")
	scan() // 장부 시작
	rep := func(title string) string {
		return "# 감사\n\n판정: **높음 0 · 중간 0 · 낮음 1**\n\n## 지적\n### 낮음 1 — " + title + "\n- `src/a.go:1`\n"
	}
	writeFile(t, d+"/reports/audit-h1.md", rep("도구 지적"))
	writeFile(t, d+"/reports/audit-u1.md", rep("앱 지적"))
	writeFile(t, d+"/reports/audit-n1.md", rep("주인 모를 지적"))
	// 범위 밖 레인의 보고서라도 못 읽은 것은 이 저장소 읽는 쪽(parseAudit)의 결함 — 범위 안(감사 atpg56u 중간 1)
	writeFile(t, d+"/reports/audit-u2.md", "# 감사\n\n알 수 없는 꼴\n")
	writeFile(t, d+"/queue.tsv", qRow("lane-h", "herdr-tools")+qRow("lane-u", "app-x")+qRow("lane-x", "app-x")+qRow("lane-y", "herdr-tools")+qRow("lane-u2", "app-x"))
	writeFile(t, d+"/audit.tsv", au("h1", "lane-h")+au("u1", "lane-u")+au("n1", "lane-n")+au("u2", "lane-u2"))
	in := "수집: 1/1대\n" + ev(ts(1), "lane-h", "aaaaaaa1") + ev(ts(2), "lane-u", "aaaaaaa2") + ev(ts(3), "lane-n", "aaaaaaa3") + ev(ts(3), "lane-u2", "aaaaaaa5") +
		j(ts(4), "1-lane-x", "lane-x", "추측 실패 기록", "추측 1234abcd(vm1) 실패, 첫 실패 「--- FAIL: TestAppFlaky (0.20s)」 — 구성원 lane-x") +
		j(ts(5), "1-lane-x", "lane-x", "착지", "병합기 착지, 직접 검증(추측 실패)") +
		j(ts(6), "1-lane-y", "lane-y", "추측 실패 기록", "추측 1234abce(vm1) 실패, 첫 실패 「--- FAIL: TestToolFlaky (0.20s)」 — 구성원 lane-y") +
		j(ts(7), "1-lane-y", "lane-y", "착지", "병합기 착지, 직접 검증(추측 실패)")
	ingest(in)
	ingest(in, "--state")
	// 범위를 몰랐던 옛 scan이 넣은 줄(app-x 감사 지적·app-x 흔들림) — 봄 ID는 scan과 같은 꼴(보고서 ID·spec:<일지 열쇠>)
	mk := askJSON(t, "SELECT k FROM merges WHERE lane = 'lane-x' AND result = '추측 실패 기록'")
	if len(mk) != 1 {
		t.Fatalf("일지 줄: %v", mk)
	}
	if err := storeDefects(db, []sighting{
		{source: "audit", sig: "src/a.go: 옛 앱 지적", title: "옛 앱 지적", obs: "u1", at: base.Unix()},
		{source: "flaky", sig: "TestAppFlaky", title: "흔들리는 시험 TestAppFlaky", obs: "spec:" + mk[0]["k"].(string), at: base.Unix()},
	}, base.Unix()); err != nil {
		t.Fatal(err)
	}
	if o, e, rc := defectCall(t, "add", "--tool", "hc-fill", "--title", "손으로 본 것"); rc != 0 {
		t.Fatalf("add: %d %s %s", rc, o, e)
	}
	want := map[string]string{
		"audit src/a.go: 도구 지적":   "열림",
		"flaky TestToolFlaky":     "열림",
		"audit src/a.go: 옛 앱 지적":  "범위 밖",
		"flaky TestAppFlaky":      "범위 밖",
		"manual hc-fill: 손으로 본 것": "열림",
		"audit (보고서 못 읽음)":        "열림",
	}
	for i := 1; i <= 2; i++ {
		scan()
		if g := rows(); !equalMap(g, want) {
			t.Fatalf("scan %d 장부:\n%v\n바람:\n%v", i, g, want)
		}
	}
	if o, _, _ := defectCall(t, "ls", "--state", "범위 밖"); !strings.Contains(o, "범위 밖 2") || !strings.Contains(o, "옛 앱 지적") {
		t.Errorf("ls 범위 밖: %q", o)
	}
	// 같은 뿌리가 범위 안 레인(herdr-tools)에서 보이면 다시 열림
	writeFile(t, d+"/reports/audit-h2.md", rep("옛 앱 지적"))
	writeFile(t, d+"/queue.tsv", qRow("lane-h", "herdr-tools")+qRow("lane-u", "app-x")+qRow("lane-x", "app-x")+qRow("lane-y", "herdr-tools")+qRow("lane-u2", "app-x")+
		qRow("lane-h2", "herdr-tools"))
	writeFile(t, d+"/audit.tsv", au("h1", "lane-h")+au("u1", "lane-u")+au("n1", "lane-n")+au("u2", "lane-u2")+au("h2", "lane-h2"))
	in2 := "수집: 1/1대\n" + ev(ts(20), "lane-h2", "aaaaaaa4")
	ingest(in2)
	ingest(in2, "--state")
	scan()
	if g := rows()["audit src/a.go: 옛 앱 지적"]; g != "열림" {
		t.Fatalf("범위 안에서 다시 보면 열림: %q", g)
	}
	// 손잡이에 app-x를 넣으면 app-x 흔들림도 범위 안 — 닫힌 줄이 다시 열림(새 봄이 없어도 범위가 넓어지면 닫을 까닭이 없다)
	writeFile(t, os.Getenv("HERDR_TOOLS_CONFIG")+"/knobs.tsv", "defect_projects herdr-tools,app-x # 시험\n")
	scan()
	if g := rows()["flaky TestAppFlaky"]; g != "열림" {
		t.Fatalf("손잡이에 든 프로젝트는 열림: %q", g)
	}
}
