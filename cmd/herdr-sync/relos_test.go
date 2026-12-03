package main

// 2026-12-03 ht-backlog-lane-1203 1번: 이름으로 댄 리눅스 대상 기계가 이번에 꺼져 있어도, 예전에 닿아 OS를 안 기계면 그 OS로 릴리스를 올린다
// (자산 목록이 접속에 따라 갈리지 않게 — R-218은 그대로: 한 번도 닿은 적 없는 기계만 보류)

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/machineos"
)

func TestReleaseUsesRememberedOS(t *testing.T) {
	if goBin() == "" || testing.Short() {
		t.Skip("go 없음 또는 -short")
	}
	hct, _ := ghEnv(t)
	REPO, STATE = newRepo(t), t.TempDir()
	t.Setenv("HOME", t.TempDir()) // 기계 OS 등록부(machineos.Path)를 이 시험만의 자리로
	for p, c := range map[string]string{"go.mod": "module herdr-tools\n\ngo 1.24\n", "cmd/hello/main.go": "package main\n\nfunc main() {}\n"} {
		os.MkdirAll(filepath.Dir(REPO+"/"+p), 0o755)
		os.WriteFile(REPO+"/"+p, []byte(c), 0o644)
	}
	gitT(t, REPO, "add", "-A")
	gitT(t, REPO, "commit", "-qm", "go")
	checked := gitT(t, REPO, "rev-parse", "HEAD")
	t.Setenv("HERDR_SYNC_RELEASE_URL", "file://"+hct+"/rel")
	oldB, oldOS := BINS, machOS
	defer func() { BINS, machOS = oldB, oldOS }()
	BINS = []binUnit{{"hello", "macos"}, {"hello", "lx"}}

	// 처음: lx가 닿았다 — 그 OS를 기억한다
	machOS = map[string]string{"lx": "Linux"}
	if got := knownOS(machOS); got["lx"] != "Linux" {
		t.Fatalf("닿은 기계 OS: %v", got)
	}
	// 두 번째: lx가 꺼졌다 — 기억한 OS로 리눅스 자산까지 올린다
	machOS = map[string]string{}
	rel := &relInfo{c12: checked[:12], src: "s"}
	var warns []string
	release(rel, "https://github.com/test/pub.git", checked, func(s string) { warns = append(warns, s) })
	if len(warns) != 0 || rel.tag != "bin-"+checked[:12] || !rel.lx["hello"] {
		t.Fatalf("꺼진 기계 때문에 보류됐다: %v %+v", warns, rel)
	}
	if s := readOr(hct + "/rel/bin-" + checked[:12] + "/SHA256SUMS"); !strings.Contains(s, "hello-linux-amd64") {
		t.Errorf("기억한 리눅스 기계 자산이 명세에 없다: %q", s)
	}
	// 깨진 줄은 모름으로 — 지금 닿은 값이 기억보다 앞선다
	reg, err := machineos.Path()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(reg, []byte("lx\tLinux\nbroken\n"), 0o644)
	if got := knownOS(map[string]string{"lx": "Darwin"}); got["lx"] != "Darwin" || got["broken"] != "" {
		t.Errorf("지금 값이 앞서야: %v", got)
	}
	if got := knownOS(map[string]string{}); got["lx"] != "Darwin" {
		t.Errorf("바뀐 OS를 기억하지 않았다: %v", got)
	}
}
