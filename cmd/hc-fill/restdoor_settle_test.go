package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/rest"
)

// 감사 atpg0ux 중간 1: 모름에는 곧 풀리는 것(판 점검 전·묻기 실패 등)과 그 세션이 끝날 때까지 안 풀리는 것(설치본과 다른 옛 판 「잴 수 없음」·
// 점검에서 틀린 판)이 섞여 있다. 안 풀리는 모름, 그리고 restUnknownMax 넘게 이어진 모름은 판정에서 옛 동작(턴 끝 = 쉼)으로 — 자리를 영구히
// 쥐거나 멈춤 알림을 영구히 끄지 않는다. 곧 풀리는 모름은 그 전까지 미룬다

const (
	restSkipLine = "REST\tunknown\ts1\t이 판은 잴 수 없음(claude-2.0.1_hc-0.1.22 — 설치본과 다른 옛 판, 실물 점검 안 함)\tend"
	restFailLine = "REST\tunknown\ts1\t이 판은 실물 점검에서 틀림(claude-2.0.1_hc-0.1.22)\tend"
	restPendLine = "REST\tunknown\ts1\t이 판은 아직 확인 안 됨(claude-2.0.1_hc-0.1.22)\tend"
)

// 가르기: 안 풀리는 모름은 바로 쉼(까닭을 남김), 곧 풀리는 모름은 상한 전까지 모름·넘으면 쉼, 활동·쉼은 그대로
func TestRestSettle(t *testing.T) {
	now := time.Now().Unix()
	old := now - int64(restUnknownMax/time.Second) - 1
	for _, c := range []struct {
		v     rest.Verdict
		since int64
		want  rest.State
	}{
		{rest.Parse(restSkipLine, 0), now, rest.Quiet},
		{rest.Parse(restFailLine, 0), now, rest.Quiet},
		{rest.Verdict{Sig: "판 모름(세션 판 - · hc 0.1.22)"}, now, rest.Quiet},
		{rest.Verdict{Sig: "Claude인데 세션 자료 없음"}, 0, rest.Quiet},
		{rest.Parse(restPendLine, 0), now, rest.Unknown},
		{rest.Parse(restPendLine, 0), old, rest.Quiet},
		{rest.Parse(restOldLine, 0), now, rest.Unknown}, // 옛 판 hc-sweep — 배포가 끝나면 풀린다
		{rest.Parse(restOldLine, 0), old, rest.Quiet},
		{rest.Verdict{Sig: restWhyPending}, 0, rest.Unknown},
		{rest.Verdict{Sig: "연결 안 됨(w9) — 묻지 않음"}, now, rest.Unknown},
		{rest.Verdict{Sig: "배경 작업을 쥔 프로세스 못 읽음"}, 0, rest.Unknown},
		{rest.Parse(restBusyBg, 0), old, rest.Busy},
	} {
		got := restSettle(c.v, c.since, now)
		if got.State != c.want {
			t.Errorf("%q(시작 %d): %v, 바람 %v", c.v.Sig, now-c.since, got.State, c.want)
		}
		if c.want == rest.Quiet && c.v.State == rest.Unknown && !strings.Contains(got.Sig, "쉼 모름("+c.v.Sig+")") {
			t.Errorf("쉼으로 친 까닭이 남아야: %q", got.Sig)
		}
	}
}

// 바퀴를 넘는 모름의 시작: 바퀴마다 rest.tsv에 이어 적고, 상한을 넘으면 그 바퀴부터 판정은 쉼. 모름이 풀리면 시작을 지운다
func TestRestTickUnknownSince(t *testing.T) {
	rdKit(t)
	wr(t, Q, strings.Join([]string{"l-a", "app", "b", "-", "-", "up", "m", "m/a1", "-", "t", "-", "-", "normal", "-", "-", "-", "r"}, "\t")+"\n")
	TERMS = []Term{{"m", "m/a1", "claude-code", "l-a", "done", "/"}}
	restSay(t, DATA, "a1", restOldLine)
	restTick()
	if v := restOf("m/a1"); v.State != rest.Unknown {
		t.Fatalf("첫 바퀴: 곧 풀리는 모름은 미룸 %+v", v)
	}
	rows := readRows(DATA + "/rest.tsv")
	if len(rows) != 1 || !isDigits(rows[0].F(rsSince)) {
		t.Fatalf("모름 시작을 적어야: %q", rows)
	}
	start := int64(atoi10(rows[0].F(rsSince)))
	restTick() // 두 번째 바퀴 — 시작을 이어 적음
	if r := readRows(DATA + "/rest.tsv"); r[0].F(rsSince) != rows[0].F(rsSince) {
		t.Fatalf("시작을 이어야: %q → %q", rows[0].F(rsSince), r[0].F(rsSince))
	}
	// 상한 넘게 이어짐(지난 바퀴 기록의 시작을 앞당김) → 판정은 쉼, 바퀴 밖 읽기도 같다
	r := readRows(DATA + "/rest.tsv")
	r[0] = r[0].Set(rsSince, strconv.FormatInt(start-int64(restUnknownMax/time.Second)-5, 10))
	wr(t, DATA+"/rest.tsv", r[0].Line()+"\n")
	restTick()
	if v := restOf("m/a1"); v.State != rest.Quiet || !strings.Contains(v.Sig, "턴 끝을 쉼으로 침") {
		t.Fatalf("상한 넘은 모름: 쉼 %+v", v)
	}
	RESTSEEN = nil
	if v := restLast("m/a1", "l-a"); v.State != rest.Quiet {
		t.Fatalf("바퀴 밖도 같은 값: %+v", v)
	}
	// 풀리면 시작을 지운다
	restSay(t, DATA, "a1", "")
	restTick()
	if r := readRows(DATA + "/rest.tsv"); r[0].F(rsSince) != "-" || r[0].F(rsSt) != "quiet" {
		t.Fatalf("풀린 뒤: %q", r)
	}
}

// 안 풀리는 모름(옛 판 Skip·틀린 판) — 다섯 판정이 옛 동작으로: 자리 안 셈, 판정 없음 세기, 완료 뒤 멈춤 알림, 판정 미수거 넘김, lane-done
func TestRestDoorPersistentUnknown(t *testing.T) {
	for _, line := range []string{restSkipLine, restFailLine} {
		// 자리 셈
		rdKit(t)
		HOME, AGENT, dry = t.TempDir(), "claude-code", true
		ROWS = []Row{pad16("lb", "p", "/b.md", "-", "-", "up", "m", "m/b")}
		TERMS = []Term{{"m", "m/b", "claude-code", "lb", "done", "/"}}
		restSay(t, DATA, "b", line)
		countSeats()
		ROWS = nil
		if len(SEATS) != 0 || strings.Join(SREST, ",") != "m" {
			t.Fatalf("%q 자리: 안 셈이어야 SEATS %q SREST %q", line, SEATS, SREST)
		}
		// 판정 없음 세기
		rdKit(t)
		AT, TERMS, AUNK, EV = DATA+"/audit.tsv", []Term{{"m", "m/audit-a1", "claude-code", "audit-a1", "done", "/"}}, nil, nil
		wr(t, Q, strings.Join([]string{"audit-a1", "app", "b", "-", "m", "up", "m", "m/audit-a1", "-", "t", "-", "-", "urgent", "no-early", "audit=w1", "-", "r1"}, "\t")+"\n")
		wr(t, AT, strings.Join([]string{"a1", "w1", "1", "w1@1700000000000", auTSha, "m", "m/w1", "queued", "0", "-", "0", "0", "-", "-", "0", "-", "-"}, "\t")+"\n")
		restSay(t, DATA, "audit-a1", line)
		r := arow("a1")
		auAid, auLn, auRnd, auPrun, auSha, auAm, auPa, auAst = r.F(atID), r.F(atLane), r.F(atRound), r.F(atRun), r.F(atSHA), r.F(atMach), r.F(atAddr), r.F(atState)
		auAfx, auAv, auAwk, auAwt, auAlc, auAlw, auAnv, auAfl = r.F(atFixes), r.F(atVerdict), r.F(atWakes), r.F(atWaited), r.F(atChecked), r.F(atWoke), r.F(atNoVerdict), r.F(atFlags)
		captured(t, aRound)
		if got := arow("a1"); got.F(atNoVerdict) != "1" {
			t.Fatalf("%q 판정 없음: 세야 %q", line, got.F(atNoVerdict))
		}
		// 완료 뒤 멈춤
		s := lmFx(t, "done")
		restSay(t, DATA, "ln", line)
		stallTick()
		if got := s.sent(); len(got) != 1 || !strings.Contains(got[0], "완료 뒤 멈춤") {
			t.Fatalf("%q 완료 뒤 멈춤: 알림 한 번 %q", line, got)
		}
		// 판정 미수거
		a := ACKMAX
		st := stSetup(t, "done")
		var keep []string
		for _, l := range confLines {
			if !strings.HasPrefix(l, "auto_submit") {
				keep = append(keep, l)
			}
		}
		confLines, ACKMAX = keep, 0
		st.ev("완료", "abababab")
		restSay(t, st.dir, "w1", line)
		st.round()
		ACKMAX = a
		if !strings.Contains(st.logged(), "수거하지 않는다") {
			t.Fatalf("%q 판정 미수거: 지휘로\n%s", line, st.logged())
		}
		// lane-done(바퀴 밖 단계 글)
		RESTSEEN = nil
		os.WriteFile(DATA+"/rest.tsv", []byte(restRow("t1", "l-x", "done", "unknown", rest.Parse(line, 0).Sig)), 0o644)
		stage := stStage(stIn{State: "up", Live: "done", Pos: -1, Rest: restLast("t1", "l-x")})
		its := opsstate.Advise(opsstate.State{Lanes: []opsstate.Lane{{Name: "l-x", Machine: "box", Stage: stage, Open: true}}},
			opsstate.Facts{Addr: map[string]string{"l-x": "t1"}}, opsstate.Thresholds{StageMin: 90})
		got := false
		for _, x := range its {
			got = got || x.Kind == "lane-done"
		}
		if !got || !strings.Contains(stage, "쉼 모름(") {
			t.Fatalf("%q lane-done: 내야(단계 글에 까닭) %q %v", line, stage, opsstate.Summaries(its))
		}
	}
}

// 낮음 2: 바퀴 안에서 연결 안 된 기계의 터미널은 묻지 않는다(hc exec 0번) — 곧 풀리는 모름
func TestRestOfDisconnectedNoAsk(t *testing.T) {
	rdKit(t)
	restTick()
	if v := restOf("w9/t1"); v.State != rest.Unknown || !strings.HasPrefix(v.Sig, "연결 안 됨(w9)") {
		t.Fatalf("끊긴 기계: %+v", v)
	}
	if b, _ := os.ReadFile(DATA + "/hc.log"); len(b) != 0 {
		t.Fatalf("묻지 않아야: %s", b)
	}
}

// 감사 atpg2s5 낮음 3: 60분 상한의 시계는 바퀴가 판정을 정한 턴 끝 모두에 간다 — 끊긴 기계의 터미널(묻지 않음 · 「연결 안 됨」 모름)도 rest.tsv에
// 줄과 시작을 남겨, 한 바퀴 끊겼다 다시 이어져도 시계가 처음부터 다시 가지 않고 상한을 넘으면 판정은 쉼
func TestRestTickDisconnectedSince(t *testing.T) {
	rdKit(t)
	wr(t, Q, strings.Join([]string{"l-b", "app", "b", "-", "-", "up", "w1", "w1/b1", "-", "t", "-", "-", "normal", "-", "-", "-", "r"}, "\t")+"\n")
	TERMS = []Term{{"w1", "w1/b1", "claude-code", "l-b", "done", "/"}}
	restSay(t, DATA, "b1", restOldLine)
	restTick() // 이어진 바퀴 — 물어서 모름, 시작 적음
	r := readRows(DATA + "/rest.tsv")
	if len(r) != 1 || !isDigits(r[0].F(rsSince)) {
		t.Fatalf("첫 바퀴: 모름 시작을 적어야 %q", r)
	}
	start := r[0].F(rsSince)
	os.Remove(DATA + "/hc.log")
	CONN = []string{"w2"} // w1이 한 바퀴 끊김
	restTick()
	if b, _ := os.ReadFile(DATA + "/hc.log"); len(b) != 0 {
		t.Fatalf("끊긴 기계는 묻지 않아야: %s", b)
	}
	if v := restOf("w1/b1"); v.State != rest.Unknown || !strings.HasPrefix(v.Sig, "연결 안 됨(w1)") {
		t.Fatalf("끊긴 바퀴: 곧 풀리는 모름 %+v", v)
	}
	if r = readRows(DATA + "/rest.tsv"); len(r) != 1 || r[0].F(rsSince) != start || r[0].F(rsSt) != "unknown" {
		t.Fatalf("끊긴 바퀴도 줄과 시작을 이어야(%s): %q", start, r)
	}
	CONN = []string{"w1", "w2"} // 다시 이어짐 — 시계는 처음부터가 아님
	restTick()
	if r = readRows(DATA + "/rest.tsv"); len(r) != 1 || r[0].F(rsSince) != start {
		t.Fatalf("다시 이어진 바퀴: 시작 %s를 이어야 %q", start, r)
	}
	// 끊긴 채로 상한을 넘김 → 판정은 쉼(바퀴 안·밖 같은 값)
	wr(t, DATA+"/rest.tsv", r[0].Set(rsSince, strconv.FormatInt(int64(atoi10(start))-int64(restUnknownMax/time.Second)-5, 10)).Line()+"\n")
	CONN = []string{"w2"}
	restTick()
	if v := restOf("w1/b1"); v.State != rest.Quiet || !strings.Contains(v.Sig, "연결 안 됨(w1)") {
		t.Fatalf("상한 넘은 끊김 모름: 쉼 %+v", v)
	}
	RESTSEEN = nil
	if v := restLast("w1/b1", "l-b"); v.State != rest.Quiet {
		t.Fatalf("바퀴 밖도 같은 값: %+v", v)
	}
}
