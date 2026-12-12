package main

import (
	"strings"
	"testing"
)

// F3: audit_agent가 기본 「-」(프로필 없음, 기존 launch 틀)면 고를 다음 프로필이 없다 — 닫고 wait로 되돌리면 같은 틀이 같은 429로
// 다시 떠 바퀴마다 닫기·띄우기만 되풀이한다. 판정 없음으로 세지 않고 폴백 없음으로 지휘에 넘긴다
func TestFixFAuditPoolNoProfs(t *testing.T) {
	k := poolAuditSetup(t, poolExhaustedText, "ok 쓸 계정 1 (teamagy 0·teamgrok 1)")
	kept := confLines[:0:0]
	for _, l := range confLines {
		if !strings.HasPrefix(l, "audit_agent ") {
			kept = append(kept, l)
		}
	}
	confLines = kept
	out := captureOut(t, func() { k.round() })
	ar := arow("a1")
	if ar.F(atState) != "coord" {
		t.Fatalf("상태 %s, 바람 coord(폴백 없음 지휘 넘김)\n%s\n%s", ar.F(atState), out, k.read("hc.log"))
	}
	if ar.F(atRound) != "1" || ar.F(atNoVerdict) != "0" || ar.F(atFixes) != "0" {
		t.Fatalf("차수 수를 늘렸다: %v", ar)
	}
	if !strings.Contains(ar.F(atNote), "감사 에이전트 풀 소진") || !strings.Contains(ar.F(atNote), "폴백") {
		t.Fatalf("비고 %q", ar.F(atNote))
	}
	if q := qrow("audit-a1"); q != nil && q.F(qState) == "wait" {
		t.Fatalf("같은 틀로 다시 띄우려 wait로 되돌림: %v", q)
	}
}
