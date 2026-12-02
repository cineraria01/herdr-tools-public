//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// K-3(ht-busy-one-sheet): WSL 안이면 바탕 C:도 재서 여유 비율이 낮은 쪽. WSL이 아니거나 C:를 못 재면 가상 디스크 값 그대로
func TestDiskUsageWSLHost(t *testing.T) {
	if !tighter(10, 90, 50, 50) || tighter(50, 50, 10, 90) || tighter(0, 0, 10, 90) || !tighter(10, 90, 0, 0) {
		t.Fatal("tighter: 여유 비율이 낮은 쪽")
	}
	d := t.TempDir()
	rel := filepath.Join(d, "osrelease")
	oldR, oldC := wslRelease, wslC
	t.Cleanup(func() { wslRelease, wslC = oldR, oldC })
	f0, u0, err := diskUsage(d)
	if err != nil {
		t.Fatal(err)
	}
	wslRelease, wslC = rel, filepath.Join(d, "없는 C")
	if err := os.WriteFile(rel, []byte("6.18.58.1-microsoft-standard-WSL2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !wslHost() {
		t.Fatal("커널 이름에 microsoft → WSL")
	}
	if f, u, err := diskUsage(d); err != nil || f <= 0 || u <= 0 || f0 <= 0 || u0 <= 0 {
		t.Fatalf("C: 못 잼 → 가상 디스크 값 그대로: %v %v %v", f, u, err)
	}
	if err := os.WriteFile(rel, []byte("25.1.0 Darwin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if wslHost() {
		t.Fatal("WSL 아님")
	}
}
