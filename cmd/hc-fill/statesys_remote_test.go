package main

// 상황판의 이름 없는 지휘 — 다른 기계 터미널(<기계>/<ID>, 제어 기계를 넘긴 뒤의 지휘)도 그 기계의 hc-lane 지휘 기록으로 저장소 이름을
// (재감사 운영 2-아). 그 기계에 못 닿으면 띄운 폴더 이름(전과 같음). 묻는 것은 일로 남은 터미널만, 기계마다 한 번(감사 atpc7w1 중간 2)

import (
	"os"
	"strings"
	"testing"

	"herdr-tools/internal/hcjson"
)

func TestWorkOfCoordRepoNameRemote(t *testing.T) {
	bin, there := t.TempDir(), t.TempDir()
	ctlWrite(t, bin+"/hc", ctlFakeHC)
	if err := os.Chmod(bin+"/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	xlog := t.TempDir() + "/x.log"
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("FAKE_HOME", there)
	t.Setenv("FAKE_XLOG", xlog)
	ctlWrite(t, there+"/.local/state/hc-lane/coord.t5", "t5\t77\tcoord\t1795898487\n")
	ctlWrite(t, there+"/.local/state/hc-lane/coordrepo.t5", "11\tgithub.com/o/old\n77\tgithub.com/o/herdr-tools") // 끝 줄바꿈 없음
	ctlWrite(t, there+"/.local/state/hc-lane/coord.t6", "t6\t88\tcoord\t1795898487\n")
	ctlWrite(t, there+"/.local/state/hc-lane/coordrepo.t6", "88\tgithub.com/o/app-two\n")
	coordRemoteMemo.m = nil
	t.Cleanup(func() { coordRemoteMemo.m = nil })
	tm := func(a, st string) hcjson.Terminal {
		return hcjson.Terminal{Address: a, Cwd: "/u/work/app/x.wt/ln-old", Status: st}
	}
	execs := func() int {
		b, _ := os.ReadFile(xlog)
		return strings.Count(string(b), "\n")
	}
	// 일 아닌 이름 없는 원격 터미널(셸·HUD — 상태 없음·쉼)은 묻지 않는다
	for _, a := range []string{"pro-a/t1", "pro-a/t2", "w2/t1", "w3/t9", "w4/t3"} {
		if _, ok := workOf(tm(a, ""), nil, nil); ok {
			t.Fatalf("%s: 상태 없는 셸이 일로 남았다", a)
		}
	}
	if _, ok := workOf(tm("w2/t4", "idle"), nil, nil); ok || execs() != 0 {
		t.Fatalf("일 아닌 원격 터미널에 hc exec %d번", execs())
	}
	// 같은 기계 지휘 둘은 hc exec 한 번
	if got, _ := workOf(tm("pro-a/t5", "working"), nil, nil); got.Name != "herdr-tools (pro-a/t5)" {
		t.Errorf("다른 기계 지휘: %q", got.Name)
	}
	if got, _ := workOf(tm("pro-a/t6", "blocked"), nil, nil); got.Name != "app-two (pro-a/t6)" {
		t.Errorf("같은 기계 둘째 지휘: %q", got.Name)
	}
	if n := execs(); n != 1 {
		t.Errorf("같은 기계 지휘 둘에 hc exec %d번(1번이어야)", n)
	}
	coordRemoteMemo.m = nil
	t.Setenv("FAKE_EXEC_FAIL", "1")
	if got, _ := workOf(tm("pro-a/t5", "working"), nil, nil); got.Name != "ln-old (pro-a/t5)" {
		t.Errorf("못 닿으면 띄운 폴더: %q", got.Name)
	}
}
