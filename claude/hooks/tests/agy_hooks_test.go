package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// agyHookCmds: 안티그레비티 ~/.gemini/config/hooks.json PreToolUse에 등록하는 명령 줄 계약.
// 안티그레비티는 종료 코드≠0을 fail-open 통과시키므로 바이너리가 없을 때도 cotenant-guard는 종료 0 + decision:"deny"로 막는다.
var agyHookCmds = map[string]string{
	"cotenant-guard":       `[ -x "$HOME/.local/bin/herdr-hooks" ] && exec "$HOME/.local/bin/herdr-hooks" cotenant-guard; printf '%s\n' '{"decision":"deny","reason":"cotenant-guard: ~/.local/bin/herdr-hooks가 없어 판정하지 못해 막았다 — herdr-sync로 깔아라"}'`,
	"loop-no-question":     `[ -x "$HOME/.local/bin/herdr-hooks" ] && exec "$HOME/.local/bin/herdr-hooks" loop-no-question; printf '%s\n' '{"decision":"allow"}'`,
	"hc-lane-wait-guard":   `[ -x "$HOME/.local/bin/herdr-hooks" ] && exec "$HOME/.local/bin/herdr-hooks" hc-lane-wait-guard; printf '%s\n' '{"decision":"allow"}'`,
	"kill-by-lookup-guard": `[ -x "$HOME/.local/bin/herdr-hooks" ] && exec "$HOME/.local/bin/herdr-hooks" kill-by-lookup-guard; printf '%s\n' '{"decision":"allow"}'`,
	"lane-no-shell-edit":   `[ -x "$HOME/.local/bin/herdr-hooks" ] && exec "$HOME/.local/bin/herdr-hooks" lane-no-shell-edit; printf '%s\n' '{"decision":"allow"}'`,
}

type agyDecision struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func runAgyHook(t *testing.T, hook string, payload map[string]any, env []string, dir string) agyDecision {
	t.Helper()
	stdin := toolInput(payload)
	cmd := exec.Command("/bin/sh", "-c", agyHookCmds[hook])
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.Env = withHome(t, env)
	cmd.Dir = dir
	rc, stdout, stderr := runOut(t, cmd)
	if rc != 0 {
		t.Fatalf("%s: rc=%d(안티그레비티 훅은 늘 종료 0이어야 함) out=%q err=%q", hook, rc, stdout, stderr)
	}
	var d agyDecision
	if err := json.Unmarshal([]byte(stdout), &d); err != nil {
		t.Fatalf("%s: stdout JSON 파싱 실패: %v (stdout=%q stderr=%q)", hook, err, stdout, stderr)
	}
	return d
}

func TestAntigravityHooksEndToEnd(t *testing.T) {
	c := newCG(t)
	R := c.T + "/repo"
	c.R = R
	c.mkrepo(R)

	c.fatal(os.MkdirAll(c.H+"/.claude/sessions", 0o755))
	c.fatal(os.MkdirAll(c.T+"/bin", 0o755))
	c.write(c.H+"/.claude/settings.json", "{\"env\":{}}\n")

	// 가짜 hc: 동거 에이전트(t2, app=antigravity)와 루프 터미널(tloop) 응답
	hcScript := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "ls" ]; then
  cat "%s/hc-ls.json"
  exit 0
fi
if [ "$1" = "get" ] && [ "$2" = "tloop" ]; then
  printf '{"address":"tloop","name":"d1-loop-w1","labels":{"job":"loop"}}\n'
  exit 0
fi
if [ "$1" = "get" ] && [ "$2" = "tshell" ]; then
  printf '{"address":"tshell","state":"live","pid":100,"name":"w","cwd":"/tmp","argv":["/bin/zsh","-i"],"foreground":{"pid":100,"argv":["/bin/zsh","-i"]},"status":null}\n'
  exit 0
fi
if [ "$1" = "get" ] && [ "$2" = "tunk" ]; then
  printf '{"address":"tunk","state":"live","pid":100,"name":"w"}\n'
  exit 0
fi
printf '{"address":"%%s","name":"main-session","labels":{}}\n' "$2"
`, c.T)
	c.fatal(os.WriteFile(c.T+"/bin/hc", []byte(hcScript), 0o755))
	c.write(c.T+"/hc-ls.json", fmt.Sprintf(`{"terminals":[{"address":"t1","state":"live","agent":"antigravity","cwd":%q,"name":"coord"},{"address":"t2","state":"live","agent":"antigravity","cwd":%q,"name":"worker-b"}]}`, R, R))

	baseEnv := envWith([]string{"HC_LANE", "HC_TERMINAL_ID"},
		"HOME="+c.H,
		"PATH="+c.T+"/bin:"+os.Getenv("PATH"),
		"HC_TERMINAL_ID=t1",
	)

	// 1. 다른 산 에이전트 A가 a.txt를 잡고 미커밋 변경을 남긴 상태
	pidA := c.agent()
	c.reg(pidA, "sess-a", R, "agent-a")
	c.run("sess-a", "Edit", R+"/a.txt")
	c.check("선행 에이전트 A 편집 허용", 0)
	c.appendf(R+"/a.txt", "uncommitted\n")

	// 2. 안티그레비티 세션 B가 남의 미커밋 파일 a.txt를 edit_file·write_file로 고치려 하면 decision=deny(종료 0)
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"edit_file", map[string]any{"Path": R + "/a.txt", "Target": "a", "Replacement": "b"}},
		{"write_file", map[string]any{"Path": R + "/a.txt", "Content": "overwrite"}},
	} {
		d := runAgyHook(t, "cotenant-guard", map[string]any{
			"conversationId": "conv-b",
			"hookEventName":  "PreToolUse",
			"cwd":            R,
			"toolCall":       map[string]any{"id": "1", "name": tc.tool, "args": tc.args},
		}, baseEnv, R)
		if d.Decision != "deny" || !strings.Contains(d.Reason, "a.txt") {
			t.Errorf("%s 남의 미커밋 파일: got %+v, want deny(a.txt)", tc.tool, d)
		}
	}

	// 3. 안티그레비티 세션 B가 자기 파일 b.txt를 edit_file로 고치는 것은 허용 + 임대 기록
	dAllow := runAgyHook(t, "cotenant-guard", map[string]any{
		"conversationId": "conv-b",
		"hookEventName":  "PreToolUse",
		"cwd":            R,
		"toolCall": map[string]any{
			"id":   "2",
			"name": "edit_file",
			"args": map[string]any{"Path": R + "/b.txt", "Edits": []any{map[string]any{"Target": "x", "Replacement": "y"}}},
		},
	}, baseEnv, R)
	if dAllow.Decision != "allow" {
		t.Errorf("b.txt 편집: got %+v, want allow", dAllow)
	}
	if !exists(c.leasefile(R, "b.txt")) {
		t.Errorf("b.txt 임대 파일이 생기지 않음")
	}

	// 4. 동거 중 위험한 git 명령(run_command: git reset --hard)과 hooks.json 비활성화 시도는 deny
	dGit := runAgyHook(t, "cotenant-guard", map[string]any{
		"conversationId": "conv-b",
		"hookEventName":  "PreToolUse",
		"cwd":            R,
		"toolCall":       map[string]any{"id": "3", "name": "run_command", "args": map[string]any{"CommandLine": "git reset --hard"}},
	}, baseEnv, R)
	if dGit.Decision != "deny" {
		t.Errorf("동거 중 git reset --hard: got %+v, want deny", dGit)
	}
	dOff := runAgyHook(t, "cotenant-guard", map[string]any{
		"conversationId": "conv-b",
		"hookEventName":  "PreToolUse",
		"cwd":            R,
		"toolCall": map[string]any{
			"id":   "4",
			"name": "write_file",
			"args": map[string]any{"Path": filepath.Join(c.H, ".gemini", "config", "hooks.json"), "Content": `{"AGENT_LEASE_OFF": "1"}`},
		},
	}, baseEnv, R)
	if dOff.Decision != "deny" {
		t.Errorf("hooks.json 가드 스위치 쓰기: got %+v, want deny", dOff)
	}

	// 5. loop-no-question: 무인 루프 터미널에서 ask_question 차단, 일반 터미널에서는 허용
	dLoop := runAgyHook(t, "loop-no-question", map[string]any{
		"conversationId": "conv-loop",
		"hookEventName":  "PreToolUse",
		"cwd":            R,
		"toolCall":       map[string]any{"id": "5", "name": "ask_question", "args": map[string]any{}},
	}, append(append([]string{}, baseEnv...), "HC_TERMINAL_ID=tloop"), R)
	if dLoop.Decision != "deny" || !strings.Contains(dLoop.Reason, "무인 루프") {
		t.Errorf("무인 루프 ask_question: got %+v, want deny", dLoop)
	}
	dMainQ := runAgyHook(t, "loop-no-question", map[string]any{
		"conversationId": "conv-main",
		"hookEventName":  "PreToolUse",
		"cwd":            R,
		"toolCall":       map[string]any{"id": "6", "name": "ask_question", "args": map[string]any{}},
	}, baseEnv, R)
	if dMainQ.Decision != "allow" {
		t.Errorf("일반 터미널 ask_question: got %+v, want allow", dMainQ)
	}

	// 6. hc-lane-wait-guard: 셸만 남은 터미널로 hc send 시 deny, 판정 모름이면 allow + 경고 reason 전달
	dSend := runAgyHook(t, "hc-lane-wait-guard", map[string]any{
		"conversationId": "conv-b",
		"hookEventName":  "PreToolUse",
		"cwd":            R,
		"toolCall":       map[string]any{"id": "7", "name": "run_command", "args": map[string]any{"CommandLine": "hc send tshell hello"}},
	}, baseEnv, R)
	if dSend.Decision != "deny" {
		t.Errorf("셸만 남은 터미널 hc send: got %+v, want deny", dSend)
	}
	dWarn := runAgyHook(t, "hc-lane-wait-guard", map[string]any{
		"conversationId": "conv-b",
		"hookEventName":  "PreToolUse",
		"cwd":            R,
		"toolCall":       map[string]any{"id": "8", "name": "run_command", "args": map[string]any{"CommandLine": "hc send tunk hello"}},
	}, baseEnv, R)
	if dWarn.Decision != "allow" || !strings.Contains(dWarn.Reason, "판정하지 못해") {
		t.Errorf("판정 모름 hc send 경고 전달: got %+v, want allow+경고", dWarn)
	}

	// 7. 바이너리가 없는 HOME에서 안티그레비티 명령 줄: cotenant-guard는 종료 0 + deny, 나머지는 종료 0 + allow
	emptyH := t.TempDir()
	for name, cmdStr := range agyHookCmds {
		cmd := exec.Command("/bin/sh", "-c", cmdStr)
		cmd.Env = envWith(nil, "HOME="+emptyH)
		rc, out, errOut := runOut(t, cmd)
		if rc != 0 {
			t.Errorf("바이너리 없음 %s: rc=%d(want 0) err=%q", name, rc, errOut)
		}
		var d agyDecision
		if err := json.Unmarshal([]byte(out), &d); err != nil {
			t.Fatalf("바이너리 없음 %s JSON 실패: %v (%q)", name, err, out)
		}
		want := "allow"
		if name == "cotenant-guard" {
			want = "deny"
		}
		if d.Decision != want {
			t.Errorf("바이너리 없음 %s: decision=%q, want %q", name, d.Decision, want)
		}
	}
}
