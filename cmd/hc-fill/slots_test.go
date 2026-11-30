//go:build !windows

package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// ht-seats-auto(2026-11-30): machine 줄 상한 칸 auto — 레인 수 = min(코어 ÷ seat_cores, (메모리 − 예비) ÷ seat_mem_gb, seat_max − 1) 내림·최소 1

// seatLoad: load.tsv 한 줄(코어·메모리 전체만 의미 있음 — 모름은 「-」)
func seatLoad(m, cores, memGB string) string {
	mem := "-"
	if memGB != "-" {
		var g int64
		fmt.Sscan(memGB, &g)
		mem = itoa(g * gib)
	}
	at := itoa(time.Now().Unix() - 30)
	l1 := "1.00"
	if cores == "-" {
		l1 = "-"
	}
	return strings.Join([]string{m, l1, cores, at, "0", "0", "-", "0", "0", "-", "0", "-", "0", "0",
		"100", "10.0", mem, "1", "100", "50", at, "-"}, "\t") + "\n"
}

func TestSeatsAutoCalc(t *testing.T) {
	reround := knobFix(t)
	confLines = []string{"seat_cores 0", "seat_mem_gb x"} // 설정 줄은 등록 표 범위를 안 거친다 — 범위 밖은 기본(0으로 나누지 않음)
	for _, c := range []struct {
		cores int
		gb    int64
		want  int
		why   string
	}{
		{12, 16, 3, "자동: 코어 12·메모리 16GB"}, // 메모리가 묶음: 코어 4 · 메모리 (16−4)÷4=3
		{8, 16, 2, "자동: 코어 8·메모리 16GB"},   // 코어가 묶음: 8÷3=2
		{32, 24, 4, "자동: 코어 32·메모리 24GB"}, // 최댓값 경계: seat_max 5 − 1
		{64, 128, 4, ""},
		{2, 4, 1, ""}, // 계산 0 → 최소 1
		{1, 1, 1, ""}, // 메모리가 예비보다 작음(음수) → 1
		{0, 16, 1, "자동: 코어·메모리 모름"},  // 코어 모름
		{-1, -1, 1, "자동: 코어·메모리 모름"}, // load.tsv 「-」(sysParse 모름 = -1)
		{12, 0, 1, "자동: 코어·메모리 모름"},  // 메모리 모름
	} {
		n, why := seatsAuto(c.cores, c.gb*gib)
		if n != c.want || c.why != "" && why != c.why {
			t.Fatalf("seatsAuto(%d, %dGB) = %d %q, 바람 %d %q", c.cores, c.gb, n, why, c.want, c.why)
		}
	}
	// 손잡이로 넷을 바꾸면 다음 바퀴에 먹는다
	for _, a := range [][]string{{"seat_max", "10"}, {"seat_cores", "2"}, {"seat_mem_gb", "8"}, {"seat_mem_reserve_gb", "0"}} {
		if err := knobSet([]string{a[0], a[1], "--why", "시험"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	reround()
	if n, _ := seatsAuto(64, 128*gib); n != 9 { // min(32, 16, 9)
		t.Fatalf("손잡이 seat_max 10: %d", n)
	}
	if n, _ := seatsAuto(12, 16*gib); n != 2 { // min(6, 2, 9) — 메모리가 코어보다 낮게 묶음
		t.Fatalf("손잡이 seat_mem_gb 8: %d", n)
	}
}

// 숫자 줄은 글자 그대로, auto 줄은 load.tsv의 코어·메모리로, seats@은 auto 위에서도 상한을 덮는다
func TestSeatsAutoLine(t *testing.T) {
	reround := knobFix(t)
	oc, oa, os, on := CONN, AGUNK, SEATS, NOWL
	t.Cleanup(func() { CONN, AGUNK, SEATS, NOWL = oc, oa, os, on })
	LOCAL, CONN, AGUNK, SEATS, NOWL = "a", nil, nil, nil, nil
	confLines = []string{"local a", "machine a auto", "machine b 4 3", "machine c auto", "machine d 3 -"}
	if err := writeAtomic(DATA+"/load.tsv", seatLoad("a", "12", "16")+seatLoad("b", "32", "128")+seatLoad("c", "-", "-")); err != nil {
		t.Fatal(err)
	}
	got := map[string]Machine{}
	for _, m := range machines() {
		got[m.Name] = m
	}
	want := map[string]Machine{
		"a": {Name: "a", Cap: "4", LCap: "3", All: "-", Auto: "자동: 코어 12·메모리 16GB"},
		"b": {Name: "b", Cap: "4", LCap: "3", All: "-"}, // 숫자 줄 — 코어가 커도 그대로
		"c": {Name: "c", Cap: "2", LCap: "1", All: "-", Auto: "자동: 코어·메모리 모름"},
		"d": {Name: "d", Cap: "3", LCap: "-", All: "-"},
	}
	for k, w := range want {
		if got[k] != w {
			t.Fatalf("%s: %+v, 바람 %+v", k, got[k], w)
		}
	}
	if adj := machAdj("a"); adj != "자리 4(자동: 코어 12·메모리 16GB)" {
		t.Fatalf("조정 칸 a: %q", adj)
	}
	if adj := machAdj("b"); adj != "" {
		t.Fatalf("숫자 줄에 조정 칸: %q", adj)
	}
	if l := machineLines(true)[0]; !strings.Contains(l, "자리 0/4") || !strings.Contains(l, "조정 자리 4(자동: 코어 12·메모리 16GB)") {
		t.Fatalf("기계 줄: %q", l)
	}
	// 메모리 줄여 다음 바퀴: 코어 기준(4)보다 낮게
	if err := writeAtomic(DATA+"/load.tsv", seatLoad("a", "12", "8")); err != nil {
		t.Fatal(err)
	}
	if m := machines()[0]; m.Cap != "2" || m.LCap != "1" {
		t.Fatalf("메모리 8GB: %+v", m)
	}
	// seats@a 2 — 상한만 덮고 레인상한(계산 값)·근거는 그대로
	if err := knobSet([]string{"seats@a", "2", "--why", "덜 쓰기"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	reround()
	if err := writeAtomic(DATA+"/load.tsv", seatLoad("a", "12", "16")); err != nil {
		t.Fatal(err)
	}
	if m := machines()[0]; m.Cap != "2" || m.LCap != "3" || m.Auto == "" {
		t.Fatalf("seats@ 덮어쓰기: %+v", m)
	}
	if adj := machAdj("a"); !strings.HasPrefix(adj, "자리 4(자동: 코어 12·메모리 16GB) 자리 2(") {
		t.Fatalf("덮은 조정 칸: %q", adj)
	}
	if n, why := machRoom(machines()[0], false); n != 2 || why != "" {
		t.Fatalf("machRoom seats@ 2: %d %q", n, why)
	}
}
