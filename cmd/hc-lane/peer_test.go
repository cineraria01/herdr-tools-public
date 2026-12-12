package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePool: 시험의 풀 래퍼 이름(개인 설정 worker.proxy로 준다 — 실행 낱말이 종류로 읽히는 범용 이름)
var fakePool = map[string]string{"claude": "poolclaude", "codex": "poolcodex", "agy": "poolagy", "grok": "poolgrok", "cursor": "poolcursor"}

// peerFake: 가짜 풀 래퍼 다섯과 가짜 hc를 둔 폴더. PATH는 그 폴더와 시스템 폴더만(진짜 풀을 부르지 않는다).
// 풀 P: status는 P.status를 찍음(없으면 종료 1), run은 인자를 P.args(한 줄에 하나)·HC_PEER* 환경을 P.env·표준 입력을 P.stdin에
// 적고 P.out을 찍는다. hc: ls는 hc.ls, get <t>는 get.<t>(없으면 not_found 종료 3), run은 인자를 hc.run에 적고 주소 t9, send·kill은 기록
func peerFake(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.MkdirAll(d+"/cfg", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d+"/cfg/config", []byte("worker.proxy poolclaude poolcodex poolagy poolgrok poolcursor\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, k := range peerKinds {
		p := fakePool[k.Name]
		sh := fmt.Sprintf(`#!/bin/sh
D='%s'
case "$1" in
status) [ -f "$D/%[2]s.status" ] || exit 1; cat "$D/%[2]s.status" ;;
run) shift; [ "$1" = -- ] && shift; : >"$D/%[2]s.args"; for a in "$@"; do printf '%%s\n' "$a" >>"$D/%[2]s.args"; done
  env | grep -E '^(HC_PEER|XPOOL_SESSION)' | sort >"$D/%[2]s.env"; cat >"$D/%[2]s.stdin"; cat "$D/%[2]s.out" ;;
esac
`, d, p)
		if err := os.WriteFile(filepath.Join(d, p), []byte(sh), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	hc := fmt.Sprintf(`#!/bin/sh
D='%s'
echo "$*" >>"$D/hc.log"
case "$1" in
ls) cat "$D/hc.ls" ;;
get) [ -f "$D/get.$2" ] || { echo '{"error":{"kind":"not_found","message":"없음"}}'; exit 3; }; cat "$D/get.$2" ;;
run) printf '%%s\n' "$@" >"$D/hc.run"; echo '{"address":"t9","name":"x"}' ;;
send) echo "$3" >>"$D/hc.sent" ;;
read) printf 'a\nb\nc\n' ;;
kill) echo "$2" >>"$D/hc.killed" ;;
esac
`, d)
	if err := os.WriteFile(filepath.Join(d, "hc"), []byte(hc), 0o755); err != nil {
		t.Fatal(err)
	}
	put := map[string]string{
		"poolclaude.status": `{"ok":true,"running":true,"usableCount":2,"accounts":[]}`,
		"poolcodex.status":  `{"pool":"codex","ok":true,"running":true,"accounts":[{"usable":true}]}`,
		"poolagy.status":    `{"pool":"agy","ok":true,"running":true,"accounts":[{"usable":false}]}`,
		"poolcursor.status": `{"ok":false}`,
		"poolclaude.out":    `{"type":"result","result":"답 claude","session_id":"sid-c1"}`,
		"poolcodex.out":     "{\"type\":\"thread.started\",\"thread_id\":\"th-1\"}\n{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"답 codex\"}}\n",
		"poolagy.out":       "답 agy\n",
		"poolgrok.out":      "답 grok\n",
		"poolcursor.out":    "답 cursor\n",
		"hc.ls": `{"terminals":[{"address":"t9","state":"live","status":"working","agent":"codex","cwd":"/r","name":"peer-a","turn":3,"labels":{"hc-peer":"1","hc-peer-agent":"codex","hc-peer-owner":"t1"}},` +
			`{"address":"t2","state":"live","status":"idle","cwd":"/r","name":"lane","labels":{}}],"machines":[]}`,
		"get.t9": `{"address":"t9","state":"live","status":{"state":"idle"},"cwd":"/r","name":"peer-a","pid":5,"created_ms":1,"turn":3,"labels":{"hc-peer":"1"},"foreground":{"argv":["codex"],"pid":7}}`,
		"get.t1": `{"address":"t1","state":"live","status":{"state":"idle"},"cwd":"/r","name":"boss","pid":5,"created_ms":1,"labels":{},"foreground":{"argv":["claude"],"pid":7}}`,
	}
	for f, s := range put {
		if err := os.WriteFile(filepath.Join(d, f), []byte(s+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", d+":/usr/bin:/bin")
	t.Setenv("XDG_STATE_HOME", filepath.Join(d, "state"))
	t.Setenv("HERDR_TOOLS_CONFIG", filepath.Join(d, "cfg"))
	t.Setenv("HC_PEER_DEPTH", "")
	t.Setenv("HC_TERMINAL_ID", "t1")
	t.Setenv("XPOOL_SESSION_SUPERVISED", "1") // 지휘 세션 감독 표식 — 자식(P.env의 HC_PEER*만 남아야)에 넘기지 않는다
	t.Setenv("HC_PEER_CALL", "")
	return d
}

func peerCall(t *testing.T, in string, a ...string) (string, string, int) {
	t.Helper()
	var o, e bytes.Buffer
	rc := peerRun(a, strings.NewReader(in), &o, &e)
	return o.String(), e.String(), rc
}

func readF(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return string(b)
}

func TestPeerKindAlias(t *testing.T) {
	for in, want := range map[string]string{"claude-code": "claude", "Antigravity": "agy", "teambuild": "cursor", "cursor-agent": "cursor", "grok": "grok"} {
		if k, ok := peerKindOf(in); !ok || k.Name != want {
			t.Errorf("%s → %v %v, 바람 %s", in, k.Name, ok, want)
		}
	}
	if _, ok := peerKindOf("gemini"); ok {
		t.Error("모르는 종류를 받았다")
	}
}

func TestPeerStatusJSON(t *testing.T) {
	peerFake(t)
	o, e, rc := peerCall(t, "", "status", "--json")
	if rc != 0 {
		t.Fatalf("rc %d: %s", rc, e)
	}
	var st peerStatus
	if err := json.Unmarshal([]byte(o), &st); err != nil {
		t.Fatalf("%v: %s", err, o)
	}
	want := map[string]string{"claude": "ok", "codex": "ok", "agy": "empty", "grok": "down", "cursor": "down"}
	for _, p := range st.Agents {
		if p.State != want[p.Agent] {
			t.Errorf("%s 상태 %s, 바람 %s", p.Agent, p.State, want[p.Agent])
		}
	}
	if st.Agents[0].Usable != 2 {
		t.Errorf("claude 쓸 계정 %d", st.Agents[0].Usable)
	}
	if len(st.Peers) != 1 || st.Peers[0].Address != "t9" || st.Peers[0].Agent != "codex" || st.Peers[0].Turn != "3" || st.Peers[0].Owner != "t1" {
		t.Errorf("동료 %+v", st.Peers)
	}
	// 래퍼가 없으면 missing
	if err := os.Remove(filepath.Join(filepath.SplitList(os.Getenv("PATH"))[0], "poolgrok")); err != nil {
		t.Fatal(err)
	}
	if p := peerPoolOf(peerKinds[3]); p.State != "missing" {
		t.Errorf("래퍼 없음 → %s", p.State)
	}
}

func TestPeerAskAdapters(t *testing.T) {
	for _, c := range []struct {
		agent, want string
		args        []string
		argv        []string // 인자에 차례로 들어 있어야 할 것
		stdin       bool     // 프롬프트를 표준 입력으로
	}{
		{"claude", "답 claude", []string{"--model", "claude-opus-5-5", "--effort", "high"},
			[]string{"-p", "--output-format", "json", "--dangerously-skip-permissions", "--model", "claude-opus-5-5", "--effort", "high"}, false},
		{"codex", "답 codex", []string{"--model", "gpt-x", "--effort", "medium", "--cwd", "/tmp"},
			[]string{"-c", "model_reasoning_effort=medium", "exec", "--skip-git-repo-check", "-s", "read-only", "-m", "gpt-x", "-C", "/tmp", "--json", "-"}, true},
		{"antigravity", "답 agy", []string{"--model", "g3"}, []string{"--dangerously-skip-permissions", "--disable-slash-commands", "-p"}, false},
		{"grok", "답 grok", []string{"--cwd", "/tmp"}, []string{"--always-approve", "-p"}, false},
		{"cursor", "답 cursor", nil, []string{"-p"}, false},
	} {
		t.Run(c.agent, func(t *testing.T) {
			d := peerFake(t)
			for _, k := range peerKinds { // 모든 풀을 ok로
				if err := os.WriteFile(filepath.Join(d, fakePool[k.Name]+".status"), []byte(`{"ok":true,"running":true,"usableCount":1}`), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			o, e, rc := peerCall(t, "", append(append([]string{"ask", "--agent", c.agent}, c.args...), "설계를 봐 줘")...)
			if rc != 0 || strings.TrimSpace(o) != c.want {
				t.Fatalf("rc %d 출력 %q 오류 %q", rc, o, e)
			}
			k, _ := peerKindOf(c.agent)
			pool := fakePool[k.Name]
			args := readF(t, filepath.Join(d, pool+".args"))
			if !strings.Contains(args, strings.Join(c.argv, "\n")+"\n") {
				t.Errorf("인자에 %q 없음:\n%s", c.argv, args)
			}
			src := args
			if c.stdin {
				src = readF(t, filepath.Join(d, pool+".stdin"))
			}
			if !strings.Contains(src, "설계를 봐 줘") || !strings.Contains(src, peerPreamble) || !strings.Contains(src, peerReadOnly) {
				t.Errorf("프롬프트(머리말·읽기 전용·질문)가 없다:\n%s", src)
			}
			if env := readF(t, filepath.Join(d, pool+".env")); env != "HC_PEER_CALL=1\nHC_PEER_DEPTH=1\n" {
				t.Errorf("자식 환경 %q", env)
			}
		})
	}
}

func TestPeerAskSession(t *testing.T) {
	d := peerFake(t)
	if err := os.WriteFile(filepath.Join(d, "poolcursor.status"), []byte(`{"ok":true,"running":true,"usableCount":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ask := func(agent, q string) string {
		t.Helper()
		if _, e, rc := peerCall(t, q, "ask", "--agent", agent, "--session", "rev1"); rc != 0 {
			t.Fatalf("rc %d: %s", rc, e)
		}
		return ""
	}
	// claude: 두 번째는 저장된 세션 ID로 재개
	ask("claude", "첫 질문")
	ask("claude", "둘째 질문")
	if a := readF(t, filepath.Join(d, "poolclaude.args")); !strings.Contains(a, "--resume\nsid-c1\n") || strings.Contains(a, "첫 질문") {
		t.Errorf("claude 재개 인자:\n%s", a)
	}
	// 다른 회사로 넘어가면(cursor — 세션 ID 없음) 지난 대화를 붙인다
	ask("cursor", "셋째 질문")
	if a := readF(t, filepath.Join(d, "poolcursor.args")); !strings.Contains(a, "둘째 질문") || !strings.Contains(a, "답 claude") || !strings.Contains(a, "셋째 질문") {
		t.Errorf("cursor 맥락 첨부:\n%s", a)
	}
	// codex: 처음은 맥락 첨부, 그다음은 exec resume <thread_id>
	ask("codex", "넷째 질문")
	ask("codex", "다섯째 질문")
	if a := readF(t, filepath.Join(d, "poolcodex.args")); !strings.Contains(a, "exec\nresume\n--skip-git-repo-check\n-c\nsandbox_mode=\"read-only\"\n--json\nth-1\n-\n") {
		t.Errorf("codex 재개 인자:\n%s", a)
	}
	p := filepath.Join(d, "state", "herdr-tools", "peers", "rev1.json")
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("세션 파일 %v %v", st, err)
	}
	var s peerSession
	if err := json.Unmarshal([]byte(readF(t, p)), &s); err != nil || s.Agent != "codex" || s.NativeID != "th-1" || len(s.Turns) != 5 {
		t.Errorf("세션 %+v %v", s, err)
	}
	if _, e, rc := peerCall(t, "q", "ask", "--agent", "claude", "--session", "../x"); rc != 1 || !strings.Contains(e, "세션 이름") {
		t.Errorf("나쁜 세션 이름 rc %d %s", rc, e)
	}
}

func TestPeerAskRefuse(t *testing.T) {
	d := peerFake(t)
	t.Setenv("HC_PEER_DEPTH", "2")
	if _, e, rc := peerCall(t, "", "ask", "--agent", "claude", "질문"); rc != 1 || !strings.Contains(e, "깊이 2") {
		t.Errorf("깊이 rc %d %s", rc, e)
	}
	if _, err := os.Stat(filepath.Join(d, "poolclaude.args")); err == nil {
		t.Error("깊이 상한인데 풀을 불렀다")
	}
	t.Setenv("HC_PEER_DEPTH", "1")
	_, e, rc := peerCall(t, "", "ask", "--agent", "agy", "질문")
	if rc != 1 || !strings.Contains(e, "empty") || !strings.Contains(e, "claude·codex") {
		t.Errorf("풀 없음 rc %d %s", rc, e)
	}
	if _, e, rc := peerCall(t, "", "ask", "질문"); rc != 2 || !strings.Contains(e, "--agent") {
		t.Errorf("--agent 없음 rc %d %s", rc, e)
	}
	if _, _, rc := peerCall(t, "", "ask", "--agent", "claude"); rc != 2 {
		t.Errorf("빈 질문 rc %d", rc)
	}
}

func TestPeerBusLifecycle(t *testing.T) {
	d := peerFake(t)
	o, e, rc := peerCall(t, "", "spawn", "--agent", "codex", "--name", "rv1", "--cwd", "/tmp", "--", "이 파일을 봐")
	if rc != 0 || !strings.HasPrefix(o, "t9\trv1") {
		t.Fatalf("spawn rc %d %q %s", rc, o, e)
	}
	run := readF(t, filepath.Join(d, "hc.run"))
	for _, w := range []string{"--label\nhc-peer=1\n", "--label\nhc-peer-agent=codex\n", "--label\nhc-peer-owner=t1\n", "env\nHC_PEER_CALL=1\nHC_PEER_DEPTH=1\npoolcodex\nrun\n--\n", peerReadOnly, "이 파일을 봐"} {
		if !strings.Contains(run, w) {
			t.Errorf("hc run 인자에 %q 없음:\n%s", w, run)
		}
	}
	if _, e, rc := peerCall(t, "", "send", "t9", "후속", "질문"); rc != 0 || readF(t, filepath.Join(d, "hc.sent")) != "후속 질문\n" {
		t.Errorf("send rc %d %s", rc, e)
	}
	if _, _, rc := peerCall(t, "", "send", "t7", "x"); rc != 1 {
		t.Errorf("없는 터미널 send rc %d", rc)
	}
	// 보낸 뒤 턴이 끝나 turn 4(보낸 직후 turn 3 그대로면 옛 화면이라 주지 않는다 — ht-audit-fix-1212 L7, fix1212n2_peer_test.go)
	if err := os.WriteFile(filepath.Join(d, "get.t9"), []byte(strings.Replace(readF(t, filepath.Join(d, "get.t9")), `"turn":3`, `"turn":4`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	o, _, rc = peerCall(t, "", "read", "t9", "--lines", "2", "--wait", "1", "--json")
	var r peerReadRes
	if rc != 0 || json.Unmarshal([]byte(o), &r) != nil || r.Status != "idle" || r.Turn != "4" || r.Screen != "b\nc" {
		t.Errorf("read rc %d %q", rc, o)
	}
	o, _, _ = peerCall(t, "", "list", "--json")
	if !strings.Contains(o, `"address": "t9"`) || strings.Contains(o, `"t2"`) {
		t.Errorf("list %s", o)
	}
	// 안전: 라벨 hc-peer=1 없는 일반 터미널은 끄지 않는다
	if _, e, rc := peerCall(t, "", "close", "t1"); rc != 1 || !strings.Contains(e, "동료 터미널") {
		t.Errorf("일반 터미널 close rc %d %s", rc, e)
	}
	if _, err := os.Stat(filepath.Join(d, "hc.killed")); err == nil {
		t.Fatal("일반 터미널을 껐다")
	}
	if _, e, rc := peerCall(t, "", "close", "t9"); rc != 0 || readF(t, filepath.Join(d, "hc.killed")) != "t9\n" {
		t.Errorf("close rc %d %s", rc, e)
	}
}

func TestPeerMCP(t *testing.T) {
	peerFake(t)
	reqs := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"peer_status","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"peer_ask","arguments":{"agent":"claude","prompt":"리뷰해 줘"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"peer_ask","arguments":{"agent":"claude"}}}`,
	}
	check := func(t *testing.T, resps []map[string]any) {
		t.Helper()
		if len(resps) != 5 {
			t.Fatalf("응답 %d개(알림에는 답하지 않아야): %v", len(resps), resps)
		}
		if r := resps[0]["result"].(map[string]any); r["protocolVersion"] != "2025-03-26" {
			t.Errorf("initialize %v", r)
		}
		if tl := resps[1]["result"].(map[string]any)["tools"].([]any); len(tl) != 6 {
			t.Errorf("도구 %d개", len(tl))
		}
		text := func(i int) (string, bool) {
			r := resps[i]["result"].(map[string]any)
			return r["content"].([]any)[0].(map[string]any)["text"].(string), r["isError"].(bool)
		}
		if s, bad := text(2); bad || !strings.Contains(s, `"agent": "claude"`) {
			t.Errorf("peer_status %v %s", bad, s)
		}
		if s, bad := text(3); bad || s != "답 claude" {
			t.Errorf("peer_ask %v %q", bad, s)
		}
		if s, bad := text(4); !bad || !strings.Contains(s, "prompt") {
			t.Errorf("인자 빠진 peer_ask %v %q", bad, s)
		}
	}
	t.Run("ndjson", func(t *testing.T) {
		o, e, rc := peerCall(t, strings.Join(reqs, "\n")+"\n", "mcp")
		if rc != 0 {
			t.Fatalf("rc %d %s", rc, e)
		}
		var rs []map[string]any
		for _, l := range strings.Split(strings.TrimSpace(o), "\n") {
			var m map[string]any
			if err := json.Unmarshal([]byte(l), &m); err != nil {
				t.Fatalf("줄 하나가 JSON이 아님 %q", l)
			}
			rs = append(rs, m)
		}
		check(t, rs)
	})
	t.Run("content-length", func(t *testing.T) {
		var in strings.Builder
		for _, r := range reqs {
			fmt.Fprintf(&in, "Content-Length: %d\r\n\r\n%s", len(r), r)
		}
		o, e, rc := peerCall(t, in.String(), "mcp")
		if rc != 0 {
			t.Fatalf("rc %d %s", rc, e)
		}
		var rs []map[string]any
		for o != "" {
			if !strings.HasPrefix(o, "Content-Length: ") {
				t.Fatalf("머리 틀 아님 %q", o)
			}
			h, rest, _ := strings.Cut(o, "\r\n\r\n")
			var n int
			fmt.Sscanf(h, "Content-Length: %d", &n)
			var m map[string]any
			if err := json.Unmarshal([]byte(rest[:n]), &m); err != nil {
				t.Fatal(err)
			}
			rs, o = append(rs, m), rest[n:]
		}
		check(t, rs)
	})
}
