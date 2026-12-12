package main

// clean의 「쓰는 쪽 0」 관문 가운데 쥔 프로세스(2026-12-02 ht-lane-stop-first) — 살아 있는 터미널은 termGate(clean.go)

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/holders"
	"herdr-tools/internal/oplog"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/tri"
)

// holdGate: 지우기 직전 그 폴더를 cwd·열린 파일로 쥔 프로세스가 없음을 확정한다 — 터미널을 닫아도 그 자식(CodeGraph serve --mcp·세션 훅)이 잠깐
// 더 살아 지우는 사이·뒤에 그 자리에 쓴다(12-01 반쯤 지워짐, 12-02 빈 .codegraph 되살아남). 판정은 internal/holders 하나(hc-sweep과 같다):
// 이 기계면 바로(lsof 한 번 — 이 clean과 그 부모(사람 셸)는 뺀다), 다른 기계(--on)면 그 기계의 hc-sweep --holders. 있거나 모르면(lsof 실패·
// 옛 판 hc-sweep) 지우지 않고 종료 75(stopHeld)
func holdGate(when string) {
	why, st, r := holdFind()
	switch {
	case st == tri.No:
		return
	case st == tri.Yes:
		stopHeldBy(when+"이 폴더를 쥔 프로세스가 있다(터미널을 닫았으면 끝나기를 기다렸다 다시): "+wt, why)
	case on == "":
		stopHeld(when+"이 폴더를 쥔 프로세스를 확인하지 못했다: "+wt, why)
	}
	stopHeld(fmt.Sprintf("%s이 폴더를 쥔 프로세스를 확인하지 못했다(%s의 hc-sweep --holders 종료 %d): %s", when, on, r, wt), why)
}

// holdFind: 작업 트리 wt를 쥔 프로세스 — 없음(tri.No)·있음(tri.Yes, why = 누가)·모름(tri.Unknown, why = 까닭·출력, r = --on의 hc-sweep 종료 코드).
// 판정은 holdGate(clean)와 gc가 함께 쓴다(ht-audit-fix-1212 K2 — gc는 이 확인 없이 worktree remove --force 했다)
func holdFind() (why string, st tri.State, r int) {
	if on == "" {
		limit, _ := holders.Limit(cfg("sweep.lsof_secs", "60")) // hc-sweep과 같은 손잡이(맞지 않는 값이면 60초)
		list := func() map[string][]string {
			// lsof는 / 에서 띄운다 — 이 clean을 작업 트리 안에서 불렀으면 lsof 자신이 그 cwd를 물려받아 「쥔 프로세스」로 보인다
			c := exec.Command(holders.Path(), holders.Args()...)
			c.Dir = "/"
			b, err := proc.OutputMax(c, limit) // 상한이면 출력 없이 실패 — 모름
			if err != nil {
				return nil
			}
			return holders.Parse(string(b))
		}
		except := map[string]bool{strconv.Itoa(os.Getpid()): true, strconv.Itoa(os.Getppid()): true}
		why, unknown := holders.Check(wt, except, list, 2*time.Second)
		switch {
		case why == "":
			return "", tri.No, 0
		case unknown:
			return why, tri.Unknown, 0
		}
		return why, tri.Yes, 0
	}
	out, r := xoutQ("hc-sweep", "--holders", wt)
	switch r {
	case 0:
		return "", tri.No, 0
	case 1:
		return out, tri.Yes, 1
	}
	return out, tri.Unknown, r
}

// heldInfo: 이 held가 운영 기록 info인가(stopHeldBy가 정한다 — stopAs가 본다)
var heldInfo bool

// stopHeldBy: 쥔 프로세스가 있어 멈춤(stopHeld) — hc-sweep이 터미널을 닫은 직후 부른 첫 바깥 clean(HC_LANE_CLEAN_TRY=1)이면 그 글을 heldNote로.
// 쥔 프로세스를 확인하지 못함(lsof 실패·옛 판 hc-sweep)·쓰는 터미널 남음(termGate)은 정상 흐름이 아니라 첫 번째도 warn(감사 atpfgvk 낮음 2)
func stopHeldBy(msg, detail string) {
	heldInfo = os.Getenv("HC_LANE_CLEAN_TRY") == "1"
	stopHeld(msg, detail)
}

// heldNote: errf와 같은 출력이되 운영 기록 종류가 info — stopHeldBy의 첫 held 글.
// 닫힌 세션의 자식이 몇 초~1분 더 살아 거의 늘 걸리고(12-02 56번 가운데 48번) 다음 바퀴에 지워진다 — ops.tsv warn의 절반이 이 줄이었다
// (ht-stop-first-gaps). 두 번째부터(다음 바퀴에도 쥠)는 errf 그대로 warn
func heldNote(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	fmt.Fprint(os.Stderr, msg)
	oplog.Log("hc-lane", "", oplog.Info, -1, strings.TrimSuffix(msg, "\n"))
}
