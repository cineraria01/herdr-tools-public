//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/mergerstate"
	"herdr-tools/internal/verified"
)

// resubmit 단계(감사 통과 뒤 일시 push 실패 재시도)에는 에이전트 주소가 없다 — rwatch 뒤 stResolve가
// 「에이전트 상태 모름」으로 멈춤 표시하지 않고 「풀이 재제출 중」·진행 중으로 적어야 한다.
func TestStResolveResubmitNotUnknownAgent(t *testing.T) {
	mj := t.TempDir()
	rdir := filepath.Join(mj, "resolve", "1000000001-lx")
	if err := os.MkdirAll(rdir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	r := &rstate{
		dir:   rdir,
		q:     "refs/merge-queue/1000000001-lx",
		s:     strings.Repeat("a", 40),
		ln:    "lx",
		rec:   "-",
		B:     strings.Repeat("b", 40),
		wt:    filepath.Join(mj, "wt"),
		why:   "conflict",
		mode:  "agent",
		phase: "resubmit",
		t0:    now - 10,
	}
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	m := &M{mj: mj, mme: "ctl", base: "main"}
	// 앞 기록을 옛 진행 시각으로 두어 이번 stResolve가 adv=true로 진행을 올리는지 확인
	prev := mergerstate.Rec{Phase: mergerstate.Resolve, Since: now - 10, Progress: now - 500}
	if err := mergerstate.Write(mj, prev); err != nil {
		t.Fatal(err)
	}
	m.rwatch(r)
	if !m.stResolve(false) {
		t.Fatal("stResolve가 false를 돌려줌")
	}
	got, err := mergerstate.Read(mj)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Why, "상태 모름") || !strings.Contains(got.Why, "재제출") {
		t.Fatalf("resubmit 단계 까닭이 잘못됨: %q", got.Why)
	}
	if got.Progress <= prev.Progress {
		t.Fatalf("resubmit 단계(resolveMax 안)인데 진행 시각이 안 오름: prev=%d got=%d", prev.Progress, got.Progress)
	}
}

// 클론·전역 git 설정에 user.name/user.email이 없어도 resubmit이 commitTree(고정 작성자)로 메타 커밋을 만들어야 한다.
func TestResubmitWithoutGitIdentity(t *testing.T) {
	r, q := resolveFx(t, "none", "")
	r.rounds(2) // 풀이 시작
	dir := r.rdir(q)
	st, ok := loadR(dir)
	if !ok {
		t.Fatalf("rstate 없음: %s", dir)
	}
	// 풀이 작업 트리에서 충돌을 풀어 커밋까지 마무리
	os.WriteFile(st.wt+"/c.txt", []byte("both\n"), 0o666)
	r.git(st.wt, "add", "c.txt")
	t.Setenv("GIT_EDITOR", "true")
	r.git(st.wt, "rebase", "--continue")
	R := r.git(st.wt, "rev-parse", "HEAD")
	st.R, st.pid, st.aid, st.phase = R, strings.Repeat("1", 40), "mr-abcd1234", "resubmit"
	// 병합기 클론 로컬 user.name/email 제거(있으면) + 전역/시스템 설정 차단
	_ = os.Remove(filepath.Join(r.clone, ".git", "config.local"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("EMAIL", "")
	t.Setenv("GIT_AUTHOR_NAME", "")
	t.Setenv("GIT_AUTHOR_EMAIL", "")
	t.Setenv("GIT_COMMITTER_NAME", "")
	t.Setenv("GIT_COMMITTER_EMAIL", "")
	wd, _ := os.Getwd()
	if err := os.Chdir(r.clone); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	runQ("config", "--unset-all", "user.name")
	runQ("config", "--unset-all", "user.email")
	m := &M{top: r.clone, base: "main", mj: filepath.Dir(filepath.Dir(dir)), mme: "box"}
	if !m.resubmit(st) {
		t.Fatal("git user.name/email이 없는 환경에서 resubmit이 실패함")
	}
}

// merger_shards > 1일 때 shardMore가 고르기만 했을 뿐 아직 띄우지 않았는데 busy 맵을 미리 오염시키면,
// 맨 앞 추측이 충돌(specConflict)로 띄워지지 않아도 뒤 무리가 그 빈 기계를 못 쓴다.
func TestShardMoreDoesNotPolluteBusyBeforeLaunch(t *testing.T) {
	t.Setenv("HC_LANE_MERGER_SHARDS", "2")
	m := &M{mj: t.TempDir(), mme: "ctl"}
	v1 := verified.Verifier{Machine: "v1", Path: "/r"}
	v2 := verified.Verifier{Machine: "v2", Path: "/r"}
	c := &specCtx{
		vers:    []verified.Verifier{v1, v2},
		idle:    map[string]int{"v1": idIdle, "v2": idIdle},
		perCore: map[string]float64{"v1": 0.1, "v2": 0.1},
	}
	// v2를 바쁨으로 두어 shardMore가 len(more)==0으로 돌아오는 경우에도 v1이 busy로 오염되면 안 된다
	c.idle["v2"] = idBusy
	busy := map[string]bool{}
	gotV, more := m.shardMore(c, busy, v1)
	if gotV.Machine != "v1" || len(more) != 0 {
		t.Fatalf("gotV=%v more=%v", gotV, more)
	}
	if busy["v1"] {
		t.Fatal("shardMore(len(more)==0)가 띄우기 전에 busy[v1]을 오염시킴")
	}
}
