package main

// peerask.go: hc-lane peer ask — 다른 회사 에이전트에게 한 번 묻고 답을 받는다. --session이면 대화를 이어 간다:
// 네이티브 세션 ID를 주는 CLI(claude·codex, JSON에 ID가 있으면 agy)는 그 ID로 재개, 아니면 직전 대화 요약을 프롬프트에 붙인다.
// 재귀 폭주는 HC_PEER_DEPTH로 막는다(자식에 HC_PEER_CALL=1·HC_PEER_DEPTH=<d+1>)

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/atomic"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/toolcfg"
)

const (
	peerMaxDepth   = 2   // HC_PEER_DEPTH가 이 값 이상이면 더 부르지 않는다
	peerDefTimeout = 300 // ask 기본 상한(초)
	peerKeepTurns  = 6   // 세션 파일에 남기는 최근 턴
	peerTurnMax    = 2000
	peerPreamble   = "너는 지휘 에이전트의 요청을 받은 동료(peer) 에이전트다. 한국어로 핵심과 근거만 간결하게 답하고, 다시 hc-lane peer를 재귀 호출하지 마라."
	peerReadOnly   = "파일을 수정하거나 커밋하지 말고 읽기·분석만 수행하라."
)

// peerAskReq: ask 한 번의 요청(CLI·MCP가 같은 것을 채운다)
type peerAskReq struct {
	Agent, Model, Effort, Cwd, Session, Machine, Prompt string
	Timeout                                             int
	AllowWrite                                          bool
}

// peerTurn·peerSession: 세션 파일 꼴(~/.local/state/herdr-tools/peers/<이름>.json)
type peerTurn struct {
	At    string `json:"at"`
	Agent string `json:"agent"`
	Q     string `json:"q"`
	A     string `json:"a"`
}

type peerSession struct {
	Agent    string     `json:"agent"`
	NativeID string     `json:"native_id,omitempty"`
	Turns    []peerTurn `json:"turns"`
}

var peerSessRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func peerStateDir() string {
	s := os.Getenv("XDG_STATE_HOME")
	if s == "" {
		s = filepath.Join(os.Getenv("HOME"), ".local/state")
	}
	return filepath.Join(s, "herdr-tools", "peers")
}

func peerSessPath(n string) string { return filepath.Join(peerStateDir(), n+".json") }

func peerSessLoad(n string) (peerSession, error) {
	var s peerSession
	b, ok, err := atomic.Read(peerSessPath(n))
	if err != nil || !ok {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("세션 %s 파일을 못 읽음: %w", n, err)
	}
	return s, nil
}

func peerSessSave(n string, s peerSession) error {
	if len(s.Turns) > peerKeepTurns {
		s.Turns = s.Turns[len(s.Turns)-peerKeepTurns:]
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(peerStateDir(), 0o700); err != nil {
		return fmt.Errorf("세션 폴더를 못 만듦: %w", err)
	}
	return atomic.WriteFileMode(peerSessPath(n), append(b, '\n'), 0o600)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// peerDepth: 지금 깊이(HC_PEER_DEPTH, 없거나 못 읽으면 0)
func peerDepth() int {
	d, err := strconv.Atoi(os.Getenv("HC_PEER_DEPTH"))
	if err != nil || d < 0 {
		return 0
	}
	return d
}

// peerPrompt: 머리말(+읽기 전용) + 이어 붙일 지난 대화 + 질문
func peerPrompt(r peerAskReq, ctxTurns []peerTurn) string {
	var b strings.Builder
	b.WriteString(peerPreamble)
	if !r.AllowWrite {
		b.WriteString(" " + peerReadOnly)
	}
	if len(ctxTurns) > 0 {
		b.WriteString("\n\n지난 대화(요약, 오래된 것부터):\n")
		for _, t := range ctxTurns {
			fmt.Fprintf(&b, "[질문] %s\n[%s 답] %s\n", clip(t.Q, 1500), t.Agent, clip(t.A, 1500))
		}
	}
	b.WriteString("\n\n" + r.Prompt)
	return b.String()
}

// peerArgv: 종류별 비대화 실행 인자(풀 래퍼 run -- …). stdin이 비지 않으면 프롬프트를 표준 입력으로
func peerArgv(k peerKind, pool string, r peerAskReq, prompt, sid string) (argv []string, stdin string) {
	opt := func(flag, v string) []string {
		if v == "" {
			return nil
		}
		return []string{flag, v}
	}
	a := []string{pool, "run", "--"}
	switch k.Name {
	case "claude":
		a = append(a, "-p", "--output-format", "json", "--dangerously-skip-permissions")
		a = append(append(append(a, opt("--model", r.Model)...), opt("--effort", r.Effort)...), opt("--resume", sid)...)
		return append(a, prompt), ""
	case "codex":
		if r.Effort != "" {
			a = append(a, "-c", "model_reasoning_effort="+r.Effort)
		}
		if sid != "" { // exec resume에는 -s·-C가 없다 — 샌드박스는 설정 덮기로
			a = append(a, "exec", "resume", "--skip-git-repo-check")
			if !r.AllowWrite {
				a = append(a, "-c", `sandbox_mode="read-only"`)
			}
			return append(append(append(a, opt("-m", r.Model)...), "--json", sid), "-"), prompt
		}
		a = append(a, "exec", "--skip-git-repo-check")
		if !r.AllowWrite {
			a = append(a, "-s", "read-only")
		}
		return append(append(append(a, opt("-m", r.Model)...), opt("-C", r.Cwd)...), "--json", "-"), prompt
	case "agy":
		a = append(a, "--dangerously-skip-permissions", "--disable-slash-commands", "-p", prompt)
		return append(append(append(a, opt("--model", r.Model)...), opt("--effort", r.Effort)...), opt("--conversation", sid)...), ""
	case "grok":
		a = append(a, "--always-approve", "-p", prompt)
		return append(append(a, opt("--cwd", r.Cwd)...), opt("-r", sid)...), ""
	}
	a = append(a, "-p", prompt, "--output-format", "text", "--yolo", "--trust") // cursor
	return append(a, opt("--model", r.Model)...), ""
}

// peerCustom: 설정 peer.<종류> 틀이 있으면 그 인자({prompt}·{model}·{effort}·{cwd} 자리, {prompt}가 없으면 끝에 붙임)
func peerCustom(k peerKind, r peerAskReq, prompt string) ([]string, bool, error) {
	tpl, ok, err := toolcfg.Get(toolcfg.Dir(), "peer."+k.Name)
	if err != nil {
		return nil, false, fmt.Errorf("설정 peer.%s 를 못 읽음: %w", k.Name, err)
	}
	if !ok || strings.TrimSpace(tpl) == "" {
		return nil, false, nil
	}
	ws := shellWords(tpl)
	if len(ws) == 0 {
		return nil, false, fmt.Errorf("설정 peer.%s 틀을 인자로 나누지 못함", k.Name)
	}
	rep := strings.NewReplacer("{model}", r.Model, "{effort}", r.Effort, "{cwd}", r.Cwd)
	had := false
	for i, w := range ws {
		if w == "{prompt}" {
			ws[i], had = prompt, true
			continue
		}
		ws[i] = rep.Replace(w)
	}
	if !had {
		ws = append(ws, prompt)
	}
	return ws, true, nil
}

// peerParseOut: 종류별 출력에서 답 본문과 네이티브 세션 ID. claude는 결과 JSON, codex는 JSON 사건 줄, 나머지는 JSON이면 그 칸, 아니면 글 그대로
func peerParseOut(kind, out string) (text, sid string, err error) {
	switch kind {
	case "codex":
		sc := bufio.NewScanner(strings.NewReader(out))
		sc.Buffer(make([]byte, 0, 1<<16), 1<<24)
		for sc.Scan() {
			var e struct {
				ThreadID  string `json:"thread_id"`
				SessionID string `json:"session_id"`
				Item      struct{ Type, Text string }
				Msg       struct {
					Type, Message string
					SessionID     string `json:"session_id"`
				}
			}
			if json.Unmarshal(sc.Bytes(), &e) != nil {
				continue
			}
			for _, id := range []string{e.ThreadID, e.SessionID, e.Msg.SessionID} {
				if id != "" {
					sid = id
				}
			}
			if e.Item.Type == "agent_message" && e.Item.Text != "" {
				text = e.Item.Text
			} else if e.Msg.Type == "agent_message" && e.Msg.Message != "" {
				text = e.Msg.Message
			}
		}
		if text == "" {
			return "", sid, errors.New("codex 응답에 에이전트 답(agent_message)이 없다")
		}
		return text, sid, nil
	}
	if t, id, ok := peerJSONOut(out); ok {
		if kind == "claude" && t == "" {
			return "", id, errors.New("claude 응답 JSON에 result가 없다")
		}
		return t, id, nil
	}
	if kind == "claude" {
		return "", "", errors.New("claude 응답이 JSON이 아니다")
	}
	return strings.TrimSpace(out), "", nil
}

// peerJSONOut: 출력(전체 또는 마지막 { 줄)이 JSON 객체면 답 칸·세션 칸
func peerJSONOut(out string) (text, sid string, ok bool) {
	try := func(s string) bool {
		var m map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(s)), &m) != nil {
			return false
		}
		for _, k := range []string{"result", "response", "text", "output"} {
			if v, _ := m[k].(string); v != "" && text == "" {
				text = v
			}
		}
		for _, k := range []string{"session_id", "sessionId", "conversation_id", "conversationId"} {
			if v, _ := m[k].(string); v != "" && sid == "" {
				sid = v
			}
		}
		return true
	}
	if try(out) {
		return text, sid, true
	}
	ls := strings.Split(strings.TrimSpace(out), "\n")
	for i := len(ls) - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(ls[i]), "{") && try(ls[i]) {
			return text, sid, true
		}
	}
	return "", "", false
}

// peerUsableOthers: 지금 ok인 다른 종류 이름
func peerUsableOthers(pools []peerPool, except string) string {
	var ok []string
	for _, p := range pools {
		if p.State == "ok" && p.Agent != except {
			ok = append(ok, p.Agent)
		}
	}
	if len(ok) == 0 {
		return "없음"
	}
	return strings.Join(ok, "·")
}

// peerAsk: 로컬에서 묻고 답 본문(세션이면 기록까지). 오류 글은 지휘가 바로 다른 종류를 고를 수 있게 쓴다
func peerAsk(r peerAskReq) (string, error) {
	k, ok := peerKindOf(r.Agent)
	if !ok {
		return "", fmt.Errorf("모르는 에이전트 %q — %s", r.Agent, peerKindNames())
	}
	if d := peerDepth(); d >= peerMaxDepth {
		return "", fmt.Errorf("동료 호출 깊이 %d가 상한 %d에 닿았다(HC_PEER_DEPTH) — 동료 안에서 다시 동료를 부르지 않는다", d, peerMaxDepth)
	}
	if strings.TrimSpace(r.Prompt) == "" {
		return "", errors.New("물을 글이 없다")
	}
	if r.Session != "" && !peerSessRe.MatchString(r.Session) {
		return "", fmt.Errorf("세션 이름은 A-Z a-z 0-9 _ - 64자 이하: %q", r.Session)
	}
	var sess peerSession
	if r.Session != "" {
		var err error
		if sess, err = peerSessLoad(r.Session); err != nil {
			return "", err
		}
	}
	pl := peerPoolOf(k)
	if pl.State != "ok" {
		return "", fmt.Errorf("%s 풀(%s)을 이 기계에서 쓸 수 없다(%s) — 지금 쓸 수 있는 다른 회사: %s", k.Name, pl.Pool, pl.State,
			peerUsableOthers(peerPools(), k.Name))
	}
	argv, stdin, err := peerBuild(k, pl.Pool, r, sess)
	if err != nil {
		return "", err
	}
	out, err := peerExec(r, argv, stdin)
	if err != nil {
		return "", fmt.Errorf("%s 실행 실패: %w", k.Name, err)
	}
	text, sid, err := peerParseOut(k.Name, out)
	if err != nil {
		return "", err
	}
	if r.Session != "" {
		if sess.Agent != k.Name {
			sess.NativeID = ""
		}
		sess.Agent = k.Name
		if sid != "" {
			sess.NativeID = sid
		}
		sess.Turns = append(sess.Turns, peerTurn{utc(), k.Name, clip(r.Prompt, peerTurnMax), clip(text, peerTurnMax)})
		if err := peerSessSave(r.Session, sess); err != nil {
			return text, fmt.Errorf("답은 받았지만 세션 %s 을 못 적음: %w", r.Session, err)
		}
	}
	return text, nil
}

// peerBuild: 세션 상태에 맞는 실행 인자 — 같은 종류의 네이티브 ID가 있으면 재개, 아니면 지난 대화를 붙인다. 설정 틀이 있으면 그것
func peerBuild(k peerKind, pool string, r peerAskReq, sess peerSession) ([]string, string, error) {
	recent := sess.Turns
	if len(recent) > 3 {
		recent = recent[len(recent)-3:]
	}
	if ws, ok, err := peerCustom(k, r, peerPrompt(r, recent)); err != nil || ok {
		return ws, "", err // 설정 틀은 네이티브 재개를 모른다 — 늘 지난 대화를 붙인다
	}
	sid, ctxTurns := "", recent
	if sess.Agent == k.Name && sess.NativeID != "" {
		sid, ctxTurns = sess.NativeID, nil
	}
	argv, stdin := peerArgv(k, pool, r, peerPrompt(r, ctxTurns), sid)
	return argv, stdin, nil
}

// peerExec: 상한 안에서 실행(무리째 거둠 — proc). 0이 아니면 표준 오류 끝 몇 줄을 까닭으로
func peerExec(r peerAskReq, argv []string, stdin string) (string, error) {
	sec := r.Timeout
	if sec <= 0 {
		sec = peerDefTimeout
	}
	c := exec.Command(argv[0], argv[1:]...)
	c.Dir = r.Cwd
	c.Env = append(peerChildEnv(os.Environ()), "HC_PEER_CALL=1", "HC_PEER_DEPTH="+strconv.Itoa(peerDepth()+1))
	if r.AllowWrite { // 쓰기 동료만 리드 표식(위임 임대 — peerowner.go). --on은 그 기계의 ask가 정한다
		c.Env = append(c.Env, peerOwnerVars(os.Environ())...)
	}
	c.Stdin = strings.NewReader(stdin)
	var ob, eb bytes.Buffer
	c.Stdout, c.Stderr = &ob, &eb
	err := proc.RunMax(c, time.Duration(sec)*time.Second)
	if errors.Is(err, proc.ErrTimeout) {
		return "", fmt.Errorf("%d초 안에 끝나지 않음", sec)
	}
	if err != nil {
		return "", fmt.Errorf("종료 %d: %s", proc.Code(err), clip(strings.TrimSpace(eb.String()), 400))
	}
	return ob.String(), nil
}

// peerChildEnv: 부르는 지휘 세션의 표식을 뺀 환경 — 동료는 다른 터미널에서 띄운 별개 실행이다. 2026-12-07 실측: Claude 지휘 안에서
// Claude 풀 래퍼 run이 물려받은 감독 표식(<풀>_SESSION_SUPERVISED=1)으로 「nested supervised Claude launch」 종료 75(다른 풀 래퍼는 스스로
// env -u 한다). Claude Code 세션 표식(CLAUDECODE·CLAUDE_PID·CLAUDE_CODE_*)도 지휘 세션 것이라 넘기지 않는다.
// 리드 표식(HC_PEER_OWNER_*)도 여기서 빼고, 쓰기 동료에만 peerOwnerVars가 (부른 쪽 값을 덮지 않고) 다시 붙인다
func peerChildEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasSuffix(k, "_SESSION_SUPERVISED") || k == "CLAUDECODE" || k == "CLAUDE_PID" || strings.HasPrefix(k, "CLAUDE_CODE_") ||
			k == "HC_PEER_CALL" || k == "HC_PEER_DEPTH" || strings.HasPrefix(k, "HC_PEER_OWNER_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// peerAskCmd: ask --agent <종류> [--model] [--effort] [--cwd] [--session] [--on] [--timeout] [--allow-write] [--file] [<질문…>]
func peerAskCmd(a []string, in io.Reader, out, errw io.Writer) int {
	p, err := peerParse(a, []string{"--agent", "--model", "--effort", "--cwd", "--session", "--on", "--timeout", "--file"}, []string{"--allow-write"})
	if err == nil && p.v["--agent"] == "" {
		err = errors.New("--agent 가 없다")
	}
	r := peerAskReq{Agent: p.v["--agent"], Model: p.v["--model"], Effort: p.v["--effort"], Cwd: p.v["--cwd"], Session: p.v["--session"],
		Machine: p.v["--on"], AllowWrite: p.f["--allow-write"], Timeout: peerDefTimeout}
	if err == nil && p.v["--timeout"] != "" {
		if r.Timeout, err = strconv.Atoi(p.v["--timeout"]); err == nil && r.Timeout <= 0 {
			err = errors.New("--timeout 은 1 이상 초")
		}
	}
	if err != nil {
		fmt.Fprintf(errw, "hc-lane peer ask: %v\n", err)
		return 2
	}
	if r.Prompt, err = peerReadPrompt(p.v["--file"], p.rest, in); err != nil {
		fmt.Fprintf(errw, "hc-lane peer ask: %v\n", err)
		return 2
	}
	if r.Machine != "" {
		return peerRemote(r.Machine, r.Timeout+60, strings.NewReader(r.Prompt), out, errw, peerRemoteAsk(r)...)
	}
	text, err := peerAsk(r)
	if text != "" {
		fmt.Fprintln(out, text)
	}
	if err != nil {
		fmt.Fprintf(errw, "hc-lane peer ask: %v\n", err)
		return 1
	}
	return 0
}

// peerRemoteAsk: 그 기계에서 같은 ask(프롬프트는 표준 입력으로)
func peerRemoteAsk(r peerAskReq) []string {
	a := []string{"peer", "ask", "--agent", r.Agent, "--timeout", strconv.Itoa(r.Timeout)}
	for _, kv := range [][2]string{{"--model", r.Model}, {"--effort", r.Effort}, {"--cwd", r.Cwd}, {"--session", r.Session}} {
		if kv[1] != "" {
			a = append(a, kv[0], kv[1])
		}
	}
	if r.AllowWrite {
		a = append(a, "--allow-write")
	}
	return a
}

// peerReadPrompt: --file → 인자 → 표준 입력 차례
func peerReadPrompt(file string, rest []string, in io.Reader) (string, error) {
	switch {
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("--file 을 못 읽음: %w", err)
		}
		return string(b), nil
	case len(rest) > 0:
		return strings.Join(rest, " "), nil
	}
	b, err := io.ReadAll(in)
	if err != nil {
		return "", fmt.Errorf("표준 입력을 못 읽음: %w", err)
	}
	if strings.TrimSpace(string(b)) == "" {
		return "", errors.New("물을 글이 없다(인자·--file·표준 입력)")
	}
	return string(b), nil
}
