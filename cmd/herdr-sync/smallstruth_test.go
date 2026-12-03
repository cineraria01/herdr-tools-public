package main

// ht-smalls-truth S-10: 기계 줄 「같음」이 견주지 못한 파일을 안 셌다 · 반쪽 배포 줄이 섞임·모름 기계를 옛 판 대수에서 뺐다

import (
	"strings"
	"testing"
)

func TestRowSameCountsUncompared(t *testing.T) {
	defer func(c bool, r string, u map[string]int, b map[string][]string) {
		check, rows, unCmp, binLost = c, r, u, b
	}(check, rows, unCmp, binLost)
	check, rows, unCmp, binLost = true, "", map[string]int{"w1": 2}, map[string][]string{}
	row("w1", nil, 0)
	row("w2", nil, 0)
	if !strings.Contains(rows, "w1: 같음(못 견줌 2)\n") || !strings.Contains(rows, "w2: 같음\n") {
		t.Errorf("기계 줄: %q", rows)
	}
}

func TestHalfLineUnknownMachines(t *testing.T) {
	defer func(l string) { LOCAL = l }(LOCAL)
	LOCAL = "맥"
	for _, c := range []struct {
		old, unk []string
		want     string
	}{
		{[]string{"w1"}, nil, "맥만 새 판 abc — 워커 1대 옛 판 (w1) · herdr-sync로 맞춘다"},
		{[]string{"w1"}, []string{"w2", "w3"}, "맥만 새 판 abc — 워커 1대 옛 판 (w1) · 판 모름 2대 (w2 w3) · herdr-sync로 맞춘다"},
		{nil, []string{"w2"}, "맥 판 abc — 판 모름 1대 (w2) · herdr-sync로 맞춘다"},
		{nil, nil, ""},
	} {
		if got := halfLine("abc", c.old, c.unk); got != c.want {
			t.Errorf("halfLine(%v, %v) = %q, 바람 %q", c.old, c.unk, got, c.want)
		}
	}
}
