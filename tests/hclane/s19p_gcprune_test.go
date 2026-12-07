package hclane_test

// 19p. hc-lane gc: OS가 지운 임시 작업 폴더(.git 파일이 사라지고 폴더 찌꺼기만 남음)의 관리 항목은 git worktree prune으로 걷는다 —
// 옛 판은 worktree list가 그 항목을 계속 보여 `git -C <폴더> rev-parse`가 실패하고 gc가 종료 1을 영영 되풀이했다.

import "strings"

func init() { reg(71, "s19p", s19prune) }

func s19prune(k *K) {
	k.mk("t19p")
	k.git(k.R, "pull", "-q", "--ff-only")
	s19gw(k, "g-gone")
	s19gcm(k, "g-gone")
	k.git(k.R+".wt/g-gone", "push", "-q", "origin", "HEAD:main") // 들어감
	k.git(k.R, "fetch", "-q", "origin")
	k.sh(k.T, `rm -f "$1/.git"`, k.R+".wt/g-gone") // OS 정리: .git 파일이 사라지고 폴더만 남음
	before := s19gstate(k)
	k.run("gc", "--repo", k.R, "--dry-run", "--min-age", "0")
	k.check("gc --dry-run: 사라진 작업 폴더로 오류 내지 않고 아무것도 안 바꿈", k.rc == 0 && s19gstate(k) == before && !strings.Contains(k.out, "git 관리 폴더"))
	k.run("gc", "--repo", k.R, "--min-age", "0")
	k.check("gc: 사라진 작업 폴더의 관리 항목을 걷고 종료 0", k.rc == 0 && !s19gwt(k, "g-gone") && !strings.Contains(k.out, "git 관리 폴더"))
	k.check("gc: 걷힌 작업 폴더의 들어간 가지는 가지로 판정해 지움", !s19gbr(k, "g-gone"))
	k.run("gc", "--repo", k.R, "--min-age", "0")
	k.check("gc: 두 번째 실행도 종료 0", k.rc == 0)
}
