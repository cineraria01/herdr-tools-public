package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"herdr-tools/internal/events"
)

func TestNk(t *testing.T) {
	cases := map[string]string{
		"멈춤\tbox/t1\tl\t쉼 turn 3":               "멈춤\tt1\tl\t쉼 turn 3",
		"T\tbox\tbox/t9\tl\t완료\tabc\tm":         "T\t*\tt9\tl\t완료\tabc\tm",
		"T\tbox\tt9\tl\t완료\tabc\tm\t2\t-\t-\t-": "T\t*\tt9\tl\t완료\tabc\tm\t2\t-\t-\t-",
		"#since\t2026": "#since\t2026",
		"짧은\t줄":        "짧은\t줄",
		"":             "",
	}
	for in, want := range cases {
		if got := nk(in); got != want {
			t.Errorf("nk(%q) = %q, want %q", in, got, want)
		}
	}
	// 이미 바꾼 열쇠에 다시 써도 그대로
	k := nk("T\tbox\tbox/t9\tl\t완료\tabc\tm")
	if nk(k) != k {
		t.Errorf("nk 두 번이 다르다: %q", nk(k))
	}
}

func TestEvKey(t *testing.T) {
	f := strings.Split("T\tbox\tt1\tl\t멈춤\t-\tdone turn 4", tab)
	if got := evKey(events.Cols(strings.Join(f, tab))); got != "멈춤\tt1\tl\t쉼 turn 4" {
		t.Errorf("evKey 멈춤 = %q", got)
	}
	f = strings.Split("T\tbox\tt1\tl\t완료\tabc\tm", tab)
	if got := evKey(events.Cols(strings.Join(f, tab))); got != strings.Join(f, tab) {
		t.Errorf("evKey 보통 = %q", got)
	}
}

func TestLastRep(t *testing.T) {
	r := newLastRep()
	r.rep("착지", "abcdef12", "3", "")
	r.rep("완료", "ABCDEF1234567", "3", "") // 착지 뒤 같은 턴의 같은 sha 완료 — 착지 그대로, turn만
	if r.lst["x"] != "착지" || r.ltn["x"] != "3" {
		t.Fatalf("같은 턴 완료가 착지를 덮었다: %v %v", r.lst, r.ltn)
	}
	r.rep("완료", "abcdef12", "5", "") // 턴이 올랐으면 새 일
	if r.lst["x"] != "완료" {
		t.Fatalf("다음 턴 완료를 못 봤다: %v", r.lst)
	}
	if samesha("-", "-") || samesha("abc", "") || !samesha("ABCdef1", "abcdef1234") {
		t.Fatal("samesha")
	}
}

// ht-clean-unstick(2026-11-25): 넘긴(제출·주차)·착지 뒤 막힘(clean 멈춤 등)에 이은 중간(clean이 적는 「막힘 풀림」)은 막힘 앞 상태로 —
// 넘긴 레인이 풀린 뒤 쉬어도 「멈춤 idle」이 가지 않게. 넘김 없는 막힘 뒤 중간은 그대로 중간(다시 일하는 중)
func TestLastRepUnblock(t *testing.T) {
	r := newLastRep()
	r.rep("제출", "abcdef12", "3", "")
	r.rep("막힘", "-", "4", "")
	r.rep("중간", "-", "5", "")
	if r.lst["x"] != "제출" || r.ltn["x"] != "5" {
		t.Fatalf("제출 → 막힘 → 중간이 제출로 돌아오지 않았다: %v %v", r.lst, r.ltn)
	}
	r = newLastRep()
	r.rep("완료", "abcdef12", "3", "")
	r.rep("막힘", "-", "4", "")
	r.rep("중간", "-", "5", "")
	if r.lst["x"] != "중간" {
		t.Fatalf("완료 → 막힘 → 중간은 중간이어야: %v", r.lst)
	}
	// 감사 atp1pxd 낮음 1: clean을 두 번 돌려 막힘이 두 번 이어져도 풀림은 넘김(제출)으로
	r = newLastRep()
	r.rep("제출", "abcdef12", "3", "")
	r.rep("막힘", "-", "4", "")
	r.rep("막힘", "-", "5", "")
	r.rep("중간", "-", "6", "")
	if r.lst["x"] != "제출" {
		t.Fatalf("제출 → 막힘 → 막힘 → 중간이 제출로 돌아오지 않았다: %v", r.lst)
	}
}

func TestTurnAfter(t *testing.T) {
	if a, u := turnAfter("3", "4"); a || u {
		t.Error("4 <= 3+1")
	}
	if a, u := turnAfter("3", "5"); !a || u {
		t.Error("5 > 3+1")
	}
	if _, u := turnAfter("3", "-"); !u {
		t.Error("- 는 모름")
	}
}

func TestSinceArg(t *testing.T) {
	if got := sinceArg("2026-11-16T02:00:00Z"); got != "2026-11-16T02:00:00Z" {
		t.Errorf("시각 그대로: %q", got)
	}
	if got := sinceArg(""); got != "" {
		t.Errorf("빈 값: %q", got)
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`).MatchString(sinceArg("90m")) {
		t.Errorf("90m: %q", sinceArg("90m"))
	}
	if sinceArg("2") >= sinceArg("1") {
		t.Error("숫자만은 시간 — 2시간 전이 1시간 전보다 앞")
	}
}

func TestWdialog(t *testing.T) {
	e := &ev{wdlg: regexp.MustCompile(`Chat about this|Type something|Do you want to proceed\?`)}
	ask := "글\n────────\n☐ 머리\n질문\n❯ 1. 예\nType something.\n────────\n4. Chat about this"
	if !e.wdialog(ask) {
		t.Error("질문 창을 못 봤다")
	}
	box := "Type something 인용\n────────\n❯ 입력\n────────\n  ? for shortcuts"
	if e.wdialog(box) {
		t.Error("평소 입력 칸을 창으로 봤다")
	}
	// 가로줄(입력 칸)을 그리지 않는 CLI(codex·agy·grok·cursor)는 화면 전체에서 창 글자를 본다
	if !e.wdialog("• 실행할게요\n\nDo you want to proceed?\n› 1. Yes") {
		t.Error("가로줄 없는 CLI의 승인 창을 못 봤다")
	}
	if e.wdialog("› 다음 할 일\n  model · 100% context left") {
		t.Error("가로줄 없는 평소 화면을 창으로 봤다")
	}
	// 기본 lane.watch_dialog: Claude Code 밖 CLI의 실제 승인 창 글자(각 CLI 실행 파일에 든 글자)
	d := &ev{wdlg: regexp.MustCompile(watchDialogDef)}
	for _, s := range []string{
		"  Would you like to run the following command?\n\n  $ go test ./...\n\n› 1. Yes, proceed (y)\n  3. No, and tell Codex what to do differently (esc)", // codex
		"┌──────────┐\n│ Run this command? │\n│ → Run (once) (y) │\n└──────────┘",                                                                            // cursor
		"╭──────╮\n│ Do you want to proceed? │\n│ ● 1. Yes, accept this change │\n╰──────╯",                                                                  // agy
		"  Edit main.go\n\n  ❯ Yes, allow once\n    Always allow: go test\n    No",                                                                           // grok
	} {
		if !d.wdialog(s) {
			t.Errorf("기본 글자가 승인 창을 못 봤다: %q", s)
		}
	}
	perm := "╌╌╌╌╌╌\n설명\nDo you want to proceed?\n❯ 1. Yes"
	if !e.wdialog(perm) {
		t.Error("권한 창을 못 봤다")
	}
}

func TestReadCoordAndJSON(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "coord.t1")
	if err := os.WriteFile(p, []byte("t1\t4242\t이름\t0\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	c, ok := readCoord(p)
	if !ok || c[0] != "t1" || c[1] != "4242" || c[2] != "이름" || c[3] != "0" {
		t.Fatalf("readCoord = %v %v", c, ok)
	}
	if err := os.WriteFile(p, []byte("t1\t4242"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, ok := readCoord(p); ok {
		t.Error("줄바꿈 없는 줄은 read 실패")
	}
	g := `{"address":"t1","foreground":{"name":"node","pid":1},"created_ms":1700000000123,"name":"lane","pid":77,"state":"live","turn":3}`
	m := jparse(g)
	if n, _ := jget(m, "name"); n != "lane" || topNum(m, "turn", "") != "3" || topNum(m, "pid", "foreground") != "77" {
		t.Errorf("최상위 값: %v", m)
	}
	if c, ok := liveCreatedMs(g); !ok || c != "1700000000123" {
		t.Errorf("created_ms: %q %v", c, ok)
	}
	if _, ok := liveCreatedMs(`{"state":"finished","created_ms":1}`); ok {
		t.Error("끝난 터미널의 실행")
	}
	if topNum(jparse(`{"foreground":{"pid":9},"pid":null}`), "pid", "foreground") != "9" {
		t.Error("맨 위 pid가 null이면 foreground.pid")
	}
	recs := jlist(`{"terminals":[{"address":"t1","state":"live","turn":2},{"name":"x"}]}`, "terminals", "address", "parent", "turn")
	if len(recs) != 1 || recs[0][1] != "-" || recs[0][2] != "2" {
		t.Errorf("jrec = %v", recs)
	}
}

func TestStripCtlAndCkey(t *testing.T) {
	if stripCtl("a\x1b[1mb\x03c\x7f") != "a[1mbc" {
		t.Error("stripCtl")
	}
	if ckey("mini-m4/t7.x") != "mini-m4_t7_x" {
		t.Error("ckey")
	}
}
