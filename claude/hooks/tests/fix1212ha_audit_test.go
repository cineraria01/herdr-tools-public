package tests

// ht-audit-fix-1212 Ha 감사 1차 보완(감사 atpxhk7): perl -M·-I를 -i로 오판(읽기만 해도 막고 임대를 잡음 — 중간),
// git checkout ':!x'(-- 없음) 트리 전체 되돌리기를 DISCARD로, rsync 뒤쪽 옵션, 쓰지 않는 꼴(patch -o·-C·--check,
// git am --show-current-patch, rsync -n·--dry-run)을 쓰기로 오판.

import (
	"os"
	"testing"
)

// TestFixHaAuditSecond: 감사 2차(atpxkcs) — perl -d 묶음, rsync --read-batch 피연산자 하나·피연산자 뒤 값 옵션,
// git checkout <tree-ish> ':!x'
func TestFixHaAuditSecond(t *testing.T) {
	for _, cmd := range []string{
		"perl -dpi -e 's/a/b/' a.txt",
		"perl -dtpi -e 's/a/b/' a.txt",
		"rsync --read-batch=batch.bin ./",
		"rsync --read-batch batch.bin ./",
		"rsync -a --delete ../elsewhere/ ./ --max-alloc 1G",
		"rsync -a --delete ../elsewhere/ ./ --copy-as nobody",
	} {
		t.Run("막음 "+cmd, func(t *testing.T) {
			c, R, A := fix1212haRepo(t)
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 2 {
				t.Errorf("rc=%d(want 2 — A(pid %d)의 미커밋 a.txt를 덮는다) err=[%s]", c.RC, A, c.ERR)
			}
		})
	}
	for _, cmd := range []string{
		"perl -0x1Fpi -e 's/a/b/' a.txt",
		"perl -x -pi -e 's/a/b/' a.txt",
		"perl -Dpi -e 's/a/b/' a.txt",
		"rsync -a --only-write-batch=batch.bin --delete ../elsewhere/ ./",
	} {
		t.Run("통과 "+cmd, func(t *testing.T) {
			c, R, _ := fix1212haRepo(t)
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 0 {
				t.Errorf("rc=%d(want 0 — 쓰지 않는다) err=[%s]", c.RC, c.ERR)
			}
		})
	}
	for _, cmd := range []string{"git checkout HEAD ':!b.txt'", "git checkout main ':(exclude)b.txt'"} {
		t.Run("막음 "+cmd+"(임대 없는 동거)", func(t *testing.T) {
			c := newCG(t)
			R := c.T + "/r"
			c.R = R
			c.mkrepo(R)
			A, B := c.agent(), c.agent()
			c.reg(A, "sa", R, "agent-a")
			c.reg(B, "sb", R, "agent-b")
			c.appendf(R+"/sub/c.txt", "임대 없는 변경\n")
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 2 {
				t.Errorf("rc=%d(want 2 — tree-ish 뒤 빼기만은 트리 전체 되돌리기) err=[%s]", c.RC, c.ERR)
			}
		})
	}
}

func TestFixHaAuditFollowups(t *testing.T) {
	block := []string{
		"perl -lpi -e 's/a/b/' a.txt",
		"perl -ni -e 'print' a.txt",
		"perl -Mstrict -pi -e 's/a/b/' a.txt",
		"perl -I lib -pi -e 's/a/b/' a.txt",
		"perl -pie 's/a/b/' a.txt",
		"rsync -a ../elsewhere/ ./ --delete",
		"rsync -a -e ssh host:/x/ ./ --delete",
		"patch -o a.txt b.txt x.diff",
	}
	for _, cmd := range block {
		t.Run("막음 "+cmd, func(t *testing.T) {
			c, R, A := fix1212haRepo(t)
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 2 {
				t.Errorf("rc=%d(want 2 — A(pid %d)의 미커밋 a.txt를 덮는다) err=[%s]", c.RC, A, c.ERR)
			}
		})
	}
	// 읽기만 하거나 다른 파일을 쓰는 꼴 — 남의 미커밋 a.txt가 있어도 통과, 읽은 b.txt에 임대를 잡지 않는다
	pass := []string{
		"perl -Mstrict -ne 'print' a.txt",
		"perl -Ilib -ne 'print' a.txt",
		"perl -I lib -ne 'print' a.txt",
		"perl -MList::Util=sum -lane 'print' a.txt",
		"perl -MFile::Find -e 'print 1' a.txt",
		"patch -o out.txt a.txt x.diff",
		"patch -C -p1 < x.diff",
		"patch --check -p1 < x.diff",
		"git am --show-current-patch",
		"rsync -n -a --delete ../elsewhere/ ./",
		"rsync -a --dry-run ../elsewhere/ ./",
		"rsync -avn --delete ../elsewhere/ ./",
	}
	for _, cmd := range pass {
		t.Run("통과 "+cmd, func(t *testing.T) {
			c, R, _ := fix1212haRepo(t)
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 0 {
				t.Errorf("rc=%d(want 0 — 읽기만·다른 파일) err=[%s]", c.RC, c.ERR)
			}
		})
	}
	for _, cmd := range []string{"perl -Mstrict -ne 'print' b.txt", "perl -Ilib -ne 'print' b.txt", "patch -o out.txt b.txt x.diff"} {
		t.Run("임대 없음 "+cmd, func(t *testing.T) {
			c, R, _ := fix1212haRepo(t)
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 0 || exists(c.leasefile(R, "b.txt")) {
				t.Errorf("rc=%d, 읽기만 한 b.txt 임대 %v(want 없음) err=[%s]", c.RC, exists(c.leasefile(R, "b.txt")), c.ERR)
			}
		})
	}
	// git checkout ':!x'(-- 없음)은 git checkout .처럼 트리 전체 되돌리기(실측 git 2.43 — 임대 없는 sub/c.txt 변경도 지움):
	// 동거면 임대 걸린 남의 파일이 없어도 막는다(-- 꼴·git checkout .과 같은 DISCARD)
	t.Run("막음 checkout 빼기만(임대 없는 동거)", func(t *testing.T) {
		c := newCG(t)
		R := c.T + "/r"
		c.R = R
		c.mkrepo(R)
		A, B := c.agent(), c.agent()
		c.reg(A, "sa", R, "agent-a")
		c.reg(B, "sb", R, "agent-b")
		c.appendf(R+"/sub/c.txt", "임대 없는 변경\n")
		c.run("sb", "Bash", "git checkout ':!b.txt'", "", R)
		if c.RC != 2 {
			t.Errorf("rc=%d(want 2) err=[%s]", c.RC, c.ERR)
		}
		if _, err := os.Stat(R + "/sub/c.txt"); err != nil {
			t.Fatal(err)
		}
	})
}
