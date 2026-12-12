package main

// H3(2026-12-12 ht-audit-fix-1212): 원격 자동 단계의 ~/.claude.json 넣기 — 같은 날 다시 돌려도 그날 처음 원본 백업을 덮지 않고, 읽은 뒤
// 그 기계 세션이 고친 ~/.claude.json을 덮지 않으며, jq 실패를 실패(✗ 줄·종료 0 아님)로 센다

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/proc"
)

// fix1212hbRemote: remote.sh를 임시 HOME h에서(DRY 0) — 코어는 이미 GUI 문맥(현행 --hc-launchd). jq는 가짜:
// JQ_FAIL이면 종료 1, JQ_RACE면 읽은 뒤 그 기계 세션이 ~/.claude.json을 고친 꼴로 먼저 쓴다. 그 밖은 {"j":<입력 파일 내용의 줄 수>}
func fix1212hbRemote(t *testing.T, h string, env ...string) (string, int) {
	t.Helper()
	b := filepath.Join(h, ".local/bin")
	if err := os.MkdirAll(b, 0o755); err != nil {
		t.Fatal(err)
	}
	w := func(n, body string) {
		if err := os.WriteFile(filepath.Join(b, n), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w("pgrep", `[ "$1" = -x ] && { echo 123; exit 0; }
[ "$1" = -f ] && { echo 77; exit 0; }
exit 1`)
	w("launchctl", `case "$1 $2" in
  "print pid/123") echo "asid = 5" ;;
  "print pid/77") echo "asid = 9"; echo "name = dev.herdr.core.1" ;;
  *) exit 0 ;;
esac`)
	w("hc", `exit 0`)
	w("perl", `exit 0`)
	w("jq", `[ -n "${JQ_FAIL-}" ] && exit 1
[ -n "${JQ_RACE-}" ] && echo '{"session":1}' > "$HOME/.claude.json"
echo '{"j":1}'`)
	c := exec.Command("bash", "-c", "TRUST='' SLOTS_FILE='';"+remote, "_", "0", "1", "20261212")
	c.Env = append(os.Environ(), append([]string{"HOME=" + h}, env...)...)
	out, err := c.CombinedOutput()
	return string(out), proc.Code(err)
}

func TestFixHbClaudeJSON(t *testing.T) {
	cj := func(h string) string { return readF(filepath.Join(h, ".claude.json")) }
	bak := func(h string) string { return readF(filepath.Join(h, ".claude.json.bak-worker-setup-20261212")) }

	// 같은 날 두 번: 백업은 그날 처음 원본
	h := t.TempDir()
	if err := os.WriteFile(filepath.Join(h, ".claude.json"), []byte(`{"orig":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if out, rc := fix1212hbRemote(t, h); rc != 0 || cj(h) != `{"j":1}`+"\n" {
			t.Fatalf("%d번째: 종료 %d·내용 %q\n%s", i+1, rc, cj(h), out)
		}
	}
	if got := bak(h); got != `{"orig":1}`+"\n" {
		t.Errorf("같은 날 두 번 돌린 뒤 백업 = %q — 그날 처음 원본이어야", got)
	}

	// 읽은 뒤 그 기계 세션이 고침: 덮지 않고 실패로 센다
	h = t.TempDir()
	if err := os.WriteFile(filepath.Join(h, ".claude.json"), []byte(`{"orig":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, rc := fix1212hbRemote(t, h, "JQ_RACE=1")
	if cj(h) != `{"session":1}`+"\n" || rc == 0 || rc == 3 || !strings.Contains(out, "✗ Claude") {
		t.Errorf("읽은 뒤 고친 ~/.claude.json: 종료 %d·내용 %q — 세션 값 그대로·실패여야\n%s", rc, cj(h), out)
	}

	// jq 실패: 손대지 않고 실패로 센다(옛 판은 말없이 지나가 종료 0)
	h = t.TempDir()
	if err := os.WriteFile(filepath.Join(h, ".claude.json"), []byte(`{"orig":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, rc = fix1212hbRemote(t, h, "JQ_FAIL=1")
	if cj(h) != `{"orig":1}`+"\n" || rc == 0 || rc == 3 || !strings.Contains(out, "✗ Claude") {
		t.Errorf("jq 실패: 종료 %d·내용 %q — 그대로·실패여야\n%s", rc, cj(h), out)
	}
	if m, _ := filepath.Glob(filepath.Join(h, ".claude.json.*")); len(m) != 1 { // 백업 하나만 — 임시 파일이 남지 않는다
		t.Errorf("남은 파일 %q — 백업 하나만이어야", m)
	}
}
