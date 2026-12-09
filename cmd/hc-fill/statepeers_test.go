package main

// 그룹 안쪽 칸(statepeers.go — ht-group-lead-hardening B-3): 레인 터미널을 주인으로 둔 살아 있는 동료와 하위 작업 요약을 이미 읽은
// 재료(hc ls 라벨·쉼 까닭·last.tsv)로만 채운다 — hc 호출 수는 동료가 있어도 그대로

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/opsstate"
)

func TestLaneSubSummary(t *testing.T) {
	mid := Row{"lane-a", "중간", "-", "10:00", "트랙 A 끝", "-", "fresh", "r1"}
	cases := []struct {
		bg   string
		x    Row
		want string
	}{
		{"", nil, ""},
		{"sleep 600", nil, ""}, // 하위 작업이 아닌 배경 까닭은 요약에 안 넣는다
		{"배경 하위 에이전트 2개 안 끝남", nil, "배경 하위 에이전트 2개 안 끝남"},
		{"agy 하위 에이전트 1개 도는 중", mid, "agy 하위 에이전트 1개 도는 중 · 중간: 트랙 A 끝"},
		{"", mid, "중간: 트랙 A 끝"},
		{"배경 작업 3개 도는 중", Row{"lane-a", "완료", "abc", "10:00", "끝", "-", "fresh", "r1"}, "배경 작업 3개 도는 중"},
		{"", Row{"lane-a", "중간", "-", "10:00", "-", "-", "fresh", "r1"}, ""},
	}
	for i, c := range cases {
		if got := laneSubSummary(c.bg, c.x); got != c.want {
			t.Errorf("%d: %q, 바란 것 %q", i, got, c.want)
		}
	}
}

func TestPeerOwnedBy(t *testing.T) {
	old := LOCAL
	t.Cleanup(func() { LOCAL = old })
	LOCAL = "m"
	cases := []struct {
		peer, owner, lane string
		want              bool
	}{
		{"w/t9", "t5", "w/t5", true},   // 워커 기계 동료 — 주인 칸은 그 기계의 $HC_TERMINAL_ID
		{"t9", "t5", "t5", true},       // 이 기계
		{"t9", "t5", "m/t5", true},     // 이 기계 접두는 뗀다
		{"x/t9", "t5", "w/t5", false},  // 다른 기계의 같은 끝 칸
		{"w/t9", "w/t5", "w/t5", true}, // 주인 칸에 이미 접두
		{"w/t9", "t6", "w/t5", false},
		{"w/t9", "", "w/t5", false},
		// 감사 atprtzs-bvpvw2 L8: w에서 x로 띄운(--on) 동료 — 주인 라벨 「w/t5」(띄운 기계 접두)라 x의 같은 t5 레인 것으로 보이지 않는다
		{"x/t9", "w/t5", "w/t5", true},
		{"x/t9", "w/t5", "x/t5", false},
		{"t9", "w/t5", "t5", false},     // 이 기계에 띄운 원격 레인의 동료 ≠ 이 기계 t5 레인
		{"x/t9", "m/t5", "t5", true},    // 이 기계(LOCAL m) 레인이 x로 띄운 동료
		{"x/t9", "?/t5", "x/t5", false}, // 띄운 기계 이름 모름: 어느 레인과도 안 맞춤
		{"x/t9", "?/t5", "t5", false},
	}
	for _, c := range cases {
		if got := peerOwnedBy(c.peer, c.owner, c.lane); got != c.want {
			t.Errorf("peerOwnedBy(%q,%q,%q) = %v", c.peer, c.owner, c.lane, got)
		}
	}
}

// 상태 한 장 끝까지: lane-a(w/t5)의 동료는 주인 칸이 t5인 w 기계의 살아 있는 동료만, 하위 요약은 마지막 「중간」 사건. hc 호출 수는 동료 없을 때와 같다
func TestStateGroupsCollect(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"}]}`)
	lane := `{"address":"w/t5","name":"lane-a","state":"live","status":"working","cwd":"/r"}`
	peer := func(addr, owner, state string) string {
		return `{"address":"` + addr + `","name":"peer-` + strings.ReplaceAll(addr, "/", "-") + `","state":"` + state + `","status":"idle","agent":"codex","cwd":"/r",` +
			`"labels":{"hc-peer":"1","hc-peer-agent":"codex","hc-peer-owner":"` + owner + `"}}`
	}
	calls := func(ls string) (opsstate.Lane, int) {
		t.Helper()
		if err := os.WriteFile(DATA+"/lsjson", []byte(`{"terminals":[`+ls+`]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Remove(DATA + "/hc.log")
		var got opsstate.Lane
		for _, l := range stateCollect(time.Now()).Lanes {
			if l.Name == "lane-a" {
				got = l
			}
		}
		b, _ := os.ReadFile(DATA + "/hc.log")
		return got, strings.Count(string(b), "\n")
	}
	base, n0 := calls(lane)
	if base.Peers != nil || base.SubSummary != "중간: 시험 통과" {
		t.Fatalf("동료 없는 레인: 동료 %+v 요약 %q", base.Peers, base.SubSummary)
	}
	l, n1 := calls(strings.Join([]string{lane, peer("w/t9", "t5", "live"), peer("w/t8", "t6", "live"), peer("x/t7", "t5", "live"),
		peer("w/t6", "t5", "finished")}, ","))
	want := []opsstate.LanePeer{{Addr: "w/t9", Name: "peer-w-t9", Agent: "codex", Status: "idle"}}
	if len(l.Peers) != 1 || l.Peers[0] != want[0] {
		t.Fatalf("동료 %+v, 바란 것 %+v", l.Peers, want)
	}
	if n1 != n0 {
		t.Fatalf("동료가 있으니 hc 호출이 늚: %d → %d", n0, n1)
	}
}

// hc ls를 못 읽었으면 동료 칸은 비운다(모름을 없음으로 적지 않게), 닫힌 레인은 채우지 않는다
func TestStateGroupsUnknown(t *testing.T) {
	s := opsstate.State{Lanes: []opsstate.Lane{{Name: "a", Open: true, BgCmd: "배경 작업 1개 도는 중"}, {Name: "b", BgCmd: "배경 작업 1개 도는 중"}}}
	ht := []hcjson.Terminal{{Address: "t9", State: "live", Labels: map[string]string{"hc-peer": "1", "hc-peer-owner": "t5"}}}
	stateGroups(&s, map[string]string{"a": "t5", "b": "t5"}, nil, ht, false)
	if s.Lanes[0].Peers != nil || s.Lanes[0].SubSummary != "배경 작업 1개 도는 중" || s.Lanes[1].SubSummary != "" || s.Lanes[1].Peers != nil {
		t.Fatalf("모름·닫힌 레인 처리 틀림: %+v", s.Lanes)
	}
	stateGroups(&s, map[string]string{"a": "t5"}, nil, ht, true)
	if len(s.Lanes[0].Peers) != 1 {
		t.Fatalf("읽은 hc ls의 동료를 못 붙임: %+v", s.Lanes[0])
	}
}
