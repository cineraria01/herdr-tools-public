package main

// ht-bounce-state(2026-12-01 사용자 「구조 다시 짜기」) 재현 시험 — 반송 한 건의 상태 기계(bounce_state.go). 지시문 「재현 시험」 1~7의 장면을
// 바퀴 걸음(relandTick·소유 맞추기·bindRun·takeover·회신)으로 돌리고 장부·줄·알림을 본다. 이 파일은 옛 판(origin/main)에도 있는 함수만 써서
// 고치기 전 판에 그대로 얹어 실패를 확인했다(보고서 「재현 시험 n개 — 고치기 전 실패·고친 뒤 통과」). 표 칸 시험은 bounce_table_test.go

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func bsAt(d time.Duration) string { return time.Now().UTC().Add(d).Format("2006-01-02T15:04:05Z") }

// bsLed <큐 이름> <레인> <결과> <칸> <시각>: 장부 한 줄
func bsLed(n, lane, what, arg, at string) {
	appendLine(DATA+"/reland.tsv", strings.Join([]string{n, lane, lane, what, arg, at}, "\t"))
}

// bsWaitRow <레인> <반송>: 그 줄을 반송됨 대기로(반송 절은 그 반송 — bounceRelaunch가 하는 것)
func bsWaitRow(t *testing.T, lane, n string) {
	t.Helper()
	beSec(t, lane, n)
	if qset(true, qrow(lane).F(qRID), lane, "wait", "-", "-", "-", mBounced.val(), "") != 0 {
		t.Fatal("반송됨 대기로 못 바꿈")
	}
}

func bsTick(t *testing.T) string {
	t.Helper()
	MQP, MQS, MQBAD = "", nil, ""
	return dupCapture(t, relandTick)
}

// ── 재현 1: 재감사 H3·M8·M10·M13·L14·L15

// H3(가): 맡긴 실행(far/t3)이 고치고 감사를 기다리며 쉬는 중, 맡김 뒤 40분 — 그 기계 사건을 못 읽은 바퀴(「모름 far」)는 판정하지 않는다(줄·장부·실행
// 그대로). 다음 바퀴에 사건을 읽으면 마지막 보고 「완료」로 기다림(새 실행 없음). 고치기 전: 마지막 보고를 빈 값으로 읽어 다시 띄움
func TestPendEventsUnknownNoJudge(t *testing.T) {
	_, _, n := beFix(t, "l-q")
	if qset(true, qrow("l-q").F(qRID), "l-q", "up", "far", "far/t3", "-", "", "") != 0 {
		t.Fatal("줄 기계를 못 바꿈")
	}
	OREC = []Row{{"l-q", "app", "far", "far/t3", utcnow(), "-", ",-,", "-"}}
	TERMS = []Term{{"far", "far/t3", "claude", "l-q", "idle", "-"}}
	CONN = []string{"box", "far"}
	bsLed(n, "l-q", "보냄", "far/t3", bsAt(-40*time.Minute))
	bev := rlEv(utcnow(), "l-q", n, "착지 실패(종료 1)", "t9")
	EV = []string{bev, "모름 far"}
	before := ledger(t)
	out := bsTick(t)
	if r := qrow("l-q"); r.F(qState) != "up" || r.F(qAddr) != "far/t3" || ledger(t) != before || len(sendsTo("far/t3")) != 0 {
		t.Fatalf("사건 모름 바퀴는 판정하지 않아야: %v\n%s\n%s", r, out, ledger(t))
	}
	EV = []string{bev, strings.Join([]string{bsAt(-35 * time.Minute), "far", "far/t3", "l-q", "완료", "abc1234", "고침", "-", "t9", "-", "-", "-"}, "\t")}
	bsTick(t)
	if r := qrow("l-q"); r.F(qState) != "up" || !strings.Contains(ledger(t), n+"\tl-q\tl-q\t기다림\tfar/t3\t") || strings.Contains(ledger(t), "\t다시 띄움\t") {
		t.Fatalf("완료(감사 기다림)면 기다림: %v\n%s", r, ledger(t))
	}
}

// H3(나): 맡긴 실행(here/t5)이 죽고 이어 띄움으로 줄이 here/t6에 묶였다(bindRun — 「주인 묶임」) — 그 뒤 시간 넘김은 묶인 실행(일함)을 보고 기다린다.
// 고치기 전: 맡길 때 주소(닫힘)를 봐 일하는 실행이 있는 줄을 반송됨 대기로
func TestPendRevivedSeesCurrentRun(t *testing.T) {
	_, _, n := beFix(t, "l-r")
	bsLed(n, "l-r", "보냄", "here/t5", bsAt(-40*time.Minute))
	if bindRun("l-r", qrow("l-r").F(qRID), "here", "here/t6", "-", "", "") != 0 {
		t.Fatal("이어 띄운 주소로 못 묶음")
	}
	OREC = []Row{{"l-r", "app", "here", "here/t6", utcnow(), "-", ",-,", "-"}}
	TERMS = []Term{{"here", "here/t6", "claude", "l-r", "working", "-"}}
	EV = []string{rlEv(utcnow(), "l-r", n, "착지 실패(종료 1)", "t9")}
	out := bsTick(t)
	if r := qrow("l-r"); r.F(qState) != "up" || r.F(qAddr) != "here/t6" || strings.Contains(ledger(t), "\t다시 띄움\t") || !strings.Contains(ledger(t), "\t기다림\there/t6\t") {
		t.Fatalf("묶인 실행(here/t6, 일함)을 보고 기다려야: %v\n%s\n%s", r, out, ledger(t))
	}
}

// M8: 지휘가 같은 반송을 이어받게 다른 이름 줄(l-t-2, 지시문에 refs/merge-failed/<n>)을 넣었다 — 그 줄이 주인(장부 넣음), 같은 이름 다시 띄움·맡김 없음.
// 비슷한 참조(<n>-2)를 가리키는 줄은 주인이 아니다. 고치기 전: 같은 이름도 다시 띄워 고치는 실행 둘(운영 11-30 23:47)
func TestBounceTakerRowOwns(t *testing.T) {
	_, _, n := beFix(t, "l-t")
	OREC, TERMS = nil, nil
	for _, c := range [][2]string{{"l-t-3", "refs/merge-failed/" + n + "-2 를 본다"}, {"l-t-2", "그 레인 터미널은 닫혔다 — `refs/merge-failed/" + n + "`에서 이어받아 고친다"}} {
		os.WriteFile(DATA+"/"+c[0]+".md", []byte("# "+c[0]+"\n"+c[1]+"\n"), 0o644)
		if err := appendLine(Q, pad16(c[0], "app", DATA+"/"+c[0]+".md", "-", "-", "wait", "-", "-", "-", "2026-11-22T00:00", "-", "t9", "normal", "-", "auto").Line()); err != nil {
			t.Fatal(err)
		}
	}
	EV = []string{rlEv(utcnow(), "l-t", n, "착지 실패(종료 3, 충돌 a.go)", "t9")}
	out := bsTick(t)
	if r := qrow("l-t"); r.F(qState) != "up" || rowMode(r) == mBounced || !strings.Contains(ledger(t), n+"\tl-t\tl-t\t넣음\tl-t-2\t") || strings.Contains(ledger(t), "\t다시 띄움\t") {
		t.Fatalf("이어받기 줄이 주인이어야: %v\n%s\n%s", r, out, ledger(t))
	}
	// 그 줄이 착지하면 반송 착지
	EV = append(EV, beEv(bsAt(time.Minute), "-", "l-t-2", "착지", "병합기 착지"))
	bsTick(t)
	if !strings.Contains(ledger(t), n+"\tl-t\tl-t\t끝\t착지 l-t-2\t") {
		t.Fatalf("이어받은 줄 착지 → 끝: %s", ledger(t))
	}
}

// M8 순서 반대(재감사 L3): 다시 띄움을 정한 뒤(띄움 대기) 지휘가 이어받기 줄을 넣으면 다음 바퀴에 그 줄이 주인 — 반송됨 대기 줄은 띄우지 않고 끝난 줄로
func TestBsTakerAfter(t *testing.T) {
	_, _, n := beFix(t, "l-ta")
	OREC, TERMS = nil, nil
	bsLed(n, "l-ta", "다시 띄움", "l-ta", utcnow())
	bsWaitRow(t, "l-ta", n)
	os.WriteFile(DATA+"/l-ta-2.md", []byte("# l-ta-2\nrefs/merge-failed/"+n+" 이어받아 고친다\n"), 0o644)
	appendLine(Q, pad16("l-ta-2", "app", DATA+"/l-ta-2.md", "-", "-", "wait", "-", "-", "-", "2026-11-22T00:00", "-", "t9", "normal", "-", "auto").Line())
	EV = []string{rlEv(utcnow(), "l-ta", n, "착지 실패(종료 3, 충돌 a.go)", "t9")}
	out := bsTick(t)
	if r := qrow("l-ta"); r.F(qState) != "up" || rowMode(r) == mBounced || !strings.Contains(ledger(t), n+"\tl-ta\tl-ta\t넣음\tl-ta-2\t") || !bounceHold(r) {
		t.Fatalf("이어받기 줄이 주인·반송됨 대기 줄은 끝난 줄로: %v\n%s\n%s", r, out, ledger(t))
	}
}

// M10: 받은편지 줄의 반송 — 회신 바퀴(다시 맞춤보다 앞)가 「결과: 실패 병합기 막힘」으로 바로 회신하지 않고, 다시 맞춤이 주인을 정하기 전·반송이
// 열린 동안 미룬다. 닫힘 착지면 그 착지로, 다시 맞춤을 끄면 지금처럼 실패로. 고치기 전: 바로 실패 회신 → 줄 sent → 반송은 「줄 바뀜」(아무도 안 고침)
func TestInboxDefersUnseenBounce(t *testing.T) {
	ibFix(t, "#since\t2026-11-20T00:00:00Z\n")
	if m, w := inbMerge("l-x", "t1"); !w || m != "" {
		t.Fatalf("장부에 아직 없는 반송이면 미뤄야: (%q, %v)", m, w)
	}
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-20T00:00:00Z\n1796000000-l-x\tl-x\tl-x\t보냄\tt1\t2026-11-21T01:11:00Z\n"), 0o644)
	if m, w := inbMerge("l-x", "t1"); !w || m != "" {
		t.Fatalf("열린 반송이면 미뤄야: (%q, %v)", m, w)
	}
	appendLine(DATA+"/reland.tsv", "1796000000-l-x\tl-x\tl-x\t끝\t착지 l-x\t2026-11-21T02:00:00Z")
	if m, w := inbMerge("l-x", "t1"); w || m != "착지 — 반송(refs/merge-failed/1796000000-l-x) 뒤 착지 l-x" {
		t.Fatalf("닫힘 착지면 그 착지로: (%q, %v)", m, w)
	}
	confLines = append(confLines, "reland_max 0")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-20T00:00:00Z\n1796000000-l-x\tl-x\tl-x\t보냄\tt9\t2026-11-21T01:11:00Z\n"), 0o644)
	if m, w := inbMerge("l-x", "t1"); w || !strings.HasPrefix(m, "결과: 실패 병합기 막힘") {
		t.Fatalf("다시 맞춤을 끄면 실패로 회신: (%q, %v)", m, w)
	}
}

// ibFix: 받은편지 레인 l-x — t1이 낸 제출이 병합기(mg)에서 충돌 반송(refs/merge-failed/1796000000-l-x), 다시 띄운 실행은 t2. 다시 맞춤 켬(병합기 줄)
func ibFix(t *testing.T, led string) {
	t.Helper()
	setData(t)
	os.WriteFile(DATA+"/try.tsv", []byte("l-x\t-\t-\t-\t-\tt1\tt1@1000\nl-x\t-\t-\t-\t-\tt2\tt2@2000\n"), 0o644)
	oMGM, oEV, oc := MGM, EV, confLines
	t.Cleanup(func() { MGM, EV, confLines = oMGM, oEV, oc })
	confLines = append(append([]string{}, confLines...), "merger app mg")
	MGM = " mg"
	sid := "box-20261121T010203-4242"
	EV = []string{isEv("2026-11-21T01:02:03Z", "box", "제출", "abcdef1234567890", sid+" → refs/merge-queue/1-l-x (병합기 mg 가 main 에 넣는다)", "submit:"+sid),
		strings.Join([]string{"2026-11-21T01:10:00Z", "mg", "t1", "l-x", "막힘", "-", "병합기: 착지 실패(종료 3, 충돌 a.go) — 원본 aaaaaaaa, 기준 bbbbbbbb, 제출 ID " + sid + ", refs/merge-failed/1796000000-l-x 로 옮김(lane/l-x 는 그대로), 로그 /s/l-x.log", "1", "-", "t1@1000", "-", "-"}, "\t")}
	os.WriteFile(DATA+"/reland.tsv", []byte(led), 0o644)
	if !relandOn() {
		t.Fatal("다시 맞춤이 켜져야")
	}
}

// ibReply: 받은편지 줄 l-x(요청 rq1, 이 기계)를 지금 실행 a 자리에서 회신 고정해 본다 — 고정본(없으면 "")과 출력
func ibReply(t *testing.T, a, report string) (string, string) {
	t.Helper()
	t.Setenv("HOME", DATA)
	if report != "" {
		os.MkdirAll(DATA+"/.local/share/hc-fill/reports", 0o755)
		os.WriteFile(DATA+"/.local/share/hc-fill/reports/l-x.rq1.md", []byte(report), 0o644)
	}
	appendLine(LED, strings.Join([]string{"rq1", "l-x", "box:/x/done/l-x.md", "open", "result", "-", "1", "-", utcnow()}, "\t"))
	out := dupCapture(t, func() { inbFix("l-x", LOCAL, a, "box:/x/done/l-x.md#rq1") })
	body, _ := readFile(DATA + "/replies/rq1.md")
	return body, out
}

// 감사 atpbvjo 높음 1(TestZZInboxAfterRelaunch): 받은편지 줄을 같은 이름으로 다시 띄운 뒤 첫 회신 바퀴 — 새 실행 t2는 제출 전이고 보고 파일에는 반송된
// 옛 실행의 「결과: 고침 <반송된 sha>」. 반송이 열려 있으면 회신을 미룬다(불변 I4). 고치기 전: 옛 보고로 「고침」을 회신
func TestInboxAfterRelaunch(t *testing.T) {
	ibFix(t, "#since\t2026-11-20T00:00:00Z\n1796000000-l-x\tl-x\tl-x\t다시 띄움\tl-x\t2026-11-21T01:11:00Z\n1796000000-l-x\tl-x\tl-x\t주인\tt2\t2026-11-21T01:12:00Z\n")
	appendLine(Q, early(pad16("l-x", "app", DATA+"/l-x.md", "-", "-", "up", LOCAL, "t2", "-", "2026-11-20T00:00", "-", "t9", "normal", "-", "auto")).Set(qReply, "box:/x/done/l-x.md#rq1").Line())
	body, out := ibReply(t, "t2", "결과: 고침 abc1234\n")
	if body != "" {
		t.Fatalf("열린 반송이면 옛 보고로 회신하지 않는다: %q\n%s", body, out)
	}
}

// 감사 atpbxti 중간 1(TestZZInboxRelaunchGivesUp): 다시 띄운 주인 t2가 다시 내지 않고 끝남 → 장부 그만둠 → 회신은 그 까닭으로 한 번(보고 없으면
// 「결과: 실패 <까닭>」, 넘김 보고를 남겼으면 그것 — 옛 「결과: 고침」은 내지 않는다). 고치기 전: 그만둠이 없어 회신이 영영 미뤄지거나 보고 없음
func TestInboxRelaunchGivesUp(t *testing.T) {
	for _, c := range []struct{ name, report, last string }{
		{"보고-없음", "", "결과: 실패 주인 실행(t2)이 다시 내지 않고 막힘을 보고하고 쉼"},
		{"옛-고침-보고", "결과: 고침 abc1234\n", "결과: 실패 주인 실행(t2)이 다시 내지 않고 막힘을 보고하고 쉼"},
		{"넘김-보고", "충돌이 기능 뜻을 바꾼다\n결과: 넘김 지휘 판단 필요\n", "결과: 넘김 지휘 판단 필요"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ibFix(t, "#since\t2026-11-20T00:00:00Z\n1796000000-l-x\tl-x\tl-x\t다시 띄움\tl-x\t2026-11-21T01:11:00Z\n1796000000-l-x\tl-x\tl-x\t주인\tt2\t2026-11-21T01:12:00Z\n"+
				"1796000000-l-x\tl-x\tl-x\t그만둠\t주인 실행(t2)이 다시 내지 않고 막힘을 보고하고 쉼\t2026-11-21T02:01:00Z\n")
			appendLine(Q, early(pad16("l-x", "app", DATA+"/l-x.md", "-", "-", "up", LOCAL, "t2", "-", "2026-11-20T00:00", "-", "t9", "normal", "-", "auto")).Set(qReply, "box:/x/done/l-x.md#rq1").Line())
			body, out := ibReply(t, "t2", c.report)
			if lastLine(strings.TrimRight(body, "\n")) != c.last {
				t.Fatalf("고정본 끝 줄 %q 이어야: %q\n%s", c.last, body, out)
			}
		})
	}
}

// M13: 줄은 앞 반송 n1(다시 띄움)으로 반송됨 대기, 살아 있던 실행이 다시 낸 제출이 또 반송(n2 — 맡김)됐고 그 실행이 다시 내 착지했다 — n1은 넘어섬,
// n2는 착지, 그 줄은 끝난 줄로 돌아가고 또 뜨지 않는다. 고치기 전: 마지막 반송의 깃발만 봐 착지 뒤에도 또 띄움
func TestBouncedOverLastHanded(t *testing.T) {
	_, _, n1 := beFix(t, "l-z")
	n2 := fmt.Sprintf("%d-l-z", time.Now().Unix()+9)
	TERMS[0].Status = "idle"
	bsLed(n1, "l-z", "다시 띄움", "l-z", bsAt(time.Minute))
	bsLed(n2, "l-z", "보냄", "here/t5", bsAt(3*time.Minute))
	bsWaitRow(t, "l-z", n1)
	EV = []string{rlEv(bsAt(0), "l-z", n1, "착지 실패(종료 1)", "t9"), rlEv(bsAt(2*time.Minute), "l-z", n2, "착지 실패(종료 1)", "t9"),
		beEv(bsAt(4*time.Minute), "here/t5", "l-z", "제출", "병합기에 제출"), beEv(bsAt(5*time.Minute), "-", "l-z", "착지", "병합기 착지")}
	out := beTick(t)
	r := qrow("l-z")
	if r.F(qState) != "up" || rowMode(r) == mBounced || !bounceHold(r) {
		t.Fatalf("끝난 줄(떠 있음)로 돌아가고 띄우지 않아야: %v\n%s\n%s", r, out, ledger(t))
	}
}

// L14: 줄이 앞 반송(n2 — 다시 띄움)으로 반송됨 대기인데 다음 반송(n3)이 상한 — n2는 넘어섬, n3은 그만둠(지휘에 막힘), 그 줄을 앞 반송의 낡은 절로
// 띄우지 않는다(끝난 줄로). 고치기 전: 반송됨 대기 그대로 띄움
func TestCapWhileBouncedWaitHolds(t *testing.T) {
	w, git := bnRepo(t)
	s := time.Now().Unix()
	n1, n2, n3 := fmt.Sprintf("%d-l-c", s+1), fmt.Sprintf("%d-l-c", s+2), fmt.Sprintf("%d-l-c", s+3)
	rlPush(t, w, git, n3)
	bnRow(t, "l-c")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"+
		n1+"\tl-c\tl-c\t보냄\there/t5\t2026-11-22T00:10:00Z\n"+n1+"\tl-c\tl-c\t다시 냄\there/t5\t2026-11-22T00:20:00Z\n"+
		n2+"\tl-c\tl-c\t다시 띄움\tl-c\t2026-11-22T01:00:00Z\n"), 0o644)
	bsWaitRow(t, "l-c", n2)
	EV = []string{rlEv(utcnow(), "l-c", n3, "착지 실패(종료 1)", "t9")}
	out := bsTick(t)
	r := qrow("l-c")
	if !strings.Contains(ledger(t), n3+"\tl-c\tl-c\t상한") || r.F(qState) == "wait" && !bounceHold(r) {
		t.Fatalf("상한이면 앞 절로 띄우지 않아야: %v\n%s\n%s", r, out, ledger(t))
	}
}

// L15: 반송됨 대기 줄의 14칸을 edit --no-early가 덮었다 — 다음 바퀴(띄우기 앞)가 띄움 대기 반송의 줄로 보고 반송됨으로 되돌린다(반송 절 없이
// 처음부터 뜨지 않는다). 고치기 전: 그대로 처음부터 뜸
func TestBsRowEdit(t *testing.T) {
	_, _, n := beFix(t, "l-ed")
	OREC, TERMS = nil, nil
	bsLed(n, "l-ed", "다시 띄움", "l-ed", utcnow())
	bsWaitRow(t, "l-ed", n)
	if qset(true, qrow("l-ed").F(qRID), "l-ed", "wait", "-", "-", "-", "no-early", "") != 0 {
		t.Fatal("14칸을 못 덮음")
	}
	EV = []string{rlEv(utcnow(), "l-ed", n, "착지 실패(종료 1)", "t9")}
	out := bsTick(t)
	if r := qrow("l-ed"); r.F(qState) != "wait" || rowMode(r) != mBounced {
		t.Fatalf("14칸을 반송됨으로 되돌려야: %v\n%s", r, out)
	}
}

// ── 재현 2·3·4: 접은 레인의 감사 1·2·3차

// 감사 atpbvjo 중간 1(TestZZRenamedSubmitOrigAlive — 회귀 지킴): 이름 바꿔 낸 고침 실행(t7)에 맡긴 반송 — 줄 주소의 원래 같은 이름 실행(here/t5)이
// 쉬는 채 살아 있어도, 맡긴 t7이 일하면 기다린다
func TestPendRenamedSubmitOrigAlive(t *testing.T) {
	w, git := bnRepo(t)
	rlPush(t, w, git, "100-l-orig")
	git(w, "commit", "-q", "--allow-empty", "-m", "merge-queue lane=l-orig id=x orig=a fork=b base=main host=here term=t7 owner=t9 job=- created_ms=- priority=보통")
	git(w, "push", "-q", "origin", "HEAD:refs/merge-failed-meta/100-l-orig")
	git(w, "reset", "-q", "--hard", "origin/main")
	bnRow(t, "l-orig")
	OREC = []Row{{"l-orig", "app", "here", "here/t5", "2026-11-22T00:00:00Z", "-", ",-,", "-"}}
	TERMS = []Term{{"here", "t7", "claude", "l-orig-fix", "working", "-"}, {"here", "here/t5", "claude", "l-orig", "idle", "-"}}
	EV = []string{rlEv("2026-11-22T00:01:00Z", "l-orig", "100-l-orig", "착지 실패(종료 3, 충돌 README.md)", "t9")}
	bsTick(t)
	rl := regexp.MustCompile(`(\t보냄\t[^\t]+\t)[0-9TZ:-]+`).ReplaceAllString(ledger(t), "${1}2026-11-22T00:00:00Z")
	os.WriteFile(DATA+"/reland.tsv", []byte(rl), 0o644)
	out := bsTick(t)
	if qrow("l-orig").F(qState) != "up" || !strings.Contains(ledger(t), "100-l-orig\tl-orig\tl-orig\t기다림\tt7\t") || strings.Contains(ledger(t), "\t다시 띄움\t") {
		t.Fatalf("맡긴 t7(일함)을 보고 기다려야: %v\n%s\n%s", qRows(), out, ledger(t))
	}
}

// 감사 atpbvjo 중간 2(TestZZTakeoverRevivedNotAssigned·TestZZRevivedIdleThenTakeover): 맡긴 뒤 이어 띄움으로 줄이 here/t6에 묶이고(주인 묶임) 그 주인이
// 「중간」으로 쉬어 시간이 넘으면 띄움 대기 — 띄우기의 takeover는 그 앞 주인을 마지막 보고를 가리지 않고 닫고 띄운다. 고치기 전: 장부 보냄 주소만 봐
// 남음(알림 없는 멈춤)
func TestPendRevivedIdleTakenOver(t *testing.T) {
	_, _, n := beFix(t, "l-r")
	bsLed(n, "l-r", "보냄", "here/t5", bsAt(-40*time.Minute))
	if bindRun("l-r", qrow("l-r").F(qRID), "here", "here/t6", "-", "", "") != 0 {
		t.Fatal("이어 띄운 주소로 못 묶음")
	}
	OREC = []Row{{"l-r", "app", "here", "here/t6", utcnow(), "-", ",-,", "-"}}
	TERMS = []Term{{"here", "here/t6", "claude", "l-r", "idle", "-"}}
	EV = []string{rlEv(utcnow(), "l-r", n, "착지 실패(종료 1)", "t9"),
		strings.Join([]string{bsAt(-20 * time.Minute), "here", "here/t6", "l-r", "중간", "-", "작업 중", "-", "t9", "-", "-", "-"}, "\t")}
	out := bsTick(t)
	if rowMode(qrow("l-r")) != mBounced || !strings.Contains(out, "here/t6 쉼") {
		t.Fatalf("주인 here/t6(중간으로 쉼)을 보고 다시 띄움: %v\n%s\n%s", qrow("l-r"), out, ledger(t))
	}
	k := pcSetup(t, "idle", "중간", "wait", "bounced")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n1-pk\tpk\tpk\t보냄\tm/t0\t2026-11-26T00:00:00Z\n1-pk\tpk\tpk\t주인\tm/t1\t2026-11-26T00:10:00Z\n1-pk\tpk\tpk\t다시 띄움\tpk\t2026-11-26T00:40:00Z\n"), 0o644)
	BNS = bnLedger(readRows(DATA + "/reland.tsv"))
	t.Cleanup(func() { BNS = nil })
	if got, why := takeover("pk", "r1", mBounced, &TERMS[0]); got != 1 || k.pcKills() != 1 {
		t.Fatalf("앞 주인을 닫고 띄워야(1·kill 1): %d %q kill %d", got, why, k.pcKills())
	}
}

// 감사 atpbxti 중간 1 — 반송 쪽: 다시 띄운 주인(here/t6)이 ① 일하면 닫지 않고 ② 막힘을 보고하고 쉬면 그만둠(지휘에 막힘 한 번) ③ 같은 사건이 다시
// 와도 한 번만 ④ 중간으로 쉬면 그대로 ⑤ 터미널이 닫히면 그만둠, 꺼져 죽음 기록이 있으면 이어 띄우기 몫이라 그대로. 고치기 전: 닫는 길이 없어 영영 열림
func TestBounceQuitOwnerGaveUp(t *testing.T) {
	for _, c := range []struct {
		name, status, last string
		dead, quit         bool
	}{{"일하는-중", "working", "막힘", false, false}, {"막힘-쉼", "idle", "막힘", false, true}, {"중간-쉼", "idle", "중간", false, false},
		{"닫힘", "", "중간", false, true}, {"꺼져-죽음", "", "중간", true, false}} {
		t.Run(c.name, func(t *testing.T) {
			_, _, n := beFix(t, "l-g")
			rid := qrow("l-g").F(qRID)
			bsLed(n, "l-g", "다시 띄움", "l-g", bsAt(-10*time.Minute))
			bsWaitRow(t, "l-g", n)
			if bindRun("l-g", rid, "here", "here/t6", "-", "", "") != 0 {
				t.Fatal("다시 띄운 실행에 못 묶음")
			}
			bsLed(n, "l-g", "주인", "here/t6", bsAt(-9*time.Minute)) // 옛 판 위에서도 같은 장부가 되게(새 판은 bindRun이 이미 적음 — 같은 주소는 그대로)
			OREC, TERMS = []Row{{"l-g", "app", "here", "here/t6", utcnow(), "-", ",-,", "-"}}, nil
			if c.status != "" {
				TERMS = []Term{{"here", "here/t6", "claude", "l-g", c.status, "-"}}
			}
			if c.dead {
				rvAdd("l-g", rid, "here/t6", "죽음", "-", "-")
			}
			EV = []string{rlEv(bsAt(-20*time.Minute), "l-g", n, "착지 실패(종료 3, 충돌 a.go)", "t9"),
				beEv(bsAt(-time.Minute), "here/t6", "l-g", c.last, "충돌을 못 풂")}
			out := beTick(t)
			out += beTick(t)
			rep, _ := readFile(DATA + "/reports")
			got := strings.Count(ledger(t), "\t그만둠\t")
			if c.quit != (got == 1) || got > 1 || strings.Count(rep, "hf:reland:"+n+":quit") != got {
				t.Fatalf("그만둠 %v 이어야(장부 %d·알림 %d): %s\n%q\n%s", c.quit, got, strings.Count(rep, "hf:reland:"+n+":quit"), ledger(t), rep, out)
			}
			if !c.quit {
				return
			}
			txt, _, end := stBounce(qrow("l-g"), 0, readRows(DATA+"/reland.tsv"), nil, nil, "", stSee{})
			if !end || !strings.HasPrefix(txt, "반송됨 — 그만둠(주인 실행(here/t6)이 다시 내지 않고") {
				t.Fatalf("줄의 끝 판정이 그만둠으로 끝: %q %v", txt, end)
			}
		})
	}
}

// 감사 atpc11q 높음 1(TestZZTimeoutRelaunchThenQuit): 시간 넘김으로 다시 띄우기로 한 같은 바퀴(맡긴 실행 here/t5는 닫힘) — 띄움 대기는 주인이 없어
// 그만둠 판정이 없다. 띄우기가 here/t6을 묶으면(고치는 중) 일하는 동안 열린 채, 끝 칸도 「끝」이 아니다. 고치기 전(접은 레인 판): 닫힌 옛 주인으로 그만둠
func TestTimeoutRelaunchThenBind(t *testing.T) {
	_, _, n := beFix(t, "l-z")
	TERMS = nil
	bsLed(n, "l-z", "보냄", "here/t5", bsAt(-40*time.Minute))
	EV = []string{rlEv(bsAt(-41*time.Minute), "l-z", n, "착지 실패(종료 3, 충돌 a.go)", "t9")}
	out := beTick(t)
	r := qrow("l-z")
	if r.F(qState) != "wait" || rowMode(r) != mBounced || strings.Contains(ledger(t), "그만둠") {
		t.Fatalf("닫힌 맡긴 실행 → 띄움 대기, 그만둠 없음: %v\n%s\n%s", r, out, ledger(t))
	}
	if bindRun("l-z", r.F(qRID), "here", "here/t6", "-", "-", "") != 0 { // 같은 바퀴의 띄우기
		t.Fatal("못 묶음")
	}
	TERMS = []Term{{"here", "here/t6", "claude", "l-z", "working", "-"}}
	out = beTick(t)
	rep, _ := readFile(DATA + "/reports")
	txt, _, end := stBounce(qrow("l-z"), 0, readRows(DATA+"/reland.tsv"), nil, nil, "working", stSee{})
	if strings.Contains(ledger(t), "그만둠") || strings.Contains(rep, "고칠 실행 없음") || end || !strings.Contains(ledger(t), n+"\tl-z\tl-z\t주인\there/t6\t") {
		t.Fatalf("묶인 실행이 일하는 동안 열림·끝 아님(%q %v): %s\n%q\n%s", txt, end, ledger(t), rep, out)
	}
}

// ── 재현 5: 운영 12-01 04:02 — 실패한 그 제출 자신의 착지 중 표식이 원격에 남은 바퀴에 막힘 사건이 옴 → 「착지 중」으로 닫지 않고 지금 규칙대로
// 맡긴다. 진짜 새 제출(다른 큐 이름)이 착지 중이면 다시 냄(열림)
func TestBsSelfLanding(t *testing.T) {
	w, git, n := beFix(t, "l-sl")
	TERMS[0].Status = "idle"
	git(w, "fetch", "-q", "origin", "refs/merge-failed/"+n)
	git(w, "push", "-q", "origin", "FETCH_HEAD:refs/merge-queue/"+n, "FETCH_HEAD:refs/herdr/landing/"+n)
	EV = []string{rlEv(utcnow(), "l-sl", n, "착지 실패(종료 1)", "t9")}
	out := bsTick(t)
	if strings.Contains(ledger(t), "\t착지 중\t") || !strings.Contains(ledger(t), n+"\tl-sl\tl-sl\t보냄\there/t5\t") {
		t.Fatalf("반송된 그 제출의 흔적은 새 제출이 아니다 — 맡김: %s\n%s", ledger(t), out)
	}
	w2, git2, m := beFix(t, "l-sm")
	git2(w2, "push", "-q", "origin", "HEAD:refs/merge-queue/"+fmt.Sprintf("%d-l-sm", time.Now().Unix()+60))
	EV = []string{rlEv(utcnow(), "l-sm", m, "착지 실패(종료 1)", "t9")}
	bsTick(t)
	if !strings.Contains(ledger(t), m+"\tl-sm\tl-sm\t다시 냄\t") {
		t.Fatalf("다른 큐 이름의 제출이 병합기에 있으면 다시 냄: %s", ledger(t))
	}
}

// ── 재현 6: 병합 재감사의 반송 항목

// 높음(두 번째 requeue된 반송): 맡긴 반송 n1이 열린 채 같은 레인의 다른 큐 이름 반송 n2가 오면 n1은 넘어섬(닫힘), n2는 따로 주인을 정한다. 고치기 전:
// n1이 영영 「보냄」으로 열려 있다
func TestBsSuperseded(t *testing.T) {
	w, git, n1 := beFix(t, "l-sp")
	TERMS[0].Status = "idle"
	bsLed(n1, "l-sp", "보냄", "here/t5", utcnow())
	n2 := fmt.Sprintf("%d-l-sp", time.Now().Unix()+30)
	rlPush(t, w, git, n2)
	EV = []string{rlEv(utcnow(), "l-sp", n1, "착지 실패(종료 75, 일시 실패가 3번 넘음)", "t9"), rlEv(bsAt(time.Minute), "l-sp", n2, "착지 실패(종료 75, 일시 실패가 3번 넘음)", "t9")}
	out := bsTick(t)
	if !strings.Contains(ledger(t), n1+"\tl-sp\tl-sp\t넘어섬\t"+n2+"\t") || !strings.Contains(ledger(t), n2+"\tl-sp\tl-sp\t보냄\there/t5\t") {
		t.Fatalf("n1 넘어섬·n2 맡김: %s\n%s", ledger(t), out)
	}
	for _, st := range []bnSt{bsAwait, bsFixing, bsResub} { // 표 칸 「× 다시 반송」 — 상태마다
		t.Run(string(st), func(t *testing.T) {
			n, w, git := bsStateW(t, "l-sq", st)
			m := fmt.Sprintf("%d-l-sq", time.Now().Unix()+30)
			rlPush(t, w, git, m)
			EV = append(EV, rlEv(bsAt(time.Minute), "l-sq", m, "착지 실패(종료 1)", "t9"))
			out := beTick(t)
			if !strings.Contains(ledger(t), n+"\tl-sq\tl-sq\t넘어섬\t"+m+"\t") {
				t.Fatalf("넘어섬: %s\n%s", ledger(t), out)
			}
		})
	}
}

// 중간 2(병합기 기계가 적은 그 레인의 막힘 — 멈춤 알림 등): 「다시 냄」으로 읽지 않는다(그 레인의 제출·병합기 큐만). 고치기 전: 다시 냄으로 닫혀 시간
// 넘김 판정이 꺼짐
func TestBsMergerBlockNotResub(t *testing.T) {
	_, _, n := beFix(t, "l-k")
	bsLed(n, "l-k", "보냄", "here/t5", utcnow())
	EV = []string{rlEv(utcnow(), "l-k", n, "착지 실패(종료 1)", "t9"),
		strings.Join([]string{bsAt(time.Minute), "box", "-", "l-k", "막힘", "-", "멈춘 레인 l-k — 20분째 조용함", "-", "t9", "-", "-", "-"}, "\t")}
	out := bsTick(t)
	if strings.Contains(ledger(t), "\t다시 냄\t") {
		t.Fatalf("병합기 기계의 막힘은 다시 냄이 아니다: %s\n%s", ledger(t), out)
	}
}

// 중간 5(줄을 받기 전에 난 반송): 지휘가 rm 뒤 같은 이름을 다시 넣었는데 옛 제출이 반송됨 — 새 줄을 옛 반송으로 돌리지 않고 장부 「줄 바뀜」(닫힘
// 지움). 고치기 전: 새 줄이 옛 커밋으로 옮기는 반송됨 대기가 됨
func TestBsBeforeAccept(t *testing.T) {
	w, git := bnRepo(t)
	n := fmt.Sprintf("%d-l-ba", time.Now().Unix()-3600)
	rlPush(t, w, git, n)
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"), 0o644)
	os.WriteFile(DATA+"/l-ba.md", []byte("# l-ba\n"), 0o644)
	appendLine(Q, pad16("l-ba", "app", DATA+"/l-ba.md", "-", "-", "up", "here", "here/t5", "-", "2026-11-22T00:00", "-", "t9", "normal", "-", "auto").Line()) // 줄 ID = 지금(반송 뒤 접수)
	EV = []string{rlEv(utcnow(), "l-ba", n, "착지 실패(종료 1)", "t9")}
	out := bsTick(t)
	if r := qrow("l-ba"); r.F(qState) != "up" || !strings.Contains(ledger(t), n+"\tl-ba\tl-ba\t줄 바뀜\t") {
		t.Fatalf("접수 앞 반송은 닫힘 지움: %v\n%s\n%s", r, out, ledger(t))
	}
}

// ── 재현 7: 운영 장면 넷

// 옛 꼴 장부로 처음 돌 때(불변 I6): 옛 판이 「보냄 → 다시 띄움」을 적고 다시 띄운 실행(here/t6)이 떠 일하는 중(주인 줄 없음) — 첫 바퀴는 거짓 닫힘·거짓
// 알림 없이 그 실행을 주인으로 적는다(고치는 중). 그 실행이 막힘으로 쉬면 그때 그만둠 한 번. 고치기 전: 주인을 모른 채 열림(그만둠 길 없음)
func TestBsOldLedgerFirstRun(t *testing.T) {
	_, _, n := beFix(t, "l-old")
	bsLed(n, "l-old", "보냄", "here/t5", bsAt(-90*time.Minute))
	bsLed(n, "l-old", "다시 띄움", "l-old", bsAt(-50*time.Minute))
	if qset(true, qrow("l-old").F(qRID), "l-old", "up", "here", "here/t6", "-", "-", "") != 0 { // 옛 판 띄우기(장부에 안 적음)
		t.Fatal("못 묶음")
	}
	OREC = []Row{{"l-old", "app", "here", "here/t6", utcnow(), "-", ",-,", "-"}}
	TERMS = []Term{{"here", "here/t6", "claude", "l-old", "working", "-"}}
	EV = []string{rlEv(bsAt(-91*time.Minute), "l-old", n, "착지 실패(종료 1)", "t9")}
	out := beTick(t)
	rep, _ := readFile(DATA + "/reports")
	if rep != "" || strings.Contains(ledger(t), "그만둠") || !strings.Contains(ledger(t), n+"\tl-old\tl-old\t주인\there/t6\t") || qrow("l-old").F(qAddr) != "here/t6" {
		t.Fatalf("첫 바퀴: 주인 here/t6, 알림·닫힘 없음: %q\n%s\n%s", rep, ledger(t), out)
	}
	TERMS[0].Status = "idle"
	EV = append(EV, beEv(bsAt(-time.Minute), "here/t6", "l-old", "막힘", "못 풂"))
	beTick(t)
	beTick(t)
	if rep, _ := readFile(DATA + "/reports"); strings.Count(ledger(t), "\t그만둠\t") != 1 || strings.Count(rep, ":quit|") != 1 {
		t.Fatalf("막힘으로 쉬면 그만둠 한 번: %q\n%s", rep, ledger(t))
	}
}

// 같은 바퀴 두 번(전이는 한 번): 시간 넘긴 맡김이 띄움 대기로 간 뒤 같은 사실로 바퀴를 또 돌려도 장부·알림·줄이 그대로
func TestBsTwiceOneStep(t *testing.T) {
	_, _, n := beFix(t, "l-tw")
	TERMS = nil
	bsLed(n, "l-tw", "보냄", "here/t5", bsAt(-40*time.Minute))
	EV = []string{rlEv(bsAt(-41*time.Minute), "l-tw", n, "착지 실패(종료 1)", "t9")}
	beTick(t)
	led, rep := ledger(t), ""
	rep, _ = readFile(DATA + "/reports")
	beTick(t)
	if rep2, _ := readFile(DATA + "/reports"); ledger(t) != led || rep2 != rep || qrow("l-tw").F(qState) != "wait" {
		t.Fatalf("두 번째 바퀴는 조용해야:\n%s\n---\n%s\n%q", led, ledger(t), rep2)
	}
}

// 걸음 순서 반대: 띄우기(bindRun)가 바퀴의 전이보다 먼저든 나중이든 같은 장부 — 띄움 대기 → 묶임 → 고치는 중, 주인은 묶인 실행 하나
func TestBsOrderReversed(t *testing.T) {
	var got []string
	for _, bindFirst := range []bool{true, false} {
		_, _, n := beFix(t, "l-or")
		bsLed(n, "l-or", "다시 띄움", "l-or", utcnow())
		bsWaitRow(t, "l-or", n)
		TERMS = []Term{{"here", "here/t6", "claude", "l-or", "working", "-"}}
		EV = []string{rlEv(utcnow(), "l-or", n, "착지 실패(종료 1)", "t9")}
		bind := func() {
			if bindRun("l-or", qrow("l-or").F(qRID), "here", "here/t6", "-", "-", "") != 0 {
				t.Fatal("못 묶음")
			}
		}
		if bindFirst {
			bind()
			beTick(t)
		} else {
			beTick(t)
			bind()
			beTick(t)
		}
		got = append(got, strings.ReplaceAll(owLedger(t), n, "N"))
	}
	if got[0] != got[1] || strings.Count(got[0], "|주인|here/t6|") != 1 {
		t.Fatalf("순서와 상관없이 같은 장부(주인 here/t6 한 줄):\n%s\n---\n%s", got[0], got[1])
	}
}

// 원격·터미널 상태를 못 읽는 바퀴(모름은 전이하지 않고 기다림): 사건 못 읽음(EVBAD)·병합기 큐 못 읽음·주인 기계 사건 모름이면 장부·줄 그대로
func TestBsUnknownNoStep(t *testing.T) {
	for _, c := range []string{"사건", "큐", "주인-기계", "사건-창-밖"} {
		t.Run(c, func(t *testing.T) {
			_, _, n := beFix(t, "l-un")
			TERMS[0].Status = "idle"
			bsLed(n, "l-un", "보냄", "here/t5", bsAt(-40*time.Minute))
			EV = []string{rlEv(bsAt(-41*time.Minute), "l-un", n, "착지 실패(종료 1)", "t9")}
			before := ledger(t)
			switch c {
			case "사건":
				EVBAD = true
				t.Cleanup(func() { EVBAD = false })
				bsTick(t)
			case "큐":
				MQP, MQS, MQBAD = ",app", nil, ",app"
				dupCapture(t, relandTick)
			case "주인-기계": // 맡긴 실행의 기계가 끊김(연결 안 됨) — relandRun 모름
				os.WriteFile(DATA+"/reland.tsv", []byte(strings.Replace(before, "\there/t5\t", "\tfar/t3\t", 1)), 0o644)
				before = ledger(t)
				OREC, TERMS = nil, nil
				bsTick(t)
			case "사건-창-밖": // 깔리는 순간의 옛 맡김(반송 사건이 이 바퀴 사건에 없음, 맡긴 실행 닫힘) — 옛 판처럼 판정하지 않는다(거짓 다시 띄움 0, 불변 I6)
				OREC, TERMS, EV = nil, nil, nil
				bsTick(t)
			}
			if ledger(t) != before || qrow("l-un").F(qState) != "up" {
				t.Fatalf("모름은 전이하지 않는다: %s", ledger(t))
			}
		})
	}
}
