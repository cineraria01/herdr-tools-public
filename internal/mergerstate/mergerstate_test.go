package mergerstate

// ht-merger-record-one: 한 기계의 병합기들이 함께 쓰는 일지에서 그 병합기 줄만(13칸 기록 폴더), 착지 걸린 시간, 기록 한 장의 일지 요약 왕복

import (
	"strings"
	"testing"
)

func jl(c ...string) string { return strings.Join(c, "\t") }

func TestMine(t *testing.T) {
	base := []string{"2026-11-30T00:10:00Z", "q", "a", "i", "-", "-", "1", "-", "-", "착지", "c", "w"}
	mine := jl(append(append([]string{}, base...), "/a/.git/hc-merger")...)
	other := jl(append(append([]string{}, base...), "/b/.git/hc-merger")...)
	old := jl(base...)
	short := "깨진 줄"
	ls := []string{mine, other, old, short}
	if o, n := Mine(ls, "/a/.git/hc-merger", false, nil); len(o) != 1 || o[0] != mine || n != 1 {
		t.Errorf("여럿: %q 옛 %d", o, n)
	}
	if o, n := Mine(ls, "/a/.git/hc-merger", true, nil); len(o) != 2 || o[1] != old || n != 0 {
		t.Errorf("하나: %q 옛 %d", o, n)
	}
	if LineAt(mine) != 1795997400 || LineAt(short) != 0 {
		t.Errorf("LineAt %d %d", LineAt(mine), LineAt(short))
	}
}

// 재감사 병합기 낮음 1·2(겹침-2): 클론 칸 없는 옛 줄을 병합기가 여럿이면 모두 빼서 그 뒤 착지가 없는 병합기가 「최근 착지 0번」, 하나면 남의
// 저장소 줄까지 셌다. 옛 줄은 후보 SHA가 그 병합기 클론에 있는지로 가르고, SHA 없는 줄(돌려보냄 등)은 같은 큐 이름·레인의 내 줄이 있으면 내 것.
// 끝내 모르는 줄만 「옛 줄 뺌」으로 센다. 클론을 못 보면(nil) 지금처럼
func TestMineOldBySHA(t *testing.T) {
	sa, sb, sc := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40) // 비밀 꼴 검사에 안 걸리게 실행 중에
	row := func(q, lane, res, sha string, dir ...string) string {
		return jl(append([]string{"2026-11-30T00:10:00Z", q, lane, "i", "-", "-", "1", "-", "-", res, sha, "w"}, dir...)...)
	}
	// 내 저장소 옛 착지 · 내 레인 옛 반송(같은 레인이 뒤에 13칸으로 착지) · 남의 저장소 옛 착지 · 누구 것인지 끝내 모름 · 13칸 내 줄 ·
	// 남의 레인 반송(hb는 남의 저장소 착지 — 모름으로도 안 셈)
	landA := row("1-ua", "ua", "착지", sa)
	bounceA := row("2-ub", "ub", "돌려보냄", "-")
	landB := row("3-hb", "hb", "착지", sb)
	bounceB := row("4-hx", "hx", "돌려보냄", "-")
	newA := row("5-ub", "ub", "착지", sc, "/a/.git/hc-m")
	bounceH := row("6-hb", "hb", "돌려보냄", "-")
	ls := []string{landA, bounceA, landB, bounceB, newA, bounceH}
	in := func(xs []string) map[string]bool {
		o := map[string]bool{}
		for _, x := range xs {
			o[x] = x == sa
		}
		return o
	}
	// 병합기가 하나뿐(alone)이면 클론에 없는 옛 SHA 줄(landB)은 gc된 내 것일 수도 있어 모름으로 더 센다(감사 atpbzlx 낮음 3)
	for alone, want := range map[bool]int{false: 1, true: 2} {
		o, n := Mine(ls, "/a/.git/hc-m", alone, in)
		if strings.Join(o, "|") != strings.Join([]string{landA, bounceA, newA}, "|") || n != want {
			t.Errorf("alone %v: 내 줄 = 옛 착지·같은 레인 반송·13칸, 모름 %d — %q 옛 %d", alone, want, o, n)
		}
	}
	none := func([]string) map[string]bool { return nil } // 클론을 못 봄 — 지금처럼
	if o, n := Mine(ls, "/a/.git/hc-m", false, none); len(o) != 1 || n != 5 {
		t.Errorf("못 봄·여럿: %q 옛 %d", o, n)
	}
}

// 기록 왕복: hist는 파일에 쓰지 않아도(병합기는 안 씀) 읽는 쪽 꼴로 Parse가 받는다, 옛 출력(hist 없음)은 nil
func TestHistParse(t *testing.T) {
	r, err := Parse([]byte(`{"v":1,"phase":"idle","hist":{"n":20,"why":"최근 착지 2번","lands":2,"runs":[{"sec":600,"n":1}],"run_end":5,"last":7,"old":1}}`))
	if err != nil || r.Hist == nil || r.Hist.Lands != 2 || len(r.Hist.Runs) != 1 || r.Hist.Runs[0] != (Run{600, 1}) || r.Hist.Old != 1 || r.Hist.Last != 7 {
		t.Fatalf("%+v %v", r.Hist, err)
	}
	if r, _ := Parse([]byte(`{"v":1,"phase":"idle"}`)); r.Hist != nil {
		t.Fatalf("옛 출력: %+v", r.Hist)
	}
}
