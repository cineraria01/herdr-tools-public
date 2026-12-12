package main

// 닿지 않는 기계 알림은 상태가 바뀔 때만(2026-11-30 ht-alert-smalls — 로그인 전이라 코어가 안 뜬 기계에 「연결 안 됨」이 한 시간 간격으로
// 되풀이됐다: 알린 기계를 메모리에만 둬 새 판으로 넘겨줄 때·hc machine ls가 한 바퀴 실패할 때 잊었다). 알린 기계는 공용 보냄 기록(sent)에
// 「#unreach<탭><기계>」(사건 못 읽음은 「#unread<탭><기계>」), 다시 닿으면 「#reach<탭><기계>」 — 마지막 줄이 그 기계의 상태다

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// unreachRound <알린 기계 → 표식> <이 바퀴 모름>: 바뀐 기계만 알리고(watch — 못 보냈으면 다음 바퀴에 다시) 표식을 남긴 뒤 새 알린 기계.
// 「연결 안 됨」은 hc machine ls가 끊김을 보인 기계(e.unk)만, 연결됐는데 사건 읽기가 실패한 기계(e.rdwhy — 60초 넘김 등)는 「사건 못 읽음
// (까닭)」(2026-12-03 ht-watch-words J-10: 검증으로 CPU가 찬 기계의 읽기 넘김을 「연결 안 됨」이라 해 상황판의 「연결」과 어긋났다).
// 짝 글도 알린 표식대로 「다시 닿음」 / 「사건 다시 읽음」. 같은 기계가 다른 쪽으로 바뀌면 바뀐 쪽을 한 번 더 알린다
func (e *ev) unreachRound(told map[string]string, mu []string) map[string]string {
	mark := func(k, m string) {
		if e.wsf != "" && appendLines(e.wsf, k+tab+m) != nil {
			fmt.Fprintf(os.Stderr, "hc-lane %s: 보냄 표시를 쓰지 못했다: %s\n", e.ec, e.wsf)
		}
	}
	if v, err := e.knob("host_only"); err == nil {
		mu = hostOnlyDrop(mu, v)
	}
	down, up, gone := unreachStep(told, mu, e.rdwhy, e.ems, e.pbad)
	if e.ec == "watch" && len(down)+len(up) > 0 && e.wsf != "" {
		// 알릴 것이 있으면 먼저 공용 표식으로 맞춘다 — 대표가 못 보낸 동안 차례 다음이 넘겨받아 알리고 적었으면, 회복한 대표가 메모리의 told만
		// 보고 같은 글을 다시 보내지 않게(감사 1차 L-2). 보낼 것이 없는 바퀴는 보냄 기록을 다시 읽지 않는다
		told = unreachTold(e.wsf)
		down, up, gone = unreachStep(told, mu, e.rdwhy, e.ems, e.pbad)
	}
	if reps := e.repList(""); e.ec == "watch" && len(down)+len(up) > 0 && unreachQuiet(reps, e.wto) {
		// 조용한 watch는 찍지도 표식을 쓰지도 않고, 알린 기계는 대표가 실제로 적은 공용 표식을 그대로 따른다(ht-audit-fix-1212 L3 — 옛 판은
		// 보내지도 않고 기억해, 대표가 못 보낸 채 이 watch가 대표가 되면 다시 안 알렸다). 대표가 alert_escalate_min(기본 30, 0 끔) 넘게 안 적은
		// 기계는 차례의 다음 한 명이 알린다(판단 필요의 놓침 막기와 같은 규칙)
		told = unreachTold(e.wsf)
		down, up, gone = unreachStep(told, mu, e.rdwhy, e.ems, e.pbad)
		late := e.unreachLate(reps, append(append([]string(nil), down...), up...), told)
		if len(late) == 0 {
			return told
		}
		down = slices.DeleteFunc(down, func(m string) bool { return !has(late, m) })
		up = slices.DeleteFunc(up, func(m string) bool { return !has(late, m) })
		gone = nil
	}
	for _, m := range append(up, gone...) {
		if has(up, m) && e.ec == "watch" && !e.wsend("hc-lane watch: "+reachWord(told[m], m)) {
			continue
		}
		delete(told, m)
		mark(reachMark, m)
	}
	for _, m := range down {
		k := unreachKind(m, e.rdwhy)
		msg := unreachWord(k, m, e.rdwhy[m])
		fmt.Fprintf(os.Stderr, "hc-lane %s: 모름 %s (%s)\n", e.ec, m, msg)
		if e.ec == "watch" && !e.wsend("hc-lane watch: "+msg) {
			continue
		}
		told[m] = k
		mark(k, m)
	}
	return told
}

// unreachLate <전역 대표 차례> <대표가 아직 안 적은 기계(down·up)> <공용 표식>: 이 watch가 차례의 다음(reps[1])이고 대표가 alert_escalate_min
// 넘게 안 적은 기계 — 이 watch가 넘겨받아 알린다. 다음이 아니면 기다린 시각만 지운다(대표가 바뀌면 처음부터)
func (e *ev) unreachLate(reps, pend []string, told map[string]string) []string {
	key := func(m string) string {
		if has(e.ems, m) && told[m] != "" {
			return m + tab + reachMark
		}
		return m + tab + unreachKind(m, e.rdwhy)
	}
	keep := map[string]bool{}
	var late []string
	n := time.Now()
	esc := time.Duration(0)
	if v, err := e.knob("alert_escalate_min"); err == nil && digits(v) {
		esc = time.Duration(atoi(v)) * time.Minute
	}
	next := len(reps) > 1 && reps[1] == lastSeg(e.wto) && esc > 0
	for _, m := range pend {
		k := key(m)
		keep[k] = true
		t0, ok := unreachWait[k]
		if !ok {
			unreachWait[k], t0 = n, n
		}
		if next && n.Sub(t0) >= esc {
			late = append(late, m)
		}
	}
	for k := range unreachWait {
		if !keep[k] {
			delete(unreachWait, k)
		}
	}
	return late
}

// unreachWait: 조용한 watch가 「대표가 아직 안 적은 기계·표식」을 처음 본 때(놓침 막기 — watch 프로세스 동안)
var unreachWait = map[string]time.Time{}

// unreachMark: hc machine ls 끊김을 알림 · unreadMark: 연결은 됐는데 사건을 못 읽음을 알림 · reachMark: 다시 닿음(어느 쪽이든)
const unreachMark, unreadMark, reachMark = "#unreach", "#unread", "#reach"

// unreachWord <표식> <기계> <까닭>: 알릴 때의 글(지휘 화면) — 끊김은 「연결 안 됨」, 읽기 실패는 「사건 못 읽음(까닭)」
func unreachWord(k, m, why string) string {
	if k == unreadMark {
		return "사건 못 읽음 " + m + "(" + why + ") — 다시 읽으면 한 번 더 알린다"
	}
	return "연결 안 됨 " + m + " — 다시 닿으면 한 번 더 알린다"
}

// reachWord <알린 표식> <기계>: 짝 글 — 알린 쪽대로 「다시 닿음」 / 「사건 다시 읽음」
func reachWord(k, m string) string {
	if k == unreadMark {
		return "사건 다시 읽음 " + m
	}
	return "다시 닿음 " + m
}

// unreachKind <기계> <이 바퀴 읽기 실패 까닭>: 그 기계 모름의 표식 — 까닭이 있으면 사건 못 읽음, 없으면(e.unk) 연결 안 됨
func unreachKind(m string, why map[string]string) string {
	if why[m] != "" {
		return unreadMark
	}
	return unreachMark
}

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

// unreachTold <보냄 기록>: 「연결 안 됨」·「사건 못 읽음」을 알리고 아직 다시 닿지 않은 기계 → 그 표식(기록 순서대로 마지막 표식)
func unreachTold(sent string) map[string]string {
	told := map[string]string{}
	if sent == "" {
		return told
	}
	ls, _ := readLines(sent)
	for _, l := range ls {
		k, m, ok := strings.Cut(l, tab)
		switch {
		case !ok || m == "":
		case k == unreachMark || k == unreadMark:
			told[m] = k
		case k == reachMark:
			delete(told, m)
		}
	}
	return told
}

// unreachStep <알린 기계 → 표식> <이 바퀴 모름> <읽기 실패 까닭> <이 바퀴 읽을 기계> <기계 목록 못 읽음>: 새로 알릴 기계(안 닿음이 됐거나
// 쪽이 바뀜)·다시 닿음을 알릴 기계(이 바퀴에 실제로 읽었다)·목록에서 빠져 조용히 잊을 기계(이름 순). 기계 목록을 못 읽은 바퀴는 알린 기계를
// 그대로 둔다(그 바퀴 모름이 비어 보인다)
func unreachStep(told map[string]string, mu []string, why map[string]string, ems []string, pbad bool) (down, up, gone []string) {
	for _, m := range mu {
		if told[m] != unreachKind(m, why) {
			down = append(down, m)
		}
	}
	if pbad {
		return down, nil, nil
	}
	for _, m := range slices.Sorted(maps.Keys(told)) {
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
