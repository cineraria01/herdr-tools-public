package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/verified"
)

func initBundleRepo(t *testing.T, withKeyScript bool) (origin, clone string) {
	t.Helper()
	d := t.TempDir()
	origin = filepath.Join(d, "origin.git")
	clone = filepath.Join(d, "repo")
	run := func(dir string, cmd ...string) string {
		t.Helper()
		c := exec.Command(cmd[0], cmd[1:]...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%v 실패: %v\n%s", cmd, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	run(d, "git", "init", "-q", "--bare", "-b", "main", origin)
	run(d, "git", "clone", "-q", origin, clone)
	if withKeyScript {
		if err := os.MkdirAll(filepath.Join(clone, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		sc := "#!/bin/sh\nif [ -n \"${HERDR_VERIFY_KEY-}\" ]; then echo testkey1; exit 0; fi\nexit 0\n"
		if err := os.WriteFile(filepath.Join(clone, ".claude/herdr-verify.sh"), []byte(sc), 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := os.WriteFile(filepath.Join(clone, "a.txt"), []byte("init\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(clone, "git", "add", "-A")
	run(clone, "git", "commit", "-qm", "init")
	run(clone, "git", "push", "-q", "origin", "HEAD:main")
	return origin, clone
}

func TestWorkerVerifyUploadAndKeyGuard(t *testing.T) {
	t.Run("열쇠 모드 스크립트 있음 — 깨끗한 표식 트리 업로드", func(t *testing.T) {
		origin, clone := initBundleRepo(t, true)
		wd, _ := os.Getwd()
		defer os.Chdir(wd)
		if err := os.Chdir(clone); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HC_LANE_MACHINE", "m-test")
		sha, _ := gitOutQ("rev-parse", "HEAD")
		tree, _ := gitOutQ("rev-parse", "HEAD^{tree}")
		mp, _ := gitOutQ("rev-parse", "--path-format=absolute", "--git-path", "herdr-verified-tree")
		if err := os.WriteFile(mp, []byte(fmt.Sprintf("%s %d\n", tree, time.Now().Unix())), 0o644); err != nil {
			t.Fatal(err)
		}
		blob, _ := gitOutQ("rev-parse", "HEAD:.claude/herdr-verify.sh")
		has := func() bool {
			return exec.Command("git", "--git-dir", origin, "show-ref", "-q", verified.Prefix+tree).Run() == nil
		}
		// ht-full-audit-fix 22: 열쇠 표식(검증이 전체 통과 때 남김)이 없거나·스크립트 blob·툴체인 열쇠가 지금과 다르면 올리지 않는다
		for _, k := range []string{"", tree + " " + blob + " otherkey\n", tree + " " + strings.Repeat("0", 40) + " testkey1\n", strings.Repeat("1", 40) + " " + blob + " testkey1\n"} {
			os.Remove(mp + ".key")
			if k != "" {
				if err := os.WriteFile(mp+".key", []byte(k), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			workerVerifyUpload(sha, "main")
			if has() {
				t.Fatalf("열쇠 표식 %q 로 원격 증명을 올렸다", k)
			}
		}
		if err := os.WriteFile(mp+".key", []byte(tree+" "+blob+" testkey1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		workerVerifyUpload(sha, "main")
		if !has() {
			t.Fatalf("refs/herdr/verified/%s 미생성", tree)
		}
	})

	t.Run("열쇠 모드 없음 — 업로드하지 않음", func(t *testing.T) {
		origin, clone := initBundleRepo(t, false)
		wd, _ := os.Getwd()
		defer os.Chdir(wd)
		if err := os.Chdir(clone); err != nil {
			t.Fatal(err)
		}
		sha, _ := gitOutQ("rev-parse", "HEAD")
		tree, _ := gitOutQ("rev-parse", "HEAD^{tree}")
		mp, _ := gitOutQ("rev-parse", "--path-format=absolute", "--git-path", "herdr-verified-tree")
		if err := os.WriteFile(mp, []byte(fmt.Sprintf("%s %d\n", tree, time.Now().Unix())), 0o644); err != nil {
			t.Fatal(err)
		}
		workerVerifyUpload(sha, "main")
		c := exec.Command("git", "--git-dir", origin, "show-ref", verified.Prefix+tree)
		if o, err := c.CombinedOutput(); err == nil {
			t.Fatalf("열쇠 모드 없는 저장소인데 참조를 올렸다: %s", o)
		}
	})
}

func TestBundleFromAndLand(t *testing.T) {
	origin, clone := initBundleRepo(t, true)
	oldRepo, oldBref, oldRemote, oldBase := repo, bref, remote, base
	repo, bref, remote, base = clone, "origin/main", true, "main"
	defer func() { repo, bref, remote, base = oldRepo, oldBref, oldRemote, oldBase }()

	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("HC_LANE", "sub-a")
	t.Setenv("HC_LANE_BUNDLE", "feat-alpha")
	got := bundleFrom("origin/main")
	if len(got) != 40 {
		t.Fatalf("bundleFrom = %q, 기대 40자 SHA", got)
	}
	c := exec.Command("git", "--git-dir", origin, "show-ref", "refs/heads/bundle/feat-alpha")
	if o, err := c.CombinedOutput(); err != nil || !strings.Contains(string(o), got) {
		t.Fatalf("원격 bundle/feat-alpha 브랜치 미생성 또는 SHA 불일치: %v %s (got=%s)", err, o, got)
	}

	// 커밋 하나 만들고 bundleLand로 origin/bundle/feat-alpha에 직접 착지
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(clone); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	if err := os.WriteFile(filepath.Join(clone, "sub.txt"), []byte("part1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if gitRunQ("add", "sub.txt") != 0 || gitRunQ("commit", "-qm", "sub1") != 0 {
		t.Fatal("테스트 커밋 실패")
	}
	if rc := bundleLand("feat-alpha"); rc != 0 {
		t.Fatalf("bundleLand 종료 %d, 기대 0", rc)
	}
	out, err := exec.Command("git", "--git-dir", origin, "show", "bundle/feat-alpha:sub.txt").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "part1" {
		t.Fatalf("bundle/feat-alpha에 sub.txt 미반영: %v %q", err, string(out))
	}
	if _, err := exec.Command("git", "--git-dir", origin, "show", "main:sub.txt").CombinedOutput(); err == nil {
		t.Fatal("main에는 아직 들어가지 않아야 한다")
	}
}
