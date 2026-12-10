package main

// 기계·풀별 가용 상태(ht-multi-agent): 격리 점검의 「probe pool …」 줄을 기계×풀 단위로 풀어 DATA/pool-status.tsv에
// 적고, 멀티 에이전트 배치(place)·운영 에이전트(opsagent)·실물 점검(upstream)이 그 기계에서 해당 풀이 쓸 수 있는지를 본다.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/tri"
	"herdr-tools/internal/workermac"
)

type poolRec struct {
	State  string // ok · zero · missing · unknown
	Usable int
	At     int64
}

// poolHold: 풀 소진(429) 사건 하나 — 레인·감사 터미널이 풀 소진 글로 멈춘 것을 본 기록(poolHoldExhausted). 풀 점검(probe)은 계정 수만 세어
// 모델 하나가 소진된 풀도 ok로 낸다(2026-12-11 TeamAgy) — 그래서 점검과 따로 둔다. 열쇠는 기계·풀·터미널 주소·실행(Run)이고, 처음 본 때(First)와
// 만료(Until)는 처음 볼 때 한 번만 정한다(다시 봐도 바꾸지 않음). 풀의 건너뜀 = 지나지 않은 사건이 하나라도 있음(poolHeldUntil)
type poolHold struct {
	M, Px, Addr, Run string
	First, Until     int64
}

// POOLSTAT: 기계 → 풀 명령 → 최근 점검 상태(cordonTick이 갱신, 처음 물을 때 파일에서 읽음). POOLHOLDS: 풀 소진 사건들(같은 방식)
var (
	POOLSTAT     map[string]map[string]poolRec
	poolStatData string
	POOLHOLDS    []poolHold
	poolHoldData string
)

func poolStatusFile() string { return DATA + "/pool-status.tsv" }
func poolHoldsFile() string  { return DATA + "/pool-holds.tsv" }

func poolStatLoad() map[string]map[string]poolRec {
	out := map[string]map[string]poolRec{}
	for _, r := range readRows(poolStatusFile()) {
		m, px, st := r.F(psMach), r.F(psPool), r.F(psState)
		if m == "" || px == "" || (st != "ok" && st != "zero" && st != "missing" && st != "unknown") {
			continue
		}
		if out[m] == nil {
			out[m] = map[string]poolRec{}
		}
		out[m][px] = poolRec{State: st, Usable: atoi10(r.F(psUsable)), At: int64(atoi10(r.F(psAt)))}
	}
	return out
}

func poolStatMap() map[string]map[string]poolRec {
	if POOLSTAT == nil || poolStatData != DATA {
		POOLSTAT = poolStatLoad()
		poolStatData = DATA
	}
	return POOLSTAT
}

// poolStatNeedsRefresh: 멀티 풀(worker.proxy 2개 이상)인데 그 기계의 풀 상태에 빠진 풀이 있으면 한 번 바로 묻는다
func poolStatNeedsRefresh(m string) bool {
	cmds := strings.Fields(poolCmd())
	if len(cmds) <= 1 {
		return false
	}
	pm := poolStatLoad()[m]
	for _, c := range cmds {
		if _, ok := pm[c]; !ok {
			return true
		}
	}
	return false
}

// poolStatParseLine: 「ok|bad|unknown <글>」에서 풀별 상태를 뽑는다. 멀티 풀 괄호 요약이 있으면 그대로,
// 없고 worker.proxy가 1개면 그 풀 하나로, 여럿인데 괄호가 없으면(옛 판·모름) 모두 unknown으로 기록한다
func poolStatParseLine(v string, cmds []string, now int64) map[string]poolRec {
	st, msg, _ := strings.Cut(strings.TrimSpace(v), " ")
	if items := workermac.ParsePoolSummary(msg); len(items) > 0 {
		m := map[string]poolRec{}
		for px, it := range items {
			m[px] = poolRec{State: it.State, Usable: it.Usable, At: now}
		}
		return m
	}
	if len(cmds) == 0 {
		return nil
	}
	if len(cmds) == 1 {
		px := cmds[0]
		switch st {
		case "ok":
			n := 1
			for _, f := range strings.Fields(msg) {
				if k, err := strconv.Atoi(f); err == nil && k > 0 {
					n = k
					break
				}
			}
			return map[string]poolRec{px: {State: "ok", Usable: n, At: now}}
		case "bad":
			return map[string]poolRec{px: {State: "zero", Usable: 0, At: now}}
		default:
			ps := "unknown"
			if strings.Contains(msg, "명령 없음") {
				ps = "missing"
			}
			return map[string]poolRec{px: {State: ps, Usable: 0, At: now}}
		}
	}
	// 멀티 풀 설정인데 괄호 요약이 없다(옛 판 워커·오류): 모든 풀을 unknown으로 기록해 다음 바퀴 무한 재조회를 막는다
	m := map[string]poolRec{}
	for _, c := range cmds {
		m[c] = poolRec{State: "unknown", Usable: 0, At: now}
	}
	return m
}

// poolStatSave: 이번 바퀴 PROBE의 풀 결과를 기존 파일에 합쳐 쓰고 POOLSTAT를 갱신한다(풀 소진 사건은 따로 — pool-holds.tsv)
func poolStatSave(now int64) {
	cmds := strings.Fields(poolCmd())
	cur := poolStatLoad()
	updated := false
	for m, p := range PROBE {
		v, ok := p["pool"]
		if !ok {
			continue
		}
		parsed := poolStatParseLine(v, cmds, now)
		if len(parsed) == 0 {
			continue
		}
		cur[m] = parsed
		updated = true
	}
	POOLSTAT = cur
	poolStatData = DATA
	if dry || !updated {
		return
	}
	poolStatWrite(cur)
}

// poolStatWrite: 기계×풀 상태 전부를 pool-status.tsv에 쓴다(내용이 같으면 쓰지 않음)
func poolStatWrite(cur map[string]map[string]poolRec) {
	var ms []string
	for m := range cur {
		ms = append(ms, m)
	}
	sort.Strings(ms)
	var b strings.Builder
	for _, m := range ms {
		var pxs []string
		for px := range cur[m] {
			pxs = append(pxs, px)
		}
		sort.Strings(pxs)
		for _, px := range pxs {
			r := cur[m][px]
			fmt.Fprintf(&b, "%s\t%s\t%s\t%d\t%d\n", m, px, r.State, r.Usable, r.At)
		}
	}
	if old, _ := readFile(poolStatusFile()); old == b.String() {
		return
	}
	if err := writeAtomic(poolStatusFile(), b.String()); err != nil {
		say("풀 상태 기록을 못 씀: %v", err)
	}
}

// poolRetryRe: 풀 프록시가 소진 글에 붙이는 남은 시간(「Retry in 182348s」)
var poolRetryRe = regexp.MustCompile(`(?i)retry in\s*([0-9]+)\s*s`)

func poolHoldsLoad() []poolHold {
	var out []poolHold
	for _, r := range readRows(poolHoldsFile()) {
		h := poolHold{M: r.F(plMach), Px: r.F(plPool), Addr: undash(r.F(plAddr)), Run: r.F(plRun), First: int64(atoi10(r.F(plFirst))), Until: int64(atoi10(r.F(plUntil)))}
		if h.M != "" && h.Px != "" && h.Run != "" && h.Until > 0 {
			out = append(out, h)
		}
	}
	return out
}

func poolHoldsMap() []poolHold {
	if POOLHOLDS == nil || poolHoldData != DATA {
		POOLHOLDS, poolHoldData = poolHoldsLoad(), DATA
	}
	return POOLHOLDS
}

// poolHoldsWrite: 사건 전부를 pool-holds.tsv에 쓰고 POOLHOLDS를 갱신한다(dry면 메모리만)
func poolHoldsWrite(hs []poolHold) {
	POOLHOLDS, poolHoldData = append([]poolHold{}, hs...), DATA // nil이 아닌 빈 값 — 지운 뒤 파일을 다시 읽지 않게
	if dry {
		return
	}
	var b strings.Builder
	for _, h := range hs {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%d\t%d\n", h.M, h.Px, dash(h.Addr), h.Run, h.First, h.Until)
	}
	if err := writeAtomic(poolHoldsFile(), b.String()); err != nil {
		say("풀 소진 사건 기록을 못 씀: %v", err)
	}
}

// poolHeldUntil: 기계 m의 풀 px에서 now에 지나지 않은 사건 가운데 가장 늦은 만료, 없으면 0 — 건너뜀 판정은 이 한 곳(poolAvail)
func poolHeldUntil(m, px string, now int64) int64 {
	var u int64
	for _, h := range poolHoldsMap() {
		if h.M == m && h.Px == px && h.Until > now {
			u = max(u, h.Until)
		}
	}
	return u
}

// poolHoldExhausted: 기계 m의 터미널(addr, 그 실행 run)이 풀 소진(poolExhaustedMsg) 글로 멈췄을 때 그 풀의 사건으로 적는다. 풀은 후보 프로필(profs) 가운데
// 글에 이름이 나온 풀(「TeamAgy pool exhausted」), 없으면 그 터미널이 띄운 에이전트 종류(kind — hc ls agent 칸)의 프로필 풀, 그것도 모르면
// 지금 그 기계에서 고를 첫 프로필의 풀. 만료는 처음 본 때 기준으로 글의 「Retry in N s」, 없으면 다음 풀 점검까지(cdPool 간격 — 상한).
// 사건(기계·풀·주소·실행)은 한 번만 적는다: 바퀴마다 다시 봐도, 다른 터미널과 번갈아 봐도 만료를 밀거나 지난 뒤 다시 막지 않는다. 지난 사건은
// 그 터미널이 표에서 사라지면(lsGone) 지운다 — 남아 있는 동안은 본 것으로 둔다. 적은 풀(풀을 모르면 빈 값 — 풀이 없는 프로필은 건너뛸 수 없다).
// run을 모르면 처음 본 시각이 사건 이름이다. run 바퀴 잠금 안에서 부른다
func poolHoldExhausted(m string, profs []string, kind, addr, run, msg string, now int64) string {
	low, px := strings.ToLower(msg), ""
	for _, p := range profs {
		if x := agentProxyOf(p); x != "" && strings.Contains(low, strings.ToLower(x)) {
			px = x
			break
		}
	}
	for _, p := range profs {
		if px != "" || kind == "" {
			break
		}
		if profKind(p) == kind {
			px = agentProxyOf(p)
		}
	}
	if px == "" {
		if p, ok := agentPickOn(profs, m); ok {
			px = agentProxyOf(p)
		}
	}
	if px == "" {
		return ""
	}
	if run == "" {
		run = "@" + strconv.FormatInt(now, 10)
	}
	var keep []poolHold
	for _, h := range poolHoldsMap() {
		if h.M == m && h.Px == px && h.Addr == addr && h.Run == run {
			return px // 이미 적은 사건 — 만료를 밀지도, 지난 뒤 다시 막지도 않는다
		}
		if h.Until > now || !lsGone(h.Addr) {
			keep = append(keep, h)
		}
	}
	until := now + cdPool.every
	if sm := poolRetryRe.FindStringSubmatch(msg); sm != nil {
		if n, err := strconv.ParseInt(sm[1], 10, 64); err == nil && n > 0 {
			until = now + n
		}
	}
	poolHoldsWrite(append(keep, poolHold{M: m, Px: px, Addr: addr, Run: run, First: now, Until: until}))
	say("풀 건너뜀 %s @%s: %s까지 — %s", px, m, time.Unix(until, 0).Format("01-02 15:04"), strings.TrimSpace(msg))
	return px
}

// termKind: 이번 표(TERMS)에서 그 주소 터미널이 띄운 에이전트 종류(hc ls agent 칸), 모르면 빈 값
func termKind(addr string) string {
	for _, t := range TERMS {
		if t.Addr == addr {
			return workermac.AgentNorm(t.Agent)
		}
	}
	return ""
}

// poolAvail: 기계 m에서 풀 px를 쓸 수 있나 — 지나지 않은 풀 소진 사건이 있으면 No, ok면 Yes, zero·missing이면 No, 미점검·unknown이면 Unknown.
// px가 비면 Yes. 프로필 고르기(레인·감사·운영 에이전트 — agentUsableOn, 실물 점검 — upPoolOK)가 모두 이 한 곳을 본다
func poolAvail(m, px string) tri.State {
	if px == "" {
		return tri.Yes
	}
	if poolHeldUntil(m, px, nowUnix()) > 0 {
		return tri.No
	}
	r, ok := poolStatMap()[m][px]
	if !ok {
		return tri.Unknown
	}
	switch r.State {
	case "ok":
		return tri.Yes
	case "zero", "missing":
		return tri.No
	default:
		return tri.Unknown
	}
}
