package main

import (
	"strings"
	"testing"
	"time"
)

// R(2026-12-12 ht-audit-fix-1212): 판정 보고 뒤 done 11시간인 읽기 감사 터미널(작업 트리 없음) — 대화 기록에 timestamp 없는 메타 줄만 붙어
// 파일 수정 시각이 방금이어도 활동이 아니다. 옛 판은 settle이 그 수정 시각을 status_ms로 다시 judge해 R2·R3가 바퀴마다 미뤄졌다
// (「대화 기록이 n분 전에 바뀜」으로 영구 보호). 실제 대화 줄이 늦게 붙었으면 지금처럼 미룬다
func TestFix1212swSettleMetaOnly(t *testing.T) {
	sess, proj := restDirs(t)
	now := time.Now()
	nowMs := float64(now.UnixMilli())
	ps := fakeRun(0, "", "", nil)
	tail := ""
	f := facts{worktree: no, unlanded: no, tail: &tail}
	audit := map[string]any{"address": "t1", "name": "audit-x", "state": "live", "status": map[string]any{"app": "claude-code", "state": "done"},
		"labels": map[string]any{"hc-lane": "1"}, "created_ms": nowMs - 12*60*minute, "status_ms": nowMs - 11*60*minute, "turn": 3.0, "pid": 7.0}
	ts := func(ago time.Duration) string { return now.Add(-ago).UTC().Format("2006-01-02T15:04:05.000Z") }
	put(t, sess+"/7.json", `{"sessionId":"s7"}`, 0)
	body := `{"type":"assistant","message":{"stop_reason":"end_turn"},"timestamp":"` + ts(11*time.Hour) + `"}` + "\n" +
		`{"type":"system","subtype":"informational","timestamp":"` + ts(11*time.Hour) + `"}` + "\n" +
		`{"type":"last-prompt","lastPrompt":"x","sessionId":"s7"}` + "\n" + `{"type":"ai-title","aiTitle":"x","sessionId":"s7"}` + "\n" +
		`{"type":"mode","mode":"x","sessionId":"s7"}` + "\n" + `{"type":"permission-mode","permissionMode":"x","sessionId":"s7"}` + "\n" +
		`{"type":"atis-latch","atis":{},"sessionId":"s7"}` + "\n" + `{"type":"api-request-route","provider":"x","sessionId":"s7"}` + "\n"
	put(t, proj+"/-w/s7.jsonl", body, 0) // 수정 시각은 방금
	if why, kept, q := settle(audit, f, nowMs, nil, ps); why == "" || q.State != restQuiet {
		t.Fatalf("메타 줄만 붙은 기록으로 영구 보호: %q %q %+v", why, kept, q)
	}
	// 대조: 실제 대화 줄이 5분 전에 붙었으면 지금처럼 미룬다
	put(t, proj+"/-w/s7.jsonl", body+`{"type":"user","message":{"content":"다시"},"timestamp":"`+ts(5*time.Minute)+`"}`+"\n", 0)
	if why, kept, _ := settle(audit, f, nowMs, nil, ps); why != "" || !strings.Contains(kept, "대화 기록이") {
		t.Fatalf("실제 대화 줄 뒤에는 미룸: %q %q", why, kept)
	}
}
