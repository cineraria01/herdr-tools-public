package rest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// agy(Antigravity) 쉼 판정(A-1): 가짜 대화 요약 DB를 시스템 sqlite3로 만들어 Of로 본다(실측 스키마의 칸만 — 2026-12-09).
// 터미널 pid 7 아래 agy 본체 pid 8이 presence/c1.lock·conversations/c1.db를 연 꼴(AgyHeld 대역)

const agySchema = `PRAGMA journal_mode=WAL;
CREATE TABLE conversation_summaries(conversation_id TEXT PRIMARY KEY, parent_conversation_id TEXT, status TEXT,
  not_fully_idle INTEGER, killed INTEGER, last_modified_time INTEGER, workspace_uris TEXT, nesting_depth INTEGER);
CREATE TABLE conversation_parents(conversation_id TEXT, parent_id TEXT);`

func agyFake(t *testing.T, sql string) {
	t.Helper()
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("이 기계에 sqlite3 없음 — agy 판정은 sqlite3 CLI로 읽는다")
	}
	dirs(t)
	d := t.TempDir()
	oD, oH := AgyDir, AgyHeld
	AgyDir = d + "/agy"
	t.Cleanup(func() { AgyDir, AgyHeld = oD, oH })
	os.MkdirAll(AgyDir+"/presence", 0o755)
	if sql != "" {
		if out, err := exec.Command(bin, AgyDir+"/conversation_summaries.db", agySchema+sql).CombinedOutput(); err != nil {
			t.Fatalf("가짜 DB: %v %s", err, out)
		}
	}
	AgyHeld = func(pids []int) map[string]bool {
		for _, p := range pids {
			if p == 8 {
				return map[string]bool{AgyDir + "/presence/c1.lock": true, AgyDir + "/conversations/c1.db": true, "/dev/null": true}
			}
		}
		return map[string]bool{}
	}
}

func agyPS() (string, bool) { return "7 1\n8 7\n9 8\n", true }

func agyOfT(held Held) Verdict {
	t := map[string]any{"pid": 7.0, "status": map[string]any{"app": "antigravity", "state": "done"}}
	return Of(t, float64(time.Now().UnixMilli()), 3.6e7, agyPS, held)
}

func row(id, parent, status string, nfi, killed int, ms int64) string {
	p := "NULL"
	if parent != "" {
		p = "'" + parent + "'"
	}
	return fmt.Sprintf(`INSERT INTO conversation_summaries VALUES('%s',%s,'%s',%d,%d,%d,'["file:///w/proj"]',0);`, id, p, status, nfi, killed, ms)
}

func TestAgyOf(t *testing.T) {
	const ms = 1_700_000_000_000
	idle, run := agyIdle, agyRunning
	for _, c := range []struct {
		name, sql string
		want      State
		sig       string
	}{
		{"쉼: IDLE·not_fully_idle 0·자식 모두 IDLE", row("c1", "", idle, 0, 0, ms) + row("k1", "c1", idle, 0, 0, ms+5), Quiet, ""},
		{"본인 RUNNING", row("c1", "", run, 0, 0, ms), Busy, "agy 대화 진행 중"},
		{"IDLE인데 not_fully_idle 1", row("c1", "", idle, 1, 0, ms), Busy, "agy 배경 작업·타이머 진행 중"},
		{"IDLE + 도는 자식(parent_conversation_id)", row("c1", "", idle, 0, 0, ms) + row("k1", "c1", run, 0, 0, ms), Busy, "agy 하위 에이전트 1개 도는 중"},
		{"IDLE + 자식 not_fully_idle(conversation_parents)", row("c1", "", idle, 0, 0, ms) + row("k2", "", idle, 1, 0, ms) +
			"INSERT INTO conversation_parents VALUES('k2','c1');", Busy, "agy 하위 에이전트 1개 도는 중"},
		{"손주 대화까지(재귀)", row("c1", "", idle, 0, 0, ms) + row("k1", "c1", idle, 0, 0, ms) + row("g1", "k1", run, 0, 0, ms), Busy, "agy 하위 에이전트 1개 도는 중"},
		{"끊긴(killed) 자식은 안 셈", row("c1", "", idle, 0, 0, ms) + row("k1", "c1", run, 0, 1, ms), Quiet, ""},
		{"남의 대화가 돌아도 안 셈", row("c1", "", idle, 0, 0, ms) + row("o1", "", run, 0, 0, ms), Quiet, ""},
		{"요약에 그 대화 없음", row("o1", "", idle, 0, 0, ms), Unknown, "agy 대화 요약에 그 대화(c1) 없음 — 못 읽음"},
		{"모르는 상태(곧 풀리는 모름 — 감사 M3)", row("c1", "", "CASCADE_RUN_STATUS_X", 0, 0, ms), Unknown, "agy 대화 상태 못 읽음(CASCADE_RUN_STATUS_X)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			agyFake(t, c.sql)
			v := agyOfT(nil)
			if v.State != c.want || v.Sig != c.sig || v.Sid != "c1" {
				t.Fatalf("%+v, 바람 %v %q", v, c.want, c.sig)
			}
			if c.want == Unknown && !v.Passing() { // 자료로 못 가른 모름은 모두 곧 풀리는 모름(쓰는 쪽이 닫지 않고 미룬다)
				t.Fatalf("모름은 Passing이어야: %+v", v)
			}
			if c.want == Quiet && v.Last < ms {
				t.Fatalf("Last = 대화 요약 가장 늦은 시각(ms): %v", v.Last)
			}
		})
	}
}

// 배경 명령 로그(brain/<id>/.system_generated/tasks/*.log): 살아 있는 프로세스가 쥐면 활동, 아니면 쉼, 쥔 것을 못 읽으면 모름
func TestAgyOfTasks(t *testing.T) {
	agyFake(t, row("c1", "", agyIdle, 0, 0, 1_700_000_000_000)+row("k1", "c1", agyIdle, 0, 0, 1_700_000_000_000))
	dir := AgyDir + "/brain/k1/.system_generated/tasks"
	os.MkdirAll(dir, 0o755)
	os.WriteFile(dir+"/t1.log", []byte("x"), 0o644)
	os.WriteFile(dir+"/t2.log", []byte("x"), 0o644)
	rp, _ := filepath.EvalSymlinks(dir + "/t1.log")
	if v := agyOfT(func() map[string]bool { return map[string]bool{rp: true} }); v.State != Busy || v.Sig != "agy 배경 명령 1개 도는 중" {
		t.Fatalf("쥔 배경 로그 = 활동: %+v", v)
	}
	if v := agyOfT(func() map[string]bool { return map[string]bool{} }); v.State != Quiet || v.Last < float64(time.Now().Add(-time.Minute).UnixMilli()) {
		t.Fatalf("안 쥔 로그 = 쉼(마지막 활동은 로그 수정 시각): %+v", v)
	}
	if v := agyOfT(nil); v.State != Unknown || !v.Passing() {
		t.Fatalf("쥔 것을 못 읽음 = 곧 풀리는 모름: %+v", v)
	}
}

// 마지막 활동(감사 L6): WAL DB는 체크포인트 전까지 conversations/<id>.db-wal만 바뀐다 — 그 수정 시각도 Last에
func TestAgyOfLastWal(t *testing.T) {
	agyFake(t, row("c1", "", agyIdle, 0, 0, 1_700_000_000_000))
	os.MkdirAll(AgyDir+"/conversations", 0o755)
	old := time.Now().Add(-time.Hour)
	os.WriteFile(AgyDir+"/conversations/c1.db", nil, 0o644)
	os.Chtimes(AgyDir+"/conversations/c1.db", old, old)
	os.WriteFile(AgyDir+"/conversations/c1.db-wal", nil, 0o644)
	if v := agyOfT(nil); v.State != Quiet || v.Last < float64(time.Now().Add(-time.Minute).UnixMilli()) {
		t.Fatalf("-wal 수정 시각이 마지막 활동: %+v (db %v)", v, float64(old.UnixMilli()))
	}
}

// 멈춤 감지(hc-fill hang)용 갈래: 주 대화 진행만이면 배경 아님, 배경 명령·타이머·하위 에이전트가 함께 보이면 배경(진행 중이어도 센다)
func TestAgyBackground(t *testing.T) {
	const ms = 1_700_000_000_000
	agyFake(t, row("c1", "", agyRunning, 0, 0, ms))
	if v := agyOfT(nil); v.State != Busy || v.Sig != AgyWhyRun || AgyBackground(v) {
		t.Fatalf("진행만 = 배경 아님(쥔 것을 못 읽어도 활동): %+v", v)
	}
	dir := AgyDir + "/brain/c1/.system_generated/tasks"
	os.MkdirAll(dir, 0o755)
	os.WriteFile(dir+"/t1.log", nil, 0o644)
	rp, _ := filepath.EvalSymlinks(dir + "/t1.log")
	v := agyOfT(func() map[string]bool { return map[string]bool{rp: true} })
	if v.Sig != AgyWhyRun+" · agy 배경 명령 1개 도는 중" || !AgyBackground(v) || !AgyBackground(Parse(Line(v), 0)) {
		t.Fatalf("진행 + 배경 명령 = 배경(다른 기계 답도): %+v", v)
	}
	agyFake(t, row("c1", "", agyRunning, 1, 0, ms))
	if v := agyOfT(nil); v.Sig != AgyWhyRun+" · "+AgyWhyBg || !AgyBackground(v) {
		t.Fatalf("진행 + 타이머: %+v", v)
	}
	if AgyBackground(Verdict{State: Quiet, Sig: AgyWhyBg}) {
		t.Fatal("쉼은 배경 아님")
	}
}

// 자료가 없거나 읽기가 실패하면 모름 — 곧 풀리는 모름(Passing)이라 쓰는 쪽이 닫지 않고 미룬다(오종료 방지)
func TestAgyOfUnknown(t *testing.T) {
	ok := row("c1", "", agyIdle, 0, 0, 1)
	for _, c := range []struct {
		name string
		prep func()
		ps   PS
	}{
		{"DB 없음", func() { os.Remove(AgyDir + "/conversation_summaries.db") }, agyPS},
		{"DB 손상", func() { os.WriteFile(AgyDir+"/conversation_summaries.db", []byte("garbage, not sqlite"), 0o644) }, agyPS},
		{"스키마 다름(conversation_parents 없음)", func() {
			db := AgyDir + "/conversation_summaries.db"
			os.Remove(db)
			exec.Command("sqlite3", db, "CREATE TABLE conversation_summaries(conversation_id TEXT, status TEXT);").Run()
		}, agyPS},
		{"그 터미널이 연 대화 없음", func() { AgyHeld = func([]int) map[string]bool { return map[string]bool{} } }, agyPS},
		{"연 파일 못 읽음", func() { AgyHeld = func([]int) map[string]bool { return nil } }, agyPS},
		{"ps 실패", func() {}, func() (string, bool) { return "", false }},
		{"sqlite3 없음", func() { t.Setenv("PATH", t.TempDir()) }, agyPS},
	} {
		t.Run(c.name, func(t *testing.T) {
			agyFake(t, ok)
			c.prep()
			v := Of(map[string]any{"pid": 7.0, "status": map[string]any{"app": "antigravity"}}, 0, 3.6e7, c.ps, nil)
			if v.State != Unknown || !v.Passing() {
				t.Fatalf("모름(곧 풀림)이어야: %+v", v)
			}
		})
	}
}

// agyHeldOS(실물): 이 시험이 띄운 프로세스 하나가 연 파일을 그 pid로 읽는다(리눅스 /proc/<pid>/fd, 맥 lsof -p). 띄운 그 pid만 끈다
func TestAgyHeldOS(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "presence-x.lock")
	os.WriteFile(f, nil, 0o644)
	c := exec.Command("sh", "-c", `exec 3<"$1"; echo up; exec sleep 30`, "_", f)
	out, _ := c.StdoutPipe()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	buf := make([]byte, 3)
	out.Read(buf) // fd 3을 연 뒤
	real, _ := filepath.EvalSymlinks(f)
	if m := agyHeldOS([]int{c.Process.Pid}); m == nil || !m[real] {
		t.Fatalf("그 pid가 연 파일이 보여야: %v", m)
	}
	if m := agyHeldOS([]int{os.Getpid()}); m == nil || m[real] {
		t.Fatalf("다른 pid에는 없어야: %v", m != nil)
	}
}

func TestIsAgyAndPick(t *testing.T) {
	for app, want := range map[string]bool{"antigravity": true, "Antigravity": true, "agy": true, "claude-code": false, "codex": false, "": false} {
		if IsAgy(app) != want {
			t.Errorf("IsAgy(%q) != %v", app, want)
		}
	}
	rows := [][]string{
		{"new", `["file:///w/proj-b"]`},
		{"bad id/../x", `["file:///w/proj"]`},
		{"mid", `["file:///w/proj"]`},
		{"old", `["file:///w/proj"]`},
	}
	if got := AgyPick(rows, "/w/proj"); got != "mid" {
		t.Fatalf("AgyPick: 경로가 온전히 든 가장 새 것(/w/proj-b는 아님): %q", got)
	}
	if got := AgyPick(rows[:1], "/w/proj"); got != "" {
		t.Fatalf("AgyPick: 없으면 빈 값: %q", got)
	}
	// 결함 9426edbe3fce: 끝 경계는 「경로가 끝났다」는 구분자 허용 목록 — 비-ASCII·%-인코딩 형제 폴더는 같은 폴더가 아니다.
	// 하위 폴더(/w/app/foo/sub)는 옛 뜻 그대로 그 폴더의 대화로 친다
	for uri, want := range map[string]bool{
		`["file:///w/app/foo가"]`: false, `["file:///w/app/foo_한글"]`: false, `["file:///w/app/foo%EA%B0%80"]`: false,
		`["file:///w/app/fooé"]`: false, `["file:///w/app/foo-b"]`: false, `["file:///w/app/foo.wt"]`: false,
		`["file:///w/app/foo"]`: true, `["file:///w/app/foo/sub"]`: true, `["file:///w/app/foo", "file:///x"]`: true,
		`file:///w/app/foo`: true, `["file:///w/app/foo?x=1"]`: true, `["file:///w/app/foo#h"]`: true,
		`["file:///w/app/foo가", "file:///w/app/foo"]`: true, `[ "file:///w/app/foo\"]`: true,
	} {
		if got := AgyPick([][]string{{"c1", uri}}, "/w/app/foo") == "c1"; got != want {
			t.Errorf("AgyPick(%s, /w/app/foo) 맞음 = %v, 바람 %v", uri, got, want)
		}
	}
	// 감사 atps4rc-nii363 낮음 3: 앞 경계도 허용 목록 — 남의 상위 폴더 아래 같은 이름(/x/w/proj)은 다른 폴더다
	for uri, want := range map[string]bool{
		`["file:///x/w/proj"]`: false, `["file:///xw/proj"]`: false, `["file:///w/proj"]`: true, `["/w/proj"]`: true,
		`/w/proj`: true, `['/w/proj']`: true, `{"a": /w/proj}`: true, `(/w/proj)`: true, `[x,/w/proj]`: true,
		`["file:///x/w/proj", "file:///w/proj"]`: true, `["file:///x/w/proj", "file:///w/proj-b"]`: false,
	} {
		if got := AgyPick([][]string{{"c1", uri}}, "/w/proj") == "c1"; got != want {
			t.Errorf("AgyPick(%s, /w/proj) 맞음 = %v, 바람 %v", uri, got, want)
		}
	}
	// 맥 실측(감사 L6): last_modified_time은 「2026-12-09 09:21:22.598464+00:00」 꼴(공백·T 둘 다 읽는다)
	mac := float64(time.Date(2026, 12, 9, 9, 21, 22, 598464000, time.UTC).UnixNano()) / 1e6
	for in, want := range map[string]float64{"1700000000": 1.7e12, "1700000000000": 1.7e12, "1700000000000000": 1.7e12, "2023-11-14T22:13:20Z": 1.7e12, "x": 0,
		"2026-12-09 09:21:22.598464+00:00": mac, "2026-12-09T09:21:22.598464+00:00": mac, "2026-12-09 18:21:22.598464+09:00": mac} {
		if got := agyMs(in); got != want {
			t.Errorf("agyMs(%q) = %v, 바람 %v", in, got, want)
		}
	}
}

// 감사 atps4rc-nii363 낮음 3: 남의 상위 폴더 아래 같은 이름(file:///x/w/proj) 대화가 LIMIT 50을 넘게 더 새로 쌓여도 앞 경계 거르기가
// SQL 안에서 먼저 돌아 진짜 file:///w/proj를 놓치지 않는다. 한 칸에 앞만 맞는 경로와 뒤만 맞는 경로가 따로 든 줄도 SQL이 거른다
func TestAgyTopSQLFrontBoundary(t *testing.T) {
	var b strings.Builder
	b.WriteString(`INSERT INTO conversation_summaries VALUES('c-real',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,100,'["file:///w/proj"]',0);`)
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, `INSERT INTO conversation_summaries VALUES('c-up%d',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,%d,'["file:///x/w/proj"]',0);`, i, 1000+i)
		fmt.Fprintf(&b, `INSERT INTO conversation_summaries VALUES('c-mix%d',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,%d,'["file:///x/w/proj", "file:///w/proj-b"]',0);`, i, 2000+i)
	}
	agyFake(t, b.String())
	rows, err := AgyQuery(AgyTopSQL("/w/proj"))
	if err != nil {
		t.Fatalf("AgyQuery: %v", err)
	}
	if got := AgyPick(rows, "/w/proj"); got != "c-real" {
		t.Fatalf("앞·뒤 경계에 안 맞는 120줄이 더 새로워도 진짜 대화: %q (줄 %d개)", got, len(rows))
	}
	if len(rows) != 1 {
		t.Fatalf("SQL이 앞·뒤 경계를 한 자리에서 함께 걸러 진짜 한 줄만: %d줄", len(rows))
	}
}

// AgyTopSQL(SQL 거르기)과 AgyPick(Go 거르기)이 같은 경계 규칙: 줄마다 SQL이 남긴 것 = AgyPick이 고르는 것
func TestAgyTopSQLMatchesPick(t *testing.T) {
	uris := []string{
		`["file:///w/proj"]`, `["/w/proj"]`, `/w/proj`, `['/w/proj']`, `(/w/proj)`, `{"a": /w/proj}`, `[x,/w/proj]`,
		`["file:///w/proj/sub"]`, `["file:///w/proj?x=1"]`, `["file:///w/proj#h"]`, `["file:///w/proj", "file:///x"]`,
		`["file:///x/w/proj"]`, `["file:///xw/proj"]`, `["file:///w/proj-b"]`, `["file:///w/proj가"]`, `["file:///w/proj.wt"]`,
		`["file:///x/w/proj", "file:///w/proj"]`, `["file:///x/w/proj", "file:///w/proj-b"]`, "[\t/w/proj\n]",
	}
	var b strings.Builder
	for i, u := range uris {
		fmt.Fprintf(&b, "INSERT INTO conversation_summaries VALUES('c%d',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,%d,'%s',0);", i, i, strings.ReplaceAll(u, "'", "''"))
	}
	agyFake(t, b.String())
	rows, err := AgyQuery(AgyTopSQL("/w/proj"))
	if err != nil {
		t.Fatalf("AgyQuery: %v", err)
	}
	got := map[string]bool{}
	for _, r := range rows {
		got[r[0]] = true
	}
	for i, u := range uris {
		id := fmt.Sprintf("c%d", i)
		if want := AgyPick([][]string{{id, u}}, "/w/proj") == id; got[id] != want {
			t.Errorf("%s: SQL 남김 = %v, AgyPick = %v", u, got[id], want)
		}
	}
}

// 체크포인트가 끝나 -wal·-shm이 없는 WAL DB 실물 회귀 시험: macOS Apple sqlite3 3.54.0에서 -readonly 일반 경로가
// unable to open database file (14)로 실패하던 장애와 특수문자 경로 URI 폴백·사이드카 미생성을 검증
func TestAgyWalCheckpointed(t *testing.T) {
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("이 기계에 sqlite3 없음 — agy 판정은 sqlite3 CLI로 읽는다")
	}
	const ms = 1_700_000_000_000
	for _, c := range []struct {
		name, sub string
	}{
		{"기본 경로", "agy"},
		{"특수문자 경로", "dir with space %50 #hash ?q"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dirs(t)
			oD, oH := AgyDir, AgyHeld
			AgyDir = filepath.Join(t.TempDir(), c.sub)
			t.Cleanup(func() { AgyDir, AgyHeld = oD, oH })
			if err := os.MkdirAll(filepath.Join(AgyDir, "presence"), 0o755); err != nil {
				t.Fatalf("폴더 생성: %v", err)
			}
			db := filepath.Join(AgyDir, "conversation_summaries.db")
			if out, err := exec.Command(bin, db, agySchema+row("c1", "", agyIdle, 0, 0, ms)).CombinedOutput(); err != nil {
				t.Fatalf("가짜 DB 생성: %v %s", err, out)
			}
			if out, err := exec.Command(bin, db, "PRAGMA wal_checkpoint(TRUNCATE);").CombinedOutput(); err != nil {
				t.Fatalf("WAL 체크포인트: %v %s", err, out)
			}
			for _, suf := range []string{"-wal", "-shm"} {
				if err := os.Remove(db + suf); err != nil && !os.IsNotExist(err) {
					t.Fatalf("%s 삭제: %v", suf, err)
				}
				if _, err := os.Stat(db + suf); !os.IsNotExist(err) {
					t.Fatalf("조회 전 %s가 없어야 함: err=%v", suf, err)
				}
			}
			AgyHeld = func(pids []int) map[string]bool {
				for _, p := range pids {
					if p == 8 {
						return map[string]bool{
							filepath.Join(AgyDir, "presence", "c1.lock"):    true,
							filepath.Join(AgyDir, "conversations", "c1.db"): true,
							"/dev/null": true,
						}
					}
				}
				return map[string]bool{}
			}
			rows, err := AgyQuery(agyTreeSQL([]string{"c1"}))
			if err != nil {
				t.Errorf("AgyQuery 실패: %v", err)
			} else if len(rows) != 1 || len(rows[0]) != 7 || rows[0][0] != "c1" || rows[0][3] != agyIdle {
				t.Errorf("AgyQuery 결과 다름: %v", rows)
			}
			v := agyOfT(nil)
			if v.State != Quiet || v.Sid != "c1" || v.Last < ms {
				t.Errorf("agyOf 판정 다름: %+v, 바람 Quiet Sid=c1 Last>=%d", v, ms)
			}
			for _, suf := range []string{"-wal", "-shm"} {
				if _, err := os.Stat(db + suf); !os.IsNotExist(err) {
					t.Errorf("조회 뒤 %s가 새로 생기면 안 됨: err=%v", suf, err)
				}
			}
		})
	}
}

// OS 무관 가짜 sqlite3로 AgyQuery의 immutable=1 폴백·사이드카 존재 시 차단·TOCTOU 재시도 전 분기 검증
func TestAgyQueryImmutableBranches(t *testing.T) {
	setup := func(t *testing.T, sub, body string) (string, string) {
		t.Helper()
		dirs(t)
		root := t.TempDir()
		oD := AgyDir
		AgyDir = filepath.Join(root, sub)
		t.Cleanup(func() { AgyDir = oD })
		if err := os.MkdirAll(AgyDir, 0o755); err != nil {
			t.Fatalf("폴더 생성: %v", err)
		}
		db := filepath.Join(AgyDir, "conversation_summaries.db")
		if err := os.WriteFile(db, []byte("fake-db"), 0o644); err != nil {
			t.Fatalf("가짜 DB 파일: %v", err)
		}
		binDir := filepath.Join(root, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatalf("bin 폴더: %v", err)
		}
		logPath := filepath.Join(root, "calls.log")
		cntPath := filepath.Join(root, "calls.cnt")
		script := "#!/bin/sh\n" +
			"n=0\n" +
			"if [ -f \"$FAKE_CNT\" ]; then read n < \"$FAKE_CNT\"; fi\n" +
			"n=$((n + 1))\n" +
			"printf '%s\\n' \"$n\" > \"$FAKE_CNT\"\n" +
			"for a in \"$@\"; do printf '%s\\037' \"$a\" >> \"$FAKE_LOG\"; done\n" +
			"printf '\\n' >> \"$FAKE_LOG\"\n" +
			body + "\n"
		if err := os.WriteFile(filepath.Join(binDir, "sqlite3"), []byte(script), 0o755); err != nil {
			t.Fatalf("가짜 sqlite3: %v", err)
		}
		t.Setenv("FAKE_LOG", logPath)
		t.Setenv("FAKE_CNT", cntPath)
		t.Setenv("FAKE_DB", db)
		t.Setenv("PATH", binDir)
		return db, logPath
	}
	readCalls := func(t *testing.T, logPath string) [][]string {
		t.Helper()
		b, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatalf("호출 기록 읽기: %v", err)
		}
		var calls [][]string
		for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
			if l == "" {
				continue
			}
			calls = append(calls, strings.Split(strings.TrimSuffix(l, "\x1f"), "\x1f"))
		}
		return calls
	}
	wantURI := func(db string) string {
		esc := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(db)
		return "file:" + esc + "?mode=ro&immutable=1"
	}

	// 사이드카가 없으면 일반 -readonly를 거치지 않는다 — 리눅스 sqlite3는 일반 열기에서 -wal·-shm을 새로 만든다
	t.Run("사이드카 없음→처음부터 immutable 한 번", func(t *testing.T) {
		db, logPath := setup(t, "dir with space %50 #hash ?q", `
printf 'c1\tok\n'
`)
		rows, err := AgyQuery("SELECT 1;")
		if err != nil {
			t.Fatalf("immutable 조회 성공이어야 함: %v", err)
		}
		if len(rows) != 1 || !slices.Equal(rows[0], []string{"c1", "ok"}) {
			t.Fatalf("조회 결과 다름: %v", rows)
		}
		calls := readCalls(t, logPath)
		uri := wantURI(db)
		if !strings.Contains(uri, "dir with space %2550 %23hash %3Fq/conversation_summaries.db?mode=ro&immutable=1") {
			t.Fatalf("기대 URI 구성 확인 실패: %q", uri)
		}
		if want := append(AgyFlags(), uri, "SELECT 1;"); len(calls) != 1 || !slices.Equal(calls[0], want) {
			t.Fatalf("immutable 한 번이어야 함:\n got: %q\nwant: %q", calls, want)
		}
	})

	// 처음에 -wal이 있어 일반으로 읽다 실패했는데 그사이 체크포인트로 둘 다 사라졌으면 immutable로
	t.Run("사이드카 있음·일반 실패 중 체크포인트→immutable 폴백", func(t *testing.T) {
		db, logPath := setup(t, "agy", `
if [ "$n" -eq 1 ]; then command -p rm -f "${FAKE_DB}-wal"; exit 1; fi
printf 'c1\tok\n'
`)
		if err := os.WriteFile(db+"-wal", nil, 0o644); err != nil {
			t.Fatalf("-wal 생성: %v", err)
		}
		rows, err := AgyQuery("SELECT 1;")
		if err != nil || len(rows) != 1 || !slices.Equal(rows[0], []string{"c1", "ok"}) {
			t.Fatalf("폴백 성공이어야 함: rows=%v err=%v", rows, err)
		}
		calls := readCalls(t, logPath)
		if len(calls) != 2 || !slices.Equal(calls[0], append(AgyFlags(), db, "SELECT 1;")) ||
			!slices.Equal(calls[1], append(AgyFlags(), wantURI(db), "SELECT 1;")) {
			t.Fatalf("일반 → immutable 차례여야 함: %q", calls)
		}
	})

	t.Run("사이드카 있음·일반 성공→한 번", func(t *testing.T) {
		db, logPath := setup(t, "agy", `
printf 'c1\tok\n'
`)
		if err := os.WriteFile(db+"-shm", nil, 0o644); err != nil {
			t.Fatalf("-shm 생성: %v", err)
		}
		if rows, err := AgyQuery("SELECT 1;"); err != nil || len(rows) != 1 {
			t.Fatalf("일반 조회 성공이어야 함: rows=%v err=%v", rows, err)
		}
		if calls := readCalls(t, logPath); len(calls) != 1 || !slices.Equal(calls[0], append(AgyFlags(), db, "SELECT 1;")) {
			t.Fatalf("일반 한 번이어야 함: %q", calls)
		}
	})

	for _, suf := range []string{"-wal", "-shm"} {
		t.Run("1차 실패·"+suf+" 존재→immutable 미호출", func(t *testing.T) {
			db, logPath := setup(t, "agy", `
if [ "$n" -eq 1 ]; then exit 1; fi
printf 'stale\n'
`)
			if err := os.WriteFile(db+suf, nil, 0o644); err != nil {
				t.Fatalf("%s 생성: %v", suf, err)
			}
			rows, err := AgyQuery("SELECT 1;")
			if err == nil || !strings.Contains(err.Error(), "sqlite3 실패(종료 1)") || rows != nil {
				t.Fatalf("오류 반환이어야 함: rows=%v err=%v", rows, err)
			}
			calls := readCalls(t, logPath)
			if len(calls) != 1 {
				t.Fatalf("%s 존재 시 immutable 호출 금지(호출 1회여야 함): %d (%v)", suf, len(calls), calls)
			}
		})
	}

	t.Run("immutable 도중 -wal 생성(TOCTOU)→stale 폐기 후 일반 재시도", func(t *testing.T) {
		db, logPath := setup(t, "agy", `
if [ "$n" -eq 1 ]; then
  : > "${FAKE_DB}-wal"
  printf 'stale\n'
  exit 0
fi
printf 'fresh\n'
`)
		rows, err := AgyQuery("SELECT 1;")
		if err != nil {
			t.Fatalf("일반 재시도 성공이어야 함: %v", err)
		}
		if len(rows) != 1 || !slices.Equal(rows[0], []string{"fresh"}) {
			t.Fatalf("stale 버리고 fresh 반환해야 함: %v", rows)
		}
		calls := readCalls(t, logPath)
		if len(calls) != 2 || !slices.Equal(calls[0], append(AgyFlags(), wantURI(db), "SELECT 1;")) ||
			!slices.Equal(calls[1], append(AgyFlags(), db, "SELECT 1;")) {
			t.Fatalf("immutable → 일반 차례여야 함: %q", calls)
		}
	})

	t.Run("immutable 도중 -shm 생성(TOCTOU)·일반 실패→stale 미반환 오류", func(t *testing.T) {
		db, logPath := setup(t, "agy", `
if [ "$n" -eq 1 ]; then
  : > "${FAKE_DB}-shm"
  printf 'stale\n'
  exit 0
fi
exit 5
`)
		rows, err := AgyQuery("SELECT 1;")
		if err == nil || !strings.Contains(err.Error(), "sqlite3 실패(종료 5)") || rows != nil {
			t.Fatalf("일반 재시도 실패 오류 반환이어야 함: rows=%v err=%v", rows, err)
		}
		calls := readCalls(t, logPath)
		if len(calls) != 2 || !slices.Equal(calls[1], append(AgyFlags(), db, "SELECT 1;")) {
			t.Fatalf("일반 재시도 기록 다름: %v", calls)
		}
	})
}
