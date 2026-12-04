//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentProfValidationAndLookup(t *testing.T) {
	if !okAgentName("alpha") || !okAgentName("tool_2") || okAgentName("Bad-Name") || okAgentName("") {
		t.Fatal("okAgentName 판정 오류")
	}
	cfgDir := t.TempDir()
	os.WriteFile(filepath.Join(cfgDir, "config"), []byte("agent.alpha example-cli --flag {brief}\n"), 0o644)
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)
	// briefCommand로 프로필 풀기 확인
	bf := filepath.Join(t.TempDir(), "b.md")
	os.WriteFile(bf, []byte("# 지시문\n"), 0o644)
	oldBrief, oldAgent, oldName := brief, agentProf, name
	t.Cleanup(func() { brief, agentProf, name = oldBrief, oldAgent, oldName })
	brief, agentProf, name = bf, "alpha", "test-lane"
	got := briefCommand(nil)
	if strings.Join(got, "|") != "example-cli|--flag|{brief}" {
		t.Fatalf("agent.alpha 풀기: %v", got)
	}
}
