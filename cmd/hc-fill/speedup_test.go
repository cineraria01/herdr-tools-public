package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditBlockHighAndFollowup(t *testing.T) {
	d := t.TempDir()
	oldConf, oldData, oldLines := CONF, DATA, confLines
	defer func() { CONF, DATA, confLines = oldConf, oldData, oldLines }()
	CONF, DATA = filepath.Join(d, "hc-fill.tsv"), d
	// 기본(med): 높음 0·중간 1은 차단
	confLines = []string{"local\tm"}
	if auditPassed("proj", "0", "1") {
		t.Fatal("기본(med)은 중간 1을 통과시키면 안 됨")
	}
	if !auditPassed("proj", "0", "0") {
		t.Fatal("기본(med)은 높음 0·중간 0을 통과시켜야")
	}
	// audit_block=high여도 lows가 꺼진 프로젝트는 기본(med)처럼 중간에서 막아야 함
	confLines = []string{"local\tm", "audit_block\thigh"}
	if auditPassed("proj", "0", "1") {
		t.Fatal("lows가 없으면 audit_block=high여도 중간 1을 통과시키면 안 됨")
	}
	if !auditPassed("proj", "0", "0") {
		t.Fatal("lows가 없어도 높음 0·중간 0은 통과시켜야")
	}
	if flOff := auditFollowupFlag("proj", "hml=0.2.1", "2", "1"); strings.Contains(flOff, "meds=") || !strings.Contains(flOff, "lows=1") {
		t.Fatalf("lows가 꺼진 프로젝트는 meds 없이 lows=1만 남겨야, 실제: %s", flOff)
	}
	// 다른 프로젝트만 lows가 켜진 경우에도 proj는 차단, other는 통과
	confLines = []string{"local\tm", "audit_block\thigh", "lows\tother"}
	if auditPassed("proj", "0", "1") {
		t.Fatal("다른 프로젝트만 lows가 켜져 있으면 proj의 중간 1은 차단해야")
	}
	if !auditPassed("other", "0", "1") {
		t.Fatal("lows가 켜진 other는 audit_block=high에서 중간 1을 통과시켜야")
	}
	// audit_block=high + lows 켜진 프로젝트: 높음 0·중간 2는 통과, 높음 1은 차단
	confLines = []string{"local\tm", "audit_block\thigh", "lows\tproj"}
	if !auditPassed("proj", "0", "2") {
		t.Fatal("audit_block=high+lows는 높음 0·중간 2를 통과시켜야")
	}
	if auditPassed("proj", "1", "0") {
		t.Fatal("audit_block=high+lows도 높음 1은 차단해야")
	}
	fl := auditFollowupFlag("proj", "hml=0.2.1", "2", "1")
	if !strings.Contains(fl, "lows=3") || !strings.Contains(fl, "meds=2") {
		t.Fatalf("audit_block=high+lows 후속 플래그 기대 lows=3,meds=2, 실제: %s", fl)
	}
	// lows * + 프로젝트별 audit_block@proj=med 덮어쓰기
	confLines = []string{"local\tm", "audit_block\thigh", "lows\t*"}
	if !auditPassed("proj", "0", "1") {
		t.Fatal("lows *이면 audit_block=high가 중간 1을 통과시켜야")
	}
	confLines = []string{"local\tm", "audit_block\thigh", "audit_block@proj\tmed", "lows\t*"}
	if auditPassed("proj", "0", "1") {
		t.Fatal("audit_block@proj=med는 lows *이어도 중간 1을 차단해야")
	}
	rep := "### [중간] 1. 첫째\n내용1\n\n### [낮음] 1. 둘째\n내용2\n"
	if got := followupItems(rep, false); len(got) != 1 {
		t.Fatalf("낮음만 1개 기대, 실제 %d", len(got))
	}
	if got := followupItems(rep, true); len(got) != 2 {
		t.Fatalf("중간+낮음 2개 기대, 실제 %d", len(got))
	}
}

func TestPRHumanSkipAutoAndStackOverNoEarly(t *testing.T) {
	d := t.TempDir()
	oldConf, oldData, oldQ, oldLines := CONF, DATA, Q, confLines
	defer func() { CONF, DATA, Q, confLines = oldConf, oldData, oldQ, oldLines }()
	CONF, DATA, Q = filepath.Join(d, "hc-fill.tsv"), d, filepath.Join(d, "queue.tsv")
	confLines = []string{"local\tm", "pr_human_skip_auto\t1", "stack\tproj", "stack_over_no_early\t1"}
	qline := "l1\tproj\t/tmp/b.md\t-\t-\tup\tm\tm/t1\t-\t2026-12-06T03:00\t-\tc1\thigh\tno-early\tauto\t-\tr1\n"
	if err := os.WriteFile(Q, []byte(qline), 0o644); err != nil {
		t.Fatal(err)
	}
	if !prHumanSkipAuto("l1", "리뷰(헤드 abc1234567) 높음 0건·중간 1건") {
		t.Fatal("자동 감사 레인의 리뷰(헤드 ...) 자동 댓글은 건너뛰어야")
	}
	if prHumanSkipAuto("l1", "여기 버튼 위치만 왼쪽으로 옮겨주세요") {
		t.Fatal("진짜 사람 리뷰 댓글은 건너뛰면 안 됨")
	}
	r := qrow("l1")
	if !stackRowOK(r) {
		t.Fatal("stack_over_no_early=1이면 no-early 줄도 stack 허용해야")
	}
	if stackRowOK(setMode(r, mNoStack)) {
		t.Fatal("no-stack 줄은 stack_over_no_early=1이어도 stack 금지해야")
	}
}

func TestBundleTickAndWakeSleep(t *testing.T) {
	d := t.TempDir()
	oldConf, oldData, oldQ, oldDry := CONF, DATA, Q, dry
	defer func() { CONF, DATA, Q, dry = oldConf, oldData, oldQ, oldDry }()
	CONF, DATA, Q, dry = filepath.Join(d, "hc-fill.tsv"), d, filepath.Join(d, "queue.tsv"), false
	if err := os.WriteFile(CONF, []byte("local\tm\nrest_min\t0\nwatch_every\t15\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := watchSec(60); got != 15 {
		t.Fatalf("watchSec 기대 15, 실제 %d", got)
	}
	start := time.Now()
	go func() {
		time.Sleep(150 * time.Millisecond)
		wakeTouch()
	}()
	watchSleep(5*time.Second, start, 0)
	if time.Since(start) > 2500*time.Millisecond {
		t.Fatalf("wakeTouch가 watchSleep을 일찍 깨워야(걸림 %v)", time.Since(start))
	}
	if err := bundlePut("b1", "featx"); err != nil {
		t.Fatal(err)
	}
	if err := bundlePut("b2", "featx"); err != nil {
		t.Fatal(err)
	}
	qrows := strings.Join([]string{
		"b1\tproj\t/tmp/1.md\t-\t-\tup\tm\tm/t1\t-\t2026-12-06T03:00\t-\t-\thigh\t-\tno-audit\t-\tr1\t-\t착지\t1796500000\taaa11111",
		"b2\tproj\t/tmp/2.md\tb1\t-\tup\tm\tm/t2\t-\t2026-12-06T03:00\t-\t-\thigh\t-\tno-audit\t-\tr2\t-\t착지\t1796500100\tbbb22222",
	}, "\n") + "\n"
	if err := os.WriteFile(Q, []byte(qrows), 0o644); err != nil {
		t.Fatal(err)
	}
	if !bundlePredLanded("b2", "b1") {
		t.Fatal("같은 번들의 착지 선행은 bundlePredLanded=true여야")
	}
	bundleTick()
	fin := qrow("bundle-featx")
	if fin == nil || fin.F(qState) != "wait" || fin.F(qProj) != "proj" {
		t.Fatalf("모든 하위 착지 뒤 bundle-featx가 대기열에 자동 투입돼야: %v", fin)
	}
}
