package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/rest"
)

// agy 레인 이어 띄우기(A-3): 대상 기계의 가짜 대화 요약 DB(시스템 sqlite3로 만듦)에서 그 작업 트리를 담은 가장 새 최상위 대화를 골라
// HC_LANE_CONTINUE=--conversation=<id>, DB가 없으면 경고 뒤 새 대화(띄우기는 그대로), Claude는 옛 --resume=<id> 그대로
func reviveAgyFix(t *testing.T, sql string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	oW, oP, oS, oK, oBn := wt, revivePhys, reviveSess, reviveKind, reviveBorn
	t.Cleanup(func() { wt, revivePhys, reviveSess, reviveKind, reviveBorn = oW, oP, oS, oK, oBn })
	// 작업 트리를 만든 때는 1ms(1970) — 이 시험들의 last_modified_time(1~2000초)은 모두 그 뒤다. 만든 때 거르기는 fix1212k_revive_test.go
	wt, revivePhys, reviveSess, reviveBorn = "/w/proj.wt/lane-a", "", "", 1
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

func setupReviveAgyEnv(t *testing.T, home string) string {
	t.Helper()
	t.Setenv("HOME", home)
	oW, oP, oS, oK, oBn := wt, revivePhys, reviveSess, reviveKind, reviveBorn
	t.Cleanup(func() { wt, revivePhys, reviveSess, reviveKind, reviveBorn = oW, oP, oS, oK, oBn })
	wt, revivePhys, reviveSess, reviveKind, reviveBorn = "/w/proj.wt/lane-a", "", "", "agy", 1
	d := filepath.Join(home, rest.AgyRel)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatalf("agy dir 생성 실패: %v", err)
	}
	return filepath.Join(d, "conversation_summaries.db")
}

func assertNoWALSidecars(t *testing.T, db string) {
	t.Helper()
	for _, suf := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(db + suf); !os.IsNotExist(err) {
			t.Fatalf("조회 뒤 %s 파일이 새로 생기지 않아야 함: err=%v", suf, err)
		}
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}
	orig := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = orig }()
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(&buf, r)
	}()
	fn()
	_ = w.Close()
	<-done
	_ = r.Close()
	return buf.String()
}

// 실물 회귀 시험: 체크포인트 완료 후 -wal/-shm이 없는 WAL DB를 -readonly로 열 때
// macOS Apple sqlite3 3.54.0에서 unable to open database file (14)로 실패하는 장애를 검증한다.
func TestReviveAgyCheckpointedWAL(t *testing.T) {
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("이 기계에 sqlite3 없음 — agy 대화 요약 DB는 sqlite3 CLI로 읽는다")
	}
	cases := []struct {
		name    string
		homeSub string
	}{
		{name: "plain", homeSub: "home"},
		{name: "special-chars", homeSub: "home with space %50 #hash ?q"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), tc.homeSub)
			db := setupReviveAgyEnv(t, home)
			sql := `PRAGMA journal_mode=WAL;
CREATE TABLE conversation_summaries(conversation_id TEXT PRIMARY KEY, parent_conversation_id TEXT,
  status TEXT, not_fully_idle INTEGER, killed INTEGER, last_modified_time INTEGER, workspace_uris TEXT, nesting_depth INTEGER);
INSERT INTO conversation_summaries VALUES('c-wal',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,200,'["file:///w/proj.wt/lane-a"]',0);
PRAGMA wal_checkpoint(TRUNCATE);`
			if out, err := exec.Command(bin, db, sql).CombinedOutput(); err != nil {
				t.Fatalf("WAL DB 생성 실패: %v %s", err, out)
			}
			for _, suf := range []string{"-wal", "-shm"} {
				if err := os.Remove(db + suf); err != nil && !os.IsNotExist(err) {
					t.Fatalf("%s 제거 실패: %v", suf, err)
				}
			}
			assertNoWALSidecars(t, db)

			if got := reviveSession(); got != "c-wal" {
				t.Fatalf("체크포인트된 WAL DB(%s) 조회 실패: got=%q, want=%q", tc.name, got, "c-wal")
			}
			assertNoWALSidecars(t, db)
		})
	}
}

func installFakeSqlite3(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	script := "#!/bin/sh\n" +
		"prev=\nlast=\nfor a in \"$@\"; do prev=$last; last=$a; done\n" +
		"printf '%s\\n' \"$prev\" >> \"$FAKE_SQLITE_LOG\"\n" +
		"n=$(wc -l < \"$FAKE_SQLITE_LOG\" | tr -d ' ')\n" +
		body + "\n"
	p := filepath.Join(dir, "sqlite3")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatalf("가짜 sqlite3 작성 실패: %v", err)
	}
	t.Setenv("FAKE_SQLITE_LOG", logPath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

func readCallLog(t *testing.T, logPath string) []string {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("호출 로그 읽기 실패: %v", err)
	}
	s := strings.TrimRight(string(b), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// 분기 단위 시험(OS 무관 가짜 sqlite3):
// 1) -wal/-shm 없음 -> 일반 -readonly 없이 처음부터 immutable=1 URI(특수문자 이스케이프) 한 번(리눅스 sqlite3는 일반 열기에서 사이드카를 만든다)
// 2) 1차 실패 + -wal 존재 -> immutable=1 미호출(stale read 차단)
// 3) immutable=1 도중 -wal 생성(TOCTOU) -> 그 결과 폐기 후 일반 재시도 결과 반환
// 4) 결과 0행(out="") -> rc=0, echo ok, DB 실패가 아닌 대화 없음으로 처리
// 5) -wal 존재로 일반 조회가 실패했는데 그사이 체크포인트로 사라짐 -> immutable=1 폴백
func TestReviveAgyBranches(t *testing.T) {
	t.Run("immutable_first_escaped_uri", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "home with space %50 #hash ?q")
		db := setupReviveAgyEnv(t, home)
		if err := os.WriteFile(db, []byte("stub"), 0o644); err != nil {
			t.Fatalf("더미 DB 생성 실패: %v", err)
		}
		logPath := installFakeSqlite3(t, `
printf 'c-imm\t["file:///w/proj.wt/lane-a"]\t200\n'
exit 0`)

		got := reviveAgySession()
		if got != "c-imm" {
			t.Fatalf("immutable=1 반환 id 불일치: got=%q, want=%q", got, "c-imm")
		}
		calls := readCallLog(t, logPath)
		wantURI := "file:" + strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(db) + "?mode=ro&immutable=1"
		if len(calls) != 1 || calls[0] != wantURI {
			t.Fatalf("immutable=1 한 번이어야 함: got=%q, want=[%q]", calls, wantURI)
		}
	})

	t.Run("fallback_when_checkpointed_during_plain", func(t *testing.T) {
		home := t.TempDir()
		db := setupReviveAgyEnv(t, home)
		if err := os.WriteFile(db, []byte("stub"), 0o644); err != nil {
			t.Fatalf("더미 DB 생성 실패: %v", err)
		}
		if err := os.WriteFile(db+"-wal", []byte("wal"), 0o644); err != nil {
			t.Fatalf("더미 -wal 생성 실패: %v", err)
		}
		t.Setenv("FAKE_DB_PATH", db)
		logPath := installFakeSqlite3(t, `
if [ "$n" -eq 1 ]; then
  rm -f "${FAKE_DB_PATH}-wal"
  exit 1
fi
printf 'c-imm\t["file:///w/proj.wt/lane-a"]\t200\n'
exit 0`)

		if got := reviveAgySession(); got != "c-imm" {
			t.Fatalf("체크포인트 뒤 immutable=1 폴백 id 불일치: got=%q", got)
		}
		calls := readCallLog(t, logPath)
		if len(calls) != 2 || calls[0] != db || calls[1] != "file:"+db+"?mode=ro&immutable=1" {
			t.Fatalf("일반 → immutable=1 차례여야 함: got=%q", calls)
		}
	})

	t.Run("no_fallback_when_wal_exists", func(t *testing.T) {
		home := t.TempDir()
		db := setupReviveAgyEnv(t, home)
		if err := os.WriteFile(db, []byte("stub"), 0o644); err != nil {
			t.Fatalf("더미 DB 생성 실패: %v", err)
		}
		if err := os.WriteFile(db+"-wal", []byte("wal"), 0o644); err != nil {
			t.Fatalf("더미 -wal 생성 실패: %v", err)
		}
		logPath := installFakeSqlite3(t, `
echo "Error: database is locked (5)" >&2
exit 5`)

		got := reviveAgySession()
		if got != "" {
			t.Fatalf("-wal 존재 시 빈 값이어야 함: got=%q", got)
		}
		calls := readCallLog(t, logPath)
		if len(calls) != 1 {
			t.Fatalf("-wal 존재 시 immutable=1 폴백을 호출하면 안 됨: calls=%d (%q)", len(calls), calls)
		}
		if calls[0] != db {
			t.Fatalf("1차 DB 인자 불일치: got=%q, want=%q", calls[0], db)
		}
	})

	t.Run("toctou_wal_created_during_immutable", func(t *testing.T) {
		home := t.TempDir()
		db := setupReviveAgyEnv(t, home)
		if err := os.WriteFile(db, []byte("stub"), 0o644); err != nil {
			t.Fatalf("더미 DB 생성 실패: %v", err)
		}
		t.Setenv("FAKE_DB_PATH", db)
		logPath := installFakeSqlite3(t, `
if [ "$n" -eq 1 ]; then
  : > "${FAKE_DB_PATH}-wal"
  printf 'c-stale\t["file:///w/proj.wt/lane-a"]\t200\n'
  exit 0
fi
printf 'c-fresh\t["file:///w/proj.wt/lane-a"]\t300\n'
exit 0`)

		got := reviveAgySession()
		if got != "c-fresh" {
			t.Fatalf("TOCTOU 재시도 최신 id 불일치: got=%q, want=%q", got, "c-fresh")
		}
		calls := readCallLog(t, logPath)
		if len(calls) != 2 {
			t.Fatalf("TOCTOU 재시도 호출 횟수 불일치: got=%d (%q), want=2", len(calls), calls)
		}
		wantURI := "file:" + db + "?mode=ro&immutable=1"
		if calls[0] != wantURI || calls[1] != db {
			t.Fatalf("호출 인자 순서 불일치: got=%q", calls)
		}
	})

	t.Run("empty_result_rc0_ok", func(t *testing.T) {
		home := t.TempDir()
		db := setupReviveAgyEnv(t, home)
		if err := os.WriteFile(db, []byte("stub"), 0o644); err != nil {
			t.Fatalf("더미 DB 생성 실패: %v", err)
		}
		installFakeSqlite3(t, `exit 0`)

		out, rc := xoutQ(append([]string{"sh", "-c", reviveAgySh, "hc-lane", rest.AgyTopSQL(wt)}, rest.AgyFlags()...)...)
		if rc != 0 || out != "ok" {
			t.Fatalf("0행 결과는 rc=0·out=ok 이어야 함: rc=%d out=%q", rc, out)
		}

		var got string
		stderr := captureStderr(t, func() {
			got = reviveAgySession()
		})
		if got != "" {
			t.Fatalf("0행 결과 반환 id는 빈 값이어야 함: got=%q", got)
		}
		if !strings.Contains(stderr, "이 작업 트리의 최상위 대화 없음") {
			t.Fatalf("0행 결과 경고가 대화 없음이 아님: stderr=%q", stderr)
		}
		if strings.Contains(stderr, "대화 요약 DB 조회 실패") {
			t.Fatalf("0행 결과를 DB 조회 실패로 오인함: stderr=%q", stderr)
		}
	})
}

// 결함 3eb94a742cf6: 형제 폴더(lane-a-N·lane-a가) 대화가 LIMIT 50을 넘게 더 새로 쌓여도 경계 거르기가 SQL 안에서 먼저 돌아 정답이 잘리지 않는다
func TestReviveAgySiblingsBeyondLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("INSERT INTO conversation_summaries VALUES('c-lane',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,100,'[\"file:///w/proj.wt/lane-a\"]',0);\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&b, "INSERT INTO conversation_summaries VALUES('c-sib%d',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,%d,'[\"file:///w/proj.wt/lane-a-%d\"]',0);\n", i, 1000+i, i)
		fmt.Fprintf(&b, "INSERT INTO conversation_summaries VALUES('c-ko%d',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,%d,'[\"file:///w/proj.wt/lane-a가%d\"]',0);\n", i, 2000+i, i)
	}
	reviveAgyFix(t, b.String())
	reviveUsesClaude([]string{"agy", "-i", "x"})
	if got := reviveSession(); got != "c-lane" {
		t.Fatalf("형제 폴더 160줄이 더 새로워도 그 작업 트리의 대화: %q", got)
	}
}

// 결함 3eb94a742cf6: 실제 경로(pwd -P)와 레인 경로(심볼릭 링크 낀 wt)가 다를 때 agy가 어느 꼴로 적었든 찾는다 — 빈칸·비-ASCII는 %-인코딩 꼴로도
func TestReviveAgyLogicalAndEscapedPath(t *testing.T) {
	for name, c := range map[string]struct{ wt, phys, uri string }{
		"logical":     {"/w/proj.wt/lane-a", "/real/proj.wt/lane-a", "file:///w/proj.wt/lane-a"},
		"physical":    {"/w/proj.wt/lane-a", "/real/proj.wt/lane-a", "file:///real/proj.wt/lane-a"},
		"escaped-wt":  {"/w/my proj.wt/레인", "/real/my proj.wt/레인", "file:///w/my%20proj.wt/%EB%A0%88%EC%9D%B8"},
		"escaped-phy": {"/w/my proj.wt/레인", "/real/my proj.wt/레인", "file:///real/my%20proj.wt/%EB%A0%88%EC%9D%B8"},
	} {
		t.Run(name, func(t *testing.T) {
			reviveAgyFix(t, "INSERT INTO conversation_summaries VALUES('c-hit',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,100,'[\""+c.uri+"\"]',0);\n"+
				"INSERT INTO conversation_summaries VALUES('c-sib',NULL,'CASCADE_RUN_STATUS_IDLE',0,0,200,'[\""+c.uri+"가\"]',0);")
			wt, revivePhys = c.wt, c.phys
			reviveUsesClaude([]string{"agy", "-i", "x"})
			if got := reviveSession(); got != "c-hit" {
				t.Fatalf("wt %q phys %q DB %q: %q", c.wt, c.phys, c.uri, got)
			}
		})
	}
}
