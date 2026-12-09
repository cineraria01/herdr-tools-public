//go:build !windows

package main

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// 리눅스 Claude 세션 등록부의 procStart는 ps lstart 글자가 아니라 시작 틱(/proc/<pid>/stat 22번째 칸)이다. alive가 그것을 ps lstart와
// 글자로 견줘 산 Claude 리드의 임대를 「끝난 주인」으로 읽었다 — 리눅스에서 다른 에이전트가 경고만 받고 산 리드의 미커밋 파일을
// 넘겨받았다(2026-12-09 ht-group-lead-hardening, 작업 중 발견해 함께 고침)

// testStartTicks: 시험이 따로 읽은 pid의 시작 틱 — 마지막 ')' 뒤 20번째 칸(1칸 pid·2칸 (comm) 다음부터 3칸이 첫째)
func testStartTicks(t *testing.T, pid int) string {
	t.Helper()
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) < 20 {
		t.Fatalf("/proc/%d/stat 칸이 모자람: %q", pid, s)
	}
	return f[19]
}

func skipNoProc(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("시작 틱은 리눅스 /proc만")
	}
}

// statStartTicks: comm에 공백·괄호가 들어도 마지막 ')' 뒤로 센다. 실제 /proc/self/stat 꼴과도 맞는다
func TestStatStartTicks(t *testing.T) {
	line := "123 (a b) c)) S 1 1 1 0 -1 4194304 118 0 0 0 0 0 0 0 20 0 1 0 3988094 7331840 447 0"
	if got, ok := statStartTicks(line); !ok || got != "3988094" {
		t.Errorf("statStartTicks = %q %v, want 3988094", got, ok)
	}
	for _, bad := range []string{"", "123 (x) S 1 2", "123 x S 1 1 1 0 -1 4194304 118 0 0 0 0 0 0 0 20 0 1 0 39 7", "1 (x) S 1 1 1 0 -1 4 1 0 0 0 0 0 0 0 20 0 1 0 -5 7"} {
		if got, ok := statStartTicks(bad); ok {
			t.Errorf("statStartTicks(%q) = %q, want 모름", bad, got)
		}
	}
	skipNoProc(t)
	want := testStartTicks(t, os.Getpid())
	if got, ok := procStartTicks(strconv.Itoa(os.Getpid())); !ok || got != want {
		t.Errorf("procStartTicks(self) = %q %v, want %q", got, ok, want)
	}
}

// alive·startIs: 숫자만인 시작 값은 /proc 시작 틱과, 글자는 지금처럼 ps lstart와 견준다
func TestAliveLinuxStartTicks(t *testing.T) {
	skipNoProc(t)
	b := newPeerBox(t)
	b.session("lead", "ticks")
	pid := strconv.Itoa(b.pids["lead"])
	ticks := testStartTicks(t, b.pids["lead"])
	n, _ := strconv.Atoi(ticks)
	g := &cg{psc: map[string]string{}, aok: map[string]bool{}}
	if !g.alive(pid, ticks) {
		t.Errorf("시작 틱이 맞는 산 pid를 죽은 것으로 읽었다(pid %s 틱 %s)", pid, ticks)
	}
	if g.alive(pid, strconv.Itoa(n+1)) {
		t.Error("시작 틱이 다른(pid 재사용) 것을 산 것으로 읽었다")
	}
	if !g.alive(pid, b.starts["lead"]) || g.alive(pid, "Thu Jan  1 00:00:00 1970") {
		t.Error("ps lstart 글자 비교가 바뀌었다")
	}
	if m, known := g.startIs(pid, ticks); !m || !known {
		t.Errorf("startIs(틱) = %v %v", m, known)
	}
}

// 리눅스 꼴 등록부의 산 리드가 고치는 미커밋 파일은 외부 세션이 넘겨받지 못한다(고치기 전: 끝난 에이전트로 읽어 경고만 하고 통과).
// 리드 표식의 시작 값이 시작 틱이어도 위임은 그 pid의 실제 시작과 견준다
func TestLinuxTicksLeaseProtected(t *testing.T) {
	skipNoProc(t)
	b := newPeerBox(t)
	b.session("lead", "ticks")
	b.session("ext", "ticks")
	b.session("peer", "ticks")
	if rc, e := b.edit("lead", "a.txt"); rc != 0 {
		t.Fatalf("리드 첫 편집 rc=%d %s", rc, e)
	}
	b.write("a.txt")
	if rc, e := b.edit("ext", "a.txt"); rc != 2 || !strings.Contains(e, "고치는 중") {
		t.Errorf("외부 세션이 산 리드(시작 틱 등록부)의 미커밋 파일 편집: rc=%d(want 2) %s", rc, e)
	}
	env := []string{"HC_PEER_CALL=1", "HC_PEER_OWNER_PID=" + strconv.Itoa(b.pids["lead"]), "HC_PEER_OWNER_START=" + testStartTicks(t, b.pids["lead"])}
	if rc, e := b.edit("peer", "b.txt", env...); rc != 0 {
		t.Fatalf("동료 편집 rc=%d %s", rc, e)
	}
	b.write("b.txt")
	if f := b.owner("b.txt"); len(f) != 9 || f[7] != strconv.Itoa(b.pids["lead"]) {
		t.Errorf("시작 틱 표식의 위임 칸이 없다: %q", f)
	}
	if rc, e := b.edit("lead", "b.txt"); rc != 0 {
		t.Errorf("리드가 동료 작업물 편집 rc=%d(want 0) %s", rc, e)
	}
}

// 감사 M2: 같은 프로세스의 자기 시작 값 꼴이 바뀌어도(등록부에 세션 있음 = 시작 틱 ↔ 없음·/clear 뒤 = ps lstart) 자기 임대다.
// 고치기 전: mine()의 글자 비교가 거짓이고 alive()가 틱을 /proc으로 맞혀 「산 남의 임대」로 막았다
func TestSelfMixedStartForm(t *testing.T) {
	skipNoProc(t)
	for _, c := range []struct{ name, first, then string }{{"틱 → lstart", "ticks", ""}, {"lstart → 틱", "", "ticks"}} {
		t.Run(c.name, func(t *testing.T) {
			b := newPeerBox(t)
			b.session("a", c.first)
			b.session("ext", "")
			if rc, e := b.edit("a", "a.txt"); rc != 0 {
				t.Fatalf("첫 편집 rc=%d %s", rc, e)
			}
			b.write("a.txt")
			b.reg("a", c.then)
			if rc, e := b.edit("a", "a.txt"); rc != 0 {
				t.Errorf("같은 프로세스가 꼴만 바뀐 시작 값으로 자기 임대 편집: rc=%d(want 0) %s", rc, e)
			}
			if rc, e := b.bash("a", "git add a.txt"); rc != 0 {
				t.Errorf("같은 프로세스 git add rc=%d(want 0) %s", rc, e)
			}
			if rc, e := b.edit("ext", "a.txt"); rc != 2 {
				t.Errorf("외부 세션 편집 rc=%d(want 2) %s", rc, e)
			}
		})
	}
}

// 시작 값이 다른 프로세스 인스턴스(pid 재사용)의 임대는 같은 pid라도 내 것이 아니다 — M2 고침이 이것을 풀지 않는다
func TestSelfPidReuseNotMine(t *testing.T) {
	skipNoProc(t)
	b := newPeerBox(t)
	b.session("a", "ticks")
	ticks, _ := strconv.Atoi(testStartTicks(t, b.pids["a"]))
	g := &cg{mypid: strconv.Itoa(b.pids["a"]), mystart: testStartTicks(t, b.pids["a"]), psc: map[string]string{}}
	g.setOwner(strings.Join([]string{"s", g.mypid, strconv.Itoa(ticks - 1), "", "n", "t", "a.go"}, us))
	if g.mine() {
		t.Error("시작 틱이 다른 같은 pid 임대를 내 것으로 읽었다")
	}
	g.setOwner(strings.Join([]string{"s", g.mypid, "Thu Jan  1 00:00:00 1970", "", "n", "t", "a.go"}, us))
	if g.mine() {
		t.Error("lstart가 다른 같은 pid 임대를 내 것으로 읽었다")
	}
}
