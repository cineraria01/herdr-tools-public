package main

// ht-smalls-1201 3: 「운영 막힘 → 풀림」 셈은 한 문(gate.go)의 종류 표 그대로 — 종류마다 그 풀림 규칙(classify(x).done)으로 짝을 찾는다.
// 병합기 「맨 앞 못 맡김」(hc-merger-front:) 막힘은 열쇠 + :up이 아니라 그 맨 앞 레인의 착지로 풀린다(frontDone) — 옛 셈은 모든 운영
// 막힘을 opsKeyDone으로만 봐 늘 「안 풀림」으로 셌다. hc-upstream의 :new(소식)·:up(통과)은 막힘이 아니라 셈 밖

import (
	"strings"
	"testing"
)

// ht-smalls-1201 5: 병합기 절에 「미리 검증 그대로 착지」를 제출 전 미리 검증·제출 뒤 추측 검증·가름 없음(옛 글)으로 — 착지 한 번은
// 후보 SHA로 한 번(묶음 구성원 줄이 여럿이어도). 미리 검증 그대로 착지가 없으면 줄을 내지 않는다(옛 표 그대로)
func TestStatsPreVerifiedSplit(t *testing.T) {
	c1, c2, c3, c4 := strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("3", 40), strings.Repeat("4", 40)
	jr := []string{
		stJ("10:10", "a", "S1", "10:00", "1", "10:05", "10:10", "착지", c1, "병합기 착지, 미리 검증한 판 그대로 착지(제출 전 미리 검증 통과 0123abcd · v1)"),
		stJ("10:20", "b", "S2", "10:00", "2", "10:15", "10:20", "착지", c2, "병합기 착지(묶음 2: b+c), 미리 검증한 판 그대로 착지(제출 뒤 추측 검증 통과 4567abcd · v2)"),
		stJ("10:20", "c", "S3", "10:01", "2", "10:15", "10:20", "착지", c2, "병합기 착지(묶음 2: b+c), 미리 검증한 판 그대로 착지(제출 뒤 추측 검증 통과 4567abcd · v2)"),
		stJ("10:30", "d", "S4", "10:02", "1", "10:25", "10:30", "착지", c3, "병합기 착지, 검증 건너뜀(추측 89abcdef · v1)"),
		stJ("10:40", "e", "S5", "10:03", "1", "10:31", "10:40", "착지", c4, "병합기 착지, 직접 검증(묶음)"),
	}
	got := statsReport(nil, jr, "2026-11-22T00:00:00Z", "2026-11-23T00:00:00Z")
	if w := "\n미리 검증 그대로 착지: 3 (제출 전 미리 검증 1 · 제출 뒤 추측 검증 1 · 가름 없음 1)\n"; !strings.Contains(got, w) {
		t.Errorf("바람 %q\n%s", w, shSection(t, got, "== 병합기 검증 실행 (착지 한 번 부름 = 무거운 검증 한 번)"))
	}
	if got := statsReport(nil, jr[4:], "2026-11-22T00:00:00Z", "2026-11-23T00:00:00Z"); strings.Contains(got, "미리 검증 그대로 착지:") {
		t.Errorf("미리 검증 그대로 착지가 없으면 줄 없음:\n%s", got)
	}
}

func TestStatsOpsRestoreByGateKind(t *testing.T) {
	d := "2026-12-01"
	ev := []string{
		shE(d, "09:00", "m4", "t1", "merger", "막힘", "-", "병합기 맨 앞 lx 검증을 검증 기계에 맡기지 못해 기다린다(빈 기계 없음)", "-", "hc-merger-front:aaaaaaaa", ""),
		shE(d, "09:30", "w1", "t7", "lx", "착지", "bbbbbbbb", "main 착지", "tx@1", "-", ""),
		shE(d, "09:00", "w1", "-", "hc-upstream", "중간", "-", "새 판 v1", "-", "hc-upstream:w1:v1:new", ""),
		shE(d, "10:00", "w1", "-", "hc-upstream", "중간", "-", "실물 점검 통과(w1): v1", "-", "hc-upstream:w1:v1:up", ""),
		shE(d, "11:00", "w1", "-", "hc-disk-low", "막힘", "-", "디스크 부족", "-", "hc-disk-low:w1", ""),
		shE(d, "11:20", "w1", "-", "hc-disk-low", "중간", "-", "돌아옴", "-", "hc-disk-low:w1:up", ""),
	}
	got := statsReport(ev, nil, d+"T00:00:00Z", "2026-12-02T00:00:00Z")
	if w := "운영 막힘 → 풀림: n 2 · 중앙 20분 · 상위 10% 30분 · 안 풀림 0 · 열쇠 없음 0\n"; !strings.Contains(got, w) {
		t.Errorf("맨 앞 못 맡김은 그 레인 착지로 풀림, upstream 소식·통과는 셈 밖 — 바람 %q\n%s", w, shSection(t, got, "== 건강"))
	}
}
