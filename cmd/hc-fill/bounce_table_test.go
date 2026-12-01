package main

// ht-bounce-state: 반송 상태 × 사건 표(bounce_state.go bnTable)가 문서 표(docs/hc-fill/bounce.md 「상태 × 사건」)와 글자까지 같고, 칸마다 적은 시험이
// 이 꾸러미에 있는지(병합기 순서 표 TestLandFlyOrderTable과 같은 꼴). 장부 줄의 뜻(옛 꼴 포함)과 표 칸 장면 시험도 여기

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// bnTableRows: 코드 표를 문서 표 줄로(머리·줄마다 「| 상태 | 칸 | … |」, 없는 칸 「—」, 칸 = 글 + 시험 이름 `…`)
func bnTableRows() (string, []string, int, int) {
	head := "| 상태 \\ 사건 |"
	for _, e := range bnEvents {
		head += " " + string(e) + " |"
	}
	var rows []string
	cells, dash := 0, 0
	for _, s := range bnSts {
		row := "| " + string(s) + " |"
		for _, e := range bnEvents {
			x, ok := bnStep(s, e)
			if !ok {
				row += " — |"
				dash++
				continue
			}
			cells++
			txt := x.Text
			for _, tn := range x.Tests {
				txt += " `" + tn + "`"
			}
			row += " " + txt + " |"
		}
		rows = append(rows, row)
	}
	return head, rows, cells, dash
}

func TestBounceStateTable(t *testing.T) {
	doc, err := os.ReadFile("../../docs/hc-fill/bounce.md")
	if err != nil {
		t.Fatal(err)
	}
	_, sec, _ := strings.Cut(string(doc), "## 상태 × 사건")
	head, rows, cells, dash := bnTableRows()
	if !strings.Contains(sec, head) {
		t.Errorf("문서 표 머리가 다르다 — 바람 %s", head)
	}
	var src strings.Builder
	fs, _ := os.ReadDir(".")
	for _, f := range fs {
		if strings.HasSuffix(f.Name(), "_test.go") {
			b, _ := os.ReadFile(f.Name())
			src.Write(b)
		}
	}
	tests := map[string]bool{}
	for _, r := range rows {
		if !strings.Contains(sec, r+"\n") {
			t.Errorf("문서 표에 이 줄이 없다:\n%s", r)
		}
	}
	for _, s := range bnSts {
		for _, e := range bnEvents {
			x, ok := bnStep(s, e)
			if !ok {
				continue
			}
			if len(x.Tests) == 0 || !strings.HasPrefix(x.Text, string(x.Next)) && x.Do != bdIntake {
				t.Errorf("%s × %s: 칸 글은 다음 상태로 시작하고 시험이 있어야: %+v", s, e, x)
			}
			for _, tn := range x.Tests {
				tests[tn] = true
				if !strings.Contains(src.String(), "\nfunc "+tn+"(t *testing.T)") {
					t.Errorf("%s × %s: 시험 %s 가 없다", s, e, tn)
				}
			}
		}
	}
	if n := strings.Count(sec, "\n| "); n < len(rows)+1 {
		t.Errorf("문서 표 줄 수 %d — 바람 머리+%d", n, len(rows))
	}
	t.Logf("상태 × 사건 표: 상태 %d × 사건 %d = 칸 %d(일어나는 칸 %d · — %d) · 칸이 적은 시험 %d개", len(bnSts), len(bnEvents), cells+dash, cells, dash, len(tests))
}

// 장부 줄의 뜻(bnFold — 문서 「장부 줄의 뜻」 표): 지금 꼴과 옛 판 꼴 줄이 접히는 상태. 닫힌 뒤의 열린 줄은 무시, 닫힘 줄은 마지막 것
func TestBounceLedgerMeaning(t *testing.T) {
	fold := func(s string) bnRec {
		var rs []Row
		for _, l := range lines(s) {
			rs = append(rs, splitRow(l))
		}
		b := bnLedger(rs)
		if len(b) != 1 {
			t.Fatalf("반송 하나여야: %q %+v", s, b)
		}
		return b[0]
	}
	for _, c := range []struct {
		rows        string
		st          bnSt
		close, own  string
		prev        string
		ownRow, cnt bool
	}{
		{"9-a\ta\ta\t보냄\tm/t1\tt", bsAssigned, "", "m/t1", "", false, true},
		{"9-a\ta\ta\t보냄\tm/t1\tt\n9-a\ta\ta\t알림\t보냄\tt\n9-a\ta\ta\t기다림\tm/t1\tt", bsAssigned, "", "m/t1", "", false, true},
		{"9-a\ta\ta\t보냄\tm/t1\tt\n9-a\ta\ta\t주인\tm/t2\tt", bsAssigned, "", "m/t2", "", false, true},
		{"9-a\ta\ta\t보냄\tm/t1\tt\n9-a\ta\ta\t다시 띄움\ta\tt", bsAwait, "", "", "m/t1", false, true},
		{"9-a\ta\ta\t다시 띄움\ta\tt", bsAwait, "", "", "", false, true}, // 옛 판: 주인 줄 없는 다시 띄움 — 주인 없음(띄움 대기)
		{"9-a\ta\ta\t다시 띄움\ta\tt\n9-a\ta\ta\t주인\tm/t3\tt", bsFixing, "", "m/t3", "", false, true},
		{"9-a\ta\ta\t넣음\ta-reland\tt", bsFixing, "", "a-reland", "", true, true},
		{"9-a\ta\ta\t보냄\tm/t1\tt\n9-a\ta\ta\t다시 냄\tm/t1\tt", bsResub, "", "m/t1", "", false, true},
		{"9-a\ta\ta\t착지 중\t-\tt", bsClosed, bcSuper, "", "", false, false}, // 옛 판: 손대지 않고 닫음 — 그 뜻 그대로
		{"9-a\ta\ta\t보냄\tm/t1\tt\n9-a\ta\ta\t넘김\tm/t1\tt", bsClosed, bcQuit, "m/t1", "", false, true},
		{"9-a\ta\ta\t상한\t-\tt", bsClosed, bcQuit, "", "", false, false},
		{"9-a\ta\ta\t상한\t-\tt\n9-a\ta\ta\t끝\t착지 a\tt", bsClosed, bcLand, "", "", false, false},
		{"9-a\ta\ta\t끝\t착지 a\tt\n9-a\ta\ta\t주인\tm/t9\tt", bsClosed, bcLand, "", "", false, false}, // 닫힌 뒤의 열린 줄은 무시
		{"9-a\ta\ta\t이미 main\t-\tt", bsClosed, bcLand, "", "", false, false},
		{"9-a\ta\ta\t줄 없음\t-\tt", bsClosed, bcDrop, "", "", false, false},
		{"9-a\ta\ta\t줄 바뀜\t-\tt", bsClosed, bcDrop, "", "", false, false},
		{"9-a\ta\ta\t없음\t-\tt", bsClosed, bcDrop, "", "", false, false},
		{"9-a\ta\ta\t다시 띄움\ta\tt\n9-a\ta\ta\t주인\tm/t3\tt\n9-a\ta\ta\t그만둠\t까닭\tt", bsClosed, bcQuit, "m/t3", "", false, true},
		{"9-a\ta\ta\t다시 띄움\ta\tt\n9-a\ta\ta\t넘어섬\t10-a\tt", bsClosed, bcSuper, "", "", false, true},
		{"9-a\ta\ta\t보냄\tm/t1\tt\n9-a\ta\ta\t지움\t줄 없음\tt", bsClosed, bcDrop, "m/t1", "", false, true},
		{"9-a\ta\ta\t옴\tbox/-\tt\tc1\t글\t-\t글", bsCame, "", "", "", false, false},
		{"9-a\ta\ta\t옴\tbox/-\tt\tc1\t글\t-\t모름\n9-a\ta\ta\t옴\tbox/-\tt\tc1\t글\t-\t글", bsCame, "", "", "", false, false}, // 두 번째 옴은 뜻 없음
		{"9-a\ta\ta\t옴\tbox/-\tt\tc1\t글\t-\t글\n9-a\ta\ta\t보냄\tm/t1\tt", bsAssigned, "", "m/t1", "", false, true},
		{"9-a\ta\ta\t옴\tbox/-\tt\tc1\t글\t-\t모름\n9-a\ta\ta\t그만둠\t참조 모름\tt", bsClosed, bcQuit, "", "", false, false},
	} {
		b := fold(c.rows)
		if b.St != c.st || b.Close != c.close || b.Owner != c.own || b.Prev != c.prev || b.OwnerRow != c.ownRow || b.Counted != c.cnt {
			t.Errorf("%q → %s %s 주인 %q 앞 %q 줄 %v 셈 %v, 바람 %s %s %q %q %v %v", c.rows, b.St, b.Close, b.Owner, b.Prev, b.OwnerRow, b.Counted, c.st, c.close, c.own, c.prev, c.ownRow, c.cnt)
		}
	}
	if b := fold("9-a\ta\ta\t다시 띄움\ta\tt\n9-a\ta\ta\t넘어섬\t꼴 밖 10-a\tt"); !b.endsRow() || fold("9-a\ta\ta\t넘어섬\t10-a\tt").endsRow() || fold("9-a\ta\ta\t지움\tx\tt").endsRow() {
		t.Fatalf("줄을 끝내는 닫힘: 꼴 밖 넘어섬만(넘어섬·지움은 아님)")
	}
	if b := fold("9-a\ta\ta\t넣음\ta-reland\tt"); !has(b.Names, "a-reland") {
		t.Fatalf("이어받기 줄 이름도 착지를 본다: %+v", b)
	}
	if b := fold("9-a\ta\ta\t옴\tbox/t2\tT\tc1\t글 refs/merge-failed/9-a \tk1\t모름"); b.EvFrom != "box/t2" || b.Msg != "글 refs/merge-failed/9-a " || b.EvKey != "k1" || !b.NoRef || b.At != "T" || b.Cmd != "c1" {
		t.Fatalf("옴 줄은 받아 적은 사건(보낸 곳·글·열쇠·참조 모름·사건 시각·받는 지휘): %+v", b)
	}
}

// bsState <레인> <상태>: 그 상태의 반송 하나를 장부·줄·터미널로 차린다(beFix 위) — 맡김(주인 here/t5 쉼), 띄움 대기(줄 반송됨 대기·절), 고치는 중
// (주인 here/t6 쉼, 줄 떠 있음), 다시 냄. 반송 이름을 돌려준다
func bsState(t *testing.T, lane string, st bnSt) string {
	t.Helper()
	n, _, _ := bsStateW(t, lane, st)
	return n
}

// bsStateW: bsState와 같되 작업 클론·git도(원격에 참조를 더 올릴 때)
func bsStateW(t *testing.T, lane string, st bnSt) (string, string, func(string, ...string)) {
	t.Helper()
	w, git, n := beFix(t, lane)
	TERMS[0].Status = "idle"
	switch st {
	case bsAssigned:
		bsLed(n, lane, "보냄", "here/t5", utcnow())
	case bsAwait:
		bsLed(n, lane, "다시 띄움", lane, utcnow())
		bsWaitRow(t, lane, n)
		OREC, TERMS = nil, nil
	case bsFixing:
		bsLed(n, lane, "다시 띄움", lane, utcnow())
		bsLed(n, lane, "주인", "here/t6", utcnow())
		qset(true, qrow(lane).F(qRID), lane, "up", "here", "here/t6", "-", "-", "")
		TERMS = []Term{{"here", "here/t6", "claude", lane, "idle", "-"}}
	case bsResub:
		bsLed(n, lane, "보냄", "here/t5", utcnow())
		bsLed(n, lane, "다시 냄", "here/t5", utcnow())
	}
	EV = []string{rlEv(bsAt(-time.Minute), lane, n, "착지 실패(종료 1)", "t9")}
	if b, ok := bnFor(lane); !ok || b.St != st {
		t.Fatalf("차림 %s: %+v", st, b)
	}
	return n, w, git
}

// 표 칸 「× 착지」: 맡김·띄움 대기·고치는 중·다시 냄에서 그 이름 착지 → 닫힘 착지(장부 끝), 띄움 대기 줄은 끝난 줄로
func TestBsLanded(t *testing.T) {
	for _, st := range []bnSt{bsAssigned, bsAwait, bsFixing, bsResub} {
		t.Run(string(st), func(t *testing.T) {
			n := bsState(t, "l-ld", st)
			EV = append(EV, beEv(bsAt(time.Minute), "-", "l-ld", "착지", "병합기 착지"))
			out := beTick(t)
			b, _ := bnFor("l-ld")
			if !b.over() || !strings.Contains(ledger(t), n+"\tl-ld\tl-ld\t끝\t착지 l-ld\t") || qrow("l-ld").F(qState) != "up" || rowMode(qrow("l-ld")) == mBounced {
				t.Fatalf("닫힘 착지·줄 끝: %+v %v\n%s\n%s", b, qrow("l-ld"), ledger(t), out)
			}
		})
	}
}

// 표 칸 「× 줄 지움」: 지휘가 그 줄을 뺐다 — 주인이 일하지 않으면 닫힘 지움(알림 없음), 맡긴 주인이 일하는 중이면 그대로(I3)
func TestBsRowGone(t *testing.T) {
	for _, st := range []bnSt{bsAssigned, bsAwait, bsFixing, bsResub} {
		t.Run(string(st), func(t *testing.T) {
			n := bsState(t, "l-rg", st)
			rmLane(t, "l-rg")
			out := beTick(t)
			if rep, _ := readFile(DATA + "/reports"); !strings.Contains(ledger(t), n+"\tl-rg\tl-rg\t지움\t줄 없음\t") || rep != "" {
				t.Fatalf("닫힘 지움(조용히): %q\n%s\n%s", rep, ledger(t), out)
			}
		})
	}
	n := bsState(t, "l-rw", bsAssigned)
	TERMS[0].Status = "working"
	rmLane(t, "l-rw")
	beTick(t)
	if b, _ := bnOf(bnNow(), n); b.St != bsAssigned {
		t.Fatalf("일하는 주인이 있으면 닫지 않는다: %+v", b)
	}
}

// 표 칸 「띄움 대기 × 다시 냄」: 띄우기 전에 그 레인의 다른 제출이 병합기에 섰다(살아 있던 실행이 다시 냄) — 다시 냄, 띄우지 않는다(고치는 실행 0~1)
func TestBsResubWhileAwait(t *testing.T) {
	_, w, git := bsStateW(t, "l-rs", bsAwait)
	git(w, "push", "-q", "origin", fmt.Sprintf("HEAD:refs/merge-queue/%d-l-rs", time.Now().Unix()+60))
	beTick(t)
	b, _ := bnFor("l-rs")
	if b.St != bsResub || !bounceHold(qrow("l-rs")) {
		t.Fatalf("다시 냄·띄우지 않음: %+v %v\n%s", b, qrow("l-rs"), ledger(t))
	}
}

// 표 칸 「띄움 대기 × 띄움 실패」: 띄우기가 줄을 못 묶었다(자리 없음·거절) — 띄움 대기 그대로, 다음 바퀴도 띄울 수 있다(장부 그대로)
func TestBsLaunchFailStays(t *testing.T) {
	bsState(t, "l-lf", bsAwait)
	before := ledger(t)
	beTick(t)
	beTick(t)
	if b, _ := bnFor("l-lf"); b.St != bsAwait || ledger(t) != before || bounceHold(qrow("l-lf")) {
		t.Fatalf("띄움 대기 그대로·띄울 수 있음: %+v\n%s", b, ledger(t))
	}
}

// 반송 한 건의 일생 셋(지시문 「마지막 확인」 — 가짜 HOME 대기열·가짜 원격, 바퀴 기록·장부는 go test -v 로 본다):
// ① 원래 실행이 고쳐 다시 내 착지 ② 시간 넘김 → 다시 띄움 → 착지 ③ 다시 띄운 실행이 포기 → 그만둠·받은편지 회신
func TestBsLives(t *testing.T) {
	logT := func(t *testing.T, step, out string) {
		t.Helper()
		b, _ := bnFor("l-life")
		t.Logf("── %s → 상태 %s\n%s", step, bnStText(b), strings.TrimRight(out, "\n"))
	}
	t.Run("①원래-실행이-다시-내-착지", func(t *testing.T) {
		_, _, n := beFix(t, "l-life")
		TERMS[0].Status = "idle"
		EV = []string{rlEv(utcnow(), "l-life", n, "착지 실패(종료 3, 충돌 a.go)", "t9")}
		logT(t, "반송 옴", beTick(t))
		EV = append(EV, beEv(bsAt(time.Minute), "here/t5", "l-life", "제출", "병합기에 제출"))
		logT(t, "원래 실행이 다시 냄", beTick(t))
		EV = append(EV, beEv(bsAt(2*time.Minute), "-", "l-life", "착지", "병합기 착지"))
		logT(t, "병합기 착지", beTick(t))
		t.Logf("장부:\n%s", ledger(t))
		if b, _ := bnFor("l-life"); !b.over() || strings.Count(ledger(t), "\t끝\t") != 1 {
			t.Fatalf("닫힘 착지: %+v", b)
		}
	})
	t.Run("②시간-넘김-다시-띄움-착지", func(t *testing.T) {
		_, _, n := beFix(t, "l-life")
		TERMS[0].Status = "idle"
		bsLed(n, "l-life", "보냄", "here/t5", bsAt(-40*time.Minute))
		EV = []string{rlEv(bsAt(-41*time.Minute), "l-life", n, "착지 실패(종료 1)", "t9")}
		logT(t, "맡긴 뒤 40분, 맡긴 실행 쉼", beTick(t))
		out := dupCapture(t, func() { bindRun("l-life", qrow("l-life").F(qRID), "here", "here/t6", "-", "-", "") })
		TERMS = append(TERMS, Term{"here", "here/t6", "claude", "l-life", "working", "-"})
		logT(t, "띄우기가 here/t6을 묶음", out)
		EV = append(EV, beEv(bsAt(time.Minute), "here/t6", "l-life", "제출", "병합기에 제출"))
		logT(t, "다시 띄운 실행이 다시 냄", beTick(t))
		EV = append(EV, beEv(bsAt(2*time.Minute), "-", "l-life", "착지", "병합기 착지"))
		logT(t, "병합기 착지", beTick(t))
		t.Logf("장부:\n%s", ledger(t))
		if b, _ := bnFor("l-life"); !b.over() || strings.Count(ledger(t), "\t주인\there/t6\t") != 1 {
			t.Fatalf("닫힘 착지·주인 한 줄: %+v", b)
		}
	})
	t.Run("③다시-띄운-실행이-포기-그만둠-회신", func(t *testing.T) {
		_, _, n := beFix(t, "l-life")
		r := qrow("l-life").Set(qReply, "box:/x/done/l-life.md#rq9").Set(qMach, LOCAL)
		writeAtomic(Q, r.Line()+"\n")
		appendLine(LED, strings.Join([]string{"rq9", "l-life", "box:/x/done/l-life.md", "open", "result", "-", "1", "-", utcnow()}, "\t"))
		OREC, TERMS = nil, nil // 원래 실행은 제출·정리 뒤 닫힘
		EV = []string{rlEv(utcnow(), "l-life", n, "착지 실패(종료 3, 충돌 a.go)", "t9")}
		logT(t, "반송 옴(원래 실행 닫힘)", beTick(t))
		bindRun("l-life", qrow("l-life").F(qRID), LOCAL, "here/t6", "-", "-", "")
		TERMS = []Term{{"here", "here/t6", "claude", "l-life", "idle", "-"}}
		EV = append(EV, beEv(bsAt(time.Minute), "here/t6", "l-life", "막힘", "충돌이 기능 뜻을 바꾼다"))
		logT(t, "다시 띄운 실행이 막힘을 보고하고 쉼", beTick(t))
		logT(t, "같은 사실로 한 바퀴 더", beTick(t))
		out := dupCapture(t, func() { inbFix("l-life", LOCAL, "here/t6", "box:/x/done/l-life.md#rq9") })
		body, _ := readFile(DATA + "/replies/rq9.md")
		rep, _ := readFile(DATA + "/reports")
		t.Logf("회신 바퀴: %s고정본: %q\n지휘 알림:\n%s장부:\n%s", out, body, rep, ledger(t))
		if lastLine(strings.TrimRight(body, "\n")) != "결과: 실패 주인 실행(here/t6)이 다시 내지 않고 막힘을 보고하고 쉼" || strings.Count(rep, ":quit|") != 1 {
			t.Fatalf("그만둠 회신 한 번·알림 한 번: %q %q", body, rep)
		}
	})
}

// 표 칸 「고치는 중 × 다시 냄·주인 묶임」과 「다시 냄 × 주인 묶임」: 주인이 재시동으로 죽어 이어 띄움이 줄을 here/t7에 묶으면 주인이 바뀌고(고치는 중),
// 주인이 다시 내면 다시 냄, 그 뒤 묶임은 그대로(다시 냄)
func TestBsFixingLife(t *testing.T) {
	n := bsState(t, "l-fl", bsFixing)
	if bindRun("l-fl", qrow("l-fl").F(qRID), "here", "here/t7", "-", "", "") != 0 {
		t.Fatal("못 묶음")
	}
	if b, _ := bnFor("l-fl"); b.St != bsFixing || b.Owner != "here/t7" {
		t.Fatalf("주인 here/t7: %+v", b)
	}
	TERMS = []Term{{"here", "here/t7", "claude", "l-fl", "working", "-"}}
	beTick(t)
	if b, _ := bnFor("l-fl"); b.St != bsFixing {
		t.Fatalf("일하는 동안 그대로: %+v", b)
	}
	EV = append(EV, beEv(bsAt(time.Minute), "here/t7", "l-fl", "제출", "병합기에 제출"))
	beTick(t)
	if !strings.Contains(ledger(t), n+"\tl-fl\tl-fl\t다시 냄\there/t7\t") {
		t.Fatalf("다시 냄: %s", ledger(t))
	}
	before := ledger(t)
	if bindRun("l-fl", qrow("l-fl").F(qRID), "here", "here/t8", "-", "", "") != 0 || ledger(t) != before {
		t.Fatalf("다시 냄에서 묶임은 그대로: %s", ledger(t))
	}
}

// ── 감사 atpc9ga 지적 재현

// 중간 1: 다시 띄운 반송을 고친 실행이 쌓인 제출로 다시 냄(열린 반송 — 다시 냄) → 선행이 바뀌어 다시 쌓기가 줄을 반송됨 대기(다시 쌓기 절)로 —
// 그 줄은 반송의 줄이 아니라 띄운다(묶어 두지 않는다). 닫힌 다시 띄운 반송이어도 다시 쌓기 줄을 끝난 줄로 바꾸지 않는다
func TestBsRestackAfterRelaunchedResub(t *testing.T) {
	for _, closed := range []bool{false, true} {
		_, _, n := beFix(t, "l-rk")
		bsLed(n, "l-rk", "다시 띄움", "l-rk", bsAt(-20*time.Minute))
		bsLed(n, "l-rk", "주인", "here/t6", bsAt(-19*time.Minute))
		bsLed(n, "l-rk", "다시 냄", "here/t6", bsAt(-10*time.Minute))
		if closed {
			bsLed(n, "l-rk", "끝", "착지 l-rk", bsAt(-5*time.Minute))
		}
		os.MkdirAll(DATA+"/bounce", 0o755)
		os.WriteFile(bounceFile("l-rk"), []byte("## 다시 쌓기 — 선행이 바뀌어 이 레인의 제출을 새 기준 위로 옮겨야 한다 (hc-fill)\n1. git fetch origin refs/park/l-rk 뒤 git reset --keep FETCH_HEAD\n"), 0o644)
		qset(true, qrow("l-rk").F(qRID), "l-rk", "wait", "-", "-", "-", mBounced.val(), "")
		OREC, TERMS, EV = nil, nil, nil
		for i := 0; i < 3; i++ {
			beTick(t)
		}
		MQP, MQS, MQBAD = "", nil, ""
		r := qrow("l-rk")
		if hold := bounceHold(r); hold || r.F(qState) != "wait" || rowMode(r) != mBounced {
			t.Fatalf("닫힘 %v: 다시 쌓기 줄은 반송의 줄이 아니다 — 그대로 띄운다: hold %v %v\n%s", closed, hold, r, ledger(t))
		}
	}
}

// 중간 2: 받은편지 레인의 제출이 hc-fill이 받지 않는 꼴(쌓인 제출 승인 변경 다름 — 병합기 candidate.go)로 반송되면 지금처럼 실패로 회신한다
// (장부·회신이 같은 거름 bnAccepts). 받는 꼴(착지 실패)은 미룬다
func TestInboxOtherFormBounce(t *testing.T) {
	ibFix(t, "#since\t2026-11-20T00:00:00Z\n")
	EV[1] = strings.Replace(EV[1], "착지 실패(종료 3, 충돌 a.go)", "쌓인 제출(선행 l-p 위)의 자기 커밋을 기준 위에 얹은 결과가 승인 변경과 다름 — 다시 감사", 1)
	if bnIsBounceEv(splitRow(EV[1]), mgSet(), "~") {
		t.Fatalf("받는 쪽은 받지 않는 꼴: %s", EV[1])
	}
	if m, w := inbMerge("l-x", "t1"); w || !strings.HasPrefix(m, "결과: 실패 병합기 막힘 — 병합기: 쌓인 제출") {
		t.Fatalf("받지 않는 꼴이면 실패로 회신: (%q, %v)", m, w)
	}
}

// 중간 3: 띄움 대기 → 그 레인의 다른 제출이 큐에(다시 냄) → 병합기가 그 제출을 받지 않는 꼴(착지 스크립트 들임)로 반송 — 앞 반송은 넘어섬으로 닫고
// 반송됨 대기 줄은 끝난 줄로(낡은 절로 띄우지도, 알림 없이 묶어 두지도 않는다 — 뒤 반송은 병합기 막힘 사건대로 주인 지휘가 정한다)
func TestBsResubBouncedOtherForm(t *testing.T) {
	n, w, git := bsStateW(t, "l-of", bsAwait)
	qref := fmt.Sprintf("refs/merge-queue/%d-l-of", time.Now().Unix()+30)
	git(w, "push", "-q", "origin", "HEAD:"+qref)
	beTick(t)
	if b, _ := bnFor("l-of"); b.St != bsResub {
		t.Fatalf("다시 냄: %+v", b)
	}
	n2 := strings.TrimPrefix(qref, "refs/merge-queue/")
	git(w, "push", "-q", "origin", ":"+qref, "HEAD:refs/merge-failed/"+n2)
	EV = append(EV, rlEv(bsAt(time.Minute), "l-of", n2, "기본 브랜치에 없는 전용 착지 스크립트(.claude/herdr-land.sh)를 들이는 제출 — 병합기는 제출 트리 속 착지 코드를 실행하지 않는다", "t9"))
	out := beTick(t)
	r := qrow("l-of")
	if !strings.Contains(ledger(t), n+"\tl-of\tl-of\t넘어섬\t꼴 밖 "+n2+"\t") || r.F(qState) != "up" || rowMode(r) == mBounced || strings.Contains(ledger(t), n2+"\tl-of") {
		t.Fatalf("앞 반송 넘어섬(꼴 밖)·줄 끝·뒤 반송은 장부 밖: %v\n%s\n%s", r, ledger(t), out)
	}
}

// 표 칸 「× 꼴 밖 다시 반송」(감사 atpcc5w 낮음 1·2 — 받지 않는 꼴 넘어섬을 까닭 글자가 아니라 사건·장부 낱말로): 맡김·띄움 대기·고치는 중에서 그 레인의
// 뒤 반송이 받지 않는 꼴 → 장부 「넘어섬 꼴 밖 <뒤 반송>」(줄을 끝내는 닫힘), 반송됨 대기 줄은 끝난 줄로. 줄 바꾸기가 끊긴 바퀴는 bounceEndTick이 잇는다
func TestBsSuperOtherForm(t *testing.T) {
	for _, st := range []bnSt{bsAssigned, bsAwait, bsFixing} {
		t.Run(string(st), func(t *testing.T) {
			n, w, git := bsStateW(t, "l-so", st)
			m := fmt.Sprintf("%d-l-so", time.Now().Unix()+30)
			rlPush(t, w, git, m)
			EV = append(EV, rlEv(bsAt(time.Minute), "l-so", m, "병합기가 쓰는 가지 이름", "t9"))
			out := beTick(t)
			b, _ := bnOf(bnNow(), n)
			if !b.endsRow() || !strings.Contains(ledger(t), n+"\tl-so\tl-so\t넘어섬\t꼴 밖 "+m+"\t") || rowMode(qrow("l-so")) == mBounced {
				t.Fatalf("넘어섬(꼴 밖)·줄 끝: %+v %v\n%s\n%s", b, qrow("l-so"), ledger(t), out)
			}
		})
	}
	// 끊긴 바퀴: 장부엔 꼴 밖 넘어섬, 줄은 아직 그 반송의 반송됨 대기 — 소유 맞추기 머리가 잇는다
	n := bsState(t, "l-sk", bsAwait)
	bsLed(n, "l-sk", "넘어섬", "꼴 밖 999-l-sk", utcnow())
	dupCapture(t, bounceEndTick)
	if r := qrow("l-sk"); r.F(qState) != "up" || rowMode(r) == mBounced {
		t.Fatalf("끊긴 바퀴의 줄을 잇는다: %v", r)
	}
}

// 감사 atpcc5w 중간 1: requeue(반송 참조를 지우고 새 큐 이름으로 다시 넣음) 뒤 — 다시 냄은 참조가 없어도 지움으로 닫지 않고, 다시 넣은 제출이
// 착지하면 닫힘 착지·반송됨 대기 줄은 끝난 줄로. 깔리는 순간 이미 requeue된 열린 다시 냄(옛 장부)도 같은 길
func TestBsRequeueKeepsResub(t *testing.T) {
	for _, st := range []bnSt{bsAwait, bsAssigned, bsResub} {
		t.Run(string(st), func(t *testing.T) {
			n, w, git := bsStateW(t, "l-rq", st)
			q2 := fmt.Sprintf("%d-l-rq", time.Now().Unix()+30)
			git(w, "fetch", "-q", "origin", "refs/merge-failed/"+n)
			git(w, "push", "-q", "--atomic", "origin", ":refs/merge-failed/"+n, "FETCH_HEAD:refs/merge-queue/"+q2) // hc-fill requeue의 원자 push 꼴
			for i := 0; i < 3; i++ {
				beTick(t)
			}
			if b, _ := bnOf(bnNow(), n); b.St != bsResub {
				t.Fatalf("requeue 뒤 다시 냄 그대로(지움 아님): %+v\n%s", b, ledger(t))
			}
			git(w, "push", "-q", "origin", ":refs/merge-queue/"+q2)
			EV = append(EV, beEv(bsAt(time.Minute), "-", "l-rq", "착지", "병합기 착지"))
			beTick(t)
			b, _ := bnOf(bnNow(), n)
			if r := qrow("l-rq"); !b.over() || rowMode(r) == mBounced {
				t.Fatalf("다시 넣은 제출 착지 → 닫힘 착지·줄 끝: %+v %v\n%s", b, r, ledger(t))
			}
		})
	}
}

// 낮음 1: 열린 반송의 참조가 원격에서 사라짐(손으로 지움) — 모름으로 영영 열어 두지 않고 닫힘 지움
func TestBsRefGone(t *testing.T) {
	n, w, git := bsStateW(t, "l-gn", bsAssigned)
	git(w, "push", "-q", "origin", ":refs/merge-failed/"+n)
	beTick(t)
	if b, _ := bnFor("l-gn"); b.St != bsClosed || b.Close != bcDrop || !strings.Contains(ledger(t), "\t지움\t반송 참조가 원격에 없음\t") {
		t.Fatalf("닫힘 지움: %+v\n%s", b, ledger(t))
	}
}

// 낮음 2: 이어받기 줄(l-tk-2)이 고쳐 낸 제출이 또 반송되면 원래 반송(l-tk)은 넘어섬 — 그 줄의 반송이 이어 간다
func TestBsTakerBounced(t *testing.T) {
	w, git, n := beFix(t, "l-tk")
	OREC, TERMS = nil, nil
	bsLed(n, "l-tk", "넣음", "l-tk-2", utcnow())
	m := fmt.Sprintf("%d-l-tk-2", time.Now().Unix()+40)
	rlPush(t, w, git, m)
	EV = []string{rlEv(bsAt(time.Minute), "l-tk-2", m, "착지 실패(종료 1)", "t9")}
	beTick(t)
	if !strings.Contains(ledger(t), n+"\tl-tk\tl-tk\t넘어섬\t"+m+"\t") {
		t.Fatalf("원래 반송 넘어섬: %s", ledger(t))
	}
}
