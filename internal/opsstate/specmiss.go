package opsstate

// 미리 검증만 계속 짐(ht-spec-miss-alert, 2026-12-02 — docs/ops/advise.md merge-spec-miss): 한 저장소의 추측 검증 46건이 모두 같은 시험에서
// 졌는데 병합기가 착지마다 직접 검증으로 통과시켜 착지가 10~25분씩 늦었고, 9시간 넘게 advise·운영 사건 어디에도 안 나왔다.
// 추측 실패 → 직접 통과가 이어지는 것은 추측이 착지 검증과 다른 것을 재고 있다는 표시다(진짜 결함이면 직접 검증도 진다).
// 재료는 병합기 일지 요약의 spec_miss 하나(MergeLine.SpecMiss — 병합기가 자기 일지에서 센다, mergerstate.SpecMissOf)

import (
	"fmt"
	"strings"
)

// specMissItem: 병합 줄 하나의 「미리 검증만 계속 짐」 — 이어진 착지가 손잡이 advise_spec_miss(th.SpecMiss) 이상일 때. 요약 모름(nil)·끔(0)은 없음
func specMissItem(m MergeLine, th Thresholds) (Item, bool) {
	x := m.SpecMiss
	if th.SpecMiss <= 0 || x == nil || x.Run < th.SpecMiss {
		return Item{}, false
	}
	var tests []string
	known := 0
	for _, t := range x.Tests {
		if t != "" {
			known++
			if !has(tests, t) {
				tests = append(tests, t)
			}
		}
	}
	// 모름이 섞이면 아는 수를 함께 — 「모름·X·모름」을 「같은 시험 X」로 단정하지 않는다(ht-smalls-1203)
	part := ""
	if known < len(x.Tests) {
		part = fmt.Sprintf("(%d건 가운데 %d건만 앎)", len(x.Tests), known)
	}
	why := fmt.Sprintf("기록 못 읽음 %d · 시험 줄 꼴 아님 %d", x.Unread, x.NotTest)
	if old := len(x.Tests) - known - x.Unread - x.NotTest; old > 0 {
		why += fmt.Sprintf(" · 까닭 없는 옛 판 줄 %d", old)
	}
	ev := "첫 실패 시험 모름(" + why + ")"
	switch {
	case len(tests) == 1 && part == "":
		ev = "같은 시험 「" + tests[0] + "」 — 환경 차이 의심(추측과 착지 검증의 환경·작업 트리 견주기)"
	case len(tests) == 1:
		ev = "같은 시험 「" + tests[0] + "」" + part + " — 모름이 섞여 단정 못 함(hc-fill merger why로 나머지 첫 실패를 본다)"
	case len(tests) > 1:
		ev = "시험이 다름(「" + strings.Join(tests, "」·「") + "」)" + part + " — 저장소 시험 흔들림·검증 기계 차이도 볼 것"
	}
	ev += fmt.Sprintf(" · 최근 착지 %s(병합기 일지)", strings.Join(x.Lanes, ", "))
	return Item{Key: "merge-spec-miss:" + m.Project, Kind: "merge-spec-miss",
		What:     fmt.Sprintf("미리 검증만 계속 짐 — %s 최근 %d건 추측 실패 → 직접 검증 통과", m.Project, x.Run),
		Evidence: ev,
		Cost:     "착지마다 추측 검증을 버리고 병합기가 직접 검증을 다시 돌려 그만큼 착지가 늦는다(추측 결과를 한 번도 못 쓴다)",
		Next:     []string{"hc-fill merger why", "hc-lane logs"}, Sure: SureJudge}, true
}
