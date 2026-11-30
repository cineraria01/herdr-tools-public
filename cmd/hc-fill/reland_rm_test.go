package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/journal"
)

// ht-fill-smalls-1128 ① → ht-bounce-one-owner C: 대기열에 줄이 없는 레인(지휘가 hc-fill rm으로 뺌·대기열 밖에서 띄움)의 반송은 hc-fill이 맡기지도
// 다시 띄우지도 않는다 — 장부 「줄 없음」 한 줄, 주인은 지휘(병합기 반송 글). 11-27 rm --force 직후 같은 레인의 반송을 본 자동 다시 맞춤이 -reland를
// 넣어 일부러 닫은 레인이 되살아났다. 줄이 있는 레인은 같은 이름 다시 띄움.

func rmFix(t *testing.T) (string, func(dir string, a ...string)) {
	t.Helper()
	w, git := bnRepo(t)
	t.Setenv(journal.Env, DATA+"/journal.jsonl")
	for _, n := range []string{"100-l-rm", "110-l-rm2", "120-l-up", "130-l-direct", "140-l-race", "150-l-late"} {
		rlPush(t, w, git, n)
	}
	return w, git
}

func rmRow(t *testing.T, lane string) {
	t.Helper()
	os.WriteFile(DATA+"/"+lane+".md", []byte("# "+lane+"\n"), 0o644)
	if err := appendLine(Q, pad16(lane, "app", DATA+"/"+lane+".md", "-", "-", "up", "here", "here/t5", "-", "2026-11-22T00:00", "-", "t9", "normal", "-", "auto").Line()); err != nil {
		t.Fatal(err)
	}
}

func rmLane(t *testing.T, lane string) {
	t.Helper()
	dupCapture(t, func() { rmCmd([]string{lane, "--force", "--why", "지휘가 닫음"}) })
}

const rmConflict = "착지 실패(종료 3, 충돌 a.go)"

func TestRelandSkipsRemovedLane(t *testing.T) {
	rmFix(t)
	// rm 뒤에 온 반송 · rm 앞에 온 반송(바퀴가 rm 뒤에 돎) — 둘 다 안 띄우고 한 줄
	rmRow(t, "l-rm")
	rmRow(t, "l-rm2")
	rmRow(t, "l-up")
	rmLane(t, "l-rm")
	rmLane(t, "l-rm2")
	after := time.Now().UTC().Add(time.Minute).Format("2006-01-02T15:04:05Z") // rm보다 뒤 · 아래 l-rm2는 rm보다 앞
	EV = []string{rlEv(after, "l-rm", "100-l-rm", rmConflict, "t9"),
		rlEv("2026-11-22T00:00:30Z", "l-rm2", "110-l-rm2", rmConflict, "t9")}
	// 둘째 바퀴 전에 같은 반송을 또 본다(사건 줄이 겹침)
	EV = append(EV, EV[0])
	out := dupCapture(t, relandTick)
	if len(qRows()) != 1 {
		t.Fatalf("지운 레인은 되살리지 않는다: %v", qRows())
	}
	noReland(t)
	for _, l := range []string{"l-rm", "l-rm2"} {
		if strings.Count(out, "반송 다시 맞춤 안 함 "+l+": 대기열에 그 레인 줄이 없다") != 1 {
			t.Fatalf("한 줄만: %q", out)
		}
	}
	rl, _ := readFile(DATA + "/reland.tsv")
	if !strings.Contains(rl, "100-l-rm\tl-rm\tl-rm\t줄 없음\t-") || !strings.Contains(rl, "110-l-rm2\tl-rm2\tl-rm2\t줄 없음\t-") {
		t.Fatalf("장부: %s", rl)
	}
	if rep, _ := readFile(DATA + "/reports"); rep != "" {
		t.Fatalf("지휘에 알림 없음: %q", rep)
	}
	// 두 번째 실행 — 같은 반송은 다시 보지 않는다
	if out := dupCapture(t, relandTick); strings.Contains(out, "l-rm") || len(qRows()) != 1 {
		t.Fatalf("두 번째 바퀴: %q %v", out, qRows())
	}
	// 줄이 있는 레인은 같은 이름 다시 띄움 · 대기열 밖 레인(줄도 rm 기록도 없음)은 줄 없음(-reland 없음)
	EV = append(EV, rlEv("2026-11-22T00:02:00Z", "l-up", "120-l-up", rmConflict, "t9"),
		rlEv("2026-11-22T00:03:00Z", "l-direct", "130-l-direct", rmConflict, "t9"))
	relandTick()
	if r := qrow("l-up"); r.F(qState) != "wait" || rowMode(r) != mBounced || len(qRows()) != 1 {
		t.Fatalf("줄 있는 레인은 같은 이름 다시 띄움, 대기열 밖 레인은 안 띄움: %v", qRows())
	}
	noReland(t)
	if rl, _ := readFile(DATA + "/reland.tsv"); !strings.Contains(rl, "130-l-direct\tl-direct\tl-direct\t줄 없음\t-") {
		t.Fatalf("대기열 밖 레인 장부: %s", rl)
	}
	// 순서 반대: 다시 띄움으로 돌린 뒤 원래 줄을 빼면 그 줄도 같이 빠진다 — 더 넣지 않는다
	rmLane(t, "l-up")
	relandTick()
	if len(qRows()) != 0 {
		t.Fatalf("순서 반대: %v", qRows())
	}
}

// rm이 바퀴의 첫 확인 뒤·줄 바꾸기 전에 끼어듦 — 줄 바꾸기는 줄 ID로(잠금 안) 하니 줄을 되살리지 않고, 다음 바퀴가 줄 없음으로 적는다
func TestRelandRemovedInsideLock(t *testing.T) {
	rmFix(t)
	rmRow(t, "l-race")
	done := false
	old := testQsetCmd
	testQsetCmd = func(n, s string) string {
		if n == "l-race" && s == "wait" && !done {
			done = true
			rmCmd([]string{"l-race", "--force"})
		}
		return ""
	}
	t.Cleanup(func() { testQsetCmd = old })
	EV = []string{rlEv("2026-11-22T00:01:00Z", "l-race", "140-l-race", rmConflict, "t9")}
	out := dupCapture(t, relandTick)
	if !done || len(qRows()) != 0 || !strings.Contains(out, "반송 다시 띄움 보류 l-race: 대기열 줄을 못 바꿈") {
		t.Fatalf("잠금 안에서 줄 ID로: %v %q", qRows(), out)
	}
	if rl, _ := readFile(DATA + "/reland.tsv"); strings.Contains(rl, "140-l-race") {
		t.Fatalf("못 바꿨는데 장부: %s", rl)
	}
	MQP, MQS, MQBAD = "", nil, ""
	out = dupCapture(t, relandTick)
	rl, _ := readFile(DATA + "/reland.tsv")
	if len(qRows()) != 0 || !strings.Contains(rl, "140-l-race\tl-race\tl-race\t줄 없음\t-") {
		t.Fatalf("다음 바퀴 줄 없음: %v %q %s", qRows(), out, rl)
	}
}

// 대기열 밖 레인의 원래 실행이 살아 있어도(일지를 못 읽어도) hc-fill은 맡기지 않는다 — 주인은 지휘(병합기 반송 글), 줄 없음 한 줄
func TestRelandOutOfQueueLive(t *testing.T) {
	rmFix(t)
	os.MkdirAll(DATA+"/jdir", 0o755)
	t.Setenv(journal.Env, DATA+"/jdir") // 폴더 — 읽기 실패(이제 보지 않는다)
	TERMS = []Term{{"here", "here/t3", "claude", "l-late", "idle", "-"}}
	EV = []string{rlEv("2026-11-22T00:01:00Z", "l-late", "150-l-late", rmConflict, "t9")}
	out := dupCapture(t, relandTick)
	rl, _ := readFile(DATA + "/reland.tsv")
	if len(qRows()) != 0 || !strings.Contains(rl, "150-l-late\tl-late\tl-late\t줄 없음\t-") {
		t.Fatalf("줄 없음: %v %q %s", qRows(), out, rl)
	}
	if s, _ := readFile(DATA + "/sends"); strings.Contains(s, "send|") {
		t.Fatalf("대기열 밖 레인에 맡김: %q", s)
	}
}
