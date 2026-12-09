package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// 더미 데몬(인자에 codegraph) — 이 시험 바이너리를 다시 띄워 30초 잔다. 실제 codegraph 데몬은 건드리지 않는다
func TestSweepCGDummyHelper(t *testing.T) {
	if os.Getenv("SWEEP_CG_DUMMY") != "1" {
		return
	}
	time.Sleep(30 * time.Second)
	os.Exit(0)
}

func sweepCGDummy(t *testing.T, sock func(wt string) string) (wt string, done chan struct{}, c *exec.Cmd) {
	t.Helper()
	if _, err := exec.LookPath("ps"); err != nil {
		t.Skip("이 기계에 ps가 없다")
	}
	wt = t.TempDir()
	d := filepath.Join(wt, ".codegraph")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "daemon.sock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c = exec.Command(os.Args[0], "-test.run=^TestSweepCGDummyHelper$", "--", "codegraph", "serve", "--path", wt)
	c.Env = append(os.Environ(), "SWEEP_CG_DUMMY=1")
	c.Dir = wt
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	done = make(chan struct{})
	go func() { c.Wait(); close(done) }()
	t.Cleanup(func() { c.Process.Kill(); <-done })
	js := fmt.Sprintf(`{"pid": %d, "socketPath": %q}`, c.Process.Pid, sock(wt))
	if err := os.WriteFile(filepath.Join(d, "daemon.pid"), []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	return wt, done, c
}

// C-4 원격 쪽: --quiesce-cg <작업 트리>는 그 작업 트리의 데몬만 SIGTERM으로 끝내고 종료 0, 소켓이 다른 곳이면 죽이지 않고 종료 0, 사용 오류는 2
func TestQuiesceCG(t *testing.T) {
	wt, done, _ := sweepCGDummy(t, func(wt string) string { return filepath.Join(wt, ".codegraph", "daemon.sock") })
	if rc := quiesceMain([]string{wt}); rc != 0 {
		t.Fatalf("quiesceMain = %d, 바람 0", rc)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("더미 데몬이 끝나지 않았다")
	}

	other := t.TempDir()
	wt2, done2, c2 := sweepCGDummy(t, func(string) string { return other }) // 소켓이 이 작업 트리 것이 아님
	if rc := quiesceMain([]string{wt2}); rc != 0 {
		t.Fatalf("quiesceMain(소켓 불일치) = %d, 바람 0", rc)
	}
	select {
	case <-done2:
		t.Fatal("소켓이 다른 데몬을 죽였다")
	case <-time.After(300 * time.Millisecond):
	}
	if c2.Process.Signal(syscall.Signal(0)) != nil {
		t.Fatal("소켓이 다른 데몬이 살아 있지 않다")
	}

	for _, a := range [][]string{nil, {"rel/path"}, {"/a", "/b"}} {
		if rc := quiesceMain(a); rc != 2 {
			t.Errorf("quiesceMain(%q) = %d, 바람 2", a, rc)
		}
	}
}
