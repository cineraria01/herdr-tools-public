package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// 감사 1차 낮음(P4 여유 몫): tar를 쓴 뒤에도 ① 쓴 만큼은 남고 ② 그 디스크가 위험 등급(opsstate.SSDLevel — 디스크 쓸기·상황판과 같은 문턱
// web_ssd_crit_*)으로 새로 떨어지지 않을 때만 묶는다. 이미 위험이면 위험 안에서 ①만. 주의로 떨어지는 것은 막지 않음
func TestFixSwRoomMargin(t *testing.T) {
	th := opsstate.AttnTh{SSDCritPct: 10, SSDCritGB: 25, SSDWarnPct: 15}
	const g = 1e9
	for _, c := range []struct {
		name        string
		free, total float64
		need        int64
		ok          bool
	}{
		{"넉넉", 500 * g, 1000 * g, 10 * g, true},
		{"쓰면 주의로(막지 않음)", 160 * g, 1000 * g, 30 * g, true}, // 16% → 13%
		{"쓰면 위험으로 떨어짐", 160 * g, 1000 * g, 70 * g, false},  // 16% → 9%
		{"주의 안에서", 140 * g, 1000 * g, 5 * g, true},
		{"주의에서 위험으로", 110 * g, 1000 * g, 20 * g, false},
		{"이미 위험·쓴 만큼 남음", 20 * g, 1000 * g, 5 * g, true},
		{"이미 위험·거의 0까지", 20 * g, 1000 * g, 12 * g, false},
		{"모자람", 1 * g, 1000 * g, 2 * g, false},
	} {
		if got := roomOK(c.free, c.total, c.need, th); got != c.ok {
			t.Errorf("%s: %v, 바람 %v", c.name, got, c.ok)
		}
	}
}

// 감사 1차 낮음(P3 다음 바퀴): 묶어 올린 뒤 바뀌어 로컬에 남긴 폴더는 다음 바퀴에 「같은 이름 다른 체크섬」 막힘이 나는데, 그 글이 실제 까닭
// (앞 실행이 묶어 올린 뒤 폴더가 바뀜)을 말해야 한다. NAS 사본·로컬 폴더는 그대로(덮지도 지우지도 않음)
func TestFixSwChangedAfterTarMsg(t *testing.T) {
	c, f, T := newTestNas(t)
	d := oldQA(t, c, "repo", "2026-01-01")
	late := d + "/late.log"
	inner := c.r
	c.r = func(to time.Duration, env []string, name string, args ...string) result {
		if strings.HasSuffix(name, "rclone") && len(args) > 0 && args[0] == "copy" {
			os.WriteFile(late, []byte("들어온 뒤"), 0o644)
		}
		return inner(to, env, name, args...)
	}
	c.archiveQA()
	c.r = inner
	if !exists(late) || !exists(T+"/nas/share/qa/repo/m1/2026-01-01.tar") {
		t.Fatal("앞 바퀴: 로컬 남김·NAS 사본 있음이어야")
	}
	old := time.Now().Add(-30 * day) // 다음 바퀴 후보가 되려면 안쪽이 nas_qa_local_days 넘게 그대로여야(qaCands)
	os.Chtimes(late, old, old)
	os.Chtimes(d, old, old)
	c.archiveQA() // 다음 바퀴
	if len(f.reports) != 1 || !strings.Contains(f.reports[0], "|hc-nas-verify|") || !strings.Contains(f.reports[0], "묶어 올린 뒤 폴더가 바뀜") {
		t.Fatalf("다음 바퀴 알림이 실제 까닭을 말해야: %v", f.reports)
	}
	if !exists(late) || !exists(d+"/a.log") {
		t.Fatal("로컬을 지움")
	}
	// 대조: 묶은 적 없는 폴더가 NAS의 다른 내용과 이름만 같으면 지금 글 그대로
	c2, f2, T2 := newTestNas(t)
	oldQA(t, c2, "repo", "2026-01-02")
	putAged(t, T2+"/nas/share/qa/repo/m1/2026-01-02.tar", "다른 내용", 0)
	c2.archiveQA()
	if len(f2.reports) != 1 || !strings.Contains(f2.reports[0], "체크섬이 다름") || strings.Contains(f2.reports[0], "묶어 올린 뒤") {
		t.Fatalf("묶은 적 없는 같은 이름은 옛 글: %v", f2.reports)
	}
}
