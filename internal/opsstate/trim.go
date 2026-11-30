package opsstate

// 기본 출력 추리기(2026-11-24 ops-state-trim, docs/ops/state.md 「기본과 --all」) — 배포 직후 hc-fill state가 942줄이었다.
// 기본은 지금 움직이는 것만 남기고 나머지는 개수(Hidden)로 센다. 지휘가 봐야 하는 줄(막힘·거절·감사 대기·모름)은 나이와 무관하게 남긴다.

import (
	"strings"
	"time"

	"herdr-tools/internal/mergerstate"
)

// Hidden: 기본 출력이 숨긴 개수(json hidden, --all이면 null)
type Hidden struct {
	Lanes  int `json:"lanes"`
	Watch  int `json:"watch"`
	Deploy int `json:"deploy"`
}

// DeployNotTarget: 배포 기록에 건너뜀만 있는 기계의 까닭(대상 아님)
const DeployNotTarget = "대상 아님(배포에서 건너뜀만)"

// Finished: 끝난 레인 — 끝났고(Ended) 터미널이 살아 있지 않다(Open이면 정리 중). 단계 글·마지막 사건으로 짐작하지 않는다
func Finished(l Lane) bool {
	return !l.Open && Ended(l)
}

// Ended: 대기열에서 끝난 줄 — 모으는 쪽(hc-fill state)이 대기열 줄의 끝 칸(hc-fill rowend.go — run 바퀴가 끝을 안 자리에서 한 번 적는다)으로
// 정한 Done 하나(2026-12-01 ht-row-end-state: 단계 글·마지막 사건·착지 표식으로 화면마다 따로 짐작해 같은 레인이 화면마다 달랐다 — 이 자리를
// 다섯 번 넘게 고쳤다). 터미널이 살아 있는지(또는 끊긴 기계라 모르는지)는 보지 않는다 — 「같은 단계에 오래」는 이 줄을 안 낸다
// (ht-advise-noise, 2026-11-28). Finished와 한 정의
func Ended(l Lane) bool {
	return l.Done
}

// Trim: 기본 출력. 끝난 레인은 마지막 사건이 doneMin분 안이면 남기고(나이 모름도 남김 — 오래됐다고 말할 수 없다), 안 도는 감시와
// 배포 대상 아닌 기계는 센다. s는 바꾸지 않는다
func Trim(s State, doneMin int) State {
	h := &Hidden{}
	t := s
	t.Lanes = []Lane{}
	for _, l := range s.Lanes {
		if Finished(l) && l.StageAgeS != nil && *l.StageAgeS > doneMin*60 {
			h.Lanes++
			continue
		}
		t.Lanes = append(t.Lanes, l)
	}
	t.Watch = []Watch{}
	t.goneWatch = append([]Watch(nil), s.goneWatch...) // 두 번 추려도 남는다
	for _, w := range s.Watch {
		if w.Alive != nil && !*w.Alive {
			h.Watch++
			t.goneWatch = append(t.goneWatch, w) // 출력에선 숨겨도 손댈 것 「감시 안 돎」은 본다(advise-fixes)
			continue
		}
		t.Watch = append(t.Watch, w)
	}
	t.Deploy = []Deploy{}
	for _, d := range s.Deploy {
		if d.Why == DeployNotTarget {
			h.Deploy++
			continue
		}
		t.Deploy = append(t.Deploy, d)
	}
	t.Hidden = h
	return t
}

// JournalFacts: 병합기 일지(이력 — 통계)에서 읽은 것. VerifyS nil = 시작·끝이 적힌 착지 없음. 지금 상태 판정 재료가 아니다(병합기
// 기록 internal/mergerstate가 맡는다 — ht-merger-state-record)
type JournalFacts struct {
	VerifyS                   *float64
	Lands, Skipped, Delegated int
}

// MergeJournal: 병합기 일지 줄(hc-merger result.go jrec의 12칸) → 최근 n번 착지(후보 SHA로 묶음, 「이미 … 에 있음」
// 정리는 뺌 — hc-merger whySummary와 같은 셈) 수·그중 미리 검증 그대로 착지 수(mergerstate.PreVerified)·마지막 착지의 착지 시간(시작 → 끝, 검증 포함), 최근 n번 검증 맡김
// (추측 기다림 줄, 시작·까닭이 같으면 한 번). keep(레인)이 false인 줄은 보지 않는다
func MergeJournal(lines []string, n int, keep func(lane string) bool) JournalFacts {
	var f JournalFacts
	type land struct {
		skip bool
		sec  *float64
	}
	var ls []land
	seen := map[string]bool{}
	type wait struct{ t0, why string }
	waits := 0
	wseen := map[wait]bool{}
	from := LandFrom(lines, n, keep)
	for i, l := range lines {
		c := strings.Split(l, "\t")
		if len(c) < 12 || !keep(c[2]) {
			continue
		}
		switch {
		case c[9] == "추측 기다림" && strings.Contains(c[11], ", 검증 맡김(") && i > from:
			if w := (wait{c[7], c[11]}); !wseen[w] {
				wseen[w] = true
				waits++
			}
		case c[9] == "착지" && !seen[c[10]] && !(strings.Contains(c[11], "이미 ") && strings.Contains(c[11], " 에 있음")):
			seen[c[10]] = true
			x := land{skip: mergerstate.PreVerified(c[11])} // 「미리 검증한 판 그대로 착지」(옛 글 「검증 건너뜀」도)
			t0, e0 := time.Parse(time.RFC3339, c[7])
			t1, e1 := time.Parse(time.RFC3339, c[8])
			if e0 == nil && e1 == nil {
				v := t1.Sub(t0).Seconds()
				x.sec = &v
			}
			ls = append(ls, x)
		}
	}
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	f.Lands = len(ls)
	for _, x := range ls {
		if x.skip {
			f.Skipped++
		}
	}
	if len(ls) > 0 {
		f.VerifyS = ls[len(ls)-1].sec
	}
	f.Delegated = waits
	return f
}

// LandFrom <일지 줄> <N> <keep>: 최근 N번 착지(후보 SHA로 묶음, 「이미 … 에 있음」 뺌 — MergeJournal·hc-merger whySummary와 같은 셈)
// 바로 앞 착지의 줄 번호 — 그 뒤 줄만 「최근 N번 동안」이다. 착지가 N번 이하면 -1(모두). 맡김·얼림 수를 그 동안만 센다(재감사 병합기
// 낮음 7 — 「착지 20번·얼림 41」은 일지 전체를 센 것이었다)
func LandFrom(lines []string, n int, keep func(string) bool) int {
	var at []int
	seen := map[string]bool{}
	for i, l := range lines {
		c := strings.Split(l, "\t")
		if len(c) >= 12 && keep(c[2]) && c[9] == "착지" && !seen[c[10]] && !(strings.Contains(c[11], "이미 ") && strings.Contains(c[11], " 에 있음")) {
			seen[c[10]] = true
			at = append(at, i)
		}
	}
	if len(at) <= n {
		return -1
	}
	return at[len(at)-n-1]
}
