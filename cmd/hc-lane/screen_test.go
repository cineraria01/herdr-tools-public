package main

// ht-ctl-coord-paths ④(2026-11-30): 화면 맞춤은 주인 지휘가 있는 기계(화면 기계 scr)에서 — 대기열을 제어 기계로 넘긴 뒤 레인을 띄우는
// 기계에는 Herdr 창(herdr-app)이 없어, 레인마다 「Herdr 창이 없어 … 공간 이름은 못 붙였다」 알림과 공간 label lanes가 났다.
// 공간 조회·이름 붙이기는 화면 기계의 herdr-app(hc exec --on)으로, 화면 기계에서 도는 레인은 공간 label 없이(지휘 옆 분할 — hc-fill).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScreenOnCoordMachine(t *testing.T) {
	d := t.TempDir()
	calls := filepath.Join(d, "calls")
	fakeBin(t, d, "hc", `[ "$1" = exec ] || exit 1
echo "$*" >>`+calls+`
case "$*" in
  *" ls") if [ -f `+d+`/named ]; then n='"box"'; else n=null; fi; printf '{"spaces":[{"id":"box/sp","name":%s,"machine":"box"}]}\n' "$n";;
  *space.rename*) : >`+d+`/named;;
esac
exit 0
`)
	t.Setenv("PATH", d+":/usr/bin:/bin") // 이 기계에는 herdr-app 없음
	oldOn, oldHsp, oldAddr, oldScr := on, hsp, addr, scr
	t.Cleanup(func() { on, hsp, addr, scr = oldOn, oldHsp, oldAddr, oldScr })

	on, scr, addr, hsp = "box", "cm", "box/t1", "sp"
	showRemote() // 이름 없는 공간 → 화면 기계에서 이름 붙이기
	if hsp = herdrSpace(); hsp != "sp" {
		t.Fatalf("화면 기계 cm의 공간을 못 읽음: %q (%s)", hsp, readS(calls))
	}
	c := readS(calls)
	if !strings.Contains(c, "exec --on cm ") || !strings.Contains(c, "space.rename --id box/sp --name box") {
		t.Errorf("화면 기계에서 조회·이름 붙이기를 안 했다: %q", c)
	}
	// 화면 기계에서 도는 레인은 그 창의 지휘 옆에 붙으니 공간 label이 없다
	on = "cm"
	if m := spaceMach(); m != "" {
		t.Errorf("화면 기계 레인에 공간: %q", m)
	}
	// 기본 꼴(화면 = 이 기계): 이 기계 레인은 공간 없음, 다른 기계 레인은 그 기계 공간 — 지금과 같음
	scr, on = "", ""
	if m := spaceMach(); m != "" {
		t.Errorf("이 기계 레인에 공간: %q", m)
	}
	on = "box"
	if m := spaceMach(); m != "box" {
		t.Errorf("다른 기계 레인 공간: %q", m)
	}
	os.Remove(calls)
}
