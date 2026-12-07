package main

// 전수조사 Stage 4 — 35: 맥(정본)에서 뺀 관리 훅이 기계 settings.json에 영구히 남지 않게 지운다(3-way — 우리가 깐 그대로일 때만)

import (
	"path/filepath"
	"strings"
	"testing"

	ct "herdr-tools/internal/clitest"
)

func TestRemovedManagedHook(t *testing.T) {
	merge := ct.Bin(t, "herdr-settings-merge")
	keys := filepath.Join(ct.Repo(t), "config.example/settings/keys.json")
	T := ct.TempDir(t)
	var r ct.Res
	n := 0
	var H string
	fresh := func(settings string) {
		n++
		H = filepath.Join(T, "h", string(rune('a'+n)))
		ct.Put(t, H+"/.claude/settings.json", settings+"\n")
	}
	run := func(in string) {
		r = ct.Cmd{Stdin: in, Env: []string{"HOME=" + H, "HERDR_MACHINE=w1", "HERDR_KEYS=" + keys}}.Run(merge)
	}
	cmds := func() string { return ct.Read(H + "/.claude/settings.json") }
	guard := `{"event":"PreToolUse","matcher":"Edit|Write","command":"herdr-hooks cotenant-guard"}`
	loop := `{"event":"PreToolUse","matcher":"AskUserQuestion","command":"herdr-hooks loop-no-question"}`
	both := `{"values":{},"hooks":[` + guard + `,` + loop + `]}`
	only := `{"values":{},"hooks":[` + guard + `]}`

	// 깐 뒤 맥에서 뺐다 → 지움(씀), base에서도 뺀다
	fresh(`{}`)
	run(both)
	if r.RC != 0 || !strings.Contains(cmds(), "loop-no-question") {
		t.Fatalf("준비: %d %s %s", r.RC, r.Out, r.Err)
	}
	run(only)
	if r.RC != 0 || !ct.HasLine(r.Out, "씀 hook:PreToolUse:loop-no-question") || strings.Contains(cmds(), "loop-no-question") || !strings.Contains(cmds(), "cotenant-guard") {
		t.Fatalf("뺀 훅 지움: %d %q %s", r.RC, r.Out, cmds())
	}
	if b := ct.Read(H + "/.local/state/herdr-sync/settings-base.json"); strings.Contains(b, "loop-no-question") {
		t.Fatalf("base에 뺀 훅이 남음: %s", b)
	}
	run(only)
	if r.RC != 0 || strings.Contains(r.Out, "loop-no-question") {
		t.Fatalf("다시 돌림: %d %q", r.RC, r.Out)
	}

	// 기계에서 따로 고쳤으면 충돌(지우지 않음)
	fresh(`{}`)
	run(both)
	ct.Put(t, H+"/.claude/settings.json", strings.Replace(cmds(), "herdr-hooks loop-no-question", "herdr-hooks loop-no-question --mine", 1))
	run(only)
	if r.RC != 1 || !ct.HasLine(r.Out, "충돌 hook:PreToolUse:loop-no-question") || !strings.Contains(cmds(), "--mine") {
		t.Fatalf("따로 고친 뺀 훅: %d %q %s", r.RC, r.Out, cmds())
	}

	// 우리가 깐 적 없는(base 없음) 훅, 훅 목록이 없는 입력은 건드리지 않는다
	fresh(`{"hooks":{"PreToolUse":[{"matcher":"x","hooks":[{"type":"command","command":"herdr-hooks loop-no-question"}]}]}}`)
	run(only)
	if r.RC != 0 || strings.Contains(r.Out, "loop-no-question") || !strings.Contains(cmds(), "loop-no-question") {
		t.Fatalf("base 없는 훅: %d %q %s", r.RC, r.Out, cmds())
	}
	fresh(`{}`)
	run(both)
	run(`{"values":{}}`)
	if r.RC != 0 || !strings.Contains(cmds(), "loop-no-question") {
		t.Fatalf("훅 목록 없는 입력: %d %q %s", r.RC, r.Out, cmds())
	}
}
