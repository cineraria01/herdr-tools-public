package main

import (
	"os"
	"path/filepath"
	"testing"
)

// carryDot: 점 마디는 실을 수 있는 뿌리(집·임시 폴더) 안쪽만 센다(2026-11-30 ht-linux-verify-b) — 임시 폴더 뿌리 자체가 점 폴더 아래면
// (작업별 임시 폴더 ~/.hctmp.noindex/<6글자>, 지휘 scratchpad가 거기 있다) 그 아래 자료가 통째로 안 실렸다. 맥 검증은 메모리 디스크
// TMPDIR라 안 걸렸다 — 그 꼴을 여기서 직접 만든다
func TestCarryDotBelowRoot(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tmp := base + "/.hctmp.noindex/ab12cd"
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	oh := HOME
	HOME = base + "/home"
	t.Cleanup(func() { HOME = oh })
	for p, want := range map[string]bool{
		tmp + "/claude-1000/scratch/DESIGN.md": false, // 뿌리 위 조상(.hctmp.noindex)의 점은 안 셈 — 싣는다
		tmp + "/scratch/.env":                  true,  // 뿌리 안쪽 점 파일은 그대로 안 싣는다
		tmp + "/scratch/.git/config":           true,  // 뿌리 안쪽 점 폴더도
		HOME + "/.claude/notes.md":             true,  // 집 아래 설정 폴더는 그대로
		HOME + "/work/a.md":                    false,
		base + "/.other/x.md":                  true, // 어느 뿌리에도 안 든 경로는 옛 셈 그대로
	} {
		if got := carryDot(p); got != want {
			t.Errorf("carryDot(%q) = %v, want %v", p, got, want)
		}
	}
}

// carryReplace: 경로 글자가 이어지는 더 긴 경로 안에서는 바꾸지 않고, 문장 끝 마침표·조사·백틱 앞에서는 바꾼다
func TestCarryReplace(t *testing.T) {
	got := carryReplace("`/s/x.py`를 보고 /s/x.py.orig 는 두고 /s/x.py. 끝 a/s/x.py", "/s/x.py", ".qa/carry/x.py")
	want := "`.qa/carry/x.py`를 보고 /s/x.py.orig 는 두고 .qa/carry/x.py. 끝 a/s/x.py"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// carryRel: .qa 밖으로 나가는 경로는 싣지 않는다
func TestCarryRel(t *testing.T) {
	for in, want := range map[string]string{".qa/a/b": ".qa/a/b", "./.qa/a": ".qa/a", ".qa/../x": "", ".qa/a/../../y": "", "qa/a": ""} {
		if got := carryRel(in); got != want {
			t.Errorf("carryRel(%q) = %q, want %q", in, got, want)
		}
	}
}
