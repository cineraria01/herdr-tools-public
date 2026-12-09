package rest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	// 맥 실측(감사 L6): last_modified_time은 「2026-12-09 09:21:22.598464+00:00」 꼴(공백·T 둘 다 읽는다)
	mac := float64(time.Date(2026, 12, 9, 9, 21, 22, 598464000, time.UTC).UnixNano()) / 1e6
	for in, want := range map[string]float64{"1700000000": 1.7e12, "1700000000000": 1.7e12, "1700000000000000": 1.7e12, "2023-11-14T22:13:20Z": 1.7e12, "x": 0,
		"2026-12-09 09:21:22.598464+00:00": mac, "2026-12-09T09:21:22.598464+00:00": mac, "2026-12-09 18:21:22.598464+09:00": mac} {
		if got := agyMs(in); got != want {
			t.Errorf("agyMs(%q) = %v, 바람 %v", in, got, want)
		}
	}
}
