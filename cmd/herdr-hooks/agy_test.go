package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// TestAgyCLIComm: ps comm 첫 줄의 마지막 경로 조각이 agy·antigravity-cli일 때만 터미널 CLI(대화가 달라도 pid로 가름).
// macOS 실측 `LC_ALL=C /bin/ps -o comm= -p <agy pid>`는 실행 파일 전체 경로, 리눅스는 이름(15자에서 잘림 — antigravity-cli는 딱 15자)
func TestAgyCLIComm(t *testing.T) {
	for in, want := range map[string]bool{
		"agy\n": true, "/Users/u/.local/bin/agy\n": true, "  antigravity-cli  \n": true, "/opt/x/antigravity-cli": true,
		"/usr/local/bin/agy\n": true, "/home/u/.local/bin/agy\n": true, "antigravity-cli\n": true,
		"/Applications/Antigravity.app/Contents/Resources/app/extensions/antigravity/bin/language_server_macos_arm\n": false,
		"language_server\n": false, "/usr/local/bin/agy-wrapper\n": false, "/home/u/agy/bin/node\n": false,
		"/Applications/Antigravity.app/Contents/Resources/bin/language_server\n": false, "language_server_macos_arm\n": false,
		"tests.test\n": false, "agy-helper\n": false, "": false, "\n": false, "sh\nagy\n": false,
	} {
		if got := agyCLIComm(in); got != want {
			t.Errorf("agyCLIComm(%q) = %v, want %v", in, got, want)
		}
	}
}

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

// TestAgyToolMapStrict: notebook_edit·manage_task(send_input) 매핑, 필수 후보 키가 하나도 없으면 실패(fail-open 막기)
func TestAgyToolMapStrict(t *testing.T) {
	cases := []struct {
		name, tool string
		args       map[string]any
		wantOK     bool
		wantTool   string
		key, val   string
	}{
		{"notebook_edit", "notebook_edit", map[string]any{"NotebookPath": "/r/n.ipynb", "NewSource": "x"}, true, "NotebookEdit", "file_path", "/r/n.ipynb"},
		{"notebook_edit_no_path", "notebook_edit", map[string]any{"NewSource": "x"}, false, "", "", ""},
		{"manage_task_send_input", "manage_task", map[string]any{"Action": "send_input", "Input": "git reset --hard"}, true, "Bash", "command", "git reset --hard"},
		{"manage_task_send_input_no_input", "manage_task", map[string]any{"Action": "send_input"}, false, "", "", ""},
		{"manage_task_other", "manage_task", map[string]any{"Action": "list"}, true, "manage_task", "command", ""},
		{"run_command_no_key", "run_command", map[string]any{"Cmd": "rm -rf x"}, false, "", "", ""},
		{"write_no_path", "write_to_file", map[string]any{"CodeContent": "x"}, false, "", "", ""},
		{"write_empty_file", "write_to_file", map[string]any{"TargetFile": "/r/e.txt", "EmptyFile": true}, true, "Write", "file_path", "/r/e.txt"},
		{"edit_no_path", "replace_file_content", map[string]any{"ReplacementContent": "x"}, false, "", "", ""},
		{"edit_no_replacement", "replace_file_content", map[string]any{"TargetFile": "/r/a.txt"}, false, "", "", ""},
		{"multi_replace_chunks", "multi_replace_file_content", map[string]any{"TargetFile": "/r/a.txt", "ReplacementChunks": []any{map[string]any{"TargetContent": "a", "ReplacementContent": "b"}}}, true, "Edit", "file_path", "/r/a.txt"},
		{"multi_replace_chunk_no_replacement", "multi_replace_file_content", map[string]any{"TargetFile": "/r/a.txt", "ReplacementChunks": []any{map[string]any{"TargetContent": "a"}}}, false, "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tool, ti, ok := agyToolMap(tc.tool, tc.args)
			if ok != tc.wantOK {
				t.Fatalf("ok=%v, want %v (tool=%q ti=%v)", ok, tc.wantOK, tool, ti)
			}
			if !ok {
				return
			}
			if tool != tc.wantTool || ti[tc.key] != tc.val {
				t.Fatalf("got %q %v, want %q %s=%q", tool, ti, tc.wantTool, tc.key, tc.val)
			}
		})
	}
}
