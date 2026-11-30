package main

import (
	"reflect"
	"testing"
)

// 리눅스 ps comm(프로세스 이름, 15자에서 잘림)으로 keep을 알아본다 — 공백 든 경로의 keep을 명령 첫 낱말(「/x/Herdr」)로 읽어
// 고아로 끄지 않는다. 긴 keep 이름(codebase-memory-mcp)은 잘린 앞 15자로. 맥 갈래(경로 comm만)는 selftest가 본다
func TestKeepByLinuxComm(t *testing.T) {
	old := commIsName
	commIsName = true
	t.Cleanup(func() { commIsName = old })
	e, err := exes(fakeRun(0, "  23 herdr-core\n 24 tool\n 25 codebase-memory\n 26 /x/y\n x y\n", "", nil))
	if err != nil || !reflect.DeepEqual(e, map[int]string{23: "herdr-core", 24: "tool", 25: "codebase-memory", 26: "/x/y"}) {
		t.Fatalf("exes %v %v", e, err)
	}
	never := func(string) bool { return false }
	oldA := isAdopter
	isAdopter = func(p int) bool { return p == 1 }
	t.Cleanup(func() { isAdopter = oldA })
	sp := map[int]procInfo{
		23: {1, 3600, "/x/Herdr Core.app/Contents/MacOS/herdr-core server"},
		24: {1, 3600, "/x/My Tool.app/Contents/MacOS/tool"},
		25: {1, 3600, "/opt/c m/codebase-memory-mcp serve"},
	}
	cw := map[int]string{23: "/a/app.wt/gone", 24: "/a/app.wt/gone", 25: "/a/app.wt/gone"}
	keep := map[string]bool{"herdr-core": true, "codebase-memory-mcp": true}
	o := findOrphans(sp, cw, nil, ".wt", 600, 0, "", never, keep, e)
	if len(o) != 1 || o[0].pid != 24 {
		t.Fatalf("keep(herdr-core·잘린 codebase-memory)만 남아야: %+v", o)
	}
	for _, c := range []struct {
		name string
		want bool
	}{{"herdr-core", true}, {"codebase-memory", true}, {"codebase-memor", false}, {"herdr-cor", false}, {"", false}, {"/x/herdr-core", false}} {
		if got := keepName(c.name, keep); got != c.want {
			t.Errorf("keepName(%q) = %v, 바람 %v", c.name, got, c.want)
		}
	}
}
