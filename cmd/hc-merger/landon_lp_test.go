package main

import "testing"

// 결함 e2c4e51e: landFirst가 채운 착지 실행 기계 선점(m.lp)은 그 바퀴의 landExec가 쓰는 값이다 — 착지 없는 바퀴(맨 앞 기다림·반송·줄이기·
// 착지 중 바퀴·착지 준비 실패) 뒤에 남으면 다음에 고르지 않는 바퀴의 landExec가 지난 선점(그때의 기계·까닭)을 다시 썼다. 고르는 바퀴의
// 시작(landFirst)이 먼저 비우고, landExec는 어느 길로 가든 꺼내며 비운다
func TestLandFirstClearsStaleChoice(t *testing.T) {
	m := &M{}
	m.lp = landChoice{set: true, why: "지난 바퀴", ev: true}
	m.lp.v.Machine = "w-old"
	busy := map[string]bool{}
	m.landFirst(&specCtx{}, nil, busy, frontFail{}, true) // 이 바퀴는 고를 것이 없다(맨 앞 없음)
	if m.lp != (landChoice{}) {
		t.Fatalf("고를 것이 없는 바퀴 뒤 지난 선점이 남았다: %+v", m.lp)
	}
	if busy["w-old"] {
		t.Fatal("지난 선점 기계를 이 바퀴 busy에 적었다")
	}
}

func TestLandTakeClears(t *testing.T) {
	m := &M{}
	m.lp = landChoice{set: true, why: "이 바퀴"}
	m.lp.v.Machine = "w1"
	if got := m.lpTake(); !got.set || got.v.Machine != "w1" {
		t.Fatalf("꺼낸 값: %+v", got)
	}
	if m.lp != (landChoice{}) {
		t.Fatalf("꺼낸 뒤 비워야: %+v", m.lp)
	}
}
