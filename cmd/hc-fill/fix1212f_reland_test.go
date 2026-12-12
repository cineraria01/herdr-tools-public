//go:build !windows

package main

import (
	"fmt"
	"os"
	"testing"
)

// relandHostFx: 반송 n(1700000000-w1)의 제출 기록 host=<host> term=t3, 원래 실행 기록은 연결된 기계 m에서 꺼짐. 설정 기계는 m·h
func relandHostFx(t *testing.T, host string) string {
	t.Helper()
	setData(t)
	ol, ocf, oc, ot, oo := LOCAL, confLines, CONN, TERMS, OREC
	t.Cleanup(func() { LOCAL, confLines, CONN, TERMS, OREC = ol, ocf, oc, ot, oo })
	d := t.TempDir()
	origin, repo := d+"/origin.git", d+"/repo"
	fabGit(t, d, "init", "-q", "--bare", "-b", "main", origin)
	fabGit(t, d, "clone", "-q", origin, repo)
	fabGit(t, repo, "commit", "-q", "--allow-empty", "-m", "바탕")
	tree := fabGit(t, repo, "rev-parse", "HEAD^{tree}")
	meta := fabGit(t, repo, "commit-tree", tree, "-m", "merge-queue lane=w1 orig=x host="+host+" term=t3")
	n := "1700000000-w1"
	fabGit(t, repo, "push", "-q", "origin", meta+":refs/merge-failed-meta/"+n)
	LOCAL, confLines = "m", []string{"local m", "machine m 3 - -", "machine h 3 - -", "repo app m " + repo}
	TERMS = []Term{{M: "m", Addr: "m/x9", Name: "other"}}
	OREC = []Row{{"w1", "-", "m", "m/w1"}} // 원래 실행 — 연결된 기계에서 이미 꺼짐
	return n
}

// ht-audit-fix-1212 작업 중 발견: 반송된 제출을 낸 터미널(제출 기록 host=·term=)의 기계가 이 바퀴에 연결 안 됨이면 터미널 표(TERMS — 연결된
// 기계만)에 없어 후보에서 빠지고 「모름」도 서지 않았다 — 실행 기록의 원래 실행이 꺼졌으면 「닫힘」이 돼 살아 있을 수 있는 고침 레인 옆에 같은
// 이름을 또 띄웠다. 낸 터미널의 기계를 모르면 모름(다음 바퀴)
func TestFixFRelandHostDown(t *testing.T) {
	n := relandHostFx(t, "h")
	CONN = []string{"m"} // 낸 터미널의 기계 h는 연결 안 됨
	if a, st := relandLive("w1", "app", n); st != "모름" {
		t.Fatalf("낸 터미널 기계가 연결 안 됨인데 %q %q — 바람 모름", a, st)
	}
	CONN = []string{"m", "h"} // 연결됐는데 그 터미널이 없다 — 닫힘 그대로
	if _, st := relandLive("w1", "app", n); st != "닫힘" {
		t.Fatalf("연결된 기계에 낸 터미널이 없으면 닫힘이어야: %q", st)
	}
	TERMS = append(TERMS, Term{M: "h", Addr: "h/t3", Name: "w1-fix"})
	if a, st := relandLive("w1", "app", n); st != "살아 있음" || a != "h/t3" {
		t.Fatalf("낸 터미널이 살아 있음: %q %q", a, st)
	}
}

// 감사 atpxhk7 중간: host=는 HC_LANE_MACHINE이 없으면 hostname -s(hc-lane submit.go)라 hc 기계 이름이 아닐 수 있다 — 그 이름을 「연결 안 됨」으로
// 읽어 모든 기계가 연결돼 있어도 반송을 영영 모름(다시 맞춤 영구 보류)에 두었다. 설정에 있는 기계(옛 이름은 machine-alias로 풀어)인데 연결
// 안 됨일 때만 모름, 모르는 이름은 옛처럼 실행 기록·이름 매칭으로
func TestFixFRelandHostNotMachine(t *testing.T) {
	n := relandHostFx(t, "Some-Host")
	CONN = []string{"m", "h"}
	if a, st := relandLive("w1", "app", n); st != "닫힘" {
		t.Fatalf("host=가 hc 기계 이름이 아님(모든 기계 연결) — %q %q, 바람 닫힘", a, st)
	}
	// 기계 이름을 바꾼 옛 기록: 옛 이름 old → 새 이름 h(machine-alias). h가 연결 안 됨이면 모름, 연결돼 h/t3이 살아 있으면 그 주소
	n = relandHostFx(t, "old")
	if err := os.WriteFile(rnAliasFile(), []byte(fmt.Sprintf("old\th\t%d\n", nowUnix())), 0o644); err != nil {
		t.Fatal(err)
	}
	CONN = []string{"m"}
	if a, st := relandLive("w1", "app", n); st != "모름" {
		t.Fatalf("옛 이름의 새 기계가 연결 안 됨인데 %q %q — 바람 모름", a, st)
	}
	CONN = []string{"m", "h"}
	TERMS = append(TERMS, Term{M: "h", Addr: "h/t3", Name: "w1-fix"})
	if a, st := relandLive("w1", "app", n); st != "살아 있음" || a != "h/t3" {
		t.Fatalf("옛 이름 기록의 낸 터미널(새 이름 h/t3)이 살아 있음: %q %q", a, st)
	}
}
