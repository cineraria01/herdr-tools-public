package knob

import (
	"testing"
	"time"
)

// 묶음 손잡이(fill-load-steer): 「접두@값」만 찾고, 사본 Name은 저장 이름, 범위는 표 줄 그대로
func TestFamilyFind(t *testing.T) {
	d, ok := Find("seats@box-1")
	if !ok || d.Name != "seats@box-1" || d.Of() != "box-1" || d.Check("2") != nil || d.Check("100") == nil {
		t.Fatalf("seats@box-1 = %+v %v", d, ok)
	}
	for _, n := range []string{"seats@", "seats", "@box", "seats@a@b", "seats@a b", "nope@box"} {
		if _, ok := Find(n); ok {
			t.Errorf("%q가 찾아졌다", n)
		}
	}
	if d, _ := Find("idle"); d.Of() != "" {
		t.Errorf("낱개 손잡이 Of = %q", d.Of())
	}
	now := time.Unix(1_000_000, 0)
	for v, ok := range map[string]bool{"0": true, "1": true, "2": true, "3": false, "-1": false, "": false} { // 받기 상태 0·1·2만(ht-machine-out)
		if (Entry{Name: "pause@box-1", Value: v}).Live(now) != ok {
			t.Errorf("pause@ 값 범위: %q", v)
		}
	}
}

// lane_nice(ht-lane-nice): 공통·기계 줄 모두 0~19 정수만 — 음수·20 이상·글자는 손잡이 단계(set·설정 파일)에서 거절
func TestLaneNiceRange(t *testing.T) {
	for _, n := range []string{"lane_nice", "lane_nice@box-1"} {
		d, ok := Find(n)
		if !ok {
			t.Fatalf("%s가 없다", n)
		}
		for _, v := range []string{"0", "10", "19"} {
			if d.Check(v) != nil {
				t.Errorf("%s %s 거절됨", n, v)
			}
		}
		for _, v := range []string{"-1", "20", "x", "05", ""} {
			if d.Check(v) == nil {
				t.Errorf("%s %q 받아짐", n, v)
			}
		}
	}
	if d, _ := Find("lane_nice@box-1"); d.Default != "" || d.Per != "기계" {
		t.Errorf("기계 줄은 기본이 없어야(없으면 공통 lane_nice로): %+v", d)
	}
}

// sweep_leak_*(ht-leak-knob): 이름 목록은 a-zA-Z0-9._- 낱말만(빈칸·/ 거절), 기계 줄은 기본 없음, 문턱은 양의 소수
func TestSweepLeakKnobs(t *testing.T) {
	for _, n := range []string{"sweep_leak_procs", "sweep_leak_procs@box-1"} {
		d, ok := Find(n)
		if !ok {
			t.Fatalf("%s가 없다", n)
		}
		for _, v := range []string{"-", "ExampleDecoderXPC", "a.b_c-1,X"} {
			if d.Check(v) != nil {
				t.Errorf("%s %q 거절됨", n, v)
			}
		}
		for _, v := range []string{"Big App", "/usr/libexec/X", "a,,b", ""} {
			if d.Check(v) == nil {
				t.Errorf("%s %q 받아짐", n, v)
			}
		}
	}
	if d, _ := Find("sweep_leak_procs"); d.Default != "-" {
		t.Errorf("기본은 끔(-)이어야: %+v", d)
	}
	if d, _ := Find("sweep_leak_procs@box-1"); d.Default != "" || d.Per != "기계" {
		t.Errorf("기계 줄은 기본이 없어야(없으면 공통으로): %+v", d)
	}
	d, ok := Find("sweep_leak_gb")
	if !ok || d.Default != "8" || d.Check(d.Default) != nil {
		t.Fatalf("sweep_leak_gb: %+v", d)
	}
	for _, v := range []string{"8", "0.01", "1.5", "1024"} {
		if d.Check(v) != nil {
			t.Errorf("sweep_leak_gb %q 거절됨", v)
		}
	}
	for _, v := range []string{"0", "-1", "0.0", "x", "", "NaN", "Inf", "1025"} {
		if d.Check(v) == nil {
			t.Errorf("sweep_leak_gb %q 받아짐", v)
		}
	}
}
