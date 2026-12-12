package rest

import (
	"testing"
	"time"
)

// 맥 실측 보완(2026-12-12 ht-audit-fix-1212 R-b — 지휘 맥 기록 40개 가운데 15개가 이 두 꼴을 몰라 수정 시각으로 떨어졌다): 마지막 timestamp 줄
// 뒤에 timestamp 없는 session-owner·derived-from 줄만 붙으면 마지막 활동은 그 timestamp 줄. 이름이 비슷한 다른 꼴은 여전히 모름(수정 시각 쪽)
func TestFixSwMacMetaTypes(t *testing.T) {
	at := time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC)
	turn := `{"type":"system","subtype":"turn_duration","timestamp":"` + at.Format(time.RFC3339Nano) + `"}` + "\n"
	owner := `{"type":"session-owner","sessionId":"s7"}` + "\n"
	derived := `{"type":"derived-from","sessionId":"s7"}` + "\n"
	mode := `{"type":"mode","mode":"x","sessionId":"s7"}` + "\n"
	want := float64(at.UnixNano()) / 1e6
	for name, tail := range map[string]string{
		"session-owner": owner,
		"derived-from":  derived,
		"섞임":            owner + mode + derived + owner,
	} {
		if got, ok := TailActive([]byte(turn+tail), false); !ok || got != want {
			t.Errorf("%s: (%v, %v), 바람 (%v, true)", name, got, ok, want)
		}
	}
	for _, other := range []string{"session-owners", "derived", "session_owner", "derived-from-x", "Session-Owner"} {
		if _, ok := TailActive([]byte(turn+`{"type":"`+other+`","sessionId":"s7"}`+"\n"), false); ok {
			t.Errorf("모르는 꼴 %q를 메타로 건너뜀", other)
		}
	}
}
