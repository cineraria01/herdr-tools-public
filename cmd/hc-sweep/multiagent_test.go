package main

import (
	"testing"
	"time"

	"herdr-tools/internal/rest"
)

func TestJudgeMultiAgentApps(t *testing.T) {
	now, h := 1_000_000_000_000.0, 60*minute
	keep := map[string]bool{}
	tail := ""
	ok := facts{worktree: no, unlanded: no, tail: &tail}
	for _, app := range []string{"codex", "antigravity", "grok", "cursor"} {
		doneTerm := map[string]any{
			"address": "t1", "name": "w-" + app, "state": "live", "parent": "t0",
			"status":     map[string]any{"app": app, "state": "done"},
			"created_ms": now - 3*h, "status_ms": now - h, "turn": 2.0, "labels": map[string]any{},
		}
		if r, _ := judge(doneTerm, ok, now, keep); r != "R2" {
			t.Errorf("%s done → R2 기대, 실제 %q", app, r)
		}
		workTerm := map[string]any{
			"address": "t2", "name": "w-" + app, "state": "live", "parent": "t0",
			"status":     map[string]any{"app": app, "state": "working"},
			"created_ms": now - 3*h, "status_ms": now - h, "turn": 2.0, "labels": map[string]any{},
		}
		if r, _ := judge(workTerm, ok, now, keep); r != "" {
			t.Errorf("%s working → 보호 기대, 실제 %q", app, r)
		}
	}
}

// 닫기 판정(settle = judge + 쉼): Claude가 아닌 CLI는 세션 자료가 없어 지금 규칙(R2)대로 닫지만, agy(antigravity)는 쉼 판정 어댑터
// (internal/rest agy.go)가 대화 요약 DB로 본다 — DB가 없으면 곧 풀리는 모름이라 R2로 닫지 않는다(옛 판은 무조건 쉼으로 닫았다)
func TestSettleMultiAgentApps(t *testing.T) {
	restDirs(t)
	oD := rest.AgyDir
	rest.AgyDir = t.TempDir() + "/agy"
	t.Cleanup(func() { rest.AgyDir = oD })
	now := float64(time.Now().UnixMilli())
	tail := ""
	ok := facts{worktree: no, unlanded: no, tail: &tail}
	for app, want := range map[string]string{"codex": "R2", "grok": "R2", "cursor": "R2", "antigravity": ""} {
		term := map[string]any{
			"address": "t1", "name": "w-" + app, "state": "live", "parent": "t0", "pid": 7.0,
			"status":     map[string]any{"app": app, "state": "done"},
			"created_ms": now - 3*60*minute, "status_ms": now - 60*minute, "turn": 2.0, "labels": map[string]any{},
		}
		why, kept, q := settle(term, ok, now, map[string]bool{}, fakeRun(0, "", "", nil))
		if why != want {
			t.Errorf("%s: settle %q(남김 %q %+v), 바람 %q", app, why, kept, q, want)
		}
		if app == "antigravity" && (q.State != restUnknown || !q.Passing()) {
			t.Errorf("agy DB 없음 = 곧 풀리는 모름: %+v", q)
		}
	}
}
