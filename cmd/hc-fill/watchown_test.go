package main

import (
	"os"
	"strings"
	"testing"
)

// watch-idle-open(2026-11-24): 바퀴마다 열린 줄(떠 있음·주차함)이 있는 주인 지휘마다 hc-lane coord --watch를 한 번 — watch가 한가로
// 끝난 뒤에도 그 지휘의 착지·막힘 알림을 받게 한다. 지휘 확인·에이전트 확인·watch 하나만은 hc-lane이 한다(⑤는 hc-lane 시험)
func TestWatchOwners(t *testing.T) {
	setData(t)
	dir := t.TempDir()
	fake := "#!/bin/sh\necho \"$*\" >>\"" + dir + "/calls\"\n[ \"$3\" = t-gone ] && exit 1\nexit 0\n"
	if err := os.WriteFile(dir+"/hc-lane", []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	row := func(name, st, owner, early string) string {
		return pad16(name, "app", "b", "-", "-", st, "-", "-", "-", "t", "-", owner, "normal", early, "-", "-").Line() + "\n"
	}
	q := row("a", "up", "t-up", "-") + // ④ 떠 있는 레인
		row("a2", "up", "t-up", "-") + // 같은 주인은 한 번
		row("b", "wait", "t-park", "parked") + // ④ 주차한 레인
		row("c", "wait", "t-wait", "-") + // ⑥ 아직 안 띄운 줄만
		row("d", "up", "-", "-") + // 주인 없음
		row("e", "up", "t-gone", "-") + // 지휘 없음(hc-lane 종료 1) — 넘어간다
		row("f", "up", "t-landed", "-") + // ⑥ 마지막 보고가 착지인 떠 있음 줄(hc-fill rm 전까지 남는다)은 닫힘
		row("g", "up", "t-judged", "-") // ⑥ 판정도 닫힘
	if err := os.WriteFile(Q, []byte(q), 0o644); err != nil {
		t.Fatal(err)
	}
	st := map[string]string{"f": "착지", "g": "판정", "a": "완료"}
	last := ""
	for _, r := range qRows() { // 줄 ID는 읽을 때 붙는다 — last.tsv는 레인·줄 ID로 맞춘다(evTick)
		if s := st[r.F(qName)]; s != "" {
			last += strings.Join([]string{r.F(qName), s, "-", "10:00", "-", "10:01", "fresh", r.F(qRID)}, "\t") + "\n"
		}
	}
	if err := os.WriteFile(DATA+"/last.tsv", []byte(last), 0o644); err != nil {
		t.Fatal(err)
	}
	// 표를 읽은 때의 목록: 지휘 t-up·t-park·t-wait는 있고 t-gone은 없다(사라진 흔적 — 부르지 않음). 레인 주소 「-」는 모름이라 열림
	ot := TERMS
	t.Cleanup(func() { TERMS = ot })
	TERMS = []Term{{Addr: "t-up", Name: "c1", Status: "working"}, {Addr: "t-park", Name: "c2", Status: "working"}, {Addr: "t-wait", Name: "c3", Status: "working"}}
	watchOwners(&lsSnap{terms: TERMS})
	b, _ := os.ReadFile(dir + "/calls")
	got := strings.TrimSpace(string(b))
	want := "coord --watch t-up\ncoord --watch t-park"
	if got != want {
		t.Fatalf("부른 것:\n%s\n바람:\n%s", got, want)
	}
}

// watch-own-snap(2026-11-30): 실제 바퀴 순서(run 한 바퀴) — 띄우기 단계가 표의 「없음」을 더 믿지 않게 한(LSSNAP 끔) 뒤에 watchown 단계가
// 돈다. 표를 읽은 때의 목록에 없던 지휘(t-gone)는 부르지 않고, 목록에 있는 지휘(t5)는 부른다. 두 줄 다 끊긴 기계의 레인이라 열림(모름)
func TestWatchOwnersRunTick(t *testing.T) {
	k := rnSetup(t, rnBin(t))
	k.tickEnv(t)
	q, err := os.ReadFile(k.data + "/queue.tsv")
	if err != nil {
		t.Fatal(err)
	}
	b := k.root + "/b.md"
	q = append(q, []byte("lane-g\tapp\t"+b+"\t-\t-\tup\tfar\tfar/t2\t-\tt\t-\tt-gone\tnormal\t-\tno-audit\t-\tr8\n"+
		"lane-l\tapp\t"+b+"\t-\t-\tup\tfar\tfar/t3\t-\tt\t-\tt5\tnormal\t-\tno-audit\t-\tr9\n")...)
	if err := os.WriteFile(k.data+"/queue.tsv", q, 0o644); err != nil {
		t.Fatal(err)
	}
	out, se, rc := k.run(t, "run")
	c, err := os.ReadFile(k.root + "/calls.log")
	if rc != 0 || err != nil {
		t.Fatalf("run: %d %v\n%s\n%s", rc, err, out, se)
	}
	calls := string(c)
	if !strings.Contains(calls, "hc-lane coord --watch t5\n") {
		t.Errorf("목록에 있는 지휘 t5를 불러야:\n%s", calls)
	}
	if strings.Contains(calls, "coord --watch t-gone") {
		t.Errorf("표를 읽은 때 없던 지휘 t-gone을 불렀다:\n%s", calls)
	}
}
