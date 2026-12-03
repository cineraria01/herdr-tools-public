package main

// 기계 등급(2026-11-30 ht-machine-tier, docs/hc-fill/load-steer.md 「등급」 — 사용자 「wsl 자원을 첫번째로 쓰도록 … 워커들 1순위」
// (팬 소리 큰 기계는) 「워커들이 다 일해서 더이상 워커가 없을때 돌리자」, 방식 「등급 방식으로 하자」). Slurm 노드 Weight 꼴: 손잡이 tier@<기계>
// (작을수록 먼저, 없으면 tierDef). 후보 가운데 가장 앞 등급부터, 그 안은 지금 부하 차례(loadOrder). 앞 등급이 자리 참이면 placeCands가
// 이미 뺐으니 다음 등급이 앞이 되고, 앞 등급 기계가 코어당 tier_busy를 넘으면 그 바퀴는 그 기계를 뒤로. 등급이 모두 같으면 지금과 같다

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"herdr-tools/internal/busy"
)

// tierDef: tier@<기계>가 없을 때의 등급 — 손잡이 범위 0~9의 가운데라 앞(0~4)·뒤(6~9) 어느 쪽으로도 둘 수 있다
const tierDef = 5

// machTier: 그 기계의 등급(손잡이 > 설정 파일 > tierDef). 범위 밖 값은 knob이 읽을 때 버린다
func machTier(m string) int {
	if v, ok := knobConf("tier@" + m); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return tierDef
}

// levelOrder: 한 등급의 후보(부하 차례)를 바쁨 단계 차례로 — 한가함, 검증 중, 모름(busyLv — 한 장과 busy.Busy 하나). 바쁨(코어당 tbusy 넘음·
// 켠 기계의 넘침)은 hot으로 따로. 같은 단계 안은 부하 차례 그대로(ht-busy-one-sheet J-1 — 02:13 검증 둘이 도는 mini-m4가 같은 등급의
// 검증 없는 기계보다 먼저 골렸다)
func levelOrder(ms []Machine, ld map[string]mLoad, tbusy float64) (calm, hot []Machine) {
	var by [busy.Hot + 1][]Machine
	for _, m := range ms {
		lv, _ := busyLv(m.Name, ld[m.Name], tbusy)
		by[lv] = append(by[lv], m)
	}
	for _, g := range by[:busy.Hot] {
		calm = append(calm, g...)
	}
	return calm, by[busy.Hot]
}

// tierOrder: 후보(설정 차례)를 등급 차례로 — 등급마다 loadOrder·levelOrder 하고 작은 등급부터 잇는다. 「검증 중」·「모름」은 같은 등급 안에서만
// 뒤로 가고 다음 등급으로 넘기지 않는다(검증 하나로 맨 뒤 등급까지 밀리던 12-01 — tier_busy 300의 까닭). 「바쁨」(코어당 tbusy 넘음)은
// 후보가 두 등급 이상이면 바쁘지 않은 기계 모두의 뒤로(바쁨끼리도 등급 차례). skip은 그렇게 더 뒤 등급에 자리를 내준 기계.
// 한 등급뿐이면 그 등급 차례 그대로 — 바쁨은 맨 뒤(건너뛸 다음 등급이 없다 — 모두 바쁨 관문이 맡는다). tbusy 0이면 부하 안전판 끔
func tierOrder(ms []Machine, ld map[string]mLoad, band, tbusy float64, tierOf func(string) int) (out []Machine, skip []string) {
	by := map[int][]Machine{}
	var ts []int
	for _, m := range ms {
		t := tierOf(m.Name)
		if _, ok := by[t]; !ok {
			ts = append(ts, t)
		}
		by[t] = append(by[t], m)
	}
	if len(ts) <= 1 {
		calm, hot := levelOrder(loadOrder(ms, ld, band), ld, tbusy)
		return append(calm, hot...), nil
	}
	sort.Ints(ts)
	var hot []Machine
	top := -1 // 바쁘지 않은 기계의 가장 뒤 등급
	for _, t := range ts {
		calm, h := levelOrder(loadOrder(by[t], ld, band), ld, tbusy)
		hot = append(hot, h...)
		if len(calm) > 0 {
			out, top = append(out, calm...), t
		}
	}
	for _, m := range hot {
		if tierOf(m.Name) < top {
			skip = append(skip, m.Name)
		}
	}
	return append(out, hot...), skip
}

// tierFront: 후보 가운데 가장 앞(작은) 등급의 기계들(차례 그대로). 굶음 막기(모두 바쁨인데 load_starve 넘게 기다린 줄)가 이 안에서만
// 가장 덜 바쁜 기계를 고른다 — 더 덜 바쁜 뒤 등급으로 건너뛰지 않는다(지휘 t3yx 11-30). 모두 바쁨이면 이 안도 모두 바쁨이라 관문 답이 같다
func tierFront(ms []Machine, tierOf func(string) int) []Machine {
	var o []Machine
	low := 0
	for _, m := range ms {
		switch t := tierOf(m.Name); {
		case len(o) == 0 || t < low:
			o, low = []Machine{m}, t
		case t == low:
			o = append(o, m)
		}
	}
	return o
}

// tierAdjHide: 기본 등급(tierDef)은 평소 조정 칸에 안 적되, 설정 파일의 다른 등급을 덮었거나 기한부(--for)인 실행 중 손잡이는 남긴다
func tierAdjHide(val string, fromKnob bool, until int64, fileVal string) bool {
	if val != strconv.Itoa(tierDef) {
		return false
	}
	return !fromKnob || (until == 0 && (fileVal == "" || fileVal == strconv.Itoa(tierDef)))
}

// tierLightFirst: 가벼운 레인의 후보(등급 차례)에서 가벼운 일만 기계를 앞으로 — 등급이 먼저, 같은 등급·같은 과부하 여부(load_busy 기준 calm/hot)가
// 이어진 덩이 안에서만 lightFirst(지휘 t3yx 11-30 「등급이 먼저, 그 등급 안에서 light_only 규칙 그대로」). load_busy를 넘겨 과부하로
// 뒤로 밀린 light_only 기계가 한가한 같은 등급 기계 앞으로 되돌아오지 않게 한다
func tierLightFirst(cs []Machine, tierOf func(string) int) []Machine {
	lb := float64(knobInt("load_busy")) / 100
	hot := func(m string) bool { return busyFor(m, LOADS[m], lb) }
	var out []Machine
	for i := 0; i < len(cs); {
		j := i + 1
		ti, hi := tierOf(cs[i].Name), hot(cs[i].Name)
		for j < len(cs) && tierOf(cs[j].Name) == ti && hot(cs[j].Name) == hi {
			j++
		}
		out = append(out, lightFirst(cs[i:j])...)
		i = j
	}
	return out
}

// tierSteer: steer의 차례 단계 — 등급 차례(tierOrder)를 세우고 바퀴 로그 한 줄. 등급이 차례를 바꾸지 않으면 지금 그대로
// 「부하 차례 <레인>: b(0.15),a(3.33)」(설정 차례와 다를 때만), 바꾸면 「등급 차례 <레인>: a(1·0.40),b(5·0.15)」와
// 과부하로 건너뛴 앞 등급 기계마다 「앞 등급 과부하」(안 띄운 까닭 — 그 기계를 이 바퀴에 실제로 띄우면 place가 지운다)
func tierSteer(lane string, cs []Machine, band float64) []Machine {
	tb := float64(knobInt("tier_busy")) / 100
	plain := loadOrder(cs, LOADS, band)
	out, skip := tierOrder(cs, LOADS, band, tb, machTier)
	names := func(ms []Machine) string {
		var o []string
		for _, m := range ms {
			o = append(o, m.Name)
		}
		return strings.Join(o, ",")
	}
	per := func(m string) string { // 코어당 부하, 한가함이 아니면 단계(「2.07·검증 중」)
		s := "모름"
		if l := LOADS[m]; l.OK {
			s = fmt.Sprintf("%.2f", l.Per())
		}
		if lv, _ := busyLv(m, LOADS[m], tb); lv != busy.Idle && lv != busy.Unknown {
			s += "·" + lv.String()
		}
		return s
	}
	var d []string
	switch {
	case names(out) != names(plain):
		for _, m := range out {
			d = append(d, fmt.Sprintf("%s(%d·%s)", m.Name, machTier(m.Name), per(m.Name)))
		}
		say("등급 차례 %s: %s", lane, strings.Join(d, ","))
	case names(out) != names(cs):
		for _, m := range out {
			d = append(d, m.Name+"("+per(m.Name)+")")
		}
		say("부하 차례 %s: %s", lane, strings.Join(d, ","))
	}
	for _, m := range skip {
		why := fmt.Sprintf("코어당 %s, tier_busy %.2f 넘음", per(m), tb)
		if h := flexHot(m); h != "" {
			why = h
		}
		say("앞 등급 과부하 %s: %s(%s) — 이 바퀴는 다음 등급 먼저", lane, m, why)
		mwhy(m, "앞 등급 과부하")
	}
	return out
}
