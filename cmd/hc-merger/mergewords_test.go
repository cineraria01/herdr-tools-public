//go:build !windows

package main

// ht-merge-time-words(2026-12-03 사용자 「위와 비슷한 부분들 모두 조사후 수정」 — 상태 어긋남 조사 S-5·S-6): 병합기가 쓰는 글이 다른 것을
// 가리키던 자리 — 일꾼의 대기 줄 머리(옛 「부하 대기」 — 기다리는 것은 부하가 아니라 도는 검증 0), 맡길 기계가 없을 때 후보 갈래별 수(옛
// 「모두 검증 중」·「맡길 한가한 기계 없음」 한 낱말), 일지 요약의 마지막 착지 시각(옛 「마지막 착지 실행」은 직접 검증 착지만 바꿨다).

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/knob"
	"herdr-tools/internal/mergerstate"
	"herdr-tools/internal/verified"
)

// 일꾼 대기 줄 머리: 레인 검증 n(병합 검증이 함께 돌면 그 수도), 병합 검증 자리 일꾼은 병합 검증만, gates 칸 모름·못 잼
func TestBusyHold(t *testing.T) {
	for _, c := range []struct {
		i        idleInfo
		ok, gate bool
		want     string
	}{
		{idleInfo{verifies: 2, gatesKnown: true}, true, false, "검증 자리 대기(레인 검증 2)"},
		{idleInfo{verifies: 3, gates: 1, gatesKnown: true}, true, false, "검증 자리 대기(레인 검증 2 · 병합 검증 1)"},
		{idleInfo{verifies: 3, gates: 1, gatesKnown: true}, true, true, "검증 자리 대기(병합 검증 1)"},
		{idleInfo{verifies: 3}, true, false, "검증 자리 대기(검증 3)"},
		{idleInfo{}, false, false, "검증 자리 대기(못 잼)"},
	} {
		if got := busyHold(c.i, c.ok, c.gate); got != c.want || strings.Contains(got, "부하") {
			t.Errorf("%+v ok=%v gate=%v: %q, 바람 %q", c.i, c.ok, c.gate, got, c.want)
		}
	}
}

// 맡길 기계가 없을 때 후보 갈래별 수 — 병합기 기계·keep 밖은 안 셈, 이 바퀴 맡김·재지 않은 기계는 검증 중
func TestPickTally(t *testing.T) {
	rk = knob.Remote{knob.CordonPre + "c": "1"}
	t.Cleanup(func() { rk = nil })
	m := &M{}
	m.mme = "box"
	var vs []verified.Verifier
	for _, n := range []string{"box", "a", "b", "c", "d", "e", "f", "g"} {
		vs = append(vs, verified.Verifier{Machine: n})
	}
	c := &specCtx{vers: vs, idle: map[string]int{"a": idBusy, "b": idUnknown, "d": idIdle, "e": idGate, "f": idIdle}}
	got := m.pickTally(c, map[string]bool{"d": true}, map[string]bool{"f": true}, "죽음", func(n string) bool { return n != "g" })
	// a 검증 중 · b 모름 · c 격리 · d 이 바퀴 맡김(검증 중) · e 병합 검증 자리(검증 중) · f 죽음 · g keep 밖
	if got != "검증 중 3 · 모름 1 · 격리 1 · 죽음 1" {
		t.Fatalf("갈래별 수: %q", got)
	}
	if got := m.pickTally(&specCtx{vers: vs[:1]}, nil, nil, "", nil); got != "후보 0" {
		t.Fatalf("후보 없음: %q", got)
	}
	// 직접 검증 까닭 — 맡길 한가한 기계 없음만 수를 붙인다(이 바퀴 맥락 m.pc — landFirst)
	m.pc, m.pbusy = c, map[string]bool{}
	// 맡김·죽음 맵 없이 — d·f는 검증 0, g(재지 않음)는 검증 중
	if got := m.frontWhyTally(whyNoIdle); got != "맡길 한가한 기계 없음: 검증 중 3 · 모름 1 · 격리 1 · 검증 0 2" || strings.ContainsAny(got, "()") {
		t.Fatalf("직접 검증 까닭: %q", got)
	}
	if got := m.frontWhyTally("추측 없음"); got != "추측 없음" {
		t.Fatalf("다른 까닭은 그대로: %q", got)
	}
	m.pc = nil
	if got := m.frontWhyTally(whyNoIdle); got != whyNoIdle {
		t.Fatalf("맥락 없음: %q", got)
	}
}

// 일지 요약은 「맡길 한가한 기계 없음: <수>」를 까닭 하나로 묶는다(수는 바퀴마다 달라 묶음 열쇠가 아니다)
func TestWhySummaryNoIdleTally(t *testing.T) {
	at := time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC)
	ls := []string{
		hjl(at, "a", "착지", strings.Repeat("a", 40), "병합기 착지, 직접 검증(맡길 한가한 기계 없음: 검증 중 2 · 모름 1)", "", 60),
		hjl(at.Add(time.Minute), "b", "착지", strings.Repeat("b", 40), "병합기 착지, 직접 검증(맡길 한가한 기계 없음: 검증 중 1 · 격리 2)", "", 60),
		hjl(at.Add(2*time.Minute), "c", "착지", strings.Repeat("c", 40), "병합기 착지, 직접 검증(맡길 한가한 기계 없음)", "", 60),
	}
	if got := whySummary(ls, 20); !strings.Contains(got, "직접 검증 3(맡길 한가한 기계 없음 3)") {
		t.Fatalf("요약: %s", got)
	}
}

// 일지 요약의 마지막 착지 — 돌려보냄·「이미 … 에 있음」 정리는 뺀다
func TestHistLandAt(t *testing.T) {
	at := time.Date(2026, 12, 3, 2, 36, 0, 0, time.UTC)
	ls := []string{
		hjl(at, "a", "착지", strings.Repeat("a", 40), "병합기 착지, 미리 검증한 판 그대로 착지(검증 통과 0123abcd · v1)", "", 60),
		hjl(at.Add(5*time.Minute), "b", "돌려보냄", "-", "착지 실패(종료 1)", "", 60),
		hjl(at.Add(9*time.Minute), "c", "착지", strings.Repeat("c", 40), "제출이 이미 main 에 있음", "", 0),
	}
	if h := histOf(ls, whyN); h.LandAt != at.Unix() {
		t.Fatalf("마지막 착지: %d, 바람 %d", h.LandAt, at.Unix())
	}
	if h := histOf(nil, whyN); h.LandAt != 0 {
		t.Fatalf("착지 없음: %d", h.LandAt)
	}
}

// 기록: 일꾼이 쓴 대기 줄의 머리 → 그 일꾼 Wait.Hold(단계 load-wait), 재지 않은 바퀴는 잇고, 다시 재어 대기가 끝났으면 지운다
func TestStateRecHold(t *testing.T) {
	s, d, _ := frontFx(t, 100)
	s.probe = -1
	s.specTerm("v1", d[1], 0)
	wt := s.dir + "/v1.spec-wt/" + d[1][:8]
	os.WriteFile(wt+".wait", []byte(busyHold(idleInfo{verifies: 2, gatesKnown: true}, true, false)+holdSep+"v1 load=8.22 cpus=10 verifies=2 gates=0\n"), 0o666)
	s.round(1)
	r := recOf(t, s)
	if r.Phase != mergerstate.LoadWait || len(r.Waits) != 1 || r.Waits[0].Hold != "검증 자리 대기(레인 검증 2)" ||
		!strings.Contains(r.Why, "검증 자리 대기(레인 검증 2) — v1 load=8.22") || strings.Contains(r.Why, "부하 대기") {
		t.Fatalf("검증 자리 대기: %+v", r)
	}
	s.probe = 3600 // 재지 않는 바퀴 — 앞에 잰 대기를 잇는다
	time.Sleep(1100 * time.Millisecond)
	s.round(1)
	if r2 := recOf(t, s); r2.Phase != mergerstate.LoadWait || r2.Waits[0].Hold != "검증 자리 대기(레인 검증 2)" || r2.At <= r.At {
		t.Fatalf("재지 않은 바퀴: %+v", r2)
	}
	os.Remove(wt + ".wait")
	s.probe = -1
	s.round(1)
	if r3 := recOf(t, s); r3.Phase != mergerstate.SpecWait || r3.Waits[0].Hold != "" {
		t.Fatalf("대기 끝: %+v", r3)
	}
}
