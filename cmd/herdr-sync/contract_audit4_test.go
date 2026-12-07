package main

// 전수조사 Stage 4 계약 시험 — 32(조회 뒤 바뀐 맥 파일), 35(실행 권한만 바꾼 기계, --pull 도중 실패 되돌리기)

import (
	"os"
	"testing"

	ct "herdr-tools/internal/clitest"
)

func TestContractAudit4(t *testing.T) {
	s := newSX(t)
	s.synced()
	M, W1, LX := s.MAC, s.W1, s.LX
	a := "/.claude/docs/a.md"

	// 32: 맥 값을 잰 뒤(첫 hc exec — 기계 조회 때) 맥 파일이 바뀌어도 기계들은 보낸 스냅샷과 그 서명으로 받는다
	real := s.T + "/bin/hc-real"
	if err := os.Rename(s.T+"/bin/hc", real); err != nil {
		t.Fatal(err)
	}
	s.putx(s.T+"/bin/hc", "#!/bin/sh\nif [ \"$1\" = exec ] && [ ! -e \"$HCT/changed\" ]; then : > \"$HCT/changed\"; printf 'a3\\n' > \"$HOME"+a+"\"; fi\nexec \""+real+"\" \"$@\"\n")
	s.put(M+a, "a2\n")
	s.run()
	s.ok("32: 조회 뒤 바뀐 맥 파일 — 쓰기 실패 없음", !s.contains("쓰기 실패") && ct.Exists(s.T+"/changed"))
	s.ok("32: 기계들은 같은 스냅샷 하나를 받는다", s.is(W1+a, ct.Read(LX+a)) && (s.is(W1+a, "a2\n") || s.is(W1+a, "a3\n")))
	if err := os.Rename(real, s.T+"/bin/hc"); err != nil {
		t.Fatal(err)
	}
	s.run()
	s.ok("32: 다음 실행에서 새 값(a3)으로", s.r.RC == 0 && s.is(W1+a, "a3\n") && s.is(LX+a, "a3\n"))

	// 35: 그 기계가 실행 권한만 바꾸고 맥이 내용을 바꾸면 충돌이 아니라 씀(3-way는 내용으로)
	ct.Chmod(t, W1+a, 0o755)
	s.put(M+a, "a4\n")
	s.run()
	s.ok("35: 실행 권한만 바뀐 기계는 충돌 아님", !s.contains("충돌 w1 .claude/docs/a.md") && s.has("w1 씀 .claude/docs/a.md") && s.is(W1+a, "a4\n"))

	// 35: --pull 도중 뒤 파일이 실패하면 앞서 맥에 쓴 파일을 원본으로 되돌린다
	orig := ct.Read(M + "/.claude/CLAUDE.md")
	s.put(W1+"/.claude/CLAUDE.md", "OMC w1\n<!-- User customizations -->\n본문 w1\n")
	s.put(W1+"/.claude/docs/b.md", "b w1\n")
	ct.Chmod(t, M+"/.claude/docs", 0o555)
	s.run("--pull", "w1:*")
	ct.Chmod(t, M+"/.claude/docs", 0o755)
	s.ok("35: --pull 뒤 파일 실패 — 종료 0 아님", s.r.RC != 0)
	s.ok("35: --pull 앞서 쓴 지침을 원본으로 되돌림", s.is(M+"/.claude/CLAUDE.md", orig))
	s.c.Done()
}
