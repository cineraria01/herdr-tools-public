package opsstate

import (
	"strings"
	"testing"
)

// 재감사 실물 M-1: 착지까지 끝난 레인(작업 트리도 지움)의 터미널이 배경 셸(디스크 맨 위부터 찾는 bfs) 때문에 12시간 안 닫히고 레인 자리를
// 쥐었는데 손댈 것에 아무것도 없었다 — 「끝났는데 보고 없음」의 배경 실행 기다림은 원래 빠지고, 착지 단계는 「같은 단계 오래」에서 빠진다.
// 끝난 줄 + 터미널 살아 있음 + 배경 실행이 남음 + 문턱(age_bg_left분) 넘음 → 주인에게 한 줄(닫지는 않는다)
func TestAdviseBgLeft(t *testing.T) {
	mins := func(m int) *int { s := m * 60; return &s }
	lane := func(m int, f func(*Lane)) Lane {
		l := Lane{Name: "ln-a", Project: "app", Machine: "box", Stage: "착지 abcd1234", LastEvent: "착지 abcd1234 병합기 착지", Open: true,
			Done: true, BgCmd: "bfs -S dfs / -maxdepth 6 -type d", StageAgeS: mins(m)} // Done = 줄의 끝 칸(Ended)
		if f != nil {
			f(&l)
		}
		return l
	}
	run := func(l Lane, th int) []Item {
		return Advise(State{Lanes: []Lane{l}}, Facts{Addr: map[string]string{"ln-a": "box/t9"}}, Thresholds{Age: AgeTh{BgLeft: th}})
	}
	it := run(lane(61, nil), 60)
	if len(it) != 1 || it[0].Kind != "lane-bg-left" || it[0].Lane() != "ln-a" || !strings.Contains(it[0].What, "끝난 레인 터미널이 1시간01분째 떠 있음") ||
		!strings.Contains(it[0].Evidence, "배경 실행 bfs -S dfs") || strings.Join(it[0].Next, "|") != "hc read box/t9|hc kill box/t9" {
		t.Fatalf("끝난 줄·배경 실행 61분: %v", Summaries(it))
	}
	for name, c := range map[string]struct {
		l  Lane
		th int
	}{
		"문턱 전":       {lane(59, nil), 60},
		"손잡이 0(끔)":   {lane(600, nil), 0},
		"배경 실행 없음":   {lane(600, func(l *Lane) { l.BgCmd = "" }), 60},
		"터미널 닫힘":     {lane(600, func(l *Lane) { l.Open = false }), 60},
		"안 끝난 줄(작업)": {lane(600, func(l *Lane) { l.Stage, l.LastEvent, l.Done = "배경 일 기다림", "중간 abcd 검증", false }), 60},
	} {
		for _, x := range run(c.l, c.th) {
			if x.Kind == "lane-bg-left" {
				t.Errorf("%s: 내면 안 됨 — %v", name, x.What)
			}
		}
	}
}
