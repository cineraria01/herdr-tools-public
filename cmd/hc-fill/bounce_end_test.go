package main

// ht-bounce-one-owner B(2026-11-30): 반송 한 건의 「끝」은 bounceEnd 하나가 정하고(그 반송 뒤 그 줄 이름·옛 판 -reland 줄 이름의 착지, 또는
// 반송 커밋이 기본 가지에 있음), 겹침(쓰기 소유)·띄우기·status가 같은 장부를 읽는다. rm은 그 줄의 쓰기 소유도 푼다.
// 모든 장면에서 「한 반송 ID에 동시에 떠 있는 고치는 실행은 0~1개」를 단언한다(fixers).

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/journal"
)

// beFix: bnRepo 위에 — 대기열 줄 하나(떠 있음, 주소 here/t1)와 그 실행의 쓰기 소유 기록, 살아 있는 터미널. 반송 이름은 지금 초 뒤(줄 접수 뒤)
func beFix(t *testing.T, lane string) (w string, git func(string, ...string), n string) {
	t.Helper()
	w, git = bnRepo(t)
	t.Setenv(journal.Env, DATA+"/journal.jsonl")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"), 0o644)
	n = fmt.Sprintf("%d-%s", time.Now().Unix()+5, lane)
	os.WriteFile(w+"/"+lane+".txt", []byte(lane+"\n"), 0o644)
	git(w, "add", "--", lane+".txt")
	git(w, "commit", "-q", "-m", lane+": 일")
	git(w, "push", "-q", "origin", "HEAD:refs/merge-failed/"+n)
	git(w, "reset", "-q", "--hard", "origin/main")
	bnRow(t, lane)
	OREC = []Row{{lane, "app", "here", "here/t5", utcnow(), "-", ",-,", "-"}}
	TERMS = []Term{{"here", "here/t5", "claude", lane, "working", "-"}}
	OVM = "off"
	return w, git, n
}

// beEv: 사건 한 줄(시각·터미널·레인·상태·글)
func beEv(tm, term, lane, st, msg string) string {
	return strings.Join([]string{tm, "here", term, lane, st, "-", msg, "-", "t9", "-", "-", "-"}, "\t")
}

// beTick: 바퀴의 반송 전이(relandTick — 끝 판정도 여기, ht-bounce-state)와 소유 맞추기(그 머리에서 bounceEndTick이 장부를 읽음) — run 바퀴 차례
func beTick(t *testing.T) string {
	t.Helper()
	MQP, MQS, MQBAD = "", nil, ""
	return dupCapture(t, func() { relandTick(); syncOwners() })
}

// sendsTo: 가짜 hc에 간 hc send 가운데 그 주소로 간 글
func sendsTo(addr string) []string {
	s, _ := readFile(DATA + "/sends")
	var o []string
	for _, l := range lines(s) {
		if rest, ok := strings.CutPrefix(l, "send|"+addr+"|"); ok {
			o = append(o, rest)
		}
	}
	return o
}

// fixers: 반송 n을 지금 고치는 실행 수 — 고치라는 글을 받은(장부 보냄) 살아 있는 원래 실행 + 떠 있거나 띄울 다시 맞춤 줄(-reland)·반송됨 대기 줄.
// 끝난 반송은 0
func fixers(t *testing.T, n, lane string) int {
	t.Helper()
	k := 0
	for _, b := range bnLedger(readRows(DATA + "/reland.tsv")) {
		if b.N != n || b.over() {
			continue
		}
		if (b.What == "보냄" || b.What == "기다림") && lalive(b.Arg, lane) { // 기다림: 맡긴 실행이 아직 고치는 중(C)
			k++
		}
		for _, x := range b.Names[1:] {
			if r := qrow(x); r != nil && (r.F(qState) == "wait" || lalive(r.F(qAddr), x)) {
				k++
			}
		}
	}
	if r := qrow(lane); r != nil && r.F(qState) == "wait" && rowMode(r) == mBounced {
		k++
	}
	return k
}

func ledger(t *testing.T) string { t.Helper(); s, _ := readFile(DATA + "/reland.tsv"); return s }

// beSec <레인> <반송>: 그 반송으로 다시 띄울 반송 절(bounceRelaunch가 줄을 반송됨 대기로 돌리기 전에 쓰는 것 — 다시 쌓기 절과 가르는 참조)
func beSec(t *testing.T, lane, n string) {
	t.Helper()
	if err := os.MkdirAll(DATA+"/bounce", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bounceFile(lane), []byte("## 반송 — …\n1. git fetch origin refs/merge-failed/"+n+" 뒤 git reset --keep FETCH_HEAD\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 사건 1 · 옛 판 줄과 섞임(장면 9): 자동 제출 뒤 작업 트리가 지워진 원래 실행이 살아 있는데 충돌 반송 → C 전 옛 판이 -reland 하나를 넣었다
// (장부 넣음·대기열 -reland 줄, 원래 실행에는 고치라는 글 없음 — C 뒤 판은 그 줄을 만들지 않고 읽기만). -reland가 착지하면 같은 바퀴에 원래 줄의
// 반송이 끝(장부 끝·쓰기 소유 풂·뒤 레인이 기다리던 소유가 사라짐)이고 살아 있는 원래 실행에 「끝」 한 번 — 고치는 실행은 늘 0~1개
func TestBounceEndRelandLands(t *testing.T) {
	_, _, n := beFix(t, "l-x")
	EV = []string{rlEv(utcnow(), "l-x", n, "착지 실패(종료 3, 충돌 a.go)", "t9")}
	appendLine(DATA+"/reland.tsv", strings.Join([]string{n, "l-x", "l-x", "넣음", "l-x-reland", utcnow(), "t9", "자동 다시 맞춤 넣음 l-x-reland", "-"}, "\t"))
	os.WriteFile(DATA+"/l-x-reland.md", []byte("# l-x-reland\n"), 0o644)
	appendLine(Q, pad16("l-x-reland", "app", DATA+"/l-x-reland.md", "-", "-", "wait", "-", "-", "-", "2026-11-22T00:00", "-", "t9", "high", "-", "no-audit").Line())
	MQP, MQS, MQBAD = "", nil, ""
	relandTick() // 옛 넣음이 이 반송을 받았다 — C 판은 다시 다루지 않는다(맡김도 다시 띄움도 없음)
	if qrow("l-x-reland") == nil || len(sendsTo("here/t5")) != 0 || qrow("l-x").F(qState) != "up" {
		t.Fatalf("옛 판 길: -reland 하나, 원래 실행에 보냄 없음: %v %q", qRows(), sendsTo("here/t5"))
	}
	if k := fixers(t, n, "l-x"); k != 1 {
		t.Fatalf("고치는 실행 %d개(1이어야)", k)
	}
	beTick(t)
	if len(OREC) != 1 || !strings.Contains(ledger(t), "\t넣음\tl-x-reland\t") || strings.Contains(ledger(t), "\t끝\t") {
		t.Fatalf("-reland 착지 전: 원래 줄 소유 유지·끝 아님: %v\n%s", OREC, ledger(t))
	}
	led := readRows(DATA + "/reland.tsv")
	if s, _, end := stBounce(qrow("l-x"), 0, led, nil, nil, "", stSee{}); end || s != "반송됨 — l-x-reland 가 다시 맞춤 중" {
		t.Fatalf("status: -reland 착지 전은 끝 아님: %q %v", s, end)
	}
	if owners("l-y", "app") == nil {
		t.Fatalf("뒤 레인은 원래 줄 소유를 본다(앞 조건)")
	}

	EV = append(EV, beEv(time.Now().UTC().Add(time.Minute).Format("2006-01-02T15:04:05Z"), "-", "l-x-reland", "착지", "병합기 착지"))
	out := beTick(t)
	if len(OREC) != 0 || owners("l-y", "app") != nil {
		t.Fatalf("-reland 착지 → 같은 바퀴에 원래 줄 쓰기 소유 풂: %v\n%s", OREC, out)
	}
	if !strings.Contains(ledger(t), n+"\tl-x\tl-x\t끝\t착지 l-x-reland\t") {
		t.Fatalf("장부 끝: %s", ledger(t))
	}
	if m := sendsTo("here/t5"); len(m) != 1 || !strings.Contains(m[0], "반송(refs/merge-failed/"+n+")은 끝났다 — l-x-reland 가 착지했다. 다시 내지 마라") {
		t.Fatalf("살아 있는 원래 실행에 끝 한 번: %q", m)
	}
	led = readRows(DATA + "/reland.tsv")
	if s, _, end := stBounce(qrow("l-x"), 0, led, nil, nil, "", stSee{}); !end || s != "반송됨 → l-x-reland 착지" {
		t.Fatalf("status: 끝: %q %v", s, end)
	}
	if k := fixers(t, n, "l-x"); k != 0 {
		t.Fatalf("끝난 반송의 고치는 실행 %d개", k)
	}
	OREC = []Row{{"l-x", "app", "here", "here/t5", time.Now().UTC().Add(-time.Hour).Format("2006-01-02T15:04:05Z"), "-", ",-,", "-"}}
	beTick(t) // 둘째 바퀴: 입양도 다시 하지 않고(같은 이름 살아 있는 터미널), 알림·장부 끝도 한 번
	if len(OREC) != 0 || len(sendsTo("here/t5")) != 1 || strings.Count(ledger(t), "\t끝\t") != 1 {
		t.Fatalf("둘째 바퀴: %v %q\n%s", OREC, sendsTo("here/t5"), ledger(t))
	}
}

// 사건 1 변이: 다른 실행이 같은 내용을 기본 가지에 넣음(cherry-pick 등) → 원래 실행이 working이어도 끝, 「끝」 한 번, 소유 풂
func TestBounceEndInMain(t *testing.T) {
	w, git, n := beFix(t, "l-m")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"+n+"\tl-m\tl-m\t보냄\there/t5\t"+utcnow()+"\n"), 0o644)
	if k := fixers(t, n, "l-m"); k != 1 {
		t.Fatalf("맡김 뒤 고치는 실행 %d개", k)
	}
	EV = []string{rlEv(utcnow(), "l-m", n, "착지 실패(종료 1)", "t9")}
	beTick(t)
	if len(OREC) != 1 || strings.Contains(ledger(t), "\t끝\t") {
		t.Fatalf("아직 기본 가지에 없음 — 끝 아님: %v\n%s", OREC, ledger(t))
	}
	git(w, "fetch", "-q", "origin", "refs/merge-failed/"+n)
	git(w, "cherry-pick", "FETCH_HEAD")
	git(w, "push", "-q", "origin", "HEAD:refs/heads/main")
	beTick(t)
	if len(OREC) != 0 || !strings.Contains(ledger(t), n+"\tl-m\tl-m\t끝\t이미 main\t") {
		t.Fatalf("이미 main → 끝·소유 풂: %v\n%s", OREC, ledger(t))
	}
	if m := sendsTo("here/t5"); len(m) != 1 || !strings.Contains(m[0], "같은 내용이 이미 기본 가지에 있다. 다시 내지 마라") {
		t.Fatalf("working인 원래 실행에도 끝 한 번: %q", m)
	}
	if s, _, end := stBounce(qrow("l-m"), 0, readRows(DATA+"/reland.tsv"), nil, nil, "", stSee{}); !end || s != "반송됨 — 이미 main" {
		t.Fatalf("status: %q %v", s, end)
	}
	if k := fixers(t, n, "l-m"); k != 0 {
		t.Fatalf("끝난 반송의 고치는 실행 %d개", k)
	}
}

// 사건 3: 75 반송을 받은 원래 실행에 지휘가 손으로 시켜 같은 커밋으로 다시 냄 → 착지 → 끝(스스로 다시 낸 실행에는 「끝」을 보내지 않는다).
// 변이: 줄이 이미 반송됨 대기인데 그 이름 착지가 생김 → 그 줄은 끝난 줄(떠 있음·주소 -)이 되고, 바꾸기 전 줄로 띄우려 해도 bounceHold가 막는다
func TestBounceEndResubmitLands(t *testing.T) {
	_, _, n := beFix(t, "l-v")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"+n+"\tl-v\tl-v\t보냄\there/t5\t"+utcnow()+"\n"), 0o644)
	later := func(m int) string {
		return time.Now().UTC().Add(time.Duration(m) * time.Minute).Format("2006-01-02T15:04:05Z")
	}
	EV = []string{rlEv(utcnow(), "l-v", n, "착지 실패(종료 75, 일시 실패가 3번 넘음)", "t9"),
		beEv(later(1), "here/t5", "l-v", "제출", "제출 ID box-2"), beEv(later(2), "-", "l-v", "착지", "병합기 착지 제출 ID box-2")}
	beTick(t)
	if len(OREC) != 0 || !strings.Contains(ledger(t), n+"\tl-v\tl-v\t끝\t착지 l-v\t") || len(sendsTo("here/t5")) != 0 {
		t.Fatalf("다시 낸 제출 착지 → 끝, 스스로 다시 낸 실행엔 안 보냄: %v %q\n%s", OREC, sendsTo("here/t5"), ledger(t))
	}

	// 변이: 반송됨 대기 줄(다시 띄움)
	_, _, n2 := beFix(t, "l-b")
	old := qrow("l-b")
	if qset(true, old.F(qRID), "l-b", "wait", "-", "-", "-", mBounced.val(), "") != 0 {
		t.Fatal("qset")
	}
	stale := qrow("l-b") // 바퀴가 먼저 읽은 줄(ROWS)
	beSec(t, "l-b", n2)
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"+n2+"\tl-b\tl-b\t다시 띄움\tl-b\t"+utcnow()+"\n"), 0o644)
	OREC, TERMS = nil, nil
	if k := fixers(t, n2, "l-b"); k != 1 {
		t.Fatalf("반송됨 대기의 고치는 실행 %d개", k)
	}
	EV = []string{rlEv(utcnow(), "l-b", n2, "착지 실패(종료 1)", "t9"), beEv(later(3), "-", "l-b", "착지", "병합기 착지")}
	beTick(t)
	r := qrow("l-b")
	if r.F(qState) != "up" || r.F(qAddr) != "-" || rowMode(r) == mBounced || r.F(qRID) != old.F(qRID) {
		t.Fatalf("끝난 반송됨 대기 줄은 끝난 줄로(같은 줄 ID): %v", r)
	}
	if !bounceHold(stale) {
		t.Fatalf("바꾸기 전 줄로도 띄우지 않는다")
	}
	if k := fixers(t, n2, "l-b"); k != 0 {
		t.Fatalf("끝난 반송의 고치는 실행 %d개", k)
	}
}

// 끝난 줄의 꼴(감사 atpb2z8 중간 1 — 기계 칸 「-」인 떠 있음 줄을 닿지 않음 판정이 끊긴 기계 「-」로 읽어 10분 뒤 지휘에 막힘을 냈다): 끝난 반송됨
// 대기 줄의 기계는 그 줄 마지막 실행의 기계(시도 기록), 없으면 이 기계 — 주소는 「-」. 다음 바퀴의 닿지 않음 판정이 기계 「-」를 적지 않고, 꺼져 죽음
// 후보도 아니다
func TestBounceEndRowShape(t *testing.T) {
	for _, tc := range []struct{ try, want string }{{"box", "box"}, {"", "here"}} {
		_, _, n := beFix(t, "l-e")
		r := qrow("l-e")
		qset(true, r.F(qRID), "l-e", "wait", "-", "-", "-", mBounced.val(), "")
		if tc.try != "" {
			os.WriteFile(DATA+"/try.tsv", []byte(strings.Join([]string{"l-e", r.F(qRID), tc.try, "-", "auto", tc.try + "/t9", "t9@1"}, "\t")+"\n"), 0o644)
		}
		beSec(t, "l-e", n)
		os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"+n+"\tl-e\tl-e\t다시 띄움\tl-e\t"+utcnow()+"\n"), 0o644)
		OREC, TERMS = nil, nil
		EV = []string{rlEv(utcnow(), "l-e", n, "착지 실패(종료 1)", "t9"),
			beEv(time.Now().UTC().Add(time.Minute).Format("2006-01-02T15:04:05Z"), "-", "l-e", "착지", "병합기 착지")}
		beTick(t)
		q := qrow("l-e")
		if q.F(qState) != "up" || q.F(qMach) != tc.want || q.F(qAddr) != "-" {
			t.Fatalf("끝난 줄: 떠 있음·기계 %s·주소 -: %v", tc.want, q)
		}
		LSSNAP = true
		if deadCand(q) {
			t.Fatalf("끝난 줄은 꺼져 죽음 후보가 아니다: %v", q)
		}
		out := dupCapture(t, func() { unreachTick(); unreachTick() })
		if rc, _ := readFile(DATA + "/reach.tsv"); strings.HasPrefix(rc, "-\t") || strings.Contains(rc, "\n-\t") || strings.Contains(out, "기계 - ") {
			t.Fatalf("닿지 않음 판정이 기계 「-」를 보지 않는다: %q\n%s", rc, out)
		}
	}
}

// 다시 쌓기(restack.go)가 돌린 반송됨 대기 줄: 그 레인의 지난 반송이 끝(이미 main)이어도 그 반송이 줄을 돌린 것이 아니면(다시 띄움 없음) 끝난 줄로
// 바꾸지 않고 띄우기도 막지 않는다
func TestBounceEndRestackRow(t *testing.T) {
	_, _, n := beFix(t, "l-s")
	r := qrow("l-s")
	qset(true, r.F(qRID), "l-s", "wait", "-", "-", "-", mBounced.val(), "")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"+n+"\tl-s\tl-s\t이미 main\t-\t"+utcnow()+"\n"), 0o644)
	OREC, TERMS, EV = nil, nil, nil
	beTick(t)
	if r := qrow("l-s"); r.F(qState) != "wait" || rowMode(r) != mBounced {
		t.Fatalf("다시 쌓기 반송됨 대기는 그대로: %v", r)
	}
	MQP, MQS, MQBAD = "", nil, ""
	if bounceHold(qrow("l-s")) {
		t.Fatalf("다시 쌓기 반송됨 대기는 띄운다")
	}
}

// 반송됨 대기 줄의 다시 낸 제출이 병합기 큐에 있으면(옛 실행이 지휘 글로 다시 냄) 결과 전에는 옛 실행을 닫지도 새로 띄우지도 않는다 — 고치는
// 실행이 둘이 되지 않게. 큐에서 빠지면 다시 띄울 수 있다
func TestBounceHoldQueued(t *testing.T) {
	w, git, n := beFix(t, "l-q")
	r := qrow("l-q")
	qset(true, r.F(qRID), "l-q", "wait", "-", "-", "-", mBounced.val(), "")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"+n+"\tl-q\tl-q\t다시 띄움\tl-q\t"+utcnow()+"\n"), 0o644)
	qref := fmt.Sprintf("refs/merge-queue/%d-l-q", time.Now().Unix()+9)
	git(w, "push", "-q", "origin", "HEAD:"+qref)
	EV = nil
	beTick(t)
	MQP, MQS, MQBAD = "", nil, ""
	if out := dupCapture(t, func() {
		if !bounceHold(qrow("l-q")) {
			t.Errorf("큐에 다시 낸 제출 — 띄우지 않음")
		}
	}); !strings.Contains(out, "이 다시 냄 — 띄우지 않음") {
		t.Fatalf("까닭(반송 상태 다시 냄): %q", out)
	}
	// 다시 냄은 병합기 결과로만 닫힌다(ht-bounce-state — 착지·다시 반송): 큐에서 빠져도 띄우지 않고, 그 이름이 착지하면 끝난 줄로
	git(w, "push", "-q", "origin", ":"+qref)
	MQP, MQS, MQBAD = "", nil, ""
	if !bounceHold(qrow("l-q")) {
		t.Fatalf("다시 냄은 결과 전까지 띄우지 않는다")
	}
	EV = []string{beEv(time.Now().UTC().Add(time.Minute).Format("2006-01-02T15:04:05Z"), "-", "l-q", "착지", "병합기 착지")}
	beTick(t)
	if r := qrow("l-q"); r.F(qState) != "up" || rowMode(r) == mBounced {
		t.Fatalf("착지 → 끝난 줄: %v\n%s", r, ledger(t))
	}
}

// rm: 지휘가 대기열에서 뺀 줄의 쓰기 소유는 다음 바퀴에 풀리고, 살아 있는 실행에 「대기열에서 빠짐 — 다시 내지 마라」 한 줄(한 번).
// rm 뒤에 시작한 실행(같은 이름으로 다시 넣은 줄의 실행)의 소유는 그대로
func TestBounceRmReleasesOwner(t *testing.T) {
	beFix(t, "l-r")
	OREC[0] = OREC[0].Set(owStart, time.Now().UTC().Add(-time.Minute).Format("2006-01-02T15:04:05Z"))
	dupCapture(t, func() { rmCmd([]string{"l-r", "--force", "--why", "지휘가 닫음"}) })
	OREC = append(OREC, Row{"l-r2", "app", "here", "here/t6", time.Now().UTC().Add(time.Hour).Format("2006-01-02T15:04:05Z"), "-", ",-,", "-"})
	TERMS = append(TERMS, Term{"here", "here/t6", "claude", "l-r2", "working", "-"})
	journalRm := func(lane string) {
		if err := appendLine(DATA+"/journal.jsonl", `{"time":"`+time.Now().UTC().Format(time.RFC3339)+`","by":"t","tool":"hc-fill","action":"rm","target":"`+lane+`","result":"됨"}`); err != nil {
			t.Fatal(err)
		}
	}
	journalRm("l-r2") // l-r2의 실행은 rm 뒤(한 시간 뒤)에 시작 — 그 실행 소유는 그대로
	EV = nil
	out := beTick(t)
	if len(OREC) != 1 || OREC[0].F(owLane) != "l-r2" || !strings.Contains(out, "겹침: l-r 대기열에서 빠짐(rm) — 쓰기 소유 풂") {
		t.Fatalf("rm된 줄 소유 풂(뒤에 시작한 실행은 그대로): %v\n%s", OREC, out)
	}
	if m := sendsTo("here/t5"); len(m) != 1 || !strings.Contains(m[0], "l-r 는 대기열에서 빠졌다(hc-fill rm) — 다시 내지 마라") {
		t.Fatalf("살아 있는 실행에 한 줄: %q", m)
	}
	beTick(t)
	if len(sendsTo("here/t5")) != 1 || len(sendsTo("here/t6")) != 0 {
		t.Fatalf("한 번만: %q %q", sendsTo("here/t5"), sendsTo("here/t6"))
	}
}

// 옛 판 장부와 섞임: 열쇠 없는 옛 넣음·옛 보냄·이미 끝난 줄이 섞여도 끝까지 간다 — 끝난 반송은 다시 보지 않고(이미 main은 git을 다시 안 부름),
// 줄 접수 전 반송은 줄을 끝내지 않는다
func TestBounceEndOldLedger(t *testing.T) {
	_, _, n := beFix(t, "l-o")
	old := "1700000000-l-o" // 줄 접수 전 반송(옛 줄) — 끝이어도 이 줄과 상관없다
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"+
		old+"\tl-o\tl-o\t넣음\tl-o-reland\t2026-11-22T00:00:00Z\n"+old+"\tl-o\tl-o\t끝\t착지 l-o-reland\t2026-11-22T00:01:00Z\n"+
		n+"\tl-o\tl-o\t보냄\there/t5\t"+utcnow()+"\n"+n+"\tl-o\tl-o\t알림\t보냄\t"+utcnow()+"\n"), 0o644)
	EV = []string{beEv(time.Now().UTC().Add(-time.Hour).Format("2006-01-02T15:04:05Z"), "-", "l-o-reland", "착지", "옛 착지")}
	beTick(t)
	if len(OREC) != 1 || strings.Count(ledger(t), "\t끝\t") != 1 {
		t.Fatalf("줄 접수 전 반송의 끝·반송 전 착지로는 지금 반송을 끝내지 않는다: %v\n%s", OREC, ledger(t))
	}
	if s, _, end := stBounce(qrow("l-o"), 0, readRows(DATA+"/reland.tsv"), nil, nil, "", stSee{}); end || s != "" {
		t.Fatalf("status: 지금 반송은 보냄(원래 실행이 고침): %q %v", s, end)
	}
}
