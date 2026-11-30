package opsstate

// 봐야 할 것 한 목록(ht-auto-handle, 2026-11-30): 손댈 것 + 기계 항목을 한 판정 함수로, 처리 상태는 기록에서만.
// 고치기 전 코드로는 Attention·SSDLevel·MemLow·SweepAct가 없어 컴파일부터 실패한다

import (
	"fmt"
	"testing"
	"time"

	"herdr-tools/internal/journal"
)

var attTh = AttnTh{SSDCritPct: 10, SSDCritGB: 25, SSDWarnPct: 15, MemWarnPct: 8}

func i64(v int64) *int64 { return &v }

func TestSSDLevel(t *testing.T) {
	const G = int64(1e9)
	for _, c := range []struct {
		free, total int64
		th          AttnTh
		want        string
	}{
		{20 * G, 245 * G, attTh, LvCrit},  // 8% · 20GB
		{24 * G, 2000 * G, attTh, LvCrit}, // 1.2%
		{30 * G, 245 * G, attTh, LvWarn},  // 12%(25GB 넘음)
		{40 * G, 245 * G, attTh, ""},      // 16%
		{700 * G, 2000 * G, attTh, ""},
		{20 * G, 245 * G, AttnTh{}, ""}, // 문턱 모두 0 = 끔
		{5, 0, attTh, ""},               // 전체 모름
		{-1, 245 * G, attTh, ""},        // 남음 모름
		{24 * G, 2000 * G, AttnTh{SSDCritGB: 25}, LvCrit},
	} {
		if got := SSDLevel(c.free, c.total, c.th); got != c.want {
			t.Errorf("SSDLevel(%d, %d, %+v) = %q, want %q", c.free, c.total, c.th, got, c.want)
		}
	}
	if !MemLow(1, 16, 8) || MemLow(2, 16, 8) || MemLow(1, 16, 0) || MemLow(-1, 16, 8) || MemLow(1, 0, 8) {
		t.Error("MemLow: 문턱 아래만 참, 문턱 0·모름은 거짓")
	}
}

// 손댈 것은 hc-fill advise가 낸 그 목록 그대로(열쇠·글), 기계 항목은 같은 문턱 판정 — 문턱 손잡이 하나 바꾸면 목록이 함께 바뀐다
func TestAttentionList(t *testing.T) {
	at := t0
	s := aBase()
	s.Machines[0].Sys = Sys{MeasuredAt: &at, DiskFree: i64(20e9), DiskTotal: i64(245e9), MemFree: i64(1 << 30), MemTotal: i64(16 << 30)}
	s.Machines = append(s.Machines,
		Machine{Name: "nq", Reach: "unknown", Why: "연결 안 됨", NoQueue: true},
		Machine{Name: "b", Reach: "ok", Sys: Sys{SysWhy: "아직 안 잼"}},
		Machine{Name: "down", Reach: "unknown", Why: "연결 안 됨"})
	s.Lanes = append(s.Lanes, Lane{Name: "lane-x", Machine: "a", Stage: "막힘 — 지휘 판단", StageAgeS: ip(600), Open: true})
	items := Advise(s, Facts{}, ath)
	got := Attention(s, items, attTh, HandleFacts{})
	keys := map[string]Attn{}
	for _, a := range got {
		keys[a.Key] = a
	}
	for _, it := range items { // 손댈 것 몫 = advise 목록(빠짐·덧붙임 없음)
		a, ok := keys[it.Key]
		if !ok || a.Text != it.Summary() {
			t.Errorf("손댈 것 %s가 attention에 그대로 없음: %+v", it.Key, a)
		}
	}
	if n := len(got) - len(items); n != 4 {
		t.Errorf("기계 항목 %d개, want 4(SSD·메모리·대기열 밖 끊김·수치 모름): %+v", n, got)
	}
	if a := keys["ssd:a"]; a.Level != LvCrit || a.Text != "SSD 남음 20GB (8%)" || a.TargetKind != "machine" || a.At == nil {
		t.Errorf("SSD 항목: %+v", a)
	}
	if a := keys["mem:a"]; a.Level != LvWarn || a.Text != "메모리 남음 1.0GB" || a.Handling.State != HNone {
		t.Errorf("메모리 항목(대기열 기록 없음 → none): %+v", a)
	}
	if keys["down:nq"].Level != LvUnknown || keys["sys:b"].Level != LvUnknown {
		t.Errorf("대기열 밖 끊김·수치 모름: %+v %+v", keys["down:nq"], keys["sys:b"])
	}
	if _, ok := keys["down:down"]; ok {
		t.Error("대기열 기계 끊김은 손댈 것 machine 하나로만")
	}
	if keys["lane-escalated:lane-x"].Level != LvCrit || keys["lane-escalated:lane-x"].Target != "lane-x" || keys["lane-escalated:lane-x"].TargetKind != "lane" {
		t.Errorf("막힌 레인: %+v", keys["lane-escalated:lane-x"])
	}
	rk := map[string]int{LvCrit: 0, LvWarn: 1, LvUnknown: 2}
	for i := 1; i < len(got); i++ {
		if rk[got[i-1].Level] > rk[got[i].Level] {
			t.Fatalf("위험·주의·모름 차례가 아님: %v", got)
		}
	}
	// 문턱 손잡이 하나(위험 GB) 바꾸면 같은 값이 주의로, 끄면 없음
	if a := Attention(s, nil, AttnTh{SSDCritPct: 5, SSDWarnPct: 15, MemWarnPct: 8}, HandleFacts{}); a[0].Key != "ssd:a" || a[0].Level != LvWarn {
		t.Errorf("문턱을 바꾸면 등급도: %+v", a[0])
	}
	for _, a := range Attention(s, nil, AttnTh{}, HandleFacts{}) {
		if a.Kind == "ssd" || a.Kind == "mem" {
			t.Errorf("문턱 0은 끔: %+v", a)
		}
	}
}

// 처리 상태: 일지 조치 → done · 도는 운영 에이전트 → auto · 사람에게 넘김·다음 명령 없음·오래 끊김 → human · 기록 없음 → none
func TestAttentionHandling(t *testing.T) {
	now := t0
	s := aBase()
	s.Lanes = append(s.Lanes,
		Lane{Name: "l-done", Machine: "a", Stage: "작업 중(error)", StageAgeS: ip(60), Open: true},
		Lane{Name: "l-agent", Machine: "a", Stage: "작업 중(error)", StageAgeS: ip(60), Open: true},
		Lane{Name: "l-asked", Machine: "a", Stage: "작업 중(error)", StageAgeS: ip(60), Open: true},
		Lane{Name: "l-none", Machine: "a", Stage: "작업 중(error)", StageAgeS: ip(60), Open: true},
		Lane{Name: "l-human", Machine: "a", Stage: "작업 중(blocked)", StageAgeS: ip(60), Open: true})
	s.Machines = append(s.Machines, Machine{Name: "w1", Reach: "unknown", Why: "연결 안 됨"}, Machine{Name: "w2", Reach: "unknown", Why: "연결 안 됨"})
	addr := map[string]string{"l-done": "t1", "l-agent": "t2", "l-asked": "t3", "l-none": "t4"}
	items := Advise(s, Facts{Addr: addr}, ath)
	h := HandleFacts{Win: 30 * time.Minute, AgentID: "oa-7", AgentKeys: []string{"lane-error:l-agent"}, Asked: map[string]bool{"lane-error:l-asked": true},
		DownSince: map[string]time.Time{"w1": now.Add(-5 * time.Minute), "w2": now.Add(-40 * time.Minute)}, Unreach: 10 * time.Minute,
		Acts: []journal.Entry{
			{Time: now.Add(-50 * time.Minute), By: "t9", Action: "nudge", Target: "l-none", Result: "됨"}, // 창 밖
			{Time: now.Add(-3 * time.Minute), By: "t9", Action: "nudge", Target: "l-asked", Result: "실패: x"},
			{Time: now.Add(-12 * time.Minute), By: "hc-fill 스스로", Action: "nudge", Target: "l-done", Result: "됨"},
		}}
	got := map[string]Handling{}
	for _, a := range Attention(s, items, attTh, h) {
		got[a.Key] = a.Handling
	}
	want := map[string]string{"lane-error:l-done": HDone, "lane-error:l-agent": HAuto, "lane-error:l-asked": HHuman, "lane-error:l-none": HNone,
		"lane-blocked:l-human": HHuman, "machine:w1": HAuto, "machine:w2": HHuman}
	for k, w := range want {
		if got[k].State != w {
			t.Errorf("%s: %+v, want %s", k, got[k], w)
		}
	}
	if d := got["lane-error:l-done"]; d.By != "hc-fill 스스로" || d.What != "nudge l-done" || d.At == nil || !d.At.Equal(now.Add(-12*time.Minute)) {
		t.Errorf("done 칸: %+v", d)
	}
	if a := got["lane-error:l-agent"]; a.By != "운영 에이전트 oa-7" {
		t.Errorf("auto 칸: %+v", a)
	}
}

func TestSweepAct(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"1764480000 done Go 캐시 31.0GB 줄임 · 밀린 임시 3개 1.2GB 치움", "done hc-sweep Go 캐시 31.0GB 줄임 · 밀린 임시 3개 1.2GB 치움"},
		{"1764480000 human 정리 뒤에도 여유 3.0GB", "human hc-sweep 정리 뒤에도 여유 3.0GB"},
		{"1764480000 auto", "auto hc-sweep "},
		{"", "none  "}, {"x done y", "none  "}, {"1764480000 maybe y", "none  "},
	} {
		h := SweepAct(c.in)
		if got := fmt.Sprintf("%s %s %s", h.State, h.By, h.What); got != c.want {
			t.Errorf("SweepAct(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	at := t0
	m := Machine{Name: "a", Reach: "ok", Sys: Sys{MeasuredAt: &at, DiskFree: i64(1e9), DiskTotal: i64(245e9), SweepAct: "1764480000 human 정리 뒤에도 낮음"}}
	if a := machineAttn(m, attTh, HandleFacts{}); len(a) != 1 || a[0].Handling.State != HHuman || a[0].Handling.By != "hc-sweep" {
		t.Errorf("SSD 항목의 처리 상태는 hc-sweep 줄에서: %+v", a)
	}
	m.MemFree, m.MemTotal, m.SkipWhy = i64(1), i64(16), MemLowWord+" 0.0GB/0GB"
	if a := machineAttn(m, attTh, HandleFacts{}); len(a) != 2 || a[1].Handling.State != HAuto || a[1].Handling.By != "hc-fill 대기열" {
		t.Errorf("메모리 항목: 대기열이 그 기계를 건너뛴 기록이면 auto: %+v", a)
	}
}
