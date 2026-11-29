//go:build !windows

package main

// ht-reland-quiet 나: 반송 막힘 사건에 열쇠 hc-merger-fail:<큐 이름> — 자동 다시 맞춤이 받으면 그 열쇠 + :up으로 적어 한 문이 풀림으로
// 읽는다(docs/hc-lane/watch.md 「종류별 풀림」). 바퀴를 두 번 돌아도 사건은 한 번

import (
	"strings"
	"testing"
)

func TestFailEventKey(t *testing.T) {
	r, q := resolveFx(t, "cant", "pass")
	r.rounds(3)
	r.rejected(t, q, "병합 쪽 풀이 못 함")
	key := "|--key|hc-merger-fail:" + strings.TrimPrefix(q, "refs/merge-queue/") + "|"
	if n := strings.Count(r.evs(), key); n != 1 {
		t.Fatalf("반송 막힘에 열쇠 %q 한 번(%d):\n%s", key, n, r.evs())
	}
}
