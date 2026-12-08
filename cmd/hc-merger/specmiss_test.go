//go:build !windows

package main

// ht-spec-miss-alert(2026-12-02): 맨 앞 추측 실패로 직접 검증하는 바퀴는 내장 착지 길(「추측 실패」)·착지 스크립트 길(「옆으로 뺌」) 모두
// 같은 한 곳(missNote)에서 일지 「추측 실패 기록」 줄에 첫 실패 시험을 남기고, 일지 요약(histOf)의 spec_miss가 착지와 이어 센다.
// 고치기 전 코드: 그 줄이 없어 첫 실패 시험이 hc-fill이 읽는 어디에도 없었다(spec-fail 참조는 원격에만, 다시 띄우면 지워짐).
// 틀은 specrun_test.go(specFx)·frontsteady_test.go(scriptPar)

import (
	"os"
	"strings"
	"testing"

	"herdr-tools/internal/mergerstate"
)

// hist: 이 기계 일지 전체로 일지 요약(시험 일지는 이 병합기 것뿐)
func hist(t *testing.T) *mergerstate.Hist {
	t.Helper()
	b, err := os.ReadFile(gEvdir + "/merger-journal.tsv")
	if err != nil {
		t.Fatal(err)
	}
	return histOf(strings.Split(strings.TrimSpace(string(b)), "\n"), whyN)
}

// flakyFx: 검증 스크립트가 환경 FLAKY의 파일이 있으면 시험 실패(추측만 진다 — 가짜 착지는 bad.txt만 본다: 추측과 착지 검증의
// 환경이 다른 꼴). 그 파일 경로
func flakyFx(t *testing.T) (*sfx, string) {
	s := specFx(t)
	fl := s.dir + "/flaky"
	t.Setenv("FLAKY", fl)
	os.WriteFile(s.seed+"/.claude/herdr-verify.sh", []byte("#!/bin/bash\n[ -n \"${HERDR_VERIFY_KEY-}\" ] && { echo testkey; exit 0; }\nif [ -e bad.txt ] || [ -e \"$FLAKY\" ]; then echo '--- FAIL: TestFlaky (0.00s)'; exit 1; fi\n"), 0o777)
	s.git(s.seed, "add", "-A")
	s.git(s.seed, "commit", "-qm", "flaky verify")
	s.git(s.seed, "push", "-q", "origin", "main")
	os.WriteFile(fl, nil, 0o666)
	old, _ := os.ReadFile(gSelf) // 기록으로 건너뛰면 진짜 검증 스크립트처럼 「건너뜀 검증」 한 줄(skipFx와 같은 꼴)
	os.WriteFile(gSelf, []byte(strings.Replace(string(old), "echo \"fast|$HC_LANE\" >>\"$LANDLOG\"\n",
		"echo \"fast|$HC_LANE\" >>\"$LANDLOG\"\n    echo \"건너뜀 검증 — 이 트리($t)는 이미 통과(refs/herdr/verified)\"\n", 1)), 0o777)
	return s, fl
}

// missLand: 레인 하나를 추측 실패 → 직접 통과로 착지시킨다(한가한 검증 기계가 없어 한 번 더 확인 없이)
func (s *sfx) missLand(sec int, lane string) {
	s.t.Helper()
	s.sub(sec, lane, false)
	n0 := len(s.dispatched())
	s.round(1)
	d := s.dispatched()[n0:]
	if len(d) != 1 || s.verifyOn(d[0]) != 0 || !s.has(specFails+d[0][1]) {
		s.t.Fatalf("%s 추측 실패 기록: %v\n%s", lane, d, jdump())
	}
	s.idle("v1", verifyBusy)
	s.idle("v2", verifyBusy)
	s.round(1)
	s.idle("v1", "load=0.00 cpus=8 verifies=0")
	s.idle("v2", "load=0.00 cpus=8 verifies=0")
}

// 내장 착지 길: 추측 실패 → 직접 통과 두 번 → 일지 줄 레인마다 한 번(첫 실패 시험), 요약 run 2
func TestSpecMissBuiltinPath(t *testing.T) {
	s, fl := flakyFx(t)
	s.missLand(1000000001, "a")
	s.missLand(1000000002, "b")
	if got := strings.Join(s.lines(s.landlog), " "); got != "verify|a verify|b" {
		t.Fatalf("직접 검증으로 착지: %q\n%s", got, jdump())
	}
	for _, l := range []string{"a", "b"} {
		if w := s.jwhy(l, "착지"); w != "병합기 착지, 직접 검증(추측 실패)" {
			t.Fatalf("%s 착지 까닭: %q", l, w)
		}
	}
	rows := jrows(t, mergerstate.SpecMissTag)
	if len(rows) != 2 || rows[0][2] != "a" || rows[1][2] != "b" || !strings.Contains(rows[0][11], "첫 실패 「--- FAIL: TestFlaky (0.00s)」") {
		t.Fatalf("추측 실패 기록 줄(레인마다 한 번):\n%s", jdump())
	}
	h := hist(t)
	if h.SpecMiss == nil || h.SpecMiss.Run != 2 || strings.Join(h.SpecMiss.Tests, "|") != "--- FAIL: TestFlaky (0.00s)|--- FAIL: TestFlaky (0.00s)" {
		t.Fatalf("요약 spec_miss: %+v", h.SpecMiss)
	}
	// 추측이 통과한 착지 한 번이면 풀린다
	os.Remove(fl)
	s.sub(1000000003, "c", false)
	s.round(1)
	d := s.dispatched()
	s.verifyOn(d[len(d)-1])
	s.round(1)
	if got := s.lines(s.landlog); got[len(got)-1] != "fast|c" {
		t.Fatalf("c 기록으로 착지: %v\n%s", got, jdump())
	}
	if h := hist(t); h.SpecMiss == nil || h.SpecMiss.Run != 0 {
		t.Fatalf("추측 통과 뒤 풀림: %+v", h.SpecMiss)
	}
}

// 착지 스크립트 길: 추측 시험 실패 → 옆으로 뺌 → 착지 스크립트 통과 — 같은 일지 줄(같은 한 곳)
func TestSpecMissScriptPath(t *testing.T) {
	s := scriptPar(t, 2)
	s.sub2(1000000001, "a", "", "", "flaky.txt", "a\n", false)
	s.round(1)
	d := s.dispatched()
	if len(d) != 1 || s.verifyOn(d[0]) != 0 || !s.has(specFails+d[0][1]) {
		t.Fatalf("추측 실패 기록: %v", d)
	}
	s.round(1)
	s.round(1) // 착지가 다음 바퀴로 밀려도 같은 추측의 줄은 한 번(missnote)
	if w := s.jwhy("a", "착지"); w != "병합기 착지, 직접 검증(옆으로 뺌)" {
		t.Fatalf("착지 까닭: %q\n%s", w, jdump())
	}
	rows := jrows(t, mergerstate.SpecMissTag)
	if len(rows) != 1 || rows[0][2] != "a" || !strings.Contains(rows[0][11], "첫 실패 「--- FAIL: TestBad (0.00s)」") {
		t.Fatalf("추측 실패 기록 줄:\n%s", jdump())
	}
	if h := hist(t); h.SpecMiss == nil || h.SpecMiss.Run != 1 || h.SpecMiss.Lanes[0] != "a" {
		t.Fatalf("요약 spec_miss: %+v", h.SpecMiss)
	}
}
