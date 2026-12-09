package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"herdr-tools/internal/holders"
)

// 더미 데몬(인자에 codegraph) — 이 시험 바이너리를 다시 띄워 30초 잔다. 실제 codegraph 데몬은 건드리지 않는다
func TestLaneCGDummyHelper(t *testing.T) {
	if os.Getenv("LANE_CG_DUMMY") != "1" {
		return
	}
	time.Sleep(30 * time.Second)
	os.Exit(0)
}

// C-4: 터미널을 닫은 뒤 그 작업 트리를 cwd로 쥔 codegraph 데몬이 남아 있으면 holdGate가 멈췄다 — cgQuiesce가 SIGTERM으로 끝내 holdGate가 통과한다
func TestCleanQuiescesCodegraphBeforeHoldGate(t *testing.T) {
	if _, err := exec.LookPath("ps"); err != nil {
		t.Skip("이 기계에 ps가 없다")
	}
	if _, err := os.Stat(holders.Path()); err != nil {
		t.Skip("이 기계에 lsof가 없다")
	}
	dir := t.TempDir()
	d := filepath.Join(dir, ".codegraph")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "daemon.sock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(os.Args[0], "-test.run=^TestLaneCGDummyHelper$", "--", "codegraph", "serve", "--mcp", "--path", dir)
	c.Env = append(os.Environ(), "LANE_CG_DUMMY=1")
	c.Dir = dir
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { c.Wait(); close(done) }()
	t.Cleanup(func() { c.Process.Kill(); <-done })
	js := fmt.Sprintf(`{"pid": %d, "socketPath": %q}`, c.Process.Pid, filepath.Join(d, "daemon.sock"))
	if err := os.WriteFile(filepath.Join(d, "daemon.pid"), []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	oldOn, oldWt := on, wt
	on, wt = "", dir
	t.Cleanup(func() { on, wt = oldOn, oldWt })

	// 고치기 전 모습: 더미가 그 폴더를 쥔 것으로 보인다(holdGate라면 종료 75)
	except := map[string]bool{strconv.Itoa(os.Getpid()): true}
	list := func() map[string][]string {
		b, err := exec.Command(holders.Path(), holders.Args()...).Output()
		if err != nil {
			return nil
		}
		return holders.Parse(string(b))
	}
	if why, unknown := holders.Check(dir, except, list, 0); why == "" || unknown {
		t.Fatalf("더미가 쥔 것으로 보여야 한다: why=%q unknown=%v", why, unknown)
	}
	cgQuiesce()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cgQuiesce 뒤 더미 데몬이 끝나지 않았다")
	}
	holdGate("지우기 직전 ") // 쥔 프로세스가 남았으면 종료 75로 시험이 깨진다
}
