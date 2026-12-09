package main

// statepeers.go: 상태 한 장의 그룹 안쪽 칸(ht-group-lead-hardening B-3, docs/ops/state.md lanes[].sub_summary·peers) — 한 워크트리 그룹의
// 리드가 안에서 돌리는 하위 작업과 타사 동료를 상황판에 보인다. 이미 읽은 재료만: 이번 hc ls(hterms)의 동료 라벨, 레인 줄의 쉼 한 문 까닭
// (bg_cmd — rest.tsv), last.tsv 마지막 사건. hc 호출을 늘리지 않는다

import (
	"cmp"
	"regexp"
	"strings"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/opsstate"
)

// subRe: 쉼 한 문 활동 까닭 가운데 하위 작업 몫(「배경 하위 에이전트 n개 안 끝남」·「agy 하위 에이전트 n개 도는 중」·「배경 작업 n개 도는 중」)
var subRe = regexp.MustCompile(`(하위 에이전트|배경 작업) \d+개`)

// stateGroups: 떠 있는 레인마다 동료와 하위 작업 요약. addr는 레인 이름 → 대기열 줄 주소(Facts.Addr), last는 last.tsv 줄.
// hterms를 못 읽었으면(ok=false) 동료는 비운다(모름을 없음으로 적지 않게 — 칸 없음)
func stateGroups(s *opsstate.State, addr map[string]string, last map[string]Row, hterms []hcjson.Terminal, ok bool) {
	for i := range s.Lanes {
		l := &s.Lanes[i]
		if !l.Open {
			continue
		}
		l.SubSummary = laneSubSummary(l.BgCmd, last[l.Name])
		if a := addr[l.Name]; ok && a != "" {
			l.Peers = lanePeers(a, hterms)
		}
	}
}

// laneSubSummary: 하위 작업 활동 까닭(있으면)과 마지막 「중간」 보고(있으면)를 「 · 」로. 둘 다 없으면 빈 값
func laneSubSummary(bg string, x Row) string {
	var p []string
	if subRe.MatchString(bg) {
		p = append(p, bg)
	}
	if x != nil && x.F(lsState) == "중간" {
		if m := strings.TrimSpace(undash(x.F(lsMsg))); m != "" {
			p = append(p, "중간: "+m)
		}
	}
	return strings.Join(p, " · ")
}

// lanePeers: 레인 주소 laneAddr를 주인으로 둔 살아 있는 동료(라벨 hc-peer=1) — 목록 차례 그대로
func lanePeers(laneAddr string, hterms []hcjson.Terminal) []opsstate.LanePeer {
	var ps []opsstate.LanePeer
	for _, t := range hterms {
		if t.State != "live" || t.Labels["hc-peer"] != "1" || !peerOwnedBy(t.Address, t.Labels["hc-peer-owner"], laneAddr) {
			continue
		}
		ps = append(ps, opsstate.LanePeer{Addr: t.Address, Name: t.Name, Agent: cmp.Or(t.Labels["hc-peer-agent"], t.Agent), Status: t.Status})
	}
	return ps
}

// peerOwnedBy: 동료(peerAddr)의 주인 칸 owner가 레인 주소 laneAddr인가 — 기계까지 견준다(이 기계 접두 「<LOCAL>/」는 양쪽에서 뗀다).
// 접두 없는 주인 칸은 같은 기계에 띄운 동료(hc-lane peer가 --on 없이 적는 $HC_TERMINAL_ID)라 동료 주소의 기계 접두를 붙인다. --on으로 다른
// 기계에 띄운 동료는 「<띄운 기계>/<tN>」(감사 atprtzs-bvpvw2 M1·L8 — 그 기계의 같은 tN 레인 것으로 보지 않게)이라 그대로, 「?/<tN>」(띄운
// 기계 모름)은 어느 레인과도 안 맞는다. 이 판 전에 --on으로 띄워 접두 없이 남은 옛 동료는 동료가 도는 기계로 읽힌다(표시만)
func peerOwnedBy(peerAddr, owner, laneAddr string) bool {
	owner = strings.TrimSpace(owner)
	if owner == "" || laneAddr == "" {
		return false
	}
	if !strings.Contains(owner, "/") {
		if i := strings.LastIndexByte(peerAddr, '/'); i >= 0 {
			owner = peerAddr[:i+1] + owner
		}
	}
	local := func(a string) string { return strings.TrimPrefix(a, LOCAL+"/") }
	return local(owner) == local(laneAddr)
}
