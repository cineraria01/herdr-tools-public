package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// P2(2026-12-12 ht-audit-fix-1212): 손잡이 nas_share가 한 칸 폴더 이름이 아니면(빈 값·「.」·「..」·「/」나 「\」가 든 값·절대 경로)
// B(받은 사본 만료)도 A·C 띄우기도 하지 않는다 — 「..」이면 B의 뿌리 ~/.cache/..가 $HOME이 되어 lsof 확인 없이 홈 아래 오래된 파일을 지웠다.
// 쓸기 바퀴는 화면 한 줄과 NAS 실패 연속(세 번째에 hc-nas-fail 한 번)으로 알린다
func TestFix1212swNasShareNotOneName(t *testing.T) {
	for _, bad := range []string{"..", ".", "a/..", "../x", "/abs", `a\b`, "a/b"} {
		t.Run(bad, func(t *testing.T) {
			c, f, _ := newTestNas(t)
			c.share = bad
			victim := filepath.Join(c.home, "old.txt") // 「..」이면 뿌리 = 홈
			putAged(t, victim, "x", 40*day)
			dotcache := filepath.Join(c.home, ".cache", "old.txt") // 「.」이면 뿌리 = ~/.cache
			putAged(t, dotcache, "x", 40*day)
			c.expireCopies()
			if !exists(victim) || !exists(dotcache) {
				t.Fatalf("nas_share=%q인데 홈·캐시의 파일을 지움", bad)
			}
			for i := 0; i < 3; i++ {
				if !c.shareBad() {
					t.Fatalf("nas_share=%q를 한 칸 이름으로 봄", bad)
				}
			}
			if len(f.reports) != 1 || !strings.Contains(f.reports[0], "|hc-nas-fail|") || !strings.Contains(f.reports[0], "nas_share") {
				t.Fatalf("세 번째에 알림 한 번: %v", f.reports)
			}
		})
	}
	c, f, _ := newTestNas(t)
	if c.shareBad() || len(f.reports) != 0 || nasStreak(c) != "" {
		t.Fatalf("한 칸 이름(share)은 그대로: %v", f.reports)
	}
}

// 쓸기 바퀴 길(nasSweep): nas_remote 없이 nas_share=「..」만 있어도 홈 아래 오래된 파일을 지우지 않는다. 한 칸 이름이면 B는 전처럼 돈다
func TestFix1212swNasSweepBadShare(t *testing.T) {
	victim := filepath.Join(home, "fix1212sw-old.txt")
	putAged(t, victim, "x", 40*day)
	t.Cleanup(func() { os.Remove(victim) })
	var calls []call
	nasSweep(false, recRun(&calls, result{}), map[string]string{"nas_share": "..", "nas_copy_days": "14"}, false)
	if !exists(victim) {
		t.Fatal("nas_share=..로 홈 아래 오래된 파일을 지움")
	}
	cp := filepath.Join(home, ".cache", "fix1212sw-share", "old")
	putAged(t, cp, "x", 40*day)
	t.Cleanup(func() { os.RemoveAll(filepath.Join(home, ".cache", "fix1212sw-share")) })
	nasSweep(false, recRun(&calls, result{}), map[string]string{"nas_share": "fix1212sw-share", "nas_copy_days": "14"}, false)
	if exists(cp) {
		t.Fatal("한 칸 이름이면 B(오래된 사본 만료)는 전처럼")
	}
}
