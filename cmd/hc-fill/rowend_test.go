package main

// 줄의 끝(ht-row-end-state): 바퀴가 끝을 안 자리에서 끝 칸을 한 번 적고, status·state·ls·넘기기가 그 칸만 읽는다

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// rowEndRun: run 바퀴의 줄 끝 단계만(rowEndTick) — 시험이 「바퀴가 끝 칸을 적은 뒤」를 만든다
func rowEndRun(t *testing.T) {
	t.Helper()
	ol := LED
	if LED == "" || !strings.HasPrefix(LED, DATA) {
		LED = DATA + "/inbox.tsv"
	}
	defer func() { LED = ol }()
	rowEndTick()
}

func reRow(name, state, mach, addr, rid string, added time.Time) Row {
	return Row{name, "app", "b", "-", "-", state, mach, addr, "-", added.Format("2006-01-02T15:04"), "-", "m/t1", "normal", "-", "-", "-", rid}
}

func reFacts() endFacts {
	return endFacts{Land: map[string]endLand{}, Last: map[string]Row{}, Pos: func(Row) int { return 0 }, Live: func(string, string) string { return "" }}
}

// 판정 하나: 착지(사건·last·표식) · 접수 전 착지는 아님 · 병합기 줄에 있으면 아님 · 정리됨 = 끝남(병합기 줄 모르면 모름) · 되돌려줌 · 꺼져 죽음 · 반송 끝
func TestRowEndJudge(t *testing.T) {
	setData(t)
	now := time.Now().Truncate(time.Second)
	add := now.Add(-3 * time.Hour)
	since := add.Truncate(time.Minute).Unix()
	r := reRow("l", "up", "w", "w/t1", fmt.Sprintf("r%d-1-1", since), add)

	f := reFacts()
	if _, ok := rowEndJudge(r, f); ok {
		t.Fatal("재료가 없으면 끝 아님")
	}
	f.Land["l"] = endLand{since - 60, "aaaaaaaa11"}
	if _, ok := rowEndJudge(r, f); ok {
		t.Error("접수 전 착지(같은 이름 옛 레인)는 끝 아님")
	}
	f.Land["l"] = endLand{now.Unix() - 600, "bbbbbbbb22"}
	if e, ok := rowEndJudge(r, f); !ok || e != (rowEndV{endLanded, now.Unix() - 600, "bbbbbbbb"}) {
		t.Errorf("사건의 착지: %+v %v", e, ok)
	}
	f.Pos = func(Row) int { return 2 }
	if _, ok := rowEndJudge(r, f); ok {
		t.Error("병합기 줄에 다시 낸 제출이 있으면 아직")
	}

	f = reFacts()
	f.Last["l"] = Row{"l", "착지", "cccccccc", "12:00", "-", "-", "fresh", r.F(qRID), itoa(now.Unix() - 300)}
	if e, ok := rowEndJudge(r, f); !ok || e.Kind != endLanded || e.Ref != "cccccccc" || e.At != now.Unix()-300 {
		t.Errorf("마지막 보고의 착지(같은 줄 ID): %+v %v", e, ok)
	}
	f.Last["l"] = Row{"l", "정리됨", "-", "12:00", "-", "-", "fresh", r.F(qRID), itoa(now.Unix() - 300)}
	if e, ok := rowEndJudge(r, f); !ok || e.Kind != endCleaned {
		t.Errorf("정리됨 = 끝남: %+v %v", e, ok)
	}
	f.Pos = func(Row) int { return -1 }
	if _, ok := rowEndJudge(r, f); ok {
		t.Error("병합기 줄을 모르면 정리됨은 끝남 아님(제출 뒤 정리일 수 있다)")
	}
	f = reFacts()
	f.Last["l"] = Row{"l", "정리됨", "-", "12:00", "-", "-", "fresh", "r-other", itoa(since - 30)}
	if _, ok := rowEndJudge(r, f); ok {
		t.Error("다른 줄(옛 실행)의 정리됨은 끝 아님")
	}

	f = reFacts()
	f.Marks = map[string]map[string]stMark{"app": {"l": {now.Unix() - 100, "dddddddd44"}}}
	if e, ok := rowEndJudge(r, f); !ok || e.Ref != "dddddddd" {
		t.Errorf("착지 표식(옛 줄 옮기기): %+v %v", e, ok)
	}

	s := reRow("s", "sent", "-", "-", "r1-1-1", add).Set(qReply, "m:/in/s.md#rq1")
	f = reFacts()
	f.Led = map[string]string{"rq1": now.Add(-time.Hour).Format("2006-01-02T15:04")}
	want, _ := time.ParseInLocation("2006-01-02T15:04", now.Add(-time.Hour).Format("2006-01-02T15:04"), time.Local)
	if e, ok := rowEndJudge(s, f); !ok || e != (rowEndV{endSent, want.Unix(), "-"}) {
		t.Errorf("되돌려줌: %+v %v", e, ok)
	}

	f = reFacts()
	f.Rev = []Row{{"l", r.F(qRID), "w/t1", "죽음", "-", itoa(now.Unix() - 50), "스스로"}}
	if e, ok := rowEndJudge(r, f); !ok || e.Kind != endDead || e.Done() {
		t.Errorf("꺼져 죽음(끝이지만 할 일 남음): %+v %v", e, ok)
	}
	f.Live = func(string, string) string { return "idle" }
	if _, ok := rowEndJudge(r, f); ok {
		t.Error("터미널이 살아 있으면 죽음 아님")
	}

	// 반송: 장부 끝 → 반송끝, 장부가 열림(보냄) → 모름(정리됨이어도 끝남 아님)
	f = reFacts()
	bt := time.Unix(now.Unix()-200, 0).UTC().Format("2006-01-02T15:04:05Z")
	f.Rld = []Row{{fmt.Sprintf("%d-l", now.Unix()-1000), "l", "main", "알림", "-", bt}, {fmt.Sprintf("%d-l", now.Unix()-1000), "l", "main", "끝", "이미 main", bt}}
	f.BnL = bnLedger(f.Rld)
	if e, ok := rowEndJudge(r, f); !ok || e.Kind != endBounce || e.Ref != "반송됨 — 이미 main" {
		t.Errorf("반송 끝: %+v %v", e, ok)
	}
	f.Rld = f.Rld[:1]
	f.Rld[0] = Row{f.Rld[0][0], "l", "main", "보냄", "w/t1", bt}
	f.BnL = bnLedger(f.Rld)
	f.Last["l"] = Row{"l", "정리됨", "-", "12:00", "-", "-", "fresh", r.F(qRID), itoa(now.Unix() - 30)}
	if e, ok := rowEndJudge(r, f); ok && e.Kind == endCleaned {
		t.Errorf("열린 반송 뒤 정리됨을 끝남으로: %+v", e)
	}
}

// 칸: 끝 칸을 적어도 앞 칸은 그대로(17칸 줄 ID 없는 옛 16칸 줄은 빈 값 그대로) · qset이 다시 띄우면 지움 · 상태와 안 맞는 끝 칸은 읽지 않음
func TestRowEndCols(t *testing.T) {
	setData(t)
	e := rowEndV{endLanded, 1795000000, "abcd1234"}
	old16 := Row{"o", "app", "b", "-", "-", "up", "w", "w/t1", "-", "2026-11-17T10:00", "-", "c1", "high", "-", "-", "-"}
	got := rowEndSet(old16, e)
	if got.Line() != strings.Join(old16, "\t")+"\t\t-\t착지\t1795000000\tabcd1234" {
		t.Fatalf("옛 16칸 줄: %q", got.Line())
	}
	if x, ok := rowEnd(got); !ok || x != e || got.F(qRID) != "" || got.F(qPrio) != "high" {
		t.Fatalf("읽기: %+v %v", x, ok)
	}
	if _, ok := rowEnd(got.Set(qState, "wait")); ok {
		t.Error("대기 줄의 남은 끝 칸은 끝 아님(옛 판이 칸을 안 지움)")
	}
	if _, ok := rowEnd(rowEndSet(old16.Set(qState, "sent"), e)); ok {
		t.Error("되돌려준 줄의 착지 칸은 끝 아님")
	}
	w := Row{"n", "app", "b", "-", "-", "up", "w", "w/t2", "-", "T0", "-", "c1", "normal", "-", "auto", "-", "r9-1-1", "light"}
	if x := rowEndSet(w, e); x.F(qWeight) != "light" || x.NF() != qNF {
		t.Errorf("무게 칸 그대로: %q", x.Line())
	}
	if err := os.WriteFile(Q, []byte(got.Line()+"\n"+rowEndSet(w, e).Line()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rc := qset(true, "", "o", "wait", "-", "-", "-", mBounced.val(), ""); rc != 0 {
		t.Fatalf("줄 ID 빈 옛 줄도 qset이 찾는다: %d", rc)
	}
	if rc := qset(true, "r9-1-1", "n", "up", "w", "w/t3", "-", "", ""); rc != 0 {
		t.Fatal(rc)
	}
	for _, r := range qRows() {
		if r.F(qEnd) != "-" || r.F(qEndAt) != "-" {
			t.Errorf("다시 쓰면 끝 칸 지움: %q", r.Line())
		}
		if r.F(qName) == "n" && r.F(qWeight) != "light" {
			t.Errorf("무게 칸이 밀림: %q", r.Line())
		}
	}
}

// 판정(잠금 밖)과 쓰기(잠금 안) 사이에 같은 줄 ID 줄이 새 주소로 다시 떴으면 옛 판정(꺼져 죽음)을 적지 않는다(감사 낮음 1)
func TestRowEndRelaunchBetween(t *testing.T) {
	setData(t)
	now := time.Now()
	r := reRow("d", "up", "w", "w/t6", "rd", now.Add(-time.Hour))
	if err := os.WriteFile(Q, []byte(r.Line()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rvFile(), []byte("d\trd\tw/t6\t죽음\t-\t"+itoa(now.Unix()-60)+"\t스스로\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	TERMS, LSSNAP, CONN = nil, true, []string{"w"}
	t.Cleanup(func() { TERMS, LSSNAP, CONN, qRowsWHook = nil, false, nil, nil })
	qRowsWHook = func() { // hc-fill revive가 끼어들어 새 주소로 다시 띄움
		if err := os.WriteFile(Q, []byte(r.Set(qAddr, "w/t7").Line()+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rowEndRun(t)
	if x := qRows()[0]; x.F(qEnd) != "" || x.F(qAddr) != "w/t7" {
		t.Fatalf("다시 뜬 줄에 옛 판정: %q", x.Line())
	}
	qRowsWHook = nil
	if err := os.WriteFile(Q, []byte(r.Line()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rowEndRun(t)
	if x := qRows()[0]; x.F(qEnd) != endDead {
		t.Fatalf("끼어들지 않으면 죽음: %q", x.Line())
	}
}

// 마지막 확인(지시문): 오래 쓴 대기열 꼴 — 끝난 up 줄 수백(사건의 착지·정리됨·꺼진 기계의 착지)·되돌려준 줄·떠 있는 줄·꺼져 죽은 줄·
// 모르는 줄 — 한 바퀴 뒤 끝 칸이 적히는 수와 status·state·ls·넘기기가 같은 답
func TestRowEndOldQueue(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"disconnected"}]}`)
	LED = DATA + "/inbox.tsv"
	oev, obad := EV, EVBAD
	t.Cleanup(func() { EV, EVBAD = oev, obad })
	now := time.Now()
	add := now.Add(-48 * time.Hour)
	since := add.Truncate(time.Minute).Unix()
	var q, last, led strings.Builder
	put := func(b *strings.Builder, c ...string) { b.WriteString(strings.Join(c, "\t") + "\n") }
	EV = nil
	for i := range 300 { // 사건으로 착지를 아는 줄
		n := fmt.Sprintf("land-%03d", i)
		put(&q, reRow(n, "up", "w", fmt.Sprintf("w/t%d", 1000+i), fmt.Sprintf("r%d-1-%d", since, i), add)...)
		EV = append(EV, strings.Join([]string{now.Add(-30 * time.Hour).UTC().Format("2006-01-02T15:04:05Z"), "w", "w/t1", n, "착지", "abcdef12", "착지 표식"}, "\t"))
		put(&last, n, "정리됨", "-", "10:00", "정리", "-", "fresh", fmt.Sprintf("r%d-1-%d", since, i), itoa(now.Add(-29*time.Hour).Unix()))
	}
	for i := range 200 { // 정리됨으로 끝난 줄(착지 기록 없음)
		n := fmt.Sprintf("clean-%03d", i)
		rid := fmt.Sprintf("r%d-2-%d", since, i)
		put(&q, reRow(n, "up", "w", fmt.Sprintf("w/t%d", 2000+i), rid, add)...)
		put(&last, n, "정리됨", "-", "10:00", "정리", "-", "fresh", rid, itoa(now.Add(-28*time.Hour).Unix()))
	}
	for i := range 50 { // 꺼진 기계 x의 착지한 줄(11-30 「모름(연결 안 됨)」)
		n := fmt.Sprintf("xland-%02d", i)
		rid := fmt.Sprintf("r%d-3-%d", since, i)
		put(&q, reRow(n, "up", "x", fmt.Sprintf("x/t%d", 100+i), rid, add)...)
		put(&last, n, "착지", "beef0001", "10:00", "-", "-", "old", rid, itoa(now.Add(-27*time.Hour).Unix()))
	}
	for i := range 100 { // 되돌려준 줄
		n := fmt.Sprintf("sent-%03d", i)
		put(&q, reRow(n, "sent", "w", "w/t9", fmt.Sprintf("r%d-4-%d", since, i), add).Set(qReply, fmt.Sprintf("m:/in/%s.md#rq%d", n, i))...)
		put(&led, fmt.Sprintf("rq%d", i), n, "-", "sent", "result", "-", "-", "-", now.Add(-26*time.Hour).Format("2006-01-02T15:04"))
	}
	put(&q, reRow("live-a", "up", "w", "w/t5", "rla", now.Add(-time.Hour))...) // 일하는 줄
	put(&q, reRow("dead-a", "up", "w", "w/t6", "rda", now.Add(-time.Hour))...) // 꺼져 죽은 줄
	put(&q, reRow("unk-a", "up", "w", "w/t7", "rua", now.Add(-time.Hour))...)  // 보고 없이 터미널 없음 — 모름(끝 아님)
	for f, s := range map[string]string{"queue.tsv": q.String(), "last.tsv": last.String(), "inbox.tsv": led.String(),
		"revive.tsv": "dead-a\trda\tw/t6\t죽음\t-\t" + itoa(now.Unix()-600) + "\t스스로\n",
		"lsjson":     `{"terminals":[{"address":"w/t5","name":"live-a","status":"working"}]}`} {
		if err := os.WriteFile(DATA+"/"+f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	TERMS, LSSNAP, CONN = []Term{{Addr: "w/t5", Name: "live-a", Status: "working"}}, true, []string{"w"}
	t.Cleanup(func() { TERMS, LSSNAP, CONN = nil, false, nil })

	rowEndRun(t)
	kinds := map[string]int{}
	for _, r := range qRows() {
		kinds[dash(r.F(qEnd))]++
	}
	t.Logf("한 바퀴 뒤 끝 칸: %v (줄 %d)", kinds, len(qRows()))
	if kinds[endLanded] != 350 || kinds[endCleaned] != 200 || kinds[endSent] != 100 || kinds[endDead] != 1 || kinds["-"] != 2 {
		t.Fatalf("끝 칸 수: %v", kinds)
	}
	before, _ := os.ReadFile(Q)
	rowEndRun(t) // 두 번째 바퀴: 이미 적은 줄은 그대로
	if after, _ := os.ReadFile(Q); string(after) != string(before) {
		t.Error("두 번째 바퀴가 대기열을 바꿈")
	}

	// status: 끝난 줄(하루 넘음)은 숨김, 남는 것은 떠 있는 줄·꺼져 죽은 줄·모르는 줄
	out := captured(t, func() {
		qHeld = true
		defer func() {
			qHeld = false
			if e, ok := recover().(lockExit); !ok || e.code != 0 {
				t.Fatalf("status 종료 0이어야: %v", e)
			}
		}()
		statusCmd(nil)
	})
	var shown []string
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) > 0 && (strings.Contains(l, "-a ") || strings.HasPrefix(l, "land-") || strings.HasPrefix(l, "xland-")) {
			shown = append(shown, f[0])
		}
	}
	t.Logf("status 표:\n%s", out)
	if strings.Join(shown, ",") != "live-a,dead-a,unk-a" || !strings.Contains(out, "끝난 레인 650개 숨김(--all로 모두)") {
		t.Errorf("status 기본 표: %v", shown)
	}
	for _, l := range strings.Split(out, "\n") { // 끝 칸 없는 줄은 「끝남」이 아니다 — 판정은 끝 칸 하나(감사 중간 1)
		if strings.HasPrefix(l, "unk-a ") && (!strings.Contains(l, stNoTerm) || strings.Contains(l, "끝남")) {
			t.Errorf("모르는 줄의 단계: %q", l)
		}
	}
	all := captured(t, func() {
		qHeld = true
		defer func() { qHeld = false; recover() }()
		statusCmd([]string{"--all"})
	})
	for _, want := range []string{"xland-00", "착지 beef0001", "clean-000", "끝남", "sent-000", "되돌려줌", "dead-a", "꺼져 죽음 — hc-fill revive dead-a"} {
		if !strings.Contains(all, want) {
			t.Errorf("status --all에 %q 없음", want)
		}
	}
	for _, l := range strings.Split(all, "\n") {
		if strings.HasPrefix(l, "xland-") && strings.Contains(l, "모름") {
			t.Errorf("꺼진 기계의 착지한 줄이 모름: %q", l)
		}
	}

	// state: up 수는 떠 있는 줄만, 끝난 줄은 end로 세고 기본 출력에서 숨김. 같은 줄 단계는 status와 같은 글
	s := stateCollect(now)
	tr := opsstate.Trim(s, knobInt("state_done"))
	var names []string
	for _, l := range tr.Lanes {
		names = append(names, l.Name)
	}
	t.Logf("state 대기열 수 %v · 기본 레인 %v · 숨김 %d", s.Queue.Counts, names, tr.Hidden.Lanes)
	if s.Queue.Counts["up"] != 3 || s.Queue.Counts["end"] != 650 || s.Queue.Counts["sent"] != 0 {
		t.Errorf("state 대기열 수: %v", s.Queue.Counts)
	}
	if strings.Join(names, ",") != "live-a,dead-a,unk-a" || tr.Hidden.Lanes != 550 {
		t.Errorf("state 기본 레인: %v 숨김 %d", names, tr.Hidden.Lanes)
	}
	for _, l := range s.Lanes {
		if l.Name == "xland-07" && (l.Open || !l.Done || !strings.HasPrefix(l.Stage, "착지 beef0001")) {
			t.Errorf("꺼진 기계의 착지한 줄(state): %+v", l)
		}
		if l.Name == "land-001" && (l.Kind != kDone || !strings.HasPrefix(l.Stage, "착지 abcdef12")) {
			t.Errorf("착지한 줄이 다른 단계(state): %+v", l)
		}
	}

	// ls: 끝난 줄은 연결과 상관없이 끝 칸 글(상태 칸은 status 단계와 같은 글 — ht-status-one-stage)
	lsOut := captured(t, func() {
		defer func() { recover() }()
		lsCmd(nil)
	})
	for _, l := range strings.Split(lsOut, "\n") {
		if strings.HasPrefix(l, "xland-03 ") && (!strings.Contains(l, "착지 beef0001 ") || strings.Contains(l, "모름")) {
			t.Errorf("ls 꺼진 기계의 착지한 줄: %q", l)
		}
		if strings.HasPrefix(l, "dead-a ") && !strings.Contains(l, "꺼져 죽음") {
			t.Errorf("ls 꺼져 죽은 줄: %q", l)
		}
	}

	// 넘기기(liveOn): 꺼진 기계의 끝난 줄은 모름이 아니다
	live, unk := liveOn(nil, "w", "x")
	if strings.Join(live, ",") != "live-a" || len(unk) != 0 {
		t.Errorf("liveOn: 떠 있음 %v 모름 %v", live, unk)
	}
}
