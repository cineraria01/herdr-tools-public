package main

import (
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// 재감사 실물 M-1: 착지까지 끝난 줄(대기열 up 그대로)의 터미널이 배경 셸 때문에 안 닫힌다 — run 바퀴가 hang.tsv에 b-live와 그 셸 명령
// 머리를 적고, 상태 한 장 레인이 bg_cmd로 싣고, 손잡이 age_bg_left(기본 60분) 뒤 그 줄 주인 지휘에게 lane-bg-left 한 줄
func TestBgLeftFromHang(t *testing.T) {
	setData(t)
	knobFix(t)
	sh := `/bin/zsh -c source /h/.claude/shell-snapshots/snapshot-zsh-1.sh 2>/dev/null || true && eval 'bfs -S dfs / -maxdepth 6 -type d -path "*herdr-tools/docs/hc-lane" | head' \< /dev/null && pwd -P >| /tmp/x`
	if got := hangCmdHead(sh); got != `bfs -S dfs / -maxdepth 6 -type d -path "*herdr-tools/docs/hc-lane" | head` {
		t.Fatalf("명령 머리: %q", got)
	}
	if hangCmdHead("") != "?" || hangCmdHead("sleep 600") != "sleep 600" {
		t.Fatalf("빈·eval 없는 명령: %q %q", hangCmdHead(""), hangCmdHead("sleep 600"))
	}
	age := 12 * 3600
	// 끝 칸(착지)이 적힌 떠 있는 줄 — 끝은 줄의 끝 칸만 본다(rowend.go)
	q := rowEndSet(Row(strings.Split("ln-done\tapp\t/b.md\t-\t-\tup\tbox\tbox/t15\t-\t1\t-\tbox/coord\tnormal\t-\t-\tauto\tr1", "\t")),
		rowEndV{endLanded, time.Now().Unix() - int64(age), "c718b210"})
	ehPut(t, Q, q.Line()+"\n", 0o644)
	end, ok := rowEnd(q)
	if !ok || !end.Done() {
		t.Fatalf("끝 칸: %+v %v", end, ok)
	}
	ehPut(t, DATA+"/hang.tsv", "ln-done\tbox/t15\tb-live\t1\t-\t"+hangCmdHead(sh)+"\nold\tt2\tb-live\t1\t-\n", 0o644)
	if hangBgCmd("old", "t2") != "?" || hangBgCmd("ln-done", "box/t9") != "" {
		t.Fatalf("옛 5칸 줄은 「?」, 다른 주소는 빈 값: %q %q", hangBgCmd("old", "t2"), hangBgCmd("ln-done", "box/t9"))
	}
	last := Row{"ln-done", "착지", "c718b210", "13:54", "-", "13:54", "fresh", "r1"}
	stage := stStage(stIn{State: "up", Live: "done", Last: last, Pos: -1, Bg: hangBgWait("ln-done", "box/t15"), End: end})
	l := opsstate.Lane{Name: "ln-done", Project: "app", Machine: "box", Stage: stage, LastEvent: "착지 c718b210", Open: true,
		Done: end.Done(), BgCmd: hangBgCmd("ln-done", "box/t15"), StageAgeS: &age}
	its := opsstate.Advise(opsstate.State{Lanes: []opsstate.Lane{l}}, opsstate.Facts{Addr: map[string]string{"ln-done": "box/t15"}},
		opsstate.Thresholds{Age: opsstate.AgeTh{BgLeft: knobInt("age_bg_left")}})
	if len(its) != 1 || its[0].Kind != "lane-bg-left" || qown(its[0].Lane()) != "box/coord" {
		t.Fatalf("손댈 것 한 줄·받는 쪽 주인 box/coord: %v", opsstate.Summaries(its))
	}
	t.Logf("단계 %q → %s · 근거 %s · 다음 %v · 받는 쪽 %s", stage, its[0].What, its[0].Evidence, its[0].Next, qown(its[0].Lane()))
}
