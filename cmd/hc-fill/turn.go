package main

// 띄울 차례(ht-skew-in-turn, 2026-11-29 — 선행이 아직 도는 중이라 바퀴가 세운 줄을 부하 치우침이 「옮길 수 있는 줄」로 세어 같은 항목이
// 하루 다섯 번 갔다): 선행 있는 대기 줄 가운데 이번 바퀴 띄우기(waitRow)의 선행 판정이 띄울 차례로 본 줄 — afterOK 0, 또는 1이고 쌓아
// 띄움(stackPick), 또는 먼저 띄움(earlyRows가 선행 대기 줄·상한 거름을 지나 띄우려는 새 줄) — 을 <DATA>/turn.tsv(레인 · 줄 ID)에 적는다. advise·치우침 사건은 adviseWait가 이것만 읽는다(선행 판정을 따로 하지 않는다).
// 기록에 없음(아직·판정 못 함·바퀴가 선행 판정까지 안 감)·옛 기록은 띄울 차례가 아니다 — 모름은 세지 않고 다음 바퀴에 본다.
// 먼저 띄움 줄은 3칸 「먼저」(ht-advise-one-why): 선행이 아직이라 겹침에 걸리면 겹침을 풀어도 선행을 기다리는 줄이다 — advise는 「풀 수 있는
// 대기」를 내지 않는다(opsstate.Wait.Why). 치우침에서는 띄울 차례 그대로. 3칸 없는 옛 기록은 보통 차례
//
// 까닭 나이(ht-wait-age-escalate, 2026-11-30): 같은 바퀴 끝에 대기 줄마다 안 띄운 까닭 종류(opsstate.Wait.AgeKind)와 그 종류를 처음 본
// 초를 <DATA>/whysince.tsv에 적는다 — 앞 레인이 바뀌어도 종류가 같으면 처음 본 초를 그대로 둔다(사슬 전체 나이). 손댈 것의 단계와
// 상태 한 장 queue.waits가 이것을 읽는다

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/opsstate"
)

var TURNNOW []Row // 이번 바퀴 waitRow가 선행을 지나 띄울 차례로 본 줄(레인 · 줄 ID · 먼저 띄움이면 「먼저」)

// turnSave: 이번 바퀴의 TURNNOW를 turn.tsv에, 그 판정으로 까닭 나이를 whysince.tsv에(launchRows 끝, dry-run은 안 씀)
func turnSave() {
	if err := writeAtomic(DATA+"/turn.tsv", rowsText(TURNNOW)); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
	}
	whySave(time.Now())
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

// whySave <지금>: 대기 줄마다 「레인 줄ID 까닭종류 처음 본 초」 — 지난 기록의 같은 줄·같은 종류면 처음 본 초를 잇고, 아니면 지금.
// 대기열을 떠난 줄은 버린다
func whySave(now time.Time) {
	prev := map[string]string{}
	for _, r := range readRows(DATA + "/whysince.tsv") {
		prev[r.F(wsLane)+"\t"+r.F(wsRID)+"\t"+r.F(wsKind)] = r.F(wsSince)
	}
	var o []Row
	for _, r := range qRows() {
		if r.F(qState) != "wait" || strings.HasPrefix(r.F(qAudit), "audit=") {
			continue
		}
		k := adviseWait(r, now).AgeKind()
		since, ok := prev[r.F(qName)+"\t"+r.F(qRID)+"\t"+k]
		if !ok || !isDigits(since) {
			since = strconv.FormatInt(now.Unix(), 10)
		}
		o = append(o, Row{r.F(qName), r.F(qRID), k, since})
	}
	if err := writeAtomic(DATA+"/whysince.tsv", rowsText(o)); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
	}
}

// whyAge <레인> <줄 ID> <까닭 종류> <지금>: 그 줄이 그 종류로 기다린 초(whysince.tsv — 다른 종류·기록 없음·미래 시각은 nil)
func whyAge(name, rid, kind string, now time.Time) *int {
	for _, r := range readRows(DATA + "/whysince.tsv") {
		if r.F(wsLane) == name && r.F(wsRID) == rid && r.F(wsKind) == kind {
			if t, err := strconv.ParseInt(r.F(wsSince), 10, 64); err == nil && now.Unix() >= t {
				return ptrI(int(now.Unix() - t))
			}
		}
	}
	return nil
}

// waitAge <목록> <대기열 줄> <그 줄의 까닭>: 까닭 나이가 기록된 줄이면 상태 한 장 queue.waits에 한 줄 더한다
func waitAge(o []opsstate.Waiting, r Row, w opsstate.Wait) []opsstate.Waiting {
	if w.WhyS == nil {
		return o
	}
	x := opsstate.Waiting{Lane: w.Lane, Why: stateWaitWhy(r), WhyKind: w.AgeKind(), WhyS: w.WhyS}
	if w.AgeS != nil {
		x.AgeS = *w.AgeS
	}
	return append(o, x)
}
