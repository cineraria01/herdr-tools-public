package main

// S1(2026-12-12 ht-audit-fix-1212): 조회 뒤 쓰기 전에 그 기계에서 고친 파일은 덮지 않는다 — 쓰기 조각(w·W)이 바꿔 넣기 직전 지금 값을
// 조회 때 값과 견줘 다르면 쓰지 않고 「충돌」로 알린다(base도 그대로 — 다음 --check에도 충돌로 보인다). 따로 고친 것은 덮지 않는다(3-way 규칙)

import (
	"os"
	"testing"
)

func TestFixHbWriteRaceKeepsMachineEdit(t *testing.T) {
	s := newSX(t)
	s.synced()
	s.treePrep()
	M, W1, LX := s.MAC, s.W1, s.LX
	a, beta := "/.claude/docs/a.md", "/.claude/skills/beta/SKILL.md"

	// 가짜 hc를 감싼다: $HCT/race.<기계>.<조각 이름>이 있으면 그 조각을 넘기기 직전 한 번 돌린다(조회~쓰기 사이 그 기계에서 고침).
	// 조각 글자 w·W는 대소문자만 달라 macOS 기본 APFS(대소문자 무시)에서 한 파일이 되므로 file·tree 이름으로 가른다(감사 2차 중간 5)
	real := s.T + "/bin/hc-real"
	if err := os.Rename(s.T+"/bin/hc", real); err != nil {
		t.Fatal(err)
	}
	s.putx(s.T+"/bin/hc", "#!/bin/bash\nm=; op=; prev=\nfor x in \"$@\"; do [ \"$prev\" = --on ] && m=$x; [ \"$prev\" = _ ] && op=$x; prev=$x; done\n"+
		"case $op in w) op=file ;; W) op=tree ;; esac\n"+
		"r=$HCT/race.$m.$op\nif [ -f \"$r\" ]; then sh \"$r\"; rm -f \"$r\"; fi\nexec \""+real+"\" \"$@\"\n")
	s.put(s.T+"/race.w1.file", "printf 'w1 local\\n' > \"$HCT/m/w1"+a+"\"\n")
	s.put(s.T+"/race.w1.tree", "printf 'beta w1\\n' > \"$HCT/m/w1"+beta+"\"\n")
	s.put(M+a, "a mac2\n")
	s.put(s.C+"/beta/SKILL.md", "beta 2\n")
	s.run()
	s.ok("조각 w: 조회 뒤 고친 파일은 충돌 — 덮지 않음", s.contains("충돌 w1 .claude/docs/a.md") && s.is(W1+a, "w1 local\n") && !s.has("w1 씀 .claude/docs/a.md"))
	s.ok("조각 W: 조회 뒤 고친 나무 파일은 충돌 — 덮지 않음", s.contains("충돌 w1 .claude/skills/beta/SKILL.md") && s.is(W1+beta, "beta w1\n") &&
		!s.has("w1 씀 .claude/skills/beta/SKILL.md"))
	s.ok("다른 기계는 그대로 씀", s.is(LX+a, "a mac2\n") && s.is(LX+beta, "beta 2\n"))
	s.ok("충돌이 남아 종료 0 아님", s.r.RC != 0)
	s.ok("조각을 실제로 감쌌다", !fix1212hbThere(s.T+"/race.w1.file") && !fix1212hbThere(s.T+"/race.w1.tree"))
	if err := os.Rename(real, s.T+"/bin/hc"); err != nil {
		t.Fatal(err)
	}
	s.run("--check")
	s.ok("다음 --check에도 충돌(base를 맥 값으로 바꾸지 않음)", s.r.RC != 0 && s.contains("충돌 w1 .claude/docs/a.md") && s.contains("충돌 w1 .claude/skills/beta/SKILL.md"))
	s.c.Done()
}

// 조각 w: 조회 때 값(다섯째 인자)을 주지 않으면 예전처럼 보지 않는다(--pull·저장소 맞추기), 주면 다를 때 종료 7·파일 그대로
func TestFixHbAgentWHeld(t *testing.T) {
	h := t.TempDir()
	k := ".claude/docs/a.md"
	a4Put(t, h+"/"+k, "orig\n")
	if rc := a4Agent(t, h, "v1\n", "w", k, "-", a4Sig("v1\n", "-"), "S", a4Sig("other\n", "-")); rc != 7 || a4Read(h+"/"+k) != "orig\n" {
		t.Fatalf("다른 조회 값: 종료 %d·내용 %q — 7·그대로여야", rc, a4Read(h+"/"+k))
	}
	if rc := a4Agent(t, h, "v1\n", "w", k, "-", a4Sig("v1\n", "-"), "S", "-"); rc != 7 || a4Read(h+"/"+k) != "orig\n" {
		t.Fatalf("조회 때 없던 파일이 생김: 종료 %d — 7이어야", rc)
	}
	if rc := a4Agent(t, h, "v1\n", "w", k, "-", a4Sig("v1\n", "-"), "S", a4Sig("orig\n", "x")); rc != 0 || a4Read(h+"/"+k) != "v1\n" {
		t.Fatalf("같은 내용(실행 권한만 다름): 종료 %d — 써야", rc)
	}
	if rc := a4Agent(t, h, "v2\n", "w", ".claude/docs/new.md", "-", a4Sig("v2\n", "-"), "S", "-"); rc != 0 || a4Read(h+"/.claude/docs/new.md") != "v2\n" {
		t.Fatalf("조회 때도 지금도 없음: 종료 %d — 써야", rc)
	}
	if rc := a4Agent(t, h, "v3\n", "w", k, "-", a4Sig("v3\n", "-"), "S"); rc != 0 || a4Read(h+"/"+k) != "v3\n" {
		t.Fatalf("조회 값 없음(예전 꼴): 종료 %d — 써야", rc)
	}
}

func fix1212hbThere(p string) bool { _, err := os.Lstat(p); return err == nil }
