//go:build !windows

package main

// 2026-12-07 전수조사(ht-full-audit-fix) 44: --add 겹침 거르기, herdr-app도 toolPath, --watch 되붙이기는 그만두지 않고 뜸을 둔다

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/pyjson"
)

// --add에 같은 주소가 두 번이어도 한 번만 붙인다 — 옛 판은 둘 다 목표에 넣어 같은 터미널을 두 번 keep했다
func TestAddDuplicateOnce(t *testing.T) {
	d := fakeEnv(t, "tab1", lead2, "")
	r, err := balance(context.Background(), "t0", []string{"t8", "t8", "t1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := pyjson.Dumps(r, false); !strings.Contains(got, `"workers": ["t1", "t8"]`) {
		t.Errorf("맞춤 %s, 바람 workers t1·t8", got)
	}
	if n := strings.Count(haLog(t, d), `terminal.keep {"terminal": "t8"`); n != 1 {
		t.Errorf("t8 keep %d번:\n%s", n, haLog(t, d))
	}
}

// herdr-app이 PATH에 없어도(launchd 문맥) ~/.local/bin에서 — hc는 이미 toolPath였다
func TestAppOutToolPath(t *testing.T) {
	d := fakeEnv(t, "tab1", lead2, "")
	lb := filepath.Join(d, ".local/bin")
	os.MkdirAll(lb, 0o755)
	if err := os.Rename(filepath.Join(d, "herdr-app"), filepath.Join(lb, "herdr-app")); err != nil {
		t.Fatal(err)
	}
	if _, err := appOut(context.Background(), "ls"); err != nil {
		t.Errorf("~/.local/bin/herdr-app을 못 찾음: %v", err)
	}
}

// 같은 까닭으로 reattachTries번 진 뒤에도 영영 그만두지 않는다 — 뜸(20초에서 두 배씩, 최대 reattachMaxWait)이 지나면 한 번 더, 그 사이 회차는 손대지 않음
func TestWatchReattachBackoff(t *testing.T) {
	d := fakeEnv(t, "tab1", lead2, "t8")
	if err := savePending("tab1", []string{"t1", "t8"}); err != nil {
		t.Fatal(err)
	}
	seen, fails := map[string]seenAt{}, map[string]retry{}
	rounds := func(n int) {
		stdout(t, func() {
			for i := 0; i < n; i++ {
				if err := round(context.Background(), nil, seen, fails); err != nil {
					t.Errorf("회차 %d: %v", i, err)
				}
			}
		})
	}
	rounds(reattachTries + 3)
	keeps := func() int { return strings.Count(haLog(t, d), `terminal.keep {"terminal": "t8"`) }
	if n, f := keeps(), fails["tab1"]; n != reattachTries || time.Until(f.next) <= 0 {
		t.Fatalf("뜸 전: keep %d, 다음 %v", n, f.next)
	}
	f := fails["tab1"]
	f.next = time.Now().Add(-time.Second) // 뜸이 지남
	fails["tab1"] = f
	rounds(3)
	if n := keeps(); n != reattachTries+1 {
		t.Errorf("뜸 뒤 keep %d번, 바람 %d", n, reattachTries+1)
	}
	if w := []time.Duration{reattachWait(reattachTries), reattachWait(reattachTries + 1), reattachWait(reattachTries + 30)}; w[0] != 20*time.Second || w[1] != 40*time.Second || w[2] != reattachMaxWait {
		t.Errorf("뜸 %v", w)
	}
}
