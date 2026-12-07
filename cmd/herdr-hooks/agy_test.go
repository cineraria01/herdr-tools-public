package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestParseAgyInput(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"claude_bash", `{"tool_name":"Bash","tool_input":{"command":"ls"}}`, false},
		{"claude_edit", `{"session_id":"s1","tool_name":"Edit","tool_input":{"file_path":"a.go"}}`, false},
		{"empty_obj", `{}`, false},
		{"invalid_json", `{bad`, false},
		{"agy_run_command", `{"conversationId":"c1","hookEventName":"PreToolUse","cwd":"/tmp","toolCall":{"id":"1","name":"run_command","args":{"CommandLine":"ls"}}}`, true},
		{"agy_tool_only", `{"toolCall":{"id":"1","name":"ask_question","args":{}}}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, got := parseAgyInput([]byte(tc.in))
			if got != tc.want {
				t.Fatalf("parseAgyInput(%s) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestCallAgySmallHooks(t *testing.T) {
	t.Setenv("HC_LANE", "lane-1")
	cases := []struct {
		name, hook, in, wantDec, wantSub string
	}{
		{
			name:    "kill_deny",
			hook:    "kill-by-lookup-guard",
			in:      `{"conversationId":"c1","hookEventName":"PreToolUse","toolCall":{"id":"1","name":"run_command","args":{"CommandLine":"pkill socat"}}}`,
			wantDec: "deny",
			wantSub: "pid만 kill",
		},
		{
			name:    "kill_allow",
			hook:    "kill-by-lookup-guard",
			in:      `{"conversationId":"c1","hookEventName":"PreToolUse","toolCall":{"id":"1","name":"run_command","args":{"CommandLine":"kill 12345"}}}`,
			wantDec: "allow",
		},
		{
			name:    "wait_detach_deny",
			hook:    "hc-lane-wait-guard",
			in:      `{"conversationId":"c1","hookEventName":"PreToolUse","toolCall":{"id":"1","name":"run_command","args":{"CommandLine":"hc-lane wait --mine &"}}}`,
			wantDec: "deny",
			wantSub: "hc-lane wait",
		},
		{
			name:    "lane_shell_edit_deny",
			hook:    "lane-no-shell-edit",
			in:      `{"conversationId":"c1","hookEventName":"PreToolUse","toolCall":{"id":"1","name":"run_command","args":{"CommandLine":"sed -i '' s/a/b/ main.go"}}}`,
			wantDec: "deny",
			wantSub: "Edit·Write",
		},
		{
			name:    "bad_toolcall_cotenant_fail_closed",
			hook:    "cotenant-guard",
			in:      `{"conversationId":"c1","hookEventName":"PreToolUse","toolCall":"broken"}`,
			wantDec: "deny",
			wantSub: "cotenant-guard",
		},
		{
			name:    "bad_toolcall_small_fail_open",
			hook:    "kill-by-lookup-guard",
			in:      `{"conversationId":"c1","hookEventName":"PreToolUse","toolCall":"broken"}`,
			wantDec: "allow",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			rc := call(tc.hook, []byte(tc.in), &out, &errBuf)
			if rc != 0 {
				t.Fatalf("rc=%d, want 0 (out=%s err=%s)", rc, out.String(), errBuf.String())
			}
			var got agyOut
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatalf("stdout JSON unmarshal: %v (%q)", err, out.String())
			}
			if got.Decision != tc.wantDec {
				t.Fatalf("decision=%q, want %q (reason=%q)", got.Decision, tc.wantDec, got.Reason)
			}
			if tc.wantSub != "" && !strings.Contains(got.Reason, tc.wantSub) {
				t.Fatalf("reason=%q에 %q 없음", got.Reason, tc.wantSub)
			}
		})
	}
}
