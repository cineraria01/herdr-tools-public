package main

// hc 부르기·읽기: hc ls·machine ls JSON(셸 판 jq 식과 같은 뜻), 원격 sh(onm), 실행 키(pget), 터미널 표 조회

import (
	"bytes"
	"encoding/json"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/tri"
)

// decodeAll: 글 안의 JSON 값들(jq 입력 흐름). 못 읽는 곳이 있으면 ok=false
func decodeAll(s string) ([]any, bool) {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var vs []any
	for {
		var v any
		if err := d.Decode(&v); err == io.EOF {
			return vs, true
		} else if err != nil {
			return vs, false
		}
		vs = append(vs, v)
	}
}

// jget: v의 키 경로(없거나 객체가 아니면 nil)
func jget(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// jstr: jq 「tostring」 — 문자열은 그대로, 그 밖은 압축 JSON. nil은 ""
func jstr(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	var c bytes.Buffer
	if json.Compact(&c, b) != nil {
		return string(b)
	}
	return c.String()
}

// jor: jq 「x // d」 — null·false면 d
func jor(v any, d string) string {
	if v == nil || v == false {
		return d
	}
	return jstr(v)
}

// tsvEsc: jq @tsv 칸 이스케이프
func tsvEsc(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\t", "\\t", "\n", "\\n", "\r", "\\r").Replace(s)
}

// parseTerms: hc ls --json → 터미널 표(hcjson.ParseList — 주소 없는 항목이 있으면 목록 전체를 못 읽음, 주소만 읽히는 항목은 모름으로 남김).
// 없음·null 칸은 「-」(agent 「-」는 유형 모름 — countSeats가 그 기계에 새 일을 놓지 않는다). ok=false면 못 읽음(모름)
func parseTerms(raw string) ([]Term, bool) {
	ts, _, _, ok := parseTermsConn(raw)
	return ts, ok
}

// parseTermsConn: parseTerms와 같고, 그 응답의 machines 칸에서 연결(connected)인 기계도 — 칸이 없으면 known=false(이 목록으로는 연결을
// 모름). 목록을 모으는 동안 늦게 답한 원격 기계는 터미널이 빠지고 machines 칸에 연결이 아니게 온다(ht-fill-false-dead-fix)
func parseTermsConn(raw string) (ts []Term, conn []string, known, ok bool) {
	l, err := hcjson.ParseList([]byte(raw))
	if err != nil {
		return nil, nil, false, false
	}
	for _, m := range l.Machines {
		if m.State == "connected" {
			conn = append(conn, m.Name)
		}
	}
	return termsOf(l), conn, l.HasMachines, true
}

// termsOf: 읽은 hc ls 목록 → 터미널 표
func termsOf(l hcjson.List) []Term {
	ts := make([]Term, 0, len(l.Terminals))
	for _, t := range l.Terminals {
		m := LOCAL
		if i := strings.IndexByte(t.Address, '/'); i >= 0 {
			m = t.Address[:i]
		}
		// 모름 항목(R-3M01)은 칸이 비어 「-」 — agent 「-」라 countSeats가 그 기계에 새 일을 놓지 않고, 주소는 남아 「없음」으로 읽히지 않는다
		ts = append(ts, Term{tsvEsc(m), tsvEsc(t.Address), tsvEsc(orDash(t.Agent)), tsvEsc(orDash(t.Name)), tsvEsc(orDash(t.Status)), tsvEsc(orDash(t.Cwd))})
	}
	return ts
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// connectedOf: hc machine ls --json 출력에서 연결된 기계(hcjson.ParseMachines). ok=false면 못 읽음
func connectedOf(raw string) ([]string, bool) {
	ms, err := hcjson.ParseMachines([]byte(raw))
	if err != nil {
		return nil, false
	}
	var c []string
	for _, m := range ms {
		if m.State == "connected" {
			c = append(c, m.Name)
		}
	}
	return c, true
}

// hcGet: hc get <주소> --json 한 번(proc 상한)을 hcjson.ParseGet으로 — 표준 출력은 터미널 객체, 종료 3의 오류 객체는 표준 오류에 온다.
// 오류는 모름(연결 실패·시간 넘김·잘림·찌꺼기·모르는 state·주소 다름)
func hcGet(addr string) (hcjson.Terminal, bool, error) { return hcGetAs(addr, addr) }

// hcGetAs <주소> <견줄 주소>: hcGet과 같되 응답 주소를 want와 견준다(빈 값이면 안 견줌 — 이름으로 부르면 응답 주소가 tN)
func hcGetAs(addr, want string) (hcjson.Terminal, bool, error) {
	tickCall("hc", []string{"get"})
	x := exec.Command("hc", "get", addr, "--json")
	var o, e bytes.Buffer
	x.Stdout, x.Stderr = &o, &e
	rc := proc.Code(proc.RunMax(x, proc.Limit(x.Args)))
	return hcjson.ParseGet([]byte(hcjson.GetOut(o.String(), e.String(), rc)), rc, want)
}

// jsonList: raw의 .<key> 배열에서 sel을 통과한 것의 field를 줄로(jq -er 'map(select(…) | .<field>) | join("\n")'). ok=false면 배열 아님
func jsonList(raw, key, field string, sel func(any) bool) ([]string, bool) {
	vs, ok := decodeAll(raw)
	if !ok || len(vs) == 0 {
		return nil, false
	}
	var out []string
	good := false
	for _, v := range vs {
		arr, isArr := jget(v, key).([]any)
		if !isArr {
			continue
		}
		good = true
		for _, x := range arr {
			if sel == nil || sel(x) {
				out = append(out, jstr(jget(x, field)))
			}
		}
	}
	// join("\n") 뒤 줄로 읽은 것과 같게(빈 값 하나면 줄 없음)
	return lines(strings.Join(out, "\n")), good
}

func isConnected(x any) bool { return jstr(jget(x, "state")) == "connected" }

// connected: 연결된 기계(못 읽으면 빈 목록 — 「연결 안 됨」 쪽으로만 읽힌다)
func connected() []string {
	raw, rc := run("hc", "machine", "ls", "--json")
	if rc != 0 {
		return nil
	}
	l, _ := connectedOf(raw)
	return l
}

// connHas: CONN에 그 기계
func connHas(m string) bool { return has(CONN, m) }

// upOK: local이거나 ICON에 있음
func upOK(m string) bool { return m == LOCAL || has(ICON, m) }

// onm: 그 기계에서(local이면 바로) sh로 X+body를 args로. in이 nil이면 표준 입력은 /dev/null(셸 판 -i 없음). 표준 오류는 물려줌
func onm(in io.Reader, m, body string, args ...string) (string, int) {
	a := append([]string{"-c", X + body, "_"}, args...)
	if m == LOCAL {
		// 로컬도 원격(hc exec --on … sh)과 같은 상한 — proc.Limit이 sh를 몰라 받은편지 해시 등이 멈추면 run.lock을 쥔 채 기다렸다(재감사 fill R-13).
		// 넘기면 124(모름) — 부르는 쪽은 「다음 바퀴에」로 읽는다
		return Cmd{Name: "sh", Args: a, In: in, Err: errPass, Max: proc.Limit([]string{"hc", "exec", "--on", m, "--", "sh"})}.Run()
	}
	h := []string{"exec"}
	if in != nil {
		h = append(h, "-i")
	}
	h = append(h, "--on", m, "--", "sh")
	return Cmd{Name: "hc", Args: append(h, a...), In: in, Err: errPass}.Run()
}

// pstate: pget 판정 — 0값이 모름
type pstate int

const (
	pUnknown pstate = iota // 모름(hcGet 오류, live인데 created_ms·name 칸이 없음 — 실행 신원을 모르면 주소 재사용을 가를 수 없다)
	pLive                  // 살아 있음(PRUN·PNAME 채움)
	pDone                  // 끝남 확정(완전한 not_found·finished)
)

// pget <주소>: PRUN(<기계 접두 없는 터미널>@<created_ms>)·PNAME
func pget(addr string) pstate {
	PRUN, PNAME = "", ""
	t, found, err := hcGet(addr)
	switch {
	case err != nil:
		return pUnknown
	case !found || t.State == "finished":
		return pDone
	}
	if _, ok := t.Raw["name"]; !ok || t.Created <= 0 {
		return pUnknown
	}
	PRUN = addr[strings.LastIndexByte(addr, '/')+1:] + "@" + strconv.FormatInt(t.Created, 10)
	PNAME = orDash(t.Name)
	return pLive
}

// startState <주소> <레인>: 띄운 터미널의 hc get status가 WAIT초 안에 잡히는지. 있음 잡힘(START_RUN), 없음 안 잡힘 확정(그 레인 터미널이
// 살아 있고 status가 null·끝남), 모름(조회 실패·잘린 응답·status 칸 없음·다른 이름이나 주소·시작 시각 없음·not_found — 시작했을 수 있다,
// 재감사 R-01·R-05, 재감사2 fill/R-201). 마감까지 한 번이라도 모름이었고 끝남이 확인되지 않았으면 모름.
// status(OSC 7501)를 내지 않는 CLI: 마감의 마지막 조회에서 status가 null이어도 전경에 에이전트가 돌고 있으면(soAgent) 있음 —
// 「안 잡힘」으로 남기고 다른 기계에 또 띄우면 같은 레인이 둘 돈다(ht-cross-model-bus, 선행 감사 이월)
func startState(addr, lane string) tri.State {
	end := time.Now().Unix() + int64(WAIT)
	unk := false
	for {
		last := startOnce(addr, lane)
		switch last {
		case soStatus:
			return tri.Yes
		case soFinished:
			return tri.No
		case soUnknown:
			unk = true
		case soNoStatus, soAgent:
		}
		if time.Now().Unix() >= end {
			if last == soAgent {
				return tri.Yes
			}
			if unk {
				return tri.Unknown
			}
			return tri.No
		}
		time.Sleep(time.Duration(POLL) * time.Second)
	}
}

// sonce: startOnce 판정 — 0값이 모름
type sonce int

const (
	soUnknown  sonce = iota // 모름
	soStatus                // status 잡힘(START_RUN 채움)
	soNoStatus              // 살아 있고 status null
	soFinished              // 끝남 확인
	soAgent                 // 살아 있고 status null인데 전경에 에이전트가 돈다(START_RUN 채움 — status를 안 내는 CLI)
)

// startOnce: startState 한 번(hcGet — hcjson.ParseGet)
func startOnce(addr, lane string) sonce {
	t, found, err := hcGet(addr)
	if err != nil || !found || !t.HasName || t.Name != lane {
		return soUnknown // 모름·확인 직후 사라짐(두 조회가 어긋남)·그 주소가 다른 터미널
	}
	if t.State == "finished" {
		return soFinished
	}
	if _, ok := t.Raw["status"]; !ok || t.Created <= 0 {
		return soUnknown // status 칸 자체가 없거나 실행 신원이 없는 부분 응답 — null(아직 안 잡힘)과 다르다
	}
	if t.Status == "" {
		// 전경 칸이 있고 그 전경이 대화형 셸이 아닌 프로그램일 때만 — 전경 칸 없는 옛 응답은 가를 근거가 없어 지금처럼 안 잡힘
		if fg, ok := t.Raw["foreground"]; ok && string(fg) != "null" {
			if st, _ := hcjson.AgentState(t); st == tri.Yes {
				START_RUN = addr[strings.LastIndexByte(addr, '/')+1:] + "@" + strconv.FormatInt(t.Created, 10)
				return soAgent
			}
		}
		return soNoStatus
	}
	if hcjson.StatusAuth(t) != "" {
		return soNoStatus // 로그인·인증 막힘은 시작 성공으로 치지 않는다(초기화 직후 일시적 auth는 마감까지 지켜보고 계속 남으면 tri.No)
	}
	START_RUN = addr[strings.LastIndexByte(addr, '/')+1:] + "@" + strconv.FormatInt(t.Created, 10)
	return soStatus
}

// alive <주소>: 이번 바퀴 터미널 표의 상태, 없으면 gone
func alive(addr string) string {
	for _, t := range TERMS {
		if t.Addr == addr {
			return t.Status
		}
	}
	return "gone"
}

// lalive <주소> <이름>: 그 주소에 그 이름 터미널
func lalive(addr, name string) bool {
	for _, t := range TERMS {
		if t.Addr == addr && t.Name == name {
			return true
		}
	}
	return false
}

// qrow <이름>: 대기열 그 줄(없으면 nil)
func qrow(n string) Row {
	for _, r := range qRows() {
		if r.F(qName) == n {
			return r
		}
	}
	return nil
}

// qown <이름>: 그 줄 주인(없으면 -)
func qown(n string) string {
	if r := qrow(n); r != nil {
		return dash(r.F(qOwner))
	}
	return "-"
}

// hcLaneReport: env -u HC_TERMINAL_ID -u HC_LANE hc-lane report <상태> - <글> --name <레인> [--to] [--key]. 0 됨
func hcLaneReport(state, msg, name, to, key string) int {
	_, rc := hcLaneReportOut(state, msg, name, to, key)
	return rc
}

// hcLaneReportOut: hcLaneReport와 같고 표준 출력도(키로 이미 적힌 사건인지 — aesc reportHad)
func hcLaneReportOut(state, msg, name, to, key string) (string, int) {
	return hcLaneReportRepo(state, msg, name, to, key, "")
}

// hcLaneReportRepo: hcLaneReportOut에 사건 13칸 저장소(gitx.RepoID 꼴, 빈 값이면 안 실음 — HC_LANE_REPO_ID)를 — watch가 그 저장소의
// 대표(alert_coord@<프로젝트>)를 고른다(레인 없는 프로젝트 항목·올린 단계, ht-wait-age-escalate)
func hcLaneReportRepo(state, msg, name, to, key, repo string) (string, int) {
	a := []string{"report", state, "-", msg, "--name", name}
	if to != "" {
		a = append(a, "--to", to)
	}
	if key != "" {
		a = append(a, "--key", keyTail(key)) // 키를 짓는 쪽마다 지키게 두지 않고 넘기는 이 한 곳에서
	}
	// 표준 오류는 바퀴 로그로 — 입력 거절(종료 2)을 버려 사람 리뷰 사건이 엿새 동안 소리 없이 안 갔다(2026-12-01 재감사 M2)
	c := Cmd{Name: "hc-lane", Args: a, Unset: []string{"HC_TERMINAL_ID", "HC_LANE", "HC_LANE_REPO_ID"}, Err: errPass}
	if repo != "" {
		c.Env = []string{"HC_LANE_REPO_ID=" + repo}
	}
	return c.Run()
}
