package mergerstate

import (
	"strings"
	"testing"
)

// ht-smalls-1203 ⑧(b): 「첫 실패 모름」의 까닭 둘 — 기록을 못 읽음 · 읽었는데 시험 줄 꼴이 아님. 일지 줄 글과 요약(Unread)이 가른다
func TestSpecMissUnknownWhy(t *testing.T) {
	if got := SpecMissLine("0123abcd", "v1", "", false); got != "추측 0123abcd(v1) 실패, 첫 실패 모름(기록 못 읽음)" {
		t.Errorf("못 읽음: %q", got)
	}
	if got := SpecMissLine("0123abcd", "v1", "", true); got != "추측 0123abcd(v1) 실패, 첫 실패 모름(시험 줄 꼴 아님)" {
		t.Errorf("꼴 아님: %q", got)
	}
	line := func(q, lane, sha string, read bool) []string {
		return []string{smj(q, lane, SpecMissTag, "-", SpecMissLine("0123abcd", "v1", "", read)+" — 구성원 "+lane),
			smj(q, lane, "착지", sha, "병합기 착지, 직접 검증(추측 실패) — 제출 x")}
	}
	old := []string{smj("1-o", "o", SpecMissTag, "-", "추측 0123abcd(v1) 실패, 첫 실패 모름 — 구성원 o"), // 옛 판 줄(까닭 없음)
		smj("1-o", "o", "착지", "s0", "병합기 착지, 직접 검증(추측 실패) — 제출 x")}
	ls := append(append(old, line("1-a", "a", "s1", false)...), line("1-b", "b", "s2", true)...)
	if g := SpecMissOf(ls); g.Run != 3 || g.Unread != 1 || g.NotTest != 1 || strings.Join(g.Tests, "|") != "||" {
		t.Fatalf("요약: %+v", g)
	}
}
