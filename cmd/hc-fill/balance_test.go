package main

// ht-ctl-coord-paths ④: 화면 맞춤은 지휘가 있는 기계에서 — 대기열을 제어 기계로 넘긴 뒤 지휘 기계에 띄운 레인은 원격이라 지휘 옆에
// 안 붙었다. 기계 하나(지휘가 이 기계)는 지금과 같다

import (
	"slices"
	"testing"
)

func TestBalanceArgs(t *testing.T) {
	old := LOCAL
	t.Cleanup(func() { LOCAL = old })
	LOCAL = "c"
	for _, x := range []struct {
		bco, on, addr string
		want          []string
	}{
		{"t1", "", "t5", []string{"herdr-balance", "--main", "t1", "--add", "t5"}},     // 기계 하나 — 그대로
		{"c/t1", "", "t5", []string{"herdr-balance", "--main", "c/t1", "--add", "t5"}}, // 이 기계 접두 — 그대로
		{"t1", "w", "w/t5", nil}, // 다른 기계 레인 — 그 기계 공간(hc-lane)
		{"", "", "t5", nil},
		{"m/t1", "m", "m/t5", []string{"hc", "exec", "--on", "m", "--", "zsh", "-lc", `exec herdr-balance "$@"`, "herdr-balance", "--main", "t1", "--add", "t5"}},
		{"m/t1", "", "t5", nil},    // 제어 기계 레인 — 지휘 기계 창의 이 기계 공간(hc-lane)
		{"m/t1", "w", "w/t5", nil}, // 셋째 기계 레인 — 그 기계 공간
	} {
		if got := balanceArgs(x.bco, x.on, x.addr); !slices.Equal(got, x.want) {
			t.Errorf("balanceArgs(%q,%q,%q) = %q, 바람 %q", x.bco, x.on, x.addr, got, x.want)
		}
	}
}
