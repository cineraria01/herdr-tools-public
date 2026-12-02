package main

// ht-merge-time-words(2026-12-03 사용자 「위와 비슷한 부분들 모두 조사후 수정」 — 상태 어긋남 조사 S-5·S-6): 병합기 줄·레인 줄의 시간·까닭
// 글이 다른 것을 재던 자리. 고치기 전 코드로는 아래 시험이 모두 진다(바란 글이 없거나 옛 글).

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/mergerstate"
	"herdr-tools/internal/opsstate"
)

const mwNow = int64(2_000_000_000)

func mwRow(t *testing.T, r mergerstate.Rec) maRow {
	t.Helper()
	r.V = mergerstate.Version
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return maRow{P: "app", M: "box", St: "alive", K: "2", Rec: string(b)}
}

// S-5 둘째: 「묶음 검증 중 <기계> n분째」는 맨 앞이 된 때가 아니라 그 기계 검증을 띄운 때부터, 맨 앞 나이는 따로.
// 실물 02:57:42 「묶음 검증 중 <워커> 20분째」 — 앞 20분은 다른 기계, 그 기계 검증은 1분 49초째였다
func TestMergeWordsVerifyAgeFromLaunch(t *testing.T) {
	x := mwRow(t, mergerstate.Rec{At: mwNow, Phase: mergerstate.SpecWait, Since: mwNow - 1200, Members: []string{"ln-a", "ln-b"},
		Waits: []mergerstate.Wait{{Machine: "w4", Addr: "t9", Role: "추측", At: mwNow - 109}}})
	o := mqBatch(x, time.Unix(mwNow, 0))
	if want := "묶음 검증 중 w4 1분째 · 맨 앞 20분째"; o["ln-a"] != want || o["ln-b"] != want {
		t.Fatalf("덧말: %q %q, 바람 %q", o["ln-a"], o["ln-b"], want)
	}
	// 나눔 몫 둘 — 가장 먼저 띄운 몫부터, 띄운 때를 모르는 옛 기록은 나이 없이
	x = mwRow(t, mergerstate.Rec{At: mwNow, Phase: mergerstate.SpecWait, Since: mwNow - 600, Members: []string{"ln-a"},
		Waits: []mergerstate.Wait{{Machine: "w1", Role: "몫 1/2", At: mwNow - 300}, {Machine: "w2", Role: "몫 2/2", At: mwNow - 240}}})
	if o := mqBatch(x, time.Unix(mwNow, 0)); o["ln-a"] != "묶음 검증 중 w1,w2 5분째 · 맨 앞 10분째" {
		t.Fatalf("나눔: %q", o["ln-a"])
	}
	x = mwRow(t, mergerstate.Rec{At: mwNow, Phase: mergerstate.SpecWait, Since: mwNow - 600, Members: []string{"ln-a"},
		Waits: []mergerstate.Wait{{Machine: "w1", Role: "추측"}}})
	if o := mqBatch(x, time.Unix(mwNow, 0)); o["ln-a"] != "묶음 검증 중 w1 · 맨 앞 10분째" {
		t.Fatalf("띄운 때 모름: %q", o["ln-a"])
	}
}

// S-5 넷째: 맡길 기계를 기다리는 중(기다리는 일꾼 없음 — 아무 데서도 검증 안 함)이면 「검증 중」이 아니라 「검증 자리 기다림」
func TestMergeWordsSeatWait(t *testing.T) {
	x := mwRow(t, mergerstate.Rec{At: mwNow, Phase: mergerstate.SpecWait, Since: mwNow - 300, Members: []string{"ln-a"},
		Why: "추측 검증 기다림 — ln-a · 맡길 기계를 기다림"})
	if o := mqBatch(x, time.Unix(mwNow, 0)); o["ln-a"] != "묶음 검증 자리 기다림 · 맨 앞 5분째" {
		t.Fatalf("맡길 기계 기다림: %q", o["ln-a"])
	}
}

// S-6 첫째: 「— 부하 대기」는 기다리는 것이 부하가 아니라 그 기계의 도는 검증 0 — 일꾼이 쓴 머리(Wait.Hold)를 그대로.
// 옛 판 병합기 기록(Hold 없음)은 「검증 자리 대기」만
func TestMergeWordsHold(t *testing.T) {
	x := mwRow(t, mergerstate.Rec{At: mwNow, Phase: mergerstate.LoadWait, Since: mwNow - 1200, Members: []string{"ln-a"},
		Waits: []mergerstate.Wait{{Machine: "w4", Addr: "t9", Role: "추측", At: mwNow - 180, Hold: "검증 자리 대기(레인 검증 2)"}}})
	o := mqBatch(x, time.Unix(mwNow, 0))
	if o["ln-a"] != "묶음 검증 자리 대기(레인 검증 2) w4 3분째 · 맨 앞 20분째" || strings.Contains(o["ln-a"], "부하 대기") {
		t.Fatalf("검증 자리 대기: %q", o["ln-a"])
	}
	x = mwRow(t, mergerstate.Rec{At: mwNow, Phase: mergerstate.LoadWait, Since: mwNow - 1200, Members: []string{"ln-a"},
		Waits: []mergerstate.Wait{{Machine: "w4", Role: "추측", At: mwNow - 180}}})
	if o := mqBatch(x, time.Unix(mwNow, 0)); o["ln-a"] != "묶음 검증 자리 대기 w4 3분째 · 맨 앞 20분째" {
		t.Fatalf("옛 기록: %q", o["ln-a"])
	}
}

// S-5 셋째: 기록이 2바퀴(MergeRecStaleS) 넘게 묵으면 지금 시계로 늘린 나이 뒤에 「(기록 n분 전)」 — 레인 줄 덧말·status 병합기 줄.
// 실물 02:57:42 「착지 중 25분째」의 기록은 106초 묵은 것(2분 안 — 안 붙임)
func TestMergeWordsStaleRec(t *testing.T) {
	land := func(at int64) maRow {
		return mwRow(t, mergerstate.Rec{At: at, Progress: at, Phase: mergerstate.Land, Since: mwNow - 1500, Members: []string{"ln-a"},
			Holds: map[string]string{"ln-h": "착지 미룸 — 풀이 중"}})
	}
	o := mqBatch(land(mwNow-106), time.Unix(mwNow, 0))
	if o["ln-a"] != "착지 중 25분째" || o["ln-h"] != "착지 미룸 — 풀이 중" {
		t.Fatalf("106초 — 안 붙임: %q %q", o["ln-a"], o["ln-h"])
	}
	o = mqBatch(land(mwNow-300), time.Unix(mwNow, 0))
	if o["ln-a"] != "착지 중 25분째 (기록 5분 전)" || o["ln-h"] != "착지 미룸 — 풀이 중 (기록 5분 전)" {
		t.Fatalf("5분 묵음: %q %q", o["ln-a"], o["ln-h"])
	}
	if l := maRecLine(land(mwNow-300), mwNow); !strings.HasSuffix(l, " (기록 5m 전)") {
		t.Fatalf("status 병합기 줄: %q", l)
	}
	if l := maRecLine(land(mwNow-106), mwNow); strings.Contains(l, "(기록") {
		t.Fatalf("status 병합기 줄 — 안 묵음: %q", l)
	}
}

// S-5 첫째: 「마지막 착지 실행 … 전」은 직접 검증 착지의 기계 결정만 바꾼다 — 이름을 「마지막 직접 검증 착지」로, 마지막 착지 시각을 함께.
// 실물 02:44 「마지막 착지 실행 40h42m 전: <워커>(…)」 — 같은 화면에 그 저장소 착지 02:36이 있었다
func TestMergeWordsLastDirectLand(t *testing.T) {
	r := mergerstate.Rec{At: mwNow, Progress: mwNow, Phase: mergerstate.Idle, Since: mwNow, LandOn: "w2(10:01 고를 때 검증 0 · 코어당 부하 0.31)",
		LandOnAt: mwNow - 40*3600 - 42*60, Hist: &mergerstate.Hist{LandAt: mwNow - 8*60}}
	l := maRecLine(mwRow(t, r), mwNow)
	if !strings.HasSuffix(l, " · 마지막 직접 검증 착지 40h42m 전: w2(10:01 고를 때 검증 0 · 코어당 부하 0.31) · 마지막 착지 8m 전") ||
		strings.Contains(l, "착지 실행") {
		t.Fatalf("마지막 직접 검증 착지: %q", l)
	}
	r.Hist = nil // 옛 판 hc-merger(요약 없음) — 마지막 착지는 모름이라 안 적는다
	if l := maRecLine(mwRow(t, r), mwNow); !strings.HasSuffix(l, " · 마지막 직접 검증 착지 40h42m 전: w2(10:01 고를 때 검증 0 · 코어당 부하 0.31)") {
		t.Fatalf("요약 없음: %q", l)
	}
}

// S-6 셋째: 기다리는 일꾼 주소가 빈 값(병합기가 아직 못 적음 — 다시 맡긴 직후)이면 「gone」(없음)이 아니라 「?」(모름).
// 실물 02:57:42 `waits: <워커> · 주소 "" · gone` — 그 일꾼은 살아서 CPU 140%
func TestMergeWordsWaitAddrUnknown(t *testing.T) {
	x := mwRow(t, mergerstate.Rec{At: mwNow, Phase: mergerstate.SpecWait, Since: mwNow - 60, Machine: "box", Members: []string{"ln-a"},
		Waits: []mergerstate.Wait{{Machine: "w4", Role: "추측", At: mwNow - 30}, {Machine: "w5", Addr: "w5/t2", Role: "추측", At: mwNow - 30},
			{Machine: "w6", Addr: "w6/t3", Role: "추측", At: mwNow - 30}}})
	var g opsstate.MergeLine
	stateRec(&g, x, []hcjson.Terminal{{Address: "w6/t3", State: "live"}}, true, time.Unix(mwNow, 0))
	if len(g.Waits) != 3 || g.Waits[0].Live != "?" || g.Waits[1].Live != "gone" || g.Waits[2].Live != "live" {
		t.Fatalf("살아 있나: %+v", g.Waits)
	}
}
