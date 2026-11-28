package main

// 지목된 레인만 받는 기계(2026-11-29 ht-pinned-only, docs/hc-fill/machine-caps.md 「지목」 — 사용자 「지휘컴퓨터를 사실 최대한 지휘쪽만
// 맡기고」). 손잡이 pinned_only@<기계> 1이면 그 기계는 그 기계를 지목한 레인만 새로 받는다(쿠버네티스 제어 노드의 taint·toleration 꼴 —
// 차례가 아니라 자격으로 막아 부하 셈·굶음 막기가 일반 레인을 흘려보내지 않게). 감사·떠 있는 레인·revive(그 줄의 기계 그대로)는 무관

import "strings"

// machPinned: 그 기계가 지목된 레인만 받는가(손잡이 pinned_only@<기계> 1)
func machPinned(m string) bool {
	v, ok := knobConf("pinned_only@" + m)
	return ok && v == "1"
}

// staticCand: 줄의 정적 후보인가 — 기계 제한·「필요:」 능력·저장소·가벼운 일만(보통 레인). placeCands·adviseWait·ovqRoom이 같은 거름을 쓴다
func staticCand(m, p, only, need string, light bool) bool {
	return (only == "-" || inlist(m, only)) && mhas(m, need) && repoOf(p, m) != "" && (light || !machLight(m))
}

// pinOut <기계> <프로젝트> <기계제한> <능력> <가벼움>: 지목만 받는 기계 m이 이 줄을 받지 않는가 — 줄이 m을 지목하지 않았다.
// 지목 = ① --only가 m을 적었다 ② 정적 후보에 지목만이 아닌 기계가 하나도 없다(능력·저장소가 지목만 기계에만 있다)
func pinOut(m, p, only, need string, light bool) bool {
	if !machPinned(m) || only != "-" && inlist(m, only) {
		return false
	}
	for _, mc := range machines() {
		if !machPinned(mc.Name) && staticCand(mc.Name, p, only, need, light) {
			return true
		}
	}
	return false
}

// pinWaitNote <대기 줄>: ls 비고 — 기계 제한 없는 쓰기 줄을 받지 않는 지목만 기계(「지목만 빼고 here」), 없으면 빈 글
func pinWaitNote(r Row) string {
	if dash(r.F(qOnly)) != "-" || strings.HasPrefix(r.F(qAudit), "audit=") {
		return ""
	}
	light, _ := laneWeight(r)
	var o []string
	for _, mc := range machines() {
		if pinOut(mc.Name, r.F(qProj), "-", needs(r.F(qBrief)), light) {
			o = append(o, mc.Name)
		}
	}
	if len(o) == 0 {
		return ""
	}
	return "지목만 빼고 " + strings.Join(o, ",")
}
