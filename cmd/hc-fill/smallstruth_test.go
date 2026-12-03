package main

// ht-smalls-truth: 상태 글이 실제와 다른 작은 것들(조사 보고서 busy-truth-1203 S-2 · S-7 · S-11 · J-14)

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// S-8: 웹이 따로 어림하던 넷 — 배포 보류(상태 한 장 deploy_hold)·까닭 나이 모름·모름 레인은 「작업」 아님·자리 점 모름
func TestWebSmallsTruth(t *testing.T) {
	dhFx(t)
	now := time.Now()
	head := onlandDir() + "/deploy.head" // 착지 직후 — 보류
	if err := os.WriteFile(head, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := stateCollect(now); s.DeployHold == "" || len(s.Deploy) != 1 || s.Deploy[0].Behind == nil || *s.Deploy[0].Behind != 5 {
		t.Errorf("착지 직후 밀림에 보류 까닭 없음: %q %+v", s.DeployHold, s.Deploy)
	}
	if err := os.Chtimes(head, now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if s := stateCollect(now); s.DeployHold != "" {
		t.Errorf("보류가 끝났는데 까닭: %q", s.DeployHold)
	}
	for _, want := range []string{
		`const hold = S.deploy_hold || ""`, `(behind.length && !hold ? " warn" : "")`, // 보류 중 밀림은 노랑 아님
		`const s = w.why_s, t = has(s) ? dur(s) + "째" : "모름"`,           // 넣은 뒤 나이로 갈음하지 않는다
		`unknown:"unknown" }[l.kind] || "work")`, `run.length - runUnk`, // 모름 레인은 「작업」·「진행」에 안 듦
		`if (!has(x.live)) return`, // 쓴 자리 모름을 0으로 그리지 않는다
	} {
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 %q 없음", want)
		}
	}
	for _, bad := range []string{"has(w.why_s) ? w.why_s : w.age_s", "used = has(x.live) ? x.live : 0"} {
		if strings.Contains(webPage, bad) {
			t.Errorf("화면에 옛 어림 %q", bad)
		}
	}
}

// S-11: run --dry-run 미리 보기는 부하를 안 잰다 — 기다리는 줄이 있으면 그 사실을 한 줄 보인다(실제 바퀴는 안 보임)
func TestDryRunLoadNotice(t *testing.T) {
	defer func(o bool, p string, r []Row) { dry, P, ROWS = o, p, r }(dry, P, ROWS)
	ROWS = []Row{pad16("A", "app", "a.md", "-", "-", "wait", "-", "-", "-", "t", "-", "-", "normal", "-", "-", "-")}
	dry, P = true, "[dry-run] "
	if out := captured(t, loadTick); !strings.Contains(out, "[dry-run] 부하 안 잼 — 실제 바퀴와 다른 기계를 고를 수 있음") {
		t.Errorf("미리 보기 글에 부하 안 잼 없음: %q", out)
	}
	ROWS = nil // 기다리는 줄 없음 — 고를 것이 없으니 글도 없다
	if out := captured(t, loadTick); out != "" {
		t.Errorf("기다리는 줄 없는데 글: %q", out)
	}
}

// J-14: 깨움 기록은 지금 run(주소·실행 열쇠)의 것만 — 같은 이름으로 다시 뜬 실행·다른 주소의 깨움을 제 것으로 읽지 않는다
func TestNudgeAgesThisRun(t *testing.T) {
	setData(t)
	now := time.Now()
	at := func(s int) string { return strconv.FormatInt(now.Unix()-int64(s), 10) }
	nu := []Row{
		{"L", "w/t5", at(600), "t5@100"}, // 앞 실행(같은 주소 ID가 다시 쓰임)
		{"L", "w/t5", at(60), "t5@200"},  // 지금 실행
		{"L", "w/t9", at(30)},            // 다른 주소(옛 실행, 옛 꼴 줄)
		{"M", "w/t7", at(90)},            // 옛 꼴 줄 — 실행 열쇠 없음, 주소가 같으면 센다
	}
	if err := os.WriteFile(DATA+"/nudge.tsv", []byte(rowsText(nu)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(DATA+"/try.tsv", []byte("L\tr1\tw\t-\t-\tw/t5\tt5@200\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := nudgeAges(now, map[string]string{"L": "w/t5", "M": "w/t7"})
	if got["L"] != 60 || got["M"] != 90 || len(got) != 2 {
		t.Errorf("깨운 뒤 초: %v (바람 L 60 · M 90)", got)
	}
	if got := nudgeAges(now, map[string]string{"M": "w/t8"}); len(got) != 0 { // 지금 run 주소가 다르면 없음
		t.Errorf("다른 run의 깨움: %v", got)
	}
}

// J-14(감사 atpg4my 낮음 2): nudge가 깨움 기록 넷째 칸에 보낸 실행 열쇠 <ID>@<created_ms>를 적는다 — 읽는 쪽(nudgeAges)이 맞출 값
func TestNudgeWritesRunKey(t *testing.T) {
	k, _ := nudgeKit(t)
	if _, se, rc := k.run(t, "nudge", "lane-a", "--why", "시험"); rc != 0 {
		t.Fatalf("nudge: %d %q", rc, se)
	}
	rs := readRows(k.data + "/nudge.tsv")
	if len(rs) != 1 || rs[0].F(nuLane) != "lane-a" || rs[0].F(nuAddr) != "t1" || rs[0].F(nuRun) != "t1@1700000000000" || !auRunKeyRe.MatchString(rs[0].F(nuRun)) {
		t.Errorf("깨움 기록: %q", rs)
	}
}

// S-2: 쌓아 띄움 덧말이 선행이 착지한 뒤에도 「제출됨」이었다 — 선행 줄 끝이 착지면 「착지」와 착지 커밋
func TestStackNoteLandedPred(t *testing.T) {
	setData(t)
	p := "9b71e814" + strings.Repeat("0", 32) // 40자 커밋 꼴(비밀 꼴 검사에 안 걸리게 실행 중에)
	a := pad16("A", "app", "a.md", "-", "-", "up", "here", "here/A", "-", "t", "-", "-", "normal", "-", "-", "-")
	b := pad16("B", "app", "b.md", "A", "-", "up", "here", "here/B", "-", "t", "-", "-", "normal", "stacked", "-", "-")
	w := func(a Row) {
		if err := os.WriteFile(Q, []byte(rowsText([]Row{a, b})), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w(a)
	stackPut("B", Row{"B", "-", "A", p, "merge-queue", "up", utcnow()})
	if n := stackNote("B"); n != "쌓아 띄움(선행 A 9b71e814 제출됨)" {
		t.Errorf("착지 전: %q", n)
	}
	w(rowEndSet(a, rowEndV{endLanded, time.Now().Unix(), "cba31b87"}))
	if n := stackNote("B"); n != "쌓아 띄움(선행 A cba31b87 착지)" {
		t.Errorf("착지 뒤: %q", n)
	}
	w(rowEndSet(a, rowEndV{endLanded, time.Now().Unix(), "-"})) // 착지 커밋 모름 — 쌓은 커밋으로
	if n := stackNote("B"); n != "쌓아 띄움(선행 A 9b71e814 착지)" {
		t.Errorf("착지(커밋 모름): %q", n)
	}
}
