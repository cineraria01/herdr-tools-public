package main

// 묶음 손잡이 set·unset 안내의 아래 값(재감사 3-라 — 늘 「설정 값(설정)」으로 적었다): 공통 손잡이가 있는 묶음(lane_nice@)은 그 값, 없는
// 묶음(tier@·seats@)은 읽는 도구의 아래 값

import (
	"strings"
	"testing"
	"time"
)

func TestKnobFamilyBelowText(t *testing.T) {
	reround := knobFix(t)
	t.Setenv("HERDR_TOOLS_CONFIG", t.TempDir())
	confLines = []string{"local here", "machine box-1 3 - -"}
	reround()
	now := time.Now()
	if err := knobSet([]string{"lane_nice", "3", "--why", "공통"}, now); err != nil {
		t.Fatal(err)
	}
	reround()
	out := captured(t, func() {
		if err := knobSet([]string{"lane_nice@box-1", "7", "--why", "시험"}, now); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "전: 공통 lane_nice 3") {
		t.Errorf("lane_nice@ set:\n%s", out)
	}
	reround()
	out = captured(t, func() {
		if err := knobUnset([]string{"lane_nice@box-1"}, now); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "공통 lane_nice 3") || strings.Contains(out, "설정 값") {
		t.Errorf("lane_nice@ unset:\n%s", out)
	}
	reround()
	out = captured(t, func() {
		if err := knobSet([]string{"tier@box-1", "1", "--why", "시험"}, now); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "tier@ 등급 5") {
		t.Errorf("tier@ set:\n%s", out)
	}
}
