package main

// ht-stop-first-gaps 틈 ②(2026-12-03 감사 code L-1): 닫은 직후 바깥 clean이 쥔 프로세스에 거의 늘 걸리는데(12-02 56번 가운데 48번) laneClean이 clean 출력의
// 첫 줄만 남겨 누가 쥐었는지 closed.log·화면에 없었다. 쥔 프로세스 줄(pid·명령 이름·경로 — 인자 전체는 아님)을 그 줄에 싣고, 몇 번째 시도인지
// (HC_LANE_CLEAN_TRY — 첫 held는 운영 기록 info, tests/hclane clean-selflane)를 clean에 넘긴다

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"herdr-tools/internal/holders"
)

func TestStopFirstGapsHeldWhoInLog(t *testing.T) {
	log := sfTasks(t)
	held := result{rc: 75, errs: "hc-lane clean: 지우기 직전 이 폴더를 쥔 프로세스가 있다(터미널을 닫았으면 끝나기를 기다렸다 다시): /w/repo.wt/sg-h\n" +
		"    그 폴더를 쥔 프로세스 1개: pid 4242 codegraph /w/repo.wt/sg-h/.codegraph/x.db\n" +
		"hc-lane clean: 아무것도 지우지 않았다. 원인을 고친 뒤 같은 명령을 다시 돌린다(폴더를 rm -rf로 직접 지우지 않는다)\n",
		out: `{"clean":"held","reason":"…"}` + "\n"}
	f := &sfFake{cleans: []result{held, cleanDone}}
	stopFirstClean("t5", "sg-h", "t5@1", "/w/repo", "sg-h", "/w/repo.wt/sg-h", 1, f.run)
	b := read(t, log)
	if !strings.Contains(b, "작업 트리 정리 다음 바퀴(hc-lane clean sg-h) — hc-lane clean: 지우기 직전") ||
		!strings.Contains(b, " — 그 폴더를 쥔 프로세스 1개: pid 4242 codegraph /w/repo.wt/sg-h/.codegraph/x.db\t") {
		t.Fatalf("closed.log 그 줄에 누가 쥐었는지(pid·명령 이름·경로)가 없다:\n%s", b)
	}
	if p := pendingCleans(log); len(p) != 1 || p[0].branch != "sg-h" || p[0].top != "/w/repo.wt/sg-h" {
		t.Fatalf("쥔 프로세스 줄을 실어도 「다음 바퀴」 줄로 읽혀야: %+v", p)
	}
	retryCleans(false, f.run)
	if len(f.called) != 2 || !strings.Contains(strings.Join(f.called[0], " "), " HC_LANE_CLEAN_TRY=1 ") ||
		!strings.Contains(strings.Join(f.called[1], " "), " HC_LANE_CLEAN_TRY=2 ") {
		t.Fatalf("닫은 직후 1, 다음 바퀴 2를 clean에 넘겨야: %v", f.called)
	}
}

// lsof -F cfn: 명령 이름 c 줄(빈칸이 든 이름 포함)이 「pid <pid> <이름> <경로>」로, 부른 쪽 빼기(except)는 pid로. c 줄이 없는 출력(옛 꼴)은 그대로
func TestStopFirstGapsHolderName(t *testing.T) {
	me := strconv.Itoa(os.Getpid())
	out := "p" + me + "\ncgo\nfcwd\nn/\np4242\ncCodeGraph Helper\nfcwd\nn/w/x/.codegraph\nf7\nn/w/x/a.db\np77\nfcwd\nn/w/x\n"
	list := func() map[string][]string { return holders.Parse(out) }
	why, unk := holders.Check("/w/x", nil, list, 0)
	if unk || why != "그 폴더를 쥔 프로세스 3개: pid 4242 CodeGraph Helper /w/x/.codegraph, pid 4242 CodeGraph Helper /w/x/a.db, pid 77 /w/x" {
		t.Fatalf("이름: %q %v", why, unk)
	}
	if why, _ := holders.Check("/w/x", map[string]bool{"4242": true, "77": true}, list, 0); why != "" {
		t.Fatalf("이름이 붙어도 pid로 빼야: %q", why)
	}
	if holders.Parse("p"+me+"\ncgo\nfcwd\nn/\nx?\n") != nil {
		t.Fatal("요청 안 한 필드를 받음")
	}
}
