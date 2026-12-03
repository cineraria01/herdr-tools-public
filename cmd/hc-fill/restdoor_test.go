package main

import (
	"os"
	"strings"
	"testing"

	"herdr-tools/internal/rest"
)

// ht-rest-one-door 합격 기준: 턴은 끝났지만(done·idle) 배경 검증이 도는 가짜 터미널(가짜 hc-sweep이 「배경 작업 1개 도는 중」)을 대기열의 판정
// 모두가 「일함」으로 본다 — 자리를 세고, 넘기지·깨우지·거두지·알리지 않는다. 배경이 끝나면(쉼) 지금 동작 그대로, 모름이면 미룬다.
// 한 바퀴에 터미널마다 묻기는 한 번이고 기계마다 hc exec 한 번이다

const restBusyBg = "REST\tbusy\ts1\t배경 작업 1개 도는 중\tend"

// rdKit: DATA·가짜 hc-sweep(restFake)·가짜 hc(exec는 이 기계에서 그대로 — 기계 이름을 hc.log에)를 PATH 앞에
func rdKit(t *testing.T) {
	t.Helper()
	setData(t)
	t.Setenv("PATH", DATA+":"+os.Getenv("PATH"))
	wr(t, DATA+"/hc", "#!/bin/sh\n[ \"$1\" = exec ] || exit 1\necho \"$3\" >>'"+DATA+"/hc.log'\nwhile [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\"\n")
	if err := os.Chmod(DATA+"/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	oL, oC, oD, oT := LOCAL, CONN, dry, TERMS
	t.Cleanup(func() { LOCAL, CONN, dry, TERMS, RESTSEEN = oL, oC, oD, oT, nil })
	LOCAL, CONN, dry = "m", []string{"w1", "w2"}, false
}

func rdCalls() []string {
	b, _ := os.ReadFile(DATA + "/rest.calls")
	return lines(strings.TrimRight(string(b), "\n"))
}

// 바퀴 한 번: 대기열 주소의 턴 끝 터미널만, 기계마다 hc-sweep 한 번(이 기계는 바로, 다른 기계는 hc exec 한 번). 같은 바퀴 뒤 판정은 다시 안 묻는다.
// rest.tsv에 적고 바퀴 밖 읽기(restLast)가 같은 값을 본다
func TestRestDoorOneAskPerMachine(t *testing.T) {
	rdKit(t)
	q := []string{}
	for _, a := range []string{"m/a1", "w1/b1", "w1/b2", "w2/c1", "m/x"} {
		q = append(q, strings.Join([]string{"l-" + a[strings.IndexByte(a, '/')+1:], "app", "b", "-", "-", "up", a[:strings.IndexByte(a, '/')], a, "-", "t", "-", "-", "normal", "-", "-", "-", "r"}, "\t"))
	}
	wr(t, Q, strings.Join(q, "\n")+"\n")
	TERMS = []Term{{"m", "m/a1", "claude-code", "l-a1", "done", "/"}, {"w1", "w1/b1", "claude-code", "l-b1", "done", "/"},
		{"w1", "w1/b2", "claude-code", "l-b2", "idle", "/"}, {"w2", "w2/c1", "claude-code", "l-c1", "done", "/"},
		{"m", "m/x", "claude-code", "l-x", "working", "/"}, {"w1", "w1/nq", "claude-code", "nq", "done", "/"}} // nq: 대기열 밖
	restSay(t, DATA, "b1", restBusyBg)
	restTick()
	calls := rdCalls()
	if strings.Join(calls, "|") == "" || len(calls) != 3 {
		t.Fatalf("기계마다 한 번(m a1 · w1 b1 b2 · w2 c1): %q", calls)
	}
	for _, want := range []string{"a1", "b1 b2", "c1"} {
		if !has(calls, want) {
			t.Fatalf("부름 %q 없음: %q", want, calls)
		}
	}
	for a, w := range map[string]rest.State{"m/a1": rest.Quiet, "w1/b1": rest.Busy, "w1/b2": rest.Quiet, "w2/c1": rest.Quiet} {
		if v := restOf(a); v.State != w {
			t.Fatalf("%s: %+v, 바람 %v", a, v, w)
		}
	}
	if _, ok := RESTSEEN["m/x"]; ok {
		t.Fatal("턴 중(working)은 묻지 않는다")
	}
	if len(rdCalls()) != 3 {
		t.Fatalf("같은 바퀴의 판정이 다시 물음: %q", rdCalls())
	}
	// 바퀴 밖(상태 한 장·status): 같은 값, 이 바퀴가 안 물은 턴 끝은 「바퀴 확인 전」, 묻지 않는다
	RESTSEEN = nil
	if v := restLast("w1/b1", "l-b1"); v.State != rest.Busy || v.Sig != "배경 작업 1개 도는 중" {
		t.Fatalf("rest.tsv 읽기: %+v", v)
	}
	if v := restLast("w1/nq", "nq"); v.State != rest.Unknown || v.Sig != restWhyPending {
		t.Fatalf("안 물은 턴 끝: %+v", v)
	}
	if len(rdCalls()) != 3 {
		t.Fatalf("바퀴 밖 읽기가 물음: %q", rdCalls())
	}
}

// 자리 셈: 턴 끝 + 배경 일 → 셈(사용자 결정 12-03), 쉼 → 안 셈, 모름 → 셈(비우기 미룸). 쉬기 시작한 때(held — 「쉰 지 n분」)는 정말 쉼일 때만
func TestRestDoorSeats(t *testing.T) {
	rdKit(t)
	HOME, AGENT = t.TempDir(), "claude-code"
	dry = true
	ROWS = []Row{pad16("lq", "p", "/b.md", "-", "-", "up", "m", "m/q"), pad16("lb", "p", "/b.md", "-", "-", "up", "m", "m/b"),
		pad16("lu", "p", "/b.md", "-", "-", "up", "m", "m/u")}
	t.Cleanup(func() { ROWS = nil })
	TERMS = []Term{{"m", "m/q", "claude-code", "lq", "done", "/"}, {"m", "m/b", "claude-code", "lb", "done", "/"}, {"m", "m/u", "claude-code", "lu", "idle", "/"}}
	restSay(t, DATA, "b", restBusyBg)
	restSay(t, DATA, "u", restOldLine)
	countSeats()
	if strings.Join(SEATS, ",") != "m,m" || strings.Join(SREST, ",") != "m" {
		t.Fatalf("자리 m,m(배경 일·모름) · 쉼 m(쉼만): SEATS %q SREST %q", SEATS, SREST)
	}
	if len(HNEW) != 1 || !strings.HasPrefix(HNEW[0], "m/q\t") {
		t.Fatalf("쉬기 시작한 때는 정말 쉬는 m/q만: %q", HNEW)
	}
	if n := len(rdCalls()); n != 3 {
		t.Fatalf("터미널마다 한 번: %d", n)
	}
	// 배경이 끝나면(쉼) 지금 동작 그대로 — 안 셈
	restSay(t, DATA, "b", "")
	RESTSEEN = nil
	countSeats()
	if strings.Join(SEATS, ",") != "m" || strings.Join(SREST, ",") != "m,m" {
		t.Fatalf("배경 끝: SEATS %q SREST %q", SEATS, SREST)
	}
}

// 감사 「판정 없음」: 감사 터미널이 턴 끝인데 배경 일이 돌면 아직 감사 중(세지 않음), 쉼이면 센다(지금 그대로), 모름이면 그 바퀴 미룸(세지도 지우지도 않음)
func TestRestDoorAuditNoVerdict(t *testing.T) {
	for _, c := range []struct {
		line, want string
	}{{restBusyBg, "0"}, {"", "1"}, {restOldLine, "2"}} {
		rdKit(t)
		AT, TERMS, AUNK, EV = DATA+"/audit.tsv", []Term{{"m", "m/audit-a1", "claude-code", "audit-a1", "done", "/"}}, nil, nil
		wr(t, Q, strings.Join([]string{"audit-a1", "app", "b", "-", "m", "up", "m", "m/audit-a1", "-", "t", "-", "-", "urgent", "no-early", "audit=w1", "-", "r1"}, "\t")+"\n")
		wr(t, AT, strings.Join([]string{"a1", "w1", "1", "w1@1700000000000", auTSha, "m", "m/w1", "queued", "0", "-", "0", "0", "-", "-", "2", "-", "-"}, "\t")+"\n")
		restSay(t, DATA, "audit-a1", c.line)
		r := arow("a1")
		auAid, auLn, auRnd, auPrun, auSha, auAm, auPa, auAst = r.F(atID), r.F(atLane), r.F(atRound), r.F(atRun), r.F(atSHA), r.F(atMach), r.F(atAddr), r.F(atState)
		auAfx, auAv, auAwk, auAwt, auAlc, auAlw, auAnv, auAfl = r.F(atFixes), r.F(atVerdict), r.F(atWakes), r.F(atWaited), r.F(atChecked), r.F(atWoke), r.F(atNoVerdict), r.F(atFlags)
		auAnv = "0"
		aupd("a1", cv{atNoVerdict, "0"})
		if c.line == restOldLine { // 모름: 앞 바퀴 수를 그대로 둔다
			auAnv = "2"
			aupd("a1", cv{atNoVerdict, "2"})
		}
		out := captured(t, aRound)
		if got := arow("a1"); got.F(atState) != "queued" || got.F(atNoVerdict) != c.want {
			t.Fatalf("%q: 판정 없음 바퀴 %q, 바람 %q\n%s", c.line, got.F(atNoVerdict), c.want, out)
		}
		if c.line == restOldLine && !strings.Contains(out, "감사 판정 없음 미룸") {
			t.Fatalf("모름: 미룸 줄 없음\n%s", out)
		}
	}
}

// 반송 주인: 턴 끝 + 배경 일 → 일함(「손 놓음」으로 거두지 않음), 모름 → 모름, 쉼 → 쉼(지금 그대로)
func TestRestDoorRelandOwner(t *testing.T) {
	for line, want := range map[string]string{restBusyBg: "일함", restOldLine: "모름", "": "쉼"} {
		rdKit(t)
		TERMS = []Term{{"m", "m/o1", "claude-code", "ln", "done", "/"}}
		restSay(t, DATA, "o1", line)
		if st, _ := relandRun("m/o1", "ln", "app", "1-ln"); st != want {
			t.Fatalf("%q: %s, 바람 %s", line, st, want)
		}
	}
}

// 완료 뒤 멈춤(조사 J-8): 턴 끝인데 배경 검증이 돌면 알리지 않는다 — 배경이 끝나면 지금처럼 알린다
func TestRestDoorStallAfterDone(t *testing.T) {
	s := lmFx(t, "done")
	restSay(t, DATA, "ln", restBusyBg)
	stallTick()
	if got := s.sent(); len(got) != 0 {
		t.Fatalf("배경 검증 중인 레인에 멈춤 알림: %q", got)
	}
	restSay(t, DATA, "ln", "")
	RESTSEEN = nil
	stallTick()
	if got := s.sent(); len(got) != 1 || !strings.Contains(got[0], "완료 뒤 멈춤") {
		t.Fatalf("배경이 끝난 뒤 멈춤 알림 한 번: %q", got)
	}
}

// 판정 미수거(조사 J-8): 판정을 전한 뒤 ACKMAX가 지나도 레인이 움직이면(턴 끝 + 배경 검증) 지휘로 넘기지 않는다 — 배경이 끝나 쉬면 지금처럼 넘긴다
func TestRestDoorNoAck(t *testing.T) {
	a := ACKMAX
	t.Cleanup(func() { ACKMAX = a })
	s := stSetup(t, "done")
	var keep []string
	for _, l := range confLines {
		if !strings.HasPrefix(l, "auto_submit") { // 대기열 대신 제출이 먼저 가져가지 않게
			keep = append(keep, l)
		}
	}
	confLines, ACKMAX = keep, 0
	s.ev("완료", "abababab")
	restSay(t, s.dir, "w1", restBusyBg)
	out := s.round()
	if strings.Contains(s.logged(), "수거하지 않는다") || !strings.Contains(out, "판정 미수거 알림 미룸") {
		t.Fatalf("배경 검증 중: 미수거를 넘기지 않아야\n%s\n%s", out, s.logged())
	}
	restSay(t, s.dir, "w1", "")
	RESTSEEN = nil
	s.round()
	if !strings.Contains(s.logged(), "수거하지 않는다") {
		t.Fatalf("쉼: 미수거를 지휘로\n%s", s.logged())
	}
}

// 끝났는데 보고 없음 깨우기(nudge): done이어도 안에서 일이 돌거나 모르면 안 보냄, 쉼이면 지금처럼 보냄
func TestRestDoorNudge(t *testing.T) {
	k, f := nudgeKit(t)
	nudgeGet(t, f, "lane-a", "done")
	bin := k.bin[:strings.LastIndexByte(k.bin, '/')]
	ehPut(t, bin+"/hc-sweep", "#!/bin/sh\ncat '"+f+"/rest.line'\n", 0o755)
	for _, line := range []string{restBusyBg, restOldLine} {
		ehPut(t, f+"/rest.line", line+"\n", 0o644)
		if _, se, rc := k.run(t, "nudge", "lane-a"); rc != 1 || !strings.Contains(se, "턴 끝(done)이지만") || len(nudgeSent(f)) != 0 {
			t.Fatalf("%q: 안 보냄(종료 1)이어야 — %d %q %q", line, rc, se, nudgeSent(f))
		}
	}
	ehPut(t, f+"/rest.line", "REST\tquiet\ts1\t-\tend\n", 0o644)
	if _, se, rc := k.run(t, "nudge", "lane-a"); rc != 0 || len(nudgeSent(f)) != 1 {
		t.Fatalf("쉼: 보냄 — %d %q %q", rc, se, nudgeSent(f))
	}
}

// 쉰 앞 레인(선행 판정 predState): 선행 레인이 턴 끝이지만 안에서 일이 돌면 진행 중, 모르면 「쉰 지 n분」 멈춤 판정을 미룬다. 쉼이면 지금 그대로
func TestRestDoorPredState(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{restBusyBg, "go\t진행 중(done · 배경 작업 1개 도는 중)"},
		{restOldLine, "go\t턴 끝 — 쉼 모름("},
		{"", "stop\t쉰 지 "},
	} {
		rdKit(t)
		oh, ohn, ohw := HOLD, HNOW, HNEW
		t.Cleanup(func() { HOLD, HNOW, HNEW = oh, ohn, ohw })
		confLines = nil
		wr(t, Q, strings.Join([]string{"pre", "app", "b", "-", "-", "up", "m", "m/p1", "-", "t", "-", "-", "normal", "-", "-", "-", "r1"}, "\t")+"\n")
		TERMS = []Term{{"m", "m/p1", "claude-code", "pre", "done", "/"}}
		restSay(t, DATA, "p1", c.line)
		HOLD, HNOW, HNEW = 60, nowUnix(), []string{"m/p1\t" + itoa(nowUnix()-2*3600)}
		predState("pre", "app")
		if !strings.HasPrefix(PSV, c.want) {
			t.Fatalf("%q: PSV %q, 바람 머리 %q", c.line, PSV, c.want)
		}
	}
}

// 바퀴 밖 상태 글: 턴 끝은 「작업 중」이라 부르지 않는다 — 배경 일 기다림·턴 끝 보고 없음·쉼 모름(바퀴 확인 전 포함)
func TestRestDoorStageWords(t *testing.T) {
	for _, c := range []struct {
		v    rest.Verdict
		want string
	}{
		{rest.Verdict{State: rest.Busy, Sig: "배경 작업 1개 도는 중"}, "배경 일 기다림(done · 배경 작업 1개 도는 중)"},
		{rest.Verdict{State: rest.Quiet}, "턴 끝(done) — 보고 없음"},
		{rest.Verdict{Sig: restWhyPending}, "턴 끝(done) — 쉼 모름(바퀴 확인 전)"},
	} {
		if got := stStage(stIn{State: "up", Live: "done", Pos: -1, Rest: c.v}); got != c.want {
			t.Errorf("%+v: %q, 바람 %q", c.v, got, c.want)
		}
	}
}
