//go:build !windows

package main

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// ht-cross-model-bus 2절: 자동 감사 프로필 차례는 원 구현 회사와 다른 회사가 먼저, 같은 회사는 맨 뒤 폴백
func TestCrossAuditOrder(t *testing.T) {
	rdKit(t)
	oldPool, oldProbe, oldStat, oldLaunch := poolCmd, PROBE, POOLSTAT, LAUNCH
	poolCmd = func() string { return "teamagy teamcodex poolclaude" }
	t.Cleanup(func() { poolCmd, PROBE, POOLSTAT, LAUNCH = oldPool, oldProbe, oldStat, oldLaunch })
	LAUNCH = ""

	cfg := t.TempDir()
	wr(t, filepath.Join(cfg, "config"), "agent.agy teamagy run -- {brief}\nagent.codex teamcodex run -- {brief}\nagent.claude poolclaude run -- {brief}\n")
	wr(t, filepath.Join(cfg, "knobs.tsv"), "audit_agent\tagy,codex,claude\t# 감사\n")
	t.Setenv("HERDR_TOOLS_CONFIG", cfg)
	knobOnce, knobES = sync.Once{}, nil
	t.Cleanup(func() { knobOnce, knobES = sync.Once{}, nil })

	row := func(name, addr, audit string) string {
		return strings.Join([]string{name, "app", "/b.md", "-", "-", "up", "m", addr, "-", "1", "-", "t0", "normal", "-", audit, "-", "r-" + name}, "\t") + "\n"
	}
	wr(t, Q, row("l1", "m/t3", "auto")+row("audit-x1", "m/t4", "audit=l1"))
	TERMS = []Term{{M: "m", Addr: "m/t3", Agent: "antigravity", Name: "l1", Status: "idle"}}

	// 구현이 agy → codex·claude 먼저, agy는 맨 뒤
	if got := strings.Join(agentCandidates("audit-x1", "app", true), ","); got != "codex,claude,agy" {
		t.Fatalf("교차 차례 %q", got)
	}
	// 그 기계에 agy 풀만 열려 있으면 맨 뒤 폴백 agy로 정상 기동, codex가 열린 기계는 codex
	PROBE = map[string]map[string]string{
		"m1": {"pool": "ok 쓸 계정 1 (teamagy 1·teamcodex 0·poolclaude 0)"},
		"m2": {"pool": "ok 쓸 계정 2 (teamagy 1·teamcodex 1·poolclaude 0)"},
	}
	poolStatSave(1700000000)
	cs := agentCandidates("audit-x1", "app", true)
	if p, ok := agentPickOn(cs, "m1"); !ok || p != "agy" {
		t.Fatalf("타사 풀 없음 → agy 폴백이어야: %q %v", p, ok)
	}
	if p, ok := agentPickOn(cs, "m2"); !ok || p != "codex" {
		t.Fatalf("타사 풀 있음 → codex 먼저여야: %q %v", p, ok)
	}

	// 터미널이 정리됐으면 레인별 지정(agents.tsv)으로 — claude 구현이면 agy·codex 먼저
	TERMS = nil
	if err := agentPut("l1", "claude"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(agentCandidates("audit-x1", "app", true), ","); got != "agy,codex,claude" {
		t.Fatalf("지정 프로필로 판별 %q", got)
	}
	agentDel("l1")
	// 구현 종류를 모르면 차례 그대로
	if got := strings.Join(agentCandidates("audit-x1", "app", true), ","); got != "agy,codex,claude" {
		t.Fatalf("모름 → 그대로 %q", got)
	}
	// 프로필 하나만 지정했으면 그대로
	wr(t, filepath.Join(cfg, "knobs.tsv"), "audit_agent\tagy\t# 감사\n")
	knobOnce, knobES = sync.Once{}, nil
	TERMS = []Term{{M: "m", Addr: "m/t3", Agent: "antigravity", Name: "l1", Status: "idle"}}
	if got := strings.Join(agentCandidates("audit-x1", "app", true), ","); got != "agy" {
		t.Fatalf("단일 프로필 %q", got)
	}
}
