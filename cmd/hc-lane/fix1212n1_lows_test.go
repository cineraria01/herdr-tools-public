package main

// ht-audit-fix-1212 N1 감사 1차 낮음 L-2·L-4

import (
	"os"
	"strings"
	"testing"
	"time"
)

// L-2: 대표가 못 보내 차례 다음이 넘겨받아 알리고 공용 표식을 적은 뒤, 원래 대표가 회복한 바퀴에 같은 「연결 안 됨」을 다시 보내지 않는다
func TestNOneUnreachRepRecover(t *testing.T) {
	k := newCwdKit(t)
	k.n1Coord("ta", 100, "/", false)
	unreachWait = map[string]time.Time{}
	t.Cleanup(func() { unreachWait = map[string]time.Time{} })
	sent := k.d + "/st/hc-lane/sent"
	if err := os.WriteFile(sent, []byte(unreachMark+tab+"m5\n"), 0o644); err != nil { // 넘겨받은 tb가 알리고 적음
		t.Fatal(err)
	}
	e := n1UnreachEv(k, "ta", "ta", "tb")
	told := e.unreachRound(map[string]string{}, []string{"m5"}) // ta 메모리에는 m5가 없다
	if strings.Count(mustRead(t, sent), "m5") != 1 || told["m5"] != unreachMark {
		t.Errorf("공용 표식대로 이미 알림 — 다시 안 보냄: %q %v", mustRead(t, sent), told)
	}
}

// L-4: 과거 등록 지휘의 지금 폴더를 모름(hc get 잘린 응답) — 다른 저장소에 서 있을 수 있으니 과거 등록만으로 대표가 되지 않는다
func TestNOneRouteUnknownPast(t *testing.T) {
	k := newCwdKit(t)
	x := k.repo("x", "https://example.com/team/other")
	k.n1Coord("tx", 100, x, false, n1X)
	k.n1Coord("tp", 50, "/", false, n1P)
	k.write("get.tp", `{"address":"tp","state":`)
	n1Watch(t, "tx", "tp")
	l := n1Ev(n1P, "완료", "모름")
	e := &ev{ed: k.d + "/st/hc-lane", wto: "tx", cur: k.d + "/cur.u", win: []string{l}, lrepo: laneRepos([]string{l})}
	e.gate([]string{l})
	if v := e.vd[lineKey(l)]; v.to == "tp" {
		t.Errorf("지금 폴더를 모르는 과거 등록 지휘가 대표가 됨: %+v", v)
	}
}
