// stats_render.go: hc-lane stats 표 그리기 — stCollect(stats.go)의 재료로 기존 절(착지·병합기 검증 실행·레인 자리, 글자 그대로)과
// 건강 절·프로젝트별·날짜별(stats_health.go). 착지 절은 착지 목록 하나로 그리니 프로젝트마다 같은 함수를 다시 부른다(ht-stats-health)
package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/mergerstate"
)

// stOpt: --by project · --daily n(loc = 날짜 경계 시간대 — 그 기계)
type stOpt struct {
	byProj bool
	daily  int
	loc    *time.Location
}

// statsReport: 사건 줄·일지 줄 → 표(옵션 없이). since가 비면 처음부터, until 미만
func statsReport(evl, jrl []string, since, until string) string {
	return statsReportOpt(evl, jrl, since, until, stOpt{})
}

func statsReportOpt(evl, jrl []string, since, until string, o stOpt) string {
	r := stCollect(evl, jrl, since, until)
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	p("%s", statsDef)
	b.WriteString(statsDefHealth)
	p("기간: %s ~ %s", orDefault(since, "(처음)"), until)
	p("== 착지")
	m := r.landStats(r.lands)
	r.landLines(p, r.lands, m, nil)
	r.mergerLines(p)
	tool, lane := r.blocks()
	p("== 레인 자리")
	p("막힘 %d", tool+lane)
	r.seatLines(p)
	r.healthLines(p, m, tool, lane)
	if o.byProj {
		r.projLines(p)
	}
	if o.daily > 0 {
		stDailyLines(p, evl, jrl, until, o.daily, o.loc)
	}
	return b.String()
}

// stOrder: 작업을 모르는 까닭의 차례
var stOrder = []string{"제출 사건 없음", "작업 ID 없음", "완료 없음"}

// stLM: 착지 목록 하나의 이어 붙인 값
type stLM struct {
	subL, doneL, audL []int64
	du, au            map[string]int
	noAud, noSubT     int
	rw                [3]int         // 착지 구간의 완료 SHA 하나 · 둘 · 셋 이상
	rwBounce          int            // 착지 구간에 병합기 돌려보냄을 겪은 작업
	rwRequeue         int            // 착지 구간에 다시 낸 반송(requeue — 같은 제출 ID 착지)을 겪은 작업
	rwUnk             map[string]int // 작업·완료를 모름
	mach              map[string]int // 작업이 돈 기계 → 착지 수(모르면 「모름」)
}

// landStats: 착지마다 작업을 이어 제출 → 착지·완료 → 착지·감사 통과 → 착지와 다시 손댄 수·기계를 센다
func (r *stRes) landStats(lands []stLand) stLM {
	m := stLM{du: map[string]int{}, au: map[string]int{}, rwUnk: map[string]int{}, mach: map[string]int{}}
	last := map[string]int64{} // 작업 → 직전 착지 시각
	for _, ld := range lands {
		if ld.merger && ld.subAt >= 0 {
			m.subL = append(m.subL, ld.at-ld.subAt)
		} else if ld.merger {
			m.noSubT++
		}
		mc := r.mach[ld.run]
		if ld.why != "" || mc == "" {
			mc = "모름"
		}
		m.mach[mc]++
		if ld.why != "" {
			m.du[ld.why]++
			m.au[ld.why]++
			m.rwUnk[ld.why]++
			continue
		}
		var first *stEv
		audited := map[string]bool{ld.sub: ld.sub != ""}
		// 다시 손댄 구간 시작 = 이 작업의 직전 착지(기간 밖 착지도 — 감사 atp8obp-g6igo9 낮음). 완료 → 착지 쪽 last는 기존 값 그대로
		rs := last[ld.run]
		for _, t := range r.landAt[ld.run] {
			if t < ld.at && t > rs {
				rs = t
			}
		}
		shas := map[string]bool{} // 다시 손댐 = 구간의 서로 다른 완료 SHA(같은 SHA 다시 보고는 한 번, 「-」은 보고마다)
		nsha := 0
		for i, x := range r.dones[ld.run] {
			xt, _ := stT(x.t)
			if xt > ld.at {
				break
			}
			if xt > last[ld.run] {
				if first == nil {
					first = &r.dones[ld.run][i]
				}
				if !ld.merger {
					audited[x.sha] = true
				}
			}
			if xt > rs && (x.sha == "-" || !shas[x.sha]) {
				shas[x.sha] = true
				nsha++
			}
		}
		for _, bt := range r.bounce[ld.run] {
			if bt > rs && bt <= ld.at {
				m.rwBounce++
				break
			}
		}
		for _, bt := range r.requeued[ld.run] {
			if bt > rs && bt <= ld.at {
				m.rwRequeue++
				break
			}
		}
		if nsha == 0 {
			m.rwUnk["완료 없음"]++
		} else {
			m.rw[min(nsha, 3)-1]++
		}
		lo := last[ld.run]
		if first == nil {
			m.du["완료 없음"]++
		} else {
			lo, _ = stT(first.t)
			m.doneL = append(m.doneL, ld.at-lo)
		}
		// 승인 = 이 작업 구간(첫 완료 — 없으면 직전 착지 — 뒤, 착지 전)의 마지막 통과 판정(높음 0·중간 0). 같은 SHA의 옛 작업 판정은 잇지 않는다
		at := int64(-1)
		for _, x := range r.evs {
			xt, _ := stT(x.t)
			if xt > ld.at {
				break
			}
			if x.st == "판정" && audited[x.sha] && x.sha != "-" && strings.Contains(x.msg, "높음 0·중간 0") && xt >= lo {
				at = xt
			}
		}
		if at < 0 {
			m.noAud++
		} else {
			m.audL = append(m.audL, ld.at-at)
		}
		last[ld.run] = ld.at
	}
	return m
}

// stGroupsN: 착지 수 = 착지 묶음(기본 브랜치가 한 번 옮겨 감) 수
func stGroupsN(lands []stLand) int {
	g := map[string]bool{}
	for _, ld := range lands {
		g[ld.group] = true
	}
	return len(g)
}

// landLines: 착지 절 다섯 줄. keep이 있으면(프로젝트별) 시간당 완료는 그 작업만, 「이미 들어 있음」(작업을 모르는 일지 줄)은 뺀다
func (r *stRes) landLines(p func(string, ...any), lands []stLand, m stLM, keep func(run string) bool) {
	groups, nm, nd := map[string]int{}, 0, 0
	var gorder []string
	var lt []int64 // 묶음마다 첫 착지 시각
	for _, ld := range lands {
		if _, ok := groups[ld.group]; !ok {
			gorder = append(gorder, ld.group)
			lt = append(lt, ld.at)
			if ld.merger {
				nm++
			} else {
				nd++
			}
		}
		groups[ld.group]++
	}
	bs := []int64{}
	for _, g := range gorder {
		bs = append(bs, int64(groups[g]))
	}
	sort.Slice(bs, func(i, j int) bool { return bs[i] < bs[j] })
	bat := ""
	if len(bs) > 0 {
		bat = fmt.Sprintf(" · 묶음 크기 중앙 %d · 최대 %d", bs[(len(bs)+1)/2-1], bs[len(bs)-1])
	}
	if r.already > 0 && keep == nil {
		bat += fmt.Sprintf(" · 이미 들어 있음 %d", r.already)
	}
	p("착지 %d건 (병합기 %d · 레인 직접 %d)%s", nm+nd, nm, nd, bat)
	p("제출 → 착지: %s%s", stDur(m.subL), stUnk([]string{"제출 시각 없음"}, map[string]int{"제출 시각 없음": m.noSubT}))
	p("완료 → 착지: %s%s", stDur(m.doneL), stUnk(stOrder, m.du))
	p("감사 통과 → 착지: %s · 판정 없음 %d%s", stDur(m.audL), m.noAud, stUnk(stOrder, m.au))
	var dt []int64
	for _, x := range r.evs {
		if x.st == "완료" && r.in(x.t) && (keep == nil || keep(x.run)) {
			t, _ := stT(x.t)
			dt = append(dt, t)
		}
	}
	p("시간당 피크: 착지 %s · 완료 %s", stPeak(lt), stPeak(dt))
}

// stPeak: 가장 많은 UTC 시(같으면 이른 시)
func stPeak(ts []int64) string {
	c, best, bh := map[string]int{}, 0, ""
	for _, t := range ts {
		h := utcAt(t)[:13]
		c[h]++
		if c[h] > best || (c[h] == best && h < bh) {
			best, bh = c[h], h
		}
	}
	if best == 0 {
		return "0건"
	}
	return fmt.Sprintf("%d건(%s)", best, bh)
}

// blocks: 기간의 막힘 — 도구(한 문이 운영으로 보는 사건) · 레인
func (r *stRes) blocks() (tool, lane int) {
	for _, x := range r.evs {
		if x.st != "막힘" || !r.in(x.t) {
			continue
		}
		if x.ops {
			tool++
		} else {
			lane++
		}
	}
	return tool, lane
}

func (r *stRes) mergerLines(p func(string, ...any)) {
	p("== 병합기 검증 실행 (착지 한 번 부름 = 무거운 검증 한 번)")
	nl, tot := 0, int64(0)
	var rl []int64
	for _, x := range r.runs {
		if x.landed {
			nl++
		}
		rl = append(rl, x.t1-x.t0)
		tot += x.t1 - x.t0
	}
	per := "-"
	if nl > 0 {
		per = fmt.Sprintf("%.2f", float64(len(r.runs))/float64(nl))
	}
	p("실행 %d · 착지로 끝남 %d · 돌려보냄 %d · 착지 건당 실행 %s%s", len(r.runs), nl, len(r.runs)-nl, per, stUnk([]string{"시작·끝 시각 없음"}, map[string]int{"시작·끝 시각 없음": r.runUnk}))
	p("실행 시간: %s · 합 %.1f시간(돌려보낸 것 포함)", stDur(rl), float64(tot)/3600)
	wl := []string{}
	for _, w := range r.whyOrder {
		wl = append(wl, fmt.Sprintf("%s %d", w, r.whys[w]))
	}
	p("돌려보낸 까닭: %s", orDefault(strings.Join(wl, " · "), "없음"))
	// 미리 검증 그대로 착지(ht-smalls-1201 5) — 착지 한 번(후보 SHA)마다, 제출 전 미리 검증의 적중과 제출 뒤 추측 검증의 통과를 갈라. 없으면 줄 없음
	seen, pre := map[string]bool{}, map[string]int{}
	for _, ld := range r.lands {
		if ld.merger && ld.pre && !seen[ld.group] {
			seen[ld.group] = true
			pre[ld.preWhen]++
		}
	}
	if len(seen) > 0 {
		p("미리 검증 그대로 착지: %d (제출 전 미리 검증 %d · 제출 뒤 추측 검증 %d · 가름 없음 %d)", len(seen), pre[mergerstate.PreBefore], pre[mergerstate.PreAfter], pre[""])
	}
}

func (r *stRes) seatLines(p func(string, ...any)) {
	var occ, held []int64
	ou := 0
	termRun := map[string]string{} // 터미널 → 그때까지 본 마지막 실행 ID(정리됨 줄에는 10칸이 없다 — 시각 순으로 따라간다)
	for _, x := range r.evs {
		if x.run != "-" {
			termRun[x.term] = x.run
		}
		if x.st != "정리됨" || !r.in(x.t) {
			continue
		}
		ct, _ := stT(x.t)
		run := termRun[x.term]
		_, ms, ok := strings.Cut(run, "@")
		born, err := strconv.ParseInt(ms, 10, 64)
		if !ok || err != nil || born/1000 > ct {
			ou++
			continue
		}
		occ = append(occ, ct-born/1000)
		if d := r.dones[run]; len(d) > 0 {
			ft, _ := stT(d[0].t)
			held = append(held, ct-ft)
		}
	}
	// 터미널 수명이다 — 완료 뒤 닫히기(hc-sweep 쉼 상한)·작업 트리 정리까지 들어 있어 일한 시간이 아니다(2026-12-03 ht-watch-words S-9)
	p("자리 점유 = 터미널 수명(실행 생김 → 정리됨, 완료 뒤 닫히기까지 포함): %s%s", stDur(occ), stUnk([]string{"실행 ID 없음"}, map[string]int{"실행 ID 없음": ou}))
	p("완료 → 정리됨: %s", stDur(held))
}
