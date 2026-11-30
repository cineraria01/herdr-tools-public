package main

// 닿지 않는 기계 알림은 상태가 바뀔 때만(2026-11-30 ht-alert-smalls — 로그인 전이라 코어가 안 뜬 기계에 「연결 안 됨」이 한 시간 간격으로
// 되풀이됐다: 알린 기계를 메모리에만 둬 새 판으로 넘겨줄 때·hc machine ls가 한 바퀴 실패할 때 잊었다). 알린 기계는 공용 보냄 기록(sent)에
// 「#unreach<탭><기계>」, 다시 닿으면 「#reach<탭><기계>」 — 마지막 줄이 그 기계의 상태다

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// unreachRound <알린 기계> <이 바퀴 모름>: 바뀐 기계만 알리고(watch — 못 보냈으면 다음 바퀴에 다시) 표식을 남긴 뒤 새 알린 기계
func (e *ev) unreachRound(told, mu []string) []string {
	mark := func(k, m string) {
		if e.wsf != "" && appendLines(e.wsf, k+tab+m) != nil {
			fmt.Fprintf(os.Stderr, "hc-lane %s: 보냄 표시를 쓰지 못했다: %s\n", e.ec, e.wsf)
		}
	}
	if v, err := e.knob("host_only"); err == nil {
		mu = hostOnlyDrop(mu, v)
	}
	down, up, gone := unreachStep(told, mu, e.ems, e.pbad)
	if e.ec == "watch" && len(down)+len(up) > 0 && unreachQuiet(e.repList(""), e.wto) {
		for _, m := range down { // 찍지도 표식을 쓰지도 않는다(표식은 대표 watch의 것 — 대표가 새 판으로 넘어가도 그대로)
			told = append(told, m)
		}
		return slices.DeleteFunc(told, func(v string) bool { return has(up, v) || has(gone, v) })
	}
	for _, m := range append(up, gone...) {
		if has(up, m) && e.ec == "watch" && !e.wsend("hc-lane watch: 다시 닿음 "+m) {
			continue
		}
		told = slices.DeleteFunc(told, func(v string) bool { return v == m })
		mark(reachMark, m)
	}
	for _, m := range down {
		fmt.Fprintf(os.Stderr, "hc-lane %s: 모름 %s (연결되면 그때 본다)\n", e.ec, m)
		if e.ec == "watch" && !e.wsend("hc-lane watch: 연결 안 됨 "+m+" — 다시 닿으면 한 번 더 알린다") {
			continue
		}
		told = append(told, m)
		mark(unreachMark, m)
	}
	return told
}

const unreachMark, reachMark = "#unreach", "#reach"

// hostOnlyDrop <이 바퀴 모름> <손잡이 host_only 값>: 바탕 운영체제만 있는 기계(쉼표 목록, 「-」 없음)는 뺀다 — 「연결 안 됨」을 내지 않는다
// (2026-11-30 사용자 「… 실제 운영체제만 있는곳이라 그냥 안보여도 되고 실제 사용하는곳은 wsl」, ht-auto-handle). 그 안의 워커가 따로 등록돼
// 있어 바탕이 꺼지면 그쪽이 드러난다. 전에 알린 기계는 다음 바퀴에 조용히 잊는다(unreachStep의 gone)
func hostOnlyDrop(mu []string, v string) []string {
	var hs []string
	for _, h := range strings.Split(v, ",") {
		if h = strings.TrimSpace(h); h != "" && h != "-" {
			hs = append(hs, h)
		}
	}
	if len(hs) == 0 {
		return mu
	}
	return slices.DeleteFunc(slices.Clone(mu), func(m string) bool { return has(hs, m) })
}

// unreachQuiet <전역 대표 차례(repList "")> <이 watch의 지휘>: 다른 지휘의 watch는 「연결 안 됨」·「다시 닿음」을 찍지 않는다 — 운영 사건과
// 같은 전역 대표(alert_coord, 없으면 먼저 뜬 지휘) 한 명만(2026-11-30 ht-alert-smalls — 모든 지휘 화면에 떠 다른 저장소의 지휘가 남의 몫
// 기계를 따로 조사했다). 그 기계 레인의 주인 지휘에게는 hc-fill-unreach(docs/hc-fill/unreach.md)가 따로 간다. 대표를 모르면 숨기지 않는다
func unreachQuiet(reps []string, me string) bool {
	return len(reps) > 0 && reps[0] != lastSeg(me)
}

// unreachTold <보냄 기록>: 「연결 안 됨」을 알리고 아직 다시 닿지 않은 기계(기록 순서대로 마지막 표식)
func unreachTold(sent string) []string {
	if sent == "" {
		return nil
	}
	ls, _ := readLines(sent)
	var told []string
	for _, l := range ls {
		k, m, ok := strings.Cut(l, tab)
		switch {
		case !ok || m == "":
		case k == unreachMark && !has(told, m):
			told = append(told, m)
		case k == reachMark:
			told = slices.DeleteFunc(told, func(v string) bool { return v == m })
		}
	}
	return told
}

// unreachStep <알린 기계> <이 바퀴 모름> <이 바퀴 읽을 기계> <기계 목록 못 읽음>: 새로 알릴 기계(안 닿음이 됨)·다시 닿음을 알릴 기계(이
// 바퀴에 실제로 읽었다)·목록에서 빠져 조용히 잊을 기계. 기계 목록을 못 읽은 바퀴는 알린 기계를 그대로 둔다(그 바퀴 모름이 비어 보인다)
func unreachStep(told, mu, ems []string, pbad bool) (down, up, gone []string) {
	for _, m := range mu {
		if !has(told, m) {
			down = append(down, m)
		}
	}
	if pbad {
		return down, nil, nil
	}
	for _, m := range told {
		switch {
		case has(mu, m):
		case has(ems, m):
			up = append(up, m)
		default:
			gone = append(gone, m)
		}
	}
	return down, up, gone
}
