package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/rest"
)

// restRow: 지난 바퀴가 적은 쉼 판정 한 줄(rest.tsv — restTick 꼴)
func restRow(addr, name, turn, st, sig string) string {
	return Row{addr, name, turn, st, dash(sig), "1"}.Line() + "\n"
}

// 재감사 실물 M-1: 착지까지 끝난 줄(대기열 up 그대로)의 터미널이 배경 일 때문에 안 닫힌다 — 바퀴의 쉼 한 문(restTick → rest.tsv)이 활동과 그 까닭을
// 적고, 상태 한 장 레인이 bg_cmd로 싣고, 손잡이 age_bg_left(기본 60분) 뒤 그 줄 주인 지휘에게 lane-bg-left 한 줄(ht-rest-one-door — 옛 판은
// 화면 글 「N shell still running」의 hang.tsv b-live로 봤다)
func TestBgLeftFromRest(t *testing.T) {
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
	ehPut(t, DATA+"/rest.tsv", restRow("box/t15", "ln-done", "done", "busy", "배경 작업 1개 도는 중")+restRow("t2", "old", "idle", "quiet", ""), 0o644)
	if v := restLast("t2", "old"); v.State != rest.Quiet {
		t.Fatalf("쉼 줄: %+v", v)
	}
	if v := restLast("box/t15", "ln-x"); v.State != rest.Unknown || v.Sig != restWhyPending {
		t.Fatalf("이름이 다름(주소 재사용) = 바퀴 확인 전: %+v", v)
	}
	last := Row{"ln-done", "착지", "c718b210", "13:54", "-", "13:54", "fresh", "r1"}
	in := stIn{State: "up", Live: "done", Last: last, Pos: -1, Rest: restLast("box/t15", "ln-done"), End: end}
	stage := stStage(in)
	l := opsstate.Lane{Name: "ln-done", Project: "app", Machine: "box", Stage: stage, LastEvent: "착지 c718b210", Open: true,
		Done: end.Done(), BgCmd: in.Rest.Sig, StageAgeS: &age}
	its := opsstate.Advise(opsstate.State{Lanes: []opsstate.Lane{l}}, opsstate.Facts{Addr: map[string]string{"ln-done": "box/t15"}},
		opsstate.Thresholds{Age: opsstate.AgeTh{BgLeft: knobInt("age_bg_left")}})
	if len(its) != 1 || its[0].Kind != "lane-bg-left" || qown(its[0].Lane()) != "box/coord" || !strings.Contains(its[0].Evidence+its[0].What, "배경 작업 1개 도는 중") {
		t.Fatalf("손댈 것 한 줄·받는 쪽 주인 box/coord·까닭: %v", opsstate.Summaries(its))
	}
	t.Logf("단계 %q → %s · 근거 %s · 다음 %v · 받는 쪽 %s", stage, its[0].What, its[0].Evidence, its[0].Next, qown(its[0].Lane()))
	// 기록이 묵음(바퀴가 안 돎) → 모름
	old := time.Now().Add(-restFresh - time.Minute)
	os.Chtimes(DATA+"/rest.tsv", old, old)
	if v := restLast("box/t15", "ln-done"); v.State != rest.Unknown || !strings.Contains(v.Sig, "묵음") {
		t.Fatalf("묵은 기록 = 모름: %+v", v)
	}
}
