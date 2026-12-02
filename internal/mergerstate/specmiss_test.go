package mergerstate

import (
	"reflect"
	"strings"
	"testing"
)

// ht-spec-miss-alert: 일지에서 맨 끝 착지부터 이어진 「추측 실패 → 직접 통과」와 그 첫 실패 시험(SpecMissOf)

// smj: 일지 줄 12칸 — 큐 이름·레인·결과·후보 SHA·까닭
func smj(q, lane, res, sha, why string) string {
	return strings.Join([]string{"2026-12-02T00:00:00Z", q, lane, "-", "-", "-", "1", "-", "-", res, sha, why}, "\t")
}

const testA = "(fail) 평소: 두 레인이 서로 다른 서비스 메서드를 더하고 [12.00ms]"

// miss: 추측 실패 기록 줄 + 직접 통과 착지 한 번
func miss(q, lane, sha, test string) []string {
	return []string{
		smj(q, lane, SpecMissTag, "-", SpecMissLine("0123abcd", "v1", test, test != "")+" — 구성원 "+lane), // 빈 시험 = 기록 못 읽음
		smj(q, lane, "착지", sha, "병합기 착지, 직접 검증(추측 실패) — 제출 x"),
	}
}

func TestSpecMissOf(t *testing.T) {
	var ls []string
	ls = append(ls, smj("1-p0", "p0", "착지", "s0", "병합기 착지, 미리 검증한 판 그대로 착지(제출 뒤 추측 검증 통과 0123abcd · v1)"))
	ls = append(ls, miss("1-a", "a", "s1", testA)...)
	ls = append(ls, smj("1-n", "n", "착지", "s2", "병합기 착지, 직접 검증(추측 없음)")) // 추측 없던 착지 — 건너뜀
	ls = append(ls, miss("1-b", "b", "s3", testA)...)
	ls = append(ls, miss("1-c", "c", "s4", "")...) // 실패 기록을 못 읽음 — 시험 모름이지만 셈
	got := SpecMissOf(ls)
	want := &SpecMiss{Run: 3, Lanes: []string{"a", "b", "c"}, Tests: []string{testA, testA, ""}, Unread: 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("연속 3: %+v", got)
	}

	// 착지 스크립트 길(옆으로 뺌)도 같은 셈 · 묶음 착지는 한 번(레인 a+b)
	side := []string{
		smj("2-a", "a", SpecMissTag, "-", SpecMissLine("0123abcd", "v1", testA, true)+" — 구성원 a+b"),
		smj("2-b", "b", SpecMissTag, "-", SpecMissLine("0123abcd", "v1", testA, true)+" — 구성원 a+b"),
		smj("2-a", "a", "착지", "s9", "병합기 착지(묶음 2: a+b), 직접 검증(옆으로 뺌) — 제출 x"),
		smj("2-b", "b", "착지", "s9", "병합기 착지(묶음 2: a+b), 직접 검증(옆으로 뺌) — 제출 y"),
	}
	if g := SpecMissOf(side); g.Run != 1 || !reflect.DeepEqual(g.Lanes, []string{"a+b"}) || g.Tests[0] != testA {
		t.Fatalf("옆으로 뺌 묶음: %+v", g)
	}

	// 풀림: 추측 통과 한 번 · 직접 검증 실패(반송) 한 번
	for name, tail := range map[string]string{
		"추측 통과":       smj("3-z", "z", "착지", "s5", "병합기 착지, 미리 검증한 판 그대로 착지(검증 통과 0123abcd · v1)"),
		"직접 실패":       smj("3-z", "z", "돌려보냄", "-", "착지 실패(종료 1), 직접 검증(추측 실패)"),
		"추측 통과·검증 다시": smj("3-z", "z", "착지", "s5", "병합기 착지, 직접 검증(추측 통과 뒤 바뀐 파일 3개)"),
	} {
		if g := SpecMissOf(append(append([]string(nil), ls...), tail)); g.Run != 0 || len(g.Lanes) != 0 {
			t.Errorf("%s 뒤 풀림: %+v", name, g)
		}
	}

	// 옛 판 병합기(추측 실패 기록 줄 없음) — 거기서 끊는다(모름을 실패로 세지 않음)
	old := []string{smj("4-o", "o", "착지", "s6", "병합기 착지, 직접 검증(추측 실패) — 제출 x")}
	if g := SpecMissOf(append(old, miss("4-d", "d", "s7", testA)...)); g.Run != 1 {
		t.Fatalf("옛 줄에서 끊음: %+v", g)
	}
	if g := SpecMissOf(old); g.Run != 0 {
		t.Fatalf("옛 줄만: %+v", g)
	}
	// 일지 없음 — 0(모름 아님: 요약은 있고 착지가 없다)
	if g := SpecMissOf(nil); g == nil || g.Run != 0 {
		t.Fatalf("빈 일지: %+v", g)
	}
}

// 최근 SpecMissKeep번만 싣는다(이른 차례) · 잘린 까닭 칸(닫는 」 없음)도 시험 줄을 읽는다
func TestSpecMissKeepAndCut(t *testing.T) {
	var ls []string
	for _, l := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		ls = append(ls, miss("1-"+l, l, "s"+l, l)...)
	}
	if g := SpecMissOf(ls); g.Run != 7 || !reflect.DeepEqual(g.Lanes, []string{"c", "d", "e", "f", "g"}) || g.Tests[4] != "g" {
		t.Fatalf("최근 %d: %+v", SpecMissKeep, g)
	}
	if got := SpecMissTestOf("추측 0123abcd(v1) 실패, 첫 실패 「scripts/tests/x.test.mjs:77 잘린"); got != "scripts/tests/x.test.mjs:77 잘린" {
		t.Fatalf("잘린 줄: %q", got)
	}
	for _, read := range []bool{false, true} {
		if got := SpecMissTestOf(SpecMissLine("0123abcd", "v1", "", read) + " — 구성원 a"); got != "" {
			t.Fatalf("모름(읽음 %v): %q", read, got)
		}
	}
}
