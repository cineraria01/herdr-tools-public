//go:build !windows

package main

// 병합 쪽 충돌 풀이 병목 수정 시험(ht-bottleneck-ux):
//   1. merger_resolve_hold(all 기본 vs conflict): 풀이 레인이 함께 고친 비충돌 파일(b.txt)도 미뤄 4초 만의 연쇄 충돌 차단
//   2. merger_resolve_idle: 결과 없이 idle·done으로 쉬면 절반에 한 번 깨우고, 문턱 넘기면 1시간 대기 없이 조기 포기(0이면 끔)
//   3. 터미널 사라짐(gone): 60초 유예 뒤 조기 포기 + 뒤쪽 미룸 즉시 해제
//   4. merger_resolve_audit=off: 깨끗한 rebase 확인 뒤 풀이 감사 없이 바로 재제출·착지

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// multiFileHoldFx: cx2가 c.txt(충돌)와 b.txt(비충돌) 둘 다 고침 · 뒤 제출 sb(b.txt) · 뒤 제출 other(other.txt)
func multiFileHoldFx(t *testing.T) (r *rfx, qx, qb, qo string) {
	r, q0 := resolveFx0(t, "none", "pass")
	// 기본 cx 제출은 큐에서 비우고, 같은 갈래점에서 c.txt + b.txt 둘 다 고친 cx2를 제출한다
	m0 := strings.Replace(q0, "refs/merge-queue/", "refs/merge-queue-meta/", 1)
	r.git(r.seed, "push", "-q", "origin", ":"+q0, ":"+m0)
	base := r.git(r.seed, "rev-parse", "main")
	r.git(r.seed, "checkout", "-q", "-B", "lane-cx2", base)
	os.WriteFile(r.seed+"/c.txt", []byte("lane\n"), 0o666)
	os.WriteFile(r.seed+"/b.txt", []byte("cx2-b\n"), 0o666)
	r.git(r.seed, "add", "c.txt", "b.txt")
	r.git(r.seed, "commit", "-qm", "cx2")
	sha := r.git(r.seed, "rev-parse", "HEAD")
	r.git(r.seed, "push", "-q", "origin", sha+":refs/heads/lane/cx2")
	qx = "refs/merge-queue/1000000001-cx2"
	qm := "refs/merge-queue-meta/1000000001-cx2"
	tree := r.git(r.seed, "hash-object", "-t", "tree", "/dev/null")
	msha := r.git(r.seed, "commit-tree", tree, "-p", sha, "-m",
		"merge-queue lane=cx2 id=cx2-1 orig="+sha+" fork="+base+" base=main host=box term=- owner=t0 job=- priority=보통")
	r.git(r.seed, "push", "-q", "origin", sha+":"+qx, msha+":"+qm)

	r.mainC("main\n")
	qb, _ = r.sub2(1000000002, "sb", "", "", "b.txt", "sb-b\n", false)
	qo, _ = r.sub2(1000000003, "other", "", "", "other.txt", "other\n", false)
	return
}

func TestResolveHoldAllFilesVsConflictOnly(t *testing.T) {
	// 기본(all): cx2가 고친 비충돌 파일 b.txt를 건드리는 sb도 미룬다, 무관한 other는 바로 착지
	r, qx, qb, qo := multiFileHoldFx(t)
	r.rounds(4)
	if !fileExists(r.rdir(qx) + "/st") {
		t.Fatal("cx2가 풀이 중이어야")
	}
	if r.has(qo) || !r.onMain("other.txt") {
		t.Fatal("무관한 other는 바로 착지해야")
	}
	if !r.has(qb) || r.onMain("b.txt") {
		t.Fatalf("merger_resolve_hold=all(기본)에서는 같은 레인이 고친 b.txt 제출 sb도 미뤄야: qb=%v b.txt=%v", r.has(qb), r.onMain("b.txt"))
	}

	// conflict 모드로 바꾸면 비충돌 파일 b.txt를 고치는 sb는 바로 착지한다
	t.Setenv("HC_LANE_MERGER_RESOLVE_HOLD", "conflict")
	r.rounds(4)
	if r.has(qb) || !r.onMain("b.txt") {
		t.Fatalf("merger_resolve_hold=conflict에서는 비충돌 파일 b.txt 제출 sb가 착지해야: qb=%v b.txt=%v", r.has(qb), r.onMain("b.txt"))
	}
}

func TestResolveIdleWakeAndGiveUp(t *testing.T) {
	r, q := resolveFx(t, "none", "")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "idle")), 0o666)
	t.Setenv("HC_LANE_MERGER_RESOLVE_IDLE", "4")
	r.rounds(2) // 풀이 시작 → idle 처음 기록
	idlf := r.rdir(q) + "/idle"
	if f := strings.Fields(readS(idlf)); len(f) != 3 || f[0] != "box:t-merge-cx" || f[2] != "0" {
		t.Fatalf("idle 처음 기록: %q", readS(idlf))
	}
	// 절반(120초) 경과 → 한 번 깨우기(hc send)
	os.WriteFile(idlf, []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-150, 10)+" 0\n"), 0o666)
	r.rounds(1)
	if n := r.hcCalls("send box:t-merge-cx "); n != 1 {
		t.Fatalf("절반 경과에 한 번 깨워야: %d", n)
	}
	if f := strings.Fields(readS(idlf)); len(f) != 3 || f[2] != "1" {
		t.Fatalf("깨움 표시 1: %q", readS(idlf))
	}
	if !fileExists(r.rdir(q) + "/st") {
		t.Fatal("문턱 전에는 아직 포기하지 않아야")
	}
	// 문턱(4분=240초) 초과 → 1시간 기다리지 않고 조기 포기(반송)
	os.WriteFile(idlf, []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-300, 10)+" 1\n"), 0o666)
	r.rounds(2)
	if fileExists(r.rdir(q)+"/st") || r.has(q) {
		t.Fatalf("문턱 초과 시 조기 포기·반송돼야: st=%v q=%v", fileExists(r.rdir(q)+"/st"), r.has(q))
	}
	if !strings.Contains(r.journal(), "결과 파일 없이") {
		t.Fatalf("일지에 조기 포기 까닭이 남아야:\n%s", r.journal())
	}
}

func TestResolveGoneGiveUpEarly(t *testing.T) {
	r, qx, qs, _ := holdFx(t)
	hf := os.Getenv("HCFAKE")
	// 터미널이 finished 상태로 사라짐
	os.WriteFile(hf+"/get", []byte(`{"address":"box:t-merge-cx","state":"finished","status":"done","agent":"claude","name":"merge-cx","cwd":"/x","pid":1,"created_ms":1}`+"\n"), 0o666)
	r.rounds(2)
	gf := r.rdir(qx) + "/gone"
	if f := strings.Fields(readS(gf)); len(f) != 2 || f[0] != "box:t-merge-cx" {
		t.Fatalf("gone 기록: %q", readS(gf))
	}
	// 60초 유예 경과 → 즉시 포기 + 뒤쪽 미룸 same 착지
	os.WriteFile(gf, []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-120, 10)+"\n"), 0o666)
	r.rounds(4)
	if fileExists(r.rdir(qx)+"/st") || r.has(qx) {
		t.Fatalf("사라진 풀이 터미널은 유예 뒤 조기 포기해야: st=%v qx=%v", fileExists(r.rdir(qx)+"/st"), r.has(qx))
	}
	if r.has(qs) || r.mainFile("c.txt") != "same\n" {
		t.Fatalf("조기 포기 뒤 미뤄졌던 same이 바로 착지해야: qs=%v main=%q", r.has(qs), r.mainFile("c.txt"))
	}
}

func TestResolveAuditOffSkipsAuditAgent(t *testing.T) {
	r, q := resolveFx(t, "ok", "pass")
	t.Setenv("HC_LANE_MERGER_RESOLVE_AUDIT", "off")
	r.rounds(5)
	if r.has(q) || !strings.Contains(r.mainFile("c.txt"), "main") || !strings.Contains(r.mainFile("c.txt"), "lane") {
		t.Fatalf("merger_resolve_audit=off로 풀이 감사 없이 착지해야: q=%v main=%q", r.has(q), r.mainFile("c.txt"))
	}
	if r.ran("audit-merge-cx") {
		t.Fatalf("audit-merge 에이전트를 띄우면 안 됨:\n%s", r.launched())
	}
	if !strings.Contains(r.journal(), "풀이 감사 건너뜀") || !strings.Contains(r.journal(), "mr-skip-") {
		t.Fatalf("일지에 감사 건너뜀·mr-skip- 기록이 남아야:\n%s", r.journal())
	}
}

// 에이전트가 끝나 셸만 남은 터미널(status 빈 값 + foreground zsh)도 rwatchIdle이 놓치지 않고 gone 조기 포기 시계를 켠다
func TestResolveDeadShellEmptyStatusGivesUp(t *testing.T) {
	r, qx, _, _ := holdFx(t)
	hf := os.Getenv("HCFAKE")
	r.rounds(2)
	os.WriteFile(hf+"/get", []byte(`{"address":"box:t-merge-cx","state":"live","status":null,"agent":null,"name":"merge-cx","cwd":"/x","pid":1,"created_ms":1,"foreground":{"pid":1,"argv":["zsh"]}}`+"\n"), 0o666)
	r.rounds(1)
	gf := r.rdir(qx) + "/gone"
	if f := strings.Fields(readS(gf)); len(f) != 2 || f[0] != "box:t-merge-cx" {
		t.Fatalf("셸만 남은 빈 status 터미널이 gone 기록돼야: %q", readS(gf))
	}
}

// status를 알리지 않는 CLI(OSC 7501 없음 — status null, 셸만 남은 것 아님): 화면이 바퀴 사이 그대로면 쉼으로 보아 깨우기·조기 포기 시계를
// 켜고(옛 판은 idle·done만 봐서 resolve_max 1시간을 기다렸다), 화면이 움직이면 끈다
func TestResolveNoStatusScreenIdle(t *testing.T) {
	r, q := resolveFx(t, "none", "")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "")), 0o666)
	os.WriteFile(hf+"/screen", []byte("› 다음 할 일\n"), 0o666)
	t.Setenv("HC_LANE_MERGER_RESOLVE_IDLE", "4")
	r.rounds(3)
	idlf := r.rdir(q) + "/idle"
	if f := strings.Fields(readS(idlf)); len(f) != 3 || f[0] != "box:t-merge-cx" {
		t.Fatalf("화면이 그대로인 status 없는 터미널은 쉼 기록: %q", readS(idlf))
	}
	os.WriteFile(hf+"/screen", []byte("› 다음 할 일\n• 고치는 중\n"), 0o666)
	r.rounds(1)
	if fileExists(idlf) {
		t.Fatalf("화면이 움직이면 쉼 기록을 지운다: %q", readS(idlf))
	}
}

// 병합 커밋이 든 제출이 충돌하면 풀이 rebase도 병합 모양을 지킨다(--rebase-merges — 옛 판은 병합 커밋을 버리고 한 줄로 폈다)
func TestResolveKeepsMergeTopology(t *testing.T) {
	r, q0 := resolveFx0(t, "none", "")
	r.git(r.seed, "push", "-q", "origin", ":"+q0, ":"+strings.Replace(q0, "refs/merge-queue/", "refs/merge-queue-meta/", 1))
	q, _ := r.sub2(1000000002, "mx", "", "", "c.txt", "lane\n", true)
	r.mainC("main\n")
	r.rounds(1)
	wt := r.clone + ".merger-resolve/" + strings.TrimPrefix(q, "refs/merge-queue/")
	if !fileExists(r.rdir(q) + "/st") {
		t.Fatalf("병합 커밋 든 충돌 제출을 풀이로 넘겨야: %s", r.journal())
	}
	gd := r.git(wt, "rev-parse", "--absolute-git-dir")
	todo := readS(gd+"/rebase-merge/done") + readS(gd+"/rebase-merge/git-rebase-todo")
	if !strings.Contains(todo, "merge -C") {
		t.Fatalf("풀이 rebase가 병합 커밋을 지켜야(--rebase-merges):\n%s", todo)
	}
}

// 깨운 뒤 working→idle로 되돌아와도 woke 표식으로 같은 터미널을 다시 깨우지 않는다
func TestResolveIdleWakesOnlyOnceAcrossFlicker(t *testing.T) {
	r, q := resolveFx(t, "hang", "pass")
	t.Setenv("HC_LANE_MERGER_RESOLVE_IDLE", "4")
	hf := os.Getenv("HCFAKE")
	r.rounds(2)
	idlf := r.rdir(q) + "/idle"
	os.WriteFile(hf+"/get", []byte(`{"address":"box:t-merge-cx","state":"live","status":"idle","agent":"claude","name":"merge-cx","cwd":"/x","pid":1,"created_ms":1}`+"\n"), 0o666)
	r.rounds(1)
	os.WriteFile(idlf, []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-150, 10)+" 0\n"), 0o666)
	r.rounds(1)
	if n := r.hcCalls("send box:t-merge-cx "); n != 1 {
		t.Fatalf("첫 깨우기: %d", n)
	}
	// working → idle 뒤 다시 절반 경과해도 두 번째 깨우기 없음
	os.WriteFile(hf+"/get", []byte(`{"address":"box:t-merge-cx","state":"live","status":"working","agent":"claude","name":"merge-cx","cwd":"/x","pid":1,"created_ms":1}`+"\n"), 0o666)
	r.rounds(1)
	os.WriteFile(hf+"/get", []byte(`{"address":"box:t-merge-cx","state":"live","status":"idle","agent":"claude","name":"merge-cx","cwd":"/x","pid":1,"created_ms":1}`+"\n"), 0o666)
	r.rounds(1)
	os.WriteFile(idlf, []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-150, 10)+" 0\n"), 0o666)
	r.rounds(1)
	if n := r.hcCalls("send box:t-merge-cx "); n != 1 {
		t.Fatalf("flicker 뒤 중복 깨우기 금지: %d", n)
	}
}
