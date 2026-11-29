package main

import (
	"testing"

	"herdr-tools/internal/events"
)

// ht-stats-health: 하루 건강 보고(hc-fill-health 중간)는 한 문에서 소식 — 수집 실패를 적은 글(「못 」·실패 낱말)도 소식(판단할 것 없는 기록),
// 종류 칸 없는 옛 꼴로 적혀도 도구 이름 표로 운영
func TestGateDayHealthIsNews(t *testing.T) {
	for _, l := range []string{
		"2026-11-29T00:00:00Z\tbox\t-\thc-fill-health\t중간\t-\t하루 건강(2026-11-29, 지난 1일): 착지 12건 · 한 번에 착지 73%\t-\t-\t-\t-\thf:health:2026-11-29",
		"2026-11-29T00:00:00Z\tbox\t-\thc-fill-health\t중간\t-\t하루 건강(2026-11-29, 지난 1일): 수집 못 함 — 실행기를 못 띄움(실패)\t-\t-\t-\t-\thf:health:2026-11-29\t-\tops",
	} {
		x := events.Cols(l)
		if r := classify(x); r.name != "하루 건강 보고" || r.br != brNews || !isOps(x) {
			t.Errorf("%q: %s %v 운영 %v", x.Msg, r.name, r.br, isOps(x))
		}
	}
}
