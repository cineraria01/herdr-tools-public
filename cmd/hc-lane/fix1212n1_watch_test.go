package main

// ht-audit-fix-1212 N1 — watch 쪽:
// C: 지휘 에이전트가 잠깐 끝나 대화형 셸만 남으면 watch가 끝나(종료 0) 에이전트가 돌아와도 다시 안 떴다 — 이제 보내지 않고 기다리다 돌아오면
// 이어 보낸다(끝내는 것은 그 상태가 lane.watch_idle 넘게 이어질 때). D: 직접 hc-lane send의 「보류」와 같은 받는 쪽 판정.
// E: hc send 실패 까닭이 어디에도 안 남았다 — watch.log에 까닭 한 줄(실패가 이어지는 동안 같은 까닭은 한 번), 다시 되면 한 줄.
// L4: wait가 커서를 먼저 쓰고 출력을 나중에 해, 출력 중 죽으면(SIGPIPE) 사건이 wait·watch 모두에서 사라졌다.
// L5: 새 판 exec 사이 커널 잠금이 잠깐 풀려, 같은 --to로 막 뜬 watch와 넘겨받는 watch가 둘 다 종료 75로 끝날 수 있었다.

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/lockx"
)

type n1Run struct {
	cmd  *exec.Cmd
	d    string
	done chan error
}

func (w *n1Run) file(rel string) string { b, _ := os.ReadFile(w.d + "/" + rel); return string(b) }

func (w *n1Run) exited() bool {
	select {
	case err := <-w.done:
		w.done <- err
		return true
	default:
		return false
	}
}

// n1StartWatch: 가짜 hc(get은 $D/body, send는 $D/sendfail이 있으면 그 글로 실패)로 watch --to <견본 주소>
func n1StartWatch(t *testing.T, bin string, body []byte, env ...string) *n1Run {
	t.Helper()
	d := t.TempDir()
	tm, _, err := parseSample(t, body)
	if err != nil {
		t.Fatal(err)
	}
	fake := `#!/bin/sh
case $1 in
get) cat "$D/body"; exit 0 ;;
ls) echo '{"machines":[],"terminals":[]}'; exit 0 ;;
send) if [ -f "$D/sendfail" ]; then cat "$D/sendfail" >&2; exit 1; fi; printf '%s\t%s\n' "$2" "$3" >>"$D/send"; exit 0 ;;
esac
exit 0
`
	os.MkdirAll(d+"/bin", 0o777)
	os.WriteFile(d+"/bin/hc", []byte(fake), 0o755)
	os.WriteFile(d+"/body", body, 0o644)
	ed := d + "/st/hc-lane"
	os.MkdirAll(ed, 0o777)
	nm := tm.Name
	if nm == "" {
		nm = "-"
	}
	a := tm.Address
	os.WriteFile(ed+"/coord."+ckey(a), []byte(a+tab+strconv.Itoa(tm.PID)+tab+nm+tab+"0\n"), 0o600)
	os.WriteFile(ed+"/events.tsv", []byte(evLine("lane-x")), 0o644)
	c := exec.Command(bin, "watch", "--to", a)
	ef, err := os.Create(d + "/stderr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ef.Close() })
	c.Stderr = ef
	c.Env = append([]string{"PATH=" + d + "/bin:/usr/bin:/bin", "HOME=" + d, "XDG_STATE_HOME=" + d + "/st", "D=" + d, "HC_FILL_DATA=" + d + "/fill",
		"HC_LANE_WAIT_TICK=1", "HC_LANE_WATCH_HOLD_MAX=2"}, env...)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	w := &n1Run{cmd: c, d: d, done: make(chan error, 1)}
	go func() { w.done <- c.Wait() }()
	t.Cleanup(func() { c.Process.Kill(); <-w.done })
	return w
}

// C·D: 셸만 남음 → 보내지 않고 끝내지도 않음(watch.log에 기다림 한 줄) → 에이전트가 돌아오면 그 사건을 보낸다. 셸만 남음이 lane.watch_idle 넘게
// 이어지면 그때 끝냄(에이전트 없음)
func TestN1WatchWaitsForAgent(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 watch를 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	w := n1StartWatch(t, bin, agentSample(t, "2-shell-agent-exited"), "HC_LANE_WATCH_IDLE=600")
	time.Sleep(4 * time.Second)
	if w.exited() {
		t.Fatalf("셸만 남은 지휘에 watch가 끝났다: %s", w.file("st/hc-lane/watch.log"))
	}
	if s := w.file("send"); s != "" {
		t.Fatalf("셸 프롬프트에 붙여 넣었다: %q", s)
	}
	if l := w.file("st/hc-lane/watch.log"); strings.Count(l, "에이전트가 돌아오기를 기다린다") != 1 {
		t.Errorf("기다림 한 줄(한 번만): %q", l)
	}
	back := agentEdit(t, agentSample(t, "2-shell-agent-exited"), map[string]any{ // 같은 셸(pid·이름)에서 에이전트를 다시 띄움
		"foreground": map[string]any{"pid": 7, "argv": []string{"node", "agent"}}, "status": map[string]any{"app": "x", "state": "idle"}})
	os.WriteFile(w.d+"/body", back, 0o644)
	waitFor(t, "에이전트가 돌아와 보냄", func() bool { return strings.Contains(w.file("send"), "lane-x 완료") })
	if l := w.file("st/hc-lane/watch.log"); !strings.Contains(l, "에이전트 돌아옴") {
		t.Errorf("돌아옴 한 줄: %q", l)
	}
	// 끝내는 상한: 셸만 남음이 lane.watch_idle(시험 초) 넘게
	w2 := n1StartWatch(t, bin, agentSample(t, "v22-shell-agent-exited"), "HC_LANE_WATCH_IDLE=3")
	waitFor(t, "상한 뒤 끝냄", w2.exited)
	if l := w2.file("st/hc-lane/watch.log"); !strings.Contains(l, "끝냄(에이전트 없음)") || w2.file("send") != "" {
		t.Errorf("상한 뒤 끝냄(에이전트 없음), 보낸 것 없음: %q %q", l, w2.file("send"))
	}
}

// E: hc send 실패 까닭이 watch.log에 남는다(이어지는 같은 까닭은 한 번), 다시 되면 한 줄 — 사건은 다음 바퀴에 다시(커서에 안 적힘)
func TestN1WatchSendFailWhy(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 watch를 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	w := n1StartWatch(t, bin, agentSample(t, "4-shell-agent-idle"), "HC_LANE_WATCH_IDLE=600")
	os.WriteFile(w.d+"/sendfail", []byte("error: target is blocked (example)\n"), 0o644)
	waitFor(t, "실패 까닭 기록", func() bool { return strings.Contains(w.file("st/hc-lane/watch.log"), "target is blocked") })
	time.Sleep(3 * time.Second)
	if n := strings.Count(w.file("st/hc-lane/watch.log"), "target is blocked"); n != 1 {
		t.Errorf("같은 까닭은 한 번: %d줄", n)
	}
	os.Remove(w.d + "/sendfail")
	waitFor(t, "다시 보냄", func() bool { return strings.Contains(w.file("send"), "lane-x 완료") })
	if l := w.file("st/hc-lane/watch.log"); !strings.Contains(l, "다시 됨 — ") {
		t.Errorf("다시 됨 한 줄: %q", l)
	}
}

// L4: wait 출력이 죽으면(SIGPIPE — 읽는 쪽이 닫힌 관) 커서·공용 보냄 기록에 안 적혀 다음 wait가 그 사건을 다시 받는다
func TestN1WaitPrintBeforeCursor(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 wait를 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	d := t.TempDir()
	os.MkdirAll(d+"/bin", 0o777)
	os.WriteFile(d+"/bin/hc", []byte("#!/bin/sh\ncase $1 in ls) echo '{\"terminals\":[]}';; esac\nexit 0\n"), 0o755)
	ed := d + "/st/hc-lane"
	os.MkdirAll(ed, 0o777)
	os.WriteFile(ed+"/events.tsv", []byte(evLine("lane-w")), 0o644)
	r, wp, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	c := exec.Command(bin, "wait", "--all", "--timeout", "1")
	c.Stdout = wp
	c.Env = []string{"PATH=" + d + "/bin:/usr/bin:/bin", "HOME=" + d, "XDG_STATE_HOME=" + d + "/st", "HC_FILL_DATA=" + d + "/fill", "HC_LANE_WAIT_TICK=1"}
	_ = c.Run()
	wp.Close()
	if b, _ := os.ReadFile(ed + "/seen"); strings.Contains(string(b), "lane-w") {
		t.Errorf("출력이 죽었는데 커서에 적혔다(사건이 사라짐): %q", b)
	}
	c2 := exec.Command(bin, "wait", "--all", "--timeout", "1")
	c2.Env = c.Env
	if out, _ := c2.Output(); !strings.Contains(string(out), "lane-w\t완료") {
		t.Errorf("다음 wait가 그 사건을 다시 받아야: %q", out)
	}
}

// L5: 새 판 exec 뒤(잠금 폴더 pid = 나) 커널 잠금을 막 뜬 다른 watch가 잠깐 쥐었으면, 그 watch가 물러날 때까지 기다려 넘겨받는다(둘 다 75 아님)
func TestN1WatchLockAfterExec(t *testing.T) {
	if os.Getenv("N1_LOCK_CHILD") == "1" {
		ed := os.Getenv("N1_ED")
		os.WriteFile(ed+"/watch.tz/pid", []byte(strconv.Itoa(os.Getpid())+"\n"), 0o666) // 넘기기 전 이 프로세스가 쓴 잠금(같은 pid)
		e := &ev{ed: ed, wto: "tz", cur: ed + "/seen.tz"}
		e.watchLock()
		os.Stdout.WriteString("잡음\n")
		os.Exit(0)
	}
	ed := t.TempDir()
	os.MkdirAll(ed+"/watch.tz", 0o777)
	lf, busy, err := lockx.TryLock(ed + "/watch.tz.lock") // 막 뜬 다른 watch가 잠깐 쥠
	if err != nil || busy {
		t.Fatal(err, busy)
	}
	go func() { time.Sleep(700 * time.Millisecond); lf.Close() }()
	c := exec.Command(os.Args[0], "-test.run", "^TestN1WatchLockAfterExec$")
	c.Env = append(os.Environ(), "N1_LOCK_CHILD=1", "N1_ED="+ed)
	out, err := c.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "잡음") {
		t.Errorf("넘겨받지 못하고 끝남: %v %s", err, out)
	}
}
