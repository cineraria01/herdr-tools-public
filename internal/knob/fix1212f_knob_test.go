//go:build !windows

package knob

import (
	"os"
	"strings"
	"testing"
	"time"
)

// S4: 쓰기(Set·Unset)마다 표에 없는 이름·범위 밖 값의 줄을 저장 파일에서 지웠다 — 옛 판으로 되돌린 도구가 knob set 한 번 하면 새 판 손잡이가
// 영구히 사라졌다. 먹지는 않되(Live 거짓) 남기고, 지우는 것은 기한이 지난 줄만
func TestFixFKnobKeepsUnknown(t *testing.T) {
	p := t.TempDir() + "/s/knobs.tsv"
	now := time.Unix(1_000_000, 0)
	if err := os.MkdirAll(p[:strings.LastIndexByte(p, '/')], 0o755); err != nil {
		t.Fatal(err)
	}
	old := head +
		"future_knob_x\t7\t사람\t새 판\t1\t-\t0\n" + // 새 판 손잡이(이 판 표에 없음)
		"idle\t-5\t사람\t새 판 범위\t1\t-\t0\n" + // 이 판 범위 밖
		"merger_batch\t4\t사람\t지난 것\t1\t999999\t0\n" // 기한 지남
	if err := os.WriteFile(p, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Set(p, Entry{Name: "sweep_r1", Value: "40", By: "a", Why: "x", At: now.Unix()}, false, now); err != nil {
		t.Fatal(err)
	}
	if _, err := Unset(p, "sweep_r1", false, now); err != nil {
		t.Fatal(err)
	}
	es, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := es["future_knob_x"]; !ok || e.Value != "7" || e.Live(now) {
		t.Fatalf("표에 없는 손잡이를 지웠거나 먹음: %+v %v", e, ok)
	}
	if e, ok := es["idle"]; !ok || e.Value != "-5" || e.Live(now) {
		t.Fatalf("범위 밖 손잡이를 지웠거나 먹음: %+v %v", e, ok)
	}
	if _, ok := es["merger_batch"]; ok {
		t.Fatal("기한 지난 줄을 남김")
	}
	if _, ok := es["sweep_r1"]; ok {
		t.Fatal("지운 손잡이가 남음")
	}
}

// P2(손잡이 쪽): 이름 목록 손잡이가 「.」·「..」을 받았다 — nas_share가 경로 한 칸(~/.cache/<값>)이라 「..」이면 홈 전체가 사본 만료 대상이 됐다
func TestFixFKnobListDots(t *testing.T) {
	d, ok := Find("nas_share")
	if !ok {
		t.Fatal("nas_share 없음")
	}
	for _, v := range []string{".", "..", "a,..", "../x", "a/b", "/"} {
		if d.Check(v) == nil {
			t.Errorf("%q를 받음", v)
		}
	}
	for _, v := range []string{"-", "share_1", "a.b", "x-y"} {
		if err := d.Check(v); err != nil {
			t.Errorf("%q를 거절: %v", v, err)
		}
	}
}
