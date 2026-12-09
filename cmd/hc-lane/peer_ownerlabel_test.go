package main

// 감사 atprtzs-bvpvw2 M1: 다른 기계(--on)에 띄운 동료의 주인 라벨은 「<띄운 기계>/<tN>」 — 그 기계의 hc-sweep이 접두 없는 주인을 자기 기계
// 터미널로 읽어 「주인 없음」(고아)으로 닫던 것. 띄운 기계 이름을 모르면 「?/<tN>」(어느 기계와도 안 맞아 고아 규칙이 모름으로 본다)

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPeerOwnerLabel(t *testing.T) {
	self := func(n string) func() string { return func() string { return n } }
	cases := []struct {
		me, machine, self, want string
	}{
		{"t1", "", "box-1", "t1"},         // 같은 기계: 옛 꼴 그대로
		{"t1", "w1", "box-1", "box-1/t1"}, // 다른 기계: 띄운 기계 접두
		{"t1", "w1", "", "?/t1"},          // 띄운 기계 이름 모름: 모름 표식
		{"", "w1", "box-1", ""},           // 주인 없음: 라벨 없음
	}
	for _, c := range cases {
		if got := peerOwnerLabel(c.me, c.machine, self(c.self)); got != c.want {
			t.Errorf("peerOwnerLabel(%q,%q,%q) = %q, 바란 것 %q", c.me, c.machine, c.self, got, c.want)
		}
	}
}

// 실제 spawn --on 길: hc run 인자의 주인 라벨에 이 기계 이름(HC_LANE_MACHINE) 접두
func TestPeerSpawnRemoteOwnerLabel(t *testing.T) {
	d := peerFake(t)
	t.Setenv("HC_LANE_MACHINE", "box-1")
	if o, e, rc := peerCall(t, "", "spawn", "--agent", "codex", "--name", "rv2", "--on", "w1", "--", "봐"); rc != 0 {
		t.Fatalf("spawn --on rc %d %q %s", rc, o, e)
	}
	if run := readF(t, filepath.Join(d, "hc.run")); !strings.Contains(run, "--label\nhc-peer-owner=box-1/t1\n") || !strings.Contains(run, "--on\nw1\n") {
		t.Fatalf("원격 동료 주인 라벨에 띄운 기계 접두 없음:\n%s", run)
	}
}
