//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"
)

// 병합기가 띄우는 검증은 검증 부하 관문을 끈다(감사 atpajgb 중간 1 — 병합기가 이미 기계를 골랐는데 관문이 다시 기다리면 병합 줄이 선다):
// 직접 착지(landEnv — 워커 착지 실행도 같은 env를 인자로 받는다)와 추측 일꾼의 검증 스크립트가 HERDR_VERIFY_LOAD_MAX=0을 받는다
func TestMergerVerifyNoLoadGate(t *testing.T) {
	oldFront(t)
	s := specFx(t)
	gl := s.dir + "/gate.log"
	t.Setenv("GATELOG", gl)
	os.WriteFile(s.seed+"/.claude/herdr-verify.sh", []byte("#!/bin/bash\necho \"spec=${HERDR_VERIFY_LOAD_MAX-없음}\" >>\"$GATELOG\"\n[ ! -e bad.txt ]\n"), 0o777)
	s.git(s.seed, "add", "-A")
	s.git(s.seed, "commit", "-qm", "gate verify")
	s.git(s.seed, "push", "-q", "origin", "main")
	old, _ := os.ReadFile(gSelf)
	os.WriteFile(gSelf, []byte(strings.Replace(string(old), "#!/bin/sh\n",
		"#!/bin/sh\n[ \"$1\" != land ] || echo \"land=${HERDR_VERIFY_LOAD_MAX-없음}\" >>\"$GATELOG\"\n", 1)), 0o777)
	s.sub(1000000001, "a", false)
	s.sub(1000000002, "b", false)
	s.round(1)
	d := s.dispatched()
	if len(d) != 1 {
		t.Fatalf("b를 검증 기계에 띄워야: %v", d)
	}
	if rc := s.verifyOn(d[0]); rc != 0 {
		t.Fatalf("일꾼 종료 %d", rc)
	}
	if got := strings.Join(s.lines(gl), " "); got != "land=0 spec=0" {
		t.Fatalf("직접 착지·추측 일꾼 검증 모두 관문 끔(HERDR_VERIFY_LOAD_MAX=0)이어야: %q", got)
	}
	if !strings.Contains(strings.Join((&M{}).landEnv(os.Stderr, "", ""), " "), noLoadGate) {
		t.Fatal("landEnv(워커 착지 실행이 env 인자로 받는 값)에 관문 끔이 없다")
	}
}
