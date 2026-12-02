package opsstate

import (
	"strings"
	"testing"
	"time"
)

// ht-busy-sheet-users S-4: 기계 줄은 한 장의 값마다 잰 때를 붙인다 — 부하·검증(같은 조각)과 CPU(수치 조각)는 다른 때라 한 나이로 묶지 않는다.
// 상황판 json·hc-fill status·advise가 이 한 글(SheetNote)과 같은 칸(Machine.Sheet)을 쓴다
func TestSheetNote(t *testing.T) {
	now := time.Unix(10_000, 0)
	la, sa := now.Add(-70*time.Second), now.Add(-200*time.Second)
	m := Machine{Name: "w", Reach: "ok", Load1: fp(5.2), Cores: ip(10), LoadPerCore: fp(0.52),
		Sheet: &Sheet{Level: "검증 중", Why: "검증 2(레인 1 · 병합 1)", VerLane: ip(1), VerMerge: ip(1), LoadAt: &la}}
	m.CPUPct, m.MeasuredAt = fp(29), &sa
	got := SheetNote(m, now)
	want := "판정 검증 중(검증 2(레인 1 · 병합 1)) · 부하 5.2/10 1분 전 · CPU 29% 3분 전"
	if got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	m.Sheet = nil
	if got := SheetNote(m, now); got != "" {
		t.Fatalf("한 장 없음 → 빈 글: %q", got)
	}
	var b strings.Builder
	m.Sheet = &Sheet{Level: "한가함", LoadAt: &la}
	if err := Human(&b, State{At: now, Machines: []Machine{m}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "판정 한가함 · 부하 5.2/10 1분 전 · CPU 29% 3분 전") {
		t.Fatalf("사람 표 기계 줄에 한 장 글: %s", b.String())
	}
}

// J-9: 바퀴 기록이 한도(바퀴 간격의 몇 배 — hc-fill이 Source.LimitS로 채움)를 넘게 묵으면 「판정 못 함: 바퀴 기록 n분 전」을 한 번(위험).
// 상황판이 옛 값을 「갱신 3초 전」·「모두 정상」으로 보이지 않게(그 목록을 그린다)
func TestTickStaleOnce(t *testing.T) {
	s := State{At: time.Unix(10_000, 0), Sources: []Source{{Name: "tick", AgeS: ip(900), LimitS: ip(600)}, {Name: "hc", AgeS: ip(0)}}}
	it := kinds(Advise(s, Facts{}, ath), "tick-stale")
	if len(it) != 1 || it[0].What != "판정 못 함: 바퀴 기록 15분 전" || it[0].Key != "tick-stale" {
		t.Fatalf("한 번: %+v", it)
	}
	a := Attention(s, Advise(s, Facts{}, ath), AttnTh{}, HandleFacts{})
	n := 0
	for _, x := range a {
		if x.Kind == "tick-stale" {
			n++
			if x.Level != LvCrit {
				t.Errorf("위험이어야: %+v", x)
			}
		}
	}
	if n != 1 {
		t.Fatalf("봐야 할 것에 한 번: %+v", a)
	}
	s.Sources[0].AgeS = ip(500)
	if it := kinds(Advise(s, Facts{}, ath), "tick-stale"); len(it) != 0 {
		t.Fatalf("한도 안: %+v", it)
	}
	s.Sources[0].LimitS = nil // 간격 모름(기록 둘 미만) — 판정 안 함
	s.Sources[0].AgeS = ip(99999)
	if it := kinds(Advise(s, Facts{}, ath), "tick-stale"); len(it) != 0 {
		t.Fatalf("한도 모름: %+v", it)
	}
}

// advise 치우침의 바쁨·한가는 기계 한 장의 판정(Sheet.Level — 대기열 배치와 같은 busy.Busy)이다. 코어당 부하 2.0/0.5 잣대를 따로 두지 않는다:
// 코어당 2.5여도 판정이 「검증 중」이면 바쁨이 아니고, 판정이 「바쁨」이면 그 까닭을 근거에 싣는다
func TestSkewUsesSheet(t *testing.T) {
	f := Facts{Waits: []Wait{{Lane: "w1", Project: "p", Can: []string{"h"}}}}
	s := skewBase()
	s.Machines[0].LoadPerCore = fp(2.5)
	s.Machines[0].Sheet = &Sheet{Level: "검증 중", Why: "검증 1(레인)"}
	if it := kinds(Advise(s, f, ath), "skew"); len(it) != 0 {
		t.Fatalf("검증 중은 바쁨 아님: %+v", it)
	}
	s.Machines[0].Sheet = &Sheet{Level: "바쁨", Why: "코어당 4.27"}
	s.Machines[1].Sheet = &Sheet{Level: "모름", Why: "부하 모름"}
	if it := kinds(Advise(s, f, ath), "skew"); len(it) != 0 {
		t.Fatalf("한가한 기계가 없으면(모름은 한가 아님) 항목 없음: %+v", it)
	}
	s.Machines[1].Sheet = &Sheet{Level: "한가함"}
	it := kinds(Advise(s, f, ath), "skew")
	if len(it) != 1 || !strings.Contains(it[0].Evidence, "바쁨 h 코어당 4.27(도는 레인 2)") || !strings.Contains(it[0].Evidence, "한가 c 코어당 0.10") {
		t.Fatalf("근거: %+v", it)
	}
}
