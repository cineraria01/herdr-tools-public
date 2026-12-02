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

// ht-defect-dispatch: 결함 장부 하루 요약(hc-history-dispatch 중간)은 소식, 같은 이름의 막힘(위험 영역·구조 필요·결정 필요)은 운영 막힘(판단 필요)
func TestGateDefectDispatch(t *testing.T) {
	sum := events.Cols("2026-12-03T00:00:00Z\tctl\t-\thc-history-dispatch\t중간\t-\t결함 장부(2026-12-02): 새로 찾음 2 · 자동 요청 1 · 착지 0 · 결정 필요 1 · 구조 필요 0 — hc-history defect ls\t-\t-\t-\t-\thd:sum:2026-12-02\t-\tops")
	if r := classify(sum); r.name != "결함 장부 하루 요약" || r.br != brNews {
		t.Errorf("요약: %s %v", r.name, r.br)
	}
	blk := events.Cols("2026-12-03T00:00:00Z\tctl\t-\thc-history-dispatch\t막힘\t-\t결함 0123456789ab 위험 영역(병합기) — 결정 필요\t-\t-\t-\t-\thd:0123456789abcdef0123456789abcdef\t-\tops")
	if r := classify(blk); r.name != "운영 막힘" || r.br != brNow {
		t.Errorf("막힘: %s %v", r.name, r.br)
	}
}
