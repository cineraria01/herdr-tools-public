//go:build !windows

package main

// 쌓아 띄운 줄의 선행이 --then으로 이어 붙인 이름일 때(2026-12-01 재감사 M1): 감사 통과 넘기기(auditTick)는 바퀴에서 syncOwners보다
// 앞이라, 이어 붙인 이름 표(THENMAP)를 syncOwners에서만 채우면 그 바퀴엔 늘 비어 「선행 a2가 아직 안 들어갔다」로 보류됐다

import (
	"os"
	"strings"
	"testing"

	"herdr-tools/internal/tri"
)

func TestStandsThenName(t *testing.T) {
	sc := skSetup(t, true)
	a := sc.commit(sc.base, "A: 앞 일", 1, "a")
	sc.submit("merge-queue", "A", a, sc.base, " verdict=aud1 patch="+sc.patch(sc.base, a), sc.st)
	sc.row("A", "-", "up", "-")
	sc.row("B", "a2", "up", "stacked")
	brief := t.TempDir() + "/a.md"
	wr(t, brief, "# A\n본문\n\n## 이어서: a2 (--then)\n다음 단계\n")
	sc.q[0] = sc.q[0].Set(qBrief, brief)
	if err := os.WriteFile(Q, []byte(rowsText(sc.q)), 0o644); err != nil {
		t.Fatal(err)
	}
	auLn, auPa, auPrun, auSha = "B", "here/B", "B@1", strings.Repeat("cd", 20)
	EV = []string{auTEv("2026-11-28T01:00:00Z", "here/B", "B", "완료", "cdcdcdcd", "글", "B@1")}
	THENMAP = nil // 새 바퀴(새 프로세스) — 바퀴 앞 단계가 채운다
	chainFill(qRows())
	s, why, hw := auStands()
	t.Logf("감사 넘기기, 바퀴 순서대로(THENMAP을 감사 앞에서 채움): %v %q hw=%q THENMAP=%v", s, why, hw, THENMAP)
	if s != tri.Yes {
		t.Fatalf("--then 이름 선행의 쌓인 줄이 보류됐다: %v %q hw=%q", s, why, hw)
	}
}

// 바퀴 순서: 기다림 사슬(chainFill)은 감사 단계(auditTick)보다 앞에서 채운다
func TestRoundChainBeforeAudit(t *testing.T) {
	b, err := os.ReadFile("run.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	body := s[strings.Index(s, "func runRound()"):]
	body = body[:strings.Index(body, "\n}\n")]
	c, a := strings.Index(body, "chainFill("), strings.Index(body, "auditTick()")
	if c < 0 || a < 0 || c > a {
		t.Fatalf("runRound에서 chainFill(%d)이 auditTick(%d)보다 앞이어야 한다", c, a)
	}
}
