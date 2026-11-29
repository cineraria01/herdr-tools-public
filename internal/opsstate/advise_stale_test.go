package opsstate

// ht-advise-stale(2026-11-30, 지휘 t3yx가 지난 9시간 운영 사건에서 찾음): ① 이미 답한 막힘에 lane-escalated가 또 나갔다 ② lane-long 글에
// 단계가 두 번 찍혔다(「— 감사 지적 1번째 — 감사 지적 1번째 · …」). 고치기 전 코드로는 Facts.Moving이 없어 컴파일부터, 단계 두 번으로 실패한다

import (
	"strings"
	"testing"
)

// ① 막힘 뒤 레인이 움직임(Moving — hc-fill이 지휘 지시·working·HEAD·자동 다시 맞춤으로 채움) → 없음 · 아님·모름(Moving 없음) → 지금처럼
func TestAdviseEscalatedMoving(t *testing.T) {
	s := aBase()
	s.Lanes = []Lane{{Name: "bl", Machine: "a", Stage: "막힘: 정할 것", StageAgeS: ip(180), Open: true}}
	if it := kinds(Advise(s, Facts{}, ath), "lane-escalated"); len(it) != 1 {
		t.Fatalf("움직임 모름이면 지금처럼 하나: %+v", it)
	}
	if it := kinds(Advise(s, Facts{Moving: map[string]string{"bl": "막힘 뒤 지휘 지시"}}, ath), "lane-escalated"); len(it) != 0 {
		t.Fatalf("막힘 뒤 움직이는 레인에 lane-escalated: %+v", it)
	}
	if it := kinds(Advise(s, Facts{Moving: map[string]string{"other": "x"}}, ath), "lane-escalated"); len(it) != 1 {
		t.Fatalf("다른 레인의 움직임은 상관없다: %+v", it)
	}
}

// ② lane-long 요약에 단계 글이 한 번만
func TestAdviseLongStageOnce(t *testing.T) {
	s := aBase()
	s.Lanes = []Lane{{Name: "lx", Machine: "a", Stage: "감사 지적 1번째", StageAgeS: ip(91 * 60), Open: true}}
	it := kinds(Advise(s, Facts{}, ath), "lane-long")
	if len(it) != 1 {
		t.Fatalf("lane-long 하나: %+v", it)
	}
	sum := it[0].Summary()
	if n := strings.Count(sum, "감사 지적 1번째"); n != 1 || !strings.HasPrefix(sum, "레인 lx: 같은 단계에 91분 — 감사 지적 1번째 · ") {
		t.Fatalf("단계 글 %d번: %s", n, sum)
	}
}
