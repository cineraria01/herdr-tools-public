package opsstate

// 오늘 착지(2026-11-30 ht-board-fix — 웹 상황판 흐름의 「오늘 착지」 칸, docs/ops/state.md landed_today)

import (
	"sort"
	"strings"
	"time"
)

// Landed: 오늘 착지한 레인 하나 — 프로젝트를 모르면 빈 값
type Landed struct {
	Lane    string    `json:"lane"`
	Project string    `json:"project"`
	At      time.Time `json:"at"`
}

// LandedOn: 병합기 일지 줄(hc-merger result.go jrec의 12칸 — 3칸 레인·9칸 끝 시각·10칸 결과, MergeJournal과 같은 셈으로 「이미 … 에 있음」
// 정리는 뺌)과 레인 스스로 적은 착지(more)에서 day(이 기계 날짜)에 착지한 레인, 레인마다 마지막 것 하나를 이른 차례로. proj는 레인 → 프로젝트
func LandedOn(lines []string, more []Landed, proj func(string) string, day time.Time) []Landed {
	y, m, d := day.Date()
	at := map[string]Landed{}
	put := func(x Landed) {
		if ty, tm, td := x.At.In(day.Location()).Date(); ty == y && tm == m && td == d && x.Lane != "" && x.At.After(at[x.Lane].At) {
			if x.Project == "" {
				x.Project = at[x.Lane].Project
			}
			at[x.Lane] = x
		}
	}
	for _, l := range lines {
		c := strings.Split(l, "\t")
		if len(c) < 12 || c[9] != "착지" || strings.Contains(c[11], "이미 ") && strings.Contains(c[11], " 에 있음") {
			continue
		}
		if t, err := time.Parse(time.RFC3339, c[8]); err == nil {
			put(Landed{Lane: c[2], Project: proj(c[2]), At: t})
		}
	}
	for _, x := range more {
		put(x)
	}
	o := []Landed{}
	for _, x := range at {
		o = append(o, x)
	}
	sort.Slice(o, func(i, j int) bool { return o[i].At.Before(o[j].At) || o[i].At.Equal(o[j].At) && o[i].Lane < o[j].Lane })
	return o
}
