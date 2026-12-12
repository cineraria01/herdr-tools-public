package tests

// ht-audit-fix-1212 Ha H2: cotenant-guard의 쓰기 명령 알아보기가 git·sed·cp·mv·rm·tee·unlink·리다이렉트뿐이라 perl -pi·truncate·
// dd of=·ln -sf·rsync·find -delete·patch·git apply·am·cherry-pick·revert·xargs rm·rm $(…)가 같은 작업 트리의 남의 미커밋 파일을
// 덮거나 지워도 통과했다. 원리상 못 보는 것(python3 -c 등)은 docs/herdr-hooks/hooks.md에 한계로 적었다.

import "testing"

func TestFix1212haMoreWriters(t *testing.T) {
	block := []string{
		"perl -pi -e 's/a/b/' a.txt",
		"perl -i.bak -pe 's/a/b/' a.txt",
		"truncate -s 0 a.txt",
		"shred -u a.txt",
		"dd if=/dev/null of=a.txt",
		"ln -sf b.txt a.txt",
		"rsync -a --delete ../elsewhere/ ./",
		"find . -name '*.txt' -delete",
		"find -name a.txt -delete",
		`find . -name a.txt -exec rm {} \;`,
		"find . -type f -execdir /bin/rm -f {} +",
		"patch a.txt < x.diff",
		"patch -p1 < x.diff",
		"git apply x.diff",
		"git apply --stat --apply x.diff",
		"git am x.patch",
		"git cherry-pick abc123",
		"git revert --no-edit HEAD",
		"git ls-files -m | xargs rm",
		"rm -f $(git ls-files -m)",
		"bash -c 'truncate -s0 a.txt'",
	}
	for _, cmd := range block {
		t.Run("막음 "+cmd, func(t *testing.T) {
			c, R, A := fix1212haRepo(t)
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 2 {
				t.Errorf("rc=%d(want 2 — A(pid %d)의 미커밋 a.txt를 덮거나 지운다) err=[%s]", c.RC, A, c.ERR)
			}
		})
	}
	pass := []string{
		"perl -ne 'print' a.txt",
		"find . -name '*.txt' -exec grep -n x {} +",
		"find sub -name '*.txt' -delete",
		"git apply --check x.diff",
		"git cherry-pick --abort",
		"ln -s b.txt z.txt",
		"rsync -a ./ backup-host:/srv/r/",
		"dd if=a.txt of=/dev/null",
		"patch --dry-run -p1 < x.diff",
		"truncate -s 0 b.txt",
	}
	for _, cmd := range pass {
		t.Run("통과 "+cmd, func(t *testing.T) {
			c, R, _ := fix1212haRepo(t)
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 0 {
				t.Errorf("rc=%d(want 0 — 남의 미커밋 파일을 건드리지 않는다) err=[%s]", c.RC, c.ERR)
			}
		})
	}
}
