package main

// 겹침 대기도 쌓아 띄움(stack-overlap, docs/hc-fill/stack.md 「언제 쌓나」 — 2026-12-01 사용자 「가 진행」): 선행으로 적지 않았지만 같은
// 파일을 고치는 앞 레인 A가 감사 통과로 제출되면, 겹침으로 기다리던 줄 B를 A의 승인 커밋 위에서 띄운다(손잡이 stack_overlap).
// 판정은 선행 길과 같은 함수(stackJudge) 하나다. 바퀴는 진짜 git 원격(skSetup)과 가짜 hc·hc-lane(skFakeBin)으로 돈다

import (
	"os"
	"strings"
	"testing"
)

// ovScene: 한 바퀴 장면 — 앞 레인 A(쓰기 소유, 지시문 f.txt)와 기다리는 줄 B(선행 없음, 지시문 f.txt)
type ovScene struct {
	*skScene
	a, aq string // A 제출 커밋 · A 큐 이름(제출 안 했으면 빈 값)
	logd  string
	bf    func(n, body string) string
}

// ovSetup <스택 손잡이> <겹침 쌓기 손잡이> <A 제출 꼴: verdict·plain·none> <B 14칸>
func ovSetup(t *testing.T, stack, over bool, sub, ef string) *ovScene {
	t.Helper()
	s := skSetup(t, stack)
	actSave(t)
	logd := skFakeBin(t)
	confLines = append(confLines, "early 0", "overlap block", "gc 0")
	if over {
		confLines = append(confLines, "stack_overlap app")
	}
	oh := HOME
	HOME = os.Getenv("HOME")
	t.Cleanup(func() { HOME = oh })
	OWNF, OWND, SB = DATA+"/own.tsv", DATA+"/own", DATA+"/sb.md"
	MQP, MQBAD, MQS = "", "", nil
	o := &ovScene{skScene: s, logd: logd}
	o.bf = func(n, body string) string {
		f := t.TempDir() + "/" + n + ".md"
		writeT(t, f, body)
		return f
	}
	o.a = s.commit(s.base, "A: 앞 일", 1, "a")
	switch sub {
	case "verdict":
		o.aq = s.submit("merge-queue", "A", o.a, s.base, " verdict=aud1 patch="+s.patch(s.base, o.a), s.st)
	case "plain": // 감사 전·손 제출
		o.aq = s.submit("merge-queue", "A", o.a, s.base, "", s.st)
	}
	OREC = []Row{{"A", "app", "here", "t1", "s", o.bf("A", "파일: f.txt\n"), ",-,", "-"}}
	TERMS = []Term{{M: "here", Addr: "t1", Name: "A", Status: "idle"}} // A 터미널이 살아 있다(제출 전이어도 쓰기 소유 유지)
	s.row("A", "-", "up", "-")
	s.q = append(s.q, s.q[0].Set(qName, "B").Set(qAfter, "-").Set(qState, "wait").Set(qMach, "-").Set(qAddr, "-").
		Set(qBrief, o.bf("B", "# 뒤 일\n파일: f.txt\n")).Set(qRID, "r1-1-9").Set(qEarly, ef))
	o.save()
	return o
}

func (o *ovScene) save() {
	if err := os.WriteFile(Q, []byte(rowsText(o.q)), 0o644); err != nil {
		o.t.Fatal(err)
	}
}

// round: 한 바퀴 — 출력·B 줄·hc-lane이 받은 HC_LANE_STACK 기록
func (o *ovScene) round() (string, Row, string) {
	o.t.Helper()
	out := skRound(o.t)
	stk, _ := os.ReadFile(o.logd + "/stack.log")
	o.t.Logf("바퀴 출력:\n%s", out)
	return out, qrow("B"), string(stk)
}

// ① 합격 1: 겹침으로 기다리던 B가 앞 레인 A의 승인 커밋 위에서 뜬다 — 쌓은 앞 레인은 선행 자리(4칸)에, 감사 범위 시작은 P
func TestStackOverlapLaunch(t *testing.T) {
	for _, ef := range []string{"-", "parked"} { // 주차 줄도 「재개 미룸」 없이 이어 뜬다
		t.Run("ef="+ef, func(t *testing.T) {
			o := ovSetup(t, true, true, "verdict", ef)
			out, b, stk := o.round()
			if strings.Contains(out, "겹침 대기 B") || strings.Contains(out, "재개 미룸 B") {
				t.Errorf("앞 레인 A가 감사 통과·제출됐는데 겹침으로 기다림:\n%s", out)
			}
			if b.F(qState) != "up" || b.F(qEarly) != "stacked" || !strings.Contains(stk, "--name B") || !strings.Contains(stk, ":: A@"+o.a) {
				t.Fatalf("A 위에 쌓여 뜨지 않음: 줄 %v · hc-lane %q", b, stk)
			}
			if b.F(qAfter) != "A" {
				t.Errorf("쌓은 앞 레인이 선행 자리에 없음: 4칸 %q", b.F(qAfter))
			}
			if r := stackRec("B"); r == nil || r.F(skPred) != "A" || r.F(skP) != o.a || r.F(skQueue) != o.aq {
				t.Errorf("쌓음 기록: %v", r)
			}
			if got := stackRef("B", "origin/main"); got != o.a {
				t.Errorf("감사 범위 시작 %q, 바람 P %s(A 커밋이 B 감사에 섞이지 않게)", got, o.a)
			}
			if !strings.Contains(out, "쌓아 띄움 겹침 B: A") {
				t.Errorf("까닭 줄 없음:\n%s", out)
			}
			if n := stackNote("B"); n != "쌓아 띄움(선행 A "+o.a[:8]+" 제출됨)" {
				t.Errorf("ls 덧말 %q", n)
			}
			for _, o := range OREC {
				if o.F(owLane) == "B" && o.F(owAfter) != ",A," {
					t.Errorf("쓰기 소유 기록의 선행 %q, 바람 ,A,(다음 바퀴 겹침이 A 사슬로 읽게)", o.F(owAfter))
				}
			}
		})
	}
}

// ② 손잡이: stack_overlap 끔 · stack 끔(stack_overlap만 켬)은 오늘 그대로 「겹침 대기 B: A」 — 쌓지 않고 까닭 칸도 없다
func TestStackOverlapOff(t *testing.T) {
	for _, c := range []struct{ stack, over bool }{{true, false}, {false, true}, {false, false}} {
		o := ovSetup(t, c.stack, c.over, "verdict", "-")
		out, b, stk := o.round()
		if b.F(qState) != "wait" || stk != "" || !strings.Contains(out, "겹침 대기 B: A (") || strings.Contains(out, "쌓아 띄움") || b.F(qAfter) != "-" {
			t.Errorf("stack=%v stack_overlap=%v: 오늘처럼 겹침 대기여야 — 줄 %v · hc-lane %q\n%s", c.stack, c.over, b, stk, out)
		}
		for _, w := range readRows(DATA + "/overlap.tsv") {
			if w.NF() > wtQueue {
				t.Errorf("손잡이 끔인데 overlap.tsv 줄이 칸을 더 가짐: %q", w.Line())
			}
		}
	}
}

// ③ 앞 레인이 감사 전(병합 줄에 없음·판정 없는 제출)이면 오늘 그대로 기다리고, 못 쌓는 까닭이 ls·status 비고에 한 줄
func TestStackOverlapNotYet(t *testing.T) {
	for _, c := range []struct{ sub, why string }{{"none", "앞 레인 A 감사 전"}, {"plain", "앞 레인 A 감사 전"}} {
		o := ovSetup(t, true, true, c.sub, "-")
		out, b, stk := o.round()
		if b.F(qState) != "wait" || stk != "" || !strings.Contains(out, "겹침 대기 B: A") || b.F(qAfter) != "-" {
			t.Errorf("%s: 기다려야 — 줄 %v · hc-lane %q\n%s", c.sub, b, stk, out)
		}
		note := ovWaitNote("B", readRows(DATA+"/overlap.tsv"))
		if !strings.Contains(note, "겹침 대기(A: f.txt") || !strings.Contains(note, "쌓지 않음: "+c.why) {
			t.Errorf("%s: 비고 %q — 못 쌓는 까닭 %q 가 없다", c.sub, note, c.why)
		}
	}
}

// ④ 앞 레인 둘: 서로 안 쌓였으면 기다림(까닭 「앞 레인 둘」) · C가 A 위에 쌓였으면 맨 뒤 C 위로 · 깊이 넘으면 기다림
func TestStackOverlapTwoFronts(t *testing.T) {
	two := func(t *testing.T, onA bool, depth string) (*ovScene, string, string, Row, string) {
		o := ovSetup(t, true, true, "verdict", "-")
		if depth != "" {
			confLines = append(confLines, "stack_depth "+depth)
		}
		var c, extra string
		if onA {
			c = o.commit(o.a, "C: 딴 일", 3, "c")
			extra = " verdict=aud2 patch=" + o.patch(o.a, c) + " stack=A@" + o.a
		} else {
			c = o.commit(o.base, "C: 딴 일", 3, "c")
			extra = " verdict=aud2 patch=" + o.patch(o.base, c)
		}
		o.submit("merge-queue", "C", c, o.a, extra, o.st+1)
		OREC = append(OREC, Row{"C", "app", "here", "t3", "s", o.bf("C", "파일: f.txt\n"), ",-,", "-"})
		o.q = append(o.q[:1], append([]Row{o.q[0].Set(qName, "C").Set(qAddr, "here/C").Set(qRID, "r1-1-5")}, o.q[1:]...)...)
		o.save()
		out, b, stk := o.round()
		return o, c, out, b, stk
	}
	t.Run("서로 안 쌓임", func(t *testing.T) {
		_, _, out, b, stk := two(t, false, "")
		if b.F(qState) != "wait" || stk != "" {
			t.Fatalf("앞 레인 둘(A·C 따로)인데 떴다: 줄 %v · %q\n%s", b, stk, out)
		}
		if note := ovWaitNote("B", readRows(DATA+"/overlap.tsv")); !strings.Contains(note, "쌓지 않음: 앞 레인 둘") {
			t.Errorf("비고 %q", note)
		}
	})
	t.Run("C가 A 위", func(t *testing.T) {
		_, c, out, b, stk := two(t, true, "")
		if b.F(qState) != "up" || !strings.Contains(stk, ":: C@"+c) || b.F(qAfter) != "C" {
			t.Fatalf("맨 뒤 C 위로 쌓아야: 줄 %v · %q\n%s", b, stk, out)
		}
	})
	t.Run("깊이 넘음", func(t *testing.T) {
		_, _, out, b, stk := two(t, true, "1")
		if b.F(qState) != "wait" || stk != "" {
			t.Fatalf("깊이 1인데 A·C 두 겹 위로 떴다: 줄 %v · %q\n%s", b, stk, out)
		}
		if note := ovWaitNote("B", readRows(DATA+"/overlap.tsv")); !strings.Contains(note, "쌓지 않음: 깊이 넘음") {
			t.Errorf("비고 %q", note)
		}
	})
}

// ⑤ 선행 길도 같은 판정: 선행 둘(A, A 위에 쌓인 C)이면 맨 뒤 C 위로 — 오늘은 「선행이 하나가 아님」으로 기다렸다
func TestStackPredChainTop(t *testing.T) {
	s := skSetup(t, true)
	a := s.commit(s.base, "A: 앞 일", 1, "a")
	s.submit("merge-queue", "A", a, s.base, " verdict=aud1 patch="+s.patch(s.base, a), s.st)
	c := s.commit(a, "C: 딴 일", 3, "c")
	s.submit("merge-queue", "C", c, a, " verdict=aud2 patch="+s.patch(a, c)+" stack=A@"+a, s.st+1)
	s.row("A", "-", "up", "-")
	s.row("C", "A", "up", "stacked")
	s.row("B", "A,C", "wait", "-")
	if !s.pick("B") || STACK != "C@"+c {
		t.Fatalf("맨 뒤 C 위로 쌓아야: STACK=%q", STACK)
	}
}

// ⑥ 운영 장면: 같은 바퀴 두 번 — 이미 뜬 B를 또 띄우지 않고 선행 자리를 두 번 적지 않는다 · 이미 쌓인 기록(stack.tsv)이 있는 채 첫 바퀴
func TestStackOverlapTwice(t *testing.T) {
	o := ovSetup(t, true, true, "verdict", "-")
	stackPut("B", Row{"B", "old", "Z", strings.Repeat("0", 40), "0000000001-Z", "parked", utcnow()}) // 옛 판 기록(다른 줄 ID)
	o.round()
	out, b, stk := o.round()
	if n := strings.Count(stk, "--name B"); n != 1 || b.F(qAfter) != "A" {
		t.Errorf("두 번째 바퀴: B 띄움 %d번 · 4칸 %q\n%s", n, b.F(qAfter), out)
	}
	if r := stackRec("B"); r == nil || r.F(skPred) != "A" {
		t.Errorf("옛 기록을 새 쌓음으로 덮지 않음: %v", r)
	}
}

// ⑦ 운영 장면: 원격 병합 줄을 못 읽으면 쌓지 않고 기다린다(모름을 「제출됨」으로 읽지 않음)
func TestStackOverlapRemoteUnreadable(t *testing.T) {
	o := ovSetup(t, true, true, "verdict", "-")
	if err := os.Rename(o.or, o.or+".gone"); err != nil {
		t.Fatal(err)
	}
	out, b, stk := o.round()
	if b.F(qState) != "wait" || stk != "" || !strings.Contains(out, "겹침 대기 B: A") {
		t.Errorf("원격을 못 읽는데 떴다: 줄 %v · %q\n%s", b, stk, out)
	}
}

// ⑧ 다시 쌓기: 겹침으로 쌓인 B의 제출이 A 반송으로 주차되고 A가 새 커밋 A'로 다시 제출되면 선행 길과 똑같이 A' 위로 옮겨 줄에 다시 넣는다
func TestStackOverlapRestack(t *testing.T) {
	o := ovSetup(t, true, true, "verdict", "-")
	o.round()
	if qrow("B").F(qState) != "up" {
		t.Fatal("B가 뜨지 않음")
	}
	// B의 자기 커밋(g.txt)을 A 위에 — 제출은 쌓인 제출(stack=A@a). A는 반송(큐에서 빠짐) → 병합기가 B를 주차
	o.git(o.fr, "checkout", "-q", "--detach", o.a)
	writeT(t, o.fr+"/g.txt", "g\n")
	o.git(o.fr, "add", "g.txt")
	o.git(o.fr, "commit", "-q", "-m", "B: 자기 일")
	bc := o.git(o.fr, "rev-parse", "HEAD")
	o.git(o.fr, "push", "-q", "origin", ":refs/merge-queue/"+o.aq, ":refs/merge-queue-meta/"+o.aq)
	o.submit("merge-parked", "B", bc, o.a, " verdict=aud3 patch="+o.patch(o.a, bc)+" stack=A@"+o.a, o.st+2)
	a2 := o.commit(o.base, "A: 앞 일 고침", 1, "A")
	o.submit("merge-queue", "A", a2, o.base, " verdict=aud4 patch="+o.patch(o.base, a2), o.st+3)
	FETCHED, FETCHBAD = "", ""
	stackTick()
	if r := stackRec("B"); r == nil || r.F(skState) != "restacked" || r.F(skP) != a2 {
		t.Fatalf("A' 위로 다시 쌓지 않음: %v", r)
	}
	if len(o.remote("refs/merge-parked/*")) != 0 || len(o.remote("refs/merge-queue/*-B")) != 1 {
		t.Errorf("주차를 풀어 줄에 다시 넣지 않음: 주차 %v · 큐 %v", o.remote("refs/merge-parked/*"), o.remote("refs/merge-queue/*-B"))
	}
}
