package verified

import (
	"io"
	"os"
	"testing"

	"herdr-tools/internal/gitx"
)

// ht-full-audit-fix 8: 열쇠 모드가 판을 여러 줄로 찍으면(다른 저장소 스크립트 — 런타임마다 한 줄) 끝 표식 앞 마지막 줄만 열쇠로 받아 앞 줄의
// 판이 빠졌다 — 판이 다른 두 기계가 같은 열쇠가 된다. 스크립트가 찍은 줄(빈칸 없는 줄)을 모두 「/」로 잇는다. 스크립트 앞에 셸이 섞는 출력
// (BASH_ENV·로그인 셸의 빈칸 든 줄 — TestToolNoise)은 그대로 거른다
func TestToolMultiLine(t *testing.T) {
	a, b, _ := fixture(t)
	src := "#!/bin/bash\nif [ -n \"${HERDR_VERIFY_KEY-}\" ]; then\n  echo node-v20.1.0\n  echo\n  echo bun-1.2.3\n  exit 0\nfi\nexit 0\n"
	os.WriteFile(a+"/.claude/herdr-verify.sh", []byte(src), 0o777)
	git(t, a, "commit", "-qam", "multi")
	git(t, a, "push", "-q", "origin", "main")
	git(t, b, "pull", "-q", "origin", "main")
	tree := git(t, a, "rev-parse", "HEAD^{tree}")
	env := os.Getenv("HOME") + "/bashenv"
	os.WriteFile(env, []byte("echo '어서 오세요'\n"), 0o666)
	t.Setenv("BASH_ENV", env)
	if k, st := Tool(b, tree, io.Discard); st != gitx.Yes || k != "node-v20.1.0/bun-1.2.3" {
		t.Fatalf("여러 줄 열쇠 Tool = %q %v, 기대 node-v20.1.0/bun-1.2.3", k, st)
	}
}
