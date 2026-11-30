package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// hc-lane patch-id(ht-audit-no-waste): 기준만 옮긴 rebase는 같은 값, 레인 몫이 바뀌면 다른 값, 변경이 없으면 「-」 — 승인 착지의
// 승인 patch-id(forkOf → lpatch)와 같은 값인지도 본다
func TestPatchIDRebaseSame(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git 없음")
	}
	d := t.TempDir()
	g := func(a ...string) string {
		t.Helper()
		o, err := exec.Command("git", append([]string{"-C", d, "-c", "user.name=t", "-c", "user.email=t@e.invalid"}, a...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", a, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	put := func(f, s string) {
		t.Helper()
		if err := os.WriteFile(d+"/"+f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g("init", "-q", "-b", "main")
	put("base.txt", "하나\n둘\n셋\n")
	g("add", "base.txt")
	g("commit", "-q", "-m", "처음")
	g("checkout", "-q", "-b", "w1")
	put("lane.txt", "레인 몫\n")
	g("add", "lane.txt")
	g("commit", "-q", "-m", "레인")
	s1 := g("rev-parse", "HEAD")
	g("checkout", "-q", "main")
	put("other.txt", "다른 레인이 착지\n")
	g("add", "other.txt")
	g("commit", "-q", "-m", "기준 전진")
	g("checkout", "-q", "w1")
	g("rebase", "-q", "main")
	s2 := g("rev-parse", "HEAD")
	put("lane.txt", "레인 몫\n고침\n")
	g("commit", "-q", "-am", "고침")
	s3 := g("rev-parse", "HEAD")
	t.Chdir(d)
	run := func(a ...string) (string, int) {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		old := os.Stdout
		os.Stdout = w
		rc := patchIDMain(a)
		os.Stdout = old
		w.Close()
		var b bytes.Buffer
		if _, err := io.Copy(&b, r); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(b.String()), rc
	}
	p1, rc1 := run(s1, "main")
	p2, rc2 := run(s2, "main")
	p3, rc3 := run(s3, "main")
	t.Logf("rebase 전 %s · rebase만 %s · 고친 뒤 %s", p1, p2, p3)
	if rc1 != 0 || rc2 != 0 || rc3 != 0 || len(p1) != 40 || p1 != p2 || p3 == p1 {
		t.Fatalf("기준만 옮긴 판은 같고 고친 판은 달라야: %q(%d) %q(%d) %q(%d)", p1, rc1, p2, rc2, p3, rc3)
	}
	// 승인 착지가 시작 표시에 적는 값(forkOf → lpatch)과 같은 값
	mb, rc := forkOf(s2, "main")
	if want, ok := lpatch(mb, s2); rc != 0 || !ok || want != p2 {
		t.Fatalf("승인 착지의 patch-id와 달라: %q vs %q", want, p2)
	}
	if p, rc := run("main", "main"); rc != 0 || p != "-" {
		t.Fatalf("변경 없음은 「-」: %q %d", p, rc)
	}
	if _, rc := run("없는커밋", "main"); rc != 75 {
		t.Fatalf("못 푸는 커밋은 75(모름): %d", rc)
	}
	if _, rc := run(s1); rc != 2 {
		t.Fatalf("인자 하나는 2: %d", rc)
	}
}
