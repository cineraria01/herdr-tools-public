package main

// ht-audit-fix-1212 N1 — M-1 사용자 판단(2026-12-12): 프로젝트가 확인된 주인 없는 소식의 원문은 그 프로젝트 지휘 몫으로만. 셋 모두 원문 0건 —
// ① 과거 등록뿐인 다른 프로젝트 지휘(지금 다른 저장소 폴더) ② 저장소 밖(홈 등)에 선 미등록 지휘 ③ 지금 폴더의 저장소 판정 실패(git 실패)·모름인
// 등록 지휘. 지정 수신 경로(레인을 그 저장소에 띄운 지휘가 저장소 밖에 섬 — 1883516e 동작)는 받는다. 판단 필요도 원문 0건(ht-isolate-1213)

import (
	"testing"
)

func TestNOneGuardThree(t *testing.T) {
	k := newCwdKit(t)
	x := k.repo("x", "https://example.com/team/other")
	k.n1Coord("ta", 100, x, false, n1P, n1X)        // ① 과거 P·지금 다른 저장소
	k.n1Coord("tb", 200, "/", false)                // ② 저장소 밖·미등록
	k.n1Coord("tc", 300, k.d+"/사라진 폴더", false, n1P) // ③ P 등록·지금 폴더 git 판정 실패(폴더 없음)
	n1Watch(t, "ta", "tb", "tc")
	if got := n1Who(k, n1Ev(n1P, "완료", "원문"), "ta", "tb", "tc"); got != "" {
		t.Errorf("원문이 보호 대상 지휘 %q 에게 감", got)
	}
	// ht-isolate-1213 사용자 확정: 판단 필요도 다른 프로젝트 지휘(전역 대표 ta)에게 안 감 — 옛 「전역 계약」을 뒤집었다
	if got := n1Who(k, n1Ev(n1P, "막힘", "막힘"), "ta", "tb", "tc"); got != "" {
		t.Errorf("판단 필요 원문이 보호 대상 지휘 %q 에게 감", got)
	}
	// 지정 수신: 그 저장소에 레인을 띄운 지휘가 지금 저장소 밖에 섬 → 받는다(s21c ④ 꼴)
	k.n1Coord("td", 400, "/", false, n1P)
	n1Watch(t, "ta", "tb", "tc", "td")
	if got := n1Who(k, n1Ev(n1P, "완료", "지정"), "ta", "tb", "tc", "td"); got != "td" {
		t.Errorf("레인을 띄운 저장소 밖 지휘 td가 받아야: %q", got)
	}
}
