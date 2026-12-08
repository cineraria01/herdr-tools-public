//go:build !windows

package main

// ht-merger-nokey-offload: 열쇠 모드(HERDR_VERIFY_KEY)가 없는 저장소는 추측 통과 기록이 tool=-(NoKey)라
// 착지(hc-lane land verified.Lookup)가 검증을 건너뛰지 못한다. 추측 자체는 specPass로 인정해 무한 재시도를 막되,
// landFirst·landExec는 병합기 본체 가벼운 착지(runLocal) 대신 워커 착지 분산(runRemote)을 타야 한다.
// 반대로 실제 열쇠가 일치하는 추측 통과는 기존 그대로 병합기 본체에서 가볍게 검증 건너뛰기 착지를 탄다.

import (
	"os"
	"strings"
	"testing"

	"herdr-tools/internal/verified"
)

// ① 열쇠 모드 없는 검증 스크립트(HERDR_VERIFY_KEY 없음) + tool=NoKey 추측 통과:
// 추측은 specPass로 무한 재시도하지 않되, landFirst·landExec는 병합기 본체(runLocal)가 아니라 워커 착지 분산(runRemote)을 타고
// 뒤 무리 추측보다 맨 앞 착지 기계를 먼저 고르며, 로그에 「착지가 검증을 건너뛴다」 거짓 안내를 찍지 않는다.
func TestLandOnNoKeySpecPassOffloadsToWorker(t *testing.T) {
	s, runs := landFx(t)
	t.Setenv("HC_LANE_FRONT_DISPATCH", "1")
	os.WriteFile(s.seed+"/.claude/herdr-verify.sh", []byte("#!/bin/bash\n# nokey\n[ ! -e bad.txt ]\n"), 0o777)
	s.git(s.seed, "add", "-A")
	s.git(s.seed, "commit", "-qm", "nokey verify script")
	s.git(s.seed, "push", "-q", "origin", "main")

	s.sub(1000000001, "a", false)
	s.round(1) // 맨 앞 a 추측을 v1에 띄움
	d0 := s.dispatched()
	if len(d0) != 1 || d0[0][0] != "v1" {
		t.Fatalf("a 추측 v1 띄움 기대: %v", d0)
	}
	if rc := s.verifyOn(d0[0]); rc != 0 {
		t.Fatalf("a 추측 일꾼 종료 %d", rc)
	}
	vrefs := s.refs(verified.Prefix)
	if len(vrefs) != 1 {
		t.Fatalf("검증 기록 1개 기대: %v", vrefs)
	}
	if msg := s.git(s.seed, "--git-dir="+s.origin, "log", "-1", "--format=%s", vrefs[0]); !strings.Contains(msg, " tool="+verified.NoKey+" ") {
		t.Fatalf("열쇠 모드 없는 스크립트 기록은 tool=%s 이어야: %s", verified.NoKey, msg)
	}

	// b를 뒤에 넣고 다음 바퀴: a는 NoKey 추측 통과 → 추측 재시도 없이 워커(v1)에서 착지, b 추측은 남은 v2로
	s.sub(1000000002, "b", false)
	out := captureStdout(t, func() { s.round(1) })
	if !s.onMain("a.txt") {
		t.Fatalf("a가 착지돼야 한다\n%s\n%s", out, jdump())
	}
	if r := runs(); len(r) != 1 || r[0] != "v1" {
		t.Fatalf("NoKey 추측 통과는 병합기 본체가 아니라 워커(v1)로 착지 분산돼야 한다: 실행 %v\nstdout:\n%s\n%s", r, out, jdump())
	}
	d1 := s.dispatched()
	if len(d1) != 2 || d1[1][0] != "v2" {
		t.Fatalf("a 추측 재시도 없이 b 추측만 v2에 띄워야(landFirst 우선 선점): %v\nstdout:\n%s", d1, out)
	}
	if l := landOnRows(t); len(l) != 1 || !strings.HasPrefix(l[0], "v1(") {
		t.Fatalf("일지 착지 실행에 v1 기록 기대: %q", l)
	}
	if strings.Contains(out, "착지가 검증을 건너뛴다") {
		t.Fatalf("NoKey 추측 통과에 거짓 안내(착지가 검증을 건너뛴다)가 찍혔다:\n%s", out)
	}
	if w := s.jwhy("a", "착지"); strings.Contains(w, "미리 검증한 판 그대로 착지") {
		t.Fatalf("NoKey 착지 일지에 거짓 건너뛰기 표기가 남았다: %q", w)
	}
}

// ② 실제 열쇠 일치(HERDR_VERIFY_KEY 있음) 추측 통과:
// 기존 그대로 병합기 기계 본체(runLocal)에서 가볍게 검증 건너뛰기 착지(워커 착지 실행 없음).
func TestLandOnKeyedSpecPassStaysLocal(t *testing.T) {
	s, runs := landFx(t)
	t.Setenv("HC_LANE_FRONT_DISPATCH", "1")
	os.WriteFile(s.seed+"/.claude/herdr-verify.sh", []byte("#!/bin/bash\n[ -n \"${HERDR_VERIFY_KEY-}\" ] && { echo testkey-ok; exit 0; }\n[ ! -e bad.txt ]\n"), 0o777)
	s.git(s.seed, "add", "-A")
	s.git(s.seed, "commit", "-qm", "keyed verify script")
	s.git(s.seed, "push", "-q", "origin", "main")

	s.sub(1000000001, "a", false)
	s.round(1)
	d0 := s.dispatched()
	if len(d0) != 1 || d0[0][0] != "v1" {
		t.Fatalf("a 추측 v1 띄움 기대: %v", d0)
	}
	if rc := s.verifyOn(d0[0]); rc != 0 {
		t.Fatalf("a 추측 일꾼 종료 %d", rc)
	}
	vrefs := s.refs(verified.Prefix)
	if len(vrefs) != 1 {
		t.Fatalf("검증 기록 1개 기대: %v", vrefs)
	}
	if msg := s.git(s.seed, "--git-dir="+s.origin, "log", "-1", "--format=%s", vrefs[0]); !strings.Contains(msg, " tool=testkey-ok ") {
		t.Fatalf("열쇠 모드 스크립트 기록은 tool=testkey-ok 이어야: %s", msg)
	}

	out := captureStdout(t, func() { s.round(1) })
	if !s.onMain("a.txt") {
		t.Fatalf("a가 착지돼야 한다\n%s\n%s", out, jdump())
	}
	if r := runs(); len(r) != 0 {
		t.Fatalf("열쇠 일치 추측 통과는 병합기 본체에서 가볍게 착지해야(워커 실행 없음): %v\nstdout:\n%s", r, out)
	}
	if got := strings.Join(s.lines(s.landlog), " "); got != "fast|a" {
		t.Fatalf("열쇠 일치 추측 통과는 fast|a 여야: %q", got)
	}
	if l := landOnRows(t); len(l) != 0 {
		t.Fatalf("열쇠 일치 가벼운 착지는 착지 실행 일지 줄이 없어야: %q", l)
	}
	if !strings.Contains(out, "착지가 검증을 건너뛴다") {
		t.Fatalf("열쇠 일치 추측 통과 로그에 건너뛰기 안내가 있어야:\n%s", out)
	}
}
