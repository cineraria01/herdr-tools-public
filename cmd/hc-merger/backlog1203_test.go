package main

// 2026-12-03 ht-backlog-lane-1203 4번(감사 atpcpv1 낮음 2): 「제출 전 미리/제출 뒤 추측」 가름(preWhen)이 큐 이름의 초에 기대어, 다시 지은
// 이름(requeue·restack·prhold — 이름 초 = 다시 넣은 때)이면 제출 뒤 띄운 추측을 「제출 전」으로 셌다. 제출 시각은 제출 기록
// (refs/merge-queue-meta 커밋 — requeue는 그 커밋을 그대로 옮긴다)의 커밋 시각으로 본다. 기록이 없는 손 제출만 큐 이름으로

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreWhenFromSubmitRecord(t *testing.T) {
	d := t.TempDir()
	git := func(env []string, a ...string) string {
		c := exec.Command("git", a...)
		c.Dir, c.Env = d, append(os.Environ(), env...)
		b, err := c.Output()
		if err != nil {
			t.Fatalf("git %v: %v", a, err)
		}
		return strings.TrimSpace(string(b))
	}
	id := []string{"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"}
	git(nil, "init", "-q")
	et := git(nil, "hash-object", "-t", "tree", "-w", "/dev/null")
	sub := git(append(id, "GIT_COMMITTER_DATE=@1795990000 +0000"), "commit-tree", et, "-m", "sub")
	// 제출 기록: 1796000000에 냄(레인 제출 때의 커밋 — 다시 넣어도 그대로)
	rec := git(append(id, "GIT_COMMITTER_DATE=@1796000000 +0000"), "commit-tree", et, "-p", sub, "-m", "merge-queue lane=l id=x")
	t.Chdir(d)
	skip := "hc-lane land: 이 트리는 이미 검증 통과(x) — HERDR_VERIFIED_TREE를 검증에 넘긴다\n건너뜀 검증 — 이 트리(t)는 이미 통과(refs/herdr/verified)\n"
	// 반송 뒤 다시 넣어 이름이 1796000600이 된 제출 — 추측은 처음 제출 뒤(1796000300)에 띄웠다
	requeued := []entry{{q: "refs/merge-queue/1796000600-l", s: sub, l: "l", m: rec}}
	for _, c := range []struct {
		name string
		at   int64
		b    []entry
		want string
	}{
		{"다시 넣은 이름이어도 제출 뒤", 1796000300, requeued, "제출 뒤 추측 "},
		{"제출 기록보다 앞이면 제출 전", 1795999000, requeued, "제출 전 미리 "},
		{"손 제출(기록 없음)은 큐 이름", 1796000300, []entry{{q: "refs/merge-queue/1796000600-l", s: sub, l: "l", m: "-"}}, "제출 전 미리 "},
		{"기록을 못 읽으면 가름 없음", 1796000300, []entry{{q: "refs/merge-queue/1796000600-l", s: sub, l: "l", m: strings.Repeat("0", 40)}}, ""},
	} {
		m := &M{vw: vwhy{why: "통과", id: "0123abcd", mach: "v1", at: c.at}, lgf: filepath.Join(d, "l.log"), b: c.b}
		if err := os.WriteFile(m.lgf, []byte(skip), 0o666); err != nil {
			t.Fatal(err)
		}
		if got := m.preWhen(); got != c.want {
			t.Errorf("%s: %q, 바람 %q", c.name, got, c.want)
		}
	}
}
