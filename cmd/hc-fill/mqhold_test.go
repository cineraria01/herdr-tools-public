package main

import (
	"testing"
	"time"
)

// 병합 쪽 풀이 때문에 착지를 미룬 제출(병합기 기록 holds)은 status·state 레인 줄 덧말에 그 까닭 한 줄 — 도는 묶음 덧말이 앞선다
// (ht-merger-resolve-hold). 미룬 레인은 「맨 앞이 도는 묶음」이 아니다(착지 예상에서 지난 시간을 빼지 않는다)
func TestMqBatchHolds(t *testing.T) {
	rec := `{"v":1,"machine":"box","phase":"spec-wait","phase_since":1,"members":["ln-a"],"waits":[{"machine":"w1","addr":"t1","role":"추측","at":1}],` +
		`"holds":{"ln-b":"착지 미룸 — 병합 쪽 풀이 중인 ln-x의 충돌 파일(c.txt)을 고친다 · 그 풀이가 끝나면 차례대로","ln-a":"묶음 덧말이 앞선다"}}`
	x := maRow{P: "app", M: "box", St: "alive", K: "2", Rec: rec}
	o := mqBatch(x, time.Unix(61, 0))
	if o["ln-b"] != "착지 미룸 — 병합 쪽 풀이 중인 ln-x의 충돌 파일(c.txt)을 고친다 · 그 풀이가 끝나면 차례대로" {
		t.Errorf("미룬 레인 덧말: %q", o["ln-b"])
	}
	if o["ln-a"] != "묶음 검증 중 w1 1분째 · 맨 앞 1분째" {
		t.Errorf("도는 묶음 덧말이 앞선다: %q", o["ln-a"])
	}
	if !mqHeld(x, "ln-b") || mqHeld(x, "ln-c") {
		t.Error("mqHeld: holds에 있는 레인만")
	}
	if s := stStage(stIn{State: "up", Pos: 2, Batch: o["ln-b"]}); s != "제출됨(병합기 줄 2번째 · "+o["ln-b"]+")" {
		t.Errorf("단계 글: %s", s)
	}
}
