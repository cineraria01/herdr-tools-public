package trustq

import (
	"strings"
	"testing"

	"herdr-tools/internal/clitest/sandbox"
)

func TestSandboxed(t *testing.T) { sandbox.Check(t) }

const q = "Accessing workspace:\n\n /x/y\n\n Is this a project you created or one you trust?\n\n"
const agyQ = "Accessing workspace:\n\n/x/y\n\nDo you trust the contents of this project?\n\nAntigravity CLI requires permission to read, edit, and execute files here.\n\n"
const codexQ = "  Folder access\n  /x/y\n\n  Trust this folder? Codex can read, edit, and run files here.\n\n"

func TestLook(t *testing.T) {
	for _, c := range []struct {
		name, scr string
		v         int
		keys      string
	}{
		{"질문 아님", "> 일하는 중\n", None, ""},
		{"No에 커서", q + " ❯ No, exit\n   Yes, I trust this folder\n", Keys, "down enter"},
		{"Yes에 커서", q + "   No, exit\n ❯ Yes, I trust this folder\n", Keys, "enter"},
		{"커서 없음", q + "   No, exit\n   Yes, I trust this folder\n", NoCursor, ""},
		{"글자 다름", "Do you trust the files in this folder?\n ❯ 1. Yes\n", Odd, ""},
		{"agy Yes에 커서", agyQ + "> Yes, I trust this folder\n  No, exit\n", Keys, "enter"},
		{"agy No에 커서", agyQ + "  Yes, I trust this folder\n> No, exit\n", Keys, "up enter"},
		{"agy 커서 없음", agyQ + "  Yes, I trust this folder\n  No, exit\n", NoCursor, ""},
		{"codex Yes에 커서", codexQ + "› 1. Trust and continue\n  2. Quit\n", Keys, "enter"},
		{"codex Quit에 커서", codexQ + "  1. Trust and continue\n› 2. Quit\n", Keys, "up enter"},
		{"codex 커서 없음", codexQ + "  1. Trust and continue\n  2. Quit\n", NoCursor, ""},
		{"codex 글자 다름", "Trust this folder?\n› 1. Allow\n", Odd, ""},
	} {
		v, k := Look(c.scr)
		if v != c.v || strings.Join(k, " ") != c.keys {
			t.Errorf("%s: %d %v, 바람 %d %q", c.name, v, k, c.v, c.keys)
		}
	}
}

// RepoScreen: Claude Code 2.1.335가 다른 저장소의 작업 트리에서 띄울 때 첫 화면(2026-12-03 리눅스 워커 실측 그대로, 경로만 가짜)
const RepoScreen = "────────────\n Accessing workspace:\n\n /tmp/x/wt\n\n Quick safety check: Is this a project you created or one you trust? (Like your own code, a well-known open source project, or work from your team). If not, take a moment to review what's in this\n folder first.\n\n" +
	" Claude Code'll be able to read, edit, and execute files here.\n\n Security guide\n\n This folder is part of the repository at:\n /tmp/x/repo\n" +
	" Saying yes trusts that whole repository, including anything added there later, and its settings can run commands.\n\n ❯ No, exit\n   Yes, I trust this folder and its repository\n\n Enter to confirm · Esc to cancel\n"

// ht-trust-dialog: 저장소 전체 믿음 창은 Repo — 키 없음(커서가 어디든), 경로는 다음 줄에서
func TestRepo(t *testing.T) {
	for _, scr := range []string{RepoScreen, strings.Replace(strings.Replace(RepoScreen, " ❯ No", "   No", 1), "   Yes, I trust this folder and", " ❯ Yes, I trust this folder and", 1)} {
		if v, k := Look(scr); v != Repo || k != nil {
			t.Fatalf("저장소 믿음 창: %d %v, 바람 Repo 키 없음", v, k)
		}
	}
	if p := RepoPath(RepoScreen); p != "/tmp/x/repo" {
		t.Fatalf("저장소 경로: %q", p)
	}
	if p := RepoPath(strings.Replace(RepoScreen, "at:\n /tmp/x/repo", "at /tmp/y/repo.", 1)); p != "/tmp/y/repo" {
		t.Fatalf("같은 줄 경로: %q", p)
	}
	if p := RepoPath("Accessing workspace:\n This folder is part of the repository at:\n\n"); p != "" {
		t.Fatalf("못 읽으면 빈 값: %q", p)
	}
	if m := Human("w1/t9", "here", "/r", "/r/wt"); !strings.HasPrefix(m, "사람 할 일: 폴더 믿음 확인 — w1 /r — ") || !strings.Contains(m, "hc read w1/t9") ||
		!strings.Contains(m, "Yes, I trust this folder and its repository") {
		t.Fatalf("알림 글: %s", m)
	}
	if m := Human("t9", "here", "", "/r/wt"); !strings.HasPrefix(m, "사람 할 일: 폴더 믿음 확인 — here /r/wt(") {
		t.Fatalf("이 기계·경로 못 읽음: %s", m)
	}
	if Key("w1/t9") != "hc-trust-repo:w1/t9" {
		t.Fatal(Key("w1/t9"))
	}
}

// grokDirScreen: 감사 터미널 실측(2026-12-07). 경로 줄은 그 레인의 읽기 사본.
const grokDirScreen = "Do you trust the contents of this directory?\n" +
	"  /tmp/hctmp.noindex/z9t4af/rc\n" +
	"Grok Build may run or modify contents in this directory,\n" +
	"        posing security risks.\n" +
	"    Yes, proceed                 y\n" +
	"    No, quit                     n\n" +
	"Grok Build  1.0.92\n"

const grokDir = "/tmp/hctmp.noindex/z9t4af/rc"

// 경로가 작업 트리·읽기 사본과 같을 때만 키 y. 다른 폴더·경로 인자 없음·.. 는 손대지 않는다.
func TestLookGrokDirectory(t *testing.T) {
	v, k := Look(grokDirScreen, grokDir)
	if v != Keys || strings.Join(k, " ") != "y" {
		t.Fatalf("읽기 사본과 같은 경로: %d %v, 바람 Keys y", v, k)
	}
	v, k = Look(grokDirScreen, "/tmp/lane-wt", grokDir)
	if v != Keys || strings.Join(k, " ") != "y" {
		t.Fatalf("작업 트리와 읽기 사본 중 사본: %d %v, 바람 Keys y", v, k)
	}
	v, k = Look(strings.Replace(grokDirScreen, grokDir, "/tmp/lane-wt", 1), "/tmp/lane-wt", grokDir)
	if v != Keys || strings.Join(k, " ") != "y" {
		t.Fatalf("작업 트리와 같은 경로: %d %v, 바람 Keys y", v, k)
	}
	v, k = Look(grokDirScreen, "/tmp/other")
	if v != Odd || k != nil {
		t.Fatalf("다른 폴더: %d %v, 바람 Odd 키 없음", v, k)
	}
	v, k = Look(grokDirScreen)
	if v != Odd || k != nil {
		t.Fatalf("경로를 모르면: %d %v, 바람 Odd 키 없음", v, k)
	}
	trick := strings.Replace(grokDirScreen, "  "+grokDir, "  /tmp/other/../hctmp.noindex/z9t4af/rc", 1)
	v, k = Look(trick, grokDir)
	if v != Odd || k != nil {
		t.Fatalf(".. 가 든 경로: %d %v, 바람 Odd 키 없음", v, k)
	}
	noYes := strings.Replace(grokDirScreen, "Yes, proceed", "Yeah, go", 1)
	v, k = Look(noYes, grokDir)
	if v != Odd || k != nil {
		t.Fatalf("선택지 글자가 다름: %d %v, 바람 Odd 키 없음", v, k)
	}
	claude := q + " ❯ No, exit\n   Yes, I trust this folder\n"
	v, k = Look(claude, grokDir)
	if v != Keys || strings.Join(k, " ") != "down enter" {
		t.Fatalf("Claude 화면은 그대로: %d %v", v, k)
	}
}
