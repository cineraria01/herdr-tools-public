package main

// 쌓아 띄움과 자기 선행(stack-own-chain, docs/hc-fill/stack.md 「자기 선행은 막지 않는다」):
// 가. 선행 제출 커밋 P 위에서 뜨는 줄은 먼저 띄움처럼 자기 선행 사슬과의 겹침을 세지 않는다(사슬 밖 겹침은 그대로 막는다).
// 나. 지금도 쌓인 레인(P가 HEAD의 조상)의 실제 변경은 P..HEAD — 선행의 파일이 그 레인 몫으로 잡혀 다른 줄을 막지 않는다.
// 바퀴는 진짜 git 원격(skSetup)과 가짜 hc·hc-lane(skFakeBin)으로 돈다

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// soRound: 선행 A가 감사 통과로 제출됐고(쓰기 소유 — 실제 변경 f.txt) 뒤 줄 B(--after A, 예약 f.txt)가 기다린다. outsider면 사슬 밖
// C(제출됨, 예약 f.txt)도 쓰기 소유. 한 바퀴 돌리고 출력·B 줄·hc-lane이 받은 HC_LANE_STACK 기록을 돌려준다
func soRound(t *testing.T, on bool, ef string, outsider bool) (string, Row, string) {
	t.Helper()
	return soRoundX(t, on, ef, outsider, nil)
}

// soRoundX: soRound에 바퀴 직전 손질 pre(장면·A의 큐 이름)를 더한 것
func soRoundX(t *testing.T, on bool, ef string, outsider bool, pre func(s *skScene, aq string)) (string, Row, string) {
	t.Helper()
	s := skSetup(t, on)
	actSave(t)
	logd := skFakeBin(t)
	confLines = append(confLines, "early 0", "overlap block", "gc 0")
	oh := HOME
	HOME = os.Getenv("HOME")
	t.Cleanup(func() { HOME = oh })
	OWNF, OWND, SB = DATA+"/own.tsv", DATA+"/own", DATA+"/sb.md"
	MQP, MQBAD, MQS = "", "", nil
	bf := func(n, body string) string {
		f := t.TempDir() + "/" + n + ".md"
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	a := s.commit(s.base, "A: 앞 일", 1, "a")
	aq := s.submit("merge-queue", "A", a, s.base, " verdict=aud1 patch="+s.patch(s.base, a), s.st)
	OREC = []Row{{"A", "app", "here", "t1", "s", bf("A", "파일: f.txt\n"), ",-,", "-"}}
	if outsider {
		c := s.commit(s.base, "C: 딴 일", 3, "c")
		s.submit("merge-queue", "C", c, s.base, "", s.st+1)
		OREC = append(OREC, Row{"C", "app", "here", "t3", "s", bf("C", "파일: f.txt\n"), ",-,", "-"})
	}
	s.row("A", "-", "up", "-")
	s.q = append(s.q, s.q[0].Set(qName, "B").Set(qAfter, "A").Set(qState, "wait").Set(qMach, "-").Set(qAddr, "-").
		Set(qBrief, bf("B", "# 뒤 일\n파일: f.txt\n")).Set(qRID, "r1-1-9").Set(qEarly, ef))
	if err := os.WriteFile(Q, []byte(rowsText(s.q)), 0o644); err != nil {
		t.Fatal(err)
	}
	if pre != nil {
		pre(s, aq)
	}
	out := skRound(t)
	stk, _ := os.ReadFile(logd + "/stack.log")
	t.Logf("바퀴 출력:\n%s", out)
	return out, qrow("B"), string(stk)
}

// ① 가 — 주차 줄: 선행이 제출됨이 된 바퀴에 「재개 미룸 B: A」로 막히지 않고 쌓여 뜬다 · ② 새 줄도 「겹침 대기 B: A」 없이 쌓여 뜬다
func TestStackOwnPredNotBlocking(t *testing.T) {
	for _, ef := range []string{"parked", "-"} {
		t.Run("ef="+ef, func(t *testing.T) {
			out, b, stk := soRound(t, true, ef, false)
			if strings.Contains(out, "재개 미룸 B") || strings.Contains(out, "겹침 대기 B") {
				t.Errorf("자기 선행 A와의 겹침에 막혔다:\n%s", out)
			}
			if b.F(qState) != "up" || b.F(qEarly) != "stacked" || !strings.Contains(stk, "--name B") {
				t.Errorf("쌓여 뜨지 않음: 줄 %v · hc-lane %q", b, stk)
			}
		})
	}
}

// ⑤ 사슬 밖 C와의 겹침은 쌓아 띄움이어도 막는다 · ⑨ 손잡이를 끄면 오늘처럼 선행을 기다린다(쌓지 않음)
func TestStackOwnPredStillBlocks(t *testing.T) {
	out, b, stk := soRound(t, true, "-", true)
	if b.F(qState) != "wait" || stk != "" || !strings.Contains(out, "겹침 대기 B: C") {
		t.Errorf("사슬 밖 C와 겹치는데 떴다: 줄 %v · hc-lane %q\n%s", b, stk, out)
	}
	out, b, stk = soRound(t, false, "-", false)
	if b.F(qState) != "wait" || stk != "" || strings.Contains(out, "쌓아 띄움") {
		t.Errorf("손잡이 끔: 오늘처럼 선행을 기다려야 함 — 줄 %v · hc-lane %q\n%s", b, stk, out)
	}
}

// 두 번째 바퀴: 이미 뜬 B를 또 띄우지 않는다(hc-lane 띄움 한 번)
func TestStackOwnPredOnce(t *testing.T) {
	_, _, _ = soRound(t, true, "-", false)
	logd := os.Getenv("T_LOG")
	out := skRound(t)
	stk, _ := os.ReadFile(logd + "/stack.log")
	if n := strings.Count(string(stk), "--name B"); n != 1 {
		t.Errorf("B를 %d번 띄움:\n%s\n%s", n, stk, out)
	}
}

// 판이 올라가는 첫 바퀴: 「재개 미룸」으로 서 있던 쌓을 줄이 여럿이어도 자리 상한·형제끼리 겹침은 지금대로 — 한꺼번에 쏟아지지 않는다
func TestStackOwnPredFirstRound(t *testing.T) {
	add := func(brief, mach string) func(s *skScene, _ string) {
		return func(s *skScene, _ string) {
			for i, l := range confLines {
				if strings.HasPrefix(l, "machine here ") {
					confLines[i] = "machine here " + mach + " - -"
				}
			}
			f := t.TempDir() + "/B2.md"
			writeT(t, f, "# 뒤 일 둘\n파일: "+brief+"\n")
			s.q = append(s.q, s.q[len(s.q)-1].Set(qName, "B2").Set(qBrief, f).Set(qRID, "r1-1-10"))
			if err := os.WriteFile(Q, []byte(rowsText(s.q)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// 자리 하나: B·B2 가운데 하나만
	_, _, stk := soRoundX(t, true, "parked", false, add("g.txt", "1"))
	if n := strings.Count(stk, "--name B"); n != 1 {
		t.Errorf("자리 1에 쌓아 띄움 %d개:\n%s", n, stk)
	}
	// 자리는 남아도 형제 B2가 B와 같은 파일을 예약하면(사슬 밖) B만 — B2는 B를 기다린다
	out, _, stk := soRoundX(t, true, "parked", false, add("f.txt", "3"))
	if strings.Count(stk, "--name B") != 1 || !strings.Contains(stk, "--name B ") || !strings.Contains(out, "B2: B") {
		t.Errorf("형제 겹침: B만 떠야 함 — hc-lane %q\n%s", stk, out)
	}
}

// 바퀴 순서 반대: B가 쌓여 뜬 뒤 선행 A가 반송돼 큐에서 빠져도 B는 떠 있고 다시 띄우지 않는다(제출 때 병합기 주차 → 다시 쌓기가 맡는다)
func TestStackOwnPredBounced(t *testing.T) {
	var sc *skScene
	var aq string
	_, _, _ = soRoundX(t, true, "-", false, func(s *skScene, q string) { sc, aq = s, q })
	sc.git(sc.fr, "push", "-q", "origin", ":refs/merge-queue/"+aq, ":refs/merge-queue-meta/"+aq)
	out := skRound(t)
	stk, _ := os.ReadFile(os.Getenv("T_LOG") + "/stack.log")
	if b := qrow("B"); b.F(qState) != "up" || strings.Count(string(stk), "--name B") != 1 {
		t.Errorf("선행 반송 뒤 B: 줄 %v · hc-lane %q\n%s", b, stk, out)
	}
}

// soAct: 선행 A의 제출 커밋 P(f.txt) 위에 쌓인 형제 S(자기 일 g.txt). S의 작업 트리·원격 제출 가지 lane/S, 쌓음 기록·대기열 줄(stacked)
type soAct struct {
	*skScene
	p, wt string
}

func soActSetup(t *testing.T) *soAct {
	t.Helper()
	s := skSetup(t, true)
	actSave(t)
	OVM, TERMS, OWN = "block", nil, nil
	p := s.commit(s.base, "A: 앞 일", 1, "a")
	wt := s.fr + ".wt/S"
	s.git(s.fr, "worktree", "add", "-q", "-b", "S", wt, p)
	writeT(t, wt+"/g.txt", "g\n")
	s.git(wt, "add", "g.txt")
	s.git(wt, "commit", "-q", "-m", "S: 자기 일")
	s.git(wt, "push", "-q", "origin", "HEAD:refs/heads/lane/S")
	s.row("S", "A", "up", "stacked")
	stackPut("S", Row{"S", s.q[0].F(qRID), "A", p, "0000000001-A", "up", utcnow()})
	OREC = []Row{{"S", "app", "here", "t1", "s", "-", ",A,", "-"}}
	return &soAct{s, p, wt}
}

func (a *soAct) act(t *testing.T, live bool) []string {
	t.Helper()
	TERMS = nil
	if live {
		TERMS = []Term{{M: "here", Addr: "t1", Name: "S"}}
	}
	FETCHED, FETCHBAD = "", ""
	actTick(nil)
	got, ok := ACT["app\tS"]
	if !ok {
		t.Fatalf("S의 실제 변경을 못 읽음: %#v", ACT)
	}
	return got
}

// ③ 나 — 쌓인 형제 S의 실제 변경은 P..HEAD: 선행 파일 f.txt가 빠지고(작업 트리·원격 제출 가지 둘 다), f.txt를 고치는 다른 줄 X가 S에 막히지 않는다
func TestStackActFromP(t *testing.T) {
	a := soActSetup(t)
	for _, live := range []bool{true, false} {
		if got := a.act(t, live); !reflect.DeepEqual(got, []string{"g.txt"}) {
			t.Errorf("작업 트리=%v: S의 실제 변경 %v, 바람 [g.txt](선행 파일 f.txt는 S 몫이 아니다)", live, got)
		}
	}
	for _, k := range actKeys("app", "S") {
		OWN = append(OWN, Row{"app", "S", k.F(kyKind), k.F(kyKey)})
	}
	x := t.TempDir() + "/X.md"
	writeT(t, x, "파일: f.txt\n")
	OVWAIT = nil
	if !ovlCheck("X", "app", x, "-", "-", "-", "-") {
		t.Errorf("f.txt를 안 고친 형제 S 때문에 X가 막혔다: %q", rowsBar(OVWAIT))
	}
}

// ④ 형제가 그 파일을 진짜 고쳤으면(P..HEAD에 있음) 그대로 막는다
func TestStackActSiblingRealEdit(t *testing.T) {
	a := soActSetup(t)
	writeT(t, a.wt+"/f.txt", "a\n2\n3\nS\n")
	if got := a.act(t, true); !reflect.DeepEqual(got, []string{"f.txt", "g.txt"}) {
		t.Errorf("S가 f.txt를 고쳤는데 실제 변경 %v", got)
	}
}

// ⑦ 쌓임이 끝난 레인(P가 HEAD의 조상 아님 — 기본 가지 위로 다시 맞춤)은 merge-base 범위 · ⑧ P를 못 봄(없는 커밋)·옛 꼴 기록·
// rebased-main도 지금 규칙(merge-base)
func TestStackActNotStacked(t *testing.T) {
	a := soActSetup(t)
	// 선행의 다른 판 P0(h.txt) — S는 그 위에 있지 않다. P0..HEAD로 잡으면 h.txt가 섞인다
	a.git(a.fr, "checkout", "-q", "--detach", a.base)
	writeT(t, a.fr+"/h.txt", "h\n")
	a.git(a.fr, "add", "h.txt")
	a.git(a.fr, "commit", "-q", "-m", "A 옛 판")
	p0 := a.git(a.fr, "rev-parse", "HEAD")
	mb := []string{"f.txt", "g.txt"} // merge-base(HEAD, origin/main)부터 = 선행 파일까지
	for _, c := range []struct {
		why string
		rec Row
	}{
		{"P가 조상 아님", Row{"S", "r", "A", p0, "0000000001-A", "up", utcnow()}},
		{"P 없는 커밋", Row{"S", "r", "A", strings.Repeat("0", 39) + "1", "0000000001-A", "up", utcnow()}},
		{"rebased-main", Row{"S", "r", "A", a.p, "0000000001-A", "rebased-main", utcnow()}},
	} {
		stackPut("S", c.rec)
		for _, live := range []bool{true, false} {
			if got := a.act(t, live); !reflect.DeepEqual(got, mb) {
				t.Errorf("%s(작업 트리=%v): 실제 변경 %v, 바람 merge-base 범위 %v", c.why, live, got, mb)
			}
		}
	}
	// 옛 꼴 stack.tsv(칸 모자람) — 쌓음 기록 없음으로 읽어 지금 규칙
	if err := os.WriteFile(stackFile(), []byte("S\tr\tA\t"+a.p+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := a.act(t, true); !reflect.DeepEqual(got, mb) {
		t.Errorf("옛 꼴 기록: 실제 변경 %v, 바람 %v", got, mb)
	}
}
