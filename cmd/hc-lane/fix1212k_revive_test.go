package main

// ht-audit-fix-1212 K4 보완: --revive는 지금 작업 트리를 만든 뒤에 활동한 대화만 잇는다.
// agy — 대화 요약 DB의 last_modified_time이 작업 트리보다 앞선(같은 이름 앞 실행의) 대화는 잇지 않는다.
// Claude — 앞 실행 세션 기록 끝에 timestamp 없는 메타 줄·away_summary만 붙어 수정 시각이 작업 트리 뒤로 밀려도, 마지막 활동 줄
// (internal/rest TailActive — 쓸기 판정과 같은 규칙)이 작업 트리 앞이면 잇지 않는다. 끝 줄이 끊긴(전원 끊김) 지금 실행의 기록은 잇는다

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// k4Tree: 작업 트리 자리(가지 main의 git 저장소) — .git의 수정 시각을 born으로. 전역 wt·branch를 그것으로
func k4Tree(t *testing.T, born time.Time) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fx12git(t, d, "init", "-q", "-b", "main")
	fx12git(t, d, "commit", "-q", "--allow-empty", "-m", "base")
	if err := os.Chtimes(d+"/.git", born, born); err != nil {
		t.Fatal(err)
	}
	oW, oP, oS, oK, oB, oR, oC, oOn, oCore, oBn := wt, revivePhys, reviveSess, reviveKind, branch, runBrief, contFrom, on, core, reviveBorn
	t.Cleanup(func() {
		wt, revivePhys, reviveSess, reviveKind, branch, runBrief, contFrom, on, core, reviveBorn = oW, oP, oS, oK, oB, oR, oC, oOn, oCore, oBn
	})
	wt, branch, revivePhys, reviveSess, contFrom, on, core = d, "main", "", "", "", "", ""
	return d
}

func TestKAgyOldRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	born := time.Now().Add(-time.Hour)
	d := k4Tree(t, born)
	reviveTree()
	db := home + "/.gemini/antigravity-cli/conversation_summaries.db"
	fx12write(t, db, "", 0o644)
	// 가짜 sqlite3(어느 기계든 — skip 없이): 받은 SQL과 상관없이 대상 기계 DB 조회 답(AgyTopSQL 꼴: id·workspace_uris·last_modified_time)을 낸다
	fake := t.TempDir()
	rows := fake + "/rows"
	fx12write(t, fake+"/sqlite3", "#!/bin/sh\ncat \""+rows+"\"\n", 0o755)
	t.Setenv("PATH", fake+":"+os.Getenv("PATH"))
	row := func(id string, at time.Time) string {
		return fmt.Sprintf("%s\t[\"file://%s\"]\t%d\n", id, d, at.UnixMilli())
	}
	fx12write(t, rows, row("c-prev", born.Add(-10*time.Minute)), 0o644)
	reviveUsesClaude([]string{"agy", "$HC_LANE_CONTINUE", "-i", "x"})
	if got := reviveSession(); got != "" {
		t.Fatalf("작업 트리를 만들기 전 대화(같은 이름 앞 실행)를 이음: %q", got)
	}
	fx12write(t, rows, row("c-now", born.Add(10*time.Minute))+row("c-prev", born.Add(-10*time.Minute)), 0o644)
	if got := reviveSession(); got != "c-now" {
		t.Fatalf("작업 트리 뒤 대화는 이어야: %q", got)
	}
}

func TestKClaudeMetaTail(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home+"/.claude")
	born := time.Now().Add(-time.Hour)
	k4Tree(t, born)
	reviveTree()
	runBrief = "/b/k4-run.md"
	pd := home + "/.claude/projects/" + claudeProj(revivePhys) + "/"
	ts := func(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }
	user := func(at time.Time) string {
		return `{"type":"user","timestamp":"` + ts(at) + `","message":{"role":"user","content":"/b/k4-run.md 지시문을 읽고 진행하라."}}` + "\n"
	}
	put := func(name, body string, mt time.Time) {
		fx12write(t, pd+name+".jsonl", body, 0o644)
		if err := os.Chtimes(pd+name+".jsonl", mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	// 앞 실행 세션: 마지막 활동은 작업 트리 전, 그 뒤 메타 줄·away_summary만 붙어 수정 시각은 작업 트리 뒤
	meta := `{"type":"last-prompt","lastPrompt":"x","sessionId":"prev"}` + "\n" + `{"type":"ai-title","aiTitle":"t"}` + "\n" +
		`{"type":"system","subtype":"away_summary","isMeta":true,"timestamp":"` + ts(time.Now()) + `"}` + "\n" + `{"type":"permission-mode","permissionMode":"x"}` + "\n"
	put("prev", user(born.Add(-2*time.Hour))+`{"type":"assistant","timestamp":"`+ts(born.Add(-110*time.Minute))+`","message":{}}`+"\n"+meta, time.Now())
	reviveUsesClaude([]string{"claude", "$HC_LANE_CONTINUE", "x"})
	if got := reviveSession(); got != "" {
		t.Fatalf("메타 줄만 붙어 수정 시각이 밀린 앞 실행 세션을 이음: %q", got)
	}
	// 지금 실행 세션이 전원 끊김으로 끝 줄이 반쯤 쓰임(줄바꿈 없는 끝 — 꼴 모름은 수정 시각): 이음
	put("now", user(born.Add(5*time.Minute))+`{"type":"assistant","timestamp":"`+ts(born.Add(6*time.Minute))+`","mess`, time.Now().Add(-time.Minute))
	if got := reviveSession(); got != "now" {
		t.Fatalf("작업 트리 뒤 활동한 세션(끝 줄 끊김)은 이어야: %q", got)
	}
	if !strings.HasPrefix(reviveEnvFor("now"), "HC_LANE_CONTINUE=--resume=now") {
		t.Fatal("레인 환경 꼴")
	}
}

// reviveEnvFor: reviveSess를 id로 두고 reviveEnv
func reviveEnvFor(id string) string { reviveSess = id; return reviveEnv() }
