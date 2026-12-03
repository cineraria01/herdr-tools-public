package main

// 쌓는 때 「완료」(stack_at done — stack.go stackJudge 완료 길·stackdone.go, docs/hc-fill/stack.md 「쌓는 때」): 앞 레인 A가 완료 보고를 낸
// 커밋 C(원격 refs/herdr/stack-done/A — hc-lane report가 올린다) 위에서 뒤 레인 B를 띄우고, B 감사는 A 승인 뒤에만, A가 바뀌면 다시 쌓는다.
// 진짜 git 원격(skSetup)·가짜 hc-lane(띄우기는 skFakeBin, 이어 띄우기는 rvFx)으로 돈다

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

type sdScene struct {
	*skScene
	c string // A 완료 커밋 C(원격 완료 표식)
}

// sdSetup <stack_at 설정 줄들>: A(떠 있음, 완료 C — 원격 완료 표식)·B(대기, 선행 A). 바퀴의 hc는 부르지 않게 EVBAD(endClose 「사건 모름」)
func sdSetup(t *testing.T, at ...string) *sdScene {
	t.Helper()
	s := &sdScene{skScene: skSetup(t, true)}
	confLines = append(confLines, at...)
	s.c = s.commit(s.base, "A: 앞 일", 1, "a")
	s.git(s.fr, "push", "-q", "origin", s.c+":"+stackDoneRefs+"A")
	s.row("A", "-", "up", "-")
	s.row("B", "A", "wait", "-")
	ob, oa := EVBAD, ASEC
	t.Cleanup(func() { EVBAD, ASEC = ob, oa })
	EVBAD = true
	return s
}

// tick: 바퀴의 다시 쌓기 단계 한 번(fetch·착지 목록 캐시를 비우고) — 출력
func (s *sdScene) tick() string {
	s.t.Helper()
	FETCHED, FETCHBAD = "", ""
	pcLog = map[string]pcRes{}
	out := captured(s.t, stackDoneTick)
	s.t.Logf("바퀴:\n%s", out)
	return out
}

// stackedB: B가 C 위에 쌓아 떴다(waitRow·place가 남기는 꼴 — 14칸 stacked, 기록 done)
func (s *sdScene) stackedB() {
	s.t.Helper()
	s.q[1] = s.q[1].Set(qState, "up").Set(qEarly, "stacked")
	if err := os.WriteFile(Q, []byte(rowsText(s.q)), 0o644); err != nil {
		s.t.Fatal(err)
	}
	STACK, STREF = "A@"+s.c, ""
	stackSave("B", s.q[1].F(qRID))
	STACK, STREF = "", ""
}

func reportLog(t *testing.T) string {
	p, err := exec.LookPath("hc-lane")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Dir(p) + "/report.log")
	return string(b)
}

// ① 합격 1: stack_at done이면 감사 전 A의 완료 커밋 C 위에서 B를 고른다(STREF 빈 값 = 완료 길). 손잡이 submit(기본·프로젝트 덮어쓰기)이면
// 오늘처럼 고르지 않는다. 감사 통과 넘기기(stackKeep — stackPickAt 거짓)는 완료 표식을 승인으로 읽지 않는다
func TestStackDonePick(t *testing.T) {
	s := sdSetup(t, "stack_at@app done")
	if !s.pick("B") || STACK != "A@"+s.c || STREF != "" {
		t.Fatalf("완료 커밋 위로 골라야: STACK=%q STREF=%q", STACK, STREF)
	}
	FETCHED = ""
	if afterOK("B", "app", "A") != 1 || stackPickAt(qrow("B"), false) {
		t.Fatalf("완료 표식만 있는 A는 승인이 아니다(stackKeep): STACK=%q", STACK)
	}
	for _, at := range [][]string{nil, {"stack_at submit"}, {"stack_at done", "stack_at@app submit"}, {"stack_at@other done"}} {
		s := sdSetup(t, at...)
		if s.pick("B") || STACK != "" {
			t.Errorf("%v: 오늘처럼 쌓지 않아야: STACK=%q", at, STACK)
		}
	}
	s = sdSetup(t, "stack_at done") // 모든 프로젝트 몫
	if !s.pick("B") {
		t.Fatal("stack_at done(낱개)도 켬")
	}
	s = sdSetup(t, "stack_at done")
	s.q[0] = s.q[0].Set(qState, "wait") // A가 주차·대기로 돌아감 — 완료 표식은 낡았다
	os.WriteFile(Q, []byte(rowsText(s.q)), 0o644)
	if s.pick("B") {
		t.Fatal("떠 있지 않은 A의 완료 표식 위에 쌓았다")
	}
}

// ①-2 완료 보고 뒤 표식 없음(12-03 실물 — 레인 환경 누락으로 표식이 한 번도 오르지 않았는데 비고는 늘 「감사 전」): 앞 레인의 마지막 보고가
// 완료인데 원격 표식이 없으면 비고가 「완료 표식 없음」. 완료 보고 전이면 지금 그대로 「감사 전」
func TestStackDoneMarkMissing(t *testing.T) {
	s := sdSetup(t, "stack_at@app done")
	s.git(s.fr, "push", "-q", "origin", ":"+stackDoneRefs+"A")
	oe := EV
	t.Cleanup(func() { EV = oe })
	EVBAD, EV = false, nil
	judge := func() string {
		t.Helper()
		if s.pick("B") {
			t.Fatal("표식 없는 A 위에 쌓았다")
		}
		why, _ := stackJudge(qrow("B"), "선행", []string{"A"}, true)
		return why
	}
	if w := judge(); w != "선행 A 감사 전(병합 줄에 없음)" {
		t.Fatalf("완료 보고 전: %q", w)
	}
	// 방금 난 완료 — 레인이 사건을 적은 뒤 표식을 올리는 중일 수 있다(감사 atpfyf7-k84zpm L-2): 아직 「감사 전」
	EV = []string{utcnow() + "\there\there/A\tA\t완료\t" + s.c + "\t끝"}
	if w := judge(); w != "선행 A 감사 전(병합 줄에 없음)" {
		t.Fatalf("방금 완료: %q", w)
	}
	EV = []string{time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05Z") + "\there\there/A\tA\t완료\t" + s.c + "\t끝"}
	if w := judge(); w != "선행 A 완료 표식 없음(완료 보고 뒤 "+stackDoneRefs+"A 없음)" {
		t.Fatalf("완료 보고 뒤 표식 없음: %q", w)
	}
}

// ② 손잡이를 끈 프로젝트의 레인 환경은 오늘과 한 글자도 다르지 않다 — done인 프로젝트만 HC_LANE_STACK_DONE=1(완료 커밋 표식을 올리라)
func TestStackDoneEnvs(t *testing.T) {
	sdSetup(t, "stack_at@app done")
	op := proj
	t.Cleanup(func() { proj = op })
	for _, c := range []struct {
		p, stack string
		want     []string
	}{{"other", "", nil}, {"other", "A@x", []string{"HC_LANE_STACK=A@x"}}, {"app", "", []string{"HC_LANE_STACK_DONE=1"}},
		{"app", "A@x", []string{"HC_LANE_STACK=A@x", "HC_LANE_STACK_DONE=1"}}} {
		proj, STACK = c.p, c.stack
		if got := stackEnvs(); strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Errorf("%+v: %q", c, got)
		}
	}
	STACK = ""
}

// ③ 합격 1(바퀴): A가 완료 보고를 낸 바퀴에 B가 C 위에서 뜬다 — 기록 done·지시문 절「아직 감사 전」·감사 미룸. submit이면 기다린다
func TestStackDoneLaunchRound(t *testing.T) {
	for _, on := range []bool{true, false} {
		at := "stack_at@app submit"
		if on {
			at = "stack_at@app done"
		}
		s := sdSetup(t, at)
		logd := skFakeBin(t)
		confLines = append(confLines, "early 0", "overlap off", "gc 0")
		oh := HOME
		HOME = os.Getenv("HOME")
		t.Cleanup(func() { HOME = oh })
		OWNF, OWND, SB = DATA+"/own.tsv", DATA+"/own", DATA+"/sb.md"
		MQP, MQBAD, MQS = "", "", nil
		brief := t.TempDir() + "/b.md"
		os.WriteFile(brief, []byte("# 뒤 일\n"), 0o644)
		s.q[1] = s.q[1].Set(qMach, "-").Set(qAddr, "-").Set(qBrief, brief)
		os.WriteFile(Q, []byte(rowsText(s.q)), 0o644)
		out := skRound(t)
		stk, _ := os.ReadFile(logd + "/stack.log")
		b := qrow("B")
		if !on {
			if b.F(qState) != "wait" || len(stk) != 0 || strings.Contains(out, "완료 커밋") {
				t.Fatalf("submit: 오늘처럼 기다려야 — 줄 %v · %q\n%s", b, stk, out)
			}
			continue
		}
		if b.F(qState) != "up" || rowMode(b) != mStacked || !strings.Contains(string(stk), "--name B") || !strings.Contains(string(stk), ":: A@"+s.c) {
			t.Fatalf("C 위로 떠야: 줄 %v · %q\n%s", b, stk, out)
		}
		r := stackRec("B")
		if r == nil || r.F(skState) != "done" || r.F(skP) != s.c || r.F(skQueue) != "-" {
			t.Fatalf("쌓음 기록 done: %v", r)
		}
		if n := stackNote("B"); n != "쌓아 띄움(앞 레인 A @"+s.c[:8]+" · 감사 전)" {
			t.Errorf("ls 덧말 %q", n)
		}
		if h := stackHold("B"); !strings.Contains(h, "앞 레인 A 감사 기다림") {
			t.Errorf("감사 미룸 까닭 %q", h)
		}
		rb, _ := os.ReadFile(HOME + "/.local/share/hc-fill/runs/B-run.md")
		if !strings.Contains(string(rb), "앞 레인은 아직 감사 전이다 — 앞 레인 커밋이 바뀌면 다시 쌓는다") || !strings.Contains(string(rb), "앞 레인이 고친 줄은 고치지 않는다") {
			t.Errorf("지시문 쌓기 절:\n%s", rb)
		}
	}
}

// ④ 합격 2·3(정함): A 감사 전이면 B 기록 그대로(두 바퀴) · 손 제출(판정 없음)도 승인 아님 · A가 C 그대로 승인 → up(범위 C..HEAD, 감사 엶) ·
// A가 고쳐 P로 승인 → restack(옮기기 전 C 기록) — B가 쉬지 않으면(이 장면: 사건 모름) 닫지도 띄우지도 않는다
func TestStackDoneTarget(t *testing.T) {
	t.Run("A 감사 전", func(t *testing.T) {
		s := sdSetup(t, "stack_at@app done")
		s.stackedB()
		for i := 0; i < 2; i++ {
			s.tick()
			if r := stackRec("B"); r.F(skState) != "done" || stackHold("B") == "" {
				t.Fatalf("%d바퀴: 그대로 기다려야: %v", i+1, r)
			}
		}
		s.submit("merge-queue", "A", s.c, s.base, "", s.st) // 손 제출 — 판정 없음
		s.tick()
		if r := stackRec("B"); r.F(skState) != "done" {
			t.Fatalf("판정 없는 제출은 승인 아님: %v", r)
		}
	})
	t.Run("C 그대로 승인", func(t *testing.T) {
		s := sdSetup(t, "stack_at@app done")
		s.stackedB()
		qn := s.submit("merge-queue", "A", s.c, s.base, " verdict=aud1 patch="+s.patch(s.base, s.c), s.st)
		out := s.tick()
		r := stackRec("B")
		if r.F(skState) != "up" || r.F(skP) != s.c || r.F(skQueue) != qn || stackHold("B") != "" || stackRef("B", "origin/main") != s.c {
			t.Fatalf("지금의 쌓아 띄움(up, 범위 C..)으로: %v\n%s", r, out)
		}
		if n := stackNote("B"); n != "쌓아 띄움(선행 A "+s.c[:8]+" 제출됨)" {
			t.Errorf("ls 덧말 %q", n)
		}
	})
	t.Run("고쳐 P로 승인", func(t *testing.T) {
		s := sdSetup(t, "stack_at@app done")
		s.stackedB()
		p := s.commit(s.c, "A: 감사 지적 고침", 2, "fix")
		qn := s.submit("merge-queue", "A", p, s.base, " verdict=aud2 patch="+s.patch(s.base, p), s.st)
		out := s.tick()
		r := stackRec("B")
		if r.F(skState) != "restack" || r.F(skP) != p || r.F(skFrom) != s.c || r.F(skQueue) != qn || stackHold("B") == "" {
			t.Fatalf("restack(P·옮기기 전 C)로: %v\n%s", r, out)
		}
		if !strings.Contains(out, "다시 쌓기 정함 B") || !strings.Contains(out, "다시 쌓기 기다림 B: 사건 모름") {
			t.Fatalf("정하고 쉬기를 기다려야:\n%s", out)
		}
		if out2 := s.tick(); strings.Contains(out2, "다시 쌓기 정함") || stackRec("B").F(skAt) != r.F(skAt) {
			t.Fatalf("같은 바퀴 두 번: 기록·일지를 다시 쓰지 않아야:\n%s", out2)
		}
	})
	t.Run("A가 두 번 바뀜", func(t *testing.T) {
		s := sdSetup(t, "stack_at@app done")
		s.stackedB()
		c2 := s.commit(s.c, "A: 고침 1", 2, "f1") // 재완료 — 완료 표식이 C2로(B는 C 그대로)
		s.git(s.fr, "push", "-q", "-f", "origin", c2+":"+stackDoneRefs+"A")
		s.tick()
		if r := stackRec("B"); r.F(skState) != "done" || r.F(skP) != s.c {
			t.Fatalf("A 재완료만으로는 그대로: %v", r)
		}
		p := s.commit(c2, "A: 고침 2", 3, "f2")
		s.submit("merge-queue", "A", p, s.base, " verdict=aud3 patch="+s.patch(s.base, p), s.st)
		s.tick()
		if r := stackRec("B"); r.F(skState) != "restack" || r.F(skP) != p || r.F(skFrom) != s.c {
			t.Fatalf("옮기기 전 바탕은 처음 C: %v", r)
		}
		// 쉬기 전에 A가 반송·다시 제출(P') — 기준만 P'로(옮기기 전 C 그대로)
		s.git(s.fr, "push", "-q", "origin", ":refs/merge-queue/"+s.st2q(), ":refs/merge-queue-meta/"+s.st2q())
		p2 := s.commit(p, "A: 고침 3", 4, "f3")
		s.submit("merge-queue", "A", p2, s.base, " verdict=aud4 patch="+s.patch(s.base, p2), s.st+5)
		s.tick()
		if r := stackRec("B"); r.F(skState) != "restack" || r.F(skP) != p2 || r.F(skFrom) != s.c {
			t.Fatalf("새 승인 P'로: %v", r)
		}
	})
}

// ⑤ 합격 5·「선행 지움」: A를 대기열에서 빼면 restack-main + 주인 지휘에 한 번 · A가 C로 들어가면 up · 다른 커밋으로 들어가면 restack-main ·
// 원격을 못 읽으면 감사를 열지 않고 기다림
func TestStackDoneGoneLandedUnknown(t *testing.T) {
	t.Run("A 지움", func(t *testing.T) {
		s := sdSetup(t, "stack_at@app done")
		s.stackedB()
		s.q = s.q[1:]
		os.WriteFile(Q, []byte(rowsText(s.q)), 0o644)
		s.tick()
		s.tick()
		r := stackRec("B")
		if r.F(skState) != "restack-main" || r.F(skFrom) != s.c || stackHold("B") == "" {
			t.Fatalf("기본 가지 위로 정해야: %v", r)
		}
		if rl := reportLog(t); strings.Count(rl, "대기열에서 빠짐") != 1 || !strings.Contains(rl, "report 중간") {
			t.Fatalf("주인 지휘에 한 번: %q", rl)
		}
	})
	t.Run("C로 들어감", func(t *testing.T) {
		s := sdSetup(t, "stack_at@app done")
		s.stackedB()
		s.git(s.fr, "push", "-q", "origin", s.c+":main")
		s.tick()
		if r := stackRec("B"); r.F(skState) != "up" || r.F(skP) != s.c || stackHold("B") != "" {
			t.Fatalf("A가 C 그대로 들어감 — 지금 길(범위 C..): %v", r)
		}
	})
	t.Run("다른 커밋으로 들어감", func(t *testing.T) {
		s := sdSetup(t, "stack_at@app done")
		s.stackedB()
		l := s.commit(s.base, "A: 다르게 고쳐 착지", 1, "z")
		s.git(s.fr, "push", "-q", "origin", l+":main")
		s.tick()
		if r := stackRec("B"); r.F(skState) != "restack-main" || r.F(skFrom) != s.c {
			t.Fatalf("기본 가지 위로: %v", r)
		}
	})
	t.Run("원격 못 읽음", func(t *testing.T) {
		s := sdSetup(t, "stack_at@app done")
		s.stackedB()
		p := s.commit(s.c, "A: 고침", 2, "f")
		s.submit("merge-queue", "A", p, s.base, " verdict=aud2 patch="+s.patch(s.base, p), s.st)
		s.git(s.fr, "remote", "set-url", "origin", t.TempDir()+"/없음.git")
		out := s.tick()
		if r := stackRec("B"); r.F(skState) != "done" || stackHold("B") == "" || !strings.Contains(out, "감사를 열지 않고") {
			t.Fatalf("모름은 기다림: %v\n%s", r, out)
		}
	})
}

// ⑥ 운영 장면: 이 판 전 쌓음 기록(7칸 up·parked·rebased-main)과 떠 있는 쌓인 레인 — 새 판 첫 바퀴는 건드리지 않고 감사를 막지 않는다
func TestStackDoneOldRecords(t *testing.T) {
	s := sdSetup(t, "stack_at@app done")
	s.q[1] = s.q[1].Set(qState, "up").Set(qEarly, "stacked")
	os.WriteFile(Q, []byte(rowsText(s.q)), 0o644)
	for _, st := range []string{"up", "parked", "rebased-main"} {
		old := Row{"B", s.q[1].F(qRID), "A", s.c, "0000000001-A", st, "2026-11-30T00:00:00Z"}
		stackPut("B", old)
		if out := s.tick(); out != "" || stackRec("B").Line() != old.Line() || stackHold("B") != "" {
			t.Fatalf("%s: 옛 기록은 그대로: %v\n%s", st, stackRec("B"), out)
		}
	}
}

// ⑦ 운영 장면: A의 재완료와 B의 완료가 같은 바퀴 — 대기열 차례 양쪽 모두 B 감사는 미룸, A 줄·기록은 그대로
func TestStackDoneSameRoundOrder(t *testing.T) {
	for _, bFirst := range []bool{false, true} {
		s := sdSetup(t, "stack_at@app done")
		s.stackedB()
		if bFirst {
			s.q[0], s.q[1] = s.q[1], s.q[0]
			os.WriteFile(Q, []byte(rowsText(s.q)), 0o644)
		}
		c2 := s.commit(s.c, "A: 재완료", 2, "r")
		s.git(s.fr, "push", "-q", "-f", "origin", c2+":"+stackDoneRefs+"A")
		s.tick()
		if r := stackRec("B"); r.F(skState) != "done" || r.F(skP) != s.c || stackHold("B") == "" || stackRec("A") != nil {
			t.Fatalf("B 먼저=%v: B 감사 미룸·기록 그대로: %v", bFirst, r)
		}
	}
}

// ⑧ 다시 쌓기 이어 띄움(rvFx — 가짜 hc·hc-lane): B가 완료 보고를 내고 쉬면 그 터미널만 닫고 같은 작업 트리로 이어 띄운다 — 환경 A@P,
// 지시문 첫 단계 git rebase --onto P C, 기록 up. 일하는 중이면 닫지 않는다. 기본 가지 위로(restack-main)면 환경 없이 --onto origin/main
func TestStackDoneRelaunch(t *testing.T) {
	c, p := strings.Repeat("c", 40), strings.Repeat("d", 40)
	setup := func(t *testing.T, status, st string) *rvT {
		k := rvFx(t)
		k.wr("queue.tsv", strings.Replace(k.read("queue.tsv"), "\tnormal\t-\tauto\t", "\tnormal\tstacked\tauto\t", 1))
		k.wr("queue.tsv", strings.Replace(k.read("queue.tsv"), "\t-\t-\tup\t", "\tpre1\t-\tup\t", 1))
		k.wr("terms.tsv", "m/w1\tw1\t1700000000000\t"+status+"\t"+k.wt+"\n")
		TERMS = []Term{{"m", "m/w1", "claude-code", "w1", status, k.wt}}
		EV = []string{auTEv("2026-11-28T01:00:00Z", "m/w1", "w1", "완료", "abcdef1", "끝", "w1@1700000000000")}
		pp, qn := p, "1700000000-pre1"
		if st == "restack-main" {
			pp, qn = c, "-"
		}
		stackPut("w1", Row{"w1", "r1", "pre1", pp, qn, st, utcnow(), c})
		return k
	}
	k := setup(t, "idle", "restack")
	out := captured(t, func() { stackRelaunch(qrow("w1"), stackRec("w1")) })
	rb := k.read(".local/share/hc-fill/runs/w1-run.md")
	if !strings.Contains(k.read("hc.log"), "kill m/w1") || !strings.Contains(k.read("lane.env"), "STACK=pre1@"+p) || !strings.Contains(rb, "git rebase --onto "+p+" "+c) {
		t.Fatalf("닫고 A@P로 이어 띄워야:\n%s\n%s\n%s\n%s", out, k.read("hc.log"), k.read("lane.env"), rb)
	}
	if r := stackRec("w1"); r.F(skState) != "up" || r.F(skP) != p || stackHold("w1") != "" || qrow("w1").F(qAddr) != "m/w1b" {
		t.Fatalf("이어 띄운 뒤 up(새 완료로 감사): %v · %v", r, qrow("w1"))
	}

	k = setup(t, "working", "restack")
	out = captured(t, func() { stackRelaunch(qrow("w1"), stackRec("w1")) })
	if strings.Contains(k.read("hc.log"), "kill") || k.launches() != 0 || stackRec("w1").F(skState) != "restack" || !strings.Contains(out, "다시 쌓기 기다림 w1") {
		t.Fatalf("일하는 터미널은 닫지 않는다:\n%s\n%s", out, k.read("hc.log"))
	}

	k = setup(t, "idle", "restack-main")
	captured(t, func() { stackRelaunch(qrow("w1"), stackRec("w1")) })
	rb = k.read(".local/share/hc-fill/runs/w1-run.md")
	if !strings.Contains(k.read("lane.env"), "STACK=\n") || !strings.Contains(rb, "git rebase --onto origin/main "+c) || stackRec("w1").F(skState) != "rebased-main" {
		t.Fatalf("기본 가지 위로(환경 없음):\n%s\n%s\n%v", k.read("lane.env"), rb, stackRec("w1"))
	}
}

// ⑩ 감사 atpcbp0 중간: 앞 레인 승인 기다림(정상 기다림 WaitPred)은 그 실행이 완료 보고를 낸 뒤에만 — 일하는 동안은 기다림이 아니라
// 상태 한 장 Wait가 비고 「같은 단계 오래」가 본다. 같은 실행의 마지막 보고가 완료면 앞 레인 대기
func TestStackDoneWaitOnlyAfterDone(t *testing.T) {
	k := rvFx(t)
	k.wr("queue.tsv", strings.Replace(k.read("queue.tsv"), "\tnormal\t-\tauto\t", "\tnormal\tstacked\tauto\t", 1))
	k.wr("try.tsv", "w1\tr1\tm\t-\t-\tm/w1\tw1@1700000000000\n")
	stackPut("w1", Row{"w1", "r1", "pre1", strings.Repeat("c", 40), "-", "done", utcnow()})
	run := "w1@1700000000000"
	for _, c := range []struct {
		ev   []string
		want bool
	}{
		{[]string{auTEv("2026-11-28T01:00:00Z", "m/w1", "w1", "중간", "-", "일하는 중", run)}, false},
		{[]string{auTEv("2026-11-28T01:00:00Z", "m/w1", "w1", "완료", "abcdef1", "끝", run)}, true},
		{[]string{auTEv("2026-11-28T01:00:00Z", "m/w1", "w1", "완료", "abcdef1", "끝", run), auTEv("2026-11-28T01:10:00Z", "m/w1", "w1", "중간", "-", "다시 일함", run)}, false},
		{[]string{auTEv("2026-11-28T01:00:00Z", "m/w1", "w1", "완료", "abcdef1", "끝", "w1@1600000000000")}, false}, // 다른 실행의 완료
	} {
		EV = c.ev
		w := laneWait(qrow("w1"), nil, run, maRow{}, false, "")
		l := stateUpLane(qrow("w1"), nil, "idle", k.wt, maRow{}, false, "", nil, stSee{}, nil, time.Now())
		if (w != nil) != c.want || (l.Wait != nil) != c.want || c.want && (w.Kind != opsstate.WaitPred || w.On != "pre1") {
			t.Errorf("%v: laneWait %+v · 상태 한 장 Wait %+v, 바람 기다림 %v", c.ev, w, l.Wait, c.want)
		}
	}
}

// ⑨ 합격 2·4: 쌓는 때 「완료」로 띄운 줄은 완료 보고를 내도 감사 차수를 열지 않는다(aOpen) — 기록이 up이 되면 미룸이 풀린다
func TestStackDoneAuditHold(t *testing.T) {
	k := rvFx(t)
	k.wr("queue.tsv", strings.Replace(k.read("queue.tsv"), "\tnormal\t-\tauto\t", "\tnormal\tstacked\tauto\t", 1))
	k.wr("terms.tsv", "m/w1\tw1\t1700000000000\tidle\t"+k.wt+"\n")
	TERMS = []Term{{"m", "m/w1", "claude-code", "w1", "idle", k.wt}}
	EV = []string{auTEv("2026-11-28T01:00:00Z", "m/w1", "w1", "완료", "abcdef1", "끝", "w1@1700000000000")}
	stackPut("w1", Row{"w1", "r1", "pre1", strings.Repeat("c", 40), "-", "done", utcnow()})
	out := captured(t, func() { aOpen("w1", "app", "m", "m/w1") })
	if !strings.Contains(out, "자동 감사 미룸 w1: 앞 레인 pre1 감사 기다림") || k.read("audit.tsv") != "" {
		t.Fatalf("감사를 열지 않아야:\n%s\n%s", out, k.read("audit.tsv"))
	}
	stackPut("w1", Row{"w1", "r1", "pre1", strings.Repeat("c", 40), "1700000000-pre1", "up", utcnow()})
	if out := captured(t, func() { aOpen("w1", "app", "m", "m/w1") }); strings.Contains(out, "앞 레인 pre1 감사 기다림") {
		t.Fatalf("승인 뒤에는 미루지 않아야:\n%s", out)
	}
}
