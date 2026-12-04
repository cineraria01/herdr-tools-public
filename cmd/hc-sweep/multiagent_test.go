package main

import "testing"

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
