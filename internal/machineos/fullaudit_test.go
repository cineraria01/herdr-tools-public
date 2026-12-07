package machineos

import (
	"strings"
	"testing"
	"time"
)

// ht-full-audit-fix 7: hc machine ls가 한 번 실패하면(빈 목록) 등록부의 id 든 줄을 「id가 바뀜」으로 읽어 다시 물었고(uname·cmd /c ver,
// 최대 60초), Note는 그 줄의 id를 지웠다 — 목록을 못 읽은 때는 등록부를 그대로 쓴다
func TestMachineListFailKeepsCache(t *testing.T) {
	f := newFake(t)
	f.machines(`{"machines":[{"name":"mac","id":"i-mac"}]}`)
	f.set("mac", "uname", "Darwin\n")
	if got := Of(bg, "mac"); got != Darwin {
		t.Fatalf("처음: %q", got)
	}
	put(t, f.dir+"/machines.json", "not json", 0o644)
	f.resetCalls()
	if got := Of(bg, "mac"); got != Darwin || f.calls() != "" {
		t.Fatalf("목록 실패에 등록부를 안 썼다: %q\n%s", got, f.calls())
	}
	if err := Note(bg, map[string]string{"mac": Darwin}); err != nil {
		t.Fatal(err)
	}
	if r := registry(t); !strings.Contains(r, "mac\tDarwin\ti-mac\t") {
		t.Fatalf("목록 실패 때 Note가 id를 지웠다:\n%s", r)
	}
}

// ht-full-audit-fix 7: 답이 없는 기계(목록에 없음·연결은 됐는데 묻기 실패)를 부를 때마다 묻기 두 번(최대 60초)을 붙이지 않는다 — 실패는
// 짧게(negTTL) 기억해 그 사이 바로 모름, 지나면 다시 묻는다. 목록의 그 기계 꼴(id·state)이 바뀌면 바로 다시 묻는다
func TestOfNegativeCache(t *testing.T) {
	f := newFake(t)
	f.machines(`{"machines":[{"name":"off","id":"i-off"}]}`)
	f.set("off", "down", "")
	for _, m := range []string{"off", "nolist"} {
		if got := Of(bg, m); got != Unknown {
			t.Fatalf("%s: %q", m, got)
		}
	}
	f.resetCalls()
	for _, m := range []string{"off", "nolist"} {
		if got := Of(bg, m); got != Unknown || f.callsOn(m) != 0 {
			t.Fatalf("%s: 실패 기억 안에 다시 물었다 %q\n%s", m, got, f.calls())
		}
	}
	negNow = func() time.Time { return time.Now().Add(negTTL) }
	if Of(bg, "off"); f.callsOn("off") != 2 {
		t.Fatalf("기한이 지나면 다시 물어야:\n%s", f.calls())
	}
	negNow = time.Now
	f.resetCalls()
	f.unset("off", "down")
	f.set("off", "uname", "Linux\n")
	f.machines(`{"machines":[{"name":"off","id":"i-new"}]}`)
	if got := Of(bg, "off"); got != Linux || f.callsOn("off") != 1 {
		t.Fatalf("목록 꼴이 바뀌면 바로 다시 물어야: %q\n%s", got, f.calls())
	}
}
