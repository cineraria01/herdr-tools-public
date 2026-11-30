package main

import (
	"reflect"
	"sort"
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

// 기본 keep(orphanKeepDefault)은 코어(herdr-core)만 지킨다(2026-11-30 ht-codegraph-lane): gortex는 접었고, 부모 Claude가 죽어
// 넘겨진 `codegraph serve --mcp`는 지키지 않는다 — 작업 트리가 지워진 뒤 남았으면 고아다(쓰는 동안은 터미널이 있어 안 잡히고, 데몬은
// 세션이 끝나면 30초 뒤 스스로 끝난다). 맥 ps comm = 실행 파일 경로(부모 1), 리눅스는 comm 이름
func TestDefaultKeepCore(t *testing.T) {
	keep := map[string]bool{}
	for _, k := range strings.Fields(orphanKeepDefault) {
		keep[k] = true
	}
	never := func(string) bool { return false }
	oldA := isAdopter
	isAdopter = func(p int) bool { return p == 1 }
	t.Cleanup(func() { isAdopter = oldA })
	sp := map[int]procInfo{
		30: {1, 3600, "/opt/h/herdr-core server"},
		31: {1, 3600, "codegraph serve --mcp"},
		32: {1, 3600, "/a/app.wt/gone/bin/x"},
		33: {1, 3600, "/Users/u/.local/bin/gortex daemon start"},
	}
	cw := map[int]string{30: "/a/app.wt/gone", 31: "/a/app.wt/gone", 32: "/a/app.wt/gone", 33: "/a/app.wt/gone"}
	for _, c := range []struct {
		os  string
		exe map[int]string
	}{
		{"mac", map[int]string{30: "/opt/h/herdr-core", 32: "/a/app.wt/gone/bin/x", 33: "/Users/u/.local/bin/gortex"}}, // exes는 맥에서 "/" 든 comm만 남긴다
		{"linux", map[int]string{30: "herdr-core", 31: "codegraph", 32: "x", 33: "gortex"}},
	} {
		var got []int
		for _, o := range findOrphans(sp, cw, nil, ".wt", 600, 0, "", never, keep, c.exe) {
			got = append(got, o.pid)
		}
		sort.Ints(got)
		if !reflect.DeepEqual(got, []int{31, 32, 33}) {
			t.Errorf("%s: 코어(30)만 지키고 codegraph·x·gortex(31·32·33)는 고아여야: %v", c.os, got)
		}
	}
}
