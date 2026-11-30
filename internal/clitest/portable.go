package clitest

// 두 OS(맥·리눅스)에서 같은 뜻으로 도는 시험 도우미(2026-11-30 ht-linux-verify, docs/ops/linux.md)

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// PathWithout: path(콜론으로 이은 폴더들)에서 names 실행 파일을 뺀 PATH. 그 이름이 든 폴더는 나머지 항목을 링크로 모은 새 폴더로
// 바꾸고, 없는 폴더는 그대로 둔다 — 리눅스는 gh 등이 /usr/bin에 깔려 「PATH를 /usr/bin:/bin으로 줄이면 없다」가 맞지 않는다(맥은 그대로)
func PathWithout(t *testing.T, path string, names ...string) string {
	t.Helper()
	drop := map[string]bool{}
	for _, n := range names {
		drop[n] = true
	}
	var out []string
	for _, d := range filepath.SplitList(path) {
		has := false
		for n := range drop {
			if _, err := os.Lstat(filepath.Join(d, n)); err == nil {
				has = true
			}
		}
		if !has {
			out = append(out, d)
			continue
		}
		es, err := os.ReadDir(d)
		if err != nil {
			t.Fatalf("PathWithout: %v", err)
		}
		nd := t.TempDir()
		for _, e := range es {
			if !drop[e.Name()] {
				if err := os.Symlink(filepath.Join(d, e.Name()), filepath.Join(nd, e.Name())); err != nil {
					t.Fatalf("PathWithout: %v", err)
				}
			}
		}
		out = append(out, nd)
	}
	return strings.Join(out, string(os.PathListSeparator))
}

// MacBase64: dir에 맥 꼴 base64(풀기 -D)를 둔다 — 원격이 늘 맥이라 제품 코드는 원격 본문을 「base64 -D」로 풀고, 시험의 가짜
// 원격(가짜 ssh가 이 기계에서 sh -c로 돌림)도 그 글을 그대로 돈다. GNU base64(리눅스)는 -D가 없어(-d·--decode) 가짜 원격 명령
// 폴더(pgrep·launchctl·pmset 등 다른 맥 명령을 흉내 내는 곳)에 -D를 --decode로 옮기는 base64를 둔다.
// 이 기계 base64가 이미 -D를 알면(맥) 아무것도 두지 않는다.
func MacBase64(t *testing.T, dir string) {
	t.Helper()
	real, err := exec.LookPath("base64")
	if err != nil {
		t.Fatalf("MacBase64: %v", err)
	}
	probe := exec.Command(real, "-D")
	probe.Stdin = strings.NewReader("eA==\n")
	if out, err := probe.Output(); err == nil && string(out) == "x" {
		return
	}
	body := "#!/bin/sh\n# 맥 base64 -D(풀기)를 이 기계 base64의 --decode로 — clitest.MacBase64\n" +
		"if [ \"${1-}\" = -D ]; then shift; set -- --decode \"$@\"; fi\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "base64"), []byte(body), 0o755); err != nil {
		t.Fatalf("MacBase64: %v", err)
	}
}
