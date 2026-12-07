package main

// peermcp.go: hc-lane peer mcp — 표준 입출력 MCP 서버(JSON-RPC 2.0). 다섯 회사 CLI 어느 것이든 MCP 서버로 붙이면 peer_* 도구 여섯으로
// 다른 회사 에이전트를 부른다. 들어오는 틀은 줄 하나에 JSON 하나(NDJSON)와 Content-Length 머리 둘 다 읽고, 받은 틀 그대로 답한다.
// 표준 출력에는 응답만 쓴다(배너·기록은 표준 오류)

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"herdr-tools/internal/version"
)

// peerMCPVersions: 받는 protocolVersion(이 밖이면 첫 값으로 답한다)
var peerMCPVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type mcpReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpErr         `json:"error,omitempty"`
}

// mcpRead: 다음 메시지 하나와 그 틀(headed=Content-Length). 끝이면 io.EOF
func mcpRead(r *bufio.Reader) (msg []byte, headed bool, err error) {
	for {
		b, err := r.Peek(1)
		if err != nil {
			return nil, false, err
		}
		if b[0] == ' ' || b[0] == '\t' || b[0] == '\r' || b[0] == '\n' {
			if _, err := r.ReadByte(); err != nil {
				return nil, false, err
			}
			continue
		}
		if b[0] == '{' || b[0] == '[' {
			line, err := r.ReadBytes('\n')
			if err != nil && (err != io.EOF || len(line) == 0) {
				return nil, false, err
			}
			return bytes.TrimSpace(line), false, nil
		}
		break
	}
	n := -1
	for {
		h, err := r.ReadString('\n')
		if err != nil {
			return nil, true, err
		}
		h = strings.TrimSpace(h)
		if h == "" {
			break
		}
		if k, v, ok := strings.Cut(h, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Content-Length") {
			if n, err = strconv.Atoi(strings.TrimSpace(v)); err != nil || n < 0 {
				return nil, true, fmt.Errorf("Content-Length 값이 틀림: %q", v)
			}
		}
	}
	if n < 0 {
		return nil, true, errors.New("Content-Length 머리가 없다")
	}
	msg = make([]byte, n)
	_, err = io.ReadFull(r, msg)
	return msg, true, err
}

func mcpWrite(w io.Writer, headed bool, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if headed {
		_, err = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(b), b)
	} else {
		_, err = fmt.Fprintf(w, "%s\n", b)
	}
	return err
}

// peerMCP: 끝(EOF)까지 요청 하나씩 처리. 종료 0 정상 끝, 1 읽기·쓰기 실패
func peerMCP(in io.Reader, out, errw io.Writer) int {
	r := bufio.NewReader(in)
	for {
		msg, headed, err := mcpRead(r)
		if errors.Is(err, io.EOF) {
			return 0
		}
		if err != nil {
			fmt.Fprintf(errw, "hc-lane peer mcp: 읽기 실패: %v\n", err)
			return 1
		}
		var q mcpReq
		var resp *mcpResp
		if err := json.Unmarshal(msg, &q); err != nil || q.Method == "" {
			resp = &mcpResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &mcpErr{-32700, "JSON-RPC 요청을 못 읽음"}}
		} else {
			resp = mcpHandle(q)
		}
		if resp == nil {
			continue // 알림(id 없음)
		}
		if err := mcpWrite(out, headed, resp); err != nil {
			fmt.Fprintf(errw, "hc-lane peer mcp: 쓰기 실패: %v\n", err)
			return 1
		}
	}
}

// mcpHandle: 요청 하나 → 응답(알림이면 nil)
func mcpHandle(q mcpReq) *mcpResp {
	if len(q.ID) == 0 || string(q.ID) == "null" {
		return nil
	}
	res := &mcpResp{JSONRPC: "2.0", ID: q.ID}
	switch q.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(q.Params, &p) // 칸이 없어도 첫 판으로 답한다
		pv := peerMCPVersions[0]
		for _, v := range peerMCPVersions {
			if v == p.ProtocolVersion {
				pv = v
			}
		}
		res.Result = map[string]any{"protocolVersion": pv, "capabilities": map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo": map[string]any{"name": "hc-lane-peer", "version": version.String("hc-lane")}}
	case "ping":
		res.Result = map[string]any{}
	case "tools/list":
		res.Result = map[string]any{"tools": mcpTools()}
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(q.Params, &p); err != nil || p.Name == "" {
			res.Error = &mcpErr{-32602, "tools/call: name이 없다"}
			return res
		}
		text, err := mcpCall(p.Name, mcpArgs(p.Arguments))
		if err != nil {
			text = strings.TrimSpace(text + "\n" + err.Error())
		}
		res.Result = map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": err != nil}
	default:
		res.Error = &mcpErr{-32601, "모르는 메서드 " + q.Method}
	}
	return res
}

// mcpArgs: 도구 인자 — 글·수·참거짓을 문자열로 읽는 판
type mcpArgs map[string]any

func (a mcpArgs) s(k string) string {
	switch v := a[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func (a mcpArgs) i(k string, def int) int {
	if n, err := strconv.Atoi(a.s(k)); err == nil {
		return n
	}
	return def
}

func (a mcpArgs) b(k string) bool { v, _ := strconv.ParseBool(a.s(k)); return v }

// mcpCall: 도구 하나 실행 → 결과 글
func mcpCall(tool string, a mcpArgs) (string, error) {
	need := func(ks ...string) error {
		for _, k := range ks {
			if strings.TrimSpace(a.s(k)) == "" {
				return fmt.Errorf("%s 인자가 없다", k)
			}
		}
		return nil
	}
	switch tool {
	case "peer_status":
		if m := a.s("machine"); m != "" {
			var o, e bytes.Buffer
			if rc := peerRemote(m, 120, nil, &o, &e, "peer", "status", "--json"); rc != 0 {
				return o.String(), fmt.Errorf("%s 에서 peer status 실패(종료 %d): %s", m, rc, strings.TrimSpace(e.String()))
			}
			return o.String(), nil
		}
		b, err := json.MarshalIndent(peerStatusNow(), "", "  ")
		return string(b), err
	case "peer_ask":
		if err := need("agent", "prompt"); err != nil {
			return "", err
		}
		r := peerAskReq{Agent: a.s("agent"), Prompt: a.s("prompt"), Session: a.s("session"), Cwd: a.s("cwd"), Model: a.s("model"),
			Effort: a.s("effort"), Machine: a.s("machine"), Timeout: a.i("timeout_sec", peerDefTimeout), AllowWrite: a.b("allow_write")}
		if r.Machine != "" {
			var o, e bytes.Buffer
			if rc := peerRemote(r.Machine, r.Timeout+60, strings.NewReader(r.Prompt), &o, &e, peerRemoteAsk(r)...); rc != 0 {
				return o.String(), fmt.Errorf("%s 에서 peer ask 실패(종료 %d): %s", r.Machine, rc, strings.TrimSpace(e.String()))
			}
			return strings.TrimSpace(o.String()), nil
		}
		return peerAsk(r)
	case "peer_spawn":
		if err := need("agent"); err != nil {
			return "", err
		}
		addr, n, err := peerSpawn(peerSpawnReq{a.s("agent"), a.s("name"), a.s("cwd"), a.s("machine"), a.s("prompt"), a.b("allow_write")})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("띄움 %s (이름 %s) — peer_send·peer_read·peer_close의 target으로", addr, n), nil
	case "peer_send":
		if err := need("target", "message"); err != nil {
			return "", err
		}
		return "보냄 " + a.s("target"), peerSend(a.s("target"), a.s("message"))
	case "peer_read":
		if err := need("target"); err != nil {
			return "", err
		}
		r, err := peerRead(a.s("target"), a.i("lines", 80), a.i("wait_sec", 0))
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s state %s status %s turn %s\n%s", r.Address, r.State, r.Status, r.Turn, r.Screen), nil
	case "peer_close":
		if err := need("target"); err != nil {
			return "", err
		}
		return "닫음 " + a.s("target"), peerClose(a.s("target"))
	}
	return "", fmt.Errorf("모르는 도구 %s", tool)
}

// mcpTools: tools/list의 도구 여섯
func mcpTools() []map[string]any {
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	num := func(d string) map[string]any { return map[string]any{"type": "integer", "description": d} }
	boo := func(d string) map[string]any { return map[string]any{"type": "boolean", "description": d} }
	agent := str("에이전트 종류: claude · codex · agy(Antigravity) · grok · cursor")
	tool := func(n, d string, req []string, props map[string]any) map[string]any {
		if req == nil {
			req = []string{}
		}
		return map[string]any{"name": n, "description": d, "inputSchema": map[string]any{"type": "object", "properties": props, "required": req}}
	}
	return []map[string]any{
		tool("peer_status", "다섯 회사 에이전트 풀(claude·codex·agy·grok·cursor)의 가용 상태와 떠 있는 동료 세션", nil,
			map[string]any{"machine": str("다른 기계에서 볼 때 그 기계 이름")}),
		tool("peer_ask", "다른 회사 에이전트에게 질문·설계 검토·코드 리뷰를 보내고 답을 받는다(session이면 대화를 이어 간다)", []string{"agent", "prompt"},
			map[string]any{"agent": agent, "prompt": str("물을 글"), "session": str("대화를 이어 갈 세션 이름"), "cwd": str("작업 폴더"),
				"model": str("모델"), "effort": str("추론"), "machine": str("다른 기계에서 물을 때"), "timeout_sec": num("상한(초, 기본 300)"),
				"allow_write": boo("파일 수정 허용(기본 읽기 전용)")}),
		tool("peer_spawn", "다른 회사 에이전트를 배경 hc 동료 세션으로 띄운다", []string{"agent"},
			map[string]any{"agent": agent, "prompt": str("첫 지시"), "name": str("터미널 이름"), "cwd": str("작업 폴더"),
				"machine": str("띄울 기계"), "allow_write": boo("파일 수정 허용(기본 읽기 전용)")}),
		tool("peer_send", "떠 있는 동료 세션에 후속 메시지를 보낸다", []string{"target", "message"},
			map[string]any{"target": str("동료 주소 또는 이름"), "message": str("보낼 글")}),
		tool("peer_read", "동료 세션의 상태와 화면(답)을 읽는다", []string{"target"},
			map[string]any{"target": str("동료 주소 또는 이름"), "lines": num("화면 끝 줄 수(기본 80)"), "wait_sec": num("일이 끝나기를 기다릴 초(기본 0)")}),
		tool("peer_close", "동료 세션을 끈다(라벨 hc-peer=1인 것만)", []string{"target"}, map[string]any{"target": str("동료 주소 또는 이름")}),
	}
}
