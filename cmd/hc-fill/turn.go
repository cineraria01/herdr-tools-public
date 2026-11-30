package main

// 띄울 차례(ht-skew-in-turn, 2026-11-29 — 선행이 아직 도는 중이라 바퀴가 세운 줄을 부하 치우침이 「옮길 수 있는 줄」로 세어 같은 항목이
// 하루 다섯 번 갔다): 선행 있는 대기 줄 가운데 이번 바퀴 띄우기(waitRow)의 선행 판정이 띄울 차례로 본 줄 — afterOK 0, 또는 1이고 쌓아
// 띄움(stackPick), 또는 먼저 띄움(earlyRows가 선행 대기 줄·상한 거름을 지나 띄우려는 새 줄) — 을 <DATA>/turn.tsv(레인 · 줄 ID)에 적는다. advise·치우침 사건은 adviseWait가 이것만 읽는다(선행 판정을 따로 하지 않는다).
// 기록에 없음(아직·판정 못 함·바퀴가 선행 판정까지 안 감)·옛 기록은 띄울 차례가 아니다 — 모름은 세지 않고 다음 바퀴에 본다.
// 먼저 띄움 줄은 3칸 「먼저」(ht-advise-one-why): 선행이 아직이라 겹침에 걸리면 겹침을 풀어도 선행을 기다리는 줄이다 — advise는 「풀 수 있는
// 대기」를 내지 않는다(opsstate.Wait.Why). 치우침에서는 띄울 차례 그대로. 3칸 없는 옛 기록은 보통 차례

import (
	"fmt"
	"os"
	"time"
)

var TURNNOW []Row // 이번 바퀴 waitRow가 선행을 지나 띄울 차례로 본 줄(레인 · 줄 ID · 먼저 띄움이면 「먼저」)

// turnSave: 이번 바퀴의 TURNNOW를 turn.tsv에(launchRows 끝, dry-run은 안 씀)
func turnSave() {
	if err := writeAtomic(DATA+"/turn.tsv", rowsText(TURNNOW)); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
	}
}

// inTurn <레인> <줄 ID>: 마지막 바퀴가 그 줄을 선행을 지나 띄울 차례로 봤나, 그 차례가 먼저 띄움(선행 아직)인가.
// 옛 기록(pinStale 넘게 안 씀 — 바퀴가 멈춤)은 안 본다
func inTurn(name, rid string) (in, early bool) {
	p := DATA + "/turn.tsv"
	if fi, err := os.Stat(p); err != nil || time.Since(fi.ModTime()) > pinStale*time.Second {
		return false, false
	}
	for _, r := range readRows(p) {
		if r.NF() >= tnRID && r.F(tnLane) == name && r.F(tnRID) == rid {
			return true, r.F(tnEarly) == "먼저"
		}
	}
	return false, false
}
