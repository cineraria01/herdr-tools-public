package main

import (
	"strings"
	"testing"
)

// 최근 사건은 9칸(유닉스 초) 내림차순 — 4칸 시:분 글자로 정렬하면 며칠 전 23:5x 사건이 오늘 사건 위에 섰다
func TestStateEventsByUnixTime(t *testing.T) {
	row := func(n, hm, at string) Row {
		return Row{n, "정리됨", "-", hm, "hc-lane clean", "-", "fresh", "r-" + n, at}
	}
	last := map[string]Row{
		"old-late": row("old-late", "23:59", "1763737183"), // 9일 전 23:59
		"today":    row("today", "20:21", "1764501660"),
		"noat":     row("noat", "23:58", "-"), // 9칸 없는 옛 줄은 뒤로
		"mid":      row("mid", "12:00", "1764471600"),
	}
	var names []string
	for _, e := range stateEvents(last) {
		names = append(names, strings.Fields(e)[1])
	}
	if want := "today mid old-late noat"; strings.Join(names, " ") != want {
		t.Fatalf("순서 %q, 기대 %q", names, want)
	}
}
