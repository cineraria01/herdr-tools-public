package opsstate

// 기계마다 「지금 하는 일 한 장」(internal/busy — 2026-12-03 ht-busy-sheet-users, 조사 S-4·J-9)을 상태 한 장에 싣는 칸과 그 글 하나.
// 한 장의 값과 판정은 hc-fill이 대기열 배치와 같은 함수(busy.Busy)로 채우고, 상황판·hc-fill status·advise·사람 표는 이 칸과 SheetNote만 읽는다.
// 부하·검증 수(같은 조각)와 CPU·메모리(2분마다 재는 수치 조각)는 다른 때 잰 값이라 값마다 잰 때를 따로 싣고 따로 보인다

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Sheet: 한 기계의 한 장 — 바쁨 판정과 검증 갈래, 부하를 잰 때(CPU·메모리 잰 때는 Sys.MeasuredAt)
type Sheet struct {
	Level    string     `json:"level"`     // 한가함 · 검증 중 · 모름 · 바쁨(busy.Level 글)
	Why      string     `json:"why"`       // 판정 까닭(「검증 2(레인 1 · 병합 1)」·「코어당 4.27」·「부하 모름」), 한가함이면 빈 값
	VerLane  *int       `json:"ver_lane"`  // 레인 갈래 검증 나무(레인 검증·hc-lane land·레인이 바로 돌리는 시험·렌더), 모름 nil
	VerMerge *int       `json:"ver_merge"` // 병합 갈래(추측 일꾼·착지 실행·병합기 기계의 착지), 모름 nil
	LoadAt   *time.Time `json:"load_at"`   // 1분 부하·검증 수를 잰 때(같은 조각), 모름 nil
	HostCPU  *float64   `json:"host_cpu"`  // 바탕 PC(WSL이 도는 Windows) CPU %, 바탕 없음·모름 nil
}

// 판정 글(busy.Level의 String과 같은 글)
const (
	LvIdle   = "한가함"
	LvVerify = "검증 중"
	LvHot    = "바쁨"
)

// SheetNote: 기계 한 장 한 줄 — 「판정 <단계>(<까닭>) · 부하 x/c <나이> 전 · CPU n% <나이> 전」. 값마다 그 값을 잰 때의 나이(한 줄에 다른 때 값을
// 한 나이로 섞지 않는다). 한 장이 없으면(닿지 않음·대기열 밖 기계) 빈 값
func SheetNote(m Machine, now time.Time) string {
	if m.Sheet == nil {
		return ""
	}
	x := m.Sheet
	t := "판정 " + or(x.Level, "모름")
	if x.Why != "" {
		t += "(" + x.Why + ")"
	}
	if x.LoadAt != nil && m.Load1 != nil && m.Cores != nil {
		t += fmt.Sprintf(" · 부하 %.1f/%d %s 전", *m.Load1, *m.Cores, dur(int(now.Sub(*x.LoadAt).Seconds())))
	}
	if m.CPUPct != nil && m.MeasuredAt != nil {
		t += fmt.Sprintf(" · CPU %.0f%% %s 전", *m.CPUPct, dur(int(now.Sub(*m.MeasuredAt).Seconds())))
	}
	if x.HostCPU != nil {
		t += fmt.Sprintf(" · 바탕 PC CPU %.0f%%", *x.HostCPU)
	}
	return t
}

// TickStaleWhat: 바퀴 기록(재료 tick)이 한도(LimitS — hc-fill이 바퀴 간격의 몇 배로 채움)를 넘게 묵었으면 「판정 못 함: 바퀴 기록 n분 전」, 아니면 빈 값.
// 자리·빈 자리·부하·병합기 살아 있음·대기 까닭이 모두 마지막 바퀴 기록이라 바퀴가 멎으면 옛 값이 지금 값처럼 보이고 알림도 바퀴 안에서
// 나가 조용해진다(J-9). 이 한 곳이 손댈 것(위험)·사람 표·상황판 글을 낸다. 한도를 모르면(바퀴 기록 둘 미만) 판정하지 않는다
func TickStaleWhat(s State) string {
	for _, x := range s.Sources {
		if x.Name == "tick" && x.AgeS != nil && x.LimitS != nil && *x.AgeS > *x.LimitS {
			return fmt.Sprintf("판정 못 함: 바퀴 기록 %s 전", dur(*x.AgeS))
		}
	}
	return ""
}

// tickStaleItem: TickStaleWhat을 손댈 것 하나로(열쇠 tick-stale — 위험, attention.go critKinds)
func tickStaleItem(s State) []Item {
	w := TickStaleWhat(s)
	if w == "" {
		return nil
	}
	var lim string
	for _, x := range s.Sources {
		if x.Name == "tick" && x.LimitS != nil {
			lim = dur(*x.LimitS)
		}
	}
	return []Item{{Key: "tick-stale", Kind: "tick-stale", What: w,
		Evidence: "바퀴 기록(tick.tsv) 한도 " + lim + "(바퀴 간격의 " + fmt.Sprint(TickStaleTimes) + "배) — 자리·빈 자리·부하·병합기 살아 있음·대기 까닭이 모두 그 바퀴 값",
		Cost:     "대기열이 안 돌면 새 레인·감사·알림이 모두 선다 — 상황판 값은 그때 것",
		Next:     []string{"hc-fill status", "hc ls"}, Sure: SureHuman}}
}

// TickStaleTimes: 바퀴 기록 한도 = 바퀴 간격(최근 바퀴 끝 사이 중앙값) × 이 수, 그리고 TickStaleMinS 밑으로는 안 내린다
const (
	TickStaleTimes = 5
	TickStaleMinS  = 600
)

// TickLimit <바퀴 끝 초들(오래된 것 먼저)>: 바퀴 기록 한도(초) — 끝 둘 미만이면 0(모름)
func TickLimit(ends []int64) int {
	var gaps []int
	for i := 1; i < len(ends); i++ {
		if g := int(ends[i] - ends[i-1]); g > 0 {
			gaps = append(gaps, g)
		}
	}
	if len(gaps) == 0 {
		return 0
	}
	sort.Ints(gaps)
	return max(gaps[len(gaps)/2]*TickStaleTimes, TickStaleMinS)
}

// skewSide: 치우침의 바쁨·한가(기계 한 장의 판정). 한 장이 없으면(옛 판 바퀴 기록) 빈 값 — 어느 쪽에도 안 센다
func skewSide(m Machine) string {
	if m.Sheet == nil {
		return ""
	}
	return strings.TrimSpace(m.Sheet.Level)
}
