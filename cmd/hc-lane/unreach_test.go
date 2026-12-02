package main

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"testing"
)

// 닿지 않는 기계 알림은 상태가 바뀔 때만(2026-11-30 — 로그인 전 Windows 기계에 「연결 안 됨」이 05:5x·06:5x 되풀이): 알린 기계는 보냄
// 기록에서 되살아나(새 판으로 넘겨줌), 기계 목록을 못 읽은 바퀴는 그대로, 이 바퀴에 실제로 읽었으면 다시 닿음 한 번, 목록에서 빠지면 조용히
func TestUnreachOnce(t *testing.T) {
	sent := t.TempDir() + "/sent"
	if err := appendLines(sent, "멈춤\tt1\tl\t쉼 turn 1", unreachMark+tab+"win", unreachMark+tab+"old", reachMark+tab+"old", unreachMark+tab+"gone"); err != nil {
		t.Fatal(err)
	}
	told := unreachTold(sent)
	if fmt.Sprint(told) != "map[gone:#unreach win:#unreach]" {
		t.Fatalf("보냄 기록에서 되살림: %v", told)
	}
	step := func(mu, ems []string, pbad bool) string {
		d, u, g := unreachStep(told, mu, nil, ems, pbad)
		return fmt.Sprint(d, u, g)
	}
	cases := []struct {
		name    string
		mu, ems []string
		pbad    bool
		want    string
	}{
		{"같은 상태가 이어지면 다시 안 냄", []string{"win"}, nil, false, "[] [] [gone]"},
		{"hc machine ls 실패 바퀴(모름이 비어 보임)는 알린 기계를 그대로", nil, nil, true, "[] [] []"},
		{"새로 안 닿은 기계만 알림", []string{"win", "m2", "gone"}, nil, false, "[m2] [] []"},
		{"실제로 읽었으면 다시 닿음 한 번", nil, []string{"win", "gone"}, false, "[] [gone win] []"},
	}
	for _, c := range cases {
		if got := step(c.mu, c.ems, c.pbad); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if len(unreachTold("")) != 0 {
		t.Error("wait(보냄 기록 없음)는 빈 값")
	}
	// 손잡이 host_only(바탕 운영체제만 있는 기계, ht-auto-handle): 그 기계는 「연결 안 됨」 후보에서 빠지고, 기본 「-」면 지금과 같다
	cfg := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HERDR_TOOLS_CONFIG", cfg)
	for _, c := range []struct{ knobs, want string }{{"host_only hq,x\n", "[m2]"}, {"", "[hq m2]"}, {"host_only -\n", "[hq m2]"}} {
		if err := os.WriteFile(cfg+"/knobs.tsv", []byte(c.knobs), 0o644); err != nil {
			t.Fatal(err)
		}
		e := &ev{ec: "wait"}
		if got := fmt.Sprint(slices.Sorted(maps.Keys(e.unreachRound(map[string]string{}, []string{"hq", "m2"})))); got != c.want {
			t.Errorf("host_only %q: 알린 기계 %s, want %s", c.knobs, got, c.want)
		}
	}
	// 전역 대표 한 명만 찍는다(다른 지휘의 watch는 조용히), 대표를 모르면 숨기지 않는다
	for _, c := range []struct {
		reps []string
		me   string
		want bool
	}{{[]string{"t1", "t2"}, "t2", true}, {[]string{"t1", "t2"}, "box/t1", false}, {nil, "t2", false}} {
		if got := unreachQuiet(c.reps, c.me); got != c.want {
			t.Errorf("unreachQuiet(%v, %s) = %v", c.reps, c.me, got)
		}
	}
}
