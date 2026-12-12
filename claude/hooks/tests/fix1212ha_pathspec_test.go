package tests

// ht-audit-fix-1212 Ha H1: git pathspec 마법(gitglossary 「pathspec」)이 남의 미커밋 파일을 담는데 cotenant-guard가 통과시켰다.
// 실측(git 2.43, 임시 저장소): 빼기(:!x·:^x·:(exclude)x)만 적은 pathspec은 「트리 전체에서 x를 뺀 것」이다 — 하위 폴더에서 불러도
// 뿌리 파일까지 담는다. git add -- ':!x'는 나머지를 모두 stage, git commit -- ':!x'는 나머지 변경을 모두 커밋,
// git rm -r --cached -- ':!x'는 나머지를 모두 index에서 지운다. :(icase)·:x(마법 없음)·뿌리 자체(./·..·절대 경로·:(glob) 빈 패턴)도 놓쳤다.

import (
	"strings"
	"testing"
)

// fix1212haRepo: 저장소 R, 산 에이전트 A(sa)가 a.txt를 고치는 중(미커밋, 임대), B(sb)가 명령을 낸다
func fix1212haRepo(t *testing.T) (*cg, string, int) {
	c := newCG(t)
	R, A, _ := repoAB(c)
	c.appendf(R+"/a.txt", "A의 미커밋\n")
	c.rec(c.leaseDirs(R), "a.txt", A, procStart(c, A), false)
	c.write(R+"/list.txt", "a.txt\n")
	return c, R, A
}

func TestFix1212haPathspecMagic(t *testing.T) {
	block := []struct{ cmd, sub string }{
		{"git add -- ':!b.txt'", ""},
		{"git add ':^b.txt'", ""},
		{"git add ':(exclude)b.txt'", ""},
		{"git add ':/!b.txt'", ""},
		{"git add ':!/b.txt'", ""},
		{"git add ':!:b.txt'", ""},
		{"git add ':(exclude)c.txt'", "sub"}, // 하위 폴더에서도 빼기만이면 뿌리의 a.txt까지
		{"git commit -m x -- ':!b.txt'", ""},
		{"git commit -m x ':(exclude)b.txt'", ""},
		{"git rm -r --cached -- ':!b.txt'", ""},
		{"git add ':(icase)A.TXT'", ""},
		{"git add ':(top,icase)A.txt'", "sub"},
		{"git add ':a.txt'", ""},
		{"git add ':(glob)'", ""},
		{"git add ./", ""},
		{"git add ..", "sub"},
		{"git commit -m x -- .", ""},
		{"git add --pathspec-from-file=list.txt", ""},
		{"git checkout --pathspec-from-file=list.txt", ""},
		{"git rm --pathspec-from-file list.txt", ""},
		{"git rm ':(glob)a.*'", ""},
		{"git rm -- ':/a.txt'", "sub"},
	}
	for _, b := range block {
		t.Run("막음 "+b.cmd+" @"+b.sub, func(t *testing.T) {
			c, R, A := fix1212haRepo(t)
			c.run("sb", "Bash", b.cmd, "", strings.TrimSuffix(R+"/"+b.sub, "/"))
			if c.RC != 2 {
				t.Errorf("rc=%d(want 2 — A(pid %d)의 미커밋 a.txt를 담는다) err=[%s]", c.RC, A, c.ERR)
			}
		})
	}
	for _, cmd := range []string{"git add b.txt ':!a.txt'", "git add ':!a.txt' b.txt", "git add ':(icase)B.TXT'",
		"git commit -m x -- b.txt ':(exclude)a.txt'", "git add ':(literal)b.txt'", "git add ':/b.txt'"} {
		t.Run("통과 "+cmd, func(t *testing.T) {
			c, R, _ := fix1212haRepo(t)
			c.appendf(R+"/b.txt", "B\n")
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 0 {
				t.Errorf("rc=%d(want 0 — a.txt는 빠지고 b.txt만) err=[%s]", c.RC, c.ERR)
			}
		})
	}
	// 혼자면(동거 없음) 빼기만인 add도 그대로 된다
	t.Run("혼자면 통과", func(t *testing.T) {
		c := newCG(t)
		R := c.T + "/r"
		c.R = R
		c.mkrepo(R)
		A := c.agent()
		c.reg(A, "sa", R, "agent-a")
		c.run("sa", "Bash", "git add -- ':!b.txt'", "", R)
		if c.RC != 0 {
			t.Errorf("rc=%d err=[%s]", c.RC, c.ERR)
		}
	})
}
