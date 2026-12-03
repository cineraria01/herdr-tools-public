package main

// ht-lane-stop-first(2026-12-02): 제출·주차한 레인도 이 쓸기가 닫고 → 쥔 프로세스 0 → 바깥 hc-lane clean. 닫은 뒤 정리가 일시 오류·쥔 프로세스로
// 미뤄지면 closed.log 「다음 바퀴」 줄로 다음 바퀴에 다시(지휘 덧붙임 12-02 — 03:07 코어 재시작으로 닫은 뒤 정리가 실패하고 다시 볼 길이 없었다)

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// sfRepo: 원격(bare)·메인 저장소·레인 작업 트리(가지 ln, main에 없는 커밋 하나). (원격, 메인, 작업 트리, HEAD)
func sfRepo(t *testing.T, ln string) (string, string, string, string) {
	t.Helper()
	G, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	O, R, W := G+"/origin.git", G+"/repo", G+"/repo.wt/"+ln
	j2Git(t, G, "init", "-q", "--bare", "-b", "main", O)
	j2Git(t, G, "clone", "-q", O, R)
	j2Git(t, R, "commit", "-q", "--allow-empty", "-m", "base")
	j2Git(t, R, "push", "-q", "origin", "HEAD:main")
	j2Git(t, R, "worktree", "add", "-q", "-b", ln, W, "origin/main")
	os.WriteFile(W+"/a", []byte("a\n"), 0o644)
	j2Git(t, W, "add", "a")
	j2Git(t, W, "commit", "-q", "-m", "lane")
	return O, R, W, j2Git(t, W, "rev-parse", "HEAD")
}

// 착지 전 커밋은 이 레인 자신의 제출(큐)·주차 표식이 HEAD를 그대로 쥘 때만 닫는다 — 반송(큐에서 빠짐)·남의 표식·옛 HEAD 표식은 남김
func TestStopFirstMarkHeld(t *testing.T) {
	_, R, W, head := sfRepo(t, "sf-a")
	term := map[string]any{"cwd": W, "name": "sf-a", "address": "t3", "created_ms": float64(time.Now().UnixMilli())}
	ev := filepath.Join(t.TempDir(), "no-events.tsv")
	push := func(src, ref string) { j2Git(t, W, "push", "-q", "origin", src+":"+ref) }
	expect := func(what string, held bool) {
		t.Helper()
		repo, br, why := landedClean(term, j2HcExecGit, ev)
		if held && (repo != R || br != "sf-a") {
			t.Errorf("%s: 닫아야 함 — %q %q %q", what, repo, br, why)
		}
		if !held && (repo != "" || !strings.HasPrefix(why, "착지 전 커밋")) {
			t.Errorf("%s: 남겨야 함 — %q %q", what, repo, why)
		}
	}
	expect("표식 없음", false)
	push(head, "refs/merge-queue/1700000000-sf-other")
	expect("남의 레인 큐 표식", false)
	push(head, "refs/merge-queue/1700000001-sf-a")
	expect("이 레인 큐 표식이 HEAD를 쥠(제출)", true)
	push("", "refs/merge-queue/1700000001-sf-a") // 병합기 반송: 큐 표식을 지우고 refs/merge-failed로
	push(head, "refs/merge-failed/1700000001-sf-a")
	expect("반송(큐에서 빠지고 refs/merge-failed로)", false)
	push(head, "refs/park/sf-a")
	expect("주차 표식이 HEAD를 쥠", true)
	os.WriteFile(W+"/b", []byte("b\n"), 0o644)
	j2Git(t, W, "add", "b")
	j2Git(t, W, "commit", "-q", "-m", "after park")
	expect("주차 뒤 커밋을 더함(표식은 옛 HEAD)", false)
	j2Git(t, W, "config", "branch.sf-a.hcLane", "sf-orig")
	push("HEAD", "refs/merge-queue/1700000002-sf-orig")
	expect("가지 설정 hcLane 이름으로 낸 제출", true)
}

// [감사 atpdt1b 중간 1] 병합기가 먼저 넣음(rebase로 문맥이 바뀌어 cherry +)·큐 표식 거둠·완료 기록 refs/merge-done/<레인>만 남음 → 닫는다.
// 완료 기록이 다른 커밋(옛 제출)의 원본이면 남김
func TestStopFirstMergeDone(t *testing.T) {
	_, R, W, head := sfRepo(t, "sf-d")
	term := map[string]any{"cwd": W, "name": "sf-d", "address": "t3", "created_ms": float64(time.Now().UnixMilli())}
	ev := filepath.Join(t.TempDir(), "no-events.tsv")
	// main이 그 사이 같은 파일 근처를 바꾸고, 병합기가 레인 커밋을 다른 patch로 넣은 꼴(cherry가 +로 남게 내용이 다른 커밋)
	j2Git(t, R, "fetch", "-q", "origin")
	j2Git(t, R, "checkout", "-q", "-B", "m", "origin/main")
	os.WriteFile(R+"/a", []byte("a\nmain\n"), 0o644)
	j2Git(t, R, "add", "a")
	j2Git(t, R, "commit", "-q", "-m", "lane (rebased by merger)")
	j2Git(t, R, "push", "-q", "origin", "HEAD:main")
	if c := j2Git(t, W, "cherry", "origin/main", "HEAD"); !strings.HasPrefix(c, "+") {
		t.Fatalf("재현 꼴이 아님(cherry에 + 없음): %q", c)
	}
	tree := j2Git(t, W, "rev-parse", "HEAD^{tree}")
	receipt := func(orig string) string {
		return j2Git(t, W, "commit-tree", tree, "-p", orig, "-m", "merge-queue lane=sf-d id=1 orig="+orig+" fork=x base=main host=h term=t owner=o job=j created_ms=1 priority=0")
	}
	other := j2Git(t, W, "commit-tree", tree, "-p", head, "-m", "older")
	j2Git(t, W, "push", "-q", "origin", receipt(other)+":refs/merge-done/sf-d")
	if repo, _, why := landedClean(term, j2HcExecGit, ev); repo != "" {
		t.Fatalf("다른 커밋의 완료 기록을 쥠으로 봄: %q", why)
	}
	j2Git(t, W, "push", "-q", "-f", "origin", receipt(head)+":refs/merge-done/sf-d")
	if repo, br, why := landedClean(term, j2HcExecGit, ev); repo != R || br != "sf-d" {
		t.Fatalf("먼저 착지(완료 기록이 HEAD의 원본) — 닫아야 함: %q %q %q", repo, br, why)
	}
	// 다시 쌓기(restacked_from)·충돌 풀이(resolved_from)로 orig가 바뀐 완료 기록도 원래 작업 트리 HEAD를 쥐면 닫는다
	for _, key := range []string{"restacked_from", "resolved_from"} {
		rec := j2Git(t, W, "commit-tree", tree, "-p", other, "-m",
			"merge-queue lane=sf-d id=1 orig="+other+" fork=x base=main host=h term=t owner=o job=j created_ms=1 priority=0 "+key+"="+head)
		j2Git(t, W, "push", "-q", "-f", "origin", rec+":refs/merge-done/sf-d")
		if repo, br, why := landedClean(term, j2HcExecGit, ev); repo != R || br != "sf-d" {
			t.Fatalf("%s 완료 기록 — 닫아야 함: %q %q %q", key, repo, br, why)
		}
	}
}

// 실행 열쇠는 레인 환경의 HC_LANE_JOB(감사 판정 파일이 이 값) — 없으면 <주소>@<created_ms>
func TestStopFirstRunKey(t *testing.T) {
	tm := map[string]any{"address": "t9", "created_ms": float64(1795000000000),
		"argv": []any{"env", "HC_LANE=x", "HC_LANE_JOB=job-77", "claude"}}
	if k := runKey(tm); k != "job-77" {
		t.Fatalf("argv의 HC_LANE_JOB: %q", k)
	}
	delete(tm, "argv")
	if k := runKey(tm); k != "t9@1795000000000" {
		t.Fatalf("주소@created_ms: %q", k)
	}
}

// 실어 보낸 자료(hc-carry 목록)의 새 파일뿐이면 깨끗함으로 본다 — 목록 밖 파일이 하나라도 있으면 남김
func TestStopFirstCarriedOnly(t *testing.T) {
	_, R, W, head := sfRepo(t, "sf-c")
	j2Git(t, W, "push", "-q", "origin", head+":refs/merge-queue/1700000003-sf-c")
	term := map[string]any{"cwd": W, "name": "sf-c", "address": "t4", "created_ms": float64(time.Now().UnixMilli())}
	ev := filepath.Join(t.TempDir(), "no-events.tsv")
	os.MkdirAll(W+"/.qa/carry", 0o755)
	os.WriteFile(W+"/.qa/carry/x.md", []byte("x\n"), 0o644)
	gd := j2Git(t, W, "rev-parse", "--absolute-git-dir")
	os.WriteFile(gd+"/hc-carry", []byte("123 2 .qa/carry/x.md\t.qa/carry/x.md\n"), 0o644)
	if repo, _, why := landedClean(term, j2HcExecGit, ev); repo != R {
		t.Fatalf("실은 자료뿐: 닫아야 함 — %q", why)
	}
	os.WriteFile(W+"/.qa/mine.md", []byte("m\n"), 0o644)
	if repo, _, why := landedClean(term, j2HcExecGit, ev); repo != "" || why != "커밋 안 된 변경" {
		t.Fatalf("레인이 만든 파일이 섞임: 남겨야 함 — %q %q", repo, why)
	}
}

// 주차도 「레인이 제 손을 떠남」(R2를 기다리지 않음)
func TestStopFirstSubmittedPark(t *testing.T) {
	ev := filepath.Join(t.TempDir(), "events.tsv")
	created := float64(time.Now().Add(-time.Hour).UnixMilli())
	run := "t1@" + strconv.FormatInt(int64(created), 10)
	os.WriteFile(ev, []byte("2026-12-02T00:00:00Z\tm\tt1\tlane-p\t주차\tabc1234\tpark\t3\t-\t"+run+"\n"), 0o644)
	if !submitted(j2Term("t1", "lane-p", created), ev) {
		t.Fatal("주차를 제출·착지처럼 보지 않음")
	}
}

// sfFake: 쓸기 대역 — lsof는 holders(빈 값이면 쥔 것 없음, "fail"이면 실패), hc exec … hc-lane clean은 cleans 차례대로. 부른 clean 인자를 적는다
type sfFake struct {
	holders string
	cleans  []result
	called  [][]string
}

func (f *sfFake) run(_ time.Duration, _ []string, name string, args ...string) result {
	if filepath.Base(name) == "lsof" {
		if f.holders == "fail" {
			return result{rc: 1}
		}
		out := "p" + strconv.Itoa(os.Getpid()) + "\nfcwd\nn/\n"
		if f.holders != "" {
			out += "p4242\nfcwd\nn" + f.holders + "\n"
		}
		return result{out: out}
	}
	if name == "hc" && len(args) > 0 && args[0] == "exec" && strings.Contains(strings.Join(args, " "), "hc-lane clean") {
		f.called = append(f.called, args)
		if len(f.cleans) == 0 {
			return result{rc: 1, errs: "sfFake: clean 결과 없음"}
		}
		r := f.cleans[0]
		f.cleans = f.cleans[1:]
		return r
	}
	return result{rc: 1, errs: "sfFake: 모르는 명령 " + name}
}

func sfTasks(t *testing.T) string {
	t.Helper()
	saved := tasksDir
	tasksDir = t.TempDir()
	t.Cleanup(func() { tasksDir = saved })
	return filepath.Join(tasksDir, "closed.log")
}

var (
	cleanDone    = result{out: `{"clean":"done","reason":""}` + "\n"}
	cleanStopped = result{rc: 1, out: `{"clean":"stopped","reason":"워크트리에 커밋 안 된 변경"}` + "\n", errs: "hc-lane clean: 워크트리에 커밋 안 된 변경\n"}
	coreRestart  = result{rc: 1, out: `{"error":{"kind":"unavailable","message":"the core restarted while this ran (an update?)"}}` + "\n"}
)

// cleanHeld: 쥔 프로세스가 남아 clean이 지우기 직전 멈춘 출력(holdGate — 종료 75·「held」)
var cleanHeld = result{rc: 75, errs: "hc-lane clean: 지우기 직전 이 폴더를 쥔 프로세스가 있다(터미널을 닫았으면 끝나기를 기다렸다 다시): /w/repo.wt/sf-h\n" +
	"    그 폴더를 쥔 프로세스 1개: pid 4242 /w/repo.wt/sf-h/.codegraph/x.db\n", out: `{"clean":"held","reason":"…"}` + "\n"}

// 쓰는 쪽(쥔 프로세스·터미널)이 남아 clean이 멈추면(종료 75) 「다음 바퀴」 — 다음 바퀴에 지우고, 그 뒤로는 다시 하지 않는다
func TestStopFirstHoldersThenRetry(t *testing.T) {
	log := sfTasks(t)
	top := "/w/repo.wt/sf-h"
	f := &sfFake{cleans: []result{cleanHeld, cleanDone}}
	stopFirstClean("t5", "sf-h", "t5@100", "/w/repo", "sf-h", top, 1, f.run)
	if b := read(t, log); len(f.called) != 1 || !strings.Contains(b, "작업 트리 정리 다음 바퀴(hc-lane clean sf-h) — hc-lane clean: 지우기 직전 이 폴더를 쥔 프로세스가 있다") {
		t.Fatalf("쥔 프로세스로 멈춘 clean을 다음 바퀴로 남기지 않음:\n%s", b)
	}
	retryCleans(false, f.run)
	if len(f.called) != 2 || !strings.Contains(read(t, log), "\t작업 트리 정리(hc-lane clean sf-h)\t/w/repo\t") {
		t.Fatalf("다음 바퀴에 정리하지 않음: %v\n%s", f.called, read(t, log))
	}
	a := strings.Join(f.called[1], " ")
	if !strings.Contains(a, "--cwd /w/repo") || !strings.Contains(a, "-- env -u HC_TERMINAL_ID HC_LANE=sf-h HC_LANE_JOB=t5@100 ") ||
		!strings.HasSuffix(a, "clean --repo /w/repo --branch sf-h") {
		t.Fatalf("바깥 clean에 레인 실행을 넘기지 않음: %s", a)
	}
	retryCleans(false, f.run)
	if len(f.called) != 2 || len(pendingCleans(log)) != 0 {
		t.Fatalf("끝난 정리를 또 함: %v", f.called)
	}
}

// (지휘 덧붙임 합격 기준) 닫은 뒤 정리가 일시 오류(코어 재시작 — clean 결과 줄 없음)로 실패 → 다음 바퀴에 지워짐.
// clean이 스스로 멈춘 것(결과 줄 stopped, 종료 1)은 다시 하지 않고 「실패」 한 줄
func TestStopFirstTransientRetry(t *testing.T) {
	log := sfTasks(t)
	f := &sfFake{cleans: []result{coreRestart, cleanDone, cleanStopped}}
	stopFirstClean("t6", "sf-t", "t6@1", "/w/repo", "sf-t", "/w/repo.wt/sf-t", 1, f.run)
	if p := pendingCleans(log); len(p) != 1 || p[0].branch != "sf-t" || p[0].run != "t6@1" || p[0].top != "/w/repo.wt/sf-t" || p[0].n != 1 {
		t.Fatalf("일시 오류를 다음 바퀴로 남기지 않음: %+v\n%s", p, read(t, log))
	}
	retryCleans(false, f.run)
	if len(f.called) != 2 || len(pendingCleans(log)) != 0 || !strings.Contains(read(t, log), "\t작업 트리 정리(hc-lane clean sf-t)\t") {
		t.Fatalf("다음 바퀴에 지우지 않음: %v\n%s", f.called, read(t, log))
	}

	stopFirstClean("t7", "sf-s", "t7@1", "/w/repo", "sf-s", "/w/repo.wt/sf-s", 1, f.run)
	if !strings.Contains(read(t, log), "\t작업 트리 정리(hc-lane clean sf-s) 실패\t") || len(pendingCleans(log)) != 0 {
		t.Fatalf("clean이 스스로 멈춘 것을 다시 하려 함:\n%s", read(t, log))
	}
}

// 「다음 바퀴」가 잇달아 stopFirstTries번이면 그만두고 한 줄 — clean을 더 부르지 않는다
func TestStopFirstGiveUp(t *testing.T) {
	log := sfTasks(t)
	f := &sfFake{}
	for i := 0; i < stopFirstTries; i++ {
		f.cleans = []result{cleanHeld}
		stopFirstClean("t9", "sf-g", "t9@1", "/w/repo", "sf-g", "/w/repo.wt/sf-g", i+1, f.run)
	}
	n := len(f.called)
	retryCleans(false, f.run)
	if len(f.called) != n || len(pendingCleans(log)) != 0 || !strings.Contains(read(t, log), "작업 트리 정리 그만둠(hc-lane clean sf-g)") {
		t.Fatalf("그만두지 않음: %v\n%s", f.called, read(t, log))
	}
}

// [감사 atpdw11 중간 1] 같은 이름 다시 띄우기 앞 clean이 막혀 넘긴 폴더(--later)는 다음 바퀴에 거둔다.
// [낮음 1] 그사이 같은 자리에 새 작업 트리(같은 이름 새 실행)가 생겼으면 그 폴더에 clean을 부르지 않고 그만둔다
func TestStopFirstLaterAndNewTree(t *testing.T) {
	log := sfTasks(t)
	top := filepath.Join(t.TempDir(), "repo.wt", "sf-l")
	os.MkdirAll(top, 0o755)
	os.WriteFile(top+"/.git", []byte("gitdir: x\n"), 0o644)
	if rc := laterMain([]string{"/w/repo", "sf-l", top}); rc != 0 {
		t.Fatalf("--later 종료 %d", rc)
	}
	p := pendingCleans(log)
	if len(p) != 1 || p[0].branch != "sf-l" || p[0].run != "" || p[0].stamp == "" || p[0].stamp == "-" || p[0].top != top {
		t.Fatalf("--later 줄: %+v\n%s", p, read(t, log))
	}
	f := &sfFake{cleans: []result{cleanDone}}
	retryCleans(false, f.run)
	if len(f.called) != 1 || len(pendingCleans(log)) != 0 || strings.Contains(strings.Join(f.called[0], " "), "HC_LANE=") {
		t.Fatalf("--later로 넘긴 폴더를 다음 바퀴에 거두지 않음(또는 모르는 실행을 넘김): %v", f.called)
	}

	if rc := laterMain([]string{"/w/repo", "sf-l", top}); rc != 0 {
		t.Fatal(rc)
	}
	os.Remove(top + "/.git") // 같은 이름 새 실행: worktree add가 새 .git 파일을 만든다
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(top+"/.git", []byte("gitdir: y\n"), 0o644)
	retryCleans(false, f.run)
	if len(f.called) != 1 || len(pendingCleans(log)) != 0 || !strings.Contains(read(t, log), "그만둠(hc-lane clean sf-l) — 같은 자리에 새 작업 트리") {
		t.Fatalf("새 작업 트리에 clean을 부름: %v\n%s", f.called, read(t, log))
	}
	if rc := laterMain([]string{"rel", "sf-l", top}); rc != 2 {
		t.Fatalf("상대 경로를 받음: %d", rc)
	}
}

// folderHolders(hc-sweep --holders의 판정): 그 폴더 아래를 쥔 pid·경로, 부른 쪽 pid(except)는 뺌, lsof 실패는 모름
func TestStopFirstFolderHolders(t *testing.T) {
	f := &sfFake{holders: "/w/repo.wt/sf-f/.codegraph/x.db"}
	if why, unk := folderHolders("/w/repo.wt/sf-f", nil, f.run, 0); unk || why != "그 폴더를 쥔 프로세스 1개: pid 4242 /w/repo.wt/sf-f/.codegraph/x.db" {
		t.Fatalf("쥔 것: %q %v", why, unk)
	}
	if why, unk := folderHolders("/w/repo.wt/sf-f", map[string]bool{"4242": true}, f.run, 0); why != "" || unk {
		t.Fatalf("부른 쪽 pid를 빼지 않음: %q", why)
	}
	if why, _ := folderHolders("/w/repo.wt/sf", nil, f.run, 0); why != "" {
		t.Fatalf("이름만 앞이 같은 다른 폴더(sf-f)를 쥔 것으로 봄: %q", why)
	}
	f.holders = "fail"
	if why, unk := folderHolders("/w/repo.wt/sf-f", nil, f.run, 0); !unk || why == "" {
		t.Fatalf("lsof 실패를 없음으로 봄: %q %v", why, unk)
	}
}

// closed.log 까닭 칸 읽기 — 분리 작업 트리 정리 줄은 레인 정리가 아니다
func TestStopFirstCleanKey(t *testing.T) {
	for why, want := range map[string]string{
		"작업 트리 정리(hc-lane clean a-b)":                "a-b",
		"작업 트리 정리(hc-lane clean a-b) 실패":             "a-b",
		"작업 트리 정리 다음 바퀴(hc-lane clean x) — 일시 오류: e": "x+",
		"작업 트리 정리 그만둠(hc-lane clean x) — 다음 바퀴 12번":  "x",
		"작업 트리 정리(분리·깨끗, git worktree remove)":       "",
		"R2": "",
	} {
		br, pending, ok := cleanKey(why)
		got := br
		if pending {
			got += "+"
		}
		if !ok {
			got = ""
		}
		if got != want {
			t.Errorf("%q → %q (기대 %q)", why, got, want)
		}
	}
}

// (바깥 가정) 실제 lsof로: 그 폴더를 cwd로 쥔 프로세스가 있으면 그 pid를 알리고, 끝나면 없음 — (가)(나)의 쓰는 쪽(세션·CodeGraph)이 살아 있는 동안 지우지 않는 근거
func TestStopFirstHoldersRealLsof(t *testing.T) {
	if _, err := exec.LookPath(lsofPath()); err != nil {
		t.Skip("lsof 없음")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(dir+"/.codegraph", 0o755)
	c := exec.Command("sleep", "30")
	c.Dir = dir + "/.codegraph"
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	why, _ := folderHolders(dir, nil, run, 0)
	rcHeld := holdersMain([]string{dir})
	c.Process.Kill()
	c.Wait()
	if !strings.Contains(why, "pid "+strconv.Itoa(c.Process.Pid)+" sleep "+dir+"/.codegraph") || rcHeld != 1 { // 명령 이름(-F c — ht-stop-first-gaps)
		t.Fatalf("쥔 프로세스를 못 봄: %q (--holders 종료 %d)", why, rcHeld)
	}
	if why, unk := folderHolders(dir, nil, run, 0); why != "" || unk {
		t.Fatalf("끝난 뒤에도 쥔 것이 있다고 봄: %q", why)
	}
	if rc := holdersMain([]string{dir}); rc != 0 {
		t.Fatalf("--holders: 끝난 뒤 종료 %d", rc)
	}
	if rc := holdersMain([]string{"rel/dir"}); rc != 2 {
		t.Fatalf("--holders: 상대 경로를 받음(종료 %d)", rc)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, _ := os.ReadFile(p)
	return string(b)
}
