package main

import (
	"os"
	"strings"
	"testing"
)

// ht-watch-words S-9(2026-12-03): 임대 놓기가 견주는 기계 칸은 hc-lane leaseWho와 같은 이 기계의 hc 이름(hostname 아님)
func TestLeaseMachineHcName(t *testing.T) {
	t.Setenv("HC_LANE_MACHINE", "box-wsl")
	if h, _ := os.Hostname(); strings.HasPrefix(h, "box-wsl") {
		t.Skip("호스트 이름이 시험 값과 같다")
	}
	old := LOCAL
	t.Cleanup(func() { LOCAL = old })
	LOCAL = "ctl"
	if m := leaseMachine("ctl"); m != "box-wsl" {
		t.Errorf("이 기계 레인의 임대 칸 = %q, want box-wsl", m)
	}
	if m := leaseMachine("far"); m != "far" {
		t.Errorf("다른 기계 = %q", m)
	}
}
