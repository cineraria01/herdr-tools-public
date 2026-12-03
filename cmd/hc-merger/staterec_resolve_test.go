//go:build !windows

package main

// ht-merge-stall-words(2026-12-03 10:55 실물): 병합기가 충돌 풀이 → 풀이 감사를 하는 동안 기록이 「idle 줄 빔」·진행 없음이라 hc-fill이
// 「병합 줄이 안 움직임 … 단계 줄 빔 16분째」로 알렸다(풀이 중인 제출은 바퀴 줄에서 빠진다 — resolveTick). 풀이가 돌면 단계 resolve,
// 까닭은 지금 하는 일(「충돌 풀이 중(<레인>)」·「풀이 감사 중(<레인>)」), 단계 시작은 그 걸음을 띄운 때, 진행은 걸음이 상한(resolve_max)
// 안이고 에이전트가 멈추지 않았을 때. 멈춘 에이전트(resolve_stuck분 blocked)는 hold 「사람 확인 기다림」 — 진행이 아니다.

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/mergerstate"
)

// backdate: 그 풀이 걸음을 띄운 때를 s초 앞으로(상태 파일 st의 t0)
func (r *rfx) backdate(t *testing.T, q string, s int64) int64 {
	t.Helper()
	st, ok := loadR(r.rdir(q))
	if !ok {
		t.Fatalf("풀이 상태가 없다: %s", r.rdir(q))
	}
	st.t0 -= s
	if err := st.save(); err != nil {
		t.Fatal(err)
	}
	return st.t0
}

// roundsEnd: roundMain처럼 바퀴 뒤 바퀴 끝 기록(stEnd)까지 — rfx.rounds는 round만 부른다
func (r *rfx) roundsEnd(n int) {
	for i := 0; i < n; i++ {
		m := r.merger()
		m.round()
		rc := 0
		switch {
		case m.mq != "":
			rc = 76
		case m.mer:
			rc = 75
		}
		m.stEnd(rc)
	}
}

func (r *rfx) rec(t *testing.T) mergerstate.Rec {
	t.Helper()
	rec, err := mergerstate.Read(r.clone + "/.git/hc-merger")
	if err != nil {
		t.Fatalf("기록: %v", err)
	}
	return rec
}

// ① 충돌 풀이 중 20분 — 단계 resolve·「충돌 풀이 중(cx)」·단계 시작 = 띄운 때·진행 방금(바퀴마다), 기다리는 대상 = 그 에이전트
func TestStateRecResolving(t *testing.T) {
	r, q := resolveFx(t, "none", "")
	os.WriteFile(os.Getenv("HCFAKE")+"/get", []byte(hcGetJSON("box:t-merge-cx", "working")), 0o666)
	r.roundsEnd(2)
	t0 := r.backdate(t, q, 20*60)
	r.roundsEnd(1)
	rec := r.rec(t)
	if rec.Phase != mergerstate.Resolve || rec.Why != "충돌 풀이 중(cx)" || rec.Since != t0 || time.Now().Unix()-rec.Progress > 5 {
		t.Fatalf("① 풀이 중 기록: %+v", rec)
	}
	if len(rec.Waits) != 1 || rec.Waits[0].Role != "풀이" || rec.Waits[0].Addr != "box:t-merge-cx" || rec.Waits[0].At != t0 || rec.Waits[0].Hold != "" {
		t.Fatalf("① 기다리는 대상: %+v", rec.Waits)
	}
	// 같은 단계로 바퀴가 또 돌아도 진행(걸음이 상한 안 — 일하는 중)
	p := rec.Progress
	time.Sleep(1100 * time.Millisecond)
	r.roundsEnd(1)
	if rec2 := r.rec(t); rec2.Progress <= p || rec2.Since != t0 {
		t.Fatalf("① 이어진 풀이도 진행: 앞 %+v 뒤 %+v", rec, rec2)
	}
	// 사람 확인 창에서 멈춤(resolve_stuck분 넘게 blocked) — 진행 아님, hold 사람 확인 기다림(멈춤 사건이 사람 할 일로 감)
	os.WriteFile(os.Getenv("HCFAKE")+"/get", []byte(hcGetJSON("box:t-merge-cx", "blocked")), 0o666)
	os.WriteFile(r.rdir(q)+"/stuck", []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-240, 10)+" 0\n"), 0o666)
	time.Sleep(1100 * time.Millisecond)
	r.roundsEnd(1)
	p = r.rec(t).Progress
	time.Sleep(1100 * time.Millisecond)
	r.roundsEnd(1)
	rec3 := r.rec(t)
	if rec3.Phase != mergerstate.Resolve || rec3.Progress != p || len(rec3.Waits) != 1 || rec3.Waits[0].Hold != mergerstate.HoldHuman ||
		!strings.Contains(rec3.Why, "풀이 에이전트 멈춤") || !strings.Contains(rec3.Why, mergerstate.HoldHuman) {
		t.Fatalf("멈춘 풀이 에이전트: %+v", rec3)
	}
	// 풀리면(working) hold가 사라지고 다시 진행
	os.WriteFile(os.Getenv("HCFAKE")+"/get", []byte(hcGetJSON("box:t-merge-cx", "working")), 0o666)
	time.Sleep(1100 * time.Millisecond)
	r.roundsEnd(1)
	if rec4 := r.rec(t); rec4.Waits[0].Hold != "" || rec4.Progress <= p || rec4.Why != "충돌 풀이 중(cx)" {
		t.Fatalf("풀린 풀이 에이전트: %+v", rec4)
	}
}

// ② 풀이 감사 중 — 「풀이 감사 중(cx)」, 단계 시작은 감사를 띄운 때(풀이 걸음의 시작이 아님), 역할 풀이 감사
func TestStateRecResolveAudit(t *testing.T) {
	r, q := resolveFx(t, "ok", "none")
	os.WriteFile(os.Getenv("HCFAKE")+"/get", []byte(hcGetJSON("box:t-audit-merge-cx", "working")), 0o666)
	r.roundsEnd(3)
	st, ok := loadR(r.rdir(q))
	if !ok || st.phase != "audit" {
		t.Fatalf("풀이 감사 단계여야: %+v", st)
	}
	t0 := r.backdate(t, q, 20*60)
	r.roundsEnd(1)
	rec := r.rec(t)
	if rec.Phase != mergerstate.Resolve || rec.Why != "풀이 감사 중(cx)" || rec.Since != t0 || time.Now().Unix()-rec.Progress > 5 ||
		len(rec.Waits) != 1 || rec.Waits[0].Role != "풀이 감사" || rec.Waits[0].Addr != "box:t-audit-merge-cx" {
		t.Fatalf("② 풀이 감사 기록: %+v", rec)
	}
}

// ③ 풀이가 끝나 다시 넣고 착지하면 resolve가 아니다(줄 빔)
func TestStateRecResolveDone(t *testing.T) {
	r, _ := resolveFx(t, "ok", "pass")
	r.roundsEnd(6)
	if rec := r.rec(t); rec.Phase == mergerstate.Resolve {
		t.Fatalf("③ 풀이가 끝났는데 resolve: %+v", rec)
	}
}

// 감사 atpg6zs M-1: 풀이 중에 바퀴가 풀이를 살피기 전에 끝남(원격 못 읽음) — 「충돌 풀이 중」·진행이 아니라 기존 쉼 갈래, 진행 멎음
func TestStateRecResolveEarlyEnd(t *testing.T) {
	r, _ := resolveFx(t, "none", "")
	os.WriteFile(os.Getenv("HCFAKE")+"/get", []byte(hcGetJSON("box:t-merge-cx", "working")), 0o666)
	r.roundsEnd(2)
	if err := os.Rename(r.origin, r.origin+".gone"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	r.roundsEnd(1)
	rec := r.rec(t)
	if rec.Phase == mergerstate.Resolve || !strings.Contains(rec.Why, "원격") {
		t.Fatalf("M-1 원격 못 읽은 바퀴: %+v", rec)
	}
	time.Sleep(1100 * time.Millisecond)
	r.roundsEnd(1)
	if rec2 := r.rec(t); rec2.Progress != rec.Progress {
		t.Fatalf("M-1 쉬는 바퀴가 이어져도 진행이 멎어야: 앞 %+v 뒤 %+v", rec, rec2)
	}
}

// 감사 atpg6zs L-1·L-2: 에이전트가 idle(결과 없이 쉼)·모름이면 진행 아님(까닭에 본 것), 손잡이 resolve_stuck 0이면 blocked도 진행 아님
func TestStateRecResolveIdleAgent(t *testing.T) {
	r, _ := resolveFx(t, "none", "")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "working")), 0o666)
	r.roundsEnd(2)
	for _, c := range []struct{ st, env, why string }{
		{"idle", "", "— 에이전트 idle"},
		{"", "", "— 에이전트 상태 모름"}, // 가짜 hc get 실패(파일 없음)
		{"blocked", "0", "— 에이전트 blocked(멈춤 감시 끔"},
	} {
		t.Setenv("HC_LANE_MERGER_RESOLVE_STUCK", c.env)
		os.Remove(hf + "/get")
		if c.st != "" {
			os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", c.st)), 0o666)
		}
		time.Sleep(1100 * time.Millisecond)
		r.roundsEnd(1)
		p := r.rec(t).Progress
		time.Sleep(1100 * time.Millisecond)
		r.roundsEnd(1)
		if rec := r.rec(t); rec.Phase != mergerstate.Resolve || rec.Progress != p || !strings.Contains(rec.Why, c.why) {
			t.Fatalf("%q(resolve_stuck %q): 진행 아님·까닭 %q여야: %+v", c.st, c.env, c.why, rec)
		}
	}
}

// 감사 atpg6zs L-3: 같은 기계·같은 역할의 풀이 둘 — 앞 기록의 주소는 이름(Name)이 같은 대상에만 잇는다
func TestStateRecResolveTwoSameRole(t *testing.T) {
	r, _ := resolveFx(t, "none", "")
	m := r.merger()
	w := func(a string) []mergerstate.Wait {
		return []mergerstate.Wait{{Machine: "box", Role: "풀이", Name: "merge-a", Addr: a}, {Machine: "box", Role: "풀이", Name: "merge-b"}}
	}
	m.stPhaseAt(mergerstate.Resolve, "x", w("box:t1"), true, nil, 1)
	m.stPhaseAt(mergerstate.Resolve, "x", w(""), true, nil, 1)
	if rec := r.rec(t); len(rec.Waits) != 2 || rec.Waits[0].Addr != "box:t1" || rec.Waits[1].Addr != "" {
		t.Fatalf("L-3 주소가 다른 풀이로 새면 안 된다: %+v", rec.Waits)
	}
}

// 감사 atpg7u8 L-1: 풀이 → 풀이 감사로 넘어가는 바퀴 — 끝난 풀이 에이전트(idle)의 상태로 감사 걸음을 판정하지 않는다(감사를 띄움 = 진행)
func TestStateRecResolveToAudit(t *testing.T) {
	r, q := resolveFx(t, "ok", "none")
	os.WriteFile(os.Getenv("HCFAKE")+"/get", []byte(hcGetJSON("box:t-merge-cx", "idle")), 0o666)
	r.roundsEnd(1)
	p := r.rec(t).Progress
	time.Sleep(1100 * time.Millisecond)
	r.roundsEnd(1)
	if st, ok := loadR(r.rdir(q)); !ok || st.phase != "audit" {
		t.Fatalf("이 바퀴에 풀이 감사로 넘어가야: %+v", st)
	}
	if rec := r.rec(t); rec.Phase != mergerstate.Resolve || rec.Why != "풀이 감사 중(cx)" || rec.Progress <= p {
		t.Fatalf("감사를 띄운 바퀴는 진행·까닭에 풀이 에이전트 상태 없음: 앞 진행 %d, %+v", p, rec)
	}
}
