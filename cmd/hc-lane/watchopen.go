// watchopen.go: watch의 쉬는 시간에서 결과를 기다리는 제출·주차를 빼고, 끝날 때 까닭을 남긴다(watch-idle-open, 2026-11-24 —
// 마지막 제출에서 결과까지 60분 넘은 착지가 30%였는데 그사이 watch가 한가로 끝나 알림이 늦거나 다른 지휘에게 갔고, 끝난 까닭은
// --rm 터미널의 표준 오류와 함께 사라졌다)
package main

import (
	"fmt"
	"os"
	"strings"

	"herdr-tools/internal/events"
	"herdr-tools/internal/oplog"
)

// myLaneLive: 이 지휘의 살아 있는 레인이 있나 — parent가 --to면 이 지휘 것. parent가 없는 레인(hc-fill이 띄움)은 레인 기록(laneRecs)의
// 주인으로 가려 다른 지휘가 주인이면 빼고, 주인을 모르면(기록 없음·「-」·「*」) 이 지휘 것으로 친다(ht-audit-fix-1212 L8 — 옛 판은 parent
// 없는 레인 하나가 모든 지휘의 watch를 한가로 못 끝내게 했다)
func (e *ev) myLaneLive() bool {
	var own map[string][]string // 주소 → 레인 기록의 주인들(parent 없는 레인이 처음 나올 때 한 번 읽음)
	me := lastSeg(e.wto)
	for _, t := range e.tls.Terminals {
		if t.State != "live" {
			continue
		}
		if t.Parent == e.wto || strings.HasSuffix(t.Parent, "/"+e.wto) {
			return true
		}
		if t.Parent != "" {
			continue
		}
		if own == nil {
			own = map[string][]string{}
			for _, l := range e.laneRecs() {
				if f := strings.Split(l, tab); len(f) >= 2 {
					own[f[0]] = append(own[f[0]], at(f, 2))
				}
			}
		}
		if len(own[t.Address]) == 0 {
			return true
		}
		for _, o := range own[t.Address] {
			if o == "" || o == "-" || o == "*" || lastSeg(o) == me {
				return true
			}
		}
	}
	return false
}

// fillq: hc-fill 대기열에 아직 안 띄운 요청(wait)이 있으면 참
func fillq() bool {
	d := os.Getenv("HC_FILL_DATA")
	if d == "" {
		d = os.Getenv("HOME") + "/.local/share/hc-fill"
	}
	ls, _ := readLines(d + "/queue.tsv")
	for _, l := range ls {
		if at(strings.Split(l, tab), 5) == "wait" {
			return true
		}
	}
	return false
}

// 대기열이 다른 기계(제어 기계)에서 돌 때(docs/hc-lane/watch.md 「지휘가 다른 기계에 있을 때」): 레인 기록 lanes.tsv와 대기열은 그
// 기계에 있고 watch는 지휘 기계에 있다. watch 바퀴가 기계마다 사건을 읽는 hc exec 한 번(evreadCtx)에서, 대기열(hc-fill queue.tsv)이
// 있는 기계면 안 띄운 요청 수와 레인 기록 끝 lrWin줄도 함께 받는다. 대기열이 없는 기계(워커)의 출력은 evrd와 같다
const fillMark = "#hc-lane fill-queue"

// ponytail: 원격 레인 기록은 끝 lrWin줄만 — 그보다 앞에 기록된 레인이 아직 살아 있으면 지휘 기계 watch가 그 멈춤을 못 본다
const lrWin = 2000

// evrdFill 인자: $1 사건 줄 수(0 통째 — 머리 뒤 그 크기만큼, 「-」 사건 없이 대기열 부분만 — 나눠 읽은 뒤 붙임, evfull.go) $2 레인 기록 줄 수
const evrdFill = evEndSh + `d=${XDG_STATE_HOME:-$HOME/.local/state}/hc-lane; f=$d/events.tsv; if [ "$1" != - ] && [ -f "$f" ]; then ` + evHeadSh +
	`if [ "$1" = 0 ]; then head -c "$s" "$f"; else tail -n "$1" "$f"; fi; fi; ` +
	`q=${HC_FILL_DATA:-$HOME/.local/share/hc-fill}/queue.tsv; [ -f "$q" ] || exit 0; printf '\n%s\n' '` + fillMark + `'; ` +
	`awk -F '\t' '$6=="wait"{n++} END{print n+0}' "$q"; [ -f "$d/lanes.tsv" ] && tail -n "$2" "$d/lanes.tsv"; exit 0`

// fillPart: 원격 m의 evrdFill 출력에서 사건 부분만 돌려주고, 대기열 부분은 e.rwait·e.rlanes에(주소에 / 없으면 m/를 붙여 hc ls 주소와 같게).
// 대기 수가 0이 아니면(읽지 못한 글 포함) 대기 있음 — 모르는 것을 한가로 세지 않는다
func (e *ev) fillPart(m, o string) string {
	evs, rest, ok := strings.Cut(o, "\n"+fillMark+"\n")
	if !ok {
		return o
	}
	n, recs, _ := strings.Cut(rest, "\n")
	e.rwait = e.rwait || strings.TrimSpace(n) != "0"
	for _, l := range strings.Split(strings.TrimRight(recs, "\n"), "\n") {
		f := strings.Split(l, tab)
		if len(f) < 2 || f[0] == "" {
			continue
		}
		if !strings.Contains(f[0], "/") {
			f[0] = m + "/" + f[0]
		}
		e.rlanes = append(e.rlanes, strings.Join(f, tab))
	}
	return evs
}

// laneRecs: 레인 기록 「주소 이름 주인 [종류]」 — 이 기계 lanes.tsv 뒤에 이 바퀴 대기열 기계의 것(rlanes)
func (e *ev) laneRecs() []string {
	ls, _ := readLines(e.ed + "/lanes.tsv")
	return append(ls, e.rlanes...)
}

// watchOpenMax: 결과를 기다리는 제출·주차를 한가로 세지 않는 상한(초) — lane.watch_open_max시간(기본 12, 0이면 늘 셈),
// 시험·손 조정은 HC_LANE_WATCH_OPEN_MAX(초). 쉬는 시간이 찰 때마다 읽으니 돌고 있는 watch에도 바로 먹는다
func watchOpenMax() int64 {
	if s := os.Getenv("HC_LANE_WATCH_OPEN_MAX"); s != "" {
		if !digits(s) {
			die("HC_LANE_WATCH_OPEN_MAX는 0 이상 정수(초): %s", s)
		}
		return atoi(s)
	}
	return cfgInt("lane.watch_open_max", "12", "시간") * 3600
}

// openHold: 이 지휘(--to)가 주인인 레인 가운데 제출·주차 뒤에 결과(착지·막힘·완료·판정)가 아직 없고 그 제출·주차 뒤 omax초가 안 지난
// 것이 있으면 참. 열쇠는 레인 이름만 — 제출은 레인 터미널이, 그 착지·돌려보냄은 병합기 터미널이 쓰고, 주차한 레인은 새 터미널로 다시
// 뜬다(감사 atoza2r-r1pbkl 중간 1). 여러 기계의 줄을 시각 순으로 맞춘 뒤 본다. 넘긴 뒤 중간은 결과가 아니다. 원격 호출 없음 —
// watch는 쉬는 시간이 찼을 때만 부르니 바퀴마다 드는 값은 없다. ls는 정렬한다(부르는 쪽이 사본을 준다).
// ponytail: 사건 창(기계마다 끝 evWin+evCtx줄) 밖으로 밀려난 제출은 못 본다 — 그만큼 쌓이면 한가로 세고, hc-fill 바퀴가 다시 띄운다
func (e *ev) openHold(ls []string, now int64) bool {
	omax := watchOpenMax()
	sortByTime(ls)
	open := map[string]string{}
	for _, l := range ls {
		x := events.Cols(l)
		if x.N < 7 {
			continue
		}
		switch x.State {
		case "제출", "주차":
			open[x.Lane] = l
		case "착지", "막힘", "완료", "판정":
			delete(open, x.Lane)
		}
	}
	me := lastSeg(e.wto)
	for _, l := range open {
		if t, ok := stT(events.Cols(l).Time); ok && now-t < omax && e.evowner(l) == me {
			return true
		}
	}
	return false
}

// wend: watch가 끝나는 까닭을 표준 오류·watch.log·운영 기록에 한 줄. 기록은 곁에 더할 뿐 — 못 써도 끝내기는 그대로
func (e *ev) wend(why, msg string) {
	l := e.wlog(fmt.Sprintf("끝냄(%s) %s", why, msg))
	oplog.Log("hc-lane", "watch", oplog.Warn, -1, l)
}

// wlog: 시각을 붙여 표준 오류와 watch.log에 한 줄(그 줄을 돌려준다)
func (e *ev) wlog(msg string) string {
	l := fmt.Sprintf("%s hc-lane watch: %s", utcNow(), msg)
	fmt.Fprintln(os.Stderr, l)
	_ = appendLines(e.ed+"/watch.log", l)
	return l
}
