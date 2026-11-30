package main

// 제어 기계 판정 결정표(ctlRule, 2026-11-30 지휘 결정 — 세 번째 고침이라 표로)의 모든 칸. 반송 실패 셋(hc-fill --help가 75, 한 대 틀이
// hc machine ls를 못 읽어 75)은 ①「사용법은 판정보다 먼저」·②「local = 이 기계 이름이면 목록을 못 읽어도 여기서」 칸이다.
// 넘김 표식 칸(ht-ctl-handoff — 지휘 결정: 막는 문턱은 이 표 한 곳)은 TestCtlRuleMarked

import "testing"

var ctlRuleNames = map[int]string{ctlHere: "여기서", ctlFwd: "넘김", ctlRefuse: "거절", ctlUnknown: "75", ctlHanded: "넘김 표식 75", ctlCrossed: "엇갈림 75"}

func TestCtlRuleTable(t *testing.T) {
	names := ctlRuleNames
	// 사용법은 나머지 입력이 무엇이든 여기서(넘김 표식이 있어도)
	for _, read := range []bool{false, true} {
		for _, listed := range []bool{false, true} {
			for _, sl := range []bool{false, true} {
				for _, mk := range []bool{false, true} {
					if g := ctlRule(ctlUsage, read, listed, sl, mk, true); g != ctlHere {
						t.Errorf("사용법 read=%v listed=%v selfLocal=%v marked=%v: %s, 여기서여야", read, listed, sl, mk, names[g])
					}
				}
			}
		}
	}
	for _, c := range []struct {
		kind                    int
		read, listed, selfLocal bool
		want                    int
	}{
		{ctlCmd, true, true, false, ctlFwd},
		{ctlCmd, true, true, true, ctlFwd}, // 실제로는 없는 칸(Self는 목록 이름을 버린다) — 목록이 이긴다
		{ctlCmd, true, false, false, ctlHere},
		{ctlCmd, true, false, true, ctlHere},
		{ctlCmd, false, false, true, ctlHere},
		{ctlCmd, false, true, true, ctlHere}, // !read면 listed는 뜻이 없다
		{ctlCmd, false, false, false, ctlUnknown},
		{ctlCmd, false, true, false, ctlUnknown},
		{ctlResident, true, true, false, ctlRefuse},
		{ctlResident, true, true, true, ctlRefuse},
		{ctlResident, true, false, false, ctlHere},
		{ctlResident, true, false, true, ctlHere},
		{ctlResident, false, false, true, ctlHere},
		{ctlResident, false, true, true, ctlHere},
		{ctlResident, false, false, false, ctlUnknown},
		{ctlResident, false, true, false, ctlUnknown},
		{ctlControl, true, true, false, ctlHere}, // control은 늘 친 기계에서(재감사 M14 — 판정은 control.go가)
		{ctlControl, true, false, false, ctlHere},
		{ctlControl, false, false, true, ctlHere},
		{ctlControl, false, false, false, ctlHere},
	} {
		if g := ctlRule(c.kind, c.read, c.listed, c.selfLocal, false, false); g != c.want {
			t.Errorf("kind=%d read=%v listed=%v selfLocal=%v: %s, %s여야", c.kind, c.read, c.listed, c.selfLocal, names[g], names[c.want])
		}
	}
}

// 넘겨받은 명령(표식 HC_FILL_FWD, 재감사 H2): 이 기계도 클라이언트로 판정되면(설정 local 엇갈림) 다시 넘기거나 0으로 거절하지 않고 75.
// 제어 기계로 판정되면 표식은 상관없다(여기서·넘김 표식 75·모름 75 그대로)
func TestCtlRuleForwarded(t *testing.T) {
	for _, kind := range []int{ctlCmd, ctlResident} {
		for _, sl := range []bool{false, true} {
			for _, mk := range []bool{false, true} {
				if g := ctlRule(kind, true, true, sl, mk, true); g != ctlCrossed {
					t.Errorf("넘겨받음·클라이언트 kind=%d: %s, 엇갈림 75여야", kind, ctlRuleNames[g])
				}
				if g, w := ctlRule(kind, true, false, sl, mk, true), ctlRule(kind, true, false, sl, mk, false); g != w {
					t.Errorf("넘겨받음·제어 기계 kind=%d marked=%v: %s, 표식 없을 때와 같아야(%s)", kind, mk, ctlRuleNames[g], ctlRuleNames[w])
				}
				if g, w := ctlRule(kind, false, false, sl, mk, true), ctlRule(kind, false, false, sl, mk, false); g != w {
					t.Errorf("넘겨받음·목록 모름 kind=%d: %s, %s여야", kind, ctlRuleNames[g], ctlRuleNames[w])
				}
			}
		}
	}
}

// 넘김 표식 있음 × 제어 기계 판정(예·아니오·모름) × 명령 종류
func TestCtlRuleMarked(t *testing.T) {
	type in struct{ read, listed, selfLocal bool }
	verdicts := []struct {
		name string
		ins  []in
		want map[int]int // 명령 종류 → 결과
	}{
		// 예: 아직 이 기계가 제어 기계로 판정됨(설정 local을 안 바꿈) — 대기열 명령은 모두(읽기만 하는 status도) 막고 control만 돈다
		{"예(목록에 local 없음)", []in{{true, false, false}, {true, false, true}},
			map[int]int{ctlUsage: ctlHere, ctlResident: ctlHanded, ctlCmd: ctlHanded, ctlControl: ctlHere}},
		{"모름·이 기계 이름 = local", []in{{false, false, true}, {false, true, true}},
			map[int]int{ctlUsage: ctlHere, ctlResident: ctlHanded, ctlCmd: ctlHanded, ctlControl: ctlHere}},
		// 아니오: 설정을 바꿔 클라이언트가 됨 — 표식과 상관없이 넘기거나 거절
		{"아니오(목록에 local 있음)", []in{{true, true, false}, {true, true, true}},
			map[int]int{ctlUsage: ctlHere, ctlResident: ctlRefuse, ctlCmd: ctlFwd, ctlControl: ctlHere}},
		// 모름·이 기계 이름이 다르거나 모름 — 표식 전에 75(돌지도 넘기지도 않음)
		{"모름·이 기계 이름 다름", []in{{false, false, false}, {false, true, false}},
			map[int]int{ctlUsage: ctlHere, ctlResident: ctlUnknown, ctlCmd: ctlUnknown, ctlControl: ctlHere}},
	}
	for _, v := range verdicts {
		for _, c := range v.ins {
			for kind, want := range v.want {
				if g := ctlRule(kind, c.read, c.listed, c.selfLocal, true, false); g != want {
					t.Errorf("표식 있음·%s %+v kind=%d: %s, %s여야", v.name, c, kind, ctlRuleNames[g], ctlRuleNames[want])
				}
			}
		}
	}
}

func TestCtlKind(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		args []string
		want int
	}{
		{"", nil, ctlUsage},
		{"--help", nil, ctlUsage},
		{"-h", nil, ctlUsage},
		{"nope", nil, ctlUsage},
		{"--version", nil, ctlUsage},
		{"--skill", nil, ctlUsage},
		{"add", []string{"--help"}, ctlUsage},
		{"status", []string{"-h"}, ctlUsage},
		{"control", []string{"--help"}, ctlUsage},
		{"tell", []string{"x1", "-h"}, ctlCmd}, // 글 인자의 -h는 사용법이 아니다(재감사 L25)
		{"add", []string{"--name", "x", "--help"}, ctlCmd},
		{"watch", nil, ctlResident},
		{"run", nil, ctlResident},
		{"web", nil, ctlResident},
		{"_in", []string{"add"}, ctlResident},
		{"_watch-child", nil, ctlResident}, // 등록표 밖 속 명령
		{"_in", []string{"--help"}, ctlResident},
		{"status", nil, ctlCmd},
		{"add", []string{"--name", "x"}, ctlCmd},
		{"rm", []string{"nope"}, ctlCmd},
		{"control", []string{"status"}, ctlControl},
		{"control", []string{"handoff", "m"}, ctlControl},
	} {
		if g := ctlKind(c.cmd, c.args); g != c.want {
			t.Errorf("ctlKind(%q, %q) = %d, %d여야", c.cmd, c.args, g, c.want)
		}
	}
}
