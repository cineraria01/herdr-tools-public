package main

import (
	"os"
	"os/exec"
	"testing"
)

// agy 레인 이어 띄우기(A-3): 대상 기계의 가짜 대화 요약 DB(시스템 sqlite3로 만듦)에서 그 작업 트리를 담은 가장 새 최상위 대화를 골라
// HC_LANE_CONTINUE=--conversation=<id>, DB가 없으면 경고 뒤 새 대화(띄우기는 그대로), Claude는 옛 --resume=<id> 그대로
func reviveAgyFix(t *testing.T, sql string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	oW, oP, oS, oK := wt, revivePhys, reviveSess, reviveKind
	t.Cleanup(func() { wt, revivePhys, reviveSess, reviveKind = oW, oP, oS, oK })
	wt, revivePhys, reviveSess = "/w/proj.wt/lane-a", "", ""
	if sql == "" {
		return
	}
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("이 기계에 sqlite3 없음 — agy 대화 요약 DB는 sqlite3 CLI로 읽는다")
	}
	d := home + "/.gemini/antigravity-cli"
	os.MkdirAll(d, 0o755)
	schema := `PRAGMA journal_mode=WAL; CREATE TABLE conversation_summaries(conversation_id TEXT PRIMARY KEY, parent_conversation_id TEXT,
  status TEXT, not_fully_idle INTEGER, killed INTEGER, last_modified_time INTEGER, workspace_uris TEXT, nesting_depth INTEGER);`
	if out, err := exec.Command(bin, d+"/conversation_summaries.db", schema+sql).CombinedOutput(); err != nil {
		t.Fatalf("가짜 DB: %v %s", err, out)
	}
}

func TestReviveAgyConversation(t *testing.T) {
	reviveAgyFix(t, `
INSERT INTO conversation_summaries VALUES('c-old',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,100,'["file:///w/proj.wt/lane-a"]',0);
INSERT INTO conversation_summaries VALUES('c-lane',NULL,'CASCADE_RUN_STATUS_IDLE',0,1,200,'["file:///w/proj.wt/lane-a"]',0);
INSERT INTO conversation_summaries VALUES('c-sub','c-lane','CASCADE_RUN_STATUS_IDLE',0,0,300,'["file:///w/proj.wt/lane-a"]',1);
INSERT INTO conversation_summaries VALUES('c-other',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,400,'["file:///w/proj.wt/lane-a-b"]',0);`)
	if !reviveUsesClaude([]string{"teamagy", "run", "--", "$HC_LANE_CONTINUE", "-i", "x"}) || reviveKind != "agy" {
		t.Fatalf("agy 실행 명령도 대화를 잇는다: kind %q", reviveKind)
	}
	if reviveSess = reviveSession(); reviveSess != "c-lane" {
		t.Fatalf("그 작업 트리의 가장 새 최상위 대화(하위·다른 폴더 빼고): %q", reviveSess)
	}
	if got := reviveEnv(); got != "HC_LANE_CONTINUE=--conversation=c-lane" {
		t.Fatalf("레인 환경: %q", got)
	}
}

func TestReviveAgyFallback(t *testing.T) {
	reviveAgyFix(t, "")
	reviveUsesClaude([]string{"agy", "-i", "x"})
	if reviveSess = reviveSession(); reviveSess != "" || reviveEnv() != "" {
		t.Fatalf("DB 없음 = 새 대화(죽지 않음): %q %q", reviveSess, reviveEnv())
	}
	reviveAgyFix(t, `INSERT INTO conversation_summaries VALUES('c-x',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,1,'["file:///elsewhere"]',0);`)
	reviveUsesClaude([]string{"agy", "-i", "x"})
	if reviveSess = reviveSession(); reviveSess != "" {
		t.Fatalf("이 작업 트리의 대화 없음 = 새 대화: %q", reviveSess)
	}
}

// Claude 레인은 옛 계약 그대로(--resume=<id>), Claude가 아닌 다른 CLI는 대화 이어 가기를 건너뜀
func TestReviveEnvClaudeUnchanged(t *testing.T) {
	reviveAgyFix(t, "")
	if !reviveUsesClaude([]string{"claude", "$HC_LANE_CONTINUE", "x"}) || reviveKind != "claude" {
		t.Fatalf("claude: %q", reviveKind)
	}
	reviveSess = "s1"
	if got := reviveEnv(); got != "HC_LANE_CONTINUE=--resume=s1" {
		t.Fatalf("Claude --resume 무회귀: %q", got)
	}
	if reviveUsesClaude([]string{"codex", "x"}) {
		t.Fatal("codex는 대화 이어 가기를 건너뜀")
	}
}
