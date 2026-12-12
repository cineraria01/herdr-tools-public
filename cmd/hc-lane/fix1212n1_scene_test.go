package main

// ht-audit-fix-1212 N1 리드 보완 2·3 — 장면 시험.
// 2: watch가 끝난 지휘가 돌아왔는데 그 지휘가 주인인 열린 레인이 없다 — 살아 있는 지휘 둘이 watch 없이 떠 있고, 한 지휘는 띄운 폴더와 전경
// 폴더가 다르다. 그 프로젝트 소식은 지금 전경 폴더로 그 지휘 몫이 되고(띄운 폴더 프로젝트가 아니라), 아무 watch도 안 돌 때는 events에 남고(누구
// 커서에도 안 적힘), 다른 지휘의 watch가 돌면 그 지휘의 watch를 띄운다(watchFor), 뜬 뒤에는 그 지휘가 받는다.
// 3: 2시간 상한을 넘긴 소식 — 받는 쪽이던 지휘 watch는 #lost(상태·사건 시각·열쇠 해시)를 적고 원문은 events.tsv에 그대로(hc-lane events
// --since <시각>로 되찾음), 보내기가 실패하는 동안은 셈이 0으로 돌아가지 않는다(조용히 잃지 않음)

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/events"
)

// 지휘 tl1(띄운 폴더 = 다른 프로젝트 X, 전경 폴더 = 프로젝트 P)·tl2(X 폴더) 둘 다 watch 없음 → P 소식은 tl1 몫(남김), 아무도 안 보내고 커서에
// 안 적힘. tl2의 watch가 돌면 tl1의 watch를 띄우고(한 번 — 5분 안에 다시 안 띄움), tl1 watch가 뜨면 tl1이 받는다. X 소식은 tl2(띄운 폴더가 X인
// tl1이 아니라)
func TestN1SceneNoWatchReturn(t *testing.T) {
	k := newCwdKit(t)
	p, x := k.repo("p", "git@example.com:team/proj.git"), k.repo("x", "https://example.com/team/other")
	k.n1Coord("tl1", 100, p, false) // 전경 폴더 P
	k.write("get.tl1", strings.Replace(mustRead(t, k.d+"/get.tl1"), `"cwd":"/"`, `"cwd":"`+x+`"`, 1))
	k.n1Coord("tl2", 300, x, false)
	n1Watch(t, "tl2") // tl2 watch만 돈다
	var woke []string
	heldWatch = func(a string) int { woke = append(woke, a); return 0 } // n1Watch의 정리가 되돌린다
	heldWoke = map[string]time.Time{}
	t.Cleanup(func() { heldWoke = map[string]time.Time{} })

	l := n1Ev(n1P, "완료", "돌아옴")
	e := &ev{ed: k.d + "/st/hc-lane", wto: "tl2", cur: k.d + "/cur.tl2", win: []string{l}, lrepo: laneRepos([]string{l})}
	if out := e.gate([]string{l}); len(out) != 0 {
		t.Errorf("tl1 몫 소식을 tl2가 보냄: %v", out)
	}
	if v := e.vd[lineKey(l)]; v.to != "tl1" || !v.held {
		t.Errorf("받는 쪽은 전경 폴더가 P인 tl1(남김): %+v", v)
	}
	if strings.Join(woke, ",") != "tl1" {
		t.Errorf("tl2 watch가 tl1 watch를 한 번 띄워야: %v", woke)
	}
	e.gate([]string{l})
	if len(woke) != 1 {
		t.Errorf("5분 안에 다시 띄우지 않는다: %v", woke)
	}
	if b, _ := os.ReadFile(e.cur); strings.Contains(string(b), "돌아옴") {
		t.Errorf("남긴 소식이 tl2 커서에 적혔다: %q", b)
	}
	n1Watch(t, "tl1", "tl2") // tl1 watch가 뜸
	if got := n1Who(k, l, "tl1", "tl2"); got != "tl1" {
		t.Errorf("watch가 뜬 tl1이 받아야: %q", got)
	}
	if got := n1Who(k, n1Ev(n1X, "완료", "엑스"), "tl1", "tl2"); got != "tl2" {
		t.Errorf("X 소식은 지금 X 폴더 지휘 tl2(띄운 폴더만 X인 tl1이 아님): %q", got)
	}
	// 아무 watch도 안 돌면: 판정은 tl1 몫이고 누구도 보내지 않음(events에 남음 — 그 지휘의 wait·다음 watch가 받는다)
	n1Watch(t)
	e2 := &ev{ed: k.d + "/st/hc-lane", wto: "tl1", cur: k.d + "/cur.tl1x", win: []string{l}, lrepo: laneRepos([]string{l})}
	e2.gate([]string{l}) // 자기 watch 판정(돌아온 직후 첫 바퀴) — 자기는 늘 받을 수 있음
	if v := e2.vd[lineKey(l)]; v.to != "tl1" {
		t.Errorf("돌아온 tl1 watch의 첫 바퀴는 자기가 받는 쪽: %+v", v)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 3: 받는 쪽 tc2의 watch가 보내지 못한 채 2시간 넘은 소식 → #lost 한 줄(사건 열쇠 해시)·커서·watch.log, 원문은 events.tsv 그대로(events
// --since로 되찾음). 남의 몫(to1의 watch)은 커서에 안 적는다. 「못 보낸 소식」 한 줄은 보내기가 실패하는 동안 셈을 지우지 않는다
func TestN1SceneStaleRecoverable(t *testing.T) {
	k := newCwdKit(t)
	p, x := k.repo("p", "git@example.com:team/proj.git"), k.repo("x", "https://example.com/team/other")
	k.n1Coord("to1", 100, x, false)
	k.n1Coord("tc2", 50, p, false) // 사건보다 먼저 뜬 지휘(그 지휘가 생긴 뒤 사건만 센다)
	n1Watch(t, "to1", "tc2")
	at := time.Now().Add(-3 * time.Hour)
	l := gl(at, "t8", "inbox-old", "착지", "옛 착지", "-", "*", "-", n1P)
	ed := k.d + "/st/hc-lane"
	if err := os.WriteFile(ed+"/events.tsv", []byte(l+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := &ev{ed: ed, wto: "to1", cur: k.d + "/cur.to1", wsf: ed + "/sent", win: []string{l}, lrepo: laneRepos([]string{l})}
	other.gate([]string{l})
	if b, _ := os.ReadFile(other.cur); strings.Contains(string(b), "옛 착지") {
		t.Errorf("남의 몫 묵은 소식을 to1 커서에 적음: %q", b)
	}
	me := &ev{ed: ed, wto: "tc2", cur: k.d + "/cur.tc2", wsf: ed + "/sent", win: []string{l}, lrepo: laneRepos([]string{l})}
	if out := me.gate([]string{l}); len(out) != 0 {
		t.Errorf("묵은 소식은 보내지 않는다(셈만): %v", out)
	}
	if b, _ := os.ReadFile(me.cur); !strings.Contains(string(b), "옛 착지") {
		t.Errorf("받는 쪽 커서에는 적힘(두 번 안 셈): %q", b)
	}
	lt := lostTold(ed+"/sent", "tc2")
	if lt.n != 1 || lt.land != 1 || !lt.since.Equal(at.Truncate(time.Second)) {
		t.Errorf("#lost 셈 1건(착지)·가장 이른 시각: %+v", lt)
	}
	if wl := mustRead(t, ed+"/watch.log"); !strings.Contains(wl, "안 보냄(묵음") {
		t.Errorf("watch.log에 묵음 한 줄: %q", wl)
	}
	// 원문 되찾기: events.tsv에 그대로 — --since <가장 이른 시각> 거름에 든다
	ev0 := events.Cols(strings.TrimSpace(mustRead(t, ed+"/events.tsv")))
	if ev0.Msg != "옛 착지" || ev0.Time < events.UTC(lt.since) {
		t.Errorf("원문이 events.tsv에 --since로 되찾을 꼴로 남아야: %+v", ev0)
	}
	// 보내기 실패(셸만 남음 — wcheck가 보내지 않음) 동안 lostSend는 셈을 지우지 않는다
	k.n1Coord("tc2", 50, p, true)
	me.lost = lt
	wAbs0 = time.Now().Unix()
	t.Cleanup(func() { wAbs0 = 0 })
	t.Setenv("HC_LANE_WATCH_IDLE", "36000")
	me.lostSend()
	if me.lost.n != 1 {
		t.Errorf("보내지 못했는데 셈을 지움: %+v", me.lost)
	}
	if strings.Contains(mustRead(t, ed+"/sent"), lostSentMark) {
		t.Error("보내지 못했는데 #lostsent를 적음")
	}
}
