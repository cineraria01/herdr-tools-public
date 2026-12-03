package main

// 결함 장부(ht-defect-ledger) — 합격 기준 시험: 출처가 장부에 들어간다, 같은 뿌리 두 번은 한 줄·횟수 2, 착지한 레인의 감사 지적 가운데
// 다음 차수에서 고쳐진 것은 안 들어간다, 고침 착지 뒤 같은 열쇠가 다시 보이면 「구조 필요」, 7일 안 보이면 「닫힘」, ls가 상태별 수

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

// 실제 reports/audit-*.md에서 본 절 머리 꼴들 — 묶음 머리(「앞 차수에서 남은 낮음」·「운영 상태 넷」)는 지적이 아니다
func TestParseAuditForms(t *testing.T) {
	txt := "## 지적\n" +
		"### 낮음 2 (앞 낮음 1 그대로) — 부하 여유를 안 켠 기계\n" +
		"### [중간] 1. 영상을 모두 끄면 렌더가 멈춤\n" +
		"### [낮음 3] cover 렌더가 자르기라 — `frontend/src/cover.ts`\n" +
		"### M1 — 여행 사실 종류가 모델에 없다\n" +
		"### 1. [낮음] (1차 지적 1 이월) 줄 폭에서 문장 가운데 끊김\n" +
		"### L-1 [낮음] 옛 주석\n" +
		"### 앞 차수에서 남은 낮음 (그대로, 착지를 막지 않음)\n" +
		"### 운영 상태 넷\n" +
		"## 앞 지적 처리\n### 중간 1 고침 확인\n" +
		"## 낮음 4 — 표식이 빈 채로 남는다\n## 높음\n### H1. 렌더를 고를 때 키를 안 봄\n### M2 중간 — 고침이 화면을 어긋나게 함\n" +
		"### 1. [중간] 판정이 넓음 — 2341f419e에서 고침\n## 앞 지적의 고침\n### 낮음 2 — 옛 것\n### 낮음 3 — 남은 것 (그대로)\n"
	fs, ok := parseAudit(txt)
	if !ok {
		t.Fatal("읽어야")
	}
	var got []string
	for _, f := range fs {
		got = append(got, f.sev+"|"+f.title+"|"+f.file+"|"+map[bool]string{true: "고침", false: "남음"}[f.fixed])
	}
	want := []string{
		"낮음|부하 여유를 안 켠 기계||남음",
		"중간|영상을 모두 끄면 렌더가 멈춤||남음",
		"낮음|cover 렌더가 자르기라|frontend/src/cover.ts|남음",
		"중간|여행 사실 종류가 모델에 없다||남음",
		"낮음|줄 폭에서 문장 가운데 끊김||남음",
		"낮음|옛 주석||남음",
		"중간|고침 확인||고침",
		"낮음|표식이 빈 채로 남는다||남음",
		"높음|렌더를 고를 때 키를 안 봄||남음",
		"중간|고침이 화면을 어긋나게 함||남음",
		"중간|판정이 넓음||고침",
		"낮음|옛 것||고침",
		"낮음|남은 것 (그대로)||남음",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("지적:\n%s\n바람:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if fs, ok := parseAudit("# 감사 z\n\n판정: **높음 0 · 중간 0 · 낮음 0**\n\n## 확인한 것\n"); !ok || len(fs) != 0 {
		t.Errorf("지적 없는 깨끗한 보고서는 읽음·0건: %v %v", ok, fs)
	}
	if _, ok := parseAudit("판정: 높음 0 · 중간 0 · 낮음 2\n\n지적은 글로만\n"); ok {
		t.Error("판정에 지적이 있는데 절 머리가 없으면 못 읽음")
	}
}

// fakeHCGone: fakeHC 앞에 선다 — --on gone은 없어진 기계(machine_unknown, 종료 4), --on sleepy는 닿지 않음(connect_failed, 종료 1).
// 둘 다 읽기(sh 조각)로 부른 기계 이름을 calls에 남긴다 — 기계 OS 묻기(uname·cmd, internal/machineos)는 세지 않는다
const fakeHCGone = `#!/bin/sh
c=; case "$*" in *" -- sh "*) c=1 ;; esac
for a; do
  case $a in
  gone) [ -z "$c" ] || echo gone >> "$FAKE_HC_ROOT/calls"; echo '{"error":{"hint":"machines: w1","kind":"machine_unknown","message":"unknown machine \"gone\""}}' >&2; exit 4 ;;
  sleepy) [ -z "$c" ] || echo sleepy >> "$FAKE_HC_ROOT/calls"; echo '{"error":{"hint":"","kind":"connect_failed","message":"connection reset by peer"}}' >&2; exit 1 ;;
  esac
done
exec "$(dirname "$0")/hc-real" "$@"
`

// 출처 다섯을 가짜 기계(가짜 hc)·임시 DB로 끝까지:
//   - 깔리는 순간 쌓인 것(장부 시작 앞의 착지 레인 감사 보고서·알림·요청 줄)은 첫 scan에 안 들어간다(감사 atpfs98 M-1)
//   - scan 두 번은 같은 수, 착지한 레인의 1차 지적 가운데 2차에서 고쳐진 것은 빠지고, 레인이 달라도 같은 지적은 한 줄·횟수 2
//   - 없어진 기계의 보고서는 표식만, 닿지 않는 기계는 한 scan에 한 번만 부르고 다음 scan에 다시(L-1)
//   - 자가 점검 요청 레인이 착지하면 착지 → 같은 서명이 다시 오면 구조 필요, who에 닫은 결함
func TestDefectScanFiveSources(t *testing.T) {
	db := setup(t)
	home := os.Getenv("HOME")
	writeFile(t, os.Getenv("HERDR_TOOLS_CONFIG")+"/config", "history.db "+db+"\nselfcheck.host loop\n")
	root, bin := t.TempDir(), t.TempDir()
	writeFile(t, bin+"/hc-real", fakeHC)
	writeFile(t, bin+"/hc", fakeHCGone)
	for _, f := range []string{"/hc-real", "/hc"} {
		if err := os.Chmod(bin+f, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_HC_ROOT", root)
	// 장부 시작 뒤의 때: 내일 이 기계 시간 01:00부터(advise 하루 가르기가 자정에 걸리지 않게)
	y, mo, d := time.Now().Date()
	base := time.Date(y, mo, d+1, 1, 0, 0, 0, time.Local)
	ts := func(m int) string { return base.Add(time.Duration(m) * time.Minute).UTC().Format(time.RFC3339) }
	ev := func(at, lane, st, sha, msg string) string {
		return "ctl\t" + fEv + "\t" + at + "\tctl\tt9\t" + lane + "\t" + st + "\t" + sha + "\t" + msg + "\t-\t-\t-\t-\t-\n"
	}
	j := func(at, q, lane, res, why string) string {
		return "ctl\t" + fMj + "\t" + at + "\t" + q + "\t" + lane + "\tid\tj\t" + at + "\t1\t-\t-\t" + res + "\t-\t" + why + "\t/c\n"
	}
	ingest := func(in string, a ...string) {
		t.Helper()
		if o, e, rc := call(t, in, append([]string{"ingest"}, a...)...); rc != 0 {
			t.Fatalf("ingest %v: %d %s %s", a, rc, o, e)
		}
	}
	rows := func() map[string]string {
		m := map[string]string{}
		for _, r := range askJSON(t, "SELECT source, sig, hits, status, fix_lane FROM defects") {
			m[r["source"].(string)+" "+r["sig"].(string)] = strings.TrimSpace(strings.Repeat("x", int(r["hits"].(float64))) + " " +
				r["status"].(string) + " " + r["fix_lane"].(string))
		}
		return m
	}
	calls := func(m string) int { b, _ := os.ReadFile(root + "/calls"); return strings.Count(string(b), m+"\n") }
	scan := func(i int) {
		t.Helper()
		if o, e, rc := defectCall(t, "scan"); rc != 0 {
			t.Fatalf("scan %d: %d %s %s", i, rc, o, e)
		}
	}

	// 깔리는 순간 이미 쌓인 것: 어제 착지한 레인의 감사 지적·어제 알림 셋·어제 후보 줄 — 첫 scan에 하나도 안 들어간다(시각 없는 꼴 모를 줄만)
	req := root + "/loop/.local/state/ht-selfcheck/cand.tsv"
	oldReq := "#cand v1\n" + candLine("0a0a0a", "hc-fill/x.log|옛 것", "2026-12-01T04:00:00Z") + "꼴 모를 줄\n"
	writeFile(t, req, oldReq)
	writeFile(t, home+"/.local/share/hc-fill/reports/audit-o1.md", audR1)
	au := func(id, lane, round, mach string) string {
		return strings.Join([]string{id, lane, round, "t1@1", shaA, mach, "t1", "taken", "1", "pass", "0", "10", "1", "1", "0", "-", "-"}, "\t")
	}
	writeFile(t, home+"/.local/share/hc-fill/audit.tsv", au("o1", "lane-old", "1", "ctl")+"\n")
	ingest("수집: 1/1대\n" + ev("2026-12-01T01:00:00Z", "lane-old", "착지", "0123abc9", "착지") +
		ev("2026-12-01T10:00:00Z", "hc-fill-advise", "중간", "-", "손댈 것: 옛 것 1") +
		ev("2026-12-01T10:10:00Z", "hc-fill-advise", "중간", "-", "손댈 것: 옛 것 2") +
		ev("2026-12-01T10:20:00Z", "hc-fill-advise", "중간", "-", "손댈 것: 옛 것 3"))
	ingest("", "--state")
	scan(0)
	if g := rows(); !equalMap(g, map[string]string{"selfcheck (cand.tsv 못 읽음)": "x 열림"}) {
		t.Fatalf("첫 scan은 장부 시작 앞의 것을 안 넣는다: %v", g)
	}

	// 장부 시작 뒤에 생긴 것
	writeFile(t, req, oldReq+candLine("06e0ee", scSig, ts(0)))
	writeFile(t, root+"/w1/.local/share/hc-fill/reports/audit-a1.md", audR1)
	writeFile(t, root+"/w1/.local/share/hc-fill/reports/audit-a2.md", audR2)
	writeFile(t, home+"/.local/share/hc-fill/reports/audit-b1.md",
		"# 감사 b1 — lane-b (1차)\n\n판정: 높음 0 · 중간 0 · 낮음 1\n\n## 지적\n### 낮음 1 · 끊김 알림이 둘로 나뉜다\n- 어디: `cmd/hc-lane/watch.go:300`\n")
	writeFile(t, home+"/.local/share/hc-fill/reports/audit-c1.md", audR1) // 착지 안 한 레인
	writeFile(t, home+"/.local/share/hc-fill/audit.tsv", au("o1", "lane-old", "1", "ctl")+"\n"+au("a1", "lane-a", "1", "w1")+"\n"+
		au("a2", "lane-a", "2", "w1")+"\n"+au("b1", "lane-b", "1", "ctl")+"\n"+au("c1", "lane-c", "1", "ctl")+"\n"+
		au("g1", "lane-g", "1", "gone")+"\n"+au("s1", "lane-s1", "1", "sleepy")+"\n"+au("s2", "lane-s2", "1", "sleepy")+"\n")
	var qs strings.Builder // 감사·흔들림 레인은 모두 범위 안 프로젝트(손잡이 defect_projects 기본 — 범위는 TestDefectScanScope)
	for _, l := range []string{"lane-a", "lane-b", "lane-c", "lane-g", "lane-s1", "lane-s2", "lane-x", "lane-q"} {
		qs.WriteString(qRow(l, "herdr-tools"))
	}
	writeFile(t, home+"/.local/share/hc-fill/queue.tsv", qs.String())
	writeFile(t, os.Getenv("HERDR_TOOLS_JOURNAL"), `{"time":"`+ts(60)+`","by":"tc1","tool":"hc-fill","action":"requeue","target":"lane-q","why":"부하 거짓 실패","result":"됨: 줄 끝에","undo":"-","state":"반송 까닭: 착지 실패(종료 1) --- FAIL: TestFlakyZ (0.1s)"}`+"\n")
	in := "수집: 1/1대\n" + ev(ts(1), "lane-a", "착지", shaA, "착지") + ev(ts(2), "lane-b", "착지", "bbbbbbb9", "착지") +
		ev(ts(3), "lane-g", "착지", "ccccccc9", "착지") + ev(ts(4), "lane-s1", "착지", "ddddddd9", "착지") + ev(ts(5), "lane-s2", "착지", "eeeeeee9", "착지") +
		ev(ts(10), "hc-fill-advise", "중간", "-", "손댈 것: 배포 m1: 3커밋 밀림(v1) — 근거") +
		ev(ts(20), "hc-fill-advise", "중간", "-", "손댈 것: 배포 m1: 5커밋 밀림(v1) — 근거 외 2") +
		ev(ts(30), "hc-fill-advise", "중간", "-", "손댈 것: 배포 m1: 7커밋 밀림(v1) · 조치함: tc1") +
		ev(ts(35), "hc-fill-advise", "중간", "-", "손댈 것: 한 번뿐인 것") +
		ev(ts(40), "hc-fill-agent", "막힘", "-", "사람이 정한다: 기계 m1 디스크 9% — 권함: 지우기") +
		j(ts(41), "1-lane-x", "lane-x", "추측 실패 기록", "추측 1234abcd(vm1) 실패, 첫 실패 「--- FAIL: TestFlakyX (0.20s)」 — 구성원 lane-x") +
		j(ts(42), "1-lane-x", "lane-x", "착지", "병합기 착지, 직접 검증(추측 실패)")
	ingest(in)
	ingest(in, "--state")
	if o, e, rc := defectCall(t, "add", "--tool", "hc-fill", "--title", "손으로 본 것", "--evidence", "지휘 지적"); rc != 0 {
		t.Fatalf("add: %d %s %s", rc, o, e)
	}
	want := map[string]string{
		"selfcheck " + scSig:                        "x 열림",
		"selfcheck (cand.tsv 못 읽음)":                 "x 열림",
		"audit cmd/hc-lane/watch.go: 끊김 알림이 둘로 나뉜다": "xx 열림",
		"audit (모르는 기계 gone)":                       "x 열림",
		"notice advise: 배포 mn: n커밋 밀림(vn)":          "x 열림",
		"notice agent: 기계 mn 디스크 n%":                "x 열림",
		"flaky TestFlakyX":                          "x 열림",
		"flaky TestFlakyZ":                          "x 열림",
		"manual hc-fill: 손으로 본 것":                   "x 열림",
	}
	for i := 1; i <= 2; i++ {
		if o, e, rc := defectCall(t, "scan"); rc != 1 || !strings.Contains(o, "sleepy): 못 읽음") || !strings.Contains(e, "출처 1곳") {
			t.Fatalf("scan %d: 닿지 않는 기계 하나 = 종료 1·나머지는 넣음: %d %s %s", i, rc, o, e)
		}
		if g := rows(); !equalMap(g, want) {
			t.Fatalf("scan %d 장부:\n%v\n바람:\n%v", i, g, want)
		}
		// w1: a2 크기·본문 한 번씩 — 두 번째 scan은 읽음 표식으로 안 읽고, a1(앞 차수)은 안 읽는다. gone: 표식이라 한 번. sleepy: scan마다 한 번(s2 건너뜀)
		if w, g, s := calls("w1"), calls("gone"), calls("sleepy"); w != 2 || g != 1 || s != i {
			t.Fatalf("scan %d: hc exec w1 %d · gone %d · sleepy %d", i, w, g, s)
		}
	}
	if o, _, _ := defectCall(t, "ls"); !strings.Contains(o, "열림 9 · 요청함 0 · 분류 0 ·") {
		t.Errorf("ls 상태별 수: %q", o)
	}
	// 자가 점검 옛 요청 이름의 착지는 장부를 바꾸지 않는다(열림 그대로). 나누기(②)가 단 고침 이름 그대로 착지 → 착지,
	// 그 뒤 같은 후보가 다시 보이면(마지막 칸이 바뀜) 구조 필요(횟수 2). 다른 칸이 바뀌어도 마지막이 같으면 같은 봄
	ingest("수집: 1/1대\n" + ev(ts(80), "ht-06e0ee-herdr-balance", "착지", shaA, "착지"))
	defectCall(t, "scan")
	if g := rows()["selfcheck "+scSig]; g != "x 열림" {
		t.Fatalf("자가 점검 요청 이름 착지로는 잇지 않는다: %q", g)
	}
	fix := dispatchFix(t, db, scSig)
	ingest("수집: 1/1대\n" + ev(ts(90), fix, "착지", shaB, "착지"))
	defectCall(t, "scan")
	if g := rows()["selfcheck "+scSig]; g != "x 착지 "+fix {
		t.Fatalf("착지여야: %q", g)
	}
	writeFile(t, req, "#cand v1\n꼴 모를 줄\n"+strings.Replace(candLine("06e0ee", scSig, ts(0)), "\tR2\t", "\tR1\t", 1))
	defectCall(t, "scan")
	if g := rows()["selfcheck "+scSig]; g != "x 착지 "+fix {
		t.Fatalf("마지막이 같으면 같은 봄: %q", g)
	}
	writeFile(t, req, "#cand v1\n꼴 모를 줄\n"+candLine("06e0ee", scSig, ts(120)))
	defectCall(t, "scan")
	if g := rows()["selfcheck "+scSig]; g != "xx 구조 필요 "+fix {
		t.Fatalf("구조 필요여야: %q", g)
	}
	if o, e, rc := call(t, "", "who", shaB[:12]); rc != 0 || !strings.Contains(o, "닫은 결함") || !strings.Contains(o, "구조 필요 — 자가 점검 후보") {
		t.Errorf("who: %d %q %s", rc, o, e)
	}
}

// scSig: 시험 후보 서명(자가 점검 꼴 「<출처>|<글>」)
const scSig = "herdr-balance/watch.log|herdr-app do terminal.keep 실패: {"

// candLine: 자가 점검 후보 파일 한 줄(실물 12칸 — candLine12)
func candLine(key, sig, last string) string { return candLine12(key, sig, last) }

// 후보 파일: 없음·머리 줄 판이 다름은 「못 읽음」 한 뿌리, 위험 영역 칸은 표가 도구로 못 가를 때 쓴다, 처음 상태는 열림(요청함 아님)
func TestSelfcheckCandFile(t *testing.T) {
	for name, body := range map[string]string{"없음": "", "옛 판": "#cand v0\n" + candLine("0a0a0a", scSig, "1700000000"),
		"머리 없음": candLine("0a0a0a", scSig, "1700000000")} {
		ss := selfcheckSightings("loop", body, 1700000100)
		if len(ss) != 1 || ss[0].sig != "(cand.tsv 못 읽음)" || ss[0].at != 1700000100 || ss[0].requested {
			t.Errorf("%s: %+v", name, ss)
		}
	}
	risky := strings.Replace(candLine("0b0b0b", "ops|hc-lane land exit 1", "1700000000"), "\t-\t-\t", "\t착지 관문\tknown\t", 1)
	ss := selfcheckSightings("loop", "#cand v1\t키\t서명\n"+candLine("0a0a0a", scSig, "2026-12-01T04:00:00Z")+risky+"# 주석\n", 1)
	if len(ss) != 2 {
		t.Fatalf("두 봄: %+v", ss)
	}
	if s := ss[0]; s.tool != "herdr-balance" || s.risk != "" || s.requested || s.at != unix("2026-12-01T04:00:00Z") ||
		!strings.Contains(s.evidence, "견본: 견본 "+scSig) || !strings.Contains(s.evidence, "규칙 R2 · 레인 최대 3번") {
		t.Errorf("첫 봄: %+v", s)
	}
	if s := ss[1]; s.tool != "hc-lane" || s.risk != "착지 관문" || !strings.Contains(s.evidence, "known known") {
		t.Errorf("위험 영역 칸: %+v", s)
	}
	db := setup(t)
	if err := storeDefects(db, ss, 2); err != nil {
		t.Fatal(err)
	}
	if r := askJSON(t, "SELECT status, risk FROM defects WHERE tool = 'hc-lane'"); len(r) != 1 || r[0]["status"] != "열림" || r[0]["risk"] != "착지 관문" {
		t.Errorf("장부: %v", r)
	}
}

// 서명에서 가른 도구가 표본 30건(자가 점검 요청 이름의 도구)과 모두 같다
func TestSelfcheckCandTool(t *testing.T) {
	for _, r := range readSample30(t) {
		if g := scTool(r.sig, r.rule); g != r.tool {
			t.Errorf("%s %s: %s (바람 %s)", r.num, r.sig, g, r.tool)
		}
	}
}

func equalMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// 보고서 꼴이 들쭉날쭉하다(실제 reports/audit-*.md에서 본 꼴들): 절 머리만 믿는다
const audR1 = `# 감사 a1 — lane-a @ aaaa (1차, 읽기 전용)

판정: **높음 0 · 중간 1 · 낮음 2**

## 지적

### 중간 1 — 바퀴가 같은 사건을 두 번 센다
- **어디**: ` + "`cmd/hc-lane/gatesend.go:93-101`" + `
- 무엇: …

### 낮음 1 — 끊김 알림이 둘로 나뉜다
- **어디**: ` + "`cmd/hc-lane/watch.go:261`" + `

### [낮음] L2 도움말 한 줄이 옛 글 — ` + "`cmd/hc-lane/help/watch.txt`" + `

## 확인한 것
- 시험 통과
`

const audR2 = `# 감사 a2 — lane-a @ bbbb (2차)

## 앞 감사 지적 — 모두 고쳐짐
### 중간 1 — 바퀴가 같은 사건을 두 번 센다 — 고쳐짐
- 고친 자리 gatesend.go

## 지적 (모두 낮음)

### 낮음 1 — 끊김 알림이 둘로 나뉜다
- **어디**: ` + "`cmd/hc-lane/watch.go:261`" + `

### L2(낮음) 도움말 한 줄이 옛 글 — 이미 됨
`

func TestParseAudit(t *testing.T) {
	fs, ok := parseAudit(audR1)
	if !ok || len(fs) != 3 {
		t.Fatalf("지적 셋이어야: %v %+v", ok, fs)
	}
	want := []finding{
		{sev: "중간", title: "바퀴가 같은 사건을 두 번 센다", file: "cmd/hc-lane/gatesend.go"},
		{sev: "낮음", title: "끊김 알림이 둘로 나뉜다", file: "cmd/hc-lane/watch.go"},
		{sev: "낮음", title: "도움말 한 줄이 옛 글", file: "cmd/hc-lane/help/watch.txt"},
	}
	for i, w := range want {
		if fs[i] != w {
			t.Errorf("지적 %d = %+v, 바람 %+v", i, fs[i], w)
		}
	}
	fs, ok = parseAudit(audR2)
	if !ok {
		t.Fatal("2차 보고서를 읽어야")
	}
	var open []string
	for _, f := range fs {
		if !f.fixed {
			open = append(open, f.title)
		}
	}
	if strings.Join(open, "|") != "끊김 알림이 둘로 나뉜다" {
		t.Errorf("2차에 남은 지적 = %q", open)
	}
	if _, ok := parseAudit("# 감사 a9\n\n아무 절도 없음\n"); ok {
		t.Error("절 머리가 하나도 없으면 못 읽음")
	}
}

// 착지한 레인의 마지막 차수 보고서에 남은 것만 — 다음 차수에서 고쳐진 것·착지 안 한 레인은 빠지고, 못 읽은 보고서는 「못 읽음」 한 줄
func TestAuditSightings(t *testing.T) {
	reps := []report{
		{aid: "a1", lane: "lane-a", round: 1, machine: "m1", text: audR1, at: 100},
		{aid: "a2", lane: "lane-a", round: 2, machine: "m1", text: audR2, at: 200},
		{aid: "b1", lane: "lane-b", round: 1, machine: "m2", text: audR1, at: 300}, // 착지 안 함
		{aid: "c1", lane: "lane-c", round: 1, machine: "m2", text: "엉망인 글", at: 400},
	}
	ss := auditSightings(reps, map[string]bool{"lane-a": true, "lane-c": true})
	if len(ss) != 2 {
		t.Fatalf("둘이어야(lane-a 남은 낮음 하나 + lane-c 못 읽음): %+v", ss)
	}
	a := ss[0]
	if a.source != "audit" || a.title != "끊김 알림이 둘로 나뉜다" || a.tool != "cmd/hc-lane/watch.go" || a.at != 200 {
		t.Errorf("lane-a 줄 = %+v", a)
	}
	if !strings.Contains(a.evidence, "a2") || !strings.Contains(a.evidence, "m1") {
		t.Errorf("증거에 감사 ID·기계가 있어야: %q", a.evidence)
	}
	if c := ss[1]; !strings.Contains(c.title, "못 읽음") || !strings.Contains(c.evidence, "c1") {
		t.Errorf("못 읽은 보고서 줄 = %+v", c)
	}
	// 같은 지적은 레인이 달라도 서명(파일+제목)이 같다 — 같은 뿌리
	b := auditSightings([]report{{aid: "d1", lane: "lane-d", round: 1, machine: "m3", text: audR2, at: 500}}, map[string]bool{"lane-d": true})
	if len(b) != 1 || b[0].sig != a.sig || b[0].obs == a.obs {
		t.Errorf("다른 레인의 같은 지적은 같은 서명·다른 봄: %+v / %+v", b, a)
	}
}

func defectCall(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var o, e bytes.Buffer
	rc := defectCmd(args, strings.NewReader(""), &o, &e)
	return o.String(), e.String(), rc
}

// defectRow: 장부 한 줄(열쇠 머리로 찾음)
func defectRows(t *testing.T) []map[string]any {
	t.Helper()
	return askJSON(t, "SELECT source, sig, title, status, hits, fix_lane, risk FROM defects ORDER BY first_at, sig")
}

func sight(src, sig, obs string, at int64) sighting {
	return sighting{source: src, sig: sig, tool: "cmd/hc-fill/x.go", title: "제목 " + sig, evidence: "증거 " + obs, obs: obs, at: at}
}

// 같은 뿌리 두 번 = 한 줄·횟수 2. 같은 봄을 다시 넣어도(바퀴마다 같은 보고서를 다시 읽음) 횟수는 그대로
func TestDefectSameRootTwice(t *testing.T) {
	db := setup(t)
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC).Unix()
	if err := storeDefects(db, []sighting{sight("audit", "s1", "o1", now-100), sight("audit", "s1", "o2", now-50)}, now); err != nil {
		t.Fatal(err)
	}
	if err := storeDefects(db, []sighting{sight("audit", "s1", "o2", now-50)}, now+10); err != nil {
		t.Fatal(err)
	}
	r := defectRows(t)
	if len(r) != 1 || r[0]["hits"] != float64(2) || r[0]["status"] != "열림" {
		t.Fatalf("한 줄·횟수 2·열림이어야: %+v", r)
	}
	// 출처가 다르면 다른 열쇠
	if err := storeDefects(db, []sighting{sight("flaky", "s1", "o9", now)}, now); err != nil {
		t.Fatal(err)
	}
	if r := defectRows(t); len(r) != 2 {
		t.Fatalf("출처가 다르면 두 줄: %+v", r)
	}
}

// 위험 영역 파일의 결함은 risk 칸이 찬다(자가 점검과 같은 표 — internal/riskarea)
func TestDefectRisk(t *testing.T) {
	db := setup(t)
	s := sight("audit", "s2", "o1", 100)
	s.tool = "cmd/hc-merger/culprit.go"
	if err := storeDefects(db, []sighting{s, sight("audit", "s3", "o1", 100)}, 200); err != nil {
		t.Fatal(err)
	}
	r := defectRows(t)
	if len(r) != 2 || r[0]["risk"] != "병합기" || r[1]["risk"] != "" {
		t.Fatalf("위험 영역 칸: %+v", r)
	}
}

// 고침 레인이 착지하면 「착지」, 그 뒤 같은 열쇠가 다시 보이면 「구조 필요」, 7일 안 보이면 「닫힘」
func TestDefectFixedThenSeenAgain(t *testing.T) {
	db := setup(t)
	t0 := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	if err := storeDefects(db, []sighting{sight("audit", "again", "o1", t0.Unix()), sight("audit", "quiet", "o1", t0.Unix())}, t0.Unix()); err != nil {
		t.Fatal(err)
	}
	// 나누기(②)가 고침 레인을 단다 — 여기서는 그 자리를 손으로
	for sig, lane := range map[string]string{"again": "fix-a", "quiet": "fix-q"} {
		if _, err := sqlRun(nil, db, []string{"UPDATE defects SET status='레인', fix_lane='" + lane + "' WHERE sig='" + sig + "';"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	land := t0.Add(time.Hour)
	ev := func(lane, sha string) string {
		return "ctl\t" + fEv + "\t" + land.Format(time.RFC3339) + "\tctl\tt9\t" + lane + "\t착지\t" + sha + "\t착지\t-\t-\t-\t-\t-\n"
	}
	if o, e, rc := call(t, "수집: 1/1대\n"+ev("fix-a", shaA)+ev("fix-q", shaB), "ingest"); rc != 0 {
		t.Fatalf("ingest: %d %s %s", rc, o, e)
	}
	if err := storeDefects(db, nil, land.Add(time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	st := map[string]string{}
	for _, r := range askJSON(t, "SELECT sig, status, fix_sha FROM defects") {
		st[r["sig"].(string)] = r["status"].(string) + " " + r["fix_sha"].(string)
	}
	if st["again"] != "착지 "+shaA || st["quiet"] != "착지 "+shaB {
		t.Fatalf("착지로·착지 sha: %v", st)
	}
	// 착지 뒤 다시 봄 → 구조 필요(사람에게 넘기는 것은 ② 몫)
	if err := storeDefects(db, []sighting{sight("audit", "again", "o2", land.Add(2*time.Hour).Unix())}, land.Add(2*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	// 착지 앞의 봄을 다시 읽어도 구조 필요가 아니다
	if err := storeDefects(db, []sighting{sight("audit", "quiet", "o1", t0.Unix())}, land.Add(6*24*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	st = map[string]string{}
	for _, r := range askJSON(t, "SELECT sig, status FROM defects") {
		st[r["sig"].(string)] = r["status"].(string)
	}
	if st["again"] != "구조 필요" || st["quiet"] != "착지" {
		t.Fatalf("6일째: %v", st)
	}
	if err := storeDefects(db, nil, land.Add(7*24*time.Hour+time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	for _, r := range askJSON(t, "SELECT sig, status FROM defects") {
		st[r["sig"].(string)] = r["status"].(string)
	}
	if st["quiet"] != "닫힘" || st["again"] != "구조 필요" {
		t.Fatalf("7일 뒤: %v", st)
	}
}

// 흔들리는 시험: 병합기 일지 「추측 실패 기록」의 첫 실패 시험이 같은 제출의 직접 검증에서 통과(착지) — 열쇠는 시험 이름
func TestFlakySightings(t *testing.T) {
	db := setup(t)
	j := func(at, q, lane, sid, res, why string) string {
		return "ctl\t" + fMj + "\t" + at + "\t" + q + "\t" + lane + "\t" + sid + "\tj\t" + at + "\t1\t-\t-\t" + res + "\t-\t" + why + "\t/c\n"
	}
	in := "수집: 1/1대\n" +
		j("2026-12-02T00:10:00Z", "1796000000-lane-a", "lane-a", "id1", "추측 실패 기록", "추측 1234abcd(vm1) 실패, 첫 실패 「--- FAIL: TestFlakyX (0.20s)」 — 구성원 lane-a") +
		j("2026-12-02T00:20:00Z", "1796000000-lane-a", "lane-a", "id1", "착지", "병합기 착지, 직접 검증(추측 실패)") +
		j("2026-12-02T01:10:00Z", "1796003600-lane-b", "lane-b", "id2", "추측 실패 기록", "추측 5678abcd(vm2) 실패, 첫 실패 「--- FAIL: TestFlakyX (0.30s)」 — 구성원 lane-b") +
		j("2026-12-02T01:20:00Z", "1796003600-lane-b", "lane-b", "id2", "착지", "병합기 착지, 직접 검증(추측 실패)") +
		// 직접 검증도 졌다(반송) — 진짜 실패, 흔들림 아님
		j("2026-12-02T02:10:00Z", "1796007200-lane-c", "lane-c", "id3", "추측 실패 기록", "추측 9999abcd(vm2) 실패, 첫 실패 「--- FAIL: TestRealY (0.30s)」 — 구성원 lane-c") +
		j("2026-12-02T02:20:00Z", "1796007200-lane-c", "lane-c", "id3", "돌려보냄", "착지 실패(종료 1)")
	if o, e, rc := call(t, in, "ingest"); rc != 0 {
		t.Fatalf("ingest: %d %s %s", rc, o, e)
	}
	ss, err := flakySightings(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 2 || ss[0].sig != "TestFlakyX" || ss[1].sig != "TestFlakyX" || ss[0].obs == ss[1].obs {
		t.Fatalf("TestFlakyX 두 번(다른 봄): %+v", ss)
	}
	if err := storeDefects(db, ss, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC).Unix()); err != nil {
		t.Fatal(err)
	}
	r := defectRows(t)
	if len(r) != 1 || r[0]["source"] != "flaky" || r[0]["hits"] != float64(2) {
		t.Fatalf("흔들림 한 줄·횟수 2: %+v", r)
	}
}

// 손으로 넣기 · ls 상태별 수 · show
func TestDefectAddLsShow(t *testing.T) {
	setup(t)
	o, e, rc := defectCall(t, "add", "--tool", "hc-fill", "--title", "대기열이 '); DROP TABLE defects; -- 를 두 번 띄움", "--evidence", "events.tsv 12:00")
	if rc != 0 {
		t.Fatalf("add: %d %s %s", rc, o, e)
	}
	key := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(o), "넣음 "))
	if _, _, rc := defectCall(t, "add", "--tool", "hc-fill", "--title", "대기열이 '); DROP TABLE defects; -- 를 두 번 띄움", "--evidence", "두 번째"); rc != 0 {
		t.Fatal("같은 것 다시 add")
	}
	if _, _, rc := defectCall(t, "add", "--tool", "hc-fill"); rc != 2 {
		t.Errorf("제목 없는 add는 종료 2: %d", rc)
	}
	o, _, rc = defectCall(t, "ls")
	if rc != 0 || !strings.Contains(o, "열림 1") || !strings.Contains(o, "대기열이") {
		t.Fatalf("ls: %d %q", rc, o)
	}
	r := defectRows(t)
	if len(r) != 1 || r[0]["source"] != "manual" || r[0]["hits"] != float64(2) {
		t.Fatalf("손으로 둘 = 한 줄 두 번: %+v", r)
	}
	if o, _, rc = defectCall(t, "ls", "--state", "닫힘"); rc != 0 || strings.Contains(o, "대기열이") {
		t.Errorf("ls --state 닫힘에 열림이 나옴: %q", o)
	}
	if _, _, rc = defectCall(t, "ls", "--state", "없는상태"); rc != 2 {
		t.Errorf("모르는 상태는 종료 2")
	}
	if o, _, rc = defectCall(t, "show", key); rc != 0 || !strings.Contains(o, "두 번째") || !strings.Contains(o, "events.tsv 12:00") {
		t.Errorf("show %q: %d %q", key, rc, o)
	}
	if _, _, rc = defectCall(t, "show", "zz'"); rc != 2 {
		t.Errorf("꼴이 아닌 열쇠는 종료 2")
	}
}
