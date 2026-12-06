package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPreStackReadyAvoidsFalseConflict: 쌓아 띄움 미리 검증 표식(stack=pred@P)이
// 선행 착지 전에는 false(보류), 선행이 merge-done으로 착지한 뒤에는 m.stk[sha]를 채워
// specStack이 선행 커밋을 건너뛰고 충돌 없이 후보 트리를 짓는지 검증한다.
func TestPreStackReadyAvoidsFalseConflict(t *testing.T) {
	d := t.TempDir()
	origin := filepath.Join(d, "origin.git")
	repo := filepath.Join(d, "repo")
	g := func(dir string, a ...string) string {
		t.Helper()
		c := exec.Command("git", a...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	g(d, "init", "-q", "--bare", "-b", "main", origin)
	g(d, "clone", "-q", origin, repo)
	if err := os.WriteFile(filepath.Join(repo, "doc.md"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g(repo, "add", "doc.md")
	g(repo, "commit", "-qm", "init")
	g(repo, "push", "-q", "origin", "HEAD:main")

	// 선행 커밋 P: doc.md를 v2로 바꿈
	if err := os.WriteFile(filepath.Join(repo, "doc.md"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g(repo, "add", "doc.md")
	g(repo, "commit", "-qm", "pred: v2")
	predP := g(repo, "rev-parse", "HEAD")

	// 쌓인 후속 커밋 S: app.ts만 추가(부모는 predP)
	if err := os.WriteFile(filepath.Join(repo, "app.ts"), []byte("export const x = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g(repo, "add", "app.ts")
	g(repo, "commit", "-qm", "sub: add app")
	subS := g(repo, "rev-parse", "HEAD")

	// main에는 선행이 다른 방식(문서 접기 등)으로 착지돼 doc.md가 v2-folded가 됨(선행 커밋 P를 그대로 rebase하면 충돌!)
	g(repo, "checkout", "-q", "origin/main")
	if err := os.WriteFile(filepath.Join(repo, "doc.md"), []byte("v2-folded\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g(repo, "add", "doc.md")
	g(repo, "commit", "-qm", "pred: landed folded")
	mainHead := g(repo, "rev-parse", "HEAD")
	g(repo, "push", "-q", "origin", "HEAD:main")

	// merge-done/pred 커밋 생성(부모 = predP)
	et := g(repo, "hash-object", "-t", "tree", "-w", "/dev/null")
	doneC := g(repo, "commit-tree", et, "-p", predP, "-m", "done pred")
	g(repo, "push", "-q", "origin", doneC+":refs/merge-done/pred")

	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}

	m := &M{
		base: "main",
		B:    mainHead,
		mwr:  filepath.Join(d, "wt"),
		lgf:  filepath.Join(d, "m.log"),
		qs:   mainHead + "\trefs/heads/main\n",
	}
	if err := os.MkdirAll(m.mwr, 0o755); err != nil {
		t.Fatal(err)
	}
	pm := preMark{lane: "sub", sha: subS, base: "main", pred: "pred", pp: predP, ok: true}

	// 1. merge-done 전에는 보류(false)
	if m.preStackReady(pm) {
		t.Fatal("선행 착지 전에는 preStackReady=false여야")
	}

	// 2. merge-done/pred 가 원격에 있으면 true + m.stk[subS] 설정 + specStack 충돌 없이 성공
	m.qs += doneC + "\trefs/merge-done/pred\n"
	if !m.preStackReady(pm) {
		t.Fatal("선행 착지 뒤에는 preStackReady=true여야")
	}
	if m.stk[subS].p != predP {
		t.Fatalf("m.stk[subS].p = %q, 기대 %q", m.stk[subS].p, predP)
	}
	tree, ok, built := m.specStack(mainHead, []string{subS})
	if !ok || !built || len(tree) != 40 {
		t.Fatalf("specStack 실패(거짓 충돌?): tree=%q ok=%v built=%v", tree, ok, built)
	}
}
