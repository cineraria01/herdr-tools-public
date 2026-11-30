//go:build !windows

package main

import (
	"strings"
	"testing"
	"time"
)

// 메모리 낮은 기계(ht-auto-handle, 2026-11-30): 새 레인·감사를 안 띄우고 까닭 「메모리 낮음 …」(skip_why), 값이 돌아오면 띄움, 모름·묵은 값·손잡이 0은 낮음 아님.
// 고치기 전 코드로는 memLowWhy가 없어 컴파일부터 실패한다
func TestMemLowPlace(t *testing.T) {
	reround := lpFix(t)
	ld := map[string]mLoad{"a": {L1: 20, Cores: 12, OK: true}, "b": {L1: 1.2, Cores: 8, OK: true}} // 부하로는 b가 먼저
	osy := SYSONLY
	t.Cleanup(func() { SYSONLY = osy })
	low := sysM{Got: true, MemT: 16 << 30, MemF: 1 << 30} // 6%
	okm := sysM{Got: true, MemT: 16 << 30, MemF: 8 << 30} // 50%
	SYSONLY = map[string]sysM{"b": low}
	if got := lpPlace(t, ld); got != "a" || !strings.HasPrefix(MWHY["b"], "메모리 낮음 1.0GB/16GB") {
		t.Fatalf("메모리 낮은 b는 건너뜀: %q 까닭 %q", got, MWHY["b"])
	}
	AK = "audit=l1" // 자동 감사 줄도 그 기계에 안 보낸다
	if cs, _, _ := placeCands("l1", "p", "b", true); len(cs) != 0 {
		t.Fatalf("메모리 낮은 b에 감사: %v", cs)
	}
	SYSONLY = map[string]sysM{"b": okm}
	if cs, _, _ := placeCands("l1", "p", "b", true); len(cs) != 1 {
		t.Fatalf("메모리가 넉넉한 b에는 감사: %v", cs)
	}
	AK = "-"
	if got := lpPlace(t, ld); got != "b" {
		t.Fatalf("값이 돌아오면 다시 b: %q", got)
	}
	SYSONLY = map[string]sysM{}
	if got := lpPlace(t, ld); got != "b" {
		t.Fatalf("못 잼(기록 없음)은 낮음 아님: %q", got)
	}
	now := time.Now()
	old := low
	old.At = now.Unix() - memFresh - 1
	if w := memLowWhy("b", map[string]loadRec{"b": {l: mLoad{Sys: old}}}, now.Unix()); w != "" {
		t.Fatalf("묵은 값은 모름: %q", w)
	}
	old.At = now.Unix() - 60
	if w := memLowWhy("b", map[string]loadRec{"b": {l: mLoad{Sys: old}}}, now.Unix()); !strings.HasPrefix(w, "메모리 낮음") {
		t.Fatalf("바퀴 기록의 최근 값으로도 판정: %q", w)
	}
	if err := knobSet([]string{"web_mem_warn_pct", "0", "--why", "끔"}, now); err != nil {
		t.Fatal(err)
	}
	reround()
	SYSONLY = map[string]sysM{"b": low}
	if got := lpPlace(t, ld); got != "b" {
		t.Fatalf("손잡이 0이면 끔 — 지금과 같다: %q", got)
	}
}
