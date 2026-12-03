package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"herdr-tools/internal/clitest/sandbox"
)

// 이 시험 바이너리를 격리한다(임시 HOME·운영 값 지움 — docs/repo/tests.md 「시험의 집」)
func TestSandboxed(t *testing.T) { sandbox.Check(t) }

// setup: 시험마다 새 집·설정 폴더(DB 자리는 설정 키 history.db로 — 실제 길 그대로). DB 경로를 돌려준다
func setup(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	cfg := filepath.Join(home, "cfg")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(home, "db", "history.db")
	if err := os.WriteFile(filepath.Join(cfg, "config"), []byte("history.db "+db+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("HERDR_TOOLS_CONFIG", cfg)
	t.Setenv("HC_LANE_MACHINE", "ctl")
	t.Setenv("HC_FILL_DATA", "")
	t.Setenv("HERDR_TOOLS_JOURNAL", filepath.Join(home, ".local/state/herdr-tools/journal.jsonl"))
	return db
}

func call(t *testing.T, in string, args ...string) (string, string, int) {
	t.Helper()
	var o, e bytes.Buffer
	rc := run(args, strings.NewReader(in), &o, &e)
	return o.String(), e.String(), rc
}

// askJSON: ask --json의 줄들
func askJSON(t *testing.T, sql string) []map[string]any {
	t.Helper()
	o, e, rc := call(t, "", "ask", "--json", sql)
	if rc != 0 {
		t.Fatalf("ask %q: 종료 %d %s", sql, rc, e)
	}
	var r []map[string]any
	if s := strings.TrimSpace(o); s != "" {
		if err := json.Unmarshal([]byte(s), &r); err != nil {
			t.Fatalf("ask %q 출력: %v\n%s", sql, err, o)
		}
	}
	return r
}

// counts: 표마다 줄 수
func counts(t *testing.T) map[string]int {
	t.Helper()
	m := map[string]int{}
	for _, tb := range tables {
		r := askJSON(t, "SELECT count(*) AS n FROM "+tb.name)
		m[tb.name] = int(r[0]["n"].(float64))
	}
	return m
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVersionHelp(t *testing.T) {
	setup(t)
	if o, _, rc := call(t, "", "--version"); rc != 0 || o != "hc-history (Go)\n" {
		t.Fatalf("--version = %q %d", o, rc)
	}
	o, _, rc := call(t, "", "--help")
	if rc != 0 {
		t.Fatal(rc)
	}
	for _, c := range []string{"ingest", "ingest --state", "backfill", "who", "ask", "ask --q", "backup", "history.db"} {
		if !strings.Contains(o, "hc-history "+c) && !strings.Contains(o, c) {
			t.Errorf("도움말에 %q가 없다", c)
		}
	}
	for n := range namedQ {
		if !strings.Contains(o, n) {
			t.Errorf("도움말에 이름 붙인 질문 %s가 없다", n)
		}
	}
	if _, _, rc := call(t, ""); rc != 2 {
		t.Fatalf("인자 없음 종료 %d", rc)
	}
	if _, e, rc := call(t, "", "nope"); rc != 2 || !strings.Contains(e, "모르는 명령") {
		t.Fatalf("모르는 명령: %d %s", rc, e)
	}
}

// sqlite3가 없으면 한 줄 안내와 종료 2 — DB 파일도 안 만든다
func TestNoSqlite(t *testing.T) {
	db := setup(t)
	t.Setenv("PATH", t.TempDir())
	for _, a := range [][]string{{"ingest"}, {"ingest", "--state"}, {"who", "abcdef1"}, {"ask", "SELECT 1"}, {"backup"}, {"backfill"}} {
		_, e, rc := call(t, "x\ty\tz\n", a...)
		if rc != 2 || strings.Count(e, "\n") != 1 || !strings.Contains(e, "sqlite3가 없다") {
			t.Errorf("%v: 종료 %d, %q", a, rc, e)
		}
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("sqlite3 없이 DB가 생겼다: %v", err)
	}
}

// 원본 파일 이름은 hc-lane logs가 내는 글자와 같아야 표가 골라진다 — logs.go lgFiles·병합기 로그 폴더와 맞춘다
func TestLogTableMatchesLgFiles(t *testing.T) {
	b, err := os.ReadFile("../hc-lane/logs.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i, j := strings.Index(s, "var lgFiles = []string{"), strings.Index(s, "const (")
	if i < 0 || j < i {
		t.Fatal("logs.go에서 lgFiles를 못 찾음")
	}
	lg := s[i:j]
	for f := range logTable {
		if !strings.Contains(lg, strconv.Quote(f)) {
			t.Errorf("logTable %s가 hc-lane logs lgFiles에 없다", f)
		}
	}
	for _, f := range bfFiles {
		if !strings.Contains(lg, strconv.Quote(f.label)) || logTable[f.label] == "" {
			t.Errorf("backfill 파일 칸 %s가 lgFiles·logTable에 없다", f.label)
		}
	}
	if !strings.Contains(s, `lgMergerKey = "merger-logs"`) || !strings.Contains(s, `sec "merger-logs/${f##*/}"`) {
		t.Error("hc-lane logs 병합기 로그 파일 칸 꼴이 바뀌었다 — lineRows의 merger-logs/ 머리를 맞춘다")
	}
	for _, p := range []string{"'--- FAIL'", `"FAIL$tb"`, "'panic:'"} {
		if !strings.Contains(s, p) {
			t.Errorf("hc-lane logs 실패 줄 grep에 %s가 없다 — failLine을 맞춘다", p)
		}
	}
}

// 상태 표 자리는 각 도구의 규칙을 옮긴 것 — 그 도구 코드에 같은 규칙 글이 그대로 있어야 한다(바뀌면 여기서 실패: state.go를 맞춘다)
func TestStatePathsMatchTools(t *testing.T) {
	want := map[string][]string{
		"../hc-fill/main.go":         {`DATA = os.Getenv("HC_FILL_DATA")`, `DATA = HOME + "/.local/share/hc-fill"`, `DATA+"/queue.tsv"`, `DATA+"/audit.tsv"`},
		"../hc-fill/landedrec.go":    {`DATA + "/landed.tsv"`},
		"../hc-lane/common.go":       {`os.Getenv("XDG_STATE_HOME")`, `filepath.Join(os.Getenv("HOME"), ".local/state")`, `return s + "/hc-lane"`},
		"../hc-lane/launchsteps.go":  {`evdir()+"/lanes.tsv"`},
		"../hc-lane/hcx.go":          {`os.Getenv("HC_LANE_MACHINE")`, `strings.Index(h, ".")`},
		"../herdr-sync/main.go":      {`STATE = home + "/.local/state/herdr-sync"`},
		"../herdr-sync/deploylog.go": {`STATE + "/deploy.tsv"`},
	}
	for f, ws := range want {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range ws {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s에 %q가 없다 — 그 도구의 자리 규칙이 바뀌었다(cmd/hc-history state.go·main.go를 맞춘다)", f, w)
			}
		}
	}
	home := os.Getenv("HOME")
	t.Setenv("XDG_STATE_HOME", "")
	if laneState() != home+"/.local/state/hc-lane" || fillData() != home+"/.local/share/hc-fill" || syncState() != home+"/.local/state/herdr-sync" {
		t.Fatalf("기본 자리: %s %s %s", laneState(), fillData(), syncState())
	}
	t.Setenv("XDG_STATE_HOME", "/x")
	t.Setenv("HC_FILL_DATA", "/d")
	if laneState() != "/x/hc-lane" || fillData() != "/d" {
		t.Fatalf("환경 자리: %s %s", laneState(), fillData())
	}
}

// DB 자리: 설정 키가 없으면 ${XDG_DATA_HOME:-~/.local/share}/hc-history/history.db, ~/는 집
func TestDBPath(t *testing.T) {
	setup(t)
	home := os.Getenv("HOME")
	writeFile(t, filepath.Join(home, "cfg", "config"), "history.db ~/h/x.db\n")
	if p, err := dbPath(); err != nil || p != home+"/h/x.db" {
		t.Fatalf("~ 풀기: %s %v", p, err)
	}
	writeFile(t, filepath.Join(home, "cfg", "config"), "# 없음\n")
	t.Setenv("XDG_DATA_HOME", "")
	if p, _ := dbPath(); p != home+"/.local/share/hc-history/history.db" {
		t.Fatalf("기본: %s", p)
	}
	t.Setenv("XDG_DATA_HOME", "/xd")
	if p, _ := dbPath(); p != "/xd/hc-history/history.db" {
		t.Fatalf("XDG: %s", p)
	}
}

// fakeHC: hc 대역 — machine ls --json은 $FAKE_HC_ROOT/machines.json, exec --json --on <기계> … -- <명령…>은 그 기계 집
// $FAKE_HC_ROOT/<기계>를 HOME으로 명령을 돌려 hc 0.1.x 꼴 JSON(code·signal·timed_out·truncated·stdout·stderr base64)으로
const fakeHC = `#!/bin/sh
case "$1" in
machine) cat "$FAKE_HC_ROOT/machines.json"; exit 0 ;;
exec) shift; m=
  while [ "$1" != "--" ]; do case $1 in --on) m=$2; shift ;; esac; shift; done; shift
  [ "$1" = sh ] && echo "$m" >> "$FAKE_HC_ROOT/calls" # 읽기(sh 조각)만 센다 — 기계 OS 묻기(uname·cmd)는 빼고
  o=$(mktemp) e=$(mktemp)
  HOME=$FAKE_HC_ROOT/$m "$@" > "$o" 2> "$e"; rc=$?
  printf '{"code":%d,"signal":null,"timed_out":false,"truncated":false,"stdout":"%s","stderr":"%s"}\n' "$rc" "$(base64 < "$o" | tr -d '\n')" "$(base64 < "$e" | tr -d '\n')"
  rm -f "$o" "$e"; exit 0 ;;
esac
exit 2
`

// backfill: 이 기계 상태 표 + 이 기계·연결된 기계의 기록 전부(원격은 나눠 읽기), 병합기·착지 로그 실패 줄. 다시 불러도 줄이 안 늘고,
// logs로 받은 같은 줄과 한 열쇠이고, 기록 위치 파일은 그대로
func TestBackfill(t *testing.T) {
	setup(t)
	fixtureState(t)
	home := os.Getenv("HOME")
	root := t.TempDir()
	bin := t.TempDir()
	writeFile(t, bin+"/hc", fakeHC)
	if err := os.Chmod(bin+"/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_HC_ROOT", root)
	writeFile(t, root+"/machines.json", `{"machines":[{"name":"m1","state":"connected"},{"name":"ctl","state":"connected"},{"name":"m3","state":"disconnected"}]}`)
	byMach := func(ls []string, m string) string {
		s := ""
		for _, l := range ls {
			if x, rest, _ := strings.Cut(l, "\t"); x == m {
				s += rest + "\n"
			}
		}
		return s
	}
	// m1(원격): 사건·운영 기록(넘긴 .1 포함), 끝 반쪽 줄은 안 받음 / ctl(이 기계): 사건·일지·쓸기 기록·병합기 로그
	writeFile(t, root+"/m1/"+fEv, byMach(fxEvents, "m1")+"2026-12-02T09:00:00Z\tm1\tt1\tlane-x\t완료\tabc\t쓰는 중")
	writeFile(t, root+"/m1/"+fOps+".1", byMach(fxOps, "m1")[:strings.Index(byMach(fxOps, "m1"), "\n")+1])
	writeFile(t, root+"/m1/"+fOps, byMach(fxOps, "m1")[strings.Index(byMach(fxOps, "m1"), "\n")+1:])
	writeFile(t, root+"/m1/.local/state/hc-lane/land-logs/l1.log", "ok\n--- FAIL: TestL (1s)\nok\n")
	writeFile(t, home+"/"+fEv, byMach(fxEvents, "ctl"))
	writeFile(t, home+"/"+fMj, byMach(fxMerges, "ctl"))
	writeFile(t, home+"/.local/state/hc-lane/merger-logs/2026-12-02-a.log", "=== RUN TestX\n--- FAIL: TestX (0.10s)\npanic: boom\nPASS\n")
	cursor := home + "/.local/state/herdr-tools/logs-cursor.tsv"
	writeFile(t, cursor, "m1\tx\t5\n")
	old := chunk
	chunk = 50 // 나눠 읽기를 여러 번
	defer func() { chunk = old }()
	o, e, rc := call(t, "", "backfill")
	if rc != 1 || !strings.Contains(o, "m3: 연결 안 됨") || !strings.Contains(o, "ctl 상태 표: 넣음") || !strings.Contains(o, "m1: 넣음") {
		t.Fatalf("backfill: %d\n%s\n%s", rc, o, e)
	}
	c1 := counts(t)
	want := map[string]int{"events": len(fxEvents) - 1, "merges": len(fxMerges), "ops": 2 + 3, "queue": 2, "audits": 2, "actions": 1, "deploys": 1}
	for k, v := range want {
		if c1[k] != v {
			t.Errorf("%s %d줄, 바람 %d", k, c1[k], v) // 사건: m2 줄 하나는 m2를 안 읽어 없음
		}
	}
	if r := askJSON(t, "SELECT count(*) AS n FROM events WHERE lane='lane-x'"); r[0]["n"] != float64(0) {
		t.Error("끝 반쪽 줄을 받았다")
	}
	if r := askJSON(t, "SELECT tool, sub, kind FROM ops WHERE tool LIKE '%-logs' ORDER BY tool, kind"); len(r) != 3 ||
		r[0]["tool"] != "land-logs" || r[0]["sub"] != "l1.log" || r[2]["kind"] != "panic" {
		t.Errorf("실패 줄: %v", r)
	}
	b, _ := os.ReadFile(root + "/calls")
	if n := strings.Count(string(b), "m1\n"); n < 6 {
		t.Errorf("m1을 나눠 읽지 않았다(hc exec %d번)", n)
	}
	if strings.Contains(string(b), "ctl\n") {
		t.Error("이 기계를 hc exec로 또 읽었다")
	}
	call(t, "", "backfill")
	if c2 := counts(t); fmt.Sprint(c1) != fmt.Sprint(c2) {
		t.Fatalf("다시 불러 줄이 바뀜:\n%v\n%v", c1, c2)
	}
	// 같은 줄이 logs로 다시 와도 한 열쇠(표는 그대로, 새 줄만 듦)
	call(t, fixtureLogs(), "ingest")
	if c3 := counts(t); c3["merges"] != c1["merges"] || c3["events"] != len(fxEvents) {
		t.Fatalf("logs 뒤 %v", c3)
	}
	if b, _ := os.ReadFile(cursor); string(b) != "m1\tx\t5\n" {
		t.Fatalf("위치 파일이 바뀜: %q", b)
	}
}

// backup: 하루 한 번, 날짜 붙은 사본 가장 새것 7개만
func TestBackupKeep7(t *testing.T) {
	db := setup(t)
	if _, e, rc := call(t, fixtureLogs(), "ingest"); rc != 0 {
		t.Fatal(e)
	}
	for d := 1; d <= 8; d++ {
		writeFile(t, db+".2026010"+strconv.Itoa(d)+".bak", "old")
	}
	writeFile(t, db+".keep.bak", "남의 파일")
	o, e, rc := call(t, "", "backup")
	if rc != 0 || !strings.Contains(o, "사본 ") || !strings.Contains(o, "옛 사본 지움 2") {
		t.Fatalf("backup: %d %q %q", rc, o, e)
	}
	left, _ := filepath.Glob(db + ".*.bak")
	if len(left) != 8 { // 날짜 사본 7 + 남의 파일 1
		t.Fatalf("남은 사본 %v", left)
	}
	if _, err := os.Stat(db + ".20260101.bak"); !os.IsNotExist(err) {
		t.Fatal("가장 옛 사본이 남았다")
	}
	made := strings.TrimPrefix(strings.Split(o, " · ")[0], "사본 ")
	if o, _, rc := call(t, "", "backup"); rc != 0 || !strings.Contains(o, "오늘 사본이 이미 있다") {
		t.Fatalf("두 번째 backup: %q", o)
	}
	// 사본은 같은 줄이 든 DB다
	want := counts(t)["events"]
	cfg := t.TempDir()
	writeFile(t, filepath.Join(cfg, "config"), "history.db "+made+"\n")
	t.Setenv("HERDR_TOOLS_CONFIG", cfg)
	if got := counts(t)["events"]; got != want || want == 0 {
		t.Fatalf("사본 사건 %d, 원본 %d", got, want)
	}
}
