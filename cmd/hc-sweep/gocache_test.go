package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Go 빌드 캐시 줄이기(ht-sweep-gocache-ddir — Go 1.24+ go run·go tool 실행 파일 캐시 <hex2>/<해시>-d/<파일>을 직계 부모가
// <hex2>가 아니라고 건너뛰어 워커마다 수 GB가 영영 쌓였다): <hex2>/<파일>과 <hex2>/<16진>-d/<파일> 가운데 오래된 일반 파일만 지우고,
// 비게 된 <16진>-d 폴더도 지운다. 새 파일·다른 꼴(-d 아닌 폴더, 더 깊은 단계, 캐시 바로 아래 파일)은 건드리지 않는다. dry면 세기만.
// go는 -d 실행 파일을 쓸 때 안쪽 파일이 아니라 <해시>-d 폴더의 mtime만 새로 하니(ht-sweep-ddir-mtime), 폴더 mtime이 최근이면
// 안쪽 파일이 오래돼도 남긴다 — 폴더와 안쪽 파일이 둘 다 오래된 것만 지운다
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
			{"ab/0123456789abcdef-d/oldbin", true, true},   // 폴더도 오래됨 → 지움
			{"ab/1111111111111111-d/oldbin", true, false},  // 폴더 mtime이 최근(쓰는 중) → 남김
			{"ab/2222222222222222-d/newbin", false, false}, // 안쪽 파일이 최근 → 남김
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
		// -d 폴더 mtime은 안쪽 파일을 다 만든 뒤에 맞춘다(파일 생성이 폴더 mtime을 덮는다). 실제 go처럼 쓰는 폴더만 최근
		for rel, t0 := range map[string]time.Time{
			"ab/0123456789abcdef-d": old,
			"ab/1111111111111111-d": time.Now().Add(-time.Hour),
			"ab/2222222222222222-d": old,
		} {
			if err := os.Chtimes(filepath.Join(dir, rel), t0, t0); err != nil {
				t.Fatal(err)
			}
		}
		return dir, want
	}
	kept := []string{"ab/new-a", "ab/1111111111111111-d/oldbin", "ab/1111111111111111-d", "ab/2222222222222222-d/newbin",
		"ab/2222222222222222-d", "trim.txt", "ab/not-d-dir/oldfile", "cd/0123456789abcdef-d/sub/nested"}

	t.Run("지움", func(t *testing.T) {
		dir, want := setup(t)
		n, freed, dirs := trimGocache(6, false, dir)
		if n != 2 || freed != want || len(dirs) != 1 {
			t.Fatalf("n=%d freed=%d dirs=%v, 바람 n=2 freed=%d dirs 1개", n, freed, dirs, want)
		}
		for _, rel := range []string{"ab/old-a", "ab/0123456789abcdef-d/oldbin", "ab/0123456789abcdef-d"} {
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
		if n != 2 || freed != want {
			t.Fatalf("n=%d freed=%d, 바람 n=2 freed=%d", n, freed, want)
		}
		for _, rel := range append([]string{"ab/old-a", "ab/0123456789abcdef-d/oldbin", "ab/0123456789abcdef-d"}, kept...) {
			if !lexists(filepath.Join(dir, rel)) {
				t.Errorf("dry인데 %s가 지워짐", rel)
			}
		}
	})
}
