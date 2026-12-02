//go:build !windows

package main

// ht-skew-in-turn(2026-11-29): 부하 치우침의 「옮길 수 있는 줄」이 선행이 아직 도는 중이라 대기열이 세워 둔 줄을 셌다 — 같은 항목이 하루 다섯 번
// 지휘에게 갔다. 띄울 차례는 띄우기 바퀴(waitRow)의 선행 판정 하나로 정한다: 그 판정이 띄울 차례로 본 선행 있는 줄만 <DATA>/turn.tsv에 적고,
// advise(손댈 것 skew)·바퀴 끝 치우침 사건(hc-fill-skew)은 adviseWait → opsstate.Wait.PredHold로 그것만 본다

import (
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// turnLanes: turn.tsv의 레인 이름(정렬)
func turnLanes(t *testing.T) string {
	t.Helper()
	var o []string
	for _, r := range readRows(DATA + "/turn.tsv") {
		o = append(o, r.F(tnLane))
	}
	sort.Strings(o)
	return strings.Join(o, ",")
}

// 띄우는 쪽: 선행 있는 대기 줄마다 afterOK가 0(다 들어감)인 줄만 turn.tsv에 — 하나 착지·하나 작업 중(일어난 일 w-1), 선행이 대기 줄(w-chain),
// 대기열에 없는 선행 이름(w-ext)은 안 적힌다. 선행이 --then 이어 붙인 단계 이름이면 그 단계가 들어갔을 때만(w-thin 차례 · w-thout 아님).
// 자리 0이라 아무것도 띄우지 않는다
func TestSkewTurnLaunchRecord(t *testing.T) {
	s := acSetup(t, 6, 0)
	s.git(s.fr, "commit", "-q", "--allow-empty", "-m", "stp-in: 이어서 단계")
	s.git(s.fr, "push", "-q", "origin", "HEAD:main")
	tb := t.TempDir() + "/then.md"
	if err := os.WriteFile(tb, []byte("# 앞 일\n## 이어서: stp-in\n## 이어서: stp-out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(Q)
	wr := func(n, a string) string {
		return pad16(n, "app", "/b.md", a, "-", "wait", "-", "-", "-", "t", "-", "-", "normal", "-", "-", "-").Line() + "\n"
	}
	extra := pad16("p-t", "app", tb, "-", "-", "up", "here", "here/p-t", "-", "t", "-", "-", "normal", "-", "-", "-").Line() + "\n" +
		wr("w-chain", "w-0") + wr("w-ext", "nope") + wr("w-thin", "stp-in") + wr("w-thout", "stp-out")
	if err := os.WriteFile(Q, append(b, extra...), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, out := acTick(t)
	got := turnLanes(t)
	if got != "w-0,w-3,w-thin" {
		t.Fatalf("띄울 차례 줄: %q, 바람 w-0,w-3,w-thin\n%s", got, out)
	}
	for _, w := range []string{"선행 w-1 ← p-1: 들어감 (", "선행 w-1 ← p-2: 아직 (origin/main)", "선행 w-chain ← w-0: 아직", "선행 w-ext ← nope: 아직",
		"선행 w-thout ← stp-out: 아직"} {
		if !strings.Contains(out, w) {
			t.Errorf("판정 줄 없음: %s\n%s", w, out)
		}
	}
	// 같은 값: 띄우는 쪽 판정(afterOK)을 줄마다 다시 물어도 turn.tsv와 같다
	in := map[string]bool{}
	for _, n := range strings.Split(got, ",") {
		in[n] = true
	}
	FETCHED, FETCHBAD = "", ""
	for _, r := range qRows() {
		if r.F(qState) != "wait" || dash(r.F(qAfter)) == "-" {
			continue
		}
		if ok := afterOK(r.F(qName), r.F(qProj), r.F(qAfter)) == 0; ok != in[r.F(qName)] {
			t.Errorf("%s: afterOK 들어감 %v · turn.tsv %v", r.F(qName), ok, in[r.F(qName)])
		}
	}
}

// 먼저 띄움 켬(설정 early 없음 = 남은 자리 전부, 기본): 선행이 아직이어도 earlyRows가 띄울 줄(새 줄 · 선행이 대기 줄 아님)은 띄울 차례다 —
// 일어난 일 꼴 w-1도. 주차 줄(w-park — 먼저 띄움 후보 아님)·선행이 대기 줄(w-chain)은 아니다(감사 atp9io7 중간 1)
func TestSkewTurnEarly(t *testing.T) {
	acSetup(t, 6, 0)
	confLines = lines(strings.Replace(strings.Join(confLines, "\n"), "\nearly 0", "", 1))
	b, _ := os.ReadFile(Q)
	extra := pad16("w-park", "app", "/b.md", "p-2", "-", "wait", "-", "-", "-", "t", "-", "-", "normal", "parked", "-", "-").Line() + "\n" +
		pad16("w-chain", "app", "/b.md", "w-0", "-", "wait", "-", "-", "-", "t", "-", "-", "normal", "-", "-", "-").Line() + "\n"
	if err := os.WriteFile(Q, append(b, extra...), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, out := acTick(t)
	if got := turnLanes(t); got != "w-0,w-1,w-2,w-3,w-4,w-5" {
		t.Fatalf("먼저 띄움 켬 띄울 차례: %q, 바람 w-0…w-5\n%s", got, out)
	}
	// 먼저 띄움 줄만 3칸 「먼저」 — 선행이 다 들어간 줄(w-0·w-3)은 보통 차례(ht-advise-one-why)
	var early []string
	for _, r := range readRows(DATA + "/turn.tsv") {
		if _, e := inTurn(r.F(tnLane), r.F(tnRID)); e {
			early = append(early, r.F(tnLane))
		}
	}
	if sort.Strings(early); strings.Join(early, ",") != "w-1,w-2,w-4,w-5" {
		t.Fatalf("먼저 띄울 차례: %q, 바람 w-1,w-2,w-4,w-5\n%s", early, out)
	}
	confLines = append(confLines, "early 0") // 끄면 선행 다 들어간 줄만
	if _, _, out = acTick(t); turnLanes(t) != "w-0,w-3" {
		t.Fatalf("먼저 띄움 끔: %q\n%s", turnLanes(t), out)
	}
}

// ⑦ 선행 판정 모름(fetch 실패) → 아무 줄도 띄울 차례로 안 적고(올리지도 굳히지도 않음), 고쳐진 다음 바퀴에 본다
func TestSkewTurnUnknownNextTick(t *testing.T) {
	s := acSetup(t, 6, 0)
	s.git(s.fr, "remote", "set-url", "origin", t.TempDir()+"/gone.git")
	_, _, out := acTick(t)
	if got := turnLanes(t); got != "" || !strings.Contains(out, "판정 못 함(git fetch 실패") {
		t.Fatalf("모름 바퀴에 띄울 차례: %q\n%s", got, out)
	}
	s.git(s.fr, "remote", "set-url", "origin", s.or)
	if _, _, out = acTick(t); turnLanes(t) != "w-0,w-3" {
		t.Fatalf("다음 바퀴: %q\n%s", turnLanes(t), out)
	}
}

// stSkewState: 바쁜 a(자리 1)·한가한 b — 손댈 것 skew를 볼 상태 한 장
func stSkewState() opsstate.State {
	hot, cool, one := 3.3, 0.1, 1
	return opsstate.State{Machines: []opsstate.Machine{
		{Name: "a", Reach: "ok", LoadPerCore: &hot, Free: &one, Sheet: &opsstate.Sheet{Level: opsstate.LvHot, Why: "코어당 3.30"}},
		{Name: "b", Reach: "ok", LoadPerCore: &cool, Free: &one, Sheet: &opsstate.Sheet{Level: opsstate.LvIdle}},
	}}
}

// stSkew: 같은 대기 줄로 손댈 것 skew의 줄 목록(근거 괄호)과 바퀴 끝 skewMovable 목록
func stSkew(t *testing.T) (item, ev string) {
	t.Helper()
	now := time.Now()
	var ws []opsstate.Wait
	for _, r := range ROWS {
		ws = append(ws, adviseWait(r, now))
	}
	it := opsstate.Advise(stSkewState(), opsstate.Facts{Waits: ws}, opsstate.Thresholds{})
	for _, x := range it {
		if x.Kind == "skew" {
			t.Logf("hc-fill advise: [%s] %s — %s", x.Kind, x.What, x.Evidence)
			e := x.Evidence
			item = e[strings.LastIndex(e, "(")+1 : len(e)-1]
		}
	}
	return item, strings.Join(skewMovable(now, 2), ",")
}

// 일어난 일 되밟기: 선행 둘(하나 착지·하나 작업 중)이라 띄우기 바퀴가 세운 줄(turn.tsv에 없음), 후보는 바쁜 a뿐 → skew 항목 0 · 사건 0.
// 선행이 다 들어가 바퀴가 띄울 차례로 본 줄(turn.tsv에 있음)·선행 없는 줄 → 항목·사건 1(지금 그대로). 항목과 사건은 같은 줄 목록(⑧)
func TestSkewTurnIncident(t *testing.T) {
	evs := skewEvFix(t)
	ROWS = []Row{{"w1", "p", "/b", "x,y", "a", "wait"}, {"w0", "p", "/b", "-", "b", "wait"}}
	t0 := time.Now()
	loadEnd(t0)
	loadEnd(t0.Add(11 * time.Minute))
	loadEnd(t0.Add(12 * time.Minute)) // 두 번째 실행 — 같은 바퀴를 또 돌아도 사건 0
	item, ev := stSkew(t)
	n := strings.Count(evs(), "hc-fill-skew")
	t.Logf("선행 기다림 줄: skew 항목 줄 %q · hc-fill-skew 사건 %d", item, n)
	if item != "" || ev != "" || n != 0 {
		t.Fatalf("세운 줄을 옮길 줄로 셈: 항목 %q · 바퀴 %q · 사건 %d\n%s", item, ev, n, evs())
	}
	// 외부 가정: 칸이 모자란 줄·다른 줄 ID는 그 줄만 모름(안 셈)
	if err := os.WriteFile(DATA+"/turn.tsv", []byte("w1\tr-other\nbroken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if item, ev = stSkew(t); item != "" || ev != "" {
		t.Fatalf("다른 줄 ID 기록으로 셈: %q · %q", item, ev)
	}
	// 선행이 다 들어가 바퀴가 띄울 차례로 봄 · 선행 없는 줄(w2) → 지금처럼 옮길 줄
	if err := os.WriteFile(DATA+"/turn.tsv", []byte("w1\t\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ROWS = append(ROWS, Row{"w2", "p", "/b", "-", "a", "wait"})
	item, ev = stSkew(t)
	loadEnd(t0.Add(13 * time.Minute))
	n = strings.Count(evs(), "hc-fill-skew")
	t.Logf("선행 다 들어감·선행 없음: skew 항목 줄 %q · hc-fill-skew 사건 %d", item, n)
	if item != "w1,w2" || ev != item || n != 1 || !strings.Contains(evs(), "바쁜 기계로만 갈 대기 줄 2(w1,w2)") {
		t.Fatalf("띄울 차례 줄: 항목 %q · 바퀴 %q · 사건 %d\n%s", item, ev, n, evs())
	}
	// 옛 기록(바퀴가 멈춤)은 안 본다 — 모름
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(DATA+"/turn.tsv", old, old); err != nil {
		t.Fatal(err)
	}
	if item, _ = stSkew(t); item != "w2" {
		t.Fatalf("옛 기록: %q, 바람 w2", item)
	}
}

// 이미 쌓인 상태에 처음 돌 때: 알린 열쇠 skew가 남았는데 새 판에서 항목이 사라짐 → 사건 0, 사라진 때만 적힘(풀림 소식 없음)
func TestSkewTurnFirstRunAfterUpgrade(t *testing.T) {
	advFx(t)
	now := time.Now()
	akLs(t, false)
	akWrite(t, "advise.tsv", itoa(now.Add(-time.Hour).Unix())+"\nskew\n")
	adviseTick(now)
	for _, l := range reports(t) {
		if strings.Contains(l, "치우침") {
			t.Fatalf("사라진 skew로 사건: %q", l)
		}
	}
	if k := akKeys(t); !has(k, "skew\t"+itoa(now.Unix())) {
		t.Fatalf("열쇠: %q", k)
	}
}
