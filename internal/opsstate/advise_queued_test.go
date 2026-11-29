package opsstate

// 대기열이 스스로 세워 둔 정상 기다림(Lane.Wait — 모으는 쪽 한 곳이 정한다)에는 「같은 단계 오래」를 올리지 않는다.
// ht-fill-submitted-line(2026-11-26): 병합 줄에서 정상으로 기다리는 제출(병합기 살아 있음 + 큐에 있음·도는 묶음의 구성원 — merge).
// ht-held-wait-stage(2026-11-29): 선행이 아직 안 들어가 대기열이 감사 통과를 보류한 레인(pred). 기다리는 대상이 멈추면 그 대상의 항목이
// 본다. 큐에도 없고 결과도 없는 제출(잃어버림)·큐를 못 읽은 제출, 정상 기다림이 아닌 보류(사람 리뷰 등)는 지금처럼 올린다

import "testing"

func TestAdviseLongSkipsQueued(t *testing.T) {
	s := aBase()
	s.Lanes = append(s.Lanes,
		Lane{Name: "in-batch", Machine: "a", Stage: "제출됨(병합기 줄 2번째 · 묶음 검증 중 b 12분째)", StageAgeS: ip(94 * 60), Open: true, Wait: &WaitOn{Kind: WaitMerge}},
		Lane{Name: "held", Machine: "a", Stage: "감사 통과 — 선행 p2 착지 기다림", StageAgeS: ip(94 * 60), Open: true, Wait: &WaitOn{Kind: WaitPred, On: "p2"}},
		Lane{Name: "review", Machine: "a", Stage: "감사 통과 — 사람 리뷰 처리 기다림", StageAgeS: ip(94 * 60), Open: true},
		Lane{Name: "lost", Machine: "a", Stage: "제출됨(줄에서 빠짐 — 결과 기다림)", StageAgeS: ip(94 * 60), Open: true},
		Lane{Name: "unread", Machine: "a", Stage: "제출됨(병합기 줄 모름)", StageAgeS: ip(94 * 60), Open: true})
	f := Facts{Addr: map[string]string{"in-batch": "a/t1", "held": "a/t4", "review": "a/t5", "lost": "a/t2", "unread": "a/t3"}}
	got := map[string]bool{}
	for _, it := range kinds(Advise(s, f, ath), "lane-long") {
		got[it.Key] = true
	}
	if got["lane-long:in-batch"] || got["lane-long:held"] || !got["lane-long:review"] || !got["lane-long:lost"] || !got["lane-long:unread"] || len(got) != 3 {
		t.Fatalf("lane-long은 사람 리뷰 보류·잃어버린 제출·줄 모름 셋만: %v", got)
	}
}
