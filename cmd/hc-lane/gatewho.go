// gatewho.go: 한 문(gate.go)의 받는 쪽 고르기와 그 재료(gworld). 받는 쪽은 한 명이다 — 주인(살아 있고 watch가 돎) → 그 저장소의
// 대표 지휘 → 전역 대표(손잡이 alert_coord@<프로젝트>·alert_coord, 없으면 저장소를 맡는다고 적힌 지휘 가운데 먼저 뜬 것 — pickRep).
// 9칸 --to도 주인 후보일 뿐이다. 주인·저장소 칸이 없는 사건(8칸 정리됨·지어낸 멈춤)은 그 터미널의 같은 레인 사건에서 물려받는다.
// 「남의 커서에 있나」로 정하지 않는다
package main

import (
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/tri"
)

// gworld: 한 바퀴 판정 재료 — 어느 지휘의 watch든 같다(커서 없음)
type gworld struct {
	now       time.Time
	hist      []events.Event                   // 이 바퀴 창(문맥 포함)
	knob      func(name string) string         // 손잡이 값(못 읽으면 기본)
	recv      func(addr, run string) tri.State // 그 지휘가 지금 받을 수 있나 — 살아 있음·같은 실행(run이 있으면)·watch가 돎
	reps      func(repo string) []string       // 대표 후보 차례(받을 수 있음·모름만), repo ""는 전역
	here      func(repo string) string         // 그 저장소 폴더에 지금 선, 살아 있으나 받을 수 없는 지휘(소식을 남길 곳), 없으면 ""
	term      func(x events.Event) string      // 사건 터미널이 선 폴더의 저장소(저장소 칸·같은 레인 사건이 없는 사건 — gateheld.go repoOf), 모르면 ""
	laneOwner func(term string) string         // 11칸이 없는 사건의 주인(레인 기록·hc parent), 모르면 -
	repo      map[string]string                // 레인 이름 → 13칸 저장소(laneRepos)
	first     func(key string) time.Time       // 시각 칸이 없는 사건(지어낸 멈춤)을 이 watch가 처음 본 때
	byLane    map[string][]int                 // hist 레인 이름 색인(laneIdx)
}

func (w *gworld) knobv(name string) string {
	if w.knob == nil {
		return ""
	}
	return w.knob(name)
}

// minutes: 분 손잡이(못 읽으면 0)
func (w *gworld) minutes(name string) time.Duration {
	n, _ := strconv.Atoi(w.knobv(name))
	return time.Duration(n) * time.Minute
}

// cand: 주인 후보 — run이 있으면 그 실행(created_ms)일 때만
type cand struct{ addr, run string }

// inherit: 주인·저장소 칸이 없는 사건(11칸 없음)은 같은 터미널·같은 레인의 가장 늦은 앞 사건(11칸 있음)에서 물려받는다
func (w *gworld) inherit(x events.Event) events.Event {
	if x.N >= 11 {
		return x
	}
	var best events.Event
	for _, i := range w.laneIdx()[x.Lane] {
		y := w.hist[i]
		if y.N >= 11 && lastSeg(y.Term) == lastSeg(x.Term) && y.State != "정리됨" && y.Time <= x.Time && y.Time >= best.Time {
			best = y
		}
	}
	if best.N == 0 {
		return x
	}
	x.To, x.Owner, x.Repo, x.N = best.To, best.Owner, best.Repo, best.N
	return x
}

// owners: 주인 후보 차례 — --to(쉼표), 11칸 지휘(@실행), 11칸이 없거나 -면 레인 기록·hc parent. 11칸 *는 주인 없음
func (w *gworld) owners(x events.Event) []cand {
	var cs []cand
	oa, orun := "", ""
	if o := x.Owner; o != "" && o != "-" && o != "*" {
		oa, orun, _ = strings.Cut(o, "@")
		oa = lastSeg(oa)
	}
	if t := x.To; t != "" && t != "-" {
		for _, a := range strings.Split(t, ",") {
			if a = lastSeg(strings.TrimSpace(a)); a != "" {
				c := cand{addr: a}
				if a == oa {
					c.run = orun
				}
				cs = append(cs, c)
			}
		}
	}
	switch {
	case oa != "":
		cs = append(cs, cand{oa, orun})
	case x.Owner != "*" && w.laneOwner != nil:
		if o := w.laneOwner(x.Term); o != "" && o != "-" {
			cs = append(cs, cand{addr: lastSeg(o)})
		}
	}
	return cs
}

// noteRep: 원문 없이 수만 알릴 전역 대표 한 명(v.note) — 차례(g, 받을 수 있음·모름만) 가운데 받을 수 있다고 확인된 첫 사람, 없으면(모두 모름)
// 맨 앞. 맨 앞이 모름(hc get 실패)이고 실제로 watch가 없으면 아무도 알리지 않던 것(감사 atpxmah 낮음 1). 한 번만은 공용 보냄 기록
// (#heldnote·#lost 열쇠)이 지킨다 — 맨 앞이 돌아와 다시 맡아도 같은 사건을 또 알리지 않는다. recv는 바퀴 캐시(e.rcv)라 hc get이 늘지 않는다
func (w *gworld) noteRep(g []string) string {
	for _, a := range g {
		if w.recv != nil && w.recv(a, "") == tri.Yes {
			return lastSeg(a)
		}
	}
	return lastSeg(g[0])
}

// route: v에 받는 쪽 한 명·놓침 막기 다음 사람·한 구절을 채운다. 모름(지휘 확인 못 함)이 맨 앞이면 판단 필요는 모든 지휘에게
func (w *gworld) route(x events.Event, v *gverdict) {
	x = w.inherit(x)
	var list []string
	unk := false
	add := func(a string) {
		if a == "" || has(list, a) {
			return
		}
		list = append(list, a)
	}
	owner := ""
	oc := w.owners(x)
	v.hadOwner = len(oc) > 0
	for _, c := range oc {
		st := tri.No
		if w.recv != nil {
			st = w.recv(c.addr, c.run)
		}
		if st == tri.No {
			continue
		}
		owner, unk = c.addr, st == tri.Unknown
		break
	}
	add(owner)
	v.owner = owner
	r := w.repoOf(x)
	v.repo = r
	if w.reps != nil && (owner == "" || v.br == brNow) { // 주인이 받는 소식에는 대표 차례가 필요 없다(지휘마다 hc get — 바퀴 비용)
		var rl []string
		if r != "" {
			rl = w.reps(r)
			for _, a := range rl {
				add(lastSeg(a))
			}
		}
		// 그 프로젝트 폴더에 지금 선 지휘가 살아 있으나 받을 수 없으면(셸만 남음·watch 없음) 주인 없는 사건은 그 지휘 몫으로 남긴다 — 돌아온
		// 그 지휘의 watch·wait가 받고(다른 지휘 watch가 그 watch를 띄움 — heldWake), 소식이 2시간 넘게 묵으면 전역 대표(또는 돌아온 그 지휘 watch)가
		// 「못 보낸 소식」으로 센다. 판단 필요도 같은 프로젝트 지휘가 먼저다 — 원문은 다른 프로젝트 지휘에게 안 가고 전역 대표에게 바로 수만
		// (ht-audit-fix-1212 감사 1차 현장 사례·감사 2차 A1 레인 판단(리드 결정))
		if owner == "" && len(rl) == 0 && r != "" && w.here != nil {
			if h := w.here(r); h != "" {
				v.to, v.held = lastSeg(h), true
				v.why = strings.TrimPrefix(v.why+" · 그 프로젝트 지휘 "+v.to+" 몫으로 남김(지금 받을 수 없음 — 돌아오면 그 watch가 보냄)", " · ")
				// 전역 대표 한 명이 원문 없이 맡는다: 판단 필요는 처음 보는 바퀴에 수·저장소·레인 이름 한 줄(alert_escalate_min과 무관 — 리드 결정
				// 2026-12-12 감사 2차 A1: 0(끔)이면 아무에게도 안 갔다), 소식은 묵음(2시간) 때 「못 보낸 소식」 셈(감사 2차 B3)
				if g := w.reps(""); len(g) > 0 {
					v.note = w.noteRep(g)
					if v.br == brNow {
						v.noteAt = v.at
						if !v.until.IsZero() {
							v.noteAt = v.until
						}
					}
				}
				return
			}
		}
		// 프로젝트가 확인된 소식은 그 프로젝트 지휘 밖(전역 대표 — 다른 프로젝트 지휘)으로 넘기지 않는다. 판단 필요는 전역 계약 그대로
		// (안 가는 쪽이 위험하다 — ht-audit-fix-1212 B)
		if r == "" || v.br == brNow {
			for _, a := range w.reps("") {
				add(lastSeg(a))
			}
		} else if len(list) == 0 {
			// 받는 쪽이 빈 프로젝트 소식: 전역 대표가 묵음(2시간) 때 내용 없이 「못 보낸 소식」 셈에 넣는다(감사 1차 M-1 — 흔적이 없었다)
			if g := w.reps(""); len(g) > 0 {
				v.note = w.noteRep(g)
			}
		}
	}
	if len(list) == 0 {
		v.why = strings.TrimPrefix(v.why+" · 받을 지휘 없음(events에 남음)", " · ")
		return
	}
	v.to = list[0]
	if owner == "" && w.recv != nil && w.recv(v.to, "") == tri.Unknown {
		unk = true
	}
	switch {
	case unk && v.br == brNow:
		v.all, v.tag = true, " → 모든 지휘(받는 쪽 "+v.to+" 확인 못 함)"
	case owner == "":
		v.tag = " → 대표 지휘 " + v.to
	}
	if v.br == brNow && len(list) > 1 && !v.all {
		v.next = list[1]
		base := v.at
		if !v.until.IsZero() {
			base = v.until
		}
		v.nextAt = base.Add(w.minutes("alert_escalate_min"))
		if w.minutes("alert_escalate_min") <= 0 {
			v.next = ""
		}
	}
}
