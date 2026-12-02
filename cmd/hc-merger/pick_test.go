//go:build !windows

package main

// 고르기 한 곳(ht-merger-pick-one): 한 바퀴의 무거운 검증 전부를 specPick 하나가 같은 잰 값·같은 busy로 배정한다(verifierpick.go 머리말).
// 결정표(docs/hc-lane/merger.md 「검증 기계 고르기」)의 칸마다 표 시험 하나, 그리고 2026-11-30 사고 장면(기계 이름은 지어낸 것 — v1·v2·box).
// 틀은 specFx·landFx(specrun_test.go·landon_test.go — 검증 기계 목록 v1·v2, 병합기 기계 box).

import (
	"os"
	"strings"
	"testing"

	"herdr-tools/internal/busy"
	"herdr-tools/internal/verified"
)

// 결정표 ① 잰 값 → 상태(pickState). 표의 줄마다 한 칸 — 문서 표와 같은 글(pickWord)인지도 본다
func TestPickStateTable(t *testing.T) {
	for _, c := range []struct {
		name string
		i    idleInfo
		ok   bool
		gate bool
		want int
	}{
		{"못 잼", idleInfo{}, false, false, idUnknown},
		{"검증 0 · 부하 상한 밑", idleInfo{load: 3.9, cpus: 8}, true, false, idIdle},
		{"검증 0 · 부하 상한 넘음(방금 내준 기계의 남은 1분 부하)", idleInfo{load: 10.19, cpus: 12}, true, false, idHot},
		{"검증 중 · 병합 검증 자리 받음 · 병합 검증 0", idleInfo{load: 7, cpus: 8, verifies: 1, gatesKnown: true}, true, true, idGate},
		{"검증 중 · 병합 검증 자리 받음 · 병합 검증 1", idleInfo{load: 1, cpus: 8, verifies: 1, gates: 1, gatesKnown: true}, true, true, idBusy},
		{"검증 중 · 병합 검증 자리 받음 · 옛 꼴(gates 모름)", idleInfo{load: 1, cpus: 8, verifies: 1}, true, true, idBusy},
		{"검증 중 · 자리 없음", idleInfo{load: 0.5, cpus: 8, verifies: 1, gatesKnown: true}, true, false, idBusy},
	} {
		if got, _ := pickState(c.i, c.ok, 50, c.gate); got != c.want {
			t.Errorf("%s: %s, 바람 %s", c.name, pickWord[got], pickWord[c.want])
		}
	}
	doc, err := os.ReadFile("../../docs/hc-lane/merger.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(doc), "## 검증 기계 고르기")
	for _, w := range pickWord {
		if !strings.Contains(table, "| "+w+" |") {
			t.Errorf("문서 결정표에 상태 「%s」 줄이 없다", w)
		}
	}
}

// J-3(ht-busy-sheet-users): 레인이 바로 돌리는 시험(go test)이 도는 기계는 「검증 0」이 아니다(가짜 ps) — 02:55 레인 검증 나무가 CPU 220%인
// 워커를 「검증 0」으로 골랐다. 고르기의 한 장·단계는 대기열 배치와 같은 busy.ProbeSheet·busy.Busy(같은 줄 → 같은 단계 — busy 꾸러미 시험)
func TestPickStateLaneTestNotFree(t *testing.T) {
	ps := "  100     1 /u/.local/bin/claude\n  101   100 /bin/zsh -c go test ./...\n  102   101 go test ./...\n  103   102 /tmp/go-build1/x.test"
	i, ok := parseIdle(busy.FromPS(ps, 999, 0.4, 10).String())
	if !ok || i.verifies != 1 || i.gates != 0 {
		t.Fatalf("레인 go test = 검증 1(병합 0): %+v %v", i, ok)
	}
	st, why := pickState(i, ok, 50, false)
	if st != idBusy || why != "검증 1(레인)" {
		t.Fatalf("검증 중(레인) — 고르지 않음: %s %q", pickWord[st], why)
	}
	if st, why := pickState(i, ok, 50, true); st != idGate || why != "검증 1(레인)" {
		t.Fatalf("병합 검증 자리를 받은 기계는 레인 검증만이면 병합 검증 자리: %s %q", pickWord[st], why)
	}
	if lv, _ := busy.Busy(busy.ProbeSheet(busy.Probe{Load: 0.4, Cpus: 10, Ver: 1, GatesKnown: true}, 1), busy.Th{Load: 3, Now: 1}); lv != busy.Verifying {
		t.Fatalf("대기열 배치 문턱(load_busy 300)으로도 같은 한 장은 검증 중: %v", lv)
	}
	if st, why := pickState(idleInfo{load: 42.7, cpus: 10, verifies: 2, gatesKnown: true}, true, 50, false); st != idBusy || why != "검증 2(레인) · 코어당 4.27" {
		t.Fatalf("부하 넘음 + 검증: %s %q", pickWord[st], why)
	}
}

// 결정표 ② 상태 → 차례(specPick): 검증 0 → 검증 0·부하 높음 → 병합 검증 자리(미리 줄은 안 씀). 같은 칸은 목록 차례(부하가 낮아도 뒤 기계가
// 앞서지 않는다), 검증 중·모름·병합기 기계·이 바퀴에 맡긴 기계·건너뛸 기계는 고르지 않는다
func TestPickOrderTable(t *testing.T) {
	m := &M{}
	m.mme = "box"
	vs := func(ns ...string) []verified.Verifier {
		var o []verified.Verifier
		for _, n := range ns {
			o = append(o, verified.Verifier{Machine: n})
		}
		return o
	}
	for _, c := range []struct {
		name  string
		idle  map[string]int
		per   map[string]float64
		busy  string
		skip  string
		gate  bool
		order []string // 검증 기계 목록 차례
		want  string
	}{
		{"검증 0 둘 — 목록 차례 앞(부하가 더 높아도)", map[string]int{"a": idIdle, "b": idIdle}, map[string]float64{"a": 0.4, "b": 0}, "", "", true, []string{"a", "b"}, "a"},
		{"검증 0이 뒤에 — 검증 중인 앞 기계보다 먼저", map[string]int{"a": idBusy, "b": idIdle}, nil, "", "", true, []string{"a", "b"}, "b"},
		{"상한 넘는 검증 0 + 상한 안 검증 0 — 상한 안 먼저", map[string]int{"a": idHot, "b": idIdle}, nil, "", "", true, []string{"a", "b"}, "b"},
		{"검증 0·부하 높음뿐 — 그대로 줌(바쁨 아님)", map[string]int{"a": idBusy, "b": idHot}, nil, "", "", false, []string{"a", "b"}, "b"},
		{"검증 0·부하 높음이 병합 검증 자리보다 먼저", map[string]int{"a": idGate, "b": idHot}, nil, "", "", true, []string{"a", "b"}, "b"},
		{"병합 검증 자리 둘 — 코어당 부하 낮은 차례", map[string]int{"a": idGate, "b": idGate}, map[string]float64{"a": 0.9, "b": 0.3}, "", "", true, []string{"a", "b"}, "b"},
		{"병합 검증 자리 — 미리 줄(gate 아님)은 안 씀", map[string]int{"a": idGate}, nil, "", "", false, []string{"a"}, ""},
		{"모두 검증 중·모름 — 없음", map[string]int{"a": idBusy, "b": idUnknown}, nil, "", "", true, []string{"a", "b"}, ""},
		{"이 바퀴에 맡긴 기계는 안 고름(맨 앞이 먼저)", map[string]int{"a": idIdle, "b": idHot}, nil, "a", "", true, []string{"a", "b"}, "b"},
		{"건너뛸 기계(죽음·손잡이 목록 밖·바쁨 낸 기계)는 안 고름", map[string]int{"a": idIdle, "b": idIdle}, nil, "", "a", true, []string{"a", "b"}, "b"},
		{"병합기 기계는 안 고름", map[string]int{"box": idIdle, "b": idHot}, nil, "", "", true, []string{"box", "b"}, "b"},
	} {
		sc := &specCtx{vers: vs(c.order...), idle: c.idle, perCore: c.per}
		if sc.perCore == nil {
			sc.perCore = map[string]float64{}
		}
		busy, skip := map[string]bool{c.busy: c.busy != ""}, map[string]bool{c.skip: c.skip != ""}
		if got := m.specPick(sc, busy, skip, "", c.gate).Machine; got != c.want {
			t.Errorf("%s: %q, 바람 %q", c.name, got, c.want)
		}
	}
}

// 장면 1(11-30 11:31·17:03): 둘째 제출의 추측과 맨 앞 착지가 같은 바퀴 → 서로 다른 기계, 맨 앞이 먼저(목록 첫 기계 v1은 착지에).
// 고치기 전: 짓기가 v1을 둘째 추측에 먼저 주고, 착지 고르기가 따로 재어 같은 v1(검증 0으로 보임)에 착지를 보냈다
func TestPickFrontLandBeforeBackSpec(t *testing.T) {
	s, runs := landFx(t)
	s.sub(1000000001, "a", false)
	s.sub(1000000002, "b", false)
	s.round(1)
	d := s.dispatched()
	if r := runs(); len(r) != 1 || r[0] != "v1" || len(d) != 1 || d[0][0] != "v2" || !s.onMain("a.txt") {
		t.Fatalf("맨 앞 착지 v1 · 둘째 추측 v2: 착지 실행 %v 추측 %v\n%s", r, d, jdump())
	}
	if l := landOnRows(t); len(l) != 1 || !strings.HasPrefix(l[0], "v1(검증 0 · 코어당 부하 0.00") {
		t.Fatalf("일지 착지 실행: %q", l)
	}
}

// 장면 2(11-30 17:02·18:02): 방금 미리 줄 추측을 끈 기계(검증 0, 1분 부하 높음) → 맨 앞 추측을 그대로 맡기고, 일꾼도 바쁨으로 끝내지 않는다.
// 고치기 전: 병합기는 그 기계를 바쁨으로 보아 직접 검증으로, 일꾼은 30초 만에 「바쁨」
func TestPickHotFreeMachineTakesFront(t *testing.T) {
	s := specFx(t)
	s.idle("v1", "load=10.19 cpus=12 verifies=0")
	s.idle("v2", verifyBusy)
	s.sub(1000000001, "a", false)
	s.round(1)
	d := s.dispatched()
	if len(d) != 1 || d[0][0] != "v1" || len(s.lines(s.landlog)) != 0 {
		t.Fatalf("부하 높은 검증 0 v1에 맨 앞: 추측 %v 착지 %v", d, s.lines(s.landlog))
	}
	t.Setenv("HC_LANE_SPEC_BUSY_WAIT", "0")
	idleProbe = func() (idleInfo, bool) { return idleInfo{load: 10.19, cpus: 12}, true }
	if rc := s.verifyOn(d[0]); rc != 0 {
		t.Fatalf("일꾼 종료 %d", rc)
	}
	if len(s.refs(verified.Prefix)) != 1 {
		t.Fatalf("일꾼이 부하로 바쁨을 냈다 — 통과 기록 %v", s.refs(verified.Prefix))
	}
	s.round(1)
	if got := strings.Join(s.lines(s.landlog), " "); got != "fast|a" {
		t.Fatalf("v1 기록으로 검증 없이 착지: %q", got)
	}
}

// 장면 3: 착지 — 검증 0 기계가 목록 뒤에 있고 앞 기계는 검증 중 → 검증 0 기계 · 검증 0 둘이면 목록 차례 앞(부하가 더 높아도) ·
// 상한 넘는 검증 0 + 상한 안 검증 0 → 상한 안
func TestPickLandOrder(t *testing.T) {
	for _, c := range []struct{ name, v1, v2, want string }{
		{"검증 0이 뒤", verifyBusy, idleOut, "v2(검증 0 · "},
		{"검증 0 둘 — 목록 앞", "load=3.00 cpus=8 verifies=0", "load=0.00 cpus=8 verifies=0", "v1(검증 0 · 코어당 부하 0.38"},
		{"상한 넘음 + 상한 안", "load=7.00 cpus=8 verifies=0", "load=3.00 cpus=8 verifies=0", "v2(검증 0 · 코어당 부하 0.38"},
		{"상한 넘음뿐", "load=7.00 cpus=8 verifies=0", verifyBusy, "v1(검증 0·부하 높음 · 코어당 부하 0.88"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, runs := landFx(t)
			s.idle("v1", c.v1)
			s.idle("v2", c.v2)
			s.sub(1000000001, "a", false)
			s.round(1)
			if l := landOnRows(t); len(l) != 1 || !strings.HasPrefix(l[0], c.want) || len(runs()) != 1 || !s.onMain("a.txt") {
				t.Fatalf("착지 실행 %q 바람 %q… 실행 %v", l, c.want, runs())
			}
		})
	}
}

// 장면 4: 모두 검증 중 → 병합기 기계(front_local 1 — 사용자 11-30 「4 = 제어 + 직접 검증」, 운영 사건 없음). front_local 0이면 지금 뜻 —
// 코어당 부하가 가장 낮은 검증 중 워커(고치기 전: front_local과 상관없이 가장 덜 바쁜 워커 — 11-30 18:02 레인 기계에서 1516초 잠금 기다림)
func TestPickAllVerifyingGoesMerger(t *testing.T) {
	for _, local := range []string{"1", "0"} {
		t.Run("front_local "+local, func(t *testing.T) {
			s, runs := landFx(t)
			t.Setenv("HC_LANE_FRONT_LOCAL", local)
			s.idle("v1", "load=12.00 cpus=8 verifies=1")
			s.idle("v2", "load=4.00 cpus=8 verifies=2")
			s.sub(1000000001, "a", false)
			s.round(1)
			l := landOnRows(t)
			if !s.onMain("a.txt") || len(l) != 1 {
				t.Fatalf("착지: 실행 %v 일지 %q", runs(), l)
			}
			if local == "1" {
				if len(runs()) != 0 || !strings.HasPrefix(l[0], "box(병합기 기계 · 모두 검증 중 — 검증 중 2(v1 검증 중 · v2 검증 중)") || strings.Contains(strings.Join(s.evs(), "\n"), "hc-merger-land-local:") {
					t.Fatalf("병합기 기계에서(사건 없음): 실행 %v 일지 %q 사건 %v", runs(), l, s.evs())
				}
				return
			}
			if r := runs(); len(r) != 1 || r[0] != "v2" || !strings.HasPrefix(l[0], "v2(모두 검증 중 — 검증 중 2 — 가장 덜 바쁨 · 코어당 부하 0.50") {
				t.Fatalf("front_local 0 — 가장 덜 바쁜 v2: 실행 %v 일지 %q", r, l)
			}
		})
	}
}

// 장면 5(11-30 — 낡은 목록이 검증 0인 기계를 막았다): 손잡이 merger_land_on 목록 → 그대로 따르되(목록 밖 v1이 검증 0이어도 v2) 까닭 칸에
// 알림 — 목록의 병합기 기계·검증 기계 목록에 없는 기계
func TestPickLandOnListNarrows(t *testing.T) {
	s, runs := landFx(t)
	t.Setenv("HC_LANE_MERGER_LAND_ON", "v2,box,ghost")
	s.sub(1000000001, "a", false)
	s.round(1)
	l := landOnRows(t)
	if r := runs(); len(r) != 1 || r[0] != "v2" || len(l) != 1 ||
		!strings.Contains(l[0], " · 손잡이 목록 merger_land_on 후보 줄어듦 — box 병합기 기계 · ghost 검증 기계 목록에 없음") {
		t.Fatalf("목록 v2 · 알림: 실행 %v 일지 %q", r, l)
	}
	t.Setenv("HC_LANE_MERGER_LAND_ON", "v2")
	s.sub(1000000002, "b", false)
	s.round(1)
	if l := landOnRows(t); len(l) != 2 || !strings.HasSuffix(l[1], " · 손잡이 목록 merger_land_on)") {
		t.Fatalf("줄지 않은 목록도 덮어씀을 까닭 칸에: %q", l)
	}
}
