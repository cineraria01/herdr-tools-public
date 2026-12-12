package tests

import "testing"

// TestFixLow4RsyncStderr: 감사 atpxmah 낮음 3 — rsyncVals에 --stderr(3.2.8 --help 「--stderr=e|a|c」)가 빠져, 피연산자 뒤에 띄어 쓴
// 값(e)을 받는 쪽으로 읽고 실제 받는 쪽(./)을 놓쳤다. rsync 3.2.8 실측: `rsync -a src/ dst --stderr e`는 dst에 쓰고 e는 만들지 않는다
func TestFixLow4RsyncStderr(t *testing.T) {
	for _, cmd := range []string{
		"rsync -a --delete ../elsewhere/ ./ --stderr e",
		"rsync -a --delete ../elsewhere/ ./ --stderr=e",
		"rsync --stderr a -a --delete ../elsewhere/ ./",
	} {
		t.Run("막음 "+cmd, func(t *testing.T) {
			c, R, A := fix1212haRepo(t)
			c.run("sb", "Bash", cmd, "", R)
			if c.RC != 2 {
				t.Errorf("rc=%d(want 2 — A(pid %d)의 미커밋 a.txt를 덮는다) err=[%s]", c.RC, A, c.ERR)
			}
		})
	}
	t.Run("통과 rsync -n ... --stderr e", func(t *testing.T) {
		c, R, _ := fix1212haRepo(t)
		c.run("sb", "Bash", "rsync -n -a --delete ../elsewhere/ ./ --stderr e", "", R)
		if c.RC != 0 {
			t.Errorf("rc=%d(want 0 — -n은 쓰지 않는다) err=[%s]", c.RC, c.ERR)
		}
	})
}
