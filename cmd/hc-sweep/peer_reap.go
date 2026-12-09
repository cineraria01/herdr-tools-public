package main

// 고아 동료 터미널(ht-group-lead-hardening B-2, docs/hc-sweep/busy-idle.md 「고아 동료」): hc-lane peer spawn·MCP peer_spawn이 띄운 배경
// 동료(라벨 hc-peer=1·hc-peer-owner=<띄운 터미널>)는 대개 리드의 작업 트리에서 돌아 「작업 트리 남음」으로 끝없이 남았고, 작업 트리 밖이어도
// worker가 아니면 R3(6시간)까지 자리를 쥐었다. 주인이 이번 hc ls에 살아 있지 않은 동료는 쉰 지 R2 문턱이 지나면 judge가 R2를 낸다 —
// 닫기는 다른 규칙처럼 settle(쉼 판정 rest) → closeTerm 한 길이다. 동료를 닫아도 작업 트리는 건드리지 않는다(그 폴더는 리드 것).
// 주인이 살아 있거나 모르면 동료는 어떤 규칙으로도 닫지 않는다(주인이 peer close로 끄거나 hc가 주인과 함께 끝낸다). 단 다른 기계 주인·
// 주인 칸 없는 동료는 이 기계 목록으로 생사를 영영 알 수 없으니 원격 동료 갈래(rolePeerRemote — 작업 트리 보호·R3 6시간)다: 모름 보호로
// 묶으면 주인이 사라져도 영원히 안 닫혀 옛 판(R3에서 닫음)보다 나빠지고(결함 c18edfcc8d15), worker로 떨어뜨리면 hc가 적는 parent 때문에
// R2(10분)로 닫힌다(감사 atps4rc-nii363). 갈래는 judge.go roleOf 한 곳이 가른다

import (
	"fmt"
	"strings"
	"sync"
)

// peerFact: 동료 터미널의 주인(라벨 hc-peer-owner)과 그 주인이 이번 hc ls에 살아 있나. owner가 빈 값이면(동료 아님·주인 칸 없음) 0값
type peerFact struct {
	owner  string
	alive  tri  // yes 살아 있음 · no 이번 목록에 없음(또는 끝남) · missing 모름(목록을 못 믿음·다른 기계 주인)
	remote bool // 모름의 까닭이 다른 기계 주인(주인 라벨 접두가 이 기계가 아님·「?」·이 기계 이름 모름) — roleOf가 원격 동료 갈래로 가른다
}

// peerSelf: 이 기계의 hc 기계 이름(NAS 단계와 같은 toolcfg.Self 차례 — 띄운 쪽 hc-lane peer가 원격 동료 주인 라벨 접두에 쓰는 이름과 같은 길).
// 접두 붙은 주인 라벨을 처음 볼 때 한 번만 구한다(Tailscale 물음). 모르면 ""
var peerSelf = sync.OnceValue(func() string { return nasMachine(run) })

// peerFacts: t가 동료(hc-peer=1이고 주인 칸 있음)면 그 주인이 list(이번 hc ls의 terminals)에 살아 있나. 주인 라벨이 「<기계>/<tN>」이면
// (다른 기계에서 --on으로 띄운 동료 — 감사 atprtzs-bvpvw2 M1) 그 기계가 이 기계일 때만 접두를 떼고 견주고, 아니면(「?」·이 기계 이름 모름
// 포함) 모름이다 — 이 기계 목록으로는 다른 기계 주인이 살았는지 모른다. 맞춤은 넓게(넓을수록 남기는 쪽): 주소 그대로·기계 접두를 뗀 끝 칸끼리.
// hc가 기록한 부모(parent)가 살아 있어도 살아 있음. 상태 칸이 「finished」가 아니면(꼴 틀림 포함) 살아 있다고 본다.
// 목록에 t 자신이 없으면 그 목록을 못 믿는다(모름)
func peerFacts(t map[string]any, list []any) peerFact {
	labels := obj(t, "labels")
	owner := strings.TrimSpace(str(labels, "hc-peer-owner"))
	if str(labels, "hc-peer") != "1" || owner == "" {
		return peerFact{}
	}
	if i := strings.LastIndexByte(owner, '/'); i >= 0 {
		if self := peerSelf(); self == "" || owner[:i] != self {
			return peerFact{owner: owner, alive: missing, remote: true}
		}
	}
	want := map[string]bool{lastPart(owner): true}
	if p := str(t, "parent"); p != "" {
		want[lastPart(p)] = true
	}
	self, alive := false, false
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		a := str(m, "address")
		if a != "" && a == str(t, "address") {
			self = true
			continue
		}
		if a != "" && want[lastPart(a)] && str(m, "state") != "finished" {
			alive = true
		}
	}
	switch {
	case alive:
		return peerFact{owner: owner, alive: yes}
	case !self:
		return peerFact{owner: owner, alive: missing}
	}
	return peerFact{owner: owner, alive: no}
}

// lastPart: 「기계/tN」의 끝 칸(접두 없으면 그대로)
func lastPart(a string) string {
	return a[strings.LastIndexByte(a, '/')+1:]
}

// peerRule: 동료 규칙(judge가 보호 관문 다음에 동료 갈래 — roleOf — 에만 부른다). 쉰 시간은 다른 규칙과 같은 status_ms부터(settle이
// 대화 기록 활동으로 다시 센다).
//   - rolePeerLocal: 주인이 살았거나 모르면 보호, 고아면 R2(sweep_r2, 0 이하로 읽히면 10분) 문턱 — 작업 트리는 리드 것이라 보지 않는다
//   - rolePeerRemote: 주인 생사를 영영 모르니 R2로 닫지 않는다. 작업 트리 안이면 남기고, 밖이면 R3(sweep_r3) 문턱에 닫는다(안전망 —
//     모름 보호로 묶으면 주인이 사라져도 영원히 안 닫힌다, 결함 c18edfcc8d15)
func peerRule(role termRole, f facts, now, changed float64) (rule, why string) {
	p, idle := f.peer, now-changed
	if role == rolePeerRemote {
		switch {
		case f.worktree != no:
			return "", wtKept(f)
		case idle >= float64(lim.r3)*minute:
			return "R3", ""
		}
		return "", fmt.Sprintf("보호: 원격 동료(주인 %s 생사 모름), 쉰 지 %d분(R3 %s 전)", dash(p.owner), int(idle/minute), lim.r3Text())
	}
	if p.alive != no {
		state := "살아 있음"
		if p.alive == missing {
			state = "살았는지 모름(hc ls에 자기도 없음)"
		}
		return "", fmt.Sprintf("보호: 동료 주인 %s %s", p.owner, state)
	}
	r2 := lim.r2
	if r2 <= 0 {
		r2 = 10
	}
	if idle < float64(r2)*minute {
		return "", fmt.Sprintf("고아 동료(주인 %s 없음), 쉰 지 %d분(R2 %d분 전)", p.owner, int(idle/minute), r2)
	}
	return "R2", ""
}
