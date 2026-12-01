package main

// clean의 「쓰는 쪽 0」 관문 가운데 쥔 프로세스(2026-12-02 ht-lane-stop-first) — 살아 있는 터미널은 termGate(clean.go)

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"

	"herdr-tools/internal/holders"
	"herdr-tools/internal/proc"
)

// holdGate: 지우기 직전 그 폴더를 cwd·열린 파일로 쥔 프로세스가 없음을 확정한다 — 터미널을 닫아도 그 자식(CodeGraph serve --mcp·세션 훅)이 잠깐
// 더 살아 지우는 사이·뒤에 그 자리에 쓴다(12-01 반쯤 지워짐, 12-02 빈 .codegraph 되살아남). 판정은 internal/holders 하나(hc-sweep과 같다):
// 이 기계면 바로(lsof 한 번 — 이 clean과 그 부모(사람 셸)는 뺀다), 다른 기계(--on)면 그 기계의 hc-sweep --holders. 있거나 모르면(lsof 실패·
// 옛 판 hc-sweep) 지우지 않고 종료 75(stopHeld)
func holdGate(when string) {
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
			return
		case unknown:
			stopHeld(when+"이 폴더를 쥔 프로세스를 확인하지 못했다: "+wt, why)
		}
		stopHeld(when+"이 폴더를 쥔 프로세스가 있다(터미널을 닫았으면 끝나기를 기다렸다 다시): "+wt, why)
	}
	out, r := xoutQ("hc-sweep", "--holders", wt)
	switch r {
	case 0:
		return
	case 1:
		stopHeld(when+"이 폴더를 쥔 프로세스가 있다(터미널을 닫았으면 끝나기를 기다렸다 다시): "+wt, out)
	}
	stopHeld(fmt.Sprintf("%s이 폴더를 쥔 프로세스를 확인하지 못했다(%s의 hc-sweep --holders 종료 %d): %s", when, on, r, wt), out)
}
