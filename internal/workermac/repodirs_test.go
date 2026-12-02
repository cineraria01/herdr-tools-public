package workermac

// 2026-12-03 ht-backlog-lane-1203 8번: 신뢰 기본값·hc 문맥 읽기 점검은 worker.repo에서 — 보호 폴더(Documents) 고정값 없음

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestDefaultTrust(t *testing.T) {
	for in, want := range map[string]string{
		"":                                 "",
		"src/example-app work/example-app": "src work",
		"work/app/a work/app/b/ x":         "work/app x",
		"src/a src/b":                      "src",
	} {
		if got := DefaultTrust(in); got != want {
			t.Errorf("DefaultTrust(%q) = %q, 바람 %q", in, got, want)
		}
		if strings.Contains(DefaultTrust(in), "Documents") {
			t.Errorf("보호 폴더 기본값: %q", in)
		}
	}
}

// 처음 있는 후보만 읽고, *는 펼치지 않으며, 하나도 없으면 none
func TestRepoReadScript(t *testing.T) {
	h := t.TempDir()
	run := func(repos string) string {
		c := exec.Command("/bin/sh", "-c", RepoReadScript(repos))
		c.Env = append(os.Environ(), "HOME="+h)
		b, err := c.Output()
		if err != nil {
			t.Fatalf("%v", err)
		}
		return strings.TrimSpace(string(b))
	}
	if got := run("src/a work/a"); got != "none" {
		t.Errorf("없음: %q", got)
	}
	os.MkdirAll(h+"/work/a", 0o755)
	os.MkdirAll(h+"/xa", 0o755)
	if got := run("src/a work/a"); got != "ok work/a" {
		t.Errorf("둘째 후보: %q", got)
	}
	if got := run("x*"); got != "none" {
		t.Errorf("*를 펼쳤다: %q", got)
	}
	if os.Getuid() != 0 {
		os.Chmod(h+"/work/a", 0o000)
		defer os.Chmod(h+"/work/a", 0o755)
		if got := run("work/a"); got != "no work/a" {
			t.Errorf("읽기 거부: %q", got)
		}
	}
}
