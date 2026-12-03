package main

// 받기 상태 거르기(2026-12-03 ht-lane-on-respects-pause): `--on <기계>`로 직접 띄울 때도 상황판의 받기 상태(손잡이 pause@<기계> —
// 1 「이번 일까지만」·2 「뺌」)인 기계에는 띄우지 않는다. 대기열(hc-fill machHold)과 같은 손잡이 읽기(knob.Find·Resolve —
// 살아 있는 실행 중 조정 > 설정 파일 > 받는 중)를 knob.Local로 그대로 쓴다. 대기열이 띄우는 것(HC_LANE_FILL=1 — hc-fill이 이미 판정했고
// 같은 기계 감사·병합 검증 줄 포함)·--dry-run(아무것도 안 띄움)·--on 없는 로컬(지휘 기계 자신의 일)은 거르지 않는다. 우회 옵션은 없다 — 상황판에서 푼다

import (
	"os"
	"strconv"
	"time"

	"herdr-tools/internal/knob"
	"herdr-tools/internal/opsstate"
)

// onHeld: --on 기계가 새 레인을 안 받는 상태면 한 줄 알리고 true(부르는 쪽이 아무것도 만들기 전에 종료 2)
func onHeld(fill bool) bool {
	if on == "" || fill || dry {
		return false
	}
	v, err := knob.Local(os.Getenv("HOME"), "pause@"+on, os.Stderr, time.Now())
	if err != nil {
		errf("hc-lane: 알림 — 손잡이 pause@%s 를 읽다 오류(설정 파일·기본 값으로): %v\n", on, err)
	}
	lv, _ := strconv.Atoi(v)
	w := opsstate.AcceptWord(lv)
	if w == opsstate.AcceptOn {
		return false
	}
	errf("hc-lane: %s 은 지금 받기 상태 「%s」다(손잡이 pause@%s %d) — 새 레인을 띄우지 않는다. 다른 기계를 고르거나, 상황판(hc-fill web) 그 기계 카드의 받기를 「받는 중」으로(또는 hc-fill machine %s --resume) 푼 뒤 다시\n", on, w, on, lv, on)
	return true
}
