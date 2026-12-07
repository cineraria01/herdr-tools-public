package tests

// 전수조사 Stage 4 — 29: 상주 부모 하나가 여러 대화의 훅을 띄울 때(안티그레비티 language_server) 세션끼리 임대 격리,
// 30: 설정·훅 파일 보호를 상대 경로와 가드 훅 지우기·덮어쓰기에도

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestAgySharedParentSessionIsolation: 같은 부모 pid의 다른 대화가 남의 미커밋 파일을 자기 임대로 읽지 않는다.
// Claude는 /clear로 같은 프로세스의 세션 ID가 바뀌어도(등록부가 그 pid를 새 세션으로 적는다) 자기 임대로 이어 간다
func TestAgySharedParentSessionIsolation(t *testing.T) {
	c := newCG(t)
	R := c.T + "/repo"
	c.R = R
	c.mkrepo(R)
	env := envWith([]string{"HC_LANE", "HC_TERMINAL_ID", "CLAUDE_CONFIG_DIR"}, "HOME="+c.H, "PATH="+c.stdPath())
	write := func(conv, rel string) agyDecision {
		return runAgyHook(t, "cotenant-guard", map[string]any{
			"conversationId": conv, "hookEventName": "PreToolUse", "cwd": R,
			"toolCall": map[string]any{"id": "1", "name": "write_to_file", "args": map[string]any{"TargetFile": R + "/" + rel, "CodeContent": "x"}},
		}, env, R)
	}
	if d := write("conv-x", "d.txt"); d.Decision != "allow" {
		t.Fatalf("conv-x 첫 편집: %+v", d)
	}
	c.appendf(R+"/d.txt", "uncommitted\n")
	if d := write("conv-x", "d.txt"); d.Decision != "allow" {
		t.Errorf("conv-x 자기 파일 다시 편집: %+v, want allow", d)
	}
	if d := write("conv-y", "d.txt"); d.Decision != "deny" || !strings.Contains(d.Reason, "d.txt") {
		t.Errorf("같은 부모의 다른 대화 conv-y가 conv-x의 미커밋 파일: %+v, want deny(d.txt)", d)
	}

	pid := c.agent()
	c.reg(pid, "s1", R, "agent-a")
	c.run("s1", "Edit", R+"/e.txt")
	c.check("Claude s1 편집", 0)
	c.appendf(R+"/e.txt", "uncommitted\n")
	c.run("s1", "Edit", R+"/e.txt", "sub-1")
	c.check("같은 세션 서브에이전트 편집 허용(경고)", 0, "같은 세션의 다른 에이전트")
	c.reg(pid, "s2", R, "agent-a")
	c.run("s2", "Edit", R+"/e.txt")
	c.check("/clear 뒤 같은 프로세스 새 세션 재편집 허용", 0)
}

// TestCotenantSettingsGuardKept: 상대 경로로 적은 설정·훅 파일도 가드 스위치를 막고, 가드 훅을 지우거나 통째로 덮어쓰는 것을 막는다
func TestCotenantSettingsGuardKept(t *testing.T) {
	c := newCG(t)
	c.R = c.T
	gem := c.H + "/.gemini/config"
	c.fatal(os.MkdirAll(gem, 0o755))
	guarded := `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"exec \"$HOME/.local/bin/herdr-hooks\" cotenant-guard"}]}]},"env":{}}` + "\n"
	c.write(c.H+"/.claude/settings.json", guarded)
	c.write(gem+"/hooks.json", guarded)
	off := `{"env":{"AGENT_LEASE_OFF":"1"}}`
	hook := func(cwd, tool string, ti json.RawMessage) {
		t.Helper()
		c.exec1(obj("session_id", "s9", "agent_id", nil, "cwd", cwd, "tool_name", tool, "tool_input", ti), c.env(c.stdPath()))
	}

	hook(gem, "Write", obj("file_path", "hooks.json", "content", off))
	c.check("상대 경로 hooks.json 가드 스위치 쓰기 막음", 2)
	hook(c.H, "Write", obj("file_path", ".claude/settings.json", "content", off))
	c.check("상대 경로 .claude/settings.json 가드 스위치 쓰기 막음", 2)
	hook(c.H, "Edit", obj("file_path", ".gemini/config/hooks.json", "old_string", `"env":{}`, "new_string", off))
	c.check("상대 경로 .gemini/config/hooks.json 가드 스위치 편집 막음", 2)

	hook(c.H, "Write", obj("file_path", c.H+"/.claude/settings.json", "content", `{"env":{}}`))
	c.check("가드 훅 빠진 내용으로 통째로 덮어쓰기 막음", 2, "cotenant-guard")
	hook(c.H, "Edit", obj("file_path", gem+"/hooks.json", "old_string", `herdr-hooks\" cotenant-guard`, "new_string", "true"))
	c.check("가드 훅 줄 지우는 편집 막음", 2, "cotenant-guard")
	hook(c.H, "MultiEdit", obj("file_path", c.H+"/.claude/settings.json", "edits", []any{map[string]any{"old_string": "cotenant-guard", "new_string": "x"}}))
	c.check("가드 훅 줄 지우는 MultiEdit 막음", 2, "cotenant-guard")
	hook(c.H, "Edit", obj("file_path", c.H+"/.claude/settings.json", "old_string", `"env":{}`, "new_string", `"env":{"A":"1"}`))
	c.check("가드와 상관없는 키 편집 허용", 0)
	hook(c.H, "Write", obj("file_path", c.H+"/.claude/settings.json", "content", guarded))
	c.check("가드 훅을 그대로 둔 덮어쓰기 허용", 0)

	for _, cmd := range []string{"rm " + c.H + "/.claude/settings.json", "echo '{}' > hooks.json", "cp /dev/null " + gem + "/hooks.json"} {
		hook(gem, "Bash", obj("command", cmd))
		c.check("Bash로 가드 훅 담은 설정 지우기·덮어쓰기 막음: "+cmd, 2, "cotenant-guard")
	}
	hook(gem, "Bash", obj("command", "cat hooks.json > /dev/null"))
	c.check("Bash로 설정 읽기 허용", 0)
}
