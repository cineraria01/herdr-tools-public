package main

// ht-audit-fix-1212 N1 L3: 「연결 안 됨·다시 닿음」은 전역 대표(reps[0]) 한 명의 watch만 찍는다. 옛 판은 (가) 조용한 watch가 실제 발송과 상관없이
// 알린 것으로 기억해, 대표가 못 보낸 채 그 watch가 대표가 되면 다시 안 알렸고 (나) 대표의 hc send가 계속 실패하면 넘김이 없었다.
// 이제 조용한 watch는 공용 보냄 기록(대표가 실제로 적은 표식)을 그대로 따르고, 대표가 alert_escalate_min(기본 30분) 넘게 안 적은 기계는 차례의
// 다음 한 명이 알린다(판단 필요의 놓침 막기와 같은 규칙)

import (
	"os"
	"strings"
	"testing"
	"time"
)

func n1UnreachEv(k *cwdKit, me string, reps ...string) *ev {
	ed := k.d + "/st/hc-lane"
	return &ev{ec: "watch", ed: ed, wto: me, wsf: ed + "/sent", ems: []string{"m2"}, rdwhy: map[string]string{},
		reps: map[string][]string{"": reps}}
}

func TestN1UnreachHandover(t *testing.T) {
	k := newCwdKit(t)
	k.n1Coord("tb", 200, "/", false)
	unreachWait = map[string]time.Time{}
	t.Cleanup(func() { unreachWait = map[string]time.Time{} })
	sent := k.d + "/st/hc-lane/sent"
	// (가) tb는 조용함(대표 ta) — ta가 알리지 못함(표식 없음). tb의 기억에 m1이 「알림」으로 남으면 안 된다
	e := n1UnreachEv(k, "tb", "ta", "tb")
	told := e.unreachRound(map[string]string{}, []string{"m1"})
	if _, ok := told["m1"]; ok {
		t.Errorf("조용한 watch가 보내지도 않은 기계를 알린 것으로 기억함: %v", told)
	}
	if b, _ := os.ReadFile(sent); strings.Contains(string(b), "m1") {
		t.Errorf("상한 전에는 조용한 watch가 표식을 쓰지 않는다: %q", b)
	}
	// tb가 대표가 됨(ta 끝남) → 아직 아무도 안 알린 m1을 알린다
	e2 := n1UnreachEv(k, "tb", "tb")
	told = e2.unreachRound(told, []string{"m1"})
	if b, _ := os.ReadFile(sent); !strings.Contains(string(b), unreachMark+tab+"m1") || told["m1"] != unreachMark {
		t.Errorf("대표가 된 tb가 m1을 알려야: %q %v", b, told)
	}
	// 대표 ta가 이미 알렸으면(표식 있음) 조용한 tb는 그대로 따른다(다시 안 알림)
	os.WriteFile(sent, []byte(unreachMark+tab+"m3\n"), 0o644)
	e3 := n1UnreachEv(k, "tb", "ta", "tb")
	told = e3.unreachRound(map[string]string{}, []string{"m3"})
	if told["m3"] != unreachMark || strings.Count(mustRead(t, sent), "m3") != 1 {
		t.Errorf("대표가 적은 표식을 따른다: %v %q", told, mustRead(t, sent))
	}
	// (나) 대표 ta가 m4를 상한(30분) 넘게 안 적음 → 차례의 다음 tb가 알린다. 차례 밖(tc)은 안 알린다
	unreachWait["m4"+tab+unreachMark] = time.Now().Add(-31 * time.Minute)
	e4 := n1UnreachEv(k, "tc", "ta", "tb", "tc")
	e4.unreachRound(map[string]string{}, []string{"m4"})
	if strings.Contains(mustRead(t, sent), "m4") {
		t.Error("차례의 다음이 아닌 watch가 넘겨받음")
	}
	e5 := n1UnreachEv(k, "tb", "ta", "tb", "tc")
	e5.unreachRound(map[string]string{}, []string{"m4"})
	if !strings.Contains(mustRead(t, sent), unreachMark+tab+"m4") {
		t.Errorf("대표가 30분 넘게 안 적은 m4를 다음 tb가 알려야: %q", mustRead(t, sent))
	}
}
