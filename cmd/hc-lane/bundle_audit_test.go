package main

// ht-full-audit-fix 항목 12 ⑤: 번들 착지가 이 실행의 임대(refs/hc-lanes/<레인>)를 놓고, clean이 번들 브랜치에 착지한(착지 표식이 쥔)
// 하위 레인을 착지 완료로 본다

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundleLandLeaseAndCleanKept(t *testing.T) {
	origin, clone := initBundleRepo(t, true)
	oldRepo, oldBref, oldRemote, oldBase, oldName, oldBranch := repo, bref, remote, base, name, branch
	repo, bref, remote, base = clone, "origin/main", true, "main"
	defer func() {
		repo, bref, remote, base, name, branch = oldRepo, oldBref, oldRemote, oldBase, oldName, oldBranch
	}()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(clone); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"XDG_DATA_HOME": t.TempDir(), "HC_LANE": "sub-a", "HC_LANE_BUNDLE": "feat-alpha", "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"} {
		t.Setenv(k, v)
	}
	// 이 실행의 임대(빈 트리 커밋, 제목 「hc-lane lease <레인> …」)
	et, _ := gitOutQ("hash-object", "-t", "tree", "-w", "--stdin")
	if et == "" {
		t.Fatal("빈 트리 만들기 실패")
	}
	lease, rc := gitOutQ("commit-tree", et, "-m", "hc-lane lease sub-a m-test")
	if rc != 0 || gitRunQ("push", "-q", "origin", lease+":refs/hc-lanes/sub-a") != 0 {
		t.Fatal("임대 만들기 실패")
	}
	t.Setenv("HC_LANE_LEASE", lease)
	if err := os.WriteFile(filepath.Join(clone, "sub.txt"), []byte("part1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if gitRunQ("add", "sub.txt") != 0 || gitRunQ("commit", "-qm", "sub-a: 일") != 0 {
		t.Fatal("테스트 커밋 실패")
	}
	if rc := bundleLand("feat-alpha"); rc != 0 {
		t.Fatalf("bundleLand 종료 %d", rc)
	}
	if o, _ := exec.Command("git", "--git-dir", origin, "for-each-ref", "refs/hc-lanes/").CombinedOutput(); strings.TrimSpace(string(o)) != "" {
		t.Fatalf("번들 착지 뒤 임대가 남음: %s", o)
	}
	// clean: 기준(origin/main)에 없는 HEAD를 레인 착지 표식(refs/hc-landed/sub-a/<초>)이 쥐면 착지됨
	head, _ := gitOutQ("rev-parse", "HEAD")
	if gitRunQ("merge-base", "--is-ancestor", head, "origin/main") == 0 {
		t.Fatal("시험 전제: HEAD가 main에 없어야")
	}
	name, branch = "sub-a", "main"
	var m laneMarks
	m.load("시험")
	if !m.kept(head, "시험 HEAD", "") {
		t.Fatalf("번들에 착지한 하위 레인 HEAD를 착지됨으로 보지 않음: %q", m.lrr)
	}
	// 다른 레인의 표식은 이 레인 커밋을 쥐지 않는다
	name = "sub-b"
	var o laneMarks
	o.load("시험")
	if o.kept(head, "시험 HEAD", "") {
		t.Fatal("남의 레인 착지 표식으로 거둠")
	}
}
