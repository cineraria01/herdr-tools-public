package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/journal"
)

// 제어 기계가 따로면(설정 local이 hc machine ls의 원격 기계) 일지는 그 기계로 — 넘긴 뒤 배포가 지휘 기계 일지에만 남아 hc-fill journal·
// 상태 「최근 조치」에 안 보였다(ht-ctl-smalls). 가짜 hc가 받은 입력·인자를 적고, FAKE_OUT·FAKE_RC로 답한다
func TestJotToControl(t *testing.T) {
	d := t.TempDir()
	bin, local := filepath.Join(d, "bin"), filepath.Join(d, "local.jsonl")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "hc"), []byte("#!/bin/sh\necho \"$*\" >> \"$FAKE_D/args\"\ncat >> \"$FAKE_D/in\"\nprintf '%s' \"$FAKE_OUT\"\necho 받는쪽알림 >&2\nexit ${FAKE_RC:-0}\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_D", d)
	t.Setenv(journal.Env, local)
	t.Setenv("HC_TERMINAL_ID", "t7")
	t.Setenv("HERDR_SYNC_BY", "")
	oldL, oldC := LOCAL, CTL
	t.Cleanup(func() { LOCAL, CTL = oldL, oldC })
	LOCAL = "mac1"
	lines := func(p string) []string { b, _ := os.ReadFile(p); return splitLines(string(b)) }
	reset := func() {
		for _, f := range []string{local, filepath.Join(d, "in"), filepath.Join(d, "args")} {
			os.Remove(f)
		}
	}
	e := journal.Entry{By: journalBy(), Tool: "herdr-sync", Action: "auto on", Target: "스스로 배포", Result: "됨", Undo: "herdr-sync --auto off"}

	CTL = "ctl1"
	t.Setenv("FAKE_OUT", "적음\n")
	jot(e, false)
	var got journal.Entry
	in := lines(filepath.Join(d, "in"))
	if len(in) != 1 || json.Unmarshal([]byte(in[0]), &got) != nil || got.By != "mac1/t7" || got.Action != "auto on" || len(lines(local)) != 0 ||
		!strings.Contains(strings.Join(lines(filepath.Join(d, "args")), " "), "exec -i --timeout 60 --on ctl1 -- sh -c "+jotSh) {
		t.Fatalf("보냄: 입력 %q 이 기계 %q 인자 %q", in, lines(local), lines(filepath.Join(d, "args")))
	}

	// 받는 쪽이 「적음」을 안 냄(클라이언트의 「제어 기계 아님」 종료 0·옛 판 사용법 종료 2·닿지 않음 1) — 이 기계 일지에
	for _, c := range []struct{ out, rc string }{{"", "0"}, {"사용법\n", "2"}, {"적음\n", "1"}} {
		reset()
		t.Setenv("FAKE_OUT", c.out)
		t.Setenv("FAKE_RC", c.rc)
		jot(e, false)
		if l := lines(local); len(l) != 1 || !strings.Contains(l[0], `"by":"t7"`) {
			t.Fatalf("못 보냄(출력 %q 종료 %s): 이 기계 일지 %q", c.out, c.rc, l)
		}
	}
	t.Setenv("FAKE_RC", "0")

	// 기본(제어 기계 = 이 기계)·신호 처리기는 hc를 부르지 않고 이 기계 일지에
	for _, c := range []struct {
		ctl string
		sig bool
	}{{"", false}, {"ctl1", true}} {
		reset()
		CTL = c.ctl
		jot(e, c.sig)
		if _, err := os.Stat(filepath.Join(d, "args")); err == nil || len(lines(local)) != 1 {
			t.Fatalf("제어 기계 %q 신호 %v: hc를 불렀거나 이 기계 일지 %q", c.ctl, c.sig, lines(local))
		}
	}
}

// ctlOf: 설정 local이 원격 목록의 기계일 때만 그 이름(기본 설치·줄 없음·파일 없음·틀린 줄은 "" — 이 기계)
func TestCtlOf(t *testing.T) {
	d := t.TempDir()
	if ctlOf(d, []string{"ctl1"}) != "" {
		t.Fatal("파일 없음")
	}
	os.WriteFile(filepath.Join(d, "hc-fill.tsv"), []byte("agent claude\nlocal ctl1\n"), 0o644)
	if ctlOf(d, []string{"w1", "ctl1"}) != "ctl1" || ctlOf(d, []string{"w1"}) != "" {
		t.Fatal("local ctl1")
	}
	os.WriteFile(filepath.Join(d, "hc-fill.tsv"), []byte("local a b\n"), 0o644)
	if ctlOf(d, []string{"a"}) != "" {
		t.Fatal("틀린 줄")
	}
}

// 배포의 정체는 (범용 판, 개인 판) 짝 — 개인 설정만 바뀐 배포에 「herdr-sync --at <같은 판>」(아무것도 안 돌아감)을 적었다.
// 되돌리기는 바뀐 쪽으로: 범용 판만 → --at, 개인 판만 → 개인 저장소를 되돌려 보통 배포, 둘 다 → 그 순서로 둘 다, 같음 → -
func TestDeployUndo(t *testing.T) {
	ok := func(c12, conf string) logRow { return logRow{rc: "0", c12: c12, conf: conf} }
	prev := []logRow{ok("aaaaaaaaaaaa", "111111111111"), {rc: "1", c12: "ffffffffffff", conf: "999999999999"}}
	for _, c := range []struct {
		c12, conf string
		picked    []string
		want      string
	}{
		{"bbbbbbbbbbbb", "111111111111", nil, "herdr-sync --at aaaaaaaaaaaa"},
		{"bbbbbbbbbbbb", "111111111111", []string{"w1"}, "herdr-sync --at aaaaaaaaaaaa w1"},
		{"aaaaaaaaaaaa", "222222222222", nil, "개인 저장소를 111111111111로 되돌린 뒤 herdr-sync"},
		{"bbbbbbbbbbbb", "222222222222", []string{"w1"}, "개인 저장소를 111111111111로 되돌린 뒤 herdr-sync w1, 그다음 herdr-sync --at aaaaaaaaaaaa w1"},
		{"aaaaaaaaaaaa", "111111111111", nil, "-"},
		{"aaaaaaaaaaaa", "?", nil, "-"}, // 개인 판 모름(신호로 멈춤) — 짐작하지 않음
	} {
		if got := deployUndo(prev, c.c12, c.conf, c.picked); got != c.want {
			t.Errorf("%s/%s %v: %q, 기대 %q", c.c12, c.conf, c.picked, got, c.want)
		}
	}
	if got := deployUndo(nil, "aaaaaaaaaaaa", "111111111111", nil); got != "-" {
		t.Errorf("앞 성공 배포 없음: %q", got)
	}
	if deploySame("aaaaaaaaaaaa", "111111111111") == deploySame("aaaaaaaaaaaa", "222222222222") {
		t.Error("되풀이 값이 개인 판을 가르지 않음 — 개인 설정만 바뀐 배포에 「N번째」가 붙는다")
	}
}
