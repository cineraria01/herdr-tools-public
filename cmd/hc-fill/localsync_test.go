//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// lsKit: 원격(맨 저장소)·메인 폴더(work, LOCAL m의 repo 줄)·다른 클론(other — 원격에 착지하는 쪽)과 가짜 SELF(add 인자 기록)
func lsKit(t *testing.T) (work, other, addLog string) {
	t.Helper()
	setData(t)
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid", "GIT_COMMITTER_NAME": "t",
		"GIT_COMMITTER_EMAIL": "t@example.invalid", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1"} {
		t.Setenv(k, v)
	}
	d := t.TempDir()
	gx(t, d, "init", "-q", "--bare", "-b", "main", "origin.git")
	gx(t, d, "clone", "-q", "origin.git", "other")
	other, work = filepath.Join(d, "other"), filepath.Join(d, "work")
	wr(t, other+"/a.txt", "a\n")
	gx(t, other, "add", "a.txt")
	gx(t, other, "commit", "-qm", "첫")
	gx(t, other, "push", "-q", "origin", "main")
	gx(t, d, "clone", "-q", "origin.git", "work")
	addLog = d + "/add.log"
	wr(t, d+"/self", "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'"+addLog+"'\n")
	if err := os.Chmod(d+"/self", 0o755); err != nil {
		t.Fatal(err)
	}
	oL, oC, oS := LOCAL, confLines, SELF
	t.Cleanup(func() { LOCAL, confLines, SELF = oL, oC, oS })
	LOCAL, SELF = "m", d+"/self"
	confLines = []string{"repo app m " + work, "repo app w1 /elsewhere"}
	return work, other, addLog
}

func gx(t *testing.T, dir string, a ...string) string {
	t.Helper()
	c := exec.Command("git", a...)
	c.Dir = dir
	o, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", a, err, o)
	}
	return strings.TrimSpace(string(o))
}

func commit(t *testing.T, dir, f, body, msg string) string {
	t.Helper()
	wr(t, dir+"/"+f, body)
	gx(t, dir, "add", f)
	gx(t, dir, "commit", "-qm", msg)
	return gx(t, dir, "rev-parse", "HEAD")
}

// ① 깨끗한 ↓N은 ff-only 앞당김, 추적 파일 변경이나 살아 있는 임대의 미커밋 파일이 있으면 건드리지 않는다. 쿨다운 안의 두 번째 바퀴는 아무것도
func TestLocalSyncFF(t *testing.T) {
	work, other, _ := lsKit(t)
	commit(t, other, "b.txt", "b\n", "원격 착지")
	gx(t, other, "push", "-q", "origin", "main")
	wr(t, work+"/a.txt", "로컬 수정\n")
	if msg, al := localSyncRepo("app", work, time.Now()); msg != "" || al != nil {
		t.Fatalf("미커밋 변경인데 손댐: %q %+v", msg, al)
	}
	gx(t, work, "checkout", "-q", "--", "a.txt")
	// 살아 있는 임대(이 시험 프로세스)가 쥔 추적 안 된 새 파일
	ld := filepath.Join(work, ".git", "agent-leases", "x1")
	if err := os.MkdirAll(ld, 0o755); err != nil {
		t.Fatal(err)
	}
	wr(t, ld+"/owner", strings.Join([]string{"s", strconv.Itoa(os.Getpid()), leaseLstartUTC(t, os.Getpid()), "-", "n", "-", "new.txt"}, "\x1f")+"\n")
	wr(t, work+"/new.txt", "쓰는 중\n")
	if msg, _ := localSyncRepo("app", work, time.Now()); msg != "" {
		t.Fatalf("임대 중인데 손댐: %q", msg)
	}
	if err := os.Remove(work + "/new.txt"); err != nil {
		t.Fatal(err)
	}
	localSyncTick(time.Now())
	if h, o := gx(t, work, "rev-parse", "HEAD"), gx(t, other, "rev-parse", "HEAD"); h != o {
		t.Fatalf("앞당기지 않음 %s ≠ %s", h, o)
	}
	commit(t, other, "c.txt", "c\n", "또 착지")
	gx(t, other, "push", "-q", "origin", "main")
	localSyncTick(time.Now()) // 쿨다운 안 — 그대로
	if h, o := gx(t, work, "rev-parse", "HEAD"), gx(t, other, "rev-parse", "HEAD"); h == o {
		t.Fatal("쿨다운 안인데 또 돌았다")
	}
}

// ② 로컬 커밋이 이미 원격에 들어간 ↑N ↓M — 백업 참조를 남기고 origin/main으로 맞춘다(0/0)
func TestLocalSyncMerged(t *testing.T) {
	work, other, _ := lsKit(t)
	old := commit(t, work, "d.txt", "d\n", "로컬에서 만든 커밋")
	gx(t, other, "pull", "-q", "--no-rebase", "origin", "main")
	gx(t, other, "fetch", "-q", work, "main")
	commit(t, other, "e.txt", "e\n", "앞선 착지")
	gx(t, other, "cherry-pick", old) // 출고 레인이 같은 패치를 원격에 넣음
	gx(t, other, "push", "-q", "origin", "main")
	msg, al := localSyncRepo("app", work, time.Now())
	if al != nil || !strings.Contains(msg, "정리") {
		t.Fatalf("%q %+v", msg, al)
	}
	if c := gx(t, work, "rev-list", "--left-right", "--count", "HEAD...origin/main"); c != "0\t0" {
		t.Fatalf("0/0 아님: %q", c)
	}
	if r := gx(t, work, "for-each-ref", "--format=%(objectname)", "refs/hc-local-merged/"); r != old {
		t.Fatalf("백업 참조 %q, 바람 %s", r, old)
	}
}

// ③ 원격에 없는 로컬 커밋 — 유예 안은 그대로, 유예 뒤 백업 가지 push·출고 레인 투입(한 번만), 미커밋 변경이 섞이면 경보
func TestLocalSyncShip(t *testing.T) {
	work, other, addLog := lsKit(t)
	h := commit(t, work, "f.txt", "f\n", "원격에 없는 커밋")
	commit(t, other, "g.txt", "g\n", "원격 착지")
	gx(t, other, "push", "-q", "origin", "main")
	if msg, al := localSyncRepo("app", work, time.Now()); msg != "" || al != nil {
		t.Fatalf("유예 안인데 손댐: %q %+v", msg, al)
	}
	later := time.Now().Add(time.Hour)
	wr(t, work+"/a.txt", "섞인 변경\n")
	if _, al := localSyncRepo("app", work, later); al == nil || al.N != 1 || !strings.Contains(al.Why, "커밋 안 된 변경") {
		t.Fatalf("경보 %+v", al)
	}
	gx(t, work, "checkout", "-q", "--", "a.txt")
	msg, al := localSyncRepo("app", work, later)
	name := "app-auto-land-" + h[:8]
	if al != nil || !strings.Contains(msg, name) {
		t.Fatalf("%q %+v", msg, al)
	}
	if r := gx(t, other, "ls-remote", "origin", "refs/heads/lane/app-local-ahead-"+h[:8]); !strings.HasPrefix(r, h) {
		t.Fatalf("백업 가지 %q", r)
	}
	bf := DATA + "/briefs/auto-land/" + name + ".md"
	if a := readF(t, addLog); a != "add --name "+name+" --project app --brief "+bf+" --priority 높음\n" {
		t.Fatalf("add 인자 %q", a)
	}
	if b := readF(t, bf); !strings.Contains(b, h+" 원격에 없는 커밋") || !strings.Contains(b, "cherry-pick") {
		t.Fatalf("지시문:\n%s", b)
	}
	if h2 := gx(t, work, "rev-parse", "HEAD"); h2 != h {
		t.Fatal("로컬 커밋을 버렸다")
	}
	// 대기열에 그 레인이 있으면(아직 안 끝남) 다시 넣지 않는다, 끝났는데 그대로면 경보
	row := []string{name, "app", bf, "-", "-", "wait", "-", "-", "-", "1", "-", "t0", "high", "-", "-", "-", "r1"}
	wr(t, Q, strings.Join(row, "\t")+"\n")
	if msg, al := localSyncRepo("app", work, later); msg != "" || al != nil || strings.Count(readF(t, addLog), "\n") != 1 {
		t.Fatalf("중복 투입 %q %+v", msg, al)
	}
	wr(t, Q, strings.Join(append(row, "-", "반송끝", "1", "-"), "\t")+"\n")
	if _, al := localSyncRepo("app", work, later); al == nil || !strings.Contains(al.Why, "끝났는데") {
		t.Fatalf("끝난 출고 뒤 경보 %+v", al)
	}
}

// 뒤처졌는데 추적 파일 미커밋 변경으로 못 앞당김 — 변경 파일의 마지막 수정이 유예(15분)보다 오래면 경보(글은 미커밋 변경·뒤처짐),
// 유예 안이면 조용히(사람이 일하는 중). 로컬 커밋이 이미 원격에 든 갈라짐(②)에 변경이 섞여도 같다. 폴더는 건드리지 않는다
func TestLocalSyncDirtyBehind(t *testing.T) {
	work, other, _ := lsKit(t)
	commit(t, other, "b.txt", "b\n", "원격 착지")
	commit(t, other, "c.txt", "c\n", "또 착지")
	gx(t, other, "push", "-q", "origin", "main")
	head := gx(t, work, "rev-parse", "HEAD")
	wr(t, work+"/a.txt", "로컬 수정\n")
	if msg, al := localSyncRepo("app", work, time.Now()); msg != "" || al != nil {
		t.Fatalf("방금 고친 변경인데 경보·손댐: %q %+v", msg, al)
	}
	old := time.Now().Add(-20 * time.Minute)
	if err := os.Chtimes(work+"/a.txt", old, old); err != nil {
		t.Fatal(err)
	}
	localSyncTick(time.Now())
	if h := gx(t, work, "rev-parse", "HEAD"); h != head || readF(t, work+"/a.txt") != "로컬 수정\n" {
		t.Fatal("미커밋 변경이 있는 폴더를 건드렸다")
	}
	ls := localAheadLoad()
	if len(ls) != 1 || ls[0].Project != "app" || ls[0].Dir != work || ls[0].N != 0 || ls[0].Behind != 2 || ls[0].Dirty != 1 {
		t.Fatalf("경보 %+v\n%s", ls, readF(t, localSyncAlerts()))
	}
	var it *opsstate.Item
	for _, x := range opsstate.Advise(opsstate.State{}, opsstate.Facts{Local: ls}, opsstate.Thresholds{}) {
		if x.Key == "local-ahead:app" {
			it = &x
		}
	}
	if it == nil || it.What != "메인 폴더 미커밋 변경 1개로 2커밋 뒤처짐: app" || !strings.Contains(it.Evidence, work) ||
		!strings.Contains(it.Evidence, "커밋하거나 치우면 자동으로 앞당김") || len(it.Next) != 1 || it.Next[0] != "git -C "+work+" status --short" {
		t.Fatalf("손댈 것 %+v", it)
	}
	// ② 갈라짐(로컬 커밋은 원격에 이미 있음)에 오래된 미커밋 변경 — 같은 경보, 커밋을 버리지 않는다
	gx(t, work, "checkout", "-q", "--", "a.txt")
	loc := commit(t, work, "d.txt", "d\n", "로컬에서 만든 커밋")
	gx(t, other, "fetch", "-q", work, "main")
	gx(t, other, "cherry-pick", loc)
	gx(t, other, "push", "-q", "origin", "main")
	wr(t, work+"/d.txt", "또 고침\n")
	if err := os.Chtimes(work+"/d.txt", old, old); err != nil {
		t.Fatal(err)
	}
	if msg, al := localSyncRepo("app", work, time.Now()); msg != "" || al == nil || al.N != 0 || al.Behind != 3 || al.Dirty != 1 {
		t.Fatalf("갈라짐+미커밋 %q %+v", msg, al)
	}
	if h := gx(t, work, "rev-parse", "HEAD"); h != loc {
		t.Fatal("로컬 커밋을 버렸다")
	}
	// 고친 파일을 지운 것만 남음 — 지운 때는 그 폴더 수정 시각으로 본다(방금이면 조용히)
	gx(t, work, "checkout", "-q", "--", "d.txt")
	if err := os.Remove(work + "/a.txt"); err != nil {
		t.Fatal(err)
	}
	if msg, al := localSyncRepo("app", work, time.Now()); msg != "" || al != nil {
		t.Fatalf("방금 지운 변경인데 경보: %q %+v", msg, al)
	}
}

// 경보 파일 → 상태 한 장 손댈 것(local-ahead). 옛 꼴(4칸) 줄도 읽는다
func TestLocalAheadAdvise(t *testing.T) {
	setData(t)
	wr(t, localSyncAlerts(), "app\t/r/app\t2\t백업 가지 push 실패\n")
	ls := localAheadLoad()
	if len(ls) != 1 || ls[0].N != 2 || ls[0].Project != "app" {
		t.Fatalf("%+v", ls)
	}
	for _, it := range opsstate.Advise(opsstate.State{}, opsstate.Facts{Local: ls}, opsstate.Thresholds{}) {
		if it.Key == "local-ahead:app" && it.What == "로컬 미출고 커밋 2개: app" {
			return
		}
	}
	t.Fatal("손댈 것에 local-ahead:app 이 없다")
}

func readF(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// leaseLstartUTC: 편집 가드가 임대 줄 시작 칸에 적는 꼴 — LC_ALL=C TZ=UTC ps -o lstart(공백 정규화, herdr-hooks psLstart·hc-lane peerLstart)
func leaseLstartUTC(t *testing.T, pid int) string {
	t.Helper()
	c := exec.Command("/bin/ps", "-o", "lstart=", "-p", strconv.Itoa(pid))
	c.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC")
	o, err := c.Output()
	if err != nil {
		t.Fatalf("ps %d: %v", pid, err)
	}
	return strings.Join(strings.Fields(string(o)), " ")
}

// deadPID: 띄워 거둔 자식의 pid — 끝난 주인
func deadPID(t *testing.T) int {
	t.Helper()
	c := exec.Command("/bin/sh", "-c", "exit 0")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	return c.Process.Pid
}

// localLeaseBusy는 herdr-hooks ownerAlive와 같은 생존 규칙 — 주인(1칸 pid·2칸 시작)이 그 프로세스로 살았거나, 위임 줄(9칸)이면 맡긴 리드
// (7칸 pid·8칸 시작)가 살았으면 바쁨. 시작 칸이 다르면(pid 재사용) 죽은 주인. 이 기계 시간대가 UTC가 아니어도 UTC 글자를 맞게 견준다
func TestLocalLeaseBusyOwnerAlive(t *testing.T) {
	work, _, _ := lsKit(t)
	gd := filepath.Join(work, ".git")
	ld := filepath.Join(gd, "agent-leases", "x1")
	if err := os.MkdirAll(ld, 0o755); err != nil {
		t.Fatal(err)
	}
	wr(t, work+"/new.txt", "쓰는 중\n")
	me, dead := os.Getpid(), deadPID(t)
	st := leaseLstartUTC(t, me)
	// 이 기계 시간대를 UTC가 아닌 곳(+9)으로 — ps(자식)와 이 프로세스의 time.Local 둘 다
	oldLoc := time.Local
	t.Cleanup(func() { time.Local = oldLoc })
	t.Setenv("TZ", "XST-9")
	time.Local = time.FixedZone("XST", 9*3600)
	line := func(f ...string) { wr(t, ld+"/owner", strings.Join(f, "\x1f")+"\n") }
	pid := strconv.Itoa
	for _, c := range []struct {
		name string
		f    []string
		busy bool
	}{
		{"주인 생존(UTC lstart)", []string{"s", pid(me), st, "-", "n", "-", "new.txt"}, true},
		{"옛 줄 시작 칸 빔", []string{"s", pid(me), "", "-", "n", "-", "new.txt"}, true},
		{"pid 재사용(시작 불일치)", []string{"s", pid(me), "Mon Jan  1 00:00:00 2001", "-", "n", "-", "new.txt"}, false},
		{"주인 종료", []string{"s", pid(dead), st, "-", "n", "-", "new.txt"}, false},
		{"동료 종료·리드 생존(9칸 위임)", []string{"s", pid(dead), st, "-", "n via peer t1", "-", "new.txt", pid(me), st}, true},
		{"동료·리드 둘 다 종료", []string{"s", pid(dead), st, "-", "n via peer t1", "-", "new.txt", pid(dead), st}, false},
		{"리드 pid 재사용(시작 불일치)", []string{"s", pid(dead), st, "-", "n via peer t1", "-", "new.txt", pid(me), "Mon Jan  1 00:00:00 2001"}, false},
		{"리드 시작 칸 없음(8칸)", []string{"s", pid(dead), st, "-", "n via peer t1", "-", "new.txt", pid(me)}, false},
	} {
		line(c.f...)
		if got := localLeaseBusy(work, gd); (got != "") != c.busy {
			t.Errorf("%s: localLeaseBusy = %q, 바람 바쁨 %v", c.name, got, c.busy)
		}
	}
	// 리눅스 등록부 procStart(숫자만 = /proc/<pid>/stat 시작 틱)
	if b, err := os.ReadFile("/proc/self/stat"); err == nil {
		s := string(b)
		f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
		line("s", pid(dead), "1", "-", "n via peer t1", "-", "new.txt", pid(me), f[19])
		if localLeaseBusy(work, gd) == "" {
			t.Error("리드 시작 틱이 맞는데 바쁘지 않음")
		}
		line("s", pid(me), f[19]+"1", "-", "n", "-", "new.txt")
		if got := localLeaseBusy(work, gd); got != "" {
			t.Errorf("시작 틱 불일치인데 바쁨 %q", got)
		}
	}
}
