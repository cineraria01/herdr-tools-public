package opsstate

// 오래 선 것(2026-11-30 ht-wait-age-escalate, docs/ops/advise.md 「오래 선 것」 — 사용자 「지금 처럼 이렇게 오래 된것이 있거나 하면
// 안내해줘야 하는거 아닐까?」 → 「알림 + 겹침 줄이기 (추천)」): 손댈 것이 「처음 생길 때 한 번」뿐이라 운영 에이전트가 한 번 「그대로」로
// 판단하면 그 뒤 몇 시간을 다시 묻지 않았다. 바퀴가 정한 까닭 하나(Wait.Why) 위에 그 까닭이 이어진 나이(Wait.WhyS)를 얹고, 문턱을 넘을
// 때마다 단계를 올린다 — 열쇠 「<종류>@<단계>:<이름>」이라 단계가 바뀔 때만 새 사건이다(새 통로 없음). 문턱은 손잡이(AgeTh, 0 = 그 단계 끔).
// 모든 문턱이 0이면 지금과 같은 출력이다

import "fmt"

// AgeTh: 오래 선 것 단계 문턱(분, 손잡이 age_*). 1단계 = 주인 지휘, 올린 단계(Item.Up) = 주인 + 그 프로젝트 대표·상황판 맨 위
type AgeTh struct {
	Overlap1, Overlap2 int // 겹침·단독만으로 대기(age_overlap1·age_overlap2) — 켜면 idle 대신 이것으로 「풀 수 있는 대기」를 낸다
	Early              int // 먼저 띄움이 겹침·단독에 막힘(까닭 선행, age_early) — 올린 단계만(「준비도 못 하고 있다」)
	Seat               int // 자리 없음(age_seat) — 올린 단계만
	Merge1, Merge2     int // 병합 줄 제출 뒤 착지까지(가장 오래된 제출, age_merge1·age_merge2)
	Blocked2, Blocked3 int // 막힘(지휘 판단 기다림)을 받고도 안 풀림 — 주인에게 다시(age_blocked2), 프로젝트 대표(age_blocked3)
	Done               int // 끝났는데 보고 없음 — 대기열이 깨운 뒤 이만큼 그대로면 주인(age_done). 0이면 지금처럼 바로 주인
	BgLeft             int // 끝난 레인 터미널이 배경 실행으로 떠 있음 — 끝난 뒤 이만큼이면 주인에게 한 번(age_bg_left). 0이면 끔
}

// bgLeftItem <레인> <주소> <문턱>: 끝난 줄(착지·반송 끝·정리됨 — Ended)의 터미널이 살아 있는 배경 실행 때문에 안 닫히고 문턱을 넘음 —
// 주인에게 한 줄(재감사 실물 M-1: 배경 bfs 하나가 12시간 레인 자리를 쥐었는데 알림이 없었다). 닫지는 않는다 — hc-sweep은 배경 실행이
// 남은 터미널을 안 닫고, 그 규칙을 바꾸는 것은 사용자 결정이다
func bgLeftItem(l Lane, addr string, a AgeTh) (Item, bool) {
	if a.BgLeft <= 0 || !l.Open || l.BgCmd == "" || !Ended(l) || ageStage(l.StageAgeS, a.BgLeft) == 0 {
		return Item{}, false
	}
	it := Item{Key: "lane-bg-left:" + l.Name, Kind: "lane-bg-left", What: "끝난 레인 터미널이 " + age(l.StageAgeS) + "째 떠 있음: " + l.Name,
		Evidence: fmt.Sprintf("%s · 배경 실행 %s · 기계 %s", l.Stage, l.BgCmd, or(l.Machine, "-")),
		Cost:     "그 터미널이 레인 자리를 쥔다(hc-sweep은 배경 실행이 남은 터미널을 안 닫는다) — 남은 일이 없으면 닫는다", Sure: SureHuman, Project: l.Project}
	if addr != "" {
		it.Next = []string{"hc read " + addr, "hc kill " + addr}
	}
	return it, true
}

// laneAgeItem: 레인 하나의 나이 항목 — 끝난 줄 터미널이 배경 실행으로 떠 있음(bgLeftItem), 아니면 완료 뒤 멈춤 올린 단계(stallItem).
// 있으면 그 레인의 다른 항목(같은 단계 오래 등)은 내지 않는다
func laneAgeItem(l Lane, addr string, f Facts, a AgeTh) (Item, bool) {
	if it, ok := bgLeftItem(l, addr, a); ok {
		return it, true
	}
	return stallItem(l, addr, f.Stalled, a)
}

// stallItem <레인> <주소> <완료 뒤 멈춤 알림 뒤 초> <문턱>: 완료 뒤 멈춤(1단계는 hc-fill stallTick이 주인에게 바로 — 열쇠
// hf:<레인>:stall:<sha>) 알림을 받고도 그대로 — 막힘 받고도 안 풀림과 같은 문턱: age_blocked2분 2단계 주인에게 다시, age_blocked3분
// 3단계 프로젝트 대표·상황판 맨 위(2026-12-03 ht-stale-done-rows — 주인이 12일 반응하지 않은 완료 줄에 알림이 한 번뿐이었다)
func stallItem(l Lane, addr string, stalled map[string]int, a AgeTh) (Item, bool) {
	s, ok := stalled[l.Name]
	if !ok {
		return Item{}, false
	}
	st := ageStage(&s, 0, a.Blocked2, a.Blocked3)
	if st == 0 {
		return Item{}, false
	}
	it := Item{Kind: "done-stall", What: "완료 뒤 멈춤(감사·착지 없음)이 안 풀림: " + l.Name,
		Evidence: fmt.Sprintf("%s · 첫 알림 뒤 %s · 기계 %s", l.Stage, age(&s), or(l.Machine, "-")),
		Cost:     "감사·착지가 시작되지 않아 그 레인과 그 뒤 선행 사슬이 선다", Sure: SureJudge, Project: l.Project}
	if addr == "" {
		it.Sure, it.Evidence = SureHuman, it.Evidence+" · 터미널 주소 모름"
	} else {
		it.Next = []string{"hc read " + addr}
	}
	return staged(it, l.Name, st, 3, &s), true
}

// QueueAct: 대기열이 스스로 처리하는 항목 — 끝났는데 보고 없음 1단계(hc-fill이 nudge 한 번, 지휘·운영 에이전트에 안 감)
func (i Item) QueueAct() bool { return i.Kind == "lane-done" && i.Stage == 1 }

// AgeKind: 나이를 세는 까닭 종류 — Why에서 선행을 「먼저」(먼저 띄우려다 겹침·단독에 막힘)와 「선행」(선행 판정이 세움)으로 가르고,
// 「줄」(앞선 겹침 대기 줄 뒤)은 「겹침」과 한 종류로 센다(겹침 → 줄 → 겹침으로 넘어갈 때마다 0부터 세어 160분째 선 줄이 40분째로 나왔다 —
// 차례 규칙은 그대로, 나이만. ht-age-alert-route). 기록된 까닭이 없으면 바퀴가 일부러 세운 줄은 「반송」·「주차」(Hold — 자리 대기가 아니다,
// 반송 줄의 진짜 기다림은 병합 줄 merge-wait가 맡는다), 「묶임」(묶인 기계 — pinned 항목이 맡음), 아니면 「자리」(자리·차례)
func (w Wait) AgeKind() string {
	switch why := w.Why(); {
	case why == "선행" && w.Early:
		return "먼저"
	case why == "줄":
		return "겹침"
	case why != "":
		return why
	case w.Hold != "":
		return w.Hold
	case w.Pin != "":
		return "묶임"
	}
	return "자리"
}

// stageKey: 단계 0이면 「<종류>:<이름>」(지금 꼴), 아니면 「<종류>@<단계>:<이름>」 — 이름은 늘 첫 「:」 뒤라 Lane·대상 맞추기가 그대로
func stageKey(kind, name string, st int) string {
	if st == 0 {
		return kind + ":" + name
	}
	return fmt.Sprintf("%s@%d:%s", kind, st, name)
}

// ageStage <나이 초> <단계 문턱 분…>: 넘은 가장 높은 단계(1부터, 0 = 아직·나이 모름). 문턱 0은 그 단계 끔
func ageStage(s *int, ths ...int) int {
	n := 0
	for i, m := range ths {
		if m > 0 && s != nil && *s >= m*60 {
			n = i + 1
		}
	}
	return n
}

// staged <항목> <이름> <단계> <올린 단계> <나이>: 단계 0이면 그대로, 아니면 열쇠에 단계를 붙이고 무엇 끝에 「n단계 · 이 까닭으로 …째」.
// up > 0이고 단계가 up 이상이면 Up(프로젝트 대표에게도·상황판 맨 위)
func staged(it Item, name string, st, up int, s *int) Item {
	if st == 0 {
		return it
	}
	it.Key, it.Stage, it.Up = stageKey(it.Kind, name, st), st, up > 0 && st >= up
	it.What += fmt.Sprintf(" — %d단계", st)
	if s != nil {
		it.What += " · 이 까닭으로 " + age(s) + "째"
	}
	return it
}

// overlapStage: 겹침·단독 대기의 단계와 단계 문턱이 켜졌나(켜졌으면 idle 대신 이 단계로 낸다 — 0단계면 아직 항목 없음)
func overlapStage(w Wait, a AgeTh) (int, bool) {
	if why := w.Why(); why != "겹침" && why != "단독" || a.Overlap1 <= 0 && a.Overlap2 <= 0 {
		return 0, false
	}
	return ageStage(w.WhyS, a.Overlap1, a.Overlap2), true
}

// waitAgeItem: 먼저 띄움이 막힌 채·자리 없이 오래 선 줄(올린 단계 하나뿐). 선행 대기(선행 판정이 세움)는 내지 않는다 — 선행 레인 자체의
// 오래됨 알림이 맡는다(2026-11-30 사용자 결정 「선행·사슬 권고를 없애기」 유지). 상황판에는 나이만(state queue.waits)
func waitAgeItem(w Wait, a AgeTh) (Item, bool) {
	switch w.AgeKind() {
	case "먼저":
		if ageStage(w.WhyS, a.Early) == 0 {
			return Item{}, false
		}
		block, next := "단독", []string(nil)
		if !w.Solo {
			block, next = "겹침 "+w.Front, []string{"hc-fill edit " + w.Lane + " --overlap-ok --why '먼저 띄움 겹침 풀기(hc-fill advise)'"}
		}
		it := Item{Kind: "early-wait", What: "준비도 못 하고 있다: " + w.Lane,
			Evidence: fmt.Sprintf("선행 %v를 기다리며 먼저 띄움도 %s에 막힘 · 넣은 지 %s", w.After, block, age(w.AgeS)),
			Cost:     "선행이 착지한 뒤에야 처음부터 시작한다 — 먼저 띄움으로 당길 시간을 잃는다", Next: next, Sure: SureJudge, Project: w.Project}
		if next == nil {
			it.Sure = SureHuman
		}
		return staged(it, w.Lane, 2, 2, w.WhyS), true
	case "자리":
		if ageStage(w.WhyS, a.Seat) == 0 {
			return Item{}, false
		}
		return staged(Item{Kind: "seat-wait", What: "자리 없어 오래 선 줄: " + w.Lane,
			Evidence: fmt.Sprintf("띄울 수 있는 기계 %v · 넣은 지 %s", w.Can, age(w.AgeS)),
			Cost:     "자리가 날 때까지 안 뜬다 — 기계 상한·멈춤·다른 줄 차례를 본다", Next: []string{"hc-fill machine"}, Sure: SureJudge,
			Project: w.Project}, w.Lane, 2, 2, w.WhyS), true
	}
	return Item{}, false
}

// mergeAgeItem: 병합 줄에 선 가장 오래된 제출이 착지 못 한 채 오래 — 그 레인 주인에게(1단계), 올린 단계는 프로젝트 대표에게도.
// shortcut: 가장 오래된 제출 하나만 본다(병합기 기록에 제출마다 나이가 없다) — 둘째 제출은 첫째가 빠진 뒤에 단계가 선다, 기록에 실리면 제출마다
func mergeAgeItem(m MergeLine, a AgeTh) (Item, bool) {
	st := ageStage(m.OldestAgeS, a.Merge1, a.Merge2)
	if st == 0 || m.OldestLane == "" {
		return Item{}, false
	}
	return staged(Item{Kind: "merge-wait", What: fmt.Sprintf("제출 뒤 착지 못 함: %s(%s 병합 줄)", m.OldestLane, m.Project),
		Evidence: fmt.Sprintf("줄 %s · 병합기 단계 %s %s째", ival(m.Length), or(m.PhaseWhy, or(m.Phase, "모름")), age(m.PhaseAgeS)),
		Cost:     "착지까지 이 레인과 그 뒤 선행 사슬이 선다", Next: []string{"hc-lane logs", "hc-fill status"}, Sure: SureJudge,
		Project: m.Project}, m.OldestLane, st, 2, m.OldestAgeS), true
}

// doneStage <레인> <nudge 뒤 초> <문턱 분>: 끝났는데 보고 없음의 단계 — 0 문턱 끔(지금처럼 바로), 1 이 단계에 아직 안 깨움(대기열이 깨운다),
// −1 깨운 뒤 기다림(항목 없음), 2 깨운 뒤 문턱을 넘어도 그대로(주인 — 깨운 뒤 초도). 단계 나이(StageAgeS)보다 오래된 nudge는 이 단계 앞의 것이다
func doneStage(l Lane, nudged map[string]int, min int) (int, *int) {
	nd, ok := nudged[l.Name]
	switch {
	case min <= 0:
		return 0, nil
	case !ok || l.StageAgeS != nil && nd > *l.StageAgeS:
		return 1, nil
	case nd < min*60:
		return -1, nil
	}
	return 2, &nd
}
