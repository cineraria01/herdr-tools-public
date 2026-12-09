//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// 결함 c3d9962a82cd: 동료 편집 → 동료 종료 → 리드는 편집 없이 살아 있음(git add·commit만 하거나 그대로 둠) — 위임 줄의 1칸 pid(동료)만
// 산 것으로 보던 판정이 「끝난 주인」으로 읽어 외부 세션이 넘겨받았다. 리드(8·9칸)가 살아 있는 동안 위임 줄은 산 임대다
// (시험 틀 peerBox는 cotenant_peer_test.go)
func TestPeerLeaseLeadAliveAfterPeerExit(t *testing.T) {
	b := newPeerBox(t)
	b.session("lead", "")
	b.session("peer", "")
	b.session("ext", "")
	if rc, e := b.edit("peer", "a.txt", b.delegate("lead")...); rc != 0 {
		t.Fatalf("동료 편집 rc=%d %s", rc, e)
	}
	b.write("a.txt")
	b.end("peer")
	if rc, e := b.edit("ext", "a.txt"); rc != 2 || !strings.Contains(e, "고치는 중") {
		t.Errorf("외부 세션 편집(미커밋·리드 살아 있음) rc=%d(want 2) %s", rc, e)
	}
	if rc, e := b.bash("ext", "git add a.txt"); rc != 2 {
		t.Errorf("외부 세션 git add rc=%d(want 2) %s", rc, e)
	}
	if rc, e := b.bash("ext", "echo x > a.txt"); rc != 2 {
		t.Errorf("외부 세션 Bash 쓰기 rc=%d(want 2) %s", rc, e)
	}
	if rc, e := b.bash("lead", "git add a.txt"); rc != 0 {
		t.Errorf("리드 git add rc=%d(want 0) %s", rc, e)
	}
	if rc, e := b.bash("lead", "git commit -m peer-work -- a.txt"); rc != 0 {
		t.Errorf("리드 git commit rc=%d(want 0) %s", rc, e)
	}
	// 리드가 훅 판정을 받은 그 add·commit을 실제로 한다 — 커밋된 뒤에도 10분 안이면 산 임대 규칙(refuseLive)대로 지킨다
	for _, a := range [][]string{{"add", "--", "a.txt"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "peer-work", "--", "a.txt"}} {
		if out, err := exec.Command("git", append([]string{"-C", b.R}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if rc, e := b.edit("ext", "a.txt"); rc != 2 || !strings.Contains(e, "10분 안") {
		t.Errorf("외부 세션 편집(커밋 뒤 10분 안) rc=%d(want 2) %s", rc, e)
	}
	if f := b.owner("a.txt"); len(f) != 9 || f[1] != strconv.Itoa(b.pids["peer"]) || f[7] != strconv.Itoa(b.pids["lead"]) {
		t.Errorf("외부 세션 시도 뒤 위임 줄이 바뀌었다: %q", f)
	}
}

// 순서 반대: 리드가 먼저 끝나도 동료가 살아 있으면 지키고, 둘 다 끝나면 외부 세션이 넘겨받는다
func TestPeerLeaseBothExitTakeover(t *testing.T) {
	b := newPeerBox(t)
	b.session("lead", "")
	b.session("peer", "")
	b.session("ext", "")
	if rc, e := b.edit("peer", "a.txt", b.delegate("lead")...); rc != 0 {
		t.Fatalf("동료 편집 rc=%d %s", rc, e)
	}
	b.write("a.txt")
	b.end("lead")
	if rc, e := b.edit("ext", "a.txt"); rc != 2 || !strings.Contains(e, "고치는 중") {
		t.Errorf("리드만 끝남 — 외부 세션 편집 rc=%d(want 2) %s", rc, e)
	}
	b.end("peer")
	if rc, e := b.bash("ext", "git add a.txt"); rc != 0 {
		t.Errorf("둘 다 끝남 — 외부 세션 git add rc=%d(want 0) %s", rc, e)
	}
	if rc, e := b.edit("ext", "a.txt"); rc != 0 {
		t.Fatalf("둘 다 끝남 — 외부 세션 편집 rc=%d(want 0) %s", rc, e)
	}
	if f := b.owner("a.txt"); len(f) != 7 || f[0] != "ext" || f[1] != strconv.Itoa(b.pids["ext"]) {
		t.Errorf("둘 다 끝난 뒤 넘겨받은 주인이 외부 세션이 아니다: %q", f)
	}
}

// ownerAlive: 위임 줄은 1칸(동료)이나 8·9칸(리드) 중 하나가 살아 있으면 산다. 옛 7칸·시작 칸 없는 8칸 줄은 1칸만 본다
func TestOwnerAliveDelegated(t *testing.T) {
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	dp, self := strconv.Itoa(dead.Process.Pid), strconv.Itoa(os.Getpid())
	ls, known := psLstart(self)
	if !known || ls == "" {
		t.Fatal("ps lstart(self)를 못 읽음")
	}
	for _, c := range []struct {
		name string
		f    []string
		want bool
	}{
		{"옛 7칸·주인 죽음", []string{"s", dp, "", "", "n", "t", "a.go"}, false},
		{"옛 7칸·주인 삶", []string{"s", self, norm(ls), "", "n", "t", "a.go"}, true},
		{"9칸·동료 죽음·리드 삶", []string{"s", dp, "", "", "n", "t", "a.go", self, norm(ls)}, true},
		{"9칸·동료 죽음·리드 시작 다름(pid 재사용)", []string{"s", dp, "", "", "n", "t", "a.go", self, "Thu Jan  1 00:00:00 1970"}, false},
		{"9칸·둘 다 죽음", []string{"s", dp, "", "", "n", "t", "a.go", dp, norm(ls)}, false},
		{"8칸·리드 시작 없음", []string{"s", dp, "", "", "n", "t", "a.go", self}, false},
	} {
		g := &cg{aok: map[string]bool{}}
		g.setOwner(strings.Join(c.f, us))
		if got := g.ownerAlive(); got != c.want {
			t.Errorf("%s: ownerAlive = %v, want %v", c.name, got, c.want)
		}
	}
}

// atps4rc-nii363 낮음 1: 위임 줄(9칸)을 막을 때 안내는 실제로 살아 있는 주인을 가리킨다 — 동료가 끝나고 리드만 살아 있는데
// 끝난 동료 pid만 대며 「그 프로세스가 끝나면 풀린다」고 하면 기다릴 대상이 없다. 둘 다 살아 있으면 둘 다 댄다
func TestPeerLeaseRefuseNamesLiveOwner(t *testing.T) {
	for _, c := range []struct {
		name    string
		endPeer bool
	}{{"동료 끝남·리드 삶", true}, {"동료·리드 둘 다 삶", false}} {
		t.Run(c.name, func(t *testing.T) {
			b := newPeerBox(t)
			b.session("lead", "")
			b.session("peer", "")
			b.session("ext", "")
			if rc, e := b.edit("peer", "a.txt", b.delegate("lead")...); rc != 0 {
				t.Fatalf("동료 편집 rc=%d %s", rc, e)
			}
			b.write("a.txt")
			if c.endPeer {
				b.end("peer")
			}
			peer, lead := strconv.Itoa(b.pids["peer"]), strconv.Itoa(b.pids["lead"])
			rc, e := b.edit("ext", "a.txt")
			if rc != 2 || !strings.Contains(e, "고치는 중") {
				t.Fatalf("외부 세션 편집 rc=%d(want 2) %s", rc, e)
			}
			if !strings.Contains(e, "리드 pid "+lead) {
				t.Errorf("안내에 산 리드 pid %s 가 없다: %s", lead, e)
			}
			if strings.Contains(e, "그 프로세스가 끝나면") {
				t.Errorf("위임 줄인데 한 프로세스만 기다리라는 안내: %s", e)
			}
			if c.endPeer && strings.Contains(e, "(pid "+peer+", since") {
				t.Errorf("끝난 동료 pid %s 를 주인으로 안내했다: %s", peer, e)
			}
			if !c.endPeer && !strings.Contains(e, "동료 pid "+peer) {
				t.Errorf("산 동료 pid %s 가 안내에 없다: %s", peer, e)
			}
		})
	}
}
