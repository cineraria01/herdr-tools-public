package main

// peerbus.go: hc-lane peer spawn·send·read·close — 다른 회사 에이전트를 배경 hc 터미널(라벨 hc-peer=1·hc-peer-agent·hc-peer-owner)로
// 띄우고 주고받는다. close는 hc-peer=1 라벨이 있는 터미널만 끈다(지휘·레인·서비스 터미널을 실수로 끄지 않게)

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/toolcfg"
	"herdr-tools/internal/tri"
)

var peerNameRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// peerSpawnReq: spawn 한 번(CLI·MCP 공용)
type peerSpawnReq struct {
	Agent, Name, Cwd, Machine, Prompt string
	AllowWrite                        bool
}

// peerSpawnArgv: 실행 명령 — 설정 agent.<종류> 틀({task}·{brief} 자리에 첫 지시, 없으면 끝에 붙임), 없으면 <풀> run -- <첫 지시>
// (풀 래퍼가 그 CLI의 승인 생략 옵션을 붙인다)
func peerSpawnArgv(k peerKind, task string) ([]string, error) {
	tpl, ok, err := toolcfg.Get(toolcfg.Dir(), "agent."+k.Name)
	if err != nil {
		return nil, fmt.Errorf("설정 agent.%s 를 못 읽음: %w", k.Name, err)
	}
	if !ok || strings.TrimSpace(tpl) == "" {
		pool := peerPoolName(k)
		if pool == "" {
			return nil, fmt.Errorf("%s 풀 래퍼를 모른다(개인 설정 peer.pool_%s 또는 worker.proxy)", k.Name, k.Name)
		}
		return []string{pool, "run", "--", task}, nil
	}
	ws := shellWords(tpl)
	if len(ws) == 0 {
		return nil, fmt.Errorf("설정 agent.%s 틀을 인자로 나누지 못함", k.Name)
	}
	had := false
	for i, w := range ws {
		if strings.Contains(w, "{task}") || strings.Contains(w, "{brief}") {
			ws[i], had = strings.NewReplacer("{task}", task, "{brief}", task).Replace(w), true
		}
	}
	if !had {
		ws = append(ws, task)
	}
	return ws, nil
}

// peerSpawn: 띄우고 주소. 첫 지시 앞에 동료 머리말(+읽기 전용)을 붙인다
// peerOwnerLabel: 동료 주인 라벨(hc-peer-owner) 값. 같은 기계면 띄운 터미널 주소 그대로(me), 다른 기계(--on)면 「<이 기계>/<me>」 —
// 그 기계의 hc-sweep은 접두 없는 주인을 자기 터미널로 읽는다(감사 atprtzs-bvpvw2 M1: 살아 있는 주인의 원격 동료를 고아로 닫을 수 있었다).
// 이 기계 이름(self — hc 기계 이름, toolcfg.Self)을 모르면 「?/<me>」: 어느 기계와도 안 맞아 다른 기계 주인으로 본다 — 고아 즉시 닫기(R2)는 없고 옛 규칙(R3 6시간)으로 닫힌다(c18edfcc8d15). me가 없으면 ""
func peerOwnerLabel(me, machine string, self func() string) string {
	if me == "" || machine == "" || strings.Contains(me, "/") {
		return me
	}
	s := self()
	if s == "" {
		s = "?"
	}
	return s + "/" + me
}

func peerSpawn(r peerSpawnReq) (addr, tname string, err error) {
	k, ok := peerKindOf(r.Agent)
	if !ok {
		return "", "", fmt.Errorf("모르는 에이전트 %q — %s", r.Agent, peerKindNames())
	}
	if d := peerDepth(); d >= peerMaxDepth {
		return "", "", fmt.Errorf("동료 호출 깊이 %d가 상한 %d에 닿았다(HC_PEER_DEPTH)", d, peerMaxDepth)
	}
	tname = r.Name
	if tname == "" {
		tname = fmt.Sprintf("peer-%s-%d", k.Name, time.Now().Unix()%1000000)
	}
	if !peerNameRe.MatchString(tname) {
		return "", "", fmt.Errorf("이름은 a-z 0-9 _ - 32자 이하: %q", tname)
	}
	task := peerPreamble
	if !r.AllowWrite {
		task += " " + peerReadOnly
	}
	if strings.TrimSpace(r.Prompt) != "" {
		task += "\n\n" + r.Prompt
	} else {
		task += " 지휘의 다음 메시지를 기다려라."
	}
	argv, err := peerSpawnArgv(k, task)
	if err != nil {
		return "", "", err
	}
	a := []string{"run", "--bg", "--json", "--name", tname, "--label", "hc-peer=1", "--label", "hc-peer-agent=" + k.Name}
	if o := peerOwnerLabel(os.Getenv("HC_TERMINAL_ID"), r.Machine, func() string { return toolcfg.Self("", nil, nil, toolcfg.TailscaleSelf) }); o != "" {
		a = append(a, "--label", "hc-peer-owner="+o)
	}
	if r.Cwd != "" {
		a = append(a, "--cwd", r.Cwd)
	}
	if r.Machine != "" {
		a = append(a, "--on", r.Machine)
	}
	a = append(a, "env", "HC_PEER_CALL=1", "HC_PEER_DEPTH="+strconv.Itoa(peerDepth()+1))
	if r.AllowWrite && r.Machine == "" { // 같은 기계 쓰기 동료만 리드 표식(위임 임대 — peerowner.go). hc run은 환경을 물려주지 않는다
		a = append(a, peerOwnerVars(os.Environ())...)
	}
	a = append(a, argv...)
	o, rc := hcRun(60, errMerge, a...)
	if addr = firstAddr(o); rc != 0 || addr == "" {
		return "", "", fmt.Errorf("hc run 실패(종료 %d): %s", rc, clip(strings.TrimSpace(o), 300))
	}
	// 첫 지시는 띄울 때 인자로 넘어가 새 터미널의 turn 0에 맡긴 것 — 0과 created_ms를 기억(read --wait가 막 뜬 idle 화면을 답으로 주지 않게,
	// peerpend.go). 뒤의 hc get은 created_ms만 쓴다 — 그때 이미 첫 턴이 끝나 turn이 올랐어도 그 값을 기억하면 끝난 답을 「아직」으로 막는다(감사 1차)
	key, cm := peerPendKey(addr, addr), int64(0)
	if t, found, err := peerGet(addr); err == nil && found {
		key, cm = peerPendKey(addr, t.Address), t.Created
	}
	if err := peerPendSave(key, 0, cm); err != nil {
		return addr, tname, fmt.Errorf("%s(%s)를 띄웠다(다시 띄우지 말 것) — 다만 %w", addr, tname, err)
	}
	return addr, tname, nil
}

func peerSpawnCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	p, err := peerParse(a, []string{"--agent", "--name", "--cwd", "--on"}, []string{"--allow-write"})
	if err == nil && p.v["--agent"] == "" {
		err = errors.New("--agent 가 없다")
	}
	if err != nil {
		fmt.Fprintf(errw, "hc-lane peer spawn: %v\n", err)
		return 2
	}
	addr, tname, err := peerSpawn(peerSpawnReq{p.v["--agent"], p.v["--name"], p.v["--cwd"], p.v["--on"], strings.Join(p.rest, " "), p.f["--allow-write"]})
	if err != nil {
		fmt.Fprintf(errw, "hc-lane peer spawn: %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "%s\t%s\n", addr, tname)
	return 0
}

// peerGet: hc get 한 번(주소·이름)
func peerGet(target string) (hcjson.Terminal, bool, error) {
	o, rc := hcRun(30, errDrop, "get", target, "--json")
	return hcjson.ParseGet([]byte(o), rc, "")
}

// peerSend: 받는 쪽이 살아 있고 에이전트가 돌 때만 hc send
func peerSend(target, msg string) error {
	if strings.TrimSpace(msg) == "" {
		return errors.New("보낼 글이 없다")
	}
	t, found, err := peerGet(target)
	switch {
	case err != nil:
		return fmt.Errorf("%s 를 못 읽음: %w", target, err)
	case !found || t.State != "live":
		return fmt.Errorf("%s 는 살아 있지 않다", target)
	}
	if st, why := hcjson.SendTarget(t); st == tri.No {
		return fmt.Errorf("%s 에 보내지 않음: %s", target, why)
	}
	if o, rc := hcRun(30, errMerge, "send", target, msg); rc != 0 {
		return fmt.Errorf("hc send 실패(종료 %d): %s", rc, clip(strings.TrimSpace(o), 300))
	}
	// 보내기 직전 turn을 기억 — read --wait가 이 일이 끝나기 전 옛 화면을 주지 않게(peerpend.go). turn을 모르면 기억하지 않는다(옛 동작)
	if n, ok := hcTurnOf(t); ok {
		if err := peerPendSave(peerPendKey(target, t.Address), n, t.Created); err != nil {
			return fmt.Errorf("%s 에 보냈다(다시 보내지 말 것) — 다만 %w", target, err)
		}
	}
	return nil
}

func peerSendCmd(a []string, in io.Reader, out, errw io.Writer) int {
	p, err := peerParse(a, []string{"--file"}, nil)
	if err == nil && len(p.rest) == 0 {
		err = errors.New("<주소|이름> 이 없다")
	}
	if err != nil {
		fmt.Fprintf(errw, "hc-lane peer send: %v\n", err)
		return 2
	}
	msg, err := peerReadPrompt(p.v["--file"], p.rest[1:], in)
	if err == nil {
		err = peerSend(p.rest[0], msg)
	}
	if err != nil {
		fmt.Fprintf(errw, "hc-lane peer send: %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "보냄 %s\n", p.rest[0])
	return 0
}

// peerReadRes: read 결과
type peerReadRes struct {
	Address string `json:"address"`
	State   string `json:"state"`
	Status  string `json:"status"`
	Turn    string `json:"turn"`
	Screen  string `json:"screen"`
}

// peerRead: wait초까지 working이 끝나기를 기다린 뒤 상태와 화면 끝 lines줄. send·spawn으로 맡긴 일이 아직 시작 전(idle·turn 그대로 —
// peerpend.go)이면 그것도 기다리고, 상한까지 그대로면 옛 화면을 주지 않고 오류(다시 읽는다). wait 0은 지금 화면 그대로
func peerRead(target string, lines, wait int) (peerReadRes, error) {
	end := time.Now().Add(time.Duration(wait) * time.Second)
	var t hcjson.Terminal
	var pend peerPend
	key, have, pending := "", false, false
	for {
		var found bool
		var err error
		if t, found, err = peerGet(target); err != nil {
			return peerReadRes{}, fmt.Errorf("%s 를 못 읽음: %w", target, err)
		} else if !found {
			return peerReadRes{}, fmt.Errorf("%s 가 없다", target)
		}
		if wait > 0 && key == "" {
			key = peerPendKey(target, t.Address)
			if pend, have, err = peerPendLoad(key); err != nil {
				return peerReadRes{}, fmt.Errorf("%s 기다림 기억을 못 읽음: %w", target, err)
			}
		}
		pending = have && !pend.over(t)
		if t.State != "live" || t.Status != "working" && !pending || !time.Now().Before(end) {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if pending && t.Status != "working" {
		n, _ := hcTurnOf(t)
		return peerReadRes{}, fmt.Errorf("%s 는 맡긴 일을 아직 시작하지 않았다(상태 %s · turn %d 그대로, %d초) — 화면은 맡기기 전 것이라 주지 않는다. 다시 read --wait",
			target, orDash(t.Status), n, wait)
	}
	if have && !pending {
		if err := peerPendDrop(key); err != nil {
			return peerReadRes{}, err
		}
	}
	r := peerReadRes{Address: t.Address, State: t.State, Status: orDash(t.Status), Turn: "-"}
	if v, ok := t.Raw["turn"]; ok && string(v) != "null" {
		r.Turn = string(v)
	}
	o, rc := hcRun(30, errDrop, "read", target)
	if rc != 0 {
		return r, fmt.Errorf("hc read 실패(종료 %d)", rc)
	}
	ls := strings.Split(strings.TrimRight(o, "\n"), "\n")
	if len(ls) > lines {
		ls = ls[len(ls)-lines:]
	}
	r.Screen = strings.Join(ls, "\n")
	return r, nil
}

func peerReadCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	p, err := peerParse(a, []string{"--lines", "--wait"}, []string{"--json"})
	lines, wait := 80, 0
	if err == nil && len(p.rest) != 1 {
		err = errors.New("<주소|이름> 하나를 준다")
	}
	for _, kv := range []struct {
		k string
		p *int
	}{{"--lines", &lines}, {"--wait", &wait}} {
		if v := p.v[kv.k]; err == nil && v != "" {
			if *kv.p, err = strconv.Atoi(v); err == nil && *kv.p < 0 {
				err = fmt.Errorf("%s 는 0 이상", kv.k)
			}
		}
	}
	if err != nil {
		fmt.Fprintf(errw, "hc-lane peer read: %v\n", err)
		return 2
	}
	r, err := peerRead(p.rest[0], lines, wait)
	if err != nil {
		fmt.Fprintf(errw, "hc-lane peer read: %v\n", err)
		return 1
	}
	if p.f["--json"] {
		return writeJSON(out, r)
	}
	fmt.Fprintf(out, "%s\tstate %s\tstatus %s\tturn %s\n%s\n", r.Address, r.State, r.Status, r.Turn, r.Screen)
	return 0
}

// peerClose: hc-peer=1 라벨이 있는 살아 있는 터미널만 hc kill
func peerClose(target string) error {
	t, found, err := peerGet(target)
	switch {
	case err != nil:
		return fmt.Errorf("%s 를 못 읽음: %w", target, err)
	case !found || t.State != "live":
		return fmt.Errorf("%s 는 살아 있지 않다", target)
	case t.Labels["hc-peer"] != "1":
		return fmt.Errorf("%s 는 동료 터미널(라벨 hc-peer=1)이 아니다 — 끄지 않음", target)
	}
	if o, rc := hcRun(30, errMerge, "kill", target); rc != 0 {
		return fmt.Errorf("hc kill 실패(종료 %d): %s", rc, clip(strings.TrimSpace(o), 300))
	}
	return nil
}

func peerCloseCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	if len(a) != 1 || strings.HasPrefix(a[0], "-") {
		fmt.Fprintln(errw, "hc-lane peer close: <주소|이름> 하나를 준다")
		return 2
	}
	if err := peerClose(a[0]); err != nil {
		fmt.Fprintf(errw, "hc-lane peer close: %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "닫음 %s\n", a[0])
	return 0
}
