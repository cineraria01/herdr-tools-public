package main

// 부하 여유 — 부하 기준 입장 제어(2026-12-01 ht-seat-flex, docs/hc-fill/config.md 「부하 여유」 — 사용자 「wsl 의 경우 부하가 적은데도 자리 5개로
// 고정이라 … 자리수가 5개라도 시피유가 낮다면 … 더 추가로 … 90% 이상이면 갯수를 뺀다던지」 → 「WSL 두 대부터 (추천)」). make -j N -l 부하·GNU parallel
// --load 꼴: 켠 기계(seat_flex@<기계>)는 자리 계산 값(레인상한 = 바닥)이 찬 순간 한가함이 이어지면 천장까지 하나씩 더 받고(입장 때 판정 — machRoom),
// 넘침이 이어지면 바닥 아래여도 새 보통 레인을 안 받는다(busyFor — 등급 건너뜀·모두 바쁨 관문이 같이 쓰는 판정 하나). 도는 레인·감사는 건드리지 않는다.
// 수치는 바퀴가 이미 잰 것(이번 바퀴 SYSONLY·LOADS, 없으면 load.tsv)만 — 새로 재지 않는다. 이어짐 상태는 <DATA>/seatflex.tsv(바퀴 끝 flexEnd가 쓴다)

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// flexStale: 잰 값이 이보다 묵으면(초) 모름 — 더 받지도, 부하 높음으로 막지도 않는다(모름은 여유도 넘침도 아니다)
const flexStale = 600

// flexPerHot: 코어당 부하가 이 이상이면 넘침
const flexPerHot = 1.0

// flexSt: 한 기계의 이어짐 상태 — 한가함·넘침이 시작된 잰 때(0 = 아님), 마지막으로 본 잰 때, 마지막으로 부하 여유로 띄운 때
type flexSt struct{ idle, hot, at, last int64 }

// flexSmp: 판정에 쓰는 마지막 잰 값 — CPU %·코어당 부하·메모리 남음(바이트, 모름 -1)·잰 때(CPU 표본의 때). ok 거짓 = CPU나 코어당 부하 모름
type flexSmp struct {
	cpu, per float64
	memF, at int64
	ok       bool
}

// flexNow: 지금 초 — 시험이 가짜 시계를 끼운다
var flexNow = nowUnix

// FLEXOFFER: 이번 바퀴에 machRoom이 부하 여유 자리를 내준 기계 → 그때 그 기계에 이번 바퀴 띄운 레인 수(NOWL). 그 뒤 레인이 더 뜨면 그것이
// 부하 여유로 뜬 것 — 같은 바퀴의 둘째 더 받기를 막고(식힘), 바퀴 끝 flexEnd가 마지막 더 받은 때로 적는다
var FLEXOFFER map[string]int

// flexOn: 그 기계에 부하 여유를 켰나(손잡이 seat_flex@<기계> 1)
func flexOn(m string) bool {
	v, ok := knobConf("seat_flex@" + m)
	return ok && v == "1"
}

// flexLoad: seatflex.tsv(칸은 cols.go의 sf… — 쓰기 flexEnd와 같은 이름)를 기계 → 이어짐 상태로
func flexLoad() map[string]flexSt {
	o := map[string]flexSt{}
	for _, r := range readRows(DATA + "/seatflex.tsv") {
		var st flexSt
		for c, p := range map[int]*int64{sfIdle: &st.idle, sfHot: &st.hot, sfAt: &st.at, sfLast: &st.last} {
			*p, _ = strconv.ParseInt(r.F(c), 10, 64)
		}
		o[r.F(sfMach)] = st
	}
	return o
}

// flexSample: 그 기계의 마지막 잰 값 — 이번 바퀴 sysTick·부하 조각이 잰 것(잰 때 = 지금), 없으면 load.tsv의 마지막 값
func flexSample(m string, recs map[string]loadRec, now int64) flexSmp {
	loadMu.Lock()
	s, sok := SYSONLY[m]
	l, lok := LOADS[m]
	loadMu.Unlock()
	if sok && s.Got {
		s.At = now
	} else {
		s = recs[m].l.Sys
	}
	if lok && l.OK {
		l.At = now
	} else {
		l = recs[m].l
	}
	o := flexSmp{cpu: s.CPU, per: l.Per(), memF: -1, at: s.At}
	if s.Got && s.MemF >= 0 {
		o.memF = s.MemF
	}
	o.ok = s.Got && s.CPU >= 0 && s.At > 0 && l.OK && now-l.At <= flexStale
	return o
}

// flexStep: 잰 값 하나로 이어짐 상태를 민다(같은 잰 때를 또 보면 그대로 — 여러 번 불러도 같다). 한가함 = CPU < low% 그리고 코어당 < low/100,
// 넘침 = CPU ≥ high% 또는 코어당 ≥ 1.0. 앞 잰 값과 flexStale 넘게 떨어졌으면 이어짐을 새로 센다
func flexStep(st flexSt, s flexSmp) flexSt {
	if !s.ok || s.at <= st.at {
		return st
	}
	low, high := float64(knobInt("seat_flex_low")), float64(knobInt("seat_flex_high"))
	gap := st.at == 0 || s.at-st.at > flexStale
	run := func(since int64, on bool) int64 {
		switch {
		case !on:
			return 0
		case gap || since == 0:
			return s.at
		}
		return since
	}
	st.idle = run(st.idle, s.cpu < low && s.per < low/100)
	st.hot = run(st.hot, s.cpu >= high || s.per >= flexPerHot)
	st.at = s.at
	return st
}

// flexLook: 그 기계의 지금 이어짐 상태(파일 상태를 지금 잰 값으로 민 것)·잰 값·지금
func flexLook(m string) (flexSt, flexSmp, int64) {
	now := flexNow()
	s := flexSample(m, loadRecs(), now)
	return flexStep(flexLoad()[m], s), s, now
}

// flexHot: 켠 기계의 넘침이 seat_flex_hold분 이어졌으면 까닭 「부하 높음 CPU 93%」(코어당 부하로 넘쳤으면 「부하 높음 코어당 1.20」), 아니면 빈 값.
// 잰 값 모름·묵음은 빈 값
func flexHot(m string) string {
	if !flexOn(m) {
		return ""
	}
	st, s, now := flexLook(m)
	if !s.ok || now-s.at > flexStale || st.hot == 0 || now-st.hot < int64(knobInt("seat_flex_hold"))*60 {
		return ""
	}
	if s.cpu >= float64(knobInt("seat_flex_high")) {
		return fmt.Sprintf("부하 높음 CPU %.0f%%", s.cpu)
	}
	return fmt.Sprintf("부하 높음 코어당 %.2f", s.per)
}

// busyFor: 지금 이 기계에 새 레인을 더 받으면 안 되나 — 등급 건너뜀(tierOrder)과 모두 바쁨 관문(loadGate)이 같이 쓰는 판정 하나.
// 켠 기계는 부하 여유의 넘침(flexHot), 안 켠 기계는 코어당 부하 > thr(thr 0이면 끔 — 모름은 바쁨이 아니다)
func busyFor(m string, l mLoad, thr float64) bool {
	if flexOn(m) {
		return flexHot(m) != ""
	}
	return thr > 0 && l.OK && l.Per() > thr
}

// gateWhy: 모두 바쁨 관문(steer — 관문 전 후보 out, 지난 후보 g, 관문 글 why) 뒤 안 띄운 까닭 — 켠 기계의 넘침으로 빠진 기계는 「부하 높음 CPU 93%」,
// 그 밖은 모두 바쁨으로 아무 데도 안 띄울 때 「모두 바쁨」
func gateWhy(out, g []Machine, why string) {
	in := map[string]bool{}
	for _, m := range g {
		in[m.Name] = true
	}
	for _, m := range out {
		switch h := flexHot(m.Name); {
		case h != "" && !in[m.Name]:
			mwhy(m.Name, h)
		case len(g) == 0 && why != "":
			mwhy(m.Name, "모두 바쁨")
		}
	}
}

// flexHave: 켠 기계(레인상한이 숫자인 줄)가 바닥(레인상한) 넘게 더 받아 살아 있는 쓰기 레인 수 — machRoom이 그만큼 상한·레인상한을 늘려
// 그 레인들의 감사 여유(상한 = 레인 수 + 1)를 지킨다. 끈 기계·레인상한 「-」는 0
func flexHave(mc Machine) int {
	fl, err := strconv.Atoi(mc.LCap)
	if err != nil || !flexOn(mc.Name) {
		return 0
	}
	return max(0, lanesOn(mc.Name)-fl)
}

// flexCeil: 천장(살아 있는 쓰기 레인 수 상한) = 바닥(레인상한) × seat_flex_ceil%
func flexCeil(fl int) int { return fl * knobInt("seat_flex_ceil") / 100 }

// flexAdmit: 바닥이 찬 순간 하나를 더 받아도 되나 — 켠 기계·레인상한이 숫자·레인 수 < 천장·식힘(seat_flex_cool) 지남(이번 바퀴에 더 받았으면 아님)·
// 잰 값이 flexStale 안·한가함이 seat_flex_hold분 이어짐·메모리 남음 ≥ seat_mem_gb + seat_mem_reserve_gb
func flexAdmit(mc Machine) bool {
	m := mc.Name
	fl, err := strconv.Atoi(mc.LCap)
	if err != nil || !flexOn(m) || lanesOn(m) >= flexCeil(fl) {
		return false
	}
	if k, ok := FLEXOFFER[m]; ok && cnt(NOWL, m) > k {
		return false
	}
	st, s, now := flexLook(m)
	switch {
	case st.last > 0 && now-st.last < int64(knobInt("seat_flex_cool"))*60:
		return false
	case !s.ok || now-s.at > flexStale || st.idle == 0 || now-st.idle < int64(knobInt("seat_flex_hold"))*60:
		return false
	}
	return s.memF >= int64(seatKnob("seat_mem_gb")+seatKnob("seat_mem_reserve_gb"))*gib
}

// flexOffer: machRoom이 부하 여유 자리를 내줬다 — 그때의 이번 바퀴 띄운 수(처음 내준 때 것만)
func flexOffer(m string) {
	if FLEXOFFER == nil {
		FLEXOFFER = map[string]int{}
	}
	if _, ok := FLEXOFFER[m]; !ok {
		FLEXOFFER[m] = cnt(NOWL, m)
	}
}

// flexTag: 켠 기계의 조정 칸 낱말 「자리 7(바닥 5 + 부하 여유 2 · CPU 6%)」 — base는 바닥 상한 글(auto면 근거를 뒤에 붙인다)
func flexTag(mc Machine, base string) string {
	b, _ := strconv.Atoi(base)
	have := flexHave(mc)
	_, s, now := flexLook(mc.Name)
	cpu := "CPU 모름"
	if s.ok && now-s.at <= flexStale {
		cpu = fmt.Sprintf("CPU %.0f%%", s.cpu)
	}
	if h := flexHot(mc.Name); h != "" {
		cpu = h
	}
	t := fmt.Sprintf("자리 %d(바닥 %s + 부하 여유 %d · %s", b+have, base, have, cpu)
	if mc.Auto != "" {
		t += " · " + mc.Auto
	}
	return t + ")"
}

// flexEnd: 바퀴 끝(loadEnd) — 켠 기계마다 이어짐 상태를 이번 잰 값으로 밀어 seatflex.tsv에 쓰고, 판정마다 바퀴 로그 한 줄:
// 이번 바퀴 부하 여유로 띄웠으면 「부하 여유 +1 <기계>: CPU 6%·코어당 0.14·메모리 남음 20GB — 레인 6/10」(마지막 더 받은 때 = 지금),
// 부하 높음으로 새 레인을 안 받았으면 「부하 높음 <기계>: CPU 93%·코어당 0.40 · 3분째 — 새 레인 안 받음」. 끈 기계 줄은 지운다
func flexEnd(now time.Time) {
	defer func() { FLEXOFFER = nil }()
	old, recs := flexLoad(), loadRecs()
	var b strings.Builder
	for _, mc := range machines() {
		m := mc.Name
		if !flexOn(m) {
			continue
		}
		s := flexSample(m, recs, now.Unix())
		st := flexStep(old[m], s)
		note := fmt.Sprintf("CPU %.0f%%·코어당 %.2f", s.cpu, s.per)
		if k, ok := FLEXOFFER[m]; ok && cnt(NOWL, m) > k {
			st.last = now.Unix()
			fl, _ := strconv.Atoi(mc.LCap)
			say("부하 여유 +1 %s: %s·메모리 남음 %.0fGB — 레인 %d/%d", m, note, float64(s.memF)/gib, lanesOn(m), flexCeil(fl))
		}
		if strings.HasPrefix(MWHY[m], "부하 높음") {
			say("부하 높음 %s: %s · %d분째 — 새 레인 안 받음", m, note, (now.Unix()-st.hot)/60)
		}
		b.WriteString(Row(nil).Set(sfMach, m).Set(sfIdle, strconv.FormatInt(st.idle, 10)).Set(sfHot, strconv.FormatInt(st.hot, 10)).
			Set(sfAt, strconv.FormatInt(st.at, 10)).Set(sfLast, strconv.FormatInt(st.last, 10)).Line() + "\n")
	}
	if dry {
		return
	}
	if err := writeAtomic(DATA+"/seatflex.tsv", b.String()); err != nil {
		say("경고: 부하 여유 상태를 못 씀 — %v", err)
	}
}
