package main

// 오늘 착지(ht-landed-count, 2026-11-30 사용자 「아까 30개 였는데 다시 29개야」): 바퀴가 읽은 사건의 착지를 장부(landed.tsv)에 덧붙이고
// state는 장부를 읽는다 — 착지 뒤 정리됨 사건에 덮여 빠지지 않고, 병합기가 다른 기계(이 기계에 병합기 일지 없음)여도 센다

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

func ldFx(t *testing.T) {
	t.Helper()
	oh, oc, oconn, oev, obad, omgm, ol := HOME, confLines, CONN, EV, EVBAD, MGM, LOCAL
	t.Cleanup(func() { HOME, confLines, CONN, EV, EVBAD, MGM, LOCAL = oh, oc, oconn, oev, obad, omgm, ol })
	DATA, HOME = t.TempDir(), t.TempDir() // HOME 아래 병합기 일지 없음 = 병합기가 다른 기계
	Q, LOCAL, dry, confLines, CONN, EVBAD, MGM = DATA+"/queue.tsv", "m", false, []string{"local m"}, nil, false, ""
	if err := os.WriteFile(Q, []byte(strings.Join([]string{"lane-a", "app", "b", "-", "-", "done", "-", "-", "-", "-", "-", "m/t1", "normal", "-", "-", "-", "r1"}, "\t")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func evAt(at time.Time, mach, lane, st, msg string) string {
	return strings.Join([]string{at.UTC().Format("2006-01-02T15:04:05Z"), mach, mach + "/t9", lane, st, "abcdef12", msg, "0", "-", "-", "-", "-"}, "\t")
}

// ldNoon: 장면의 「지금」 — 오늘 정오. time.Now()에서 몇 분 앞 사건을 쓰면 자정 직후(00:00~00:30)에 사건이 어제로 넘어가
// 「오늘 착지」에서 빠진다(2026-12-08 00:05 검증 실패). 장부는 나이(LedgerKeep 48시간)로만 걸러 반나절 앞뒤 사건도 남는다
func ldNoon() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 12, 0, 0, 0, time.Local)
}

func ldNames(ls []opsstate.Landed) string {
	var s []string
	for _, x := range ls {
		s = append(s, x.Lane+"/"+x.Project)
	}
	return strings.Join(s, ",")
}

// 병합기 기계 착지 → 정리됨: 다음 바퀴 사건에 착지가 없어도(마지막 사건이 정리됨) 장부에 남고 state가 센다
func TestLandedTickKeepsAfterClean(t *testing.T) {
	ldFx(t)
	now := ldNoon()
	land := evAt(now.Add(-2*time.Minute), "mg", "lane-a", "착지", "병합기 착지 — 제출 1234abcd")
	clean := evAt(now.Add(-time.Minute), "w", "lane-a", "정리됨", "hc-sweep R2")
	EV = []string{land, clean}
	landedTick()
	EV = []string{clean} // 사건 창에서 착지가 빠진 바퀴
	landedTick()
	got, src := stateLandedToday(qRows(), now)
	if ldNames(got) != "lane-a/app" || src.Name != "landed" || src.Why != "" || src.AgeS == nil {
		t.Fatalf("오늘 착지 %q, 재료 %+v", ldNames(got), src)
	}
	b, _ := os.ReadFile(DATA + "/landed.tsv")
	if strings.Count(string(b), "\nlane-a\tapp\t") != 1 {
		t.Fatalf("장부:\n%s", b)
	}
}

// 장부가 없으면(옛 판 바퀴) 모름과 까닭, 수는 0 — 재료는 장부 하나다(ht-landed-one-source: last.tsv 몫을 더하면 그 줄이 바뀔 때 빠진다)
func TestLandedNoLedger(t *testing.T) {
	ldFx(t)
	got, src := stateLandedToday(qRows(), time.Now())
	if len(got) != 0 || !strings.Contains(src.Why, "장부") {
		t.Fatalf("오늘 착지 %q, 재료 %+v", ldNames(got), src)
	}
}

// 불변식(ht-landed-one-source, 2026-11-30 「119 까지 올라갔다가 왜 다시 118 로」): 같은 날 안에서 사건이 어떤 차례로 오든 바퀴를
// 거듭해도 landed_today의 이름 집합은 줄지 않는다 — 착지 뒤 정리됨·사건 창에서 착지가 빠짐·같은 레인 다시 착지·기계별 사건이 섞인
// 차례·사건을 못 읽은 바퀴·사건 없는 바퀴. 병합기의 「이미 … 에 있음」 착지 사건은 처음부터 안 센다(셌다 빠지는 레인이 없다)
func TestLandedTodayNeverShrinks(t *testing.T) {
	ldFx(t)
	now := ldNoon()
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	a1 := evAt(ago(30), "mg", "lane-a", "착지", "병합기 착지 — 제출 1234abcd")
	ac := evAt(ago(29), "w", "lane-a", "정리됨", "hc-sweep R2")
	b1 := evAt(ago(20), "w", "lane-b", "착지", "레인 직접 착지")
	cx := evAt(ago(19), "mg", "lane-c", "착지", "제출이 이미 main 에 있음 — 제출 9999aaaa")
	cc := evAt(ago(18), "w", "lane-c", "정리됨", "hc-lane clean")
	a2 := evAt(ago(10), "mg", "lane-a", "착지", "병합기 착지 — 제출 5678abcd")
	ticks := []struct {
		ev  []string
		bad bool
	}{
		{ev: []string{a1}},
		{ev: []string{ac, a1}},          // 기계별로 모은 차례 — 시각 차례가 아님
		{ev: []string{ac}},              // 착지가 사건 창에서 빠짐
		{ev: []string{cx, b1, ac}},      // 「이미 … 에 있음」 착지
		{ev: []string{cc, cx}},          // 그 레인이 정리됨
		{ev: nil, bad: true},            // 사건을 못 읽은 바퀴
		{ev: []string{a2, ac, a1}},      // 같은 레인 다시 착지
		{ev: nil},                       // 사건 없는 바퀴
		{ev: []string{"모름 mg", b1, cc}}, // 병합기 기계를 못 읽음
	}
	seen := map[string]bool{}
	for i, tk := range ticks {
		EV, EVBAD = tk.ev, tk.bad
		landedTick()
		got, _ := stateLandedToday(qRows(), now)
		cur := map[string]bool{}
		for _, x := range got {
			cur[x.Lane] = true
		}
		for n := range seen {
			if !cur[n] {
				t.Fatalf("바퀴 %d: %s 가 빠짐 (지금 %q)", i, n, ldNames(got))
			}
		}
		if cur["lane-c"] {
			t.Fatalf("바퀴 %d: 「이미 … 에 있음」을 착지로 셈: %q", i, ldNames(got))
		}
		seen = cur
	}
	if len(seen) != 2 || !seen["lane-a"] || !seen["lane-b"] {
		t.Fatalf("끝: %v", seen)
	}
}

// 병합기 기계의 사건을 이번 바퀴에 못 읽으면 장부 머리에 까닭 → state 재료 landed에 모름
func TestLandedTickMergerUnread(t *testing.T) {
	ldFx(t)
	confLines = []string{"local m", "merger app mg"}
	EV, MGM = []string{"모름 mg"}, " mg"
	CONN = []string{"mg"}
	landedTick()
	_, src := stateLandedToday(qRows(), time.Now())
	if !strings.Contains(src.Why, "mg") {
		t.Fatalf("재료: %+v", src)
	}
	EV = nil // 다시 맞춤을 꺼 병합기 사건을 안 읽는 구성
	confLines = []string{"local m", "merger app mg", "reland_max 0"}
	landedTick()
	if _, src := stateLandedToday(qRows(), time.Now()); !strings.Contains(src.Why, "안 읽") {
		t.Fatalf("재료(안 읽음): %+v", src)
	}
}

// 재료 landed 모름은 다른 손댈 것을 붙잡지 않는다(일지처럼 판정 재료가 아님) — 모르는 재료(hc)는 그대로 전부 붙잡는다
func TestLandedUnknownNotHeld(t *testing.T) {
	s := opsstate.State{Sources: []opsstate.Source{{Name: "landed", Why: "착지 장부 없음"}}}
	its := opsstate.Advise(s, opsstate.Facts{}, opsstate.Thresholds{})
	if held := adviseHeld(its); held("deploy:w") || held("merger:app") {
		t.Fatalf("landed 모름이 붙잡음: %+v", its)
	}
	if oaHidden([]string{"source:landed"}, "deploy:w") || oaHidden([]string{"source:landed"}, "machine:x") || !oaHidden([]string{"source:hc"}, "machine:x") {
		t.Fatal("운영 에이전트 가림: landed는 안 가리고 hc는 가려야")
	}
	s.Sources = append(s.Sources, opsstate.Source{Name: "hc", Why: "x"})
	if !adviseHeld(opsstate.Advise(s, opsstate.Facts{}, opsstate.Thresholds{}))("deploy:w") {
		t.Fatal("hc 모름은 붙잡아야")
	}
}

// 화면: 재료 landed에 까닭이 있으면 「오늘 착지」를 모름으로(작은 수만 보이지 않게) — 까닭은 결론 줄 title과 오늘 착지 목록 머리(3판)
func TestWebLandedUnknown(t *testing.T) {
	for _, want := range []string{`x.name === "landed"`, "<b title=\"${esc(landedWhy)}\">모름</b> (${D.length}개 이상)", "착지 수 모름 — ${esc(landedWhy)}"} {
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 %q 없음", want)
		}
	}
}

// 바퀴 dry-run은 장부를 쓰지 않는다
func TestLandedTickDry(t *testing.T) {
	ldFx(t)
	dry = true
	t.Cleanup(func() { dry = false })
	EV = []string{evAt(time.Now(), "mg", "lane-a", "착지", "x")}
	landedTick()
	if exists(DATA + "/landed.tsv") {
		t.Fatal("dry-run이 장부를 썼다")
	}
}
