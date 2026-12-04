package main

// 기계·풀별 가용 상태(ht-multi-agent): 격리 점검의 「probe pool …」 줄을 기계×풀 단위로 풀어 DATA/pool-status.tsv에
// 적고, 멀티 에이전트 배치(place)·운영 에이전트(opsagent)·실물 점검(upstream)이 그 기계에서 해당 풀이 쓸 수 있는지를 본다.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"herdr-tools/internal/tri"
	"herdr-tools/internal/workermac"
)

type poolRec struct {
	State  string // ok · zero · missing · unknown
	Usable int
	At     int64
}

// POOLSTAT: 기계 → 풀 명령 → 최근 점검 상태(cordonTick이 갱신, 처음 물을 때 파일에서 읽음)
var (
	POOLSTAT     map[string]map[string]poolRec
	poolStatData string
)

func poolStatusFile() string { return DATA + "/pool-status.tsv" }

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

// poolStatSave: 이번 바퀴 PROBE의 풀 결과를 기존 파일에 합쳐 쓰고 POOLSTAT를 갱신한다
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

// poolAvail: 기계 m에서 풀 px를 쓸 수 있나 — ok면 Yes, zero·missing이면 No, 미점검·unknown이면 Unknown. px가 비면 Yes
func poolAvail(m, px string) tri.State {
	if px == "" {
		return tri.Yes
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
