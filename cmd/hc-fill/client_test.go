package main

// 제어 기계 판정 결정표(ctlRule, 2026-11-30 지휘 결정 — 세 번째 고침이라 표로)의 모든 칸. 반송 실패 셋(hc-fill --help가 75, 한 대 틀이
// hc machine ls를 못 읽어 75)은 ①「사용법은 판정보다 먼저」·②「local = 이 기계 이름이면 목록을 못 읽어도 여기서」 칸이다

import "testing"

func TestCtlRuleTable(t *testing.T) {
	names := map[int]string{ctlHere: "여기서", ctlFwd: "넘김", ctlRefuse: "거절", ctlUnknown: "75"}
	// 사용법은 나머지 입력이 무엇이든 여기서
	for _, read := range []bool{false, true} {
		for _, listed := range []bool{false, true} {
			for _, sl := range []bool{false, true} {
				if g := ctlRule(ctlUsage, read, listed, sl); g != ctlHere {
					t.Errorf("사용법 read=%v listed=%v selfLocal=%v: %s, 여기서여야", read, listed, sl, names[g])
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
	} {
		if g := ctlRule(c.kind, c.read, c.listed, c.selfLocal); g != c.want {
			t.Errorf("kind=%d read=%v listed=%v selfLocal=%v: %s, %s여야", c.kind, c.read, c.listed, c.selfLocal, names[g], names[c.want])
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
		{"watch", nil, ctlResident},
		{"run", nil, ctlResident},
		{"web", nil, ctlResident},
		{"_in", []string{"add"}, ctlResident},
		{"_watch-child", nil, ctlResident}, // 등록표 밖 속 명령
		{"_in", []string{"--help"}, ctlResident},
		{"status", nil, ctlCmd},
		{"add", []string{"--name", "x"}, ctlCmd},
		{"rm", []string{"nope"}, ctlCmd},
	} {
		if g := ctlKind(c.cmd, c.args); g != c.want {
			t.Errorf("ctlKind(%q, %q) = %d, %d여야", c.cmd, c.args, g, c.want)
		}
	}
}
