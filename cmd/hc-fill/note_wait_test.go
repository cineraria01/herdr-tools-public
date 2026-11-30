//go:build !windows

package main

import (
	"strings"
	"testing"
)

// 재감사 L-3: 막 뜨는 줄에 note(대기라 거절) → edit(그새 떠서 거절)로 두 번 헛걸음했다. 거절 글이 다음 할 일을 정확히 적는다 —
// 대기 줄의 note는 「edit --brief로 지시문을, 곧 뜨면 뜬 뒤 note」, 떠 있는 줄의 edit --brief는 「hc-fill note」
func TestNoteWaitRowSaysNext(t *testing.T) {
	k, _ := nudgeKit(t)
	ehPut(t, k.data+"/queue.tsv", "lane-w\tapp\t/b.md\tp0\t-\twait\t-\t-\t-\t1\t-\t-\tnormal\t-\t-\t-\tr1\n", 0o644)
	_, se, rc := k.run(t, "note", "lane-w", "한 줄 지시")
	if rc == 0 || !strings.Contains(se, "아직 안 떴다") || !strings.Contains(se, "hc-fill edit lane-w --brief") || !strings.Contains(se, "뜬 뒤") {
		t.Fatalf("대기 줄 note: 다음 할 일(edit --brief · 뜬 뒤 note)을 적고 거절해야 — %d %q", rc, se)
	}
	k2, nb := epKit(t, "working", "중간")
	if _, se, rc := k2.run(t, "edit", "lane-a", "--brief", nb); rc == 0 || !strings.Contains(se, "hc-fill note lane-a") {
		t.Fatalf("떠 있는 줄 edit --brief: 「hc-fill note」로 안내해야 — %d %q", rc, se)
	}
}
