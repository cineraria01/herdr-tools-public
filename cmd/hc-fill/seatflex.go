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

	"herdr-tools/internal/busy"
)

// flexStale: 잰 값이 이보다 묵으면(초) 모름 — 더 받지도, 부하 높음으로 막지도 않는다(모름은 여유도 넘침도 아니다)
const flexStale = 600

// flexSt: 한 기계의 이어짐 상태 — 한가함·넘침이 시작된 잰 때(0 = 아님), 마지막으로 본 잰 때, 마지막으로 부하 여유로 띄운 때, 바퀴 끝의 부하 여유 수
type flexSt struct{ idle, hot, at, last, have int64 }

// flexSmp: 판정에 쓰는 마지막 잰 값 — CPU %·코어당 부하(seat_flex_load를 켰을 때만 판정에 씀, 모름 -1)·메모리 남음(바이트, 모름 -1)·
// 잰 때 at(판정에 쓰는 값 가운데 가장 새것 — 이것이 바뀌어야 이어짐을 다시 판정)·old(가장 묵은 것 — 묵음 판정). ok 거짓 = 판정에 쓰는 값 모름
type flexSmp struct {
	cpu, per      float64
	host          float64 // 바탕 PC CPU %(WSL — 모름·없음 -1, sysm.go hostSnip)
	memF, at, old int64
	ok            bool
}

// flexTh: 켠 기계의 바쁨 문턱(busy.Over·busy.Busy) — 넘침 = CPU·바탕 PC CPU ≥ seat_flex_high%(seat_flex_load를 켜면 또는 코어당 ≥ 그 값/100),
// seat_flex_hold분 이어지면 바쁨. 잰 값이 flexStale 넘게 묵으면 모름
func flexTh(now int64) busy.Th {
	return busy.Th{CPU: float64(knobInt("seat_flex_high")), PerHeld: flexLoadPct() / 100, Hold: int64(knobInt("seat_flex_hold")) * 60, Stale: flexStale, Now: now}
}

// flexLoadPct: 손잡이 seat_flex_load(%) — 0이면 부하 평균을 판정에 안 쓴다(기본). 리눅스 부하 평균은 디스크를 기다리는 작업(D 상태)도 세어
// 검증이 도는 WSL이 CPU 15%에 코어당 1.39로 「넘침」이 됐다(2026-12-01) — 사용자 기준은 CPU 사용률이다
func flexLoadPct() float64 { return float64(knobInt("seat_flex_load")) }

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
		for c, p := range map[int]*int64{sfIdle: &st.idle, sfHot: &st.hot, sfAt: &st.at, sfLast: &st.last, sfHave: &st.have} {
			*p, _ = strconv.ParseInt(r.F(c), 10, 64)
		}
		o[r.F(sfMach)] = st
	}
	return o
}

// flexSample: 그 기계의 마지막 잰 값 — 한 장(sheetOf: 이번 바퀴 sysTick·부하 조각이 잰 것, 없으면 load.tsv·host.tsv의 마지막 값)에서
func flexSample(m string, recs map[string]loadRec, now int64) flexSmp {
	loadMu.Lock()
	l := LOADS[m]
	loadMu.Unlock()
	return flexSmpOf(sheetOf(m, l, recs, hostRecs(), now), now)
}

// flexSmpOf: 한 장 → 판정에 쓰는 잰 값. CPU는 sysTick이 sysEvery(2분)마다 잰 순간 값(리눅스 /proc/stat 0.2초, macOS iostat 1초 표본)이다.
// 부하는 seat_flex_load를 켰을 때만 넣는다 — 그때 잰 때는 둘 가운데 새것이라 부하만 새로 읽혀도 다시 판정한다(글에 찍는 값 = 판정에 쓴 값)
func flexSmpOf(s busy.Sheet, now int64) flexSmp {
	o := flexSmp{cpu: s.CPU, per: -1, host: -1, memF: s.MemF, at: s.SysAt, old: s.SysAt}
	if s.Host {
		o.host = s.HostCPU
	}
	o.ok = s.CPU >= 0 && s.SysAt > 0
	if flexLoadPct() > 0 {
		o.ok = o.ok && s.LoadOK && now-s.LoadAt <= flexStale
		if s.LoadOK {
			o.per, o.at, o.old = s.Per(), max(o.at, s.LoadAt), min(o.old, s.LoadAt)
		}
	}
	return o
}

// fresh: 잰 값을 판정에 써도 되나 — 알고, 가장 묵은 값이 flexStale 안
func (s flexSmp) fresh(now int64) bool { return s.ok && now-s.old <= flexStale }

// flexIs: 잰 값 하나가 한가함·넘침인가. 한가함 = CPU < seat_flex_low%(바탕 PC CPU를 알면 그것도), 넘침 = busy.Over(CPU·바탕 PC CPU ≥ seat_flex_high%).
// seat_flex_load를 켜면 한가함에 「그리고 코어당 부하 < low/100」, 넘침에 「또는 코어당 부하 ≥ seat_flex_load/100」.
// why = 넘침 까닭 글 「CPU 93%」·「바탕 PC CPU 95%」·「코어당 1.20」(넘침 아니면 빈 값)
func flexIs(s flexSmp) (idle, hot bool, why string) {
	low, ld := float64(knobInt("seat_flex_low")), flexLoadPct()
	idle = s.cpu < low && s.host < low && (ld <= 0 || s.per < low/100)
	why = busy.Over(s.cpu, s.host, s.per, flexTh(0))
	return idle, why != "", why
}

// flexNote: 바퀴 로그·조정 칸에 찍는 잰 값 「CPU 6%」(seat_flex_load를 켰으면 「CPU 6%·코어당 0.14」) — 판정에 쓴 값만
func flexNote(s flexSmp) string {
	if flexLoadPct() > 0 {
		return fmt.Sprintf("CPU %.0f%%·코어당 %.2f", s.cpu, s.per)
	}
	return fmt.Sprintf("CPU %.0f%%", s.cpu)
}

// flexStep: 잰 값 하나로 이어짐 상태를 민다(같은 잰 때를 또 보면 그대로 — 여러 번 불러도 같다). 판정은 flexIs.
// 앞 잰 값과 flexStale 넘게 떨어졌으면 이어짐을 새로 센다
func flexStep(st flexSt, s flexSmp) flexSt {
	if !s.ok || s.at <= st.at {
		return st
	}
	idle, hot, _ := flexIs(s)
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
	st.idle = run(st.idle, idle)
	st.hot = run(st.hot, hot)
	st.at = s.at
	return st
}

// flexLook: 그 기계의 지금 이어짐 상태(파일 상태를 지금 잰 값으로 민 것)·잰 값·지금
func flexLook(m string) (flexSt, flexSmp, int64) {
	now := flexNow()
	s := flexSample(m, loadRecs(), now)
	return flexStep(flexLoad()[m], s), s, now
}

// flexHot: 켠 기계의 넘침이 seat_flex_hold분 이어졌으면 까닭 「부하 높음 CPU 93%」(seat_flex_load로 넘쳤으면 「부하 높음 코어당 1.20」), 아니면 빈 값.
// 까닭 글은 지금 잰 값의 판정(flexIs) 그대로 — 그 값이 넘침이 아니면 빈 값. 잰 값 모름·묵음은 빈 값
func flexHot(m string) string {
	if !flexOn(m) {
		return ""
	}
	loadMu.Lock()
	l := LOADS[m]
	loadMu.Unlock()
	if lv, why := busyLv(m, l, 0); lv == busy.Hot {
		return "부하 높음 " + why
	}
	return ""
}

// busyFor: 지금 이 기계가 「바쁨」인가(busyLv — 한 장과 busy.Busy 하나). 등급 건너뜀(tierOrder)·모두 바쁨 관문(loadGate)이 쓴다.
// 모름·검증 중은 바쁨이 아니다 — 같은 등급 안에서 뒤로 갈 뿐(tier.go)
func busyFor(m string, l mLoad, thr float64) bool {
	lv, _ := busyLv(m, l, thr)
	return lv == busy.Hot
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
	case !s.fresh(now) || st.idle == 0 || now-st.idle < int64(knobInt("seat_flex_hold"))*60:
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

// flexTag: 켠 기계의 조정 칸 낱말 「자리 7(바닥 5 + 부하 여유 2 · CPU 6%)」 — base는 바닥 상한 글(auto면 근거를 뒤에 붙인다).
// 잰 값이 판정에 쓰기엔 묵었으면 「CPU 모름(잰 값 12분 전)」(seat_flex_load를 켰으면 「CPU·부하 모름(…)」 — 둘 가운데 묵은 쪽의 때), 묵지 않았는데
// 모르면(못 잼·켰는데 부하 없음) 「CPU 모름」·「CPU·부하 모름」
func flexTag(mc Machine, base string) string {
	b, _ := strconv.Atoi(base)
	have := flexHave(mc)
	st, s, now := flexLook(mc.Name)
	if TERMS == nil { // 바퀴 밖(status·상태 한 장 — 터미널 표를 안 읽음)은 바퀴 끝에 적은 수(S-3: 늘 0이었다)
		have = int(st.have)
	}
	cpu := "CPU 모름"
	if flexLoadPct() > 0 {
		cpu = "CPU·부하 모름" // 판정에 둘 다 쓴다 — 어느 쪽이 없어도 모름
	}
	switch {
	case s.fresh(now):
		cpu = flexNote(s)
	case s.old > 0 && now-s.old > flexStale:
		cpu += fmt.Sprintf("(잰 값 %d분 전)", (now-s.old)/60)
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
// 이번 바퀴 부하 여유로 띄웠으면 「부하 여유 +1 <기계>: CPU 6%·메모리 남음 20GB — 레인 6/10」(마지막 더 받은 때 = 지금, seat_flex_load를 켰으면
// CPU 뒤에 「·코어당 0.14」), 부하 높음으로 새 레인을 안 받았으면 「부하 높음 <기계>: CPU 93% · 3분째 — 새 레인 안 받음」 — 숫자는 막은 판정(flexHot)이
// 적은 까닭 글 그대로라 막을 때 본 값과 같다. 끈 기계 줄은 지운다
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
		if k, ok := FLEXOFFER[m]; ok && cnt(NOWL, m) > k {
			st.last = now.Unix()
			fl, _ := strconv.Atoi(mc.LCap)
			say("부하 여유 +1 %s: %s·메모리 남음 %.0fGB — 레인 %d/%d", m, flexNote(s), float64(s.memF)/gib, lanesOn(m), flexCeil(fl))
		}
		if why, ok := strings.CutPrefix(MWHY[m], "부하 높음 "); ok {
			say("부하 높음 %s: %s · %d분째 — 새 레인 안 받음", m, why, (now.Unix()-st.hot)/60)
		}
		b.WriteString(Row(nil).Set(sfMach, m).Set(sfIdle, strconv.FormatInt(st.idle, 10)).Set(sfHot, strconv.FormatInt(st.hot, 10)).
			Set(sfAt, strconv.FormatInt(st.at, 10)).Set(sfLast, strconv.FormatInt(st.last, 10)).Set(sfHave, strconv.Itoa(flexHave(mc))).Line() + "\n")
	}
	if dry {
		return
	}
	if err := writeAtomic(DATA+"/seatflex.tsv", b.String()); err != nil {
		say("경고: 부하 여유 상태를 못 씀 — %v", err)
	}
}
