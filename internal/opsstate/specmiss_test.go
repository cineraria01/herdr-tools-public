package opsstate

// ht-spec-miss-alert(2026-12-02): 한 프로젝트의 최근 착지가 advise_spec_miss번 연달아 「추측 실패 → 직접 통과」면 손댈 것 merge-spec-miss
// 하나(같은 시험 이름이 근거에), 그 프로젝트 대표에게 가게 Project. 고치기 전 코드: MergeLine에 spec_miss가 없어 컴파일부터 실패
// (실제 일: 추측 46건이 모두 같은 시험에서 졌는데 9시간 넘게 아무 항목도 없었다)

import (
	"bytes"
	"strings"
	"testing"

	"herdr-tools/internal/mergerstate"
)

const smTest = "(fail) 평소: 두 레인이 서로 다른 서비스 메서드를 더하고"

var smth = Thresholds{SpecMiss: 3}

// smState: 줄이 빈 살아 있는 병합기 하나 — 요약 spec_miss가 x
func smState(x *mergerstate.SpecMiss) State {
	return State{Schema: 1, At: t0, Queue: Queue{Counts: map[string]int{}},
		Merge: []MergeLine{{Project: "p", Length: ip(0), Merger: "alive", SpecMiss: x}}}
}

func smRun(n int, tests ...string) *mergerstate.SpecMiss {
	x := &mergerstate.SpecMiss{Run: n}
	for i := range min(n, mergerstate.SpecMissKeep) {
		x.Lanes = append(x.Lanes, "l"+string(rune('a'+i)))
		t := smTest
		if i < len(tests) {
			t = tests[i]
		}
		x.Tests = append(x.Tests, t)
	}
	return x
}

func TestSpecMissItem(t *testing.T) {
	it := kinds(Advise(smState(smRun(3)), Facts{}, smth), "merge-spec-miss")
	if len(it) != 1 || it[0].Key != "merge-spec-miss:p" || it[0].Project != "p" || it[0].Sure != SureJudge {
		t.Fatalf("n번 연달아 → 항목 1(대표에게 가게 프로젝트 p): %+v", it)
	}
	if want := "미리 검증만 계속 짐 — p 최근 3건 추측 실패 → 직접 검증 통과"; it[0].What != want {
		t.Errorf("무엇: %q", it[0].What)
	}
	for _, w := range []string{"같은 시험 「" + smTest + "」", "환경 차이 의심(추측과 착지 검증의 환경·작업 트리 견주기)", "최근 착지 la, lb, lc"} {
		if !strings.Contains(it[0].Evidence, w) {
			t.Errorf("근거에 %q 없음: %s", w, it[0].Evidence)
		}
	}
	if strings.Join(it[0].Next, " · ") != "hc-fill merger why · hc-lane logs" {
		t.Errorf("다음: %v", it[0].Next)
	}
	// 연속이 늘어도 열쇠는 그대로(사건은 같은 열쇠에 되풀이 없음 — advise_every 길)
	if x := kinds(Advise(smState(smRun(9)), Facts{}, smth), "merge-spec-miss"); len(x) != 1 || x[0].Key != it[0].Key {
		t.Fatalf("연속 9: %+v", x)
	}
	// 시험이 다르면 다르다고 · 모르면 모른다고
	if x := kinds(Advise(smState(smRun(3, "A", "B", "A")), Facts{}, smth), "merge-spec-miss"); len(x) != 1 || !strings.Contains(x[0].Evidence, "시험이 다름(「A」·「B」)") {
		t.Fatalf("다른 시험: %+v", x)
	}
	if x := kinds(Advise(smState(smRun(3, "", "", "")), Facts{}, smth), "merge-spec-miss"); len(x) != 1 || !strings.Contains(x[0].Evidence, "첫 실패 시험 모름") {
		t.Fatalf("시험 모름: %+v", x)
	}
}

func TestSpecMissNoItem(t *testing.T) {
	for name, c := range map[string]struct {
		x  *mergerstate.SpecMiss
		th Thresholds
	}{
		"n−1번":                 {smRun(2), smth},
		"추측 통과로 풀림(run 0)":     {&mergerstate.SpecMiss{}, smth},
		"요약 모름(옛 판 병합기 — nil)": {nil, smth},
		"손잡이 0(끔)":             {smRun(40), Thresholds{}},
	} {
		if it := kinds(Advise(smState(c.x), Facts{}, c.th), "merge-spec-miss"); len(it) != 0 {
			t.Errorf("%s: 항목 %+v", name, it)
		}
	}
}

// 상태 한 장 json·웹 상황판(attention)·눈에 띄는 것에 기존 항목과 같은 길로 — 따로 그리지 않는다
func TestSpecMissOnBoard(t *testing.T) {
	s := smState(smRun(3))
	it := Advise(s, Facts{}, smth)
	s.Notable = Summaries(it)
	s.Attention = Attention(s, it, AttnTh{}, HandleFacts{})
	var b bytes.Buffer
	if err := JSON(&b, s); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, w := range []string{`"spec_miss":{"run":3,`, `"kind":"merge-spec-miss"`, `미리 검증만 계속 짐 — p 최근 3건`} {
		if !strings.Contains(out, w) {
			t.Errorf("상태 json에 %q 없음:\n%s", w, out)
		}
	}
	if n := Notable(s, smth); len(n) != 1 || !strings.HasPrefix(n[0], "미리 검증만 계속 짐 — p") {
		t.Errorf("눈에 띄는 것: %v", n)
	}
}
