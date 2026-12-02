package opsstate

import (
	"strings"
	"testing"
)

// ht-smalls-1203 ⑧(a): 최근 착지의 첫 실패가 「모름·X·모름」이면 「같은 시험 X — 환경 차이 의심」으로 단정하지 않고 아는 수를 함께 적는다.
// (b): 모름이 모두면 까닭 둘(기록 못 읽음·시험 줄 꼴 아님)을 수로 가른다
func TestSpecMissKnownCount(t *testing.T) {
	x := kinds(Advise(smState(smRun(3, "", "X", "")), Facts{}, smth), "merge-spec-miss")
	if len(x) != 1 || !strings.Contains(x[0].Evidence, "같은 시험 「X」(3건 가운데 1건만 앎)") || strings.Contains(x[0].Evidence, "환경 차이 의심") {
		t.Fatalf("모름·X·모름: %+v", x)
	}
	u := smRun(3, "", "", "")
	u.Unread, u.NotTest = 1, 2
	x = kinds(Advise(smState(u), Facts{}, smth), "merge-spec-miss")
	if len(x) != 1 || !strings.Contains(x[0].Evidence, "첫 실패 시험 모름(기록 못 읽음 1 · 시험 줄 꼴 아님 2)") {
		t.Fatalf("모름 까닭 둘: %+v", x)
	}
}
