package main

import (
	"strings"
	"testing"
)

// 재감사 병합기 낮음 6: 병합기 기계가 안 닿으면(줄 상태 unknown·까닭 「기계 연결 안 됨」) 착지 예상 까닭이 그 줄의 까닭을 안 쓰고
// 「병합기 기록 없음 — 병합기가 안 돌거나 …」였다. 살아 있지 않은 줄은 그 줄의 까닭을, 안 돎은 안 돎이라고
func TestMaHistWhyUnreach(t *testing.T) {
	for _, c := range []struct {
		x    maRow
		want string
	}{
		{maRow{P: "app", M: "box", St: "unknown", Why: "기계 연결 안 됨"}, "병합기 상태 모름(기계 연결 안 됨)"},
		{maRow{P: "app", M: "box", St: "gone"}, "병합기가 안 돎"},
		{maRow{P: "app", M: "box", St: "alive", RecWhy: "모름(병합기 기록 못 읽음 — 종료 1)"}, "병합기 기록 못 읽음 — 종료 1"},
		{maRow{P: "app", M: "box", St: "alive"}, "병합기 기록 없음 — run 바퀴가 아직 안 읽음"},
	} {
		if h, why := maHist(c.x); h != nil || !strings.Contains(why, c.want) {
			t.Errorf("%s/%q: %q (바람 %q)", c.x.St, c.x.Why, why, c.want)
		}
	}
}
