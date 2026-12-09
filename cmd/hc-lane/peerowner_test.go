package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const peerTestStart = "Wed Dec 9 07:35:25 2026"

// stubPeerPS: 조상 사슬 표(pid → 부모·이름)와 고정 시작 시각으로 ps를 바꾼다. 표에 없는 pid는 ps 실패
func stubPeerPS(t *testing.T, chain map[int]struct {
	pp   int
	comm string
}) {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir()) // 진짜 Claude 등록부를 읽지 않게
	op, ol := peerPS, peerLstart
	t.Cleanup(func() { peerPS, peerLstart = op, ol })
	peerPS = func(pid int) (int, string, bool) {
		c, ok := chain[pid]
		return c.pp, c.comm, ok
	}
	peerLstart = func(int) string { return peerTestStart }
}

type psRow = struct {
	pp   int
	comm string
}

// 리드 찾기: CLAUDE_PID가 조상이면 그것, 아니면 실행 이름이 에이전트 CLI인 첫 조상(맥 전체 경로 포함). 상주 서버·풀 래퍼·셸은 아니다
func TestPeerLeadPID(t *testing.T) {
	stubPeerPS(t, map[int]psRow{
		100: {90, "zsh"}, 90: {80, "/Users/u/.local/share/claude/versions/2.1.0"}, 80: {70, "/Users/u/.local/bin/agy"}, 70: {1, "poolclaude"},
		200: {190, "sh"}, 190: {180, "language_server_macos_arm"}, 180: {1, "launchd"},
		400: {390, "node"}, 390: {380, "/Users/u/.local/share/claude/versions/2.1.0"}, 380: {1, "poolclaude"},
	})
	reg := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "sessions")
	if err := os.MkdirAll(reg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reg, "390.json"), []byte(`{"pid":390}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		from      int
		claudePID string
		want      int
	}{
		{100, "90", 90}, // Claude: 판 번호 실행 이름이라 CLAUDE_PID로
		{100, "", 80},   // agy 터미널 CLI(맥 전체 경로)
		{100, "70", 80}, // 더 가까운 에이전트가 먼저
		{400, "", 390},  // MCP 서버(CLAUDE_PID 없음) — Claude 세션 등록부에 있는 조상
		{200, "", 0},    // 상주 서버(language_server)·launchd는 리드가 아니다
		{300, "", 0},    // ps 실패
	} {
		if got := peerLeadPID(c.from, c.claudePID); got != c.want {
			t.Errorf("peerLeadPID(%d, %q) = %d, want %d", c.from, c.claudePID, got, c.want)
		}
	}
}

// 이미 리드 표식이 있으면(동료 안에서 다시 부름) 덮지 않고 최상위 리드를 그대로, 없으면 조상에서 찾은 리드
func TestPeerOwnerVars(t *testing.T) {
	stubPeerPS(t, map[int]psRow{os.Getppid(): {1, "/home/u/.local/bin/agy"}})
	top := []string{"HC_PEER_OWNER_PID=7", "HC_PEER_OWNER_START=Mon Dec  7 01:02:03 2026", "HC_PEER_OWNER_TERM=t0"}
	if got := peerOwnerVars(append([]string{"X=1"}, top...)); strings.Join(got, "|") != strings.Join(top, "|") {
		t.Errorf("최상위 리드를 덮었다: %q", got)
	}
	want := []string{"HC_PEER_OWNER_PID=" + strconv.Itoa(os.Getppid()), "HC_PEER_OWNER_START=" + peerTestStart, "HC_PEER_OWNER_TERM=t1"}
	if got := peerOwnerVars([]string{"HC_TERMINAL_ID=t1", "HC_PEER_OWNER_PID=", "HC_PEER_OWNER_START="}); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("리드 표식 %q, want %q", got, want)
	}
	stubPeerPS(t, map[int]psRow{os.Getppid(): {1, "launchd"}})
	if got := peerOwnerVars(nil); got != nil {
		t.Errorf("리드가 없는데 표식 %q", got)
	}
}

// ask·spawn: --allow-write 자식에만 리드 표식을 준다. 읽기 전용·다른 기계(--on)는 주지 않는다. 부른 쪽 표식은 덮지 않는다
func TestPeerOwnerEnvWired(t *testing.T) {
	d := peerFake(t)
	stubPeerPS(t, map[int]psRow{os.Getppid(): {1, "codex"}})
	t.Setenv("HC_PEER_OWNER_PID", "")
	t.Setenv("HC_PEER_OWNER_START", "")
	t.Setenv("HC_PEER_OWNER_TERM", "")
	lead := "HC_PEER_OWNER_PID=" + strconv.Itoa(os.Getppid()) + "\nHC_PEER_OWNER_START=" + peerTestStart + "\nHC_PEER_OWNER_TERM=t1\n"
	if _, e, rc := peerCall(t, "", "ask", "--agent", "claude", "--allow-write", "고쳐 줘"); rc != 0 {
		t.Fatalf("ask rc %d %s", rc, e)
	}
	if env := readF(t, filepath.Join(d, "poolclaude.env")); env != "HC_PEER_CALL=1\nHC_PEER_DEPTH=1\n"+lead {
		t.Errorf("쓰기 ask 자식 환경 %q", env)
	}
	if _, e, rc := peerCall(t, "", "ask", "--agent", "claude", "봐 줘"); rc != 0 {
		t.Fatalf("ask rc %d %s", rc, e)
	}
	if env := readF(t, filepath.Join(d, "poolclaude.env")); env != "HC_PEER_CALL=1\nHC_PEER_DEPTH=1\n" {
		t.Errorf("읽기 전용 ask 자식 환경 %q", env)
	}
	t.Setenv("HC_PEER_OWNER_PID", "7")
	t.Setenv("HC_PEER_OWNER_START", "Mon Dec 7 01:02:03 2026")
	t.Setenv("HC_PEER_OWNER_TERM", "t0")
	t.Setenv("HC_PEER_DEPTH", "1")
	if _, e, rc := peerCall(t, "", "ask", "--agent", "claude", "--allow-write", "고쳐 줘"); rc != 0 {
		t.Fatalf("ask rc %d %s", rc, e)
	}
	if env := readF(t, filepath.Join(d, "poolclaude.env")); !strings.Contains(env, "HC_PEER_OWNER_PID=7\nHC_PEER_OWNER_START=Mon Dec 7 01:02:03 2026\nHC_PEER_OWNER_TERM=t0\n") {
		t.Errorf("최상위 리드를 덮었다: %q", env)
	}
	t.Setenv("HC_PEER_OWNER_PID", "")
	t.Setenv("HC_PEER_OWNER_START", "")
	t.Setenv("HC_PEER_OWNER_TERM", "")
	t.Setenv("HC_PEER_DEPTH", "")
	if _, e, rc := peerCall(t, "", "spawn", "--agent", "codex", "--allow-write", "--", "고쳐 줘"); rc != 0 {
		t.Fatalf("spawn rc %d %s", rc, e)
	}
	if run := readF(t, filepath.Join(d, "hc.run")); !strings.Contains(run, "env\nHC_PEER_CALL=1\nHC_PEER_DEPTH=1\n"+lead+"poolcodex\n") {
		t.Errorf("쓰기 spawn에 리드 표식이 없다:\n%s", run)
	}
	if _, e, rc := peerCall(t, "", "spawn", "--agent", "codex", "--", "봐 줘"); rc != 0 {
		t.Fatalf("spawn rc %d %s", rc, e)
	}
	if run := readF(t, filepath.Join(d, "hc.run")); strings.Contains(run, "HC_PEER_OWNER") {
		t.Errorf("읽기 전용 spawn에 리드 표식:\n%s", run)
	}
	if _, e, rc := peerCall(t, "", "spawn", "--agent", "codex", "--on", "box-1", "--allow-write", "--", "고쳐 줘"); rc != 0 {
		t.Fatalf("spawn --on rc %d %s", rc, e)
	}
	if run := readF(t, filepath.Join(d, "hc.run")); strings.Contains(run, "HC_PEER_OWNER") {
		t.Errorf("다른 기계 spawn에 이 기계 리드 표식:\n%s", run)
	}
}
