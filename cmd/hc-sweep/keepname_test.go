package main

import (
	"reflect"
	"strings"
	"testing"
)

// 리눅스 ps comm(프로세스 이름, 15자에서 잘림)으로 keep을 알아본다 — 공백 든 경로의 keep을 명령 첫 낱말(「/x/Herdr」)로 읽어
// 고아로 끄지 않는다. 긴 keep 이름(some-long-daemon)은 잘린 앞 15자로. 맥 갈래(경로 comm만)는 selftest가 본다
func TestKeepByLinuxComm(t *testing.T) {
	old := commIsName
	commIsName = true
	t.Cleanup(func() { commIsName = old })
	e, err := exes(fakeRun(0, "  23 herdr-core\n 24 tool\n 25 some-long-daemo\n 26 /x/y\n x y\n", "", nil))
	if err != nil || !reflect.DeepEqual(e, map[int]string{23: "herdr-core", 24: "tool", 25: "some-long-daemo", 26: "/x/y"}) {
		t.Fatalf("exes %v %v", e, err)
	}
	never := func(string) bool { return false }
	oldA := isAdopter
	isAdopter = func(p int) bool { return p == 1 }
	t.Cleanup(func() { isAdopter = oldA })
	sp := map[int]procInfo{
		23: {1, 3600, "/x/Herdr Core.app/Contents/MacOS/herdr-core server"},
		24: {1, 3600, "/x/My Tool.app/Contents/MacOS/tool"},
		25: {1, 3600, "/opt/c m/some-long-daemon serve"},
	}
	cw := map[int]string{23: "/a/app.wt/gone", 24: "/a/app.wt/gone", 25: "/a/app.wt/gone"}
	keep := map[string]bool{"herdr-core": true, "some-long-daemon": true}
	o := findOrphans(sp, cw, nil, ".wt", 600, 0, "", never, keep, e)
	if len(o) != 1 || o[0].pid != 24 {
		t.Fatalf("keep(herdr-core·잘린 some-long-daemon)만 남아야: %+v", o)
	}
	for _, c := range []struct {
		name string
		want bool
	}{{"herdr-core", true}, {"some-long-daemo", true}, {"some-long-daem", false}, {"herdr-cor", false}, {"", false}, {"/x/herdr-core", false}} {
		if got := keepName(c.name, keep); got != c.want {
			t.Errorf("keepName(%q) = %v, 바람 %v", c.name, got, c.want)
		}
	}
}

// 기본 keep(orphanKeepDefault)이 gortex 둘을 지킨다: launchd가 띄운 데몬(맥 ps comm = 실행 파일 경로, 부모 1)과, 부모 Claude가
// 죽어 넘겨진 MCP 자식 `gortex mcp`(PATH로 띄워 맥 comm에 "/"가 없음 → 명령 첫 낱말). 리눅스는 comm 이름 「gortex」
func TestDefaultKeepGortex(t *testing.T) {
	keep := map[string]bool{}
	for _, k := range strings.Fields(orphanKeepDefault) {
		keep[k] = true
	}
	never := func(string) bool { return false }
	oldA := isAdopter
	isAdopter = func(p int) bool { return p == 1 }
	t.Cleanup(func() { isAdopter = oldA })
	sp := map[int]procInfo{
		30: {1, 3600, "/Users/u/.local/bin/gortex daemon start"},
		31: {1, 3600, "gortex mcp"},
		32: {1, 3600, "/a/app.wt/gone/bin/x"},
	}
	cw := map[int]string{30: "/a/app.wt/gone", 31: "/a/app.wt/gone", 32: "/a/app.wt/gone"}
	for _, c := range []struct {
		os  string
		exe map[int]string
	}{
		{"mac", map[int]string{30: "/Users/u/.local/bin/gortex", 32: "/a/app.wt/gone/bin/x"}}, // exes는 맥에서 "/" 든 comm만 남긴다
		{"linux", map[int]string{30: "gortex", 31: "gortex", 32: "x"}},
	} {
		o := findOrphans(sp, cw, nil, ".wt", 600, 0, "", never, keep, c.exe)
		if len(o) != 1 || o[0].pid != 32 {
			t.Errorf("%s: gortex 데몬·mcp는 지키고 32만 고아여야: %+v", c.os, o)
		}
	}
}
