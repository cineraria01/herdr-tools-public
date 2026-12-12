package main

import (
	"os"
	"testing"
)

// ht-audit-fix-1212 작업 중 발견: 다시 쌓기의 「다시 띄움」 길(restackRelaunch)이 주차 참조를 refs/hc-restack으로 옮기는 push 뒤에 대기열
// 줄을 반송 다시 띄움 대기로 바꾸지 못하면(qset 잠금 넘김·못 읽음·크래시), 다음 바퀴부터 refs/merge-parked가 없어 stackTick이 그 줄을 다시
// 보지 않았다 — 제출은 병합기에서 빠졌는데 줄은 떠 있음 그대로 영구 정지. 기록이 relaunch이고 절이 있으면 남은 줄 바꾸기를 잇는다
func TestFixFRestackResume(t *testing.T) {
	s := skSetup(t, true)
	a := s.commit(s.base, "A: 앞 일", 1, "a")
	b := s.commit(a, "B: 뒤 일", 3, "b")
	pn := s.submit("merge-parked", "B", b, a, " verdict=a2 patch="+s.patch(a, b)+" stack=A@"+a, s.st)
	// push까지 된 상태: 주차 참조는 refs/hc-restack으로, 절은 썼고 기록은 relaunch, 줄은 아직 떠 있음(쌓임)
	s.git(s.fr, "push", "-q", "origin", b+":refs/hc-restack/"+pn, ":refs/merge-parked/"+pn, ":refs/merge-parked-meta/"+pn)
	s.row("A", "-", "up", "-")
	s.row("B", "A", "up", "stacked")
	stackPut("B", Row{"B", s.q[1].F(qRID), "A", a, s.st2q(), "relaunch", utcnow()})
	if err := os.MkdirAll(DATA+"/bounce", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(bounceFile("B"), "## 다시 쌓기 — 시험\n"); err != nil {
		t.Fatal(err)
	}
	stackTick()
	if r := qrow("B"); r.F(qState) != "wait" || r.F(qEarly) != "bounced" {
		t.Fatalf("push 뒤 멈춘 다시 띄움을 잇지 않음: %v", r)
	}
	// 기록이 relaunch가 아니면(보통 쌓인 줄) 주차 참조가 없을 때 손대지 않는다
	s2 := skSetup(t, true)
	a2 := s2.commit(s2.base, "A: 앞 일", 1, "a")
	s2.row("A", "-", "up", "-")
	s2.row("B", "A", "up", "stacked")
	stackPut("B", Row{"B", s2.q[1].F(qRID), "A", a2, s2.st2q(), "up", utcnow()})
	stackTick()
	if r := qrow("B"); r.F(qState) != "up" {
		t.Fatalf("주차 없는 보통 쌓인 줄을 바꿈: %v", r)
	}
}
