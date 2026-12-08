package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Go 빌드 캐시 줄이기(ht-sweep-gocache-ddir — Go 1.24+ go run·go tool 실행 파일 캐시 <hex2>/<해시>-d/<파일>을 직계 부모가
// <hex2>가 아니라고 건너뛰어 워커마다 수 GB가 영영 쌓였다): <hex2>/<파일>과 <hex2>/<16진>-d/<파일> 가운데 오래된 일반 파일만 지우고,
// 비게 된 <16진>-d 폴더도 지운다. 새 파일·다른 꼴(-d 아닌 폴더, 더 깊은 단계, 캐시 바로 아래 파일)은 건드리지 않는다. dry면 세기만
func TestTrimGocache(t *testing.T) {
	old := time.Now().Add(-48 * time.Hour)
	setup := func(t *testing.T) (string, int64) {
		dir := t.TempDir()
		t.Setenv("GOCACHE", dir)
		var want int64
		for _, f := range []struct {
			rel   string
			old   bool
			count bool
		}{
			{"ab/old-a", true, true},
			{"ab/new-a", false, false},
			{"ab/0123456789abcdef-d/oldbin", true, true},
			{"ab/fedcba9876543210-d/oldbin", true, true},
			{"ab/fedcba9876543210-d/newbin", false, false},
			{"trim.txt", true, false},
			{"ab/not-d-dir/oldfile", true, false},
			{"cd/0123456789abcdef-d/sub/nested", true, false},
		} {
			p := filepath.Join(dir, f.rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, make([]byte, 5000), 0o644); err != nil {
				t.Fatal(err)
			}
			if f.old {
				if err := os.Chtimes(p, old, old); err != nil {
					t.Fatal(err)
				}
			}
			if f.count {
				st, err := os.Lstat(p)
				if err != nil {
					t.Fatal(err)
				}
				want += blocks(st)
			}
		}
		return dir, want
	}
	kept := []string{"ab/new-a", "ab/fedcba9876543210-d/newbin", "ab/fedcba9876543210-d", "trim.txt", "ab/not-d-dir/oldfile",
		"cd/0123456789abcdef-d/sub/nested"}

	t.Run("지움", func(t *testing.T) {
		dir, want := setup(t)
		n, freed, dirs := trimGocache(6, false, dir)
		if n != 3 || freed != want || len(dirs) != 1 {
			t.Fatalf("n=%d freed=%d dirs=%v, 바람 n=3 freed=%d dirs 1개", n, freed, dirs, want)
		}
		for _, rel := range []string{"ab/old-a", "ab/0123456789abcdef-d/oldbin", "ab/0123456789abcdef-d", "ab/fedcba9876543210-d/oldbin"} {
			if lexists(filepath.Join(dir, rel)) {
				t.Errorf("%s가 남음 — 지워야 함", rel)
			}
		}
		for _, rel := range kept {
			if !lexists(filepath.Join(dir, rel)) {
				t.Errorf("%s가 지워짐 — 남겨야 함", rel)
			}
		}
	})

	t.Run("dry는 세기만", func(t *testing.T) {
		dir, want := setup(t)
		n, freed, _ := trimGocache(6, true, dir)
		if n != 3 || freed != want {
			t.Fatalf("n=%d freed=%d, 바람 n=3 freed=%d", n, freed, want)
		}
		for _, rel := range append([]string{"ab/old-a", "ab/0123456789abcdef-d/oldbin", "ab/0123456789abcdef-d", "ab/fedcba9876543210-d/oldbin"}, kept...) {
			if !lexists(filepath.Join(dir, rel)) {
				t.Errorf("dry인데 %s가 지워짐", rel)
			}
		}
	})
}
