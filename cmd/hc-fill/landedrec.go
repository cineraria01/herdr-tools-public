package main

// 착지 장부(2026-11-30 ht-landed-count — docs/ops/state.md landed_today): run 바퀴가 읽은 레인 사건(EV — hc-lane events, 병합기 기계
// 사건 포함)의 착지를 <DATA>/landed.tsv에 덧붙인다. state는 바퀴 기록만 읽으니(원격 호출 없음) 「오늘 착지」를 이 장부로 센다.
// 다른 기록으로 안 되는 까닭: last.tsv는 레인마다 마지막 사건이라 착지 뒤 정리됨에 덮이고, 병합기 일지는 병합기 기계에만 있고,
// 착지 표식 refs/hc-landed는 원격(ls-remote)이라 state가 못 읽는다. 사건은 바퀴마다 파일 전체를 읽으니 장부를 처음 쓰는 바퀴도
// 그 앞 착지를 함께 적는다

import (
	"fmt"
	"os"
	"strings"
	"time"

	"herdr-tools/internal/opsstate"
)

// landedFile: 착지 장부 — 머리 줄 「#read 초 까닭|-」, 줄 「레인 프로젝트|- 착지 초」(opsstate.LedgerText)
func landedFile() string { return DATA + "/landed.tsv" }

// landedTick: 이번 바퀴 사건(EV)의 착지를 장부에 더한다(dry-run은 안 씀). 프로젝트는 대기열 줄로, 사건을 다 못 읽었으면 머리 줄에 까닭
func landedTick() {
	if dry {
		return
	}
	var add []opsstate.Landed
	if !EVBAD {
		proj := map[string]string{}
		for _, r := range qRows() {
			proj[r.F(qName)] = r.F(qProj)
		}
		for _, x := range opsstate.LandedEvents(EV) {
			x.Project = proj[x.Lane]
			add = append(add, x)
		}
	}
	f := landedFile()
	if err := writeAtomic(f, opsstate.LedgerText(readLines(f), add, landedWhy(), time.Now())); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 착지 장부: %v\n", err)
	}
}

// landedWhy: 이번 바퀴에 착지 사건을 다 못 읽은 까닭(다 읽었으면 빈 값) — 사건 읽기 실패, 병합기를 켰는데 바퀴가 병합기 사건을 안 읽는
// 구성(다시 맞춤 reland_max 0·PR 거울 꺼짐 — evTick의 mgp), 병합기 큐·병합기 기계 사건을 못 읽음(relandEvOK와 같은 셈)
func landedWhy() string {
	if EVBAD {
		return "레인 사건 못 읽음(hc-lane events) — 이 바퀴 착지 모름"
	}
	var mg []string
	for _, f := range confRows("merger") {
		if len(f) >= 3 {
			mg = append(mg, f[1])
		}
	}
	switch {
	case len(mg) == 0:
		return ""
	case !relandOn() && len(prProjects()) == 0:
		return "병합기 사건을 바퀴가 안 읽음(reland_max 0·PR 거울 꺼짐) — 병합기 착지 모름"
	case !relandEvOK():
		var bad []string
		for _, p := range mg {
			if inlist(p, MQBAD) {
				bad = append(bad, "큐 "+p)
			}
		}
		unk := evUnk()
		for _, m := range fields(MGM) {
			if m != LOCAL && (!connHas(m) || has(unk, m)) {
				bad = append(bad, m)
			}
		}
		return "병합기 사건 못 읽음(" + strings.Join(bad, " ") + ") — 그 병합기 착지 모름"
	}
	return ""
}
