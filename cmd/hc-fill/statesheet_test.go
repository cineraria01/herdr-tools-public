package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// ht-busy-sheet-users S-4: 상태 한 장의 기계 칸 sheet는 대기열 배치와 같은 한 장(sheetOf)·같은 판정(busyLv — load_busy)이다.
// 부하·검증 수를 잰 때(load_at)를 싣는다 — status·상황판·advise가 같은 값과 같은 나이를 보인다
func TestStateSheetFromRecord(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"}]}`)
	at := time.Now().Unix() - 70
	// w: 코어당 0.50 · 검증 2(레인 1 · 병합 1) / x: 코어당 4.27(load_busy 300 넘음)
	if err := os.WriteFile(DATA+"/load.tsv", []byte("m\t1.20\t12\t"+itoa(at)+"\t1\t3\t-\t0\t0\t0\t1\t0\t0\t0\n"+
		"w\t5.00\t10\t"+itoa(at)+"\t1\t3\t-\t0\t0\t2\t1\t1\t0\t0\n"+"x\t42.70\t10\t"+itoa(at)+"\t0\t2\t-\t0\t0\t0\t0\t0\t0\t0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := stateCollect(time.Now())
	got := map[string]string{}
	for _, m := range s.Machines {
		if m.Sheet == nil {
			got[m.Name] = "nil"
			continue
		}
		got[m.Name] = m.Sheet.Level + "|" + m.Sheet.Why
		if m.Name == "w" && (m.Sheet.LoadAt == nil || m.Sheet.LoadAt.Unix() != at || m.Sheet.VerLane == nil || *m.Sheet.VerLane != 1 || *m.Sheet.VerMerge != 1) {
			t.Errorf("w 한 장 값·잰 때: %+v", m.Sheet)
		}
	}
	if got["w"] != "검증 중|검증 2(레인 1 · 병합 1)" || got["x"] != "바쁨|코어당 4.27" || got["m"] != "한가함|" {
		t.Fatalf("판정: %v", got)
	}
	for _, m := range s.Machines {
		if lv, why := busyLv(m.Name, mLoad{}, float64(knobInt("load_busy"))/100); m.Sheet != nil && (lv.String() != m.Sheet.Level || why != m.Sheet.Why) {
			t.Errorf("%s: 배치 판정 %v %q ≠ 상태 한 장 %+v", m.Name, lv, why, m.Sheet)
		}
	}
}

// status 기계 줄 끝에 상태 한 장과 같은 판정·같은 CPU 값과 그 나이(opsstate.SheetNote 한 글). 바퀴 기록이 묵으면 「판정 못 함」 한 줄
func TestStatusSheetSameAsState(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"}]}`)
	now := time.Now().Unix()
	sys := "\t1\t50\t-1\t-1\t-1\t-1\t" + itoa(now-200)
	if err := os.WriteFile(DATA+"/load.tsv", []byte("w\t5.00\t10\t"+itoa(now-70)+"\t1\t3\t-\t0\t0\t2\t1\t1\t0\t0"+sys+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captured(t, statusTick)
	var line string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "기계 w ") {
			line = l
		}
	}
	var st string
	for _, m := range stateCollect(time.Now()).Machines {
		if m.Name == "w" {
			m.Load1 = nil // 부하는 status 줄 앞쪽(loadLine)이 이미 나이와 함께 적는다
			st = opsstate.SheetNote(m, time.Now())
		}
	}
	if st == "" || !strings.HasSuffix(line, " · "+st) || !strings.Contains(st, "판정 검증 중(검증 2(레인 1 · 병합 1))") || !strings.Contains(st, "CPU 50% 3분 전") {
		t.Fatalf("status 줄 %q\n상태 한 장 글 %q", line, st)
	}
	if strings.Contains(out, "판정 못 함") {
		t.Fatalf("바퀴 기록 하나(한도 모름) — 판정 못 함 없음: %s", out)
	}
	if err := os.WriteFile(DATA+"/tick.tsv", []byte(itoa(now-3000)+"\t900\t-\t-\n"+itoa(now-2900)+"\t900\t-\t-\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := captured(t, statusTick); strings.Count(out, "판정 못 함: 바퀴 기록 48분 전") != 1 {
		t.Fatalf("묵음 → 한 줄: %s", out)
	}
}

// J-9: 바퀴 기록 한도 = 최근 바퀴 끝 사이 중앙값 × 5(10분 밑으로는 안 내림). 기록이 하나면 모름(null). 넘게 묵으면 「판정 못 함」 한 번
func TestStateTickLimit(t *testing.T) {
	stFx(t, `{"machines":[]}`)
	lim := func() *int {
		for _, x := range stateCollect(time.Now()).Sources {
			if x.Name == "tick" {
				return x.LimitS
			}
		}
		t.Fatal("tick 재료 없음")
		return nil
	}
	if l := lim(); l != nil {
		t.Fatalf("바퀴 기록 하나 → 한도 모름: %v", *l)
	}
	now := time.Now().Unix()
	var rows []string
	for _, e := range []int64{now - 3000, now - 2800, now - 2600, now - 2400} { // 간격 200초 → 1000초
		rows = append(rows, itoa(e)+"\t900\t-\t-")
	}
	if err := os.WriteFile(DATA+"/tick.tsv", []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if l := lim(); l == nil || *l != 1000 {
		t.Fatalf("한도: %v", l)
	}
	s, f := stateCollectF(time.Now())
	stateAttn(&s, f, stateThresholds(), stateHandle(f))
	if n := strings.Count(strings.Join(s.Notable, "\n"), "판정 못 함: 바퀴 기록 40분 전"); n != 1 {
		t.Fatalf("묵음 → 판정 못 함 한 번(%d): %q", n, s.Notable)
	}
}
