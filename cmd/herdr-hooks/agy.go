package main

// 안티그레비티(Antigravity) hooks.json PreToolUse 입출력 어댑터.
// 판정 엔진 다섯(cotenant-guard·kill-by-lookup-guard·hc-lane-wait-guard·lane-no-shell-edit·loop-no-question)은 그대로 두고,
// 안티그레비티 훅 JSON(toolCall.name·args, conversationId, cwd)을 기존 입력 모양으로 옮긴 뒤 결과를 종료 0 +
// {"decision":"allow"|"deny","reason":"…"}로 내보낸다(안티그레비티는 0 아닌 종료를 훅 실패로 보아 fail-open 통과시키므로
// 막을 때도 반드시 종료 0 + decision:"deny"를 내야 한다).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"herdr-tools/internal/oplog"
)

type agyOut struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

// parseAgyInput: 단일 JSON 객체이고 Claude 키(tool_name·tool_input) 없이 안티그레비티 키(toolCall·hookEventName·conversationId)가 있으면 참
func parseAgyInput(in []byte) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(in))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return nil, false
	}
	if _, has := m["tool_name"]; has {
		return nil, false
	}
	if _, has := m["tool_input"]; has {
		return nil, false
	}
	_, hasTC := m["toolCall"]
	_, hasEv := m["hookEventName"]
	_, hasCID := m["conversationId"]
	if !hasTC && !hasEv && !hasCID {
		return nil, false
	}
	return m, true
}

// callAgy: 안티그레비티 PreToolUse 훅 실행 — 종료 코드는 늘 0이고 차단·허용은 stdout JSON decision으로 알린다
func callAgy(name string, m map[string]any, stdout, stderr io.Writer) (code int) {
	if ev, has := m["hookEventName"]; has {
		evs, ok := ev.(string)
		if !ok || (evs != "" && evs != "PreToolUse") {
			writeAgyJSON(stdout, map[string]any{})
			return 0
		}
	}
	claudeIn, ok := agyToClaude(m)
	if !ok {
		if name == "cotenant-guard" {
			writeAgyDecision(stdout, "deny", "cotenant-guard: 훅 입력 JSON(toolCall)을 읽지 못했다")
			return 0
		}
		writeAgyDecision(stdout, "allow", "")
		return 0
	}
	var outBuf, errBuf bytes.Buffer
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Sprintf("%s: 내부 오류(%v)", name, r)
			fmt.Fprintln(stderr, msg)
			rc := 0
			if name == "cotenant-guard" {
				rc = 1
			}
			oplog.Log("herdr-hooks", name, oplog.Panic, rc, msg)
			if name == "cotenant-guard" {
				writeAgyDecision(stdout, "deny", msg)
			} else {
				writeAgyDecision(stdout, "allow", "")
			}
			code = 0
		}
	}()
	rc := hooks[name](claudeIn, &outBuf, &errBuf)
	if rc != 0 {
		reason := strings.TrimSpace(errBuf.String())
		if reason == "" {
			reason = name + ": 차단됨"
		}
		writeAgyDecision(stdout, "deny", reason)
		return 0
	}
	writeAgyDecision(stdout, "allow", agyExtractWarn(outBuf.Bytes()))
	return 0
}

func writeAgyDecision(w io.Writer, decision, reason string) {
	writeAgyJSON(w, agyOut{Decision: decision, Reason: reason})
}

func writeAgyJSON(w io.Writer, v any) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) == nil {
		w.Write(b.Bytes()) //nolint:errcheck // 표준 출력
	}
}

func agyExtractWarn(b []byte) string {
	if len(bytes.TrimSpace(b)) == 0 {
		return ""
	}
	var out struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if json.Unmarshal(b, &out) != nil {
		return ""
	}
	return strings.TrimSpace(out.HookSpecificOutput.AdditionalContext)
}

func agyToClaude(m map[string]any) ([]byte, bool) {
	sid, ok := agyOptStr(m, "conversationId")
	if !ok {
		return nil, false
	}
	cwd, ok := agyOptStr(m, "cwd")
	if !ok {
		return nil, false
	}
	if cwd == "" {
		if ws, isArr := m["workspacePaths"].([]any); isArr && len(ws) > 0 {
			if s, isStr := ws[0].(string); isStr {
				cwd = s
			}
		}
	}
	tcRaw, hasTC := m["toolCall"]
	if !hasTC {
		return nil, false
	}
	tc, ok := tcRaw.(map[string]any)
	if !ok || tc == nil {
		return nil, false
	}
	tname, ok := agyOptStr(tc, "name")
	if !ok || tname == "" {
		return nil, false
	}
	var args map[string]any
	if ar, has := tc["args"]; has && ar != nil {
		args, ok = ar.(map[string]any)
		if !ok {
			return nil, false
		}
	}
	ctool, ti, ok := agyToolMap(tname, args)
	if !ok {
		return nil, false
	}
	out := map[string]any{
		"session_id": sid,
		"agent_id":   "",
		"cwd":        cwd,
		"tool_name":  ctool,
		"tool_input": ti,
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, false
	}
	return b, true
}

func agyToolMap(tname string, args map[string]any) (string, map[string]any, bool) {
	switch tname {
	case "run_command":
		cmd, ok := agyFirstStr(args, "CommandLine", "command")
		if !ok {
			return "", nil, false
		}
		return "Bash", map[string]any{"command": cmd, "run_in_background": false, "file_path": ""}, true
	case "write_file", "write_to_file":
		fp, ok1 := agyFirstStr(args, "Path", "TargetFile", "file_path")
		ct, ok2 := agyFirstStr(args, "Content", "CodeContent", "content")
		if !ok1 || !ok2 {
			return "", nil, false
		}
		return "Write", map[string]any{"file_path": fp, "content": ct, "command": ""}, true
	case "edit_file", "replace_file_content", "multi_replace_file_content":
		fp, ok1 := agyFirstStr(args, "Path", "TargetFile", "file_path")
		rp, ok2 := agyFirstStr(args, "Replacement", "ReplacementContent", "new_string")
		eds, ok3 := agyEdits(args)
		if !ok1 || !ok2 || !ok3 {
			return "", nil, false
		}
		ti := map[string]any{"file_path": fp, "new_string": rp, "command": ""}
		if len(eds) > 0 {
			ti["edits"] = eds
		}
		return "Edit", ti, true
	case "ask_question":
		return "AskUserQuestion", map[string]any{"file_path": "", "command": ""}, true
	default:
		return tname, map[string]any{"file_path": "", "command": ""}, true
	}
}

func agyOptStr(m map[string]any, key string) (string, bool) {
	if m == nil {
		return "", true
	}
	v, has := m[key]
	if !has || v == nil {
		return "", true
	}
	s, ok := v.(string)
	return s, ok
}

func agyFirstStr(m map[string]any, keys ...string) (string, bool) {
	for _, k := range keys {
		if m != nil {
			if _, has := m[k]; has {
				return agyOptStr(m, k)
			}
		}
	}
	return "", true
}

func agyEdits(args map[string]any) ([]map[string]any, bool) {
	if args == nil {
		return nil, true
	}
	var raw any
	for _, k := range []string{"Edits", "ReplacementChunks", "edits"} {
		if v, has := args[k]; has && v != nil {
			raw = v
			break
		}
	}
	if raw == nil {
		return nil, true
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]map[string]any, 0, len(arr))
	for _, elem := range arr {
		em, ok := elem.(map[string]any)
		if !ok {
			return nil, false
		}
		ns, ok := agyFirstStr(em, "Replacement", "ReplacementContent", "new_string")
		if !ok {
			return nil, false
		}
		out = append(out, map[string]any{"new_string": ns})
	}
	return out, true
}
