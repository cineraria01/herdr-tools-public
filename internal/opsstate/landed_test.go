package opsstate

// 착지 장부(ht-landed-count, 2026-11-30): 「오늘 착지」가 착지 뒤 정리됨 사건에 덮여 빠지지 않고, 병합기가 다른 기계여도 사건으로 센다

import (
	"strings"
	"testing"
	"time"
)

func evLine(at time.Time, mach, lane, st, msg string) string {
	return strings.Join([]string{at.UTC().Format("2006-01-02T15:04:05Z"), mach, "t1", lane, st, "abcdef12", msg, "0", "-", "-", "-", "-"}, "\t")
}

func names(ls []Landed) string {
	var s []string
	for _, x := range ls {
		s = append(s, x.Lane+"/"+x.Project+"/"+x.At.Local().Format("15:04"))
	}
	return strings.Join(s, ",")
}

// 착지 사건 → 착지(병합기 기계 사건·레인 직접 착지 같은 꼴), 정리됨·운영 사건·「이미 … 에 있음」·모름 줄은 뺌
func TestLandedEvents(t *testing.T) {
	day := time.Date(2026, 11, 30, 15, 0, 0, 0, time.Local)
	ls := []string{
		evLine(day.Add(-time.Hour), "mg", "a", "착지", "병합기 착지 — 제출 1234abcd"),
		evLine(day.Add(-59*time.Minute), "w", "a", "정리됨", "hc-sweep R2"),
		evLine(day.Add(-30*time.Minute), "w", "b", "착지", "직접 착지"),
		evLine(day.Add(-20*time.Minute), "mg", "c", "착지", "이미 main 에 있음 — 제출 1"),
		evLine(day.Add(-10*time.Minute), "mg", "merger", "착지", "운영") + "\t-\tops",
		"모름 mg",
	}
	if g := names(LandedEvents(ls)); g != "a//14:00,b//14:30" {
		t.Fatalf("사건 착지: %s", g)
	}
}

// 장부: 한 번 적힌 착지는 다음 바퀴 사건에 없어도 남는다(정리됨·사건 꼬리) · 같은 레인·초는 한 줄 · 오래된 줄은 버림 · 머리 줄
func TestLedgerKeepsLanded(t *testing.T) {
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, time.Local)
	t1 := LedgerText(nil, []Landed{{Lane: "a", At: now.Add(-time.Hour)}, {Lane: "old", At: now.Add(-LedgerKeep - time.Hour)}}, "", now)
	t2 := LedgerText(strings.Split(t1, "\n"), []Landed{{Lane: "a", Project: "p", At: now.Add(-time.Hour)}, {Lane: "b", At: now.Add(-time.Minute)}},
		"병합기 사건을 다 못 읽음(mg)", now.Add(time.Minute))
	t3 := LedgerText(strings.Split(t2, "\n"), nil, "", now.Add(2*time.Minute)) // 다음 바퀴: 사건에 착지가 없다(정리됨만)
	ls, at, why := LedgerRead(strings.Split(t3, "\n"))
	if g := names(ls); g != "a/p/14:00,b//14:59" {
		t.Fatalf("장부 줄: %s\n%s", g, t3)
	}
	if !at.Equal(now.Add(2*time.Minute)) || why != "" {
		t.Fatalf("머리: %v %q", at, why)
	}
	if _, _, w := LedgerRead(strings.Split(t2, "\n")); w != "병합기 사건을 다 못 읽음(mg)" {
		t.Fatalf("못 읽은 까닭: %q", w)
	}
	if _, at, _ := LedgerRead(nil); !at.IsZero() {
		t.Fatalf("장부 없음: %v", at)
	}
}

// 오늘 착지: 장부의 같은 레인 다시 착지(반송 뒤) → 한 번·마지막 시각, 어제는 뺌, 프로젝트는 대기열로 채움
func TestLandedOnLedger(t *testing.T) {
	day := time.Date(2026, 11, 30, 0, 30, 0, 0, time.Local)
	led := []Landed{
		{Lane: "a", At: day.Add(-40 * time.Minute)},              // 자정 전 — 어제
		{Lane: "r", At: day.Add(-35 * time.Minute)},              // 어제
		{Lane: "r", Project: "q", At: day.Add(10 * time.Minute)}, // 반송 뒤 다시 착지(오늘 첫)
		{Lane: "r", At: day.Add(20 * time.Minute)},               // 오늘 마지막
		{Lane: "s", At: day.Add(5 * time.Minute)},
	}
	got := LandedOn(nil, led, func(l string) string { return map[string]string{"s": "p"}[l] }, day)
	if g := names(got); g != "s/p/00:35,r/q/00:50" {
		t.Fatalf("오늘 착지: %s", g)
	}
}
