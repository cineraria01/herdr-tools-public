package main

import (
	"fmt"
	"strings"
	"testing"
)

// 병합기 줄 차례는 병합기 기록의 queue(우선 반영) — 제출 초 순으로 세면 착지 중인 레인이 「2번째」, 기다리는 레인이 「맨 앞」이었다.
// 줄에 있나는 원격 큐가 사실(기록에만 있는 레인은 빼고, 기록에 없는 제출은 뒤에 제출 순). 기록이 없으면 제출 순이라고 밝힌다
func TestMaPosMergerOrder(t *testing.T) {
	rec := `{"v":1,"machine":"box","phase":"land","queue":["ln-hi","gone","ln-lo"]}`
	x := maRow{P: "app", M: "box", St: "alive", K: "3", Lanes: []string{"ln-lo", "ln-hi", "ln-new"}, LanesOK: true, Rec: rec}
	pos := func(x maRow, l string) string { p, k, s := maPos(x, true, l); return fmt.Sprint(p, k, s) }
	// 기록에 없는 제출(ln-new)이 있으면 차례 일부가 제출 순 짐작 — 「· 제출 순」(재감사 병합기 낮음 5 — 기록 차례가 낡아도 안 붙었다)
	if got := []string{pos(x, "ln-hi"), pos(x, "ln-lo"), pos(x, "ln-new"), pos(x, "gone")}; strings.Join(got, ",") != "1 true true,2 true true,3 true true,0 true true" {
		t.Errorf("기록 차례(낡음): %v", got)
	}
	x.Lanes = []string{"ln-lo", "ln-hi"} // 기록이 줄을 다 덮음 — 병합기 차례
	if got := []string{pos(x, "ln-hi"), pos(x, "ln-lo")}; strings.Join(got, ",") != "1 true false,2 true false" {
		t.Errorf("기록 차례: %v", got)
	}
	x.Rec = `{"v":1,"machine":"box","phase":"idle","queue":[]}` // 기록 차례가 빔 — 제출 순
	if got := pos(x, "ln-lo"); got != "1 true true" {
		t.Errorf("빈 기록 차례: %s", got)
	}
	x.Rec = "" // 기록 없음 — 원격 제출 순, 그렇다고 밝힘
	if got := pos(x, "ln-hi"); got != "2 true true" {
		t.Errorf("제출 순: %s", got)
	}
	if s := stStage(stIn{State: "up", Pos: 2, BySub: true}); s != "제출됨(병합기 줄 2번째 · 제출 순)" {
		t.Errorf("단계 글: %s", s)
	}
}
