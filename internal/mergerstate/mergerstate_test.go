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
	if o, n := Mine(ls, "/a/.git/hc-merger", false); len(o) != 1 || o[0] != mine || n != 1 {
		t.Errorf("여럿: %q 옛 %d", o, n)
	}
	if o, n := Mine(ls, "/a/.git/hc-merger", true); len(o) != 2 || o[1] != old || n != 0 {
		t.Errorf("하나: %q 옛 %d", o, n)
	}
	if LineAt(mine) != 1795997400 || LineAt(short) != 0 {
		t.Errorf("LineAt %d %d", LineAt(mine), LineAt(short))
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
