package busy

import (
	"fmt"
	"strings"
)

// Level: 바쁨 단계. 값이 작을수록 새 일을 먼저 받는다(같은 등급 안의 차례 — Idle → Verifying → Unknown → Hot)
type Level int

const (
	Idle      Level = iota // 검증 없음 · 문턱 안
	Verifying              // 검증이 하나라도 돈다(레인·병합 어느 쪽이든)
	Unknown                // 못 쟀다·잰 값이 묵었다 — 한가함으로 치지 않는다(J-5)
	Hot                    // 바쁨 — 문턱을 넘었다
)

func (l Level) String() string {
	return [...]string{"한가함", "검증 중", "모름", "바쁨"}[l]
}

// Th: 바쁨 문턱 — 쓰는 쪽이 자기 손잡이로 채운다(문턱 0 = 그 재료 끔).
//   - Load: 코어당 1분 부하가 이 값을 넘으면 곧바로 바쁨. 기본 손잡이 load_busy 300(모두 바쁨 관문)·tier_busy(등급 건너뜀) —
//     1분 부하는 이미 1분 평균이라 이어짐을 따로 안 본다.
//   - CPU·PerHeld: 순간 표본(2분마다 한 번)이라 넘침(Over)이 Hold 초 이어져야 바쁨 — 부하 여유를 켠 기계(seat_flex_high·seat_flex_load).
//     리눅스 부하 평균은 디스크 기다림도 세어 WSL은 CPU로 본다(2026-12-01 사용자 기준 「CPU 사용률」).
//   - Stale: 잰 값이 이보다 묵으면(초) 모름. Now: 지금(초)
type Th struct {
	Load         float64
	CPU, PerHeld float64
	Hold         int64
	Stale, Now   int64
}

// Over: 순간 값 하나가 넘침인가 — 까닭 「CPU 93%」·「바탕 PC CPU 95%」·「코어당 1.40」, 아니면 빈 값. cpu·host 음수(모름)는 안 본다.
// 부하 여유의 이어짐 상태(넘침 시작)와 Busy가 이 하나로 판정한다
func Over(cpu, host, per float64, t Th) string {
	switch {
	case t.CPU > 0 && cpu >= t.CPU:
		return fmt.Sprintf("CPU %.0f%%", cpu)
	case t.CPU > 0 && host >= t.CPU:
		return fmt.Sprintf("바탕 PC CPU %.0f%%", host)
	case t.PerHeld > 0 && per >= t.PerHeld:
		return fmt.Sprintf("코어당 %.2f", per)
	}
	return ""
}

// fresh: 잰 때 at이 Stale 안인가(at 0 = 못 잼)
func (t Th) fresh(at int64) bool { return at > 0 && (t.Stale <= 0 || t.Now-at <= t.Stale) }

// held: CPU·PerHeld 판정을 쓰나
func (t Th) held() bool { return t.CPU > 0 || t.PerHeld > 0 }

// Busy: 한 장 → 바쁨 단계와 까닭. 넘침(아는 값)이 먼저 — 모름·검증보다 무겁다. 그다음 판정에 쓰는 값 모름, 검증 수 모름, 검증 중, 한가함
func Busy(s Sheet, t Th) (Level, string) {
	loadOK := s.LoadOK && s.Cores > 0 && t.fresh(s.LoadAt)
	sysOK := s.CPU >= 0 && t.fresh(s.SysAt) && (t.PerHeld <= 0 || loadOK)
	var hot []string
	if t.Load > 0 && loadOK && s.Per() > t.Load {
		hot = append(hot, fmt.Sprintf("코어당 %.2f", s.Per()))
	}
	if t.held() && sysOK && s.HotSince > 0 && t.Now-s.HotSince >= t.Hold {
		host := -1.0
		if s.Host {
			host = s.HostCPU
		}
		if w := Over(s.CPU, host, s.Per(), t); w != "" {
			hot = append(hot, w)
		}
	}
	switch {
	case len(hot) > 0:
		return Hot, strings.Join(hot, " · ")
	case t.Load > 0 && !loadOK:
		return Unknown, "부하 모름"
	case t.held() && !sysOK:
		if s.SysAt > 0 && !t.fresh(s.SysAt) {
			return Unknown, fmt.Sprintf("CPU 모름(잰 값 %d분 전)", (t.Now-s.SysAt)/60)
		}
		return Unknown, "CPU 모름"
	case !s.VerOK:
		return Unknown, "검증 수 모름"
	case s.Ver() > 0:
		return Verifying, verNote(s)
	}
	return Idle, ""
}

// verNote: 「검증 2(레인 1 · 병합 1)」 — 갈래가 하나뿐이면 「검증 1(병합)」
func verNote(s Sheet) string {
	switch {
	case s.VerLane > 0 && s.VerMerge > 0:
		return fmt.Sprintf("검증 %d(레인 %d · 병합 %d)", s.Ver(), s.VerLane, s.VerMerge)
	case s.VerMerge > 0:
		return fmt.Sprintf("검증 %d(병합)", s.Ver())
	}
	return fmt.Sprintf("검증 %d(레인)", s.Ver())
}
