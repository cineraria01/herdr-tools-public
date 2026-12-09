package main

import (
	"strings"
	"testing"
	"time"
)

// 결함 aba3fa3e: 거짓 죽음(원격 목록 일시 누락)에서 살아 있는 에이전트로 돌아와 rowEndTick이 끝 칸 「죽음」만 지우고 revive.tsv의 그 (레인, 줄 ID,
// 주소) 「죽음」·「알림」은 남았다 — 다음 바퀴에 목록이 또 비면 끝 칸이 바로 「죽음」으로 되살아 깜빡이고(rowEndJudge가 그 기록을 본다), 같은 주소의
// 실제 죽음은 「알림」이 이미 있어(그리고 같은 사건 키 hf:<레인>:dead:<주소>가 이미 있어) 지휘에 가지 않았다
func TestRowEndFalseDeadClearsLedger(t *testing.T) {
	k := rvFx(t)
	now := time.Now()
	ol := LOCAL
	t.Cleanup(func() { LOCAL = ol })
	LOCAL = "m"
	r := qRows()[0]
	dead := rowEndSet(r, rowEndV{endDead, now.Unix() - 600, "-"})
	k.wr("queue.tsv", dead.Line()+"\n")
	at := itoa(now.Unix() - 600)
	k.wr("revive.tsv", "w1\tr1\tm/w1\t죽음\t-\t"+at+"\t-\n"+"w1\tr1\tm/w1\t알림\t-\t"+at+"\t-\n"+
		"w9\tr9\tm/w9\t알림\t-\t"+at+"\t-\n") // 남의 줄은 그대로
	CONN = []string{"m"}

	// 거짓 죽음 복구: 터미널이 살아 있는 에이전트로 보인다
	TERMS = []Term{{"m", "m/w1", "claude-code", "w1", "working", DATA + "/repo.wt/w1"}}
	rowEndRun(t)
	if _, ok := rowEnd(qRows()[0]); ok {
		t.Fatalf("끝 칸 지움: %q", qRows()[0].Line())
	}
	led := readRows(rvFile())
	if rvHas(led, "w1", "r1", "m/w1", "죽음") || rvHas(led, "w1", "r1", "m/w1", "알림") {
		t.Fatalf("복구 뒤 그 실행의 죽음·알림 기록이 남았다:\n%s", rowsText(led))
	}
	if !rvHas(led, "w9", "r9", "m/w9", "알림") || !rvHas(led, "w1", "r1", "m/w1", "복구") {
		t.Fatalf("남의 기록은 그대로, 복구 한 줄:\n%s", rowsText(led))
	}

	// 다음 바퀴 목록이 또 빔(일시 누락) — 끝 칸이 바로 「죽음」으로 되살지 않는다
	TERMS = nil
	rowEndRun(t)
	if e, ok := rowEnd(qRows()[0]); ok && e.Kind == endDead {
		t.Fatalf("복구한 줄이 기록만으로 다시 죽음: %q", qRows()[0].Line())
	}

	// 실제 죽음(hc get not_found): 다시 적고 막힘을 새 사건 키로 한 번
	k.wr("seen.tsv", "m\tw1\tm/w1\n")
	deadTick()
	led = readRows(rvFile())
	if !rvHas(led, "w1", "r1", "m/w1", "죽음") || !rvHas(led, "w1", "r1", "m/w1", "알림") {
		t.Fatalf("실제 죽음을 적고 알림:\n%s\n%s", rowsText(led), k.read("lane.log"))
	}
	lg := k.read("lane.log")
	if strings.Count(lg, "report 막힘") != 1 || !strings.Contains(lg, "--key hf:w1:dead:m/w1:r1") {
		t.Fatalf("막힘 한 번, 복구 뒤 새 키(…:r1):\n%s", lg)
	}
}
