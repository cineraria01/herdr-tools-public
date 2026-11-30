package tests

// ht-guard-git-ceiling(2026-12-01 04:07 지휘 맥): 형식 검증 도구가 자기 실행에 GIT_CEILING_DIRECTORIES=<작업 폴더>를 걸자,
// 그 도구가 띄운 에이전트의 출력 폴더 쓰기를 편집 가드가 「.git을 git이 열지 못했다」로 모두 막았다 — 가드는 저장소를 스스로
// 찾아 놓고 git을 호출자 환경 그대로 불렀다. 거꾸로 GIT_DIR·GIT_WORK_TREE를 걸면 가드가 엉뚱한 트리로 판정했다.
// 가드의 git은 호출자의 GIT_* 없이 돈다 — 이 시험은 막을 것이 그대로 막히는지와 막을 까닭 없는 쓰기가 지나는지를 함께 본다.

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestCotenantCallerGitEnv(t *testing.T) {
	// 호출자 환경 — 쓰는 폴더는 R/sub/deep(천장 아래, 형식 검증 도구가 작업 폴더를 천장으로 걸고 그 아래 출력 폴더에 쓴 꼴).
	// 천장이 쓰는 폴더 자신이면 git은 그 천장을 안 본다(그래서 sub/deep) — 엉뚱한 저장소 O, 빈 색인도
	cases := []struct {
		name string
		env  func(R, O, T string) []string
	}{
		{"천장(GIT_CEILING_DIRECTORIES=sub)", func(R, O, T string) []string { return []string{"GIT_CEILING_DIRECTORIES=" + R + "/sub"} }},
		{"천장(GIT_CEILING_DIRECTORIES=R)", func(R, O, T string) []string { return []string{"GIT_CEILING_DIRECTORIES=" + R} }},
		{"엉뚱한 GIT_DIR·GIT_WORK_TREE", func(R, O, T string) []string { return []string{"GIT_DIR=" + O + "/.git", "GIT_WORK_TREE=" + O} }},
		{"엉뚱한 GIT_DIR만", func(R, O, T string) []string { return []string{"GIT_DIR=" + O + "/.git"} }},
		{"엉뚱한 GIT_COMMON_DIR·GIT_INDEX_FILE", func(R, O, T string) []string {
			return []string{"GIT_COMMON_DIR=" + O + "/.git", "GIT_INDEX_FILE=" + T + "/none.index"}
		}},
		{"파일시스템 넘기·천장 함께", func(R, O, T string) []string {
			return []string{"GIT_DISCOVERY_ACROSS_FILESYSTEM=1", "GIT_CEILING_DIRECTORIES=" + R + "/sub"}
		}},
		// 작업 중 발견: 가드는 :(literal) 경로 표기·check-attr을 쓴다 — 표기를 끄거나 속성 출처를 바꾸는 변수도 판정을 흔든다
		{"경로 표기 끔(GIT_LITERAL_PATHSPECS)", func(R, O, T string) []string { return []string{"GIT_LITERAL_PATHSPECS=1"} }},
		{"경로 표기 바꿈(GIT_ICASE·GLOB_PATHSPECS)", func(R, O, T string) []string {
			return []string{"GIT_ICASE_PATHSPECS=1", "GIT_GLOB_PATHSPECS=1"}
		}},
		{"설정 주입(GIT_CONFIG_COUNT)", func(R, O, T string) []string {
			return []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.worktree", "GIT_CONFIG_VALUE_0=" + O}
		}},
	}
	setup := func(c *cg) (R, D string, A, B int) {
		R, A, B = repoAB(c)
		D = R + "/sub/deep"
		c.fatal(os.MkdirAll(D, 0o755))
		c.mkrepo(c.T + "/other")
		return R, D, A, B
	}
	for _, x := range cases {
		// 다른 에이전트 없는 트리의 쓰기(Write·셸 cp) — 통과하고 임대는 가드가 찾은 트리(R)에 쓴다
		t.Run(x.name+": 혼자인 트리의 쓰기는 통과", func(t *testing.T) {
			c := newCG(t)
			R, D, A, _ := setup(c)
			c.hookEnv = x.env(R, c.T+"/other", c.T)
			c.run("sa", "Write", D+"/x.txt", "", D)
			if c.RC != 0 {
				t.Fatalf("Write rc=%d(want 0) err=[%s]", c.RC, c.ERR)
			}
			if lf := c.leasefile(R, "sub/deep/x.txt"); field(lf, 2) != strconv.Itoa(A) {
				t.Errorf("임대가 R에 A로 없다: %s %q", lf, field(lf, 2))
			}
			c.run("sa", "Bash", "cp ../c.txt out.txt", "", D)
			if c.RC != 0 {
				t.Errorf("셸 cp rc=%d(want 0) err=[%s]", c.RC, c.ERR)
			}
		})
		// 산 다른 에이전트가 먼저 손댄 파일 — 변수가 걸려 있어도 지금처럼 막힌다(변수로 가드를 피하지 못함)
		t.Run(x.name+": 남이 먼저 손댄 파일은 막힘", func(t *testing.T) {
			c := newCG(t)
			R, D, _, _ := setup(c)
			c.run("sa", "Write", D+"/x.txt", "", D)
			if c.RC != 0 {
				t.Fatalf("준비: A의 첫 쓰기 rc=%d err=[%s]", c.RC, c.ERR)
			}
			c.write(D+"/x.txt", "a\n")
			c.hookEnv = x.env(R, c.T+"/other", c.T)
			for _, y := range []struct{ tool, arg string }{{"Edit", D + "/x.txt"}, {"Write", D + "/x.txt"}, {"Bash", "echo x > x.txt"}, {"Bash", "git add x.txt"}} {
				c.run("sb", y.tool, y.arg, "", D)
				if c.RC != 2 || !strings.Contains(c.ERR, "agent-a") {
					t.Errorf("%s %s: rc=%d(want 2, agent-a) err=[%s]", y.tool, y.arg, c.RC, c.ERR)
				}
			}
		})
	}
	// 저장소 아닌 폴더·깨진 저장소 — 변수가 있어도 없을 때와 같은 판정
	for _, env := range [][]string{nil, {"GIT_CEILING_DIRECTORIES=/"}, {"GIT_DIR=/nonexistent/.git"}} {
		t.Run("저장소 아님·깨진 저장소 "+strings.Join(env, " "), func(t *testing.T) {
			c := newCG(t)
			c.reg(c.agent(), "sa", c.T, "agent-a")
			D := c.T + "/plain"
			c.fatal(os.MkdirAll(D, 0o755))
			c.hookEnv = env
			c.run("sa", "Write", D+"/a.txt", "", D)
			if c.RC != 0 {
				t.Errorf("저장소 아님 rc=%d(want 0) err=[%s]", c.RC, c.ERR)
			}
			W := c.T + "/wt"
			c.fatal(os.MkdirAll(W+"/sub", 0o755))
			c.write(W+"/.git", "gitdir: "+c.T+"/gone/.git/worktrees/wt\n")
			c.run("sa", "Write", W+"/sub/a.txt", "", W)
			if c.RC != 2 || !strings.Contains(c.ERR, W+"/.git") || !strings.Contains(c.ERR, "열지 못했다") || !strings.Contains(c.ERR, "git: fatal: not a git repository") {
				t.Errorf("끊긴 gitfile rc=%d(want 2, 무엇을 못 열었는지) err=[%s]", c.RC, c.ERR)
			}
		})
	}
	// 운영 장면: 임대 기록이 이미 쌓인 트리(변수 없이 돌던 판)에서 변수를 건 첫 호출, 같은 호출 두 번
	t.Run("쌓인 임대에서 처음·두 번", func(t *testing.T) {
		c := newCG(t)
		R, D, A, B := setup(c)
		c.run("sa", "Write", D+"/x.txt", "", D)
		c.run("sb", "Edit", R+"/b.txt", "", R)
		if c.RC != 0 || !exists(c.leasefile(R, "sub/deep/x.txt")) || !exists(c.leasefile(R, "b.txt")) {
			t.Fatalf("준비: 임대 쌓기 rc=%d err=[%s]", c.RC, c.ERR)
		}
		c.write(D+"/x.txt", "a\n")
		c.appendf(R+"/b.txt", "b\n")
		c.hookEnv = []string{"GIT_CEILING_DIRECTORIES=" + R + "/sub"}
		for i := 1; i <= 2; i++ {
			c.run("sa", "Write", D+"/x.txt", "", D)
			if c.RC != 0 || field(c.leasefile(R, "sub/deep/x.txt"), 2) != strconv.Itoa(A) {
				t.Errorf("%d번째: A의 자기 파일 rc=%d(want 0) err=[%s]", i, c.RC, c.ERR)
			}
			c.run("sa", "Bash", "echo y > ../../b.txt", "", D)
			if c.RC != 2 || !strings.Contains(c.ERR, "agent-b") || field(c.leasefile(R, "b.txt"), 2) != strconv.Itoa(B) {
				t.Errorf("%d번째: B의 파일 rc=%d(want 2, agent-b) err=[%s]", i, c.RC, c.ERR)
			}
		}
	})
}
