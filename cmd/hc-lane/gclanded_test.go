//go:build !windows

package main

// ht-stop-first-gaps(감사 land L-2): 착지 때 rebase로 문맥이 바뀌어 커밋마다의 patch-id(--verbatim)가 달라지면, gc가 다른 기계의 옛 작업 트리·
// 로컬 가지를 「안 들어감」으로 판정해 24시간 뒤에도 영영 남겼다(12-02 손으로 옮긴 레인 다섯 — 하나는 12번). 착지 표식
// refs/hc-landed/<레인>/<초>가 있고 대기열 줄이 끝났고 레인 몫이 착지 몫과 패치가 같으면 거두고, 원격 레인·주차 가지도 패치가 같을 때만 놓는다

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type glFx struct {
	t       *testing.T
	O, R, D string
}

func (f *glFx) git(dir string, args ...string) string {
	f.t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	b, err := c.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}

func (f *glFx) edit(dir, file, body, msg string) string {
	f.t.Helper()
	os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644)
	f.git(dir, "add", "--", file)
	f.git(dir, "commit", "-q", "-m", msg)
	return f.git(dir, "rev-parse", "HEAD")
}

// lane: 레인 작업 트리(커밋 둘 — 4줄째를 고침·새 파일) → main이 2줄째를 고친 뒤 그 위로 rebase해 착지(문맥이 달라 커밋 patch-id --verbatim이
// 다르다). 착지 표식 C는 실물 꼴로 레인 커밋 위에 묶음의 다른 레인 커밋과 착지 훅의 접기 커밋이 얹힌 맨 위(감사 atpfgvk 중간 1 — C~k..C 누적
// 비교는 이 꼴에서 늘 「다름」이었다). 표식은 mark일 때, 원격 레인 가지·주차 가지는 옛 HEAD. 돌려주는 것은 (작업 트리, 옛 HEAD)
func (f *glFx) lane(ln string, mark bool) (string, string) {
	f.t.Helper()
	W := f.R + ".wt/" + ln
	f.git(f.R, "fetch", "-q", "origin")
	f.git(f.R, "worktree", "add", "-q", "-b", ln, W, "origin/main")
	file := ln + ".txt"
	base := f.edit(W, file, "1\n2\n3\n4\n5\n", "base "+ln)
	f.git(W, "push", "-q", "origin", "HEAD:main")
	f.edit(W, file, "1\n2\n3\nfour\n5\n", ln)
	h := f.edit(W, "b-"+file, "b\n", ln+" 둘째")
	f.git(W, "push", "-q", "origin", "HEAD:refs/heads/"+ln, "HEAD:refs/park/"+ln)
	// 다른 레인이 2줄째를 고쳐 먼저 착지 → 이 레인은 rebase해 착지, 같은 묶음의 다른 레인 커밋과 접기 커밋이 위에
	S := filepath.Join(f.D, "seed-"+ln)
	f.git(f.D, "clone", "-q", f.O, S)
	f.edit(S, file, "1\ntwo\n3\n4\n5\n", "other "+ln)
	f.git(S, "fetch", "-q", "origin", "refs/heads/"+ln)
	f.git(S, "cherry-pick", base+"..FETCH_HEAD")
	f.edit(S, "batch-"+file, "batch\n", "같은 묶음의 다른 레인")
	f.edit(S, "prd-"+file, "prd\n", "docs(prd): 접기 (herdr-land 자동)")
	push := []string{"push", "-q", "origin", "HEAD:main"}
	if mark {
		push = append(push, "HEAD:refs/hc-landed/"+ln+"/"+strconv.FormatInt(time.Now().Unix(), 10))
	}
	f.git(S, push...)
	f.git(f.R, "fetch", "-q", "origin")
	return W, h
}

func (f *glFx) oref(ref string) bool {
	return exec.Command("git", "-C", f.O, "show-ref", "-q", "--verify", ref).Run() == nil
}

func newGlFx(t *testing.T, queue string) *glFx {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git 없음")
	}
	D, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &glFx{t: t, O: D + "/origin.git", R: D + "/repo", D: D}
	f.git(D, "init", "-q", "--bare", "-b", "main", f.O)
	f.git(D, "clone", "-q", f.O, f.R)
	f.git(f.R, "config", "commit.gpgsign", "false")
	f.git(f.R, "commit", "-q", "--allow-empty", "-m", "root")
	f.git(f.R, "push", "-q", "origin", "HEAD:main")
	bin, fill := t.TempDir(), t.TempDir()
	os.WriteFile(bin+"/hc", []byte("#!/bin/sh\necho '{\"terminals\":[]}'\n"), 0o755) // 지우기 직전 터미널 재확인 — 아무도 안 씀
	os.WriteFile(fill+"/queue.tsv", []byte(queue), 0o644)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HC_FILL_DATA", fill)
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	o := []any{on, core, repo, bref, blab, base, remote, dry, gcMins, gcMarks, gcSameLanes, gcDn, gcKn, gcErr, gcPidSets}
	t.Cleanup(func() {
		on, core, repo, bref, blab, base, remote, dry = o[0].(string), o[1].(string), o[2].(string), o[3].(string), o[4].(string), o[5].(string), o[6].(bool), o[7].(bool)
		gcMins, gcMarks, gcSameLanes, gcDn, gcKn, gcErr = o[8].(int64), o[9].(map[string]string), o[10].([]string), o[11].(int), o[12].(int), o[13].(bool)
		gcPidSets = o[14].(map[string]map[string]bool)
	})
	on, core, repo, bref, blab, base, remote, dry = "", "", f.R, "refs/remotes/origin/main", "origin/main", "main", true, false
	gcMins, gcMarks, gcSameLanes, gcDn, gcKn, gcErr = 0, map[string]string{}, nil, 0, 0, false
	gcPidSets = map[string]map[string]bool{}
	return f
}

// 대기열 줄 끝(착지)·착지 표식·패치 같음: 고치기 전에는 「안 들어감」으로 작업 트리·가지·원격 레인 가지·주차 가지가 모두 남았다
func TestGcLandedSamePatchCollected(t *testing.T) {
	row := strings.Join([]string{"gl-a", "app", "b", "-", "-", "up", "m", "m/t1", "-", "t", "-", "-", "normal", "-", "-", "-", "r1", "-", "착지", "1", "abcd1234"}, "\t") + "\n"
	f := newGlFx(t, row)
	W, h := f.lane("gl-a", true)
	if _, r := gin(h); r != 1 {
		t.Fatalf("장면 전제: 커밋마다의 patch-id로는 안 들어감이어야(종료 %d)", r)
	}
	gcWorktree(gcRec{W, h, "refs/heads/gl-a", "-"}, nil, "main")
	gcLandedRelease()
	if _, err := os.Stat(W); !os.IsNotExist(err) || gcErr {
		t.Fatalf("착지와 패치가 같은 옛 작업 트리를 거두지 않음(오류 %v)", gcErr)
	}
	if exec.Command("git", "-C", f.R, "show-ref", "-q", "--verify", "refs/heads/gl-a").Run() == nil {
		t.Fatal("로컬 가지가 남음")
	}
	if f.oref("refs/heads/gl-a") || f.oref("refs/park/gl-a") {
		t.Fatal("원격 레인 가지·주차 가지를 놓지 않음")
	}
}

// 남기는 쪽: 착지 표식 없음 · 대기열 줄이 아직 안 끝남 · 대기열 모름 · 착지 뒤 더 고친 원격 주차 가지(패치 다름)
func TestGcLandedSamePatchKept(t *testing.T) {
	live := strings.Join([]string{"gl-c", "app", "b", "-", "-", "up", "m", "m/t1", "-", "t", "-", "-", "normal", "-", "-", "-", "r1"}, "\t") + "\n"
	f := newGlFx(t, live)
	Wb, hb := f.lane("gl-b", false) // 착지 표식 없음(대기열에 줄도 없음 — 끝남)
	gcWorktree(gcRec{Wb, hb, "refs/heads/gl-b", "-"}, nil, "main")
	Wc, hc := f.lane("gl-c", true) // 대기열 줄이 아직 떠 있음
	gcWorktree(gcRec{Wc, hc, "refs/heads/gl-c", "-"}, nil, "main")
	for _, w := range []string{Wb, Wc} {
		if _, err := os.Stat(w); err != nil {
			t.Fatalf("남겨야 할 작업 트리를 지움: %s", w)
		}
	}
	if len(gcSameLanes) != 0 {
		t.Fatalf("거둘 레인으로 셈: %v", gcSameLanes)
	}

	Wd, hd := f.lane("gl-d", true)
	t.Setenv("HC_FILL_DATA", t.TempDir()) // 이 기계에 대기열 없음 — 모름
	gcWorktree(gcRec{Wd, hd, "refs/heads/gl-d", "-"}, nil, "main")
	if _, err := os.Stat(Wd); err != nil {
		t.Fatal("대기열을 모르는데 지움")
	}

	// 대기열 끝남·착지·옛 작업 트리 같음이지만 원격 주차 가지는 착지 뒤 더 고침 — 작업 트리는 거두고 주차 가지는 남김
	t.Setenv("HC_FILL_DATA", t.TempDir())
	os.WriteFile(os.Getenv("HC_FILL_DATA")+"/queue.tsv", nil, 0o644)
	We, he := f.lane("gl-e", true)
	S := filepath.Join(f.D, "more")
	f.git(f.D, "clone", "-q", f.O, S)
	f.git(S, "fetch", "-q", "origin", "refs/park/gl-e")
	f.git(S, "checkout", "-q", "FETCH_HEAD")
	f.edit(S, "more.txt", "more\n", "더 고침")
	f.git(S, "push", "-q", "-f", "origin", "HEAD:refs/park/gl-e")
	gcWorktree(gcRec{We, he, "refs/heads/gl-e", "-"}, nil, "main")
	gcLandedRelease()
	if _, err := os.Stat(We); !os.IsNotExist(err) {
		t.Fatal("옛 작업 트리는 거둬야")
	}
	if !f.oref("refs/park/gl-e") || f.oref("refs/heads/gl-e") {
		t.Fatalf("패치가 다른 주차 가지는 남기고 같은 레인 가지는 놓아야: park %v heads %v", f.oref("refs/park/gl-e"), f.oref("refs/heads/gl-e"))
	}
}
