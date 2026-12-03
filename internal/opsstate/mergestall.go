package opsstate

// 병합 줄의 「안 움직임」·「느림」(advise.go에서 나눔 — 줄 수 예산, docs/ops/advise.md merge-stall·merge-slow)

import (
	"fmt"
	"sort"

	"herdr-tools/internal/mergerstate"
)

// MergeWait: 병합기가 기다리는 대상 — 기계·주소(병합기가 못 찾았으면 빈 값)·역할(병합기가 쓴 글)·띄운 나이, 살아 있나(live·gone·?
// — 이번 hc ls에서 그 주소, 못 읽었거나 주소가 빈 값(병합기가 아직 못 적음 — 다시 맡긴 직후)이면 ?)
type MergeWait struct {
	Machine string `json:"machine"`
	Addr    string `json:"addr"`
	Role    string `json:"role"`
	AgeS    *int   `json:"age_s"`
	Live    string `json:"live"`
	Hold    string `json:"hold,omitempty"` // 그 대상이 기다리는 것(병합기 기록 waits[].hold — 검증 자리 대기·사람 확인 기다림)
}

// WithdrawFails:같은 제출이 든 묶음이 이만큼 실패하면 「거둘 수 있음」(두 번 넘게 — ht-merger-withdraw)
const WithdrawFails = 3

// MergeRecStaleS: 병합기 기록이 이만큼(초 — run 바퀴 두 번쯤) 묵으면 그 나이를 글에 붙인다(멈춤 근거·hc-fill 레인 줄 덧말·status 병합기 줄 —
// ht-merge-time-words: 묵은 기록의 「n분째」를 지금 시계로 늘려 보였다)
const MergeRecStaleS = 120

// mergeLineItems: 살아 있는 병합기의 줄이 찬 병합 줄 항목 — 안 움직임·느림, 그리고 제출마다 거둘 수 있음
func mergeLineItems(m MergeLine, th Thresholds) []Item {
	var o []Item
	if it, ok := mergeStall(m, th); ok {
		o = append(o, it)
	}
	return append(o, withdrawItems(m)...)
}

// withdrawItems: 줄에 선 제출 가운데 그 제출이 든 묶음이 WithdrawFails번 넘게 실패한 것(병합기 기록 fails) — 레인 항목이라 주인 지휘에게
// 간다. 판단은 주인 지휘다(먼저 든 변경과 부딪힌 진짜 실패인지 — 흔들림이면 그대로 둔다). 병합기·운영 에이전트는 스스로 거두지 않는다
func withdrawItems(m MergeLine) []Item {
	var ls []string
	for l, n := range m.Fails {
		if n >= WithdrawFails {
			ls = append(ls, l)
		}
	}
	sort.Strings(ls)
	o := make([]Item, 0, len(ls))
	for _, l := range ls {
		o = append(o, Item{Key: "withdraw:" + l, Kind: "withdraw", What: fmt.Sprintf("거둘 수 있음: %s(%s 병합 줄)", l, m.Project),
			Evidence: fmt.Sprintf("그 제출이 든 묶음이 %d번 실패(병합기 기록)", m.Fails[l]),
			Cost:     "깨질 제출이 줄에 남으면 묶음·검증 바퀴마다 다시 실패하고 뒤 제출이 그만큼 기다린다",
			Next:     []string{"hc-fill withdraw " + l + " --why '<까닭>' --dry-run"}, Sure: SureJudge})
	}
	return o
}

// humanWait: 병합 쪽 풀이의 에이전트가 모두 사람 확인을 기다림(병합기 기록 단계 resolve, waits[].hold HoldHuman) — 병합기가 멈춤 사건을
// 이미 사람 할 일로 보냈으니 「안 움직임」을 겹쳐 내지 않는다(ht-merge-stall-words). 하나라도 일하는 중이면 병합기가 진행으로 적는다
func humanWait(m MergeLine) bool {
	if m.Phase != mergerstate.Resolve || len(m.Waits) == 0 {
		return false
	}
	for _, w := range m.Waits {
		if w.Hold != mergerstate.HoldHuman {
			return false
		}
	}
	return true
}

// mergeStall: 줄이 찬 병합 줄의 「안 움직임」·「느림」. 재료는 병합기가 쓴 상태 한 장(hc-fill이 MergeLine에 옮김 — docs/hc-lane/merger-state.md)
// 뿐이다(ht-merger-state-record — 밖에서 이름·일지로 짐작하던 것을 다섯 번 고쳤다). 시계는 가장 오래된 제출의 나이, 병합기의 마지막 진행
// 시각은 그 제출 뒤에 병합기가 나아간 것이 있나의 보조 — 조용한 시간 = min(가장 오래 나이, 마지막 진행 나이)(2026-11-24 advise-merge-stall-age
// — 40분 비었던 줄에 4분 전 제출 1건이 울렸다). 기록을 모르면(옛 판 병합기 등 — Phase 빈 값) 정하지 않는다. 착지 단계이고 진행이 문턱
// 안이면 안 움직임이 아니라 그 착지 나이를 SlowMin과 견준다(merge-slow — 안쪽 단계가 있으면 그 단계로)
func mergeStall(m MergeLine, th Thresholds) (Item, bool) {
	ev := fmt.Sprintf("줄 %d · 가장 오래 %s", *m.Length, age(m.OldestAgeS))
	if m.OldestLane != "" {
		ev += "(" + m.OldestLane + ")"
	}
	next := []string{"hc-lane logs", "hc-fill status"}
	stale := m.LastRoundAgeS != nil && th.WaitMin > 0 && *m.LastRoundAgeS >= th.WaitMin*60
	if m.Landing != "" && m.LandingAgeS != nil && !stale {
		if th.SlowMin <= 0 || *m.LandingAgeS < th.SlowMin*60 {
			return Item{}, false
		}
		on := ""
		if m.LandOn != "" {
			on = "(" + m.LandOn + ")"
		}
		what := fmt.Sprintf("병합 줄이 느림: %s — 맨 앞 %s 착지 검증 %d분째%s", m.Project, m.Landing, *m.LandingAgeS/60, on)
		cost := "착지 검증이 끝날 때까지 뒤 제출이 모두 기다린다"
		if m.Inner != "" { // 착지 안쪽 단계(착지 스크립트가 알린 것 — 예: 공개 선점 기다림)
			what = fmt.Sprintf("병합 줄이 느림: %s — 맨 앞 %s %s %s째(착지 %d분째%s)", m.Project, m.Landing, m.Inner, age(m.InnerAgeS), *m.LandingAgeS/60, on)
			cost = "착지의 그 단계가 끝날 때까지 뒤 제출이 모두 기다린다"
		}
		return Item{Key: "merge-slow:" + m.Project, Kind: "merge-slow", What: what,
			Evidence: ev + " · 검증 맡김 " + ival(m.Delegated) + "번", Cost: cost, Next: next, Sure: SureJudge}, true
	}
	q := m.OldestAgeS
	if m.LastRoundAgeS != nil && (q == nil || *m.LastRoundAgeS < *q) {
		q = m.LastRoundAgeS
	}
	if th.WaitMin <= 0 || q == nil || m.Phase == "" || *q < th.WaitMin*60 || humanWait(m) {
		return Item{}, false
	}
	ev += " · 단계 " + or(m.PhaseWhy, m.Phase) + " " + age(m.PhaseAgeS) + "째"
	if m.Inner != "" {
		ev += " · 안쪽 단계 " + m.Inner + " " + age(m.InnerAgeS) + "째"
	}
	if m.Landing != "" { // 착지 단계인데 진행이 멎음
		if m.LandOn != "" {
			ev += " · 워커 착지 멈춤 " + m.LandOn + " " + age(m.LandingAgeS)
		} else {
			ev += " · 착지 멈춤 " + m.Landing + " " + age(m.LandingAgeS)
		}
	}
	for _, w := range m.Waits { // 기다리는 대상 — 병합기가 적은 주소를 이번 hc ls에서
		who := " · 기다리는 " + w.Role + " " + or(w.Addr, w.Machine)
		switch {
		case w.Addr == "":
			ev += who + " 터미널 모름(병합기가 못 찾음)"
		case w.Live == "gone":
			ev += who + " 터미널 없음"
		case w.Live == "live":
			ev += who + " 진행 없음"
		default:
			ev += who + " 살아 있는지 모름(hc ls 못 읽음)"
		}
	}
	switch {
	case m.LastRoundAgeS == nil:
		ev += " · 병합기 기록에 진행 시각 없음"
	case m.OldestAgeS != nil && *m.LastRoundAgeS > *m.OldestAgeS:
		ev += " · 그 뒤 병합기 진행 없음(마지막 진행 " + age(m.LastRoundAgeS) + " 전)"
	default:
		ev += " · 병합기 마지막 진행 " + age(m.LastRoundAgeS) + " 전"
	}
	if m.RecAgeS != nil && *m.RecAgeS >= MergeRecStaleS {
		ev += " · 병합기 기록 " + age(m.RecAgeS) + " 전"
	}
	return Item{Key: "merge-stall:" + m.Project, Kind: "merge-stall", What: "병합 줄이 안 움직임: " + m.Project,
		Evidence: ev + " · 검증 맡김 " + ival(m.Delegated) + "번",
		Cost:     "맡긴 검증 기계가 바쁘거나 맨 앞이 막히면 줄 전체가 기다린다", Next: next, Sure: SureJudge}, true
}
