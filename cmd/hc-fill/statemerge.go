package main

// state의 병합 줄 칸(2026-11-24 ops-state-trim → 2026-11-26 ht-merger-state-record → 2026-11-30 ht-merger-record-one): 지금 상태(단계·
// 마지막 진행·기다리는 대상·착지)와 이력(최근 검증 시간·건너뜀·맡김 수)을 모두 병합기 기록 한 장에서만 읽는다(mergerrec.go — run 바퀴가
// hc-merger --state로 받아 둔 것, 병합기가 어느 기계든 같은 길). 이력은 병합기가 그 기계 일지에서 자기 줄로 만든 요약(기록의 hist)이다 —
// 이 기계 일지 파일은 읽지 않는다(병합기가 다른 기계로 옮기면 묵은 이 기계 일지를 지금 값처럼 냈다).

import (
	"cmp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/opsstate"
)

// stateMergeHist: 병합 줄 하나를 채우는 함수 — 지금 상태(stateRec)와 이력(기록의 일지 요약). 기록이 없으면 까닭은 stateRec가 싣고, 기록은
// 있는데 요약이 없거나(옛 판 hc-merger) 일지를 못 읽었으면 그 까닭을 덧붙인다(수는 nil — 모름)
func stateMergeHist(terms []hcjson.Terminal, termsOK bool) func(g *opsstate.MergeLine, x maRow, now time.Time) {
	return func(g *opsstate.MergeLine, x maRow, now time.Time) {
		stateRec(g, x, terms, termsOK, now)
		if _, ok := maRecOf(x); !ok {
			return
		}
		h, why := maHist(x)
		if h == nil {
			g.Why = strings.TrimPrefix(g.Why+" · 검증 시간·건너뜀 이력 모름("+why+")", " · ")
			return
		}
		g.Lands, g.Skipped, g.Delegated = ptrI(h.Lands), ptrI(h.Skipped), ptrI(h.Delegated)
		g.RecentVerifyS, g.SpecMiss = h.VerifyS, h.SpecMiss // spec_miss: 옛 판 hc-merger 요약엔 없다(nil — merge-spec-miss 안 냄)
		if h.Lands > 0 {
			g.SkipRatio = ptrF(float64(h.Skipped) / float64(h.Lands))
		}
		if h.Old > 0 {
			g.Why = strings.TrimPrefix(g.Why+" · 이력에서 누구 것인지 모르는 옛 일지 줄 "+strconv.Itoa(h.Old)+"개 뺌(병합기 기계 "+cmp.Or(dash0(x.M), "모름")+" — 후보 커밋 없음·같은 큐·레인 줄 없음)", " · ")
		}
	}
}
