//go:build !windows

package main

// ht-stage-who-acts(2026-12-03, 사용자 「또 막힘 문제」 세 번째): 단계 글 「막힘」 하나가 서로 다른 넷(사람 할 일·지휘 판단·레인 고치는 중·
// 기다림)에 쓰였다. 단계 글은 「다음에 움직일 쪽」 한 곳(stWho·stStep)에서 정하고 status·ls·state·웹·advise가 그 글을 쓴다.
// 실물 셋을 가짜 상태로: lf-e2e12(사람 손이 필요한 막힘) · uup-retention-bonus(감사 통과 뒤 선행 기다림 보고) · ht-history-notes(감사 상한
// → 지휘 hc-fill tell → 레인 working). 틀은 status_blocked_test.go의 bsFx(로컬 기계 m의 레인 bl이 10분 전 막힘)와 stands_test.go

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/journal"
	"herdr-tools/internal/opsstate"
)

// lf-e2e12 꼴: 사람 손(로그인·결정)이 필요하다고 적은 막힘은 「사람 할 일」 — 지휘 판단이 아니다
func TestStageWhoHuman(t *testing.T) {
	s := bsFx(t, "사람이 정한다: Flow 그림 없음 — 로그인 필요")
	s.want("막힘(사람 할 일): Flow 그림 없음 — 로그인 필요", kHuman)
	// 레인이 working이어도(물음을 띄우고 기다림) 사람 할 일 그대로
	s.status = "working"
	s.term()
	s.want("막힘(사람 할 일): Flow 그림 없음 — 로그인 필요", kHuman)
	// working이어도(막힘 뒤 움직임으로 빠지지 않고) 지휘에게 판단 필요(lane-escalated) — 지휘가 사용자에게 전한다. 글은 「사람 할 일」
	got := ""
	for _, it := range adviseNow(s.now).Items {
		if it.Key == "lane-escalated:bl" {
			got = it.What
		}
	}
	if got != "사람 할 일(지휘가 사용자에게 전함): bl" {
		t.Fatalf("손댈 것 %q", got)
	}
	// 그 뒤 지휘가 답함(사람 결정이 옴) → 레인이 움직이면 레인 고치는 중(사람 할 일·lane-escalated 해제), 쉬면 지휘 판단
	at := s.now.Add(-1 * time.Minute)
	s.note(at)
	s.want("레인 고치는 중(지휘 답 "+hm(at)+")", kWork)
	for _, it := range adviseNow(s.now).Items {
		if it.Key == "lane-escalated:bl" {
			t.Fatalf("지휘 답 뒤 working인데 lane-escalated가 남음: %+v", it)
		}
	}
	s.status = "idle"
	s.term()
	s.want("막힘(지휘 판단): 지휘 답 "+hm(at)+" 뒤 레인이 아직 안 움직임 — Flow 그림 없음 — 로그인 필요", kBlocked)
}

// 지휘가 막힘을 사용자에게 넘김(hc-fill note 「사람이 정한다: …」) → 사람 할 일. 레인이 working이어도 「고치는 중」이 아니다
func TestStageWhoCoordHandsToHuman(t *testing.T) {
	s := bsFx(t, "정할 것")
	at := s.now.Add(-4 * time.Minute)
	p := HOME + "/.local/share/hc-fill/verdicts/bl"
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	wr(t, p+"/coord-notes.md", "## "+at.UTC().Format("2006-01-02T15:04:05Z")+" 지휘\n사람이 정한다: 결제 키를 넣을지 사용자에게 물음\n\n")
	s.status = "working"
	s.term()
	s.want("막힘(사람 할 일): 지휘가 넘김("+hm(at)+") — 정할 것", kHuman)
	// 그 뒤 지휘가 다시 답함(사람 결정이 옴) → 레인 고치는 중
	s.note(s.now.Add(-1 * time.Minute))
	s.want("레인 고치는 중(지휘 답 "+hm(s.now.Add(-1*time.Minute))+")", kWork)
}

// 사람 표지 없는 막힘은 지휘 판단, 답 뒤 working은 레인 고치는 중, 답 뒤 쉼은 지휘 판단(답 뒤 안 움직임)
func TestStageWhoCoord(t *testing.T) {
	s := bsFx(t, "정할 것")
	s.want("막힘(지휘 판단): 정할 것", kBlocked)
	at := s.now.Add(-5 * time.Minute)
	s.note(at)
	s.want("막힘(지휘 판단): 지휘 답 "+hm(at)+" 뒤 레인이 아직 안 움직임 — 정할 것", kBlocked)
	s.status = "working"
	s.term()
	s.want("레인 고치는 중(지휘 답 "+hm(at)+")", kWork)
}

// ht-history-notes 꼴: 감사 상한(escalate) → 지휘로 넘김은 지휘 판단, 지휘가 hc-fill tell로 답하고 레인이 working이면 레인 고치는 중
func TestStageWhoAuditEscalatedTell(t *testing.T) {
	s := bsFx(t, "-")
	wr(t, DATA+"/last.tsv", "bl\t완료\tabababab\t"+s.now.Add(-30*time.Minute).Format("15:04")+"\t완료\t-\tfresh\tr9\n")
	wr(t, DATA+"/audit.tsv", strings.Join([]string{"a1", "bl", "3", "-", "abababab", "m", "t7", "escalate:max", "3", "-", "0", "0", "-", "-", "0", "-", "글"}, "\t")+"\n")
	wr(t, Q, strings.Join(qrow("bl").Set(qAudit, "auto"), "\t")+"\n")
	s.want("막힘(지휘 판단): 지휘로 넘김", kBlocked)
	if !s.escalated() {
		t.Fatal("지휘 판단은 lane-escalated로 간다")
	}
	// 지휘가 hc-fill tell로 답함 — tell이 지휘 답을 coord-notes.md에 남긴다(그래야 단계가 답을 안다)
	before := time.Now().Add(-time.Second)
	if rc := tellRecord(qrow("bl"), "이렇게 고쳐라"); !rc {
		t.Fatal("tell 기록 실패")
	}
	b, _ := os.ReadFile(HOME + "/.local/share/hc-fill/verdicts/bl/coord-notes.md")
	if !strings.Contains(string(b), " 지휘\n이렇게 고쳐라\n") {
		t.Fatalf("tell이 지휘 답을 남기지 않음: %q", b)
	}
	s.status = "working"
	s.term()
	st, k, _ := s.blkSeen()
	if k != kWork || !strings.HasPrefix(st, "레인 고치는 중(지휘 답 ") {
		t.Fatalf("단계 「%s」(%s) — 레인 고치는 중(지휘 답 …)이어야", st, k)
	}
	if a := hm(before); !strings.Contains(st, a) && !strings.Contains(st, hm(time.Now())) {
		t.Fatalf("답 시각이 tell 시각이 아님: %s", st)
	}
	if s.escalated() {
		t.Fatal("레인 고치는 중에 lane-escalated가 또 간다")
	}
}

// uup-retention-bonus 꼴(단계): 레인의 기다림 보고 → 「기다림: 선행 <레인> 착지 …」(대기), 지휘 판단 항목 없음
func TestStageWhoLaneWait(t *testing.T) {
	s := bsFx(t, "-")
	wr(t, DATA+"/last.tsv", "bl\t기다림\t-\t"+s.now.Add(-10*time.Minute).Format("15:04")+"\t선행 ul-pre 착지 — 지휘 결정대로 그 뒤 착지\t-\tfresh\tr9\n")
	s.want("기다림: 선행 ul-pre 착지 — 지휘 결정대로 그 뒤 착지", kWait)
	if s.escalated() {
		t.Fatal("기다림에 lane-escalated(판단 필요)가 간다")
	}
}

// uup-retention-bonus 꼴(대기열): 완료 → 기다림 → 감사 통과 — 대기열이 제출하지 않고(레인이 선행을 기다림), 지휘에게 막힘(판단 필요)을
// 내지 않는다. 같은 커밋 완료를 다시 보고하면 다음 바퀴에 낸다
func TestStandsLaneWait(t *testing.T) {
	s := stSetup(t, "idle")
	s.ev("완료", "abababab")
	s.ev("기다림", "-")
	out := s.round()
	s.noSubmit("기다림", out)
	if s.alerts() != 0 || strings.Contains(s.logged(), "report 막힘") {
		t.Fatalf("기다림 뒤 보류가 지휘에게 막힘을 냈다:\n%s\n%s", out, s.logged())
	}
	if r := arow("a1"); r.F(atState) != "deliver" || flagVal(r.F(atFlags), "hw") != hwLane {
		t.Fatalf("판정은 줄에 남고 hw=%s: %v", hwLane, r)
	}
	if got := anote("w1"); got != "감사 통과 — 레인 기다림" {
		t.Fatalf("감사 비고 %q", got)
	}
	out = s.round()
	s.noSubmit("두 번째 바퀴", out)
	s.ev("완료", "abababab")
	if s.round(); s.submitted() != 1 {
		t.Fatalf("같은 커밋 완료를 다시 보고했는데 안 냄: %s", s.logged())
	}
}

// 3-1 끝에서 끝까지: 운영 에이전트 결과 줄 「그대로 둠: <열쇠> — <까닭>」 → 일지(oaHoldLine) → 다음 손댈 것에서 그 항목이 내려감(알림 안 감).
// 모르는 열쇠는 일지에 「모름」만, 다른 줄은 받지 않는다
func TestStageWhoOpsHoldLine(t *testing.T) {
	s := bsFx(t, "정할 것")
	if oaHoldLine("r1", "하려던 것: x — y") {
		t.Fatal("그대로 둠 아닌 줄을 받음")
	}
	if !oaHoldLine("r1", "그대로 둠: free-wait:nope — 없음") || !oaHoldLine("r1", "그대로 둠: lane-escalated:bl — 사용자 답 기다림") {
		t.Fatal("그대로 둠 줄을 안 받음")
	}
	var it opsstate.Item
	for _, x := range adviseNow(s.now).Items {
		if x.Key == "lane-escalated:bl" {
			it = x
		}
	}
	if !strings.HasPrefix(it.Hold, "운영 판단 ") || !strings.HasSuffix(it.Hold, ": 사용자 답 기다림") {
		t.Fatalf("내림 %q", it.Hold)
	}
	// 사정이 바뀜(막힘 글이 바뀜) → 다시 올림
	wr(t, DATA+"/last.tsv", "bl\t막힘\t-\t"+s.now.Add(-2*time.Minute).Format("15:04")+"\t또 정할 것\t-\tfresh\tr9\n")
	for _, x := range adviseNow(s.now).Items {
		if x.Key == "lane-escalated:bl" && x.Hold != "" {
			t.Fatalf("사정이 바뀌었는데 내림 그대로: %+v", x)
		}
	}
}

// 3-1 운영 에이전트가 끝까지 본 항목(「그대로 둠: <열쇠> — <까닭>」 일지)은 같은 열쇠·같은 사정이면 기다림으로 내린다 — 손댈 것 알림·
// 상황판 주의에서 빠지고 상황판에 「기다림(운영 판단 HH:MM: <까닭>)」. 사정이 바뀌면(열쇠·사정 글이 다름) 다시 올린다
func TestStageWhoOpsHold(t *testing.T) {
	at := time.Date(2026, 12, 3, 6, 50, 0, 0, time.Local)
	it := opsstate.Item{Key: "free-wait@1:lane-c", Kind: "free-wait", What: "풀 수 있는 대기: lane-c(겹침 lane-a)", Sig: "앞 lane-a wait"}
	f := opsstate.Facts{Acts: []journal.Entry{{Time: at, By: "운영 에이전트 r1", Action: opsstate.HoldAct, Target: it.Key, Why: "세 레인이 statesys.go를 함께 고치게 됨", State: it.HoldSig()}}}
	got := opsstate.Holds([]opsstate.Item{it}, f)
	if got[0].Hold != "운영 판단 06:50: 세 레인이 statesys.go를 함께 고치게 됨" {
		t.Fatalf("내림 %q", got[0].Hold)
	}
	if s := opsstate.Summaries(got); len(s) != 0 {
		t.Fatalf("내린 항목이 눈에 띄는 것에 남음: %v", s)
	}
	a := opsstate.Attention(opsstate.State{}, got, opsstate.AttnTh{}, opsstate.HandleFacts{})
	if len(a) != 1 || a[0].Level != opsstate.LvWait || !strings.HasPrefix(a[0].Text, "기다림(운영 판단 06:50: 세 레인이 statesys.go를 함께 고치게 됨)") {
		t.Fatalf("상황판 %+v", a)
	}
	// 사정이 바뀜: 앞 레인이 감사로 감(사정 글이 다름) · 단계 문턱을 넘음(열쇠가 다름) → 다시 올림
	moved := it
	moved.Sig = "앞 lane-a audit"
	staged := it
	staged.Key = "free-wait@2:lane-c"
	for _, x := range opsstate.Holds([]opsstate.Item{moved, staged}, f) {
		if x.Hold != "" {
			t.Fatalf("사정이 바뀌었는데 내림 그대로: %+v", x)
		}
	}
}
