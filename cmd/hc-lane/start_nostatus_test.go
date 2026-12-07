//go:build !windows

package main

import (
	"os"
	"testing"
)

// startFakeHc: get은 그 status·turn 0, read는 moving이면 부를 때마다 다른 줄(화면이 움직임), 아니면 같은 줄
func startFakeHc(t *testing.T, status string, moving bool) string {
	d := t.TempDir()
	get := `{"address":"m1/t1","created_ms":1796414449873,"cwd":"/r","name":"w","pid":12,"state":"live","turn":0,"status":` + status + `}`
	rd := "printf '› 준비\\n'"
	if moving {
		rd = `n=$(cat "` + d + `/n" 2>/dev/null || echo 0); n=$((n+1)); echo $n >"` + d + `/n"; printf '• 진행 %s\n' "$n"`
	}
	hc := "#!/bin/sh\ncase $1 in\nget) printf '%s\\n' '" + get + "' ;;\nread) " + rd + " ;;\nesac\nexit 0\n"
	if err := os.WriteFile(d+"/hc", []byte(hc), 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func startGlobals(t *testing.T) {
	oName, oSwait, oStrust, oStart, oFwait, oBorn, oPoll := name, swait, strust, start, fwait, runBorn, poll
	t.Cleanup(func() {
		name, swait, strust, start, fwait, runBorn, poll = oName, oSwait, oStrust, oStart, oFwait, oBorn, oPoll
	})
}

// jq가 없는 기계에서도 첫 턴 확인을 건너뛰지 않는다(옛 판은 jq를 찾지 못하면 start=ok로 바로 끝냈다 — 판정은 Go encoding/json)
func TestStartCheckFirstTurnWithoutJq(t *testing.T) {
	startGlobals(t)
	t.Setenv("PATH", startFakeHc(t, `{"app":"cli","state":"idle"}`, false)) // jq·date·sleep 없는 PATH
	name, swait, strust, start, fwait, runBorn, poll = "w", "2", "on", "", 1, "", "1"
	if rc := startCheck("m1/t1"); rc != 0 || start != "noturn" {
		t.Fatalf("startCheck() = rc %d start=%q, want rc 0 start=noturn(jq 없이도 첫 턴 확인)", rc, start)
	}
}

// OSC 7501 status를 알리지 않는 CLI(status null): 살아 있고 화면이 움직이면 시작으로 본다. 화면이 그대로면 지금처럼 no_status(종료 5)
func TestStartCheckNoStatusScreenProgress(t *testing.T) {
	startGlobals(t)
	for _, c := range []struct {
		moving    bool
		wantRC    int
		wantStart string
	}{{true, 0, "ok"}, {false, 5, "no_status"}} {
		t.Setenv("PATH", startFakeHc(t, "null", c.moving)+":"+os.Getenv("PATH"))
		name, swait, strust, start, fwait, runBorn, poll = "w", "1", "on", "", 0, "", "0.2"
		if rc := startCheck("m1/t1"); rc != c.wantRC || start != c.wantStart {
			t.Errorf("moving=%v: startCheck() = rc %d start=%q, want rc %d start=%q", c.moving, rc, start, c.wantRC, c.wantStart)
		}
	}
}
