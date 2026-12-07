package main

// peer.go: hc-lane peer — 지휘가 다른 회사 에이전트(claude·codex·agy·grok·cursor)를 불러 묻고(ask)·띄우고(spawn)·주고받는 버스
// (docs/hc-lane/peer.md, 2026-12-07 사용자 승인). 부르는 길은 계정 풀 래퍼(이름은 개인 설정 — peerPoolName)이고,
// 배경 동료는 hc 터미널(라벨 hc-peer=1)이다. 같은 기능을 MCP 도구로도 낸다(peermcp.go)

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/toolcfg"
	"herdr-tools/internal/workermac"
)

// peerKind: 에이전트 종류 하나 — 이름·CLI·보이는 이름
type peerKind struct{ Name, CLI, Label string }

var peerKinds = []peerKind{
	{"claude", "claude", "Claude"},
	{"codex", "codex", "Codex"},
	{"agy", "agy", "Antigravity"},
	{"grok", "grok", "Grok"},
	{"cursor", "cursor-agent", "Cursor"},
}

// peerPoolName: 그 종류의 풀 래퍼 명령 — 개인 설정 peer.pool_<종류>, 없으면 worker.proxy 목록에서 실행 낱말이 그 종류인 첫 것
// (workermac.AgentKind — 풀 이름은 개인 값이라 코드에 적지 않는다). 모르면 빈 값
func peerPoolName(k peerKind) string {
	dir := toolcfg.Dir()
	if v, ok, err := toolcfg.Get(dir, "peer.pool_"+k.Name); err == nil && ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	v, _, err := toolcfg.Get(dir, "worker.proxy")
	if err != nil {
		return ""
	}
	for _, p := range strings.Fields(v) {
		if workermac.AgentKind([]string{p}) == k.Name {
			return p
		}
	}
	return ""
}

// peerKindOf: 이름·다른 이름(claude-code·antigravity·teambuild·cursor-agent — workermac.AgentNorm) → 종류
func peerKindOf(s string) (peerKind, bool) {
	s = workermac.AgentNorm(s)
	for _, k := range peerKinds {
		if k.Name == s {
			return k, true
		}
	}
	return peerKind{}, false
}

func peerKindNames() string {
	var n []string
	for _, k := range peerKinds {
		n = append(n, k.Name)
	}
	return strings.Join(n, "·")
}

func init() {
	register("peer", func(a []string) int { return peerRun(a, os.Stdin, os.Stdout, os.Stderr) }, nil)
}

func peerUsage(errw io.Writer) int {
	b, _ := helpFS.ReadFile("help/peer.txt")
	fmt.Fprint(errw, string(b))
	return 2
}

// peerRun: peer 하위 명령 분기. 종료 0 성공, 1 실패(풀 없음·hc 실패·에이전트 실패), 2 인자
func peerRun(a []string, in io.Reader, out, errw io.Writer) int {
	if len(a) == 0 {
		return peerUsage(errw)
	}
	cmds := map[string]func([]string, io.Reader, io.Writer, io.Writer) int{
		"status": peerStatusCmd, "ask": peerAskCmd, "spawn": peerSpawnCmd, "send": peerSendCmd,
		"read": peerReadCmd, "list": peerListCmd, "close": peerCloseCmd,
		"mcp": func(_ []string, in io.Reader, out, errw io.Writer) int { return peerMCP(in, out, errw) },
	}
	f, ok := cmds[a[0]]
	if !ok || hasHelp(a[1:]) {
		return peerUsage(errw)
	}
	return f(a[1:], in, out, errw)
}

func hasHelp(a []string) bool {
	for _, s := range a {
		if s == "--" {
			return false
		}
		if s == "-h" || s == "--help" {
			return true
		}
	}
	return false
}

// peerArgs: 「--키 값」(vals에 든 키)·「--키」(flags에 든 키)·나머지. 「--」 뒤는 모두 나머지
type peerArgs struct {
	v    map[string]string
	f    map[string]bool
	rest []string
}

func peerParse(a []string, vals, flags []string) (peerArgs, error) {
	p := peerArgs{v: map[string]string{}, f: map[string]bool{}}
	isIn := func(xs []string, s string) bool {
		for _, x := range xs {
			if x == s {
				return true
			}
		}
		return false
	}
	for i := 0; i < len(a); i++ {
		s := a[i]
		switch {
		case s == "--":
			p.rest = append(p.rest, a[i+1:]...)
			return p, nil
		case isIn(vals, s):
			if i+1 >= len(a) {
				return p, fmt.Errorf("%s 값이 없다", s)
			}
			p.v[s] = a[i+1]
			i++
		case isIn(flags, s):
			p.f[s] = true
		case strings.HasPrefix(s, "--"):
			return p, fmt.Errorf("모르는 인자 %s", s)
		default:
			p.rest = append(p.rest, s)
		}
	}
	return p, nil
}

// peerPool: 한 종류의 풀 상태 — ok(쓸 계정 있음) · empty(쓸 계정 0) · down(멈춤·판독 불가) · missing(래퍼 없음)
type peerPool struct {
	Agent    string `json:"agent"`
	Label    string `json:"label"`
	Pool     string `json:"pool"`
	CLI      string `json:"cli"`
	CLIFound bool   `json:"cli_found"`
	State    string `json:"state"`
	Usable   int    `json:"usable"`
}

// peerPoolSec: 풀 status 한 번의 상한(초)
const peerPoolSec = 20

func peerPoolOf(k peerKind) peerPool {
	p := peerPool{Agent: k.Name, Label: k.Label, Pool: orDash(peerPoolName(k)), CLI: k.CLI, State: "missing"}
	_, err := exec.LookPath(k.CLI)
	p.CLIFound = err == nil
	if p.Pool == "-" {
		return p
	}
	if _, err := exec.LookPath(p.Pool); err != nil {
		return p
	}
	o, rc := capt(peerPoolSec, errDrop, p.Pool, "status", "--json")
	n, ok := workermac.PoolUsable(o)
	switch {
	case rc != 0 || !ok:
		p.State = "down"
	case n == 0:
		p.State = "empty"
	default:
		p.State, p.Usable = "ok", n
	}
	return p
}

// peerPools: 다섯 풀을 함께 잰다(차례는 peerKinds)
func peerPools() []peerPool {
	out := make([]peerPool, len(peerKinds))
	var wg sync.WaitGroup
	for i, k := range peerKinds {
		wg.Add(1)
		go func() { defer wg.Done(); out[i] = peerPoolOf(k) }()
	}
	wg.Wait()
	return out
}

// peerTerm: 떠 있는 동료 터미널 하나
type peerTerm struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	Agent   string `json:"agent"`
	Status  string `json:"status"`
	Turn    string `json:"turn"`
	Owner   string `json:"owner"`
}

// peerTerms: 살아 있는 hc-peer=1 터미널(원격 포함 — hc ls가 연결된 기계 것도 준다)
func peerTerms() ([]peerTerm, error) {
	o, rc := hcRun(30, errDrop, "ls", "--json", "--label", "hc-peer=1")
	if rc != 0 {
		return nil, fmt.Errorf("hc ls 종료 %d", rc)
	}
	l, err := hcjson.ParseList([]byte(o))
	if err != nil {
		return nil, fmt.Errorf("hc ls 출력을 못 읽음: %w", err)
	}
	var ts []peerTerm
	for _, t := range l.Terminals {
		if t.State != "live" || t.Labels["hc-peer"] != "1" {
			continue
		}
		turn := "-"
		if r, ok := t.Raw["turn"]; ok && string(r) != "null" {
			turn = string(r)
		}
		ts = append(ts, peerTerm{t.Address, t.Name, orDash(t.Labels["hc-peer-agent"]), orDash(t.Status), turn, orDash(t.Labels["hc-peer-owner"])})
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].Address < ts[j].Address })
	return ts, nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// peerStatus: status의 결과(JSON 꼴 그대로)
type peerStatus struct {
	Machine  string     `json:"machine"`
	Agents   []peerPool `json:"agents"`
	Peers    []peerTerm `json:"peers"`
	PeersErr string     `json:"peers_error,omitempty"`
}

func peerStatusNow() peerStatus {
	st := peerStatus{Machine: machineName(), Agents: peerPools(), Peers: []peerTerm{}}
	if ts, err := peerTerms(); err != nil {
		st.PeersErr = err.Error()
	} else if ts != nil {
		st.Peers = ts
	}
	return st
}

// peerStatusCmd: status [--on <기계>] [--json]
func peerStatusCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	p, err := peerParse(a, []string{"--on"}, []string{"--json"})
	if err != nil || len(p.rest) > 0 {
		fmt.Fprintf(errw, "hc-lane peer status: %v\n", orErr(err, "인자가 남는다"))
		return 2
	}
	if m := p.v["--on"]; m != "" {
		args := []string{"peer", "status"}
		if p.f["--json"] {
			args = append(args, "--json")
		}
		return peerRemote(m, 120, nil, out, errw, args...)
	}
	st := peerStatusNow()
	if p.f["--json"] {
		return writeJSON(out, st)
	}
	peerStatusText(out, st)
	return 0
}

func peerStatusText(out io.Writer, st peerStatus) {
	fmt.Fprintf(out, "기계 %s\n종류\t풀\t상태\t쓸 계정\tCLI\n", st.Machine)
	for _, p := range st.Agents {
		cli := "없음"
		if p.CLIFound {
			cli = "있음"
		}
		fmt.Fprintf(out, "%s\t%s\t%s\t%d\t%s %s\n", p.Agent, p.Pool, p.State, p.Usable, p.CLI, cli)
	}
	peerTermsText(out, st.Peers, st.PeersErr)
}

func peerTermsText(out io.Writer, ts []peerTerm, why string) {
	if why != "" {
		fmt.Fprintf(out, "동료 터미널: 모름(%s)\n", why)
		return
	}
	fmt.Fprintf(out, "동료 터미널 %d\n", len(ts))
	for _, t := range ts {
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\tturn %s\t지휘 %s\n", t.Address, t.Name, t.Agent, t.Status, t.Turn, t.Owner)
	}
}

// peerListCmd: list [--all] [--json] — 기본은 이 지휘($HC_TERMINAL_ID)가 띄운 것(지휘 밖이면 전체)
func peerListCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	p, err := peerParse(a, nil, []string{"--all", "--json"})
	if err != nil || len(p.rest) > 0 {
		fmt.Fprintf(errw, "hc-lane peer list: %v\n", orErr(err, "인자가 남는다"))
		return 2
	}
	ts, err := peerTerms()
	if err != nil {
		fmt.Fprintf(errw, "hc-lane peer list: %v\n", err)
		return 1
	}
	me := os.Getenv("HC_TERMINAL_ID")
	sel := []peerTerm{}
	for _, t := range ts {
		if p.f["--all"] || me == "" || t.Owner == me {
			sel = append(sel, t)
		}
	}
	if p.f["--json"] {
		return writeJSON(out, sel)
	}
	peerTermsText(out, sel, "")
	return 0
}

func orErr(err error, s string) string {
	if err != nil {
		return err.Error()
	}
	return s
}

func writeJSON(out io.Writer, v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return 1
	}
	fmt.Fprintln(out, string(b))
	return 0
}

// peerRemote: 같은 peer 명령을 그 기계의 hc-lane으로(hc exec --on). in이 있으면 표준 입력으로 넘긴다. 출력·종료 코드는 그대로
func peerRemote(m string, sec int, in io.Reader, out, errw io.Writer, args ...string) int {
	h := []string{"exec"}
	if in != nil {
		h = append(h, "-i")
	}
	h = append(h, "--on", m, "--timeout", fmt.Sprint(sec), "--", "hc-lane")
	return runCmd(cmdOpt{stdin: in, stdout: out, stderr: errw}, "hc", append(h, args...)...)
}
