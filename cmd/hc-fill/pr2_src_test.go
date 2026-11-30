package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// prWt: 가짜 레인 작업 트리 — 실제 작업 트리처럼 .git 파일까지(PR 거울은 .git 없는 폴더를 정리된 작업 트리로 본다)
func prWt(d string) error {
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	return os.WriteFile(d+"/.git", []byte("gitdir: 시험\n"), 0o644)
}

// 받은편지 레인이 작업 트리를 정리했는데 그 경로에 git이 아닌 빈 폴더가 남았다(2026-12-01 운영).
// 그 폴더에서 원격을 읽어 「원격 주소에서 GitHub 저장소를 못 읽었다」 거짓 막힘이 갔다 — 작업 트리 없음과 같은 갈래여야 한다
func TestPrSrcShellDirNotWorktree(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "proj")
	bare := filepath.Join(root, "bare.git")
	git := func(dir string, a ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, a...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git(root, "init", "-q", "--bare", bare)
	git(repo, "init", "-q")
	git(repo, "commit", "-q", "--allow-empty", "-m", "c")
	git(repo, "remote", "add", "origin", "https://github.com/o/r.git")
	git(repo, "config", "remote.origin.pushurl", bare) // 올리기는 로컬로 — 망을 안 탄다
	sha := git(repo, "rev-parse", "HEAD")
	wt := repo + ".wt/ln"
	if err := os.MkdirAll(wt, 0o755); err != nil { // git이 아닌 빈 껍데기 폴더
		t.Fatal(err)
	}
	run := func(sub string) string {
		out, err := exec.Command("sh", "-c", X+sPrSrc, "_", wt, sha, "ln", "ln", sub, repo).CombinedOutput()
		if err != nil {
			t.Fatalf("sh: %v\n%s", err, out)
		}
		return string(out)
	}
	if out := run("-"); !strings.Contains(out, "PRX cd") || strings.Contains(out, "noremote") {
		t.Fatalf("완료 보고 레인: 작업 트리 없음(PRX cd)이어야 — %q", out)
	}
	if out := run("sub"); !strings.Contains(out, "URL https://github.com/o/r.git") || strings.Contains(out, "PRX") {
		t.Fatalf("제출 보고 레인: 저장소 폴더로 물러나 원격을 읽어야 — %q", out)
	}
}
