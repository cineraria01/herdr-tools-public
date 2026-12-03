//go:build !windows

package main

import (
	"strings"
	"testing"
)

// 선행 레인이 「기다림」 보고를 내고 쉬는 경우 predState는 hold 시간이 지나도
// 「사건 없음」 stop으로 떨어지지 않고 go\t기다림: ... 를 돌려줘야 한다.
func TestPredStateWaitReportStaysGo(t *testing.T) {
	rdKit(t)
	oh, ohn, ohw, oev, oeb := HOLD, HNOW, HNEW, EV, EVBAD
	t.Cleanup(func() { HOLD, HNOW, HNEW, EV, EVBAD = oh, ohn, ohw, oev, oeb })
	confLines = nil
	wr(t, Q, strings.Join([]string{"pre", "app", "b", "-", "-", "up", "m", "m/p1", "-", "t", "-", "-", "normal", "-", "-", "-", "r1"}, "\t")+"\n")
	TERMS = []Term{{"m", "m/p1", "claude-code", "pre", "done", "/"}}
	restSay(t, DATA, "p1", "")
	HOLD, HNOW, HNEW = 60, nowUnix(), []string{"m/p1\t" + itoa(nowUnix()-2*3600)}
	EVBAD = false
	EV = []string{strings.Join([]string{"2026-12-03T01:00:00Z", "m", "m/p1", "pre", "기다림", "-", "선행 p0 착지 기다림", "1", "-", "p1@1", "-", "-"}, "\t")}

	predState("pre", "app")
	want := "go\t기다림: 선행 p0 착지 기다림"
	if PSV != want {
		t.Fatalf("PSV = %q, 바람 %q", PSV, want)
	}
}
