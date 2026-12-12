package main

import (
	"os"
	"strings"
	"testing"
)

// TestFixLow4CheckoutFirstOperand: git checkout의 첫 피연산자를 git 2.43 parse_branchname_arg대로 가른다(감사 낮음 — 과탐).
// 뒤에 피연산자가 더 있고 `--`가 없으면 git은 rev로 풀리는 첫 피연산자가 지금 폴더에 파일로도 있을 때
// 「ambiguous argument … both revision and filename」로 아무것도 하지 않는다(실측). 그래서 지금 폴더에 실제로 있는 경로면
// 경로이거나 git이 멈추는 것 — tree-ish로 트리 전체를 되돌리는 일은 없다. 그 밖(없는 이름·글롭·변수·--git-dir·--work-tree·
// GIT_ 환경)은 지금처럼 tree-ish로 본다(막는 쪽). `:/글`은 커밋 메시지로 찾는 rev라 tree-ish다(실측 — 작업 중 발견해 함께 고침)
func TestFixLow4CheckoutFirstOperand(t *testing.T) {
	t.Setenv("GIT_DIR", "")
	t.Setenv("GIT_WORK_TREE", "")
	d := t.TempDir()
	for _, f := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(d+"/"+f, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(d+"/x", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(d+"/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	const whole = "git checkout (빼기 pathspec만 — 트리 전체)"
	for _, c := range []struct {
		cmd   string
		whole bool
	}{
		{"git checkout a.txt ':!b.txt'", false},           // 과탐이던 것: a.txt는 있는 경로 — 경로 a.txt만 되돌린다(실측)
		{"git checkout x ':!x/f'", false},                 // 있는 폴더
		{"git checkout ./a.txt ':(exclude)b.txt'", false}, // 있는 경로
		{"git checkout a.txt", false},
		{"git checkout HEAD ':!x'", true},   // HEAD 파일 없음 — tree-ish(실측 트리 전체)
		{"git checkout main ':!x'", true},   // 브랜치
		{"git checkout nosuch ':!x'", true}, // 없는 이름 — 모르니 tree-ish 쪽
		{"git checkout ':/i' ':!x'", true},  // :/글 = 메시지로 찾은 커밋(실측 트리 전체)
		{"git checkout ':/' ':!x'", true},
		{"git checkout '*.txt' ':!b.txt'", true},                     // 글롭 — 글자 그대로의 파일이 아니다
		{"git checkout $f ':!b.txt'", true},                          // 변수
		{"git -C sub checkout a.txt ':!b.txt'", true},                // sub/a.txt 없음
		{"git --work-tree=" + d + " checkout a.txt ':!b.txt'", true}, // 바깥 work tree — git이 겹침을 보지 않는다(실측)
		{"git --git-dir " + d + "/.git checkout a.txt ':!b.txt'", true},
		{"GIT_DIR=" + d + "/.git git checkout a.txt ':!b.txt'", true},
		{"export GIT_WORK_TREE=" + d + "; git checkout a.txt ':!b.txt'", true},
		{"git checkout ':!b.txt'", true},
		{"git checkout ':/!b.txt'", true}, // 빼기로 시작 — 경로로 읽어도 트리 전체
	} {
		all := cgAnalyze(c.cmd, d, "/h")
		got, dp := false, false
		for _, l := range all {
			f := strings.Split(l, "\x1f")
			if f[0] == "DISCARD" && f[2] == whole {
				got = true
			}
			if f[0] == "DISCARDPATH" {
				dp = true
			}
		}
		if got != c.whole {
			t.Errorf("%s: 트리 전체 DISCARD %v, want %v (%q)", c.cmd, got, c.whole, all)
		}
		if !dp {
			t.Errorf("%s: DISCARDPATH 없음 — 경로 소유 보호가 빠졌다 (%q)", c.cmd, all)
		}
	}
	// 훅 프로세스 환경의 GIT_WORK_TREE도 git checkout이 물려받는다 — tree-ish 쪽
	t.Setenv("GIT_WORK_TREE", d)
	got := false
	for _, l := range cgAnalyze("git checkout a.txt ':!b.txt'", d, "/h") {
		if f := strings.Split(l, "\x1f"); f[0] == "DISCARD" && f[2] == whole {
			got = true
		}
	}
	if !got {
		t.Errorf("환경 GIT_WORK_TREE: 트리 전체 DISCARD가 없다")
	}
}

// TestFixLow4CheckoutAlone: 감사 atpxp4u 중간 1 — 훅 시점의 파일 존재는 그 git checkout이 줄의 단독 명령일 때만 믿는다. 같은 줄 앞 명령
// (rm·mv로 그 이름을 지움)·명령 치환·조건부·뒤에 함께 도는 명령(& ·|)·하위 셸 줄(bash -c·eval — 바깥 줄에 앞 명령이 있을 수 있다)이면
// 옛 규칙(첫 피연산자 = tree-ish, 막는 쪽) 그대로. 실측 git 2.43: 브랜치 dup·파일 dup에서 `rm dup && git checkout dup ':!b.txt'`가
// a.txt의 미커밋 변경을 지웠다(옛 판은 막고, 7db93c31은 놓쳤다)
func TestFixLow4CheckoutAlone(t *testing.T) {
	t.Setenv("GIT_DIR", "")
	t.Setenv("GIT_WORK_TREE", "")
	d := t.TempDir()
	for _, f := range []string{"dup", "a.txt", "b.txt"} {
		if err := os.WriteFile(d+"/"+f, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const whole = "git checkout (빼기 pathspec만 — 트리 전체)"
	has := func(out []string) bool {
		for _, l := range out {
			if f := strings.Split(l, "\x1f"); f[0] == "DISCARD" && f[2] == whole {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		cmd   string
		whole bool
	}{
		{"git checkout dup ':!b.txt'", false}, // 단독 — 있는 이름은 경로이거나 git이 ambiguous로 멈춤(실측)
		{"  git checkout dup ':!b.txt'  \n", false},
		{"git checkout dup ':!b.txt' # 설명", false},
		{"rm dup && git checkout dup ':!b.txt'", true}, // 감사 재현
		{"mv dup dup.bak; git checkout dup ':!b.txt'", true},
		{"rm dup\ngit checkout dup ':!b.txt'", true},
		{"false || git checkout dup ':!b.txt'", true},
		{"if rm dup; then git checkout dup ':!b.txt'; fi", true},
		{"(rm dup); git checkout dup ':!b.txt'", true},
		{"x=$(rm dup); git checkout dup ':!b.txt'", true},
		{"echo `rm dup` && git checkout dup ':!b.txt'", true},
		{"rm dup | git checkout dup ':!b.txt'", true},
		{"git checkout dup ':!b.txt' & rm dup", true}, // 함께 돈다
		{"git checkout dup ':!b.txt' | cat", true},
		{"cd . && git checkout dup ':!b.txt'", true},
	} {
		if got := has(cgAnalyze(c.cmd, d, "/h")); got != c.whole {
			t.Errorf("%q: 트리 전체 DISCARD %v, want %v", c.cmd, got, c.whole)
		}
	}
	// bash -c·eval·hc exec가 돌릴 줄(SUB)을 다시 가를 때는 바깥 줄에 앞 명령이 있을 수 있다 — 단독이어도 옛 규칙
	if !has(cgAnalyzeSub("git checkout dup ':!b.txt'", d, "/h")) {
		t.Errorf("하위 줄의 git checkout dup ':!b.txt': 트리 전체 DISCARD가 없다")
	}
}
