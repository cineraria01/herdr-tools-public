package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// readCopyPlan: 사본 셸 출력 꼴 → 사본 맨 위·cwd·skip
func TestReadCopyPlan(t *testing.T) {
	for _, c := range []struct {
		out, top, dir, skip string
		ok                  bool
	}{
		{"copy\n/r/ab12cd/rc\n", "/r/ab12cd/rc", "/r/ab12cd/rc", "", true},
		{"copy\n/r/ab12cd/rc\nsub/x/", "/r/ab12cd/rc", "/r/ab12cd/rc/sub/x", "", true},
		{"skip 이 폴더가 커밋 abc 에 없다", "", "", "이 폴더가 커밋 abc 에 없다", true},
		{"copy\nrel/rc\n", "", "", "", false},      // 절대 경로가 아님
		{"copy\n/r/ab12cd/x\n", "", "", "", false}, // 사본 이름 rc가 아님
		{"", "", "", "", false},
	} {
		top, dir, skip, ok := readCopyPlan(c.out)
		if top != c.top || dir != c.dir || skip != c.skip || ok != c.ok {
			t.Errorf("%q → %q %q %q %v", c.out, top, dir, skip, ok)
		}
	}
}

// origSig: 원래 폴더의 HEAD가 원격 추적 참조에 든 커밋이면 「remote」(앞당김은 바뀜 아님), 원격에 없는 새 커밋·추적 파일 변경은 다르다
func TestOrigSig(t *testing.T) {
	d := t.TempDir()
	sh := func(s string) {
		t.Helper()
		c := exec.Command("sh", "-c", s)
		c.Dir = d
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_NOSYSTEM=1")
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", s, err, b)
		}
	}
	sig := func() string {
		c := exec.Command("sh", "-c", origSig)
		c.Dir = d
		b, err := c.Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	sh(`git init -q -b main . && printf a >a && git add a && git commit -qm a && git update-ref refs/remotes/origin/main HEAD`)
	s0 := sig()
	if !strings.HasPrefix(s0, "refs/heads/main remote\n") {
		t.Fatalf("원격에 든 HEAD: %q", s0)
	}
	sh(`printf b >b && git add b && git commit -qm b && git update-ref refs/remotes/origin/main HEAD`) // 앞당김과 같은 꼴
	if s := sig(); s != s0 {
		t.Fatalf("원격 커밋으로 옮긴 HEAD가 다르게 나옴: %q", s)
	}
	sh(`printf c >c && git add c && git commit -qm c`) // 원격에 없는 새 커밋
	if s := sig(); s == s0 || strings.Contains(s, "remote") {
		t.Fatalf("원격에 없는 커밋을 못 가름: %q", s)
	}
	sh(`git reset -q --hard origin/main && printf x >>a`)
	if s := sig(); !strings.Contains(s, " M a") {
		t.Fatalf("추적 파일 변경을 못 가름: %q", s)
	}
	if _, err := os.Stat(filepath.Join(d, ".git", "index.lock")); err == nil {
		t.Fatal("색인 잠금이 남음")
	}
}
