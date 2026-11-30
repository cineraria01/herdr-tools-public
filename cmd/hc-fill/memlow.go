package main

// 메모리 낮은 기계에 새 레인·감사를 안 띄움(2026-11-30 ht-auto-handle, docs/hc-fill/load-steer.md 「메모리 낮음」·docs/ops/auto-handle.md) —
// placeCands가 빈 자리 판정 뒤에 부른다. 떠 있는 일은 건드리지 않는다

import (
	"fmt"

	"herdr-tools/internal/opsstate"
)

// memFresh: 메모리 낮음 판정에 쓰는 잰 값의 나이 상한(초) — 그보다 묵으면 모름(낮음으로 치지 않는다). sysTick 간격(sysEvery)의 다섯 배
const memFresh = 5 * sysEvery

// memLowWhy <기계> <바퀴 기록> <지금 초>: 메모리 남은 것이 손잡이 web_mem_warn_pct 아래면 안 띄운 까닭 「메모리 낮음 1.2GB/16GB」, 아니면 빈 값
// (opsstate.MemLow — 화면·attention과 같은 판정). 값은 이번 바퀴 sysTick이 잰 것, 없으면 바퀴 기록의 마지막 잰 값.
// 손잡이 0·못 잼·memFresh 넘게 묵음은 빈 값. 상태를 남기지 않는다 — 값이 문턱 위로 오면 다음 바퀴에 그대로 띄운다
func memLowWhy(m string, recs map[string]loadRec, now int64) string {
	pct := knobInt("web_mem_warn_pct")
	if pct <= 0 {
		return ""
	}
	loadMu.Lock()
	s, fresh := SYSONLY[m]
	loadMu.Unlock()
	if fresh && s.Got {
		s.At = now
	} else {
		s = recs[m].l.Sys
	}
	if !s.Got || s.MemT <= 0 || s.MemF < 0 || now-s.At > memFresh || !opsstate.MemLow(s.MemF, s.MemT, pct) {
		return ""
	}
	g := func(b int64) float64 { return float64(b) / (1 << 30) }
	return fmt.Sprintf("%s %.1fGB/%.0fGB", opsstate.MemLowWord, g(s.MemF), g(s.MemT))
}
