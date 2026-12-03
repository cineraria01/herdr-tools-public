package opsstate

import (
	"testing"

	"herdr-tools/internal/mergerstate"
)

func TestLightOnlyIsLaneAndProjectRouted(t *testing.T) {
	s := aBase()
	s.Machines = append(s.Machines, Machine{Name: "b", Reach: "ok", Free: ip(1), Seats: ip(2), Live: ip(1)})
	s.Lanes = append(s.Lanes, Lane{Name: "ln-aud", Project: "proj-a", Machine: "b", Stage: "감사 대기(자리 없음 20분)", Open: true})
	s.Merge = []MergeLine{
		{Project: "proj-slow", Length: ip(1), Merger: "alive", Landing: "ln-1", LandingAgeS: ip(40 * 60), LastRoundAgeS: ip(60)},
		{Project: "proj-stall", Length: ip(1), Merger: "alive", OldestAgeS: ip(30 * 60), OldestLane: "ln-2", LastRoundAgeS: ip(30 * 60), Phase: "spec-wait"},
		{Project: "proj-miss", Length: ip(0), Merger: "alive", SpecMiss: &mergerstate.SpecMiss{Run: 3, Lanes: []string{"a", "b", "c"}, Tests: []string{"T1", "T1", "T1"}}},
	}
	f := Facts{Waits: []Wait{
		{Lane: "ln-light", Project: "proj-a", AgeS: ip(20 * 60), Can: []string{}, LightOnly: []string{"a"}},
		{Lane: "ln-rej", Project: "proj-a", AgeS: ip(20 * 60), Reject: "도구 없음"},
		{Lane: "ln-pin", Project: "proj-a", AgeS: ip(20 * 60), Can: []string{"a"}, Wider: []string{"b"}, Pin: "a(상한)", PinS: ip(20 * 60)},
	}}
	th := ath
	th.PinMin = 10
	th.SlowMin = 30
	th.SpecMiss = 3
	items := Advise(s, f, th)
	by := map[string]Item{}
	for _, it := range items {
		by[it.Key] = it
	}
	lo, ok := by["light-only:ln-light"]
	if !ok {
		t.Fatalf("light-only 항목 없음: %v", keysOf(items))
	}
	if lo.Lane() != "ln-light" {
		t.Errorf("light-only Lane() = %q, want %q", lo.Lane(), "ln-light")
	}
	for _, k := range []string{"light-only:ln-light", "rejected:ln-rej", "pinned:ln-pin", "audit-starve:ln-aud"} {
		it, ok := by[k]
		if !ok {
			t.Fatalf("항목 %s 없음: %v", k, keysOf(items))
		}
		if it.Project != "proj-a" {
			t.Errorf("%s Project = %q, want proj-a", k, it.Project)
		}
	}
	att := map[string]Attn{}
	for _, a := range Attention(s, items, attTh, HandleFacts{}) {
		att[a.Key] = a
	}
	if a := att["light-only:ln-light"]; a.Target != "ln-light" || a.TargetKind != "lane" {
		t.Errorf("light-only attention target = (%q, %q), want (ln-light, lane)", a.Target, a.TargetKind)
	}
	for _, tc := range []struct{ key, proj string }{
		{"merge-slow:proj-slow", "proj-slow"},
		{"merge-stall:proj-stall", "proj-stall"},
		{"merge-spec-miss:proj-miss", "proj-miss"},
	} {
		a, ok := att[tc.key]
		if !ok {
			t.Fatalf("attention %s 없음", tc.key)
		}
		if a.Target != tc.proj || a.TargetKind != "project" {
			t.Errorf("%s attention target = (%q, %q), want (%s, project)", tc.key, a.Target, a.TargetKind, tc.proj)
		}
	}
}
