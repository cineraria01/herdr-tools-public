package tests

import (
	"os"
	"path/filepath"
	"testing"
)

// 파일 시스템이 같은 파일로 보는 철자(2026-11-30 ht-linux-verify): macOS(APFS 기본)는 대소문자·자모 분리(NFD)를 가리지 않아
// 「SUB/C.TXT」·NFC 경로로도 sub/c.txt·NFD 파일에 닿는다. 리눅스(ext4 등)는 다른 파일이라, 그 전제로 짠 시험은 OS가 아니라
// 시험 폴더의 파일 시스템을 재서 건너뛴다(docs/ops/linux.md 표).

// needFoldFS: 시험 임시 폴더의 파일 시스템이 대소문자(caseFold)·NFD(nfdFold)를 같은 파일로 보지 않으면 건너뛴다
func needFoldFS(t *testing.T, caseFold, nfdFold bool) {
	t.Helper()
	d, err := os.MkdirTemp(os.Getenv("TMPDIR"), "fsfold.")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(d) //nolint:errcheck // 임시 폴더
	same := func(write, look string) bool {
		if err := os.WriteFile(filepath.Join(d, write), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := os.Stat(filepath.Join(d, look))
		return err == nil
	}
	if caseFold && !same("a.txt", "A.TXT") {
		t.Skip("파일 시스템이 대소문자를 가린다 — 다른 대소문자 철자가 같은 파일이라는 전제(macOS 기본 APFS)")
	}
	if nfdFold && !same("가.txt", "가.txt") { // 자모 분리(ᄀ+ᅡ)로 쓰고 한 글자(가)로 찾는다
		t.Skip("파일 시스템이 NFD·NFC를 다른 이름으로 둔다 — 자모 분리 철자가 같은 파일이라는 전제(macOS APFS)")
	}
}
