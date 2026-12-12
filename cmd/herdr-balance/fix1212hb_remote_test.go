package main

// S6(2026-12-12 ht-audit-fix-1212): balance.remote 값이 「/」 없는 기계 이름이면 그 이름 뒤가 구분자(「/」)일 때만 맞는다 — 이름이 그
// 앞부분인 다른 기계(w1 → w1x/…)에 걸리지 않는다. 시작 때 도우미를 못 부르면 빈 목록에 고정하지 않고 뜸을 두고 다시 읽는다

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFixHbPrefixBoundary(t *testing.T) {
	for _, c := range []struct {
		tid  string
		ps   []string
		want bool
	}{
		{"w1/tab", []string{"w1"}, true},
		{"w1x/tab", []string{"w1"}, false},
		{"w1/tab", []string{"w1/"}, true},
		{"w1x/tab", []string{"w1/"}, false},
		{"w1/tab9", []string{"w1/tab"}, true}, // 「/」가 든 값은 예전처럼 글자 앞부분
		{"w1", []string{"w1"}, false},         // 원격 탭 id는 늘 「기계/…」
	} {
		if got := hasPrefix(c.tid, c.ps); got != c.want {
			t.Errorf("hasPrefix(%q, %q) = %v, %v여야", c.tid, c.ps, got, c.want)
		}
	}
}

func TestFixHbRemoteRetry(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir()) // ~/.local/bin에도 도우미 없음
	ctx := context.Background()
	src := newRemoteSrc(ctx)
	if l := src.get(ctx); len(l) != 0 {
		t.Fatalf("도우미 없음: %q — 빈 목록이어야", l)
	}
	tool := filepath.Join(bin, "herdr-tools-config")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n[ \"$1\" = get ] && echo 'w1 w2'\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if l := src.get(ctx); len(l) != 0 {
		t.Fatalf("뜸 안: %q — 아직 다시 읽지 않아야", l)
	}
	src.next = time.Now().Add(-time.Second) // 뜸이 지났다
	if l := src.get(ctx); len(l) != 2 || l[0] != "w1" || l[1] != "w2" {
		t.Fatalf("뜸 뒤: %q — 다시 읽어 w1 w2여야", l)
	}
	if err := os.Remove(tool); err != nil {
		t.Fatal(err)
	}
	src.next = time.Now().Add(-time.Second)
	if l := src.get(ctx); len(l) != 2 {
		t.Fatalf("한 번 읽은 뒤: %q — 그대로 써야(다시 읽지 않음)", l)
	}
}

// 감사 1차 보완: 설정이 없거나(file config 실패) 값을 못 읽는 설정(get 종료 0 아님)은 도우미가 답한 것 — 처음 한 번만 알리고 다시 읽지 않는다.
// 다시 읽기는 도우미를 못 부름·시간 넘김일 때만
func TestFixHbRemoteNoConfig(t *testing.T) {
	for _, body := range []string{
		"[ \"$1\" = get ] && exit 0\nexit 1\n", // 설정 파일 없음
		"[ \"$1\" = get ] && exit 3\nexit 0\n", // 값을 못 읽는 설정
	} {
		bin := t.TempDir()
		t.Setenv("PATH", bin)
		t.Setenv("HOME", t.TempDir())
		log := filepath.Join(bin, "calls")
		if err := os.WriteFile(filepath.Join(bin, "herdr-tools-config"), []byte("#!/bin/sh\necho x >> '"+log+"'\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		src := newRemoteSrc(ctx)
		n := len(hbLines(log))
		src.next = time.Now().Add(-time.Second)
		src.get(ctx)
		if m := len(hbLines(log)); m != n {
			t.Errorf("%q: 뜸 뒤 다시 불렀다(%d → %d) — 설정 문제는 처음 한 번만", body, n, m)
		}
	}
}

func hbLines(p string) []string {
	b, _ := os.ReadFile(p)
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}
