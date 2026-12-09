package holders

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// 더미 데몬: 이 시험 바이너리를 다시 띄워 30초 잔다(인자에 codegraph를 넣으면 ps 명령 줄에 codegraph가 보인다). 실제 codegraph 데몬은 건드리지 않는다
func TestCGDummyHelper(t *testing.T) {
	if os.Getenv("HOLDERS_CG_DUMMY") != "1" {
		return
	}
	time.Sleep(30 * time.Second)
	os.Exit(0)
}

// cgDummy: 더미를 띄우고(cwd는 dir) 끝나면 거둔다. done은 끝났을 때 닫힌다
func cgDummy(t *testing.T, dir string, args ...string) (*exec.Cmd, chan struct{}) {
	t.Helper()
	c := exec.Command(os.Args[0], append([]string{"-test.run=^TestCGDummyHelper$", "--"}, args...)...)
	c.Env = append(os.Environ(), "HOLDERS_CG_DUMMY=1")
	c.Dir = dir
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { c.Wait(); close(done) }()
	t.Cleanup(func() {
		c.Process.Kill()
		<-done
	})
	return c, done
}

// cgTree: 가짜 작업 트리 — .codegraph/daemon.sock(보통 파일 — EvalSymlinks만 본다)과 daemon.pid(pid, socketPath)
func cgTree(t *testing.T, pid int, sock string) string {
	t.Helper()
	wt := t.TempDir()
	d := filepath.Join(wt, ".codegraph")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "daemon.sock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if sock == "" {
		sock = filepath.Join(d, "daemon.sock")
	}
	js := fmt.Sprintf(`{"pid": %d, "version": "1.6.4", "socketPath": %q, "startedAt": 1}`, pid, sock)
	if err := os.WriteFile(filepath.Join(d, "daemon.pid"), []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	return wt
}

func needPS(t *testing.T) {
	if _, err := exec.LookPath("ps"); err != nil {
		t.Skip("이 기계에 ps가 없다")
	}
}

func stillAlive(c *exec.Cmd, done chan struct{}) bool {
	select {
	case <-done:
		return false
	case <-time.After(300 * time.Millisecond):
		return c.Process.Signal(syscall.Signal(0)) == nil
	}
}

// 그 작업 트리의 데몬(소켓 일치·codegraph·--path 일치)이면 SIGTERM으로 끝나고, 끝난 뒤 Check가 그 폴더를 쥔 프로세스 0을 본다
func TestStopCodegraphTermsOwnDaemon(t *testing.T) {
	needPS(t)
	wt := cgTree(t, 0, "")
	c, done := cgDummy(t, wt, "codegraph", "serve", "--mcp", "--path", wt)
	cgTree2(t, wt, c.Process.Pid)
	got := StopCodegraph(wt)
	if !strings.Contains(got, "정상 종료") {
		t.Fatalf("StopCodegraph = %q, 바람 정상 종료", got)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("더미 데몬이 끝나지 않았다")
	}
}

// cgTree2: 이미 만든 가짜 작업 트리의 daemon.pid를 그 pid로 다시 쓴다
func cgTree2(t *testing.T, wt string, pid int) {
	t.Helper()
	d := filepath.Join(wt, ".codegraph")
	js := fmt.Sprintf(`{"pid": %d, "socketPath": %q}`, pid, filepath.Join(d, "daemon.sock"))
	if err := os.WriteFile(filepath.Join(d, "daemon.pid"), []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
}

// 오살 방지: 소켓이 다른 작업 트리 것·명령 줄에 codegraph 없음·--path가 다른 작업 트리·pid 1 이하·깨진 JSON이면 보내지 않는다
func TestStopCodegraphNeverKillsOthers(t *testing.T) {
	needPS(t)
	other := cgTree(t, 0, "") // 다른 작업 트리(소켓이 실제로 있다)
	cases := []struct {
		name string
		args []string
		sock func(wt string) string
	}{
		{"소켓이 다른 작업 트리", []string{"codegraph", "serve"}, func(string) string { return filepath.Join(other, ".codegraph", "daemon.sock") }},
		{"소켓 없음", []string{"codegraph", "serve"}, func(wt string) string { return filepath.Join(wt, "nope.sock") }},
		{"codegraph 아님", []string{"other-tool", "serve"}, nil},
		{"--path가 다른 작업 트리", []string{"codegraph", "serve", "--path", other}, nil},
		// 감사 L9: 세션별 MCP 클라이언트(`node …/codegraph serve --mcp`)는 --path가 없다 — 데몬이 죽어 daemon.pid가 남고 그 pid가 클라이언트에
		// 재사용돼도 SIGTERM을 보내지 않는다
		{"--path 없는 MCP 클라이언트", []string{"codegraph", "serve", "--mcp"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wt := cgTree(t, 0, "")
			c, done := cgDummy(t, wt, tc.args...)
			d := filepath.Join(wt, ".codegraph")
			sock := filepath.Join(d, "daemon.sock")
			if tc.sock != nil {
				sock = tc.sock(wt)
			}
			js := fmt.Sprintf(`{"pid": %d, "socketPath": %q}`, c.Process.Pid, sock)
			if err := os.WriteFile(filepath.Join(d, "daemon.pid"), []byte(js), 0o600); err != nil {
				t.Fatal(err)
			}
			got := StopCodegraph(wt)
			if !strings.Contains(got, "건너뜀") {
				t.Errorf("StopCodegraph = %q, 바람 건너뜀", got)
			}
			if !stillAlive(c, done) {
				t.Fatal("남의 프로세스를 죽였다")
			}
		})
	}
	for _, js := range []string{`{"pid": 1, "socketPath": "x"}`, `{"pid": 0}`, `not json`} {
		wt := cgTree(t, 0, "")
		os.WriteFile(filepath.Join(wt, ".codegraph", "daemon.pid"), []byte(js), 0o600)
		if got := StopCodegraph(wt); !strings.Contains(got, "건너뜀") {
			t.Errorf("daemon.pid %q: StopCodegraph = %q, 바람 건너뜀", js, got)
		}
	}
	if got := StopCodegraph(t.TempDir()); got != "" {
		t.Errorf("daemon.pid 없음: StopCodegraph = %q, 바람 빈 값", got)
	}
}

func TestCGPathIs(t *testing.T) {
	for _, tc := range []struct {
		args string
		want bool
	}{
		{"node codegraph.js serve --mcp --path /home/u/w", true},
		{"node codegraph.js serve --mcp --path=/home/u/w/", true},
		{"node codegraph.js serve --mcp --path /home/u/x", false},
		{"node codegraph.js serve --mcp --path=/home/u/x", false},
		{"node codegraph.js serve --mcp", false}, // --path 없음(MCP 클라이언트) — 이 작업 트리 것이라 볼 근거가 없다(감사 L9)
		{"node codegraph.js daemon", false},
		{"node codegraph.js serve --mcp --path", false}, // 값 없는 --path
	} {
		if got := cgPathIs(tc.args, "/home/u/w"); got != tc.want {
			t.Errorf("cgPathIs(%q) = %v, 바람 %v", tc.args, got, tc.want)
		}
	}
}
