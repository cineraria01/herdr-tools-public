package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/verified"
)

// ht-full-audit-fix 22: 워커 검증 증명 재사용(specTryVerified)은 원격 refs/herdr/verified/<트리> 참조가 「있다」만으로 추측 통과(specPass)로
// 올렸다 — 옛 꼴·다른 스크립트 blob·다른 툴체인 열쇠의 기록도 통과가 됐다. 착지 건너뛰기와 같은 판정(verified.Lookup — 트리·스크립트
// blob·이 기계 열쇠)이 있음일 때만 올린다
func TestSpecTryVerifiedNeedsMatchingRecord(t *testing.T) {
	d := t.TempDir()
	origin, clone := filepath.Join(d, "o.git"), filepath.Join(d, "c")
	for k, v := range map[string]string{"HOME": d, "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_AUTHOR_NAME": "t",
		"GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t", "BASH_ENV": ""} {
		t.Setenv(k, v)
	}
	g := func(dir string, a ...string) string {
		t.Helper()
		c := exec.Command("git", a...)
		c.Dir = dir
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	g(d, "init", "-q", "--bare", "-b", "main", origin)
	g(d, "clone", "-q", origin, clone)
	os.MkdirAll(clone+"/.claude", 0o755)
	os.WriteFile(clone+"/.claude/herdr-verify.sh", []byte("#!/bin/sh\nif [ -n \"${HERDR_VERIFY_KEY-}\" ]; then echo testkey1; exit 0; fi\nexit 0\n"), 0o755)
	g(clone, "add", "-A")
	g(clone, "commit", "-qm", "base")
	base := g(clone, "rev-parse", "HEAD")
	os.WriteFile(clone+"/a.txt", []byte("a\n"), 0o644)
	g(clone, "add", "a.txt")
	g(clone, "commit", "-qm", "lane")
	sha, tree := g(clone, "rev-parse", "HEAD"), g(clone, "rev-parse", "HEAD^{tree}")
	g(clone, "push", "-q", "origin", "HEAD:main")
	blob := g(clone, "rev-parse", "HEAD:.claude/herdr-verify.sh")
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(clone); err != nil {
		t.Fatal(err)
	}
	oldRK := rk
	defer func() { rk = oldRK }()
	rk = map[string]string{"merger_trust_worker_verify": "1"}
	try := func() bool {
		rec := g(clone, "ls-remote", "origin", verified.Prefix+tree)
		c := &specCtx{refs: map[string]string{verified.Prefix + tree: strings.Fields(rec + " -")[0]}}
		m := &M{B: base}
		_, ok := m.specTryVerified(c, []specStep{{g: newGroup([]entry{{s: sha, l: "lane-a"}}), parent: base}}, time.Now().Unix())
		return ok
	}
	// 다른 툴체인 열쇠의 기록
	bad := g(clone, "commit-tree", tree, "-m", "herdr-verified tree="+tree+" script="+blob+" tool=otherkey machine=x at=1")
	g(clone, "push", "-q", "origin", bad+":"+verified.Prefix+tree)
	if try() {
		t.Fatal("열쇠가 다른 기록으로 추측 통과에 올렸다")
	}
	// 맞는 기록(같은 트리·스크립트·이 기계 열쇠)은 올린다
	g(clone, "push", "-q", "origin", ":"+verified.Prefix+tree)
	if st := verified.Record(".", verified.Rec{Tree: tree, Machine: "w", At: 1}, io.Discard); st != gitx.Yes {
		t.Fatalf("Record = %v", st)
	}
	if !try() {
		t.Fatal("맞는 기록인데 올리지 않았다")
	}
}
