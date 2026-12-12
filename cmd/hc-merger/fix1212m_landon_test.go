package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// P6: 같은 기계의 죽음을 두 번 적어도(차례를 못 지워 착지 중 바퀴가 같은 실행의 끊김을 다시 읽음) 죽은 기계 기록은 한 번 —
// busy_max는 뺀 기계 수로 센다(docs/hc-lane/merger.md 「뺀 기계가 merger_busy_max를 넘으면」)
func TestFix1212mLandDeadNoDup(t *testing.T) {
	m := &M{mj: t.TempDir(), b: []entry{{s: strings.Repeat("a", 40)}}}
	m.landDeadAdd("w1")
	m.landDeadAdd("w1")
	m.landDeadAdd("w2")
	if d := m.landDead(); len(d) != 2 || d[0] != "w1" || d[1] != "w2" {
		t.Fatalf("죽은 기계는 한 번씩: %q", d)
	}
}

// P7: 꼴 밖 차례 커밋(옛 꼴·깨짐 — 띄운 시각을 못 읽음)도 그 커밋 시각부터 착지 상한(landWait)을 넘기면 치우고 착지한다(옛 판은 상한 없이 기다림).
// 상한 안이면 지금처럼 기다린다(TestLandFenceClaimUnreadable 「깨짐」)
func TestFixMClaimUnreadableExpires(t *testing.T) {
	s, _ := landFx(t)
	s.sub(1000000001, "a", false)
	et := s.git(s.seed, "hash-object", "-t", "tree", "-w", "/dev/null")
	old := time.Now().Unix() - landWait() - 60
	c := exec.Command("git", "-C", s.seed, "commit-tree", et, "-m", "hc-merger-land 옛꼴")
	c.Env = append(os.Environ(), fmt.Sprintf("GIT_COMMITTER_DATE=%d +0000", old), fmt.Sprintf("GIT_AUTHOR_DATE=%d +0000", old))
	b, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	cm := strings.TrimSpace(string(b))
	s.git(s.seed, "push", "-q", "origin", cm+":"+landClaims+"main")
	s.round(1)
	s.round(1)
	if !s.onMain("a.txt") {
		t.Fatalf("상한을 넘긴 꼴 밖 차례는 치우고 착지해야: 차례 %v", s.refs(landClaims))
	}
}
