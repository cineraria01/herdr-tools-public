package main

import (
	"os"
	"path/filepath"
	"testing"
)

// ht-full-audit-fix 1: 검증 기계의 디스크(메모리 디스크 포함)가 가득 차 시험·빌드가 「no space left on device」로 실패한 로그는 제출의
// 시험 실패(test=1)가 아니라 환경 실패다 — firstFail은 빈 값(모름 — 병합기가 직접 검증). 착지 로그 근거(scanFail test=false)는 그대로 보인다
func TestFirstFailENOSPC(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	log := "=== RUN   TestX\n    x_test.go:12: write /tmp/a: no space left on device\n--- FAIL: TestX (0.01s)\nFAIL\nFAIL\therdr-tools/x\t0.1s\n"
	if err := os.WriteFile(p, []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := firstFail(p, 0); got != "" {
		t.Fatalf("ENOSPC 로그를 시험 실패로 읽었다: %q", got)
	}
	if got := scanFail(p, 0, false); got == "" {
		t.Fatal("착지 로그 근거(test=false)는 그대로 실패 줄을 보여야")
	}
	b := "# herdr-tools/x\n/usr/lib/go/pkg/tool/link: write $WORK/b001/x.test: no space left on device\nFAIL\therdr-tools/x [build failed]\n"
	if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := firstFail(p, 0); got != "" {
		t.Fatalf("링크 ENOSPC(build failed)를 시험 실패로 읽었다: %q", got)
	}
}
