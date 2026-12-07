//go:build !windows

package main

// ht-full-audit-fix 4: .claude/herdr-verify.sh가 검증 본문을 임시 폴더에 지어 exec 하면 그 폴더(약 4.5MB)가 매번 남았다 — 지은 폴더는
// 끝날 때 지우고, 종료 코드는 본문 것 그대로, TERM을 받으면 본문에 넘겨 그 종료 코드로 끝난다. 실물 스크립트를 가짜 go(본문 대신 짧은 sh)로

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func scriptKit(t *testing.T) (run func(hold bool) *exec.Cmd, mark, tmpd string) {
	t.Helper()
	src, err := os.ReadFile("../../../.claude/herdr-verify.sh")
	if err != nil {
		t.Fatal(err)
	}
	R, B, T := tmp(t), t.TempDir(), tmp(t)
	mark = B + "/mark"
	if err := os.MkdirAll(R+"/.claude", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(R+"/.claude/herdr-verify.sh", src, 0o755); err != nil {
		t.Fatal(err)
	}
	// 가짜 go: build -o <파일> 이면 본문 대신 sh — 시작을 적고, TERM이면 적고 42, HOLD면 기다리고, 아니면 7
	body := "#!/bin/sh\ntrap 'echo term >>\"$MARK\"; exit 42' TERM\necho started >>\"$MARK\"\n" +
		"if [ -n \"${HOLD-}\" ]; then while :; do sleep 0.1; done; fi\nexit 7\n"
	fake := "#!/bin/sh\n[ \"$1\" = build ] && [ \"$2\" = -o ] || exit 3\ncat >\"$3\" <<'EOF'\n" + body + "EOF\nchmod +x \"$3\"\n"
	if err := os.WriteFile(B+"/go", []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	run = func(hold bool) *exec.Cmd {
		c := exec.Command("bash", R+"/.claude/herdr-verify.sh")
		c.Env = []string{"PATH=" + B + ":/usr/bin:/bin", "HOME=" + B, "TMPDIR=" + T, "MARK=" + mark}
		if hold {
			c.Env = append(c.Env, "HOLD=1")
		}
		return c
	}
	return run, mark, T
}

func leftIn(t *testing.T, d string) []string {
	t.Helper()
	es, err := os.ReadDir(d)
	if err != nil {
		t.Fatal(err)
	}
	var n []string
	for _, e := range es {
		n = append(n, e.Name())
	}
	return n
}

func TestScriptCleansBuildDir(t *testing.T) {
	run, _, T := scriptKit(t)
	c := run(false)
	out, err := c.CombinedOutput()
	if code := c.ProcessState.ExitCode(); code != 7 {
		t.Fatalf("본문 종료 코드 7이 그대로여야: %d %v\n%s", code, err, out)
	}
	if l := leftIn(t, T); len(l) != 0 {
		t.Fatalf("지은 폴더가 남았다: %v", l)
	}
}

func TestScriptForwardsTerm(t *testing.T) {
	run, mark, T := scriptKit(t)
	c := run(true)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if b, _ := os.ReadFile(mark); strings.Contains(string(b), "started") {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := c.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		c.Process.Kill()
		t.Fatal("TERM 뒤 끝나지 않음")
	}
	b, _ := os.ReadFile(mark)
	if code := c.ProcessState.ExitCode(); code != 42 || !strings.Contains(string(b), "term") {
		t.Fatalf("TERM을 본문에 넘기고 그 종료 코드(42)로: %d %q", code, b)
	}
	if l := leftIn(t, T); len(l) != 0 {
		t.Fatalf("끊겨도 지은 폴더를 지워야: %v", l)
	}
}
