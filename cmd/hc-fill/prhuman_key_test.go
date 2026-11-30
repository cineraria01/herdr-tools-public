//go:build !windows

package main

// 사람 리뷰 사건 키(2026-12-01 재감사 M2): 키 「ph:<저장소>#<번호>:…」의 #을 hc-lane report --key가 종료 2로 거절해 주인 지휘에 한 번도 안
// 갔고 바퀴마다 다시 불렀다. 가짜 hc-lane을 실제처럼 키 글자(A-Za-z0-9_.:/-)를 검사하게 해서 본다

import (
	"os"
	"strings"
	"testing"
)

// phStrictLane: 실제 hc-lane report처럼 --key 글자 밖이면 종료 2(cmd/hc-lane/report.go)
const phStrictLane = `#!/bin/sh
echo "hc-lane $*" >>"$HC_T_LOG"
while [ $# -gt 0 ]; do
  if [ "$1" = --key ]; then
    case "$2" in *[!A-Za-z0-9_.:/-]*) echo "REJECT $2" >>"$HC_T_LOG"; echo "hc-lane report: --key 글자(A-Za-z0-9_.:/-): $2" >&2; exit 2 ;; esac
  fi
  shift
done
`

func phLaneLines(k *prT) string {
	var o []string
	for _, l := range strings.Split(k.logged(), "\n") {
		if strings.HasPrefix(l, "hc-lane ") || strings.HasPrefix(l, "REJECT ") {
			o = append(o, l)
		}
	}
	return strings.Join(o, "\n")
}

func phStrict(t *testing.T, k *prT) {
	t.Helper()
	wr(t, k.dir+"/hc-lane", phStrictLane)
	if err := os.Chmod(k.dir+"/hc-lane", 0o755); err != nil {
		t.Fatal(err)
	}
}

// 키 규칙: 넘기는 한 곳(hcLaneReportRepo의 keyTail)이 글자 밖을 _로 — 안의 글자는 그대로
func TestReportKeyChars(t *testing.T) {
	ok := "abcXYZ019_.:/-"
	if keyTail(ok) != ok {
		t.Fatalf("허용 글자를 바꿨다: %q", keyTail(ok))
	}
	for _, k := range []string{"hf:ph:github.com/o/r#1127:2026-11-25T17:02:56Z", "a b\tc#d@e,f가나", "hf:x\n"} {
		g := keyTail(k)
		for _, r := range g {
			if !strings.ContainsRune(ok, r) && !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				t.Fatalf("%q → %q: 규칙 밖 글자 %q", k, g, r)
			}
		}
	}
}

// ① 사람 리뷰 넘김이 있는 바퀴 → hc-lane report 종료 0·사건 한 줄(키에 # 없음), 다음 바퀴 헛호출 0
func TestPRHumanEventKey(t *testing.T) {
	k := phSetup(t)
	phStrict(t, k)
	k.notes(phN{kind: "changes", author: "me-1", body: "이름을 바꿔", at: "2030-01-01T00:00:00Z"})
	out := captured(t, prTick)
	if k.n("REJECT") != 0 || k.n("hc-lane report 중간 - 사람 리뷰 PR #7 → here/w1에 넘김") != 1 || k.n("--key hf:ph:github.com/example-org/proj_7:") != 1 {
		t.Fatalf("1바퀴:\n%s\nout=%s", k.logged(), out)
	}
	n := k.n("hc-lane report")
	captured(t, prTick)
	t.Logf("두 바퀴 hc-lane 호출 %d번(1바퀴 %d):\n%s", k.n("hc-lane report"), n, phLaneLines(k))
	if k.n("hc-lane report") != n {
		t.Fatalf("2바퀴 헛호출 %d:\n%s", k.n("hc-lane report")-n, k.logged())
	}
}

// ② 고친 판 첫 바퀴: 밀린 옛 사건(넘김·착지 뒤·풀린 막음)은 「보냄」으로만, 아직 살아 있는 막음만 한 번
func TestPRHumanEventBacklog(t *testing.T) {
	k := phSetup(t)
	phStrict(t, k)
	P := "github.com/example-org/proj#7"
	rows := [][]string{
		{"on", "app", "2000-01-01T00:00:00Z"},
		{"hand", P, "c1", "w1", "send:here/w1", "2026-11-25T00:00:00Z", "1"},
		{"hold", P, "1764000000-w1", "w1", "2026-11-25T00:01:00Z", "fix"},
		{"done", P, prSHA2, "2026-11-25T01:00:00Z", "-"},
		{"hand", P, "c2", "w1", "after", "2026-11-25T02:00:00Z", "0"},
		{"hand", P, "c3", "w1", "send:here/w1", "2026-11-26T00:00:00Z", "1"},
		{"hold", P, "1764000200-w1", "w1", "2026-11-26T00:01:00Z", "fix"},
	}
	var b, s strings.Builder
	for _, r := range rows {
		b.WriteString(strings.Join(r, "\t") + "\n")
	}
	wr(t, DATA+"/pr-human.tsv", b.String())
	// 옛 판이 PR 댓글은 달았다(댓글 표식) — 사건 표식(evph:)만 없다
	for _, c := range []string{P + ":2026-11-25T00:00:00Z", P + ":hold:1764000000-w1", P + ":done:2026-11-25T01:00:00Z", P + ":2026-11-25T02:00:00Z", P + ":2026-11-26T00:00:00Z", P + ":hold:1764000200-w1"} {
		s.WriteString("ph:" + c + "\tsent\n")
	}
	wr(t, DATA+"/pr-sent.tsv", s.String())
	out := captured(t, prTick)
	if k.n("REJECT") != 0 || k.n("hc-lane report") != 1 || k.n("w1 제출을 병합 줄에서 뺌(refs/merge-failed/1764000200-w1)") != 1 || !strings.Contains(out, "밀린 옛 사건 4건") {
		t.Fatalf("첫 바퀴 — 살아 있는 막음 하나만:\n%s\nout=%s", k.logged(), out)
	}
	t.Logf("첫 바퀴 출력: %s\nhc-lane:\n%s", strings.TrimSpace(out), phLaneLines(k))
	captured(t, prTick)
	if k.n("hc-lane report") != 1 {
		t.Fatalf("둘째 바퀴 헛호출:\n%s", k.logged())
	}
	// 그 뒤 새 넘김은 평소대로 간다(첫 바퀴 정리는 한 번뿐)
	k.notes(phN{kind: "comment", author: "me-1", body: "참고", at: "2030-01-01T00:00:00Z"})
	captured(t, prTick)
	if k.n("hc-lane report") != 2 || k.n("REJECT") != 0 {
		t.Fatalf("정리 뒤 새 사건:\n%s", k.logged())
	}
}
