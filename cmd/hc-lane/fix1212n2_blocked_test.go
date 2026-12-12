package main

// ht-audit-fix-1212 N2 L2 감사 1차 보완: hc 스키마 Terminal.turn은 「Goes up each time the status leaves `working`」 — 막힌 레인에 사람이 답하면
// working으로 갔다가 다시 막힐 때 turn이 올라 옛 열쇠(「멈춤 t… 레인 blocked turn N」)로도 따로 알린다. 같은 turn의 둘째 막힘은 working을 거치지
// 않는 blocked→idle·done·error→blocked뿐인데 에이전트가 일 없이 다시 묻는 길이 없어 L2는 기각으로 되돌렸다: blocked에 hc get을 더 부르지 않고
// 열쇠도 옛 꼴. 앞 판(77bcb562)이 커서·sent에 적은 「… blocked turn N @<status_ms>」 열쇠는 계속 읽어 그 turn의 blocked를 다시 안 낸다

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/hcjson"
)

// n2Blk: 이 기계 레인 t1(이름 l1) 하나 — hc ls의 상태·turn은 ls, hc get 호출은 get.log에 한 줄씩
type n2Blk struct {
	d, cur string
	e      *ev
}

func n2BlkSetup(t *testing.T) n2Blk {
	t.Helper()
	d := t.TempDir()
	ed := filepath.Join(d, "ev")
	if err := os.MkdirAll(ed, 0o755); err != nil {
		t.Fatal(err)
	}
	n2w(t, filepath.Join(ed, "lanes.tsv"), "t1\tl1\t-\n")
	n2w(t, filepath.Join(d, "get.json"), `{"address":"t1","created_ms":1,"cwd":"/w","name":"l1","pid":12,"state":"live","status":{"app":"cli","state":"blocked"},"status_ms":1797000000000,"turn":3}`+"\n")
	n2w(t, filepath.Join(d, "hc"), "#!/bin/sh\n[ \"$1\" = get ] && { echo \"$*\" >>'"+d+"/get.log'; exec cat '"+d+"/get.json'; }\nexit 1\n")
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	t.Setenv("HC_LANE_MACHINE", "me")
	getMemo = nil
	cur := filepath.Join(d, "seen")
	b := n2Blk{d: d, cur: cur, e: &ev{ec: "wait", ed: ed, all: true, lsok: true, cur: cur, wstart: 60}}
	b.ls(t, "blocked", "3")
	return b
}

func (b n2Blk) ls(t *testing.T, st, turn string) {
	t.Helper()
	tls, err := hcjson.ParseList([]byte(`{"terminals":[{"address":"t1","cwd":"/w","name":"l1","state":"live","status":"` + st + `","turn":` + turn + `}]}`))
	if err != nil {
		t.Fatal(err)
	}
	b.e.tls = tls
}

// round: stopped → newEvents(wait 거름) → 낸 줄의 열쇠를 커서에(emit과 같은 lineKey) — 낸 줄들
func (b n2Blk) round(t *testing.T) []string {
	t.Helper()
	nw := b.e.newEvents(nil, b.e.stopped(nil, nil), "")
	var ks []string
	for _, l := range nw {
		ks = append(ks, lineKey(l))
	}
	if len(ks) > 0 {
		b.e.appendCur(ks...)
	}
	return nw
}

func (b n2Blk) gets() int {
	g, _ := os.ReadFile(filepath.Join(b.d, "get.log"))
	return strings.Count(string(g), "\n")
}

// 막힘 → 사람이 답함(working) → 다시 막힘: turn이 올라(스키마) 옛 열쇠로 따로 알린다. blocked에 hc get을 부르지 않는다
func TestFixNTwoBlockedTurnUp(t *testing.T) {
	b := n2BlkSetup(t)
	o := b.round(t)
	if len(o) != 1 || !strings.HasSuffix(o[0], "\tme\tt1\tl1\t멈춤\t-\tblocked turn 3") || lineKey(o[0]) != "멈춤\tt1\tl1\tblocked turn 3" {
		t.Fatalf("첫 막힘: %q", o)
	}
	if o := b.round(t); len(o) != 0 {
		t.Fatalf("같은 막힘은 한 번: %q", o)
	}
	b.ls(t, "blocked", "4")
	if o := b.round(t); len(o) != 1 || lineKey(o[0]) != "멈춤\tt1\tl1\tblocked turn 4" {
		t.Fatalf("답한 뒤 다시 막힘(turn 4)은 따로: %q", o)
	}
	if n := b.gets(); n != 0 {
		t.Fatalf("blocked(turn>0)에 hc get %d번 — 옛 비용(0)", n)
	}
}

// 앞 판이 적은 진입 시각 붙은 열쇠(… @<status_ms>)가 있으면 그 turn의 blocked는 다시 안 내고 hc get도 안 부른다
func TestFixNTwoBlockedStampCompat(t *testing.T) {
	for _, f := range []string{"cur", "sent"} {
		b := n2BlkSetup(t)
		k := "멈춤\tt1\tl1\tblocked turn 3 @1797000000000\n"
		if f == "cur" {
			n2w(t, b.cur, k)
		} else {
			b.e.wsf = filepath.Join(b.d, "sent")
			n2w(t, b.e.wsf, k)
		}
		if o := b.round(t); len(o) != 0 || b.gets() != 0 {
			t.Fatalf("%s의 시각 붙은 열쇠: 다시 냄 %q · hc get %d", f, o, b.gets())
		}
	}
}

// error도 그대로(hc get 없음, turn마다 한 번)
func TestFixNTwoErrorUnchanged(t *testing.T) {
	b := n2BlkSetup(t)
	b.ls(t, "error", "3")
	o := b.round(t)
	if len(o) != 1 || lineKey(o[0]) != "멈춤\tt1\tl1\terror turn 3" || b.gets() != 0 {
		t.Fatalf("error는 옛 그대로: %q get %d", o, b.gets())
	}
}
