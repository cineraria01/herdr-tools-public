package opsstate

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// 사건이 아직 없는 일하는 레인은 「모름째」였다 — 같은 한 장의 machines[].work[].since(터미널 띄운 때)로 「n째(띄운 뒤)」.
// 판정(stage_age_s — advise 「같은 단계에 오래」)은 그대로 null
func TestHumanLaneLaunchAge(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 20, 22, 0, 0, time.UTC)
	since := t0.Add(-28 * time.Minute)
	s := State{At: t0,
		Machines: []Machine{{Name: "box", Reach: "ok", Sys: Sys{Work: []Work{{Name: "ln-a", Kind: "lane", Stage: "작업 중(working)", Since: &since}}}}},
		Lanes:    []Lane{{Name: "ln-a", Machine: "box", Stage: "작업 중(working)"}, {Name: "ln-b", Machine: "box", Stage: "작업 중(working)"}}}
	var b bytes.Buffer
	if err := Human(&b, s); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "ln-a  box  작업 중(working)  28분째(띄운 뒤)  마지막 없음") || !strings.Contains(out, "ln-b  box  작업 중(working)  모름째") {
		t.Fatalf("레인 절:\n%s", out)
	}
}
