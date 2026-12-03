//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGcPidsEmptyCommitOnly(t *testing.T) {
	d := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", d}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "-q", "-b", "main")
	git("config", "commit.gpgsign", "false")
	os.WriteFile(filepath.Join(d, "a.txt"), []byte("a\n"), 0o644)
	git("add", "--", "a.txt")
	git("commit", "-q", "-m", "init")
	baseTip := git("rev-parse", "HEAD")
	git("commit", "-q", "--allow-empty", "-m", "empty")
	emptyTip := git("rev-parse", "HEAD")

	oldOn, oldCore, oldRepo, oldSets := on, core, repo, gcPidSets
	on, core, repo, gcPidSets = "", "", d, map[string]map[string]bool{}
	t.Cleanup(func() { on, core, repo, gcPidSets = oldOn, oldCore, oldRepo, oldSets })

	set, ok := gcPids(baseTip + ".." + emptyTip)
	if !ok || len(set) != 0 {
		t.Fatalf("gcPids(빈 커밋만) = (%v, %v), want (empty map, true)", set, ok)
	}
}

func TestRgcBadTimestampKeepsRef(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git 없음")
	}
	root := t.TempDir()
	orig := filepath.Join(root, "origin.git")
	work := filepath.Join(root, "work")
	bin := filepath.Join(root, "bin")
	os.MkdirAll(bin, 0o755)
	runGit := func(dir string, args ...string) string {
		t.Helper()
		c := exec.Command(realGit, args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	runGit(root, "init", "--bare", "-q", orig)
	runGit(root, "init", "-q", "-b", "main", work)
	runGit(work, "config", "commit.gpgsign", "false")
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("a\n"), 0o644)
	runGit(work, "add", "--", "a.txt")
	runGit(work, "commit", "-q", "-m", "init")
	runGit(work, "remote", "add", "origin", orig)
	runGit(work, "push", "-q", "origin", "main", "HEAD:refs/heads/badts")
	runGit(work, "fetch", "-q", "origin")

	os.WriteFile(filepath.Join(bin, "git"), []byte(`#!/bin/sh
for a; do
  if [ "$a" = "--format=%ct" ]; then
    echo ""
    exit 0
  fi
done
exec "$REALGIT" "$@"
`), 0o755)
	t.Setenv("REALGIT", realGit)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	oldOn, oldCore, oldRepo, oldBase, oldBref := on, core, repo, base, bref
	oldRemote, oldDry, oldNow, oldSecs, oldErr, oldKeep := remote, dry, gcNow, gcSecs, gcErr, gcKeepRe
	on, core, repo, base, bref = "", "", work, "main", "refs/remotes/origin/main"
	remote, dry, gcNow, gcSecs, gcErr, gcKeepRe = true, false, 1800000000, 86400, false, nil
	t.Cleanup(func() {
		on, core, repo, base, bref = oldOn, oldCore, oldRepo, oldBase, oldBref
		remote, dry, gcNow, gcSecs, gcErr, gcKeepRe = oldRemote, oldDry, oldNow, oldSecs, oldErr, oldKeep
	})

	rgc("refs/heads/")
	if !gcErr {
		t.Fatalf("커밋 시각을 못 읽었는데 gcErr=false")
	}
	refs := runGit(orig, "for-each-ref", "--format=%(refname)", "refs/heads/badts")
	if refs != "refs/heads/badts" {
		t.Fatalf("커밋 시각을 못 읽은 원격 가지를 지워 버렸다: %q", refs)
	}
}
