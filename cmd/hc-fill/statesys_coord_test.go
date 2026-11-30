package main

import (
	"os"
	"testing"

	"herdr-tools/internal/hcjson"
)

// 이름 없는 지휘 세션은 띄운 폴더 이름(지금은 없는 레인 작업 트리 등)이 아니라 hc-lane 지휘 기록(coord·coordrepo — 지금 pid 줄)의
// 저장소 이름으로. 기록이 없거나 옛 pid 줄뿐이면 전처럼 폴더 이름
func TestWorkOfCoordRepoName(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_STATE_HOME", d)
	if err := os.MkdirAll(d+"/hc-lane", 0o755); err != nil {
		t.Fatal(err)
	}
	w := func(f, s string) {
		if err := os.WriteFile(d+"/hc-lane/"+f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("coord.t9zz", "t9zz\t4242\tcoord\t1795898487\n")
	w("coordrepo.t9zz", "1111\tgithub.com/o/old-repo\n4242\tgithub.com/o/herdr-tools\n4242\tgithub.com/o/app-two\n")
	w("coord.t5", "t5\t77\tcoord\t1795898487\n")
	w("coordrepo.t5", "1111\tgithub.com/o/old-repo\n")
	tm := func(a string) hcjson.Terminal {
		return hcjson.Terminal{Address: a, Cwd: "/u/work/app/herdr-tools.wt/ln-old", Status: "working"}
	}
	for a, want := range map[string]string{"t9zz": "app-two,herdr-tools (t9zz)", "t5": "ln-old (t5)", "t6": "ln-old (t6)"} {
		if got, _ := workOf(tm(a), nil, nil); got.Name != want {
			t.Errorf("%s: %q, 기대 %q", a, got.Name, want)
		}
	}
}
