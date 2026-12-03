package opsstate

// ht-wait-age-escalate(2026-11-30): 오래 선 것 — 까닭마다 나이(Wait.WhyS)와 단계 열쇠(「<종류>@<단계>:<이름>」). 고치기 전 코드로는
// AgeTh·WhyS·Stage가 없어 컴파일부터 실패한다. 문턱이 모두 0이면 지금과 같은 출력(⑧)

import (
	"reflect"
	"testing"
)

// 지시문 기본값과 같은 문턱
var ageTh = func() Thresholds {
	t := ath
	t.Age = AgeTh{Overlap1: 45, Overlap2: 150, Early: 240, Seat: 60, Merge1: 60, Merge2: 120, Blocked2: 90, Blocked3: 240, Done: 10}
	return t
}()

func keysOf(it []Item) []string {
	var o []string
	for _, x := range it {
		o = append(o, x.Key)
	}
	return o
}

func byKey(it []Item, k string) (Item, bool) {
	for _, x := range it {
		if x.Key == k {
			return x, true
		}
	}
	return Item{}, false
}

func ovWait(whyMin int) Wait {
	return Wait{Lane: "ov", Project: "p", AgeS: ip(8 * 3600), WhyS: ip(whyMin * 60), Front: "lane-front", Keys: []string{"cmd/x/y.go"}}
}

// ① 겹침만 대기 44분 → 항목 없음, 46분 → 1단계(주인, 올림 아님), 2시간 31분 → 2단계(올림 — 대표·상황판 맨 위)
func TestAgeOverlapStages(t *testing.T) {
	if it := kinds(Advise(aBase(), Facts{Waits: []Wait{ovWait(44)}}, ageTh), "free-wait"); len(it) != 0 {
		t.Fatalf("44분에 항목: %+v", it)
	}
	it := Advise(aBase(), Facts{Waits: []Wait{ovWait(46)}}, ageTh)
	x, ok := byKey(it, "free-wait@1:ov")
	if !ok || x.Stage != 1 || x.Up || x.Lane() != "ov" || x.Project != "p" {
		t.Fatalf("46분 1단계: %v %+v", keysOf(it), x)
	}
	it = Advise(aBase(), Facts{Waits: []Wait{ovWait(151)}}, ageTh)
	x, ok = byKey(it, "free-wait@2:ov")
	if !ok || !x.Up || x.Lane() != "ov" {
		t.Fatalf("2시간 31분 2단계: %v %+v", keysOf(it), x)
	}
	// 빈 자리가 없어도 단계에 든 줄은 낸다(오래 선 것 자체)
	s := aBase()
	s.Machines[0].Free = ip(0)
	if _, ok := byKey(Advise(s, Facts{Waits: []Wait{ovWait(151)}}, ageTh), "free-wait@2:ov"); !ok {
		t.Error("빈 자리 없는 2단계가 빠짐")
	}
	// 나이 기록 없음 → 단계를 매기지 않는다(다음 바퀴가 적는다)
	w := ovWait(0)
	w.WhyS = nil
	if it := kinds(Advise(aBase(), Facts{Waits: []Wait{w}}, ageTh), "free-wait"); len(it) != 0 {
		t.Errorf("나이 모름에 항목: %+v", it)
	}
}

// ② 선행 대기 8시간 → 항목 없음. 먼저 띄움이 겹침에 막힘 4시간 넘음 → 「준비도 못 하고 있다」 한 번(올림)
func TestAgeAfterAndEarly(t *testing.T) {
	pred := Wait{Lane: "pr", Project: "p", AgeS: ip(8 * 3600), WhyS: ip(8 * 3600), After: []string{"x"}, PredHold: true}
	if it := Advise(aBase(), Facts{Waits: []Wait{pred}}, ageTh); len(it) != 0 {
		t.Fatalf("선행 대기에 항목: %+v", it)
	}
	early := Wait{Lane: "ea", Project: "p", AgeS: ip(5 * 3600), WhyS: ip(239 * 60), After: []string{"x"}, Early: true, Front: "lane-front"}
	if it := Advise(aBase(), Facts{Waits: []Wait{early}}, ageTh); len(it) != 0 {
		t.Fatalf("먼저 띄움 3시간 59분에 항목: %+v", it)
	}
	early.WhyS = ip(241 * 60)
	it := Advise(aBase(), Facts{Waits: []Wait{early}}, ageTh)
	x, ok := byKey(it, "early-wait@2:ea")
	if !ok || !x.Up || x.Lane() != "ea" || len(x.Next) != 1 {
		t.Fatalf("먼저 띄움 4시간: %v %+v", keysOf(it), x)
	}
}

// ③ 자리 없음 61분 → 올린 단계 하나(60분 안은 없음)
func TestAgeSeat(t *testing.T) {
	w := Wait{Lane: "se", Project: "p", AgeS: ip(2 * 3600), WhyS: ip(59 * 60)}
	if it := Advise(aBase(), Facts{Waits: []Wait{w}}, ageTh); len(it) != 0 {
		t.Fatalf("59분에 항목: %+v", it)
	}
	w.WhyS = ip(61 * 60)
	if x, ok := byKey(Advise(aBase(), Facts{Waits: []Wait{w}}, ageTh), "seat-wait@2:se"); !ok || !x.Up {
		t.Fatalf("자리 없음 61분: %+v", x)
	}
}

// ④ 병합 줄 제출 61분 → 그 레인 항목 1단계(주인), 2시간 → 2단계 올림. 병합 줄 항목은 모두 그 프로젝트를 싣는다
func TestAgeMerge(t *testing.T) {
	s := aBase()
	s.Merge = []MergeLine{{Project: "p", Length: ip(2), Merger: "alive", OldestAgeS: ip(61 * 60), OldestLane: "sub"}}
	it := Advise(s, Facts{}, ageTh)
	x, ok := byKey(it, "merge-wait@1:sub")
	if !ok || x.Lane() != "sub" || x.Up || x.Project != "p" {
		t.Fatalf("제출 61분: %v %+v", keysOf(it), x)
	}
	s.Merge[0].OldestAgeS = ip(121 * 60)
	if x, ok := byKey(Advise(s, Facts{}, ageTh), "merge-wait@2:sub"); !ok || !x.Up {
		t.Fatalf("제출 2시간: %+v", x)
	}
	s.Merge[0].Merger = "gone"
	if x, ok := byKey(Advise(s, Facts{}, ageTh), "merger:p"); !ok || x.Project != "p" {
		t.Errorf("병합기 항목의 프로젝트: %+v", x)
	}
}

// ⑤ 막힘을 받고 1시간 31분 그대로 → 2단계로 다시(주인), 4시간 → 3단계 올림. 그 전은 지금 열쇠 그대로
func TestAgeBlocked(t *testing.T) {
	at := func(min int) []Item {
		s := aBase()
		s.Lanes = append(s.Lanes, Lane{Name: "bl", Project: "p", Machine: "a", Stage: "막힘(…)", StageAgeS: ip(min * 60), Open: true})
		return Advise(s, Facts{}, ageTh)
	}
	if _, ok := byKey(at(89), "lane-escalated:bl"); !ok {
		t.Fatalf("89분: %v", keysOf(at(89)))
	}
	if x, ok := byKey(at(91), "lane-escalated@2:bl"); !ok || x.Up {
		t.Fatalf("91분: %v", keysOf(at(91)))
	}
	if x, ok := byKey(at(241), "lane-escalated@3:bl"); !ok || !x.Up || x.Project != "p" {
		t.Fatalf("241분: %v %+v", keysOf(at(241)), x)
	}
}

// ⑥ done·보고 없음: 아직 안 깨움 → 1단계(대기열 몫), 깨운 뒤 5분 → 없음, 깨운 뒤 11분 → 2단계(주인). 단계 앞의 깨움은 안 친다
func TestAgeDone(t *testing.T) {
	at := func(nudged map[string]int) []Item {
		s := aBase()
		s.Lanes = append(s.Lanes, Lane{Name: "dn", Machine: "a", Stage: "턴 끝(done) — 보고 없음", StageAgeS: ip(30 * 60), Open: true})
		return Advise(s, Facts{Addr: map[string]string{"dn": "a/t1"}, Nudged: nudged}, ageTh)
	}
	x, ok := byKey(at(nil), "lane-done@1:dn")
	if !ok || !x.QueueAct() {
		t.Fatalf("안 깨움: %v", keysOf(at(nil)))
	}
	if x, ok := byKey(at(map[string]int{"dn": 40 * 60}), "lane-done@1:dn"); !ok || !x.QueueAct() {
		t.Fatalf("단계 앞의 깨움: %v", keysOf(at(map[string]int{"dn": 40 * 60})))
	}
	if it := kinds(at(map[string]int{"dn": 5 * 60}), "lane-done"); len(it) != 0 {
		t.Fatalf("깨운 뒤 5분에 항목: %+v", it)
	}
	if x, ok := byKey(at(map[string]int{"dn": 11 * 60}), "lane-done@2:dn"); !ok || x.QueueAct() || x.Up {
		t.Fatalf("깨운 뒤 11분: %v", keysOf(at(map[string]int{"dn": 11 * 60})))
	}
}

// ⑦ 상황판: 올린 단계는 위험 등급이고 맨 위(위험한 다른 항목보다도 앞), 대기열이 깨우는 1단계는 auto
func TestAgeAttentionTop(t *testing.T) {
	s := aBase()
	s.Lanes = append(s.Lanes, Lane{Name: "er", Machine: "a", Stage: "작업 중(error)", StageAgeS: ip(60), Open: true},
		Lane{Name: "dn", Machine: "a", Stage: "턴 끝(done) — 보고 없음", StageAgeS: ip(60), Open: true})
	it := Advise(s, Facts{Waits: []Wait{ovWait(151)}}, ageTh)
	a := Attention(s, it, AttnTh{}, HandleFacts{})
	if len(a) < 3 || a[0].Key != "free-wait@2:ov" || a[0].Level != LvCrit || !a[0].Up {
		t.Fatalf("맨 위: %+v", a)
	}
	for _, x := range a {
		if x.Key == "lane-done@1:dn" && x.Handling.State != HAuto {
			t.Errorf("대기열 깨움 처리 상태: %+v", x.Handling)
		}
	}
}

// ⑧ 되돌리기: 문턱이 모두 0이면 나이가 있어도 지금과 같은 출력(나이 없음과 같다)
func TestAgeOffSame(t *testing.T) {
	s := aBase()
	s.Lanes = append(s.Lanes, Lane{Name: "bl", Machine: "a", Stage: "막힘(…)", StageAgeS: ip(300 * 60), Open: true},
		Lane{Name: "dn", Machine: "a", Stage: "턴 끝(done) — 보고 없음", StageAgeS: ip(60), Open: true})
	s.Merge = []MergeLine{{Project: "p", Length: ip(2), Merger: "alive", OldestAgeS: ip(300 * 60), OldestLane: "sub"}}
	ws := []Wait{ovWait(300), {Lane: "se", AgeS: ip(3 * 3600), WhyS: ip(3 * 3600)},
		{Lane: "ea", AgeS: ip(9 * 3600), WhyS: ip(9 * 3600), After: []string{"x"}, Early: true, Front: "lane-front"}}
	bare := append([]Wait(nil), ws...)
	for i := range bare {
		bare[i].WhyS = nil
	}
	got := Advise(s, Facts{Waits: ws, Nudged: map[string]int{"dn": 30}}, ath)
	want := Advise(s, Facts{Waits: bare}, ath)
	for i := range got {
		got[i].Project = ""
	}
	for i := range want {
		want[i].Project = ""
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("문턱 0인데 출력이 다름:\n got %v\nwant %v", keysOf(got), keysOf(want))
	}
	for _, x := range got {
		if x.Stage != 0 || x.Up {
			t.Errorf("문턱 0에 단계: %+v", x)
		}
	}
}

// ht-age-alert-route(2026-12-01): 나이 세는 종류 — 「줄」은 「겹침」과 한 종류, 바퀴가 일부러 세운 줄은 「반송」·「주차」(자리 대기 아님),
// 다른 까닭이 있으면 그 까닭이 먼저(선행 있는 주차는 「선행」)
func TestAgeKindRoute(t *testing.T) {
	for _, c := range []struct {
		w    Wait
		want string
	}{
		{Wait{Front: "a", Behind: true}, "겹침"},
		{Wait{Front: "a"}, "겹침"},
		{Wait{Hold: "반송"}, "반송"},
		{Wait{Hold: "주차"}, "주차"},
		{Wait{Hold: "주차", After: []string{"x"}, PredHold: true}, "선행"},
		{Wait{Hold: "반송", Front: "a"}, "겹침"},
		{Wait{}, "자리"},
	} {
		if got := c.w.AgeKind(); got != c.want {
			t.Errorf("%+v: %s (원함 %s)", c.w, got, c.want)
		}
	}
	// 반송·주차는 자리 대기 항목을 안 낸다(문턱을 넘어도)
	s := ageSec(61 * 60)
	for _, h := range []string{"반송", "주차"} {
		if it, ok := waitAgeItem(Wait{Lane: "l", Hold: h, WhyS: s}, ageTh.Age); ok {
			t.Errorf("%s 줄이 항목: %+v", h, it)
		}
	}
	if _, ok := waitAgeItem(Wait{Lane: "l", WhyS: s}, ageTh.Age); !ok {
		t.Error("대조: 자리 대기 61분이 항목이 아님")
	}
}

func ageSec(n int) *int { return &n }
