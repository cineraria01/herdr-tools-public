package main

// 기계 자리 상한 자동 계산(2026-11-30 ht-seats-auto, docs/hc-fill/config.md 「machine … auto」 — 사용자 「하드코딩이 아닌 cpu 상태를 보면서 자동 전환」
// → 「상한 자동 계산 + 검증은 부하 보고 시작 (추천)」). 레인은 검증 때만 코어를 다 써서, 레인 수는 지금 부하가 아니라 코어·메모리로 정하고
// 검증 시작은 hc-lane verify-gate가 그 기계 부하로 거른다

import (
	"fmt"
	"strconv"

	"herdr-tools/internal/knob"
)

const gib = 1 << 30

// seatsAuto: 코어 수·메모리 전체(바이트, 0 이하 = 모름)로 레인 수 —
// min(코어 ÷ seat_cores, (메모리 − seat_mem_reserve_gb) ÷ seat_mem_gb, seat_max − 1) 내림, 최소 1. 하나라도 모르면 1(가장 보수적 — 잰 뒤 다음 바퀴에 맞춘다)
func seatsAuto(cores int, mem int64) (int, string) {
	if cores <= 0 || mem <= 0 {
		return 1, "자동: 코어·메모리 모름"
	}
	n := min(cores/seatKnob("seat_cores"), int((mem-int64(seatKnob("seat_mem_reserve_gb"))*gib)/(int64(seatKnob("seat_mem_gb"))*gib)), seatKnob("seat_max")-1)
	return max(n, 1), fmt.Sprintf("자동: 코어 %d·메모리 %.0fGB", cores, float64(mem)/gib)
}

// seatKnob: 손잡이 값 — 설정 줄(hc-fill.tsv)은 등록 표 범위를 안 거치니 여기서 다시 본다(0으로 나누기 막기). 못 읽거나 범위 밖이면 표 기본
func seatKnob(k string) int {
	d, _ := knob.Find(k)
	if v, err := strconv.ParseInt(conf(k), 10, 64); err == nil && v >= d.Min && v <= d.Max {
		return int(v)
	}
	v, _ := strconv.Atoi(d.Default)
	return v
}

// seatsAutoTag: auto 기계의 조정 칸 낱말 「자리 n(자동: 코어 c·메모리 mGB)」(machAdjTags 맨 앞 — 숫자 줄이면 없음). 부하 여유를 켠 기계(숫자 줄도)는
// 「자리 7(바닥 5 + 부하 여유 2 · CPU 6%)」(auto면 끝에 「· 자동: …」 — seatflex.go flexTag)
func seatsAutoTag(m string) (o, tags []string) {
	for _, mc := range machines() {
		if mc.Name != m || mc.Auto == "" && !flexOn(m) {
			continue
		}
		c := mc.Cap
		if _, ok := knobConf("seats@" + m); ok && mc.Auto != "" { // 손잡이가 덮었으면 계산 값을 보인다(덮은 값은 뒤 「자리 n(손잡이 …)」)
			n, _ := strconv.Atoi(mc.LCap)
			c = strconv.Itoa(n + 1)
		}
		t := "자리 " + c + "(" + mc.Auto + ")"
		if flexOn(m) {
			t = flexTag(mc, c)
		}
		return []string{t}, []string{t}
	}
	return nil, nil
}
