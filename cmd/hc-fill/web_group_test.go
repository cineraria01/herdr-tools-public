package main

import (
	"strings"
	"testing"
)

// ht-group-lead-hardening B-3: 레인 줄의 그룹 안쪽 배지(서브 n · 동료 n — 있을 때만)와 펼침 상세 「하위 작업」·「동료」, 배지 모양(board.css)
func TestWebGroupBadge(t *testing.T) {
	for _, want := range []string{
		`function groupBadges(l)`, `+ groupBadges(l);`, `l.sub_summary ? `, `ps.length ? `, `class="gb"`, `>동료 ${ps.length}<`, `서브${n ? " " + n[1] : ""}`,
		`["하위 작업", l.sub_summary]`, `["동료", peersTx(l)]`, `.gb {`,
	} {
		if !strings.Contains(webPage, want) {
			t.Errorf("그룹 배지 요소 %q 없음", want)
		}
	}
}
