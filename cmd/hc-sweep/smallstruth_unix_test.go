//go:build !windows

package main

// ht-smalls-truth J-14: 고아 쓸기의 「쓰는 터미널」은 이 기계 터미널만 — 다른 기계 터미널(<기계>/<ID>)의 cwd는 그 기계 폴더라(맥끼리는 경로가
// 같다) 이 기계의 진짜 고아를 「쓰는 중」으로 빼면 안 된다

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestOrphanRemoteCwdNotUser(t *testing.T) {
	d := t.TempDir()
	wt := filepath.Join(d, "repo.wt", "b")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	oldBin := binDir
	binDir = filepath.Join(d, "nobin")
	t.Cleanup(func() { binDir = oldBin })
	p := prOrphan(t, wt)                                                              // 작업 트리는 남아 있다 — 「쓰는 터미널」을 보는 길
	terms := []any{map[string]any{"address": "other/tR", "state": "live", "cwd": wt}} // 다른 기계의 같은 경로 터미널
	var n int
	out := prOut(t, func() {
		var err error
		if n, err = sweepOrphans(terms, true, 0, d); err != nil {
			t.Fatalf("sweepOrphans: %v", err)
		}
	})
	if !regexp.MustCompile(fmt.Sprintf(`(?m)^끌 고아: pid %d `, p)).MatchString(out) || n != 1 {
		t.Errorf("다른 기계 터미널 cwd로 이 기계 고아(%d)를 뺌(n=%d):\n%s", p, n, out)
	}
}
