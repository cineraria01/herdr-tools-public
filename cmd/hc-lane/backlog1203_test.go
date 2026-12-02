package main

// 2026-12-03 ht-backlog-lane-1203 5번(감사 atpdxrz 낮음 1): 미룬 정리(hc-sweep --later·다음 바퀴)는 저장소·가지로만 묶여, 주차 레인이 다른
// 기계에서 다시 뜬 뒤 원래 기계의 늦은 clean이 새 실행의 refs/merge-pre/<레인>·refs/herdr/stack-done/<레인>을 지웠다(cleanLease → cleanPre가
// 실행을 안 가림). 레인 임대(refs/hc-lanes/<레인> — 실행 하나)가 다른 실행의 것이면 표식도 그 실행의 것이라 두고, 이 실행의 것이거나
// 아무도 안 쥐었을 때만 지운다

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"herdr-tools/internal/verified"
)

func TestLateCleanKeepsOtherRunMarks(t *testing.T) {
	d := t.TempDir()
	bin := buildLane(t, d)
	origin, repo := d+"/o.git", d+"/r"
	env := append(os.Environ(), "HOME="+d, "XDG_STATE_HOME="+d+"/st", "HC_TERMINAL_ID=", "HC_LANE=", "LANE_BRANCH=", "HC_LANE_LEASE=", "HC_LANE_MACHINE=m",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	git := func(dir string, a ...string) string {
		c := exec.Command("git", a...)
		c.Dir, c.Env = dir, env
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", a, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	has := func(ref string) bool {
		return exec.Command("git", "--git-dir="+origin, "rev-parse", "-q", "--verify", ref).Run() == nil
	}
	git(d, "init", "-q", "--bare", "-b", "main", origin)
	git(d, "init", "-q", "-b", "main", repo)
	git(repo, "commit", "-q", "--allow-empty", "-m", "base")
	git(repo, "remote", "add", "origin", origin)
	git(repo, "push", "-q", "origin", "main")
	git(repo, "fetch", "-q", "origin")
	git(repo, "remote", "set-head", "origin", "main")
	head := git(repo, "rev-parse", "HEAD")
	et := git(repo, "hash-object", "-t", "tree", "-w", "/dev/null")
	lease := func(mach string) string {
		return git(repo, "commit-tree", et, "-m", "hc-lane lease lp "+mach+" 2026-12-03T00:00:00Z\n\n1-2-3")
	}
	pre, done := verified.PreRefs+"lp", stackDoneRefs+"lp"
	marks := func() { // 새(또는 지금) 실행이 완료 보고로 올린 표식
		c := git(repo, "commit-tree", head+"^{tree}", "-p", head, "-m", verified.PreMsg("lp", "main", 1))
		git(repo, "push", "-q", "-f", "origin", c+":"+pre, head+":"+done)
	}
	clean := func() string {
		git(repo, "branch", "-f", "lp") // 착지한 레인 가지(기준에 들어감)
		c := exec.Command(bin, "clean", "--repo", repo, "--branch", "lp")
		c.Dir, c.Env = repo, env
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("clean: %v %s", err, o)
		}
		return string(o)
	}

	// 1) 이 기계의 옛 실행(임대 A — 놓은 뒤)을 늦게 정리하는데, 레인은 다른 기계에서 다시 떠 임대 B를 쥐고 표식을 올렸다 → 둘 다 그대로
	a, b := lease("A"), lease("B")
	git(repo, "update-ref", "refs/hc-lease-owners/lp", a)
	git(repo, "push", "-q", "origin", b+":refs/hc-lanes/lp")
	marks()
	o := clean()
	if !has(pre) || !has(done) || !has("refs/hc-lanes/lp") || strings.Contains(o, "미리 검증 표식 지움") {
		t.Fatalf("다른 실행의 표식·임대를 지웠다: pre %v done %v lease %v\n%s", has(pre), has(done), has("refs/hc-lanes/lp"), o)
	}
	if !strings.Contains(o, "미리 검증 표식 보존") {
		t.Errorf("표식을 둔 까닭이 없다:\n%s", o)
	}

	// 2) 임대가 이 실행(A)의 것이면 표식도 이 실행의 것 — 지우고 임대도 놓는다
	git(repo, "update-ref", "refs/hc-lease-owners/lp", a)
	git(repo, "push", "-q", "-f", "origin", a+":refs/hc-lanes/lp")
	marks()
	o = clean()
	if has(pre) || has(done) || has("refs/hc-lanes/lp") {
		t.Fatalf("이 실행의 표식·임대를 두었다: pre %v done %v lease %v\n%s", has(pre), has(done), has("refs/hc-lanes/lp"), o)
	}

	// 3) 아무도 임대를 안 쥐었으면(끝난 실행) 지운다 — 옛 시험 TestCleanDropsPreMark와 같은 길
	marks()
	o = clean()
	if has(pre) || has(done) {
		t.Fatalf("임대 없음인데 표식을 두었다:\n%s", o)
	}
}
