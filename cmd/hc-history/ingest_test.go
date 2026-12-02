package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

var (
	shaA = "aaaaaaa1" + strings.Repeat("b", 32)
	shaB = "ccccccc2" + strings.Repeat("d", 32)
)

const (
	fEv  = ".local/state/hc-lane/events.tsv"
	fMj  = ".local/state/hc-lane/merger-journal.tsv"
	fOps = ".local/state/herdr-tools/ops.tsv"
	fSw  = "Library/Logs/hc-sweep.log"
	fFw  = ".local/state/hc-fill/watch.log"
)

// 가짜 원본 줄(꼴은 각 도구 코드 그대로). 기대값을 세는 시험이 이 표를 직접 읽는다 — SQL과 따로 센다
var (
	fxEvents = []string{ // 기계 · 사건 줄(12칸)
		"m1\t2026-12-02T00:10:00Z\tm1\tt1\tlane-a\t완료\t" + shaA[:8] + "\tdone a\t-\t-\t-\ttc1\t-",
		"ctl\t2026-12-02T00:30:00Z\tctl\tt9\tlane-a\t착지\t" + shaA + "\t착지 a\t-\t-\t-\t-\t-",
		"m1\t2026-12-02T00:30:05Z\tm1\tt1\tlane-a\t착지\t" + shaA[:8] + "\t레인도 착지 보고\t-\t-\t-\ttc1\t-",
		"m2\t2026-12-02T01:00:00Z\tm2\tt2\tlane-b\t완료\t" + shaB[:8] + "\tdone b\t-\t-\t-\t-\t-",
		"ctl\t2026-12-02T01:30:00Z\tctl\tt9\tlane-b\t착지\t" + shaB + "\t착지 b\t-\t-\t-\t-\t-",
		"ctl\t2026-12-02T02:00:00Z\tctl\tt9\tlane-c\t착지\teeeeeee3\t이미 main 에 있음 — 정리만\t-\t-\t-\t-\t-",
	}
	fxMerges = []string{ // 기계 · 13칸
		"ctl\t2026-12-02T00:20:00Z\t1796000000-lane-a\tlane-a\tid1\tj1\t2026-12-02T00:05:00Z\t1\t2026-12-02T00:10:00Z\t2026-12-02T00:20:00Z\t돌려보냄\t-\t시험 실패 TestX\t/c",
		"ctl\t2026-12-02T00:30:00Z\t1796000100-lane-a\tlane-a\tid2\tj2\t2026-12-02T00:05:00Z\t1\t2026-12-02T00:25:00Z\t2026-12-02T00:30:00Z\t착지\t" + shaA + "\t착지, 직접 검증(추측 실패)\t/c",
		"ctl\t2026-12-02T01:30:00Z\t1796003600-lane-b\tlane-b\tid3\tj3\t2026-12-02T01:00:00Z\t1\t2026-12-02T01:25:00Z\t2026-12-02T01:30:00Z\t착지\t" + shaB + "\t착지, 미리 검증한 판 그대로 착지(제출 뒤 추측 검증 통과 v1 · vm9)\t/c",
		"ctl\t2026-12-02T02:00:00Z\t1796007200-lane-z\tlane-z\tid4\tj4\t2026-12-02T01:50:00Z\t1\t-\t-\t돌려보냄\t-\t시험 실패 TestX\t/c",
		"ctl\t2026-12-02T02:10:00Z\t1796007800-lane-z\tlane-z\tid5\tj5\t2026-12-02T02:05:00Z\t1\t-\t-\t돌려보냄\t-\t충돌\t/c",
	}
	fxOps = []string{ // 기계 · 8칸
		"m1\t2026-12-02T00:00:00Z\thc-lane\tland\t11\twarn\t-\t/w\t느림",
		"m1\t2026-12-02T00:01:00Z\thc-fill\trun\t12\tdie\t1\t/w\t멈춤",
		"m2\t2026-12-02T00:02:00Z\thc-lane\tclean\t13\twarn\t-\t/w\t지우기 직전 이 폴더를 쥔 프로세스가 있다 3개",
	}
	fxSweep = []string{"m2\t실패(kill): t5 x", "m2\t닫힘: t6 y", "m2\t남김(쉼 아님): t7 z", "m2\t바퀴 끝"}
	fxFails = []string{"ctl\tmerger-logs/2026-12-02-a.log\t--- FAIL: TestX (0.10s)", "ctl\tmerger-logs/2026-12-02-a.log\tpanic: boom"}
)

func fixtureLogs() string {
	var b strings.Builder
	b.WriteString("수집: 3/3대\n")
	add := func(file string, ls []string) {
		for _, l := range ls {
			m, rest, _ := strings.Cut(l, "\t")
			fmt.Fprintf(&b, "%s\t%s\t%s\n", m, file, rest)
		}
	}
	add(fEv, fxEvents)
	add(fMj, fxMerges)
	b.WriteString("m1\t" + fOps + "\t(잘림 — 앞 100바이트 건너뜀)\n")
	add(fOps, fxOps)
	add(fSw, fxSweep)
	b.WriteString("ctl\t" + fFw + "\tPR #12 열음 lane-a — https://example.invalid/12\n")
	b.WriteString("ctl\t" + fFw + "\tPR #12 착지 lane-a — Merged(병합기가 머리 가지를 착지 커밋에 둠)\n")
	b.WriteString("ctl\t" + fFw + "\t바퀴 1 — 줄 바뀜 lane-q\n")
	for _, l := range fxFails {
		b.WriteString(l + "\n")
	}
	b.WriteString("m1\t.local/share/hc-fill/gc.log\t모르는 파일 줄\n")
	return b.String()
}

// fixtureState: 이 기계 상태 표(대기열·감사·장부·일지·배포·레인 기록)
func fixtureState(t *testing.T) {
	t.Helper()
	home := os.Getenv("HOME")
	q := func(name, proj, mach, owner string) string {
		c := []string{name, proj, "/b/" + name + ".md", "-", "-", "up", mach, "t1", "-", "1796000000", "-", owner, "normal", "-", "auto", "-", "r-" + name}
		return strings.Join(c, "\t")
	}
	d := home + "/.local/share/hc-fill"
	writeFile(t, d+"/queue.tsv", q("lane-a", "projA", "m1", "tc1")+"\n"+q("lane-b", "projB", "m2", "tc2")+"\n")
	au := func(id, round, verdict, flags string) string {
		c := []string{id, "lane-a", round, "t1@1", shaA, "m1", "t1", "taken", "1", verdict, "0", "10", "1", "1", "0", flags, "-"}
		return strings.Join(c, "\t")
	}
	writeFile(t, d+"/audit.tsv", au("a1", "1", "fix", "hml=0.1.2")+"\n"+au("a2", "2", "pass", "lows,hml=0.0.1")+"\n")
	writeFile(t, d+"/landed.tsv", "#read\t1796000000\t-\nlane-a\tprojA\t1796001000\n")
	writeFile(t, home+"/.local/state/herdr-tools/journal.jsonl",
		`{"time":"2026-12-02T00:40:00Z","by":"tc1","tool":"hc-fill","action":"rm","target":"lane-z","why":"줄\n바꿈 '); DROP TABLE actions; --","result":"됨","undo":"-","state":"x"}`+"\n")
	writeFile(t, home+"/.local/state/herdr-sync/deploy.tsv", "2026-12-02T00:40:00Z\t배포\t0\t"+shaA[:12]+"\tsrc\tp12\tm1\tm1=씀 m2=같음\n")
	writeFile(t, home+"/.local/state/hc-lane/lanes.tsv", "t1\tlane-a\ttc1\tfill\n")
}

func ingestAll(t *testing.T) {
	t.Helper()
	if o, e, rc := call(t, fixtureLogs(), "ingest"); rc != 0 {
		t.Fatalf("ingest: %d %s %s", rc, o, e)
	}
	if o, e, rc := call(t, "", "ingest", "--state"); rc != 0 {
		t.Fatalf("ingest --state: %d %s %s", rc, o, e)
	}
}

// 같은 입력을 두 번 넣어도 표마다 줄 수가 같고, 잘림 줄은 빠진 구간 한 줄
func TestIngestTwiceSameCounts(t *testing.T) {
	setup(t)
	fixtureState(t)
	ingestAll(t)
	c1 := counts(t)
	want := map[string]int{"events": len(fxEvents), "merges": len(fxMerges), "ops": len(fxOps) + len(fxFails), "closes": 3, "prs": 2,
		"gaps": 1, "queue": 2, "audits": 2, "landed": 1, "actions": 1, "deploys": 1, "lanes": 1, "runs": 0}
	for k, v := range want {
		if c1[k] != v {
			t.Errorf("%s %d줄, 바람 %d", k, c1[k], v)
		}
	}
	// raw = logs의 모든 줄(첫 줄 「수집:」·잘림 줄 빼고)
	if nraw := strings.Count(fixtureLogs(), "\n") - 2; c1["raw"] != nraw {
		t.Errorf("raw %d줄, 바람 %d", c1["raw"], nraw)
	}
	o, _, _ := call(t, fixtureLogs(), "ingest")
	if !strings.Contains(o, "넣음: 새 줄 없음") {
		t.Errorf("두 번째 ingest 출력 %q", o)
	}
	call(t, "", "ingest", "--state")
	if c2 := counts(t); fmt.Sprint(c1) != fmt.Sprint(c2) {
		t.Fatalf("두 번 넣어 줄이 바뀜:\n%v\n%v", c1, c2)
	}
	if g := askJSON(t, "SELECT src, file, skipped, next FROM gaps"); len(g) != 1 || g[0]["skipped"] != "100" || !strings.Contains(g[0]["next"].(string), "느림") {
		t.Fatalf("빠진 구간 %v", g)
	}
}

// 대기열 줄이 바뀌면 새 판 한 줄(옛 판은 남음), 같은 판을 다시 보면 seen만 새로
func TestStateChangedRowOnly(t *testing.T) {
	setup(t)
	fixtureState(t)
	ingestAll(t)
	p := os.Getenv("HOME") + "/.local/share/hc-fill/queue.tsv"
	b, _ := os.ReadFile(p)
	writeFile(t, p, strings.Replace(string(b), "\tup\t", "\twait\t", 1))
	o, _, _ := call(t, "", "ingest", "--state")
	if !strings.Contains(o, "넣음: queue 1 ·") {
		t.Fatalf("바뀐 줄만: %q", o)
	}
	if r := askJSON(t, "SELECT state FROM queue WHERE name='lane-a' ORDER BY seen DESC, rowid DESC"); len(r) != 2 || r[0]["state"] != "wait" {
		t.Fatalf("대기열 판 %v", r)
	}
}

// 작은따옴표·탭·줄바꿈·NUL이 든 줄이 그대로 들어가고 SQL로 실행되지 않는다
func TestUntrustedLines(t *testing.T) {
	setup(t)
	fixtureState(t)
	evil := "x'); DROP TABLE events; --\t\"q\"\t,끝\x00널"
	in := "m9\t" + fOps + "\t2026-12-02T00:00:00Z\tt'ool\ts\t1\twarn\t-\t/c\t" + evil + "\n" +
		"m9\t.weird/'; DROP TABLE raw; --\t" + evil + "\n"
	if _, e, rc := call(t, in, "ingest"); rc != 0 {
		t.Fatal(e)
	}
	call(t, "", "ingest", "--state")
	r := askJSON(t, "SELECT tool, msg FROM ops WHERE src='m9'")
	if len(r) != 1 || r[0]["tool"] != "t'ool" || r[0]["msg"] != strings.ReplaceAll(evil, "\x00", "␀") {
		t.Fatalf("ops 줄 %q", r)
	}
	if r := askJSON(t, "SELECT file, line FROM raw WHERE src='m9' ORDER BY file"); len(r) != 2 || r[1]["file"] != ".weird/'; DROP TABLE raw; --" {
		t.Fatalf("raw 줄 %q", r)
	}
	if r := askJSON(t, "SELECT why FROM actions"); len(r) != 1 || r[0]["why"] != "줄\n바꿈 '); DROP TABLE actions; --" {
		t.Fatalf("일지 줄바꿈 %q", r)
	}
	if c := counts(t); c["events"] != 0 || c["actions"] != 1 {
		t.Fatalf("표가 그대로가 아니다: %v", c)
	}
}

// 한 번 넣기는 한 묶음 — 도중에 실패하면 아무것도 안 들어가고 종료 1
func TestIngestAtomic(t *testing.T) {
	db := setup(t)
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlRun(nil, db, []string{"CREATE TABLE merges(k TEXT PRIMARY KEY);"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, e, rc := call(t, fixtureLogs(), "ingest"); rc != 1 || !strings.Contains(e, "아무것도 안 들어감") {
		t.Fatalf("깨진 표에 넣기: %d %s", rc, e)
	}
	r := askJSON(t, "SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if len(r) != 1 || r[0]["name"] != "merges" {
		t.Fatalf("실패한 묶음이 남겼다: %v", r)
	}
}

// raw 보관: 기한 앞 줄은 지우고 뒤 줄은 둔다, 정리된 표는 안 지운다. 손잡이 설정 파일 값을 따른다
func TestRawRetention(t *testing.T) {
	setup(t)
	now := time.Now().UTC()
	ev := func(days int, lane string) string {
		return "m1\t" + fEv + "\t" + now.Add(-time.Duration(days)*24*time.Hour).Format(time.RFC3339) + "\tm1\tt1\t" + lane + "\t완료\tabcdef1\tx\t-\t-\t-\t-\t-\n"
	}
	in := ev(100, "old") + ev(80, "mid") + ev(1, "new")
	o, _, rc := call(t, in, "ingest")
	if rc != 0 || !strings.Contains(o, "지움 1") {
		t.Fatalf("기본 90일: %q", o)
	}
	if c := counts(t); c["raw"] != 2 || c["events"] != 3 {
		t.Fatalf("기본 90일 뒤 %v", c)
	}
	writeFile(t, filepath.Join(os.Getenv("HERDR_TOOLS_CONFIG"), "knobs.tsv"), "history_raw_days 50 # 시험\n")
	if o, _, _ := call(t, "", "ingest"); !strings.Contains(o, "지움 1") {
		t.Fatalf("50일: %q", o)
	}
	if r := askJSON(t, "SELECT line FROM raw"); len(r) != 1 || !strings.Contains(r[0]["line"].(string), "\tnew\t") {
		t.Fatalf("50일 뒤 raw %v", r)
	}
	if c := counts(t); c["events"] != 3 {
		t.Fatalf("정리된 표를 지웠다: %v", c)
	}
}

// ask: 쓰기·설정·점 명령·파일 쓰기 함수는 거절하고 DB는 그대로
func TestAskReadOnly(t *testing.T) {
	setup(t)
	ingestAll(t)
	before := counts(t)
	dir := t.TempDir()
	for _, s := range []string{
		"DELETE FROM events", "SELECT 1; DROP TABLE events", "WITH x AS (SELECT 1) DELETE FROM events", "UPDATE events SET lane='x'",
		"INSERT INTO runs(k,src,seen) VALUES('a','b',1)", "REPLACE INTO runs(k,src,seen) VALUES('a','b',1)", "PRAGMA user_version=3",
		"VACUUM INTO '" + dir + "/v.db'", "ATTACH '" + dir + "/a.db' AS a", ".shell touch " + dir + "/s", "SELECT 1 /* x", "SELECT 'x",
		"BEGIN", "CREATE TABLE t(a)",
	} {
		if _, e, rc := call(t, "", "ask", s); rc != 2 || !strings.Contains(e, "거절") {
			t.Errorf("%q: 종료 %d %s", s, rc, e)
		}
	}
	// 글 검사를 지나도 -safe가 파일 쓰기 함수를 막는다
	if _, _, rc := call(t, "", "ask", "SELECT writefile('"+dir+"/w', 'x')"); rc == 0 {
		t.Error("writefile이 돌았다")
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Fatalf("파일이 생겼다: %v", es)
	}
	if fmt.Sprint(counts(t)) != fmt.Sprint(before) {
		t.Fatal("DB가 바뀌었다")
	}
	// 받는 것: 글 안·주석 안 낱말, replace() 함수
	for _, s := range []string{"SELECT 'DELETE FROM x' AS a", "SELECT replace(lane,'-','_') FROM events -- DROP", "WITH x AS (SELECT 1) SELECT * FROM x",
		"/* UPDATE */ SELECT count(*) FROM merges"} {
		if _, e, rc := call(t, "", "ask", s); rc != 0 {
			t.Errorf("%q 거절됨: %s", s, e)
		}
	}
	if _, e, rc := call(t, "", "ask", "--q", "nope"); rc != 2 || !strings.Contains(e, "bounce-why") {
		t.Fatalf("모르는 이름: %d %s", rc, e)
	}
}

// 이름 붙인 질문의 결과가 원본(가짜 일지·운영 기록·쓸기 기록)을 따로 센 것과 같다
func TestNamedQueries(t *testing.T) {
	setup(t)
	fixtureState(t)
	ingestAll(t)
	cell := func(l string, i int) string { return strings.Split(l, "\t")[i] }
	tsv := func(name string) string {
		o, e, rc := call(t, "", "ask", "--q", name)
		if rc != 0 {
			t.Fatalf("%s: %s", name, e)
		}
		return o
	}
	rank := func(m map[string]int, head string) string { // 수 내림, 이름 오름
		var k []string
		for x := range m {
			k = append(k, x)
		}
		sort.Slice(k, func(i, j int) bool { return m[k[i]] > m[k[j]] || m[k[i]] == m[k[j]] && k[i] < k[j] })
		s := head + "\n"
		for _, x := range k {
			s += fmt.Sprintf("%s\t%d\n", x, m[x])
		}
		return s
	}
	bw := map[string]int{}
	day := map[string][2]int{}
	localDay := func(s string) string { // 날짜 가르기는 이 기계 시간대(sqlite3 localtime과 같은 출처 time.Local)
		x, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return x.Local().Format("2006-01-02")
	}
	for _, l := range fxMerges {
		d := localDay(cell(l, 1))
		v := day[d]
		switch cell(l, 10) {
		case "돌려보냄":
			bw[cell(l, 12)]++
			v[1]++
		case "착지":
			v[0]++
		}
		day[d] = v
	}
	if got := tsv("bounce-why"); got != rank(bw, "까닭\t수") {
		t.Errorf("bounce-why:\n%s", got)
	}
	kinds := map[string]int{}
	held := map[string]int{}
	for _, l := range fxOps {
		kinds[cell(l, 5)]++
		if strings.Contains(l, "쥔 프로세스") {
			held[cell(l, 0)]++
		}
	}
	for _, l := range fxFails {
		k := "FAIL"
		if strings.Contains(l, "panic:") {
			k = "panic"
		}
		kinds[k]++
	}
	for _, l := range fxSweep {
		if strings.HasPrefix(cell(l, 1), "실패") {
			held[cell(l, 0)]++
		}
	}
	if got := tsv("ops-kind"); got != rank(kinds, "종류\t수") {
		t.Errorf("ops-kind:\n%s", got)
	}
	if got := tsv("held"); got != rank(held, "기계\t수") {
		t.Errorf("held:\n%s", got)
	}
	ld := "날짜(이 기계 시간)\t착지\t반송\n"
	for d, v := range day {
		ld += fmt.Sprintf("%s\t%d\t%d\n", d, v[0], v[1])
	}
	if got := tsv("lands-day"); got != ld {
		t.Errorf("lands-day:\n%s\n바람:\n%s", got, ld)
	}
	lt := "프로젝트\t날짜(이 기계 시간)\t착지\t평균분\t최장분\n"
	for _, l := range fxMerges {
		if cell(l, 10) == "착지" {
			s, _ := time.Parse(time.RFC3339, cell(l, 6))
			e, _ := time.Parse(time.RFC3339, cell(l, 9))
			p := map[string]string{"lane-a": "projA", "lane-b": "projB"}[cell(l, 3)]
			m := e.Sub(s).Minutes()
			lt += fmt.Sprintf("%s\t%s\t1\t%.1f\t%.1f\n", p, localDay(cell(l, 9)), m, m)
		}
	}
	if got := tsv("land-time"); got != lt {
		t.Errorf("land-time:\n%s\n바람:\n%s", got, lt)
	}
}
