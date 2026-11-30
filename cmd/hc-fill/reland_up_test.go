package main

// ht-reland-quiet 나 → ht-bounce-one-owner C: hc-fill이 주인을 정한 반송 — 그 첫 결정(다시 띄움·맡김) 사건의 열쇠는 그 반송 막힘의 열쇠 + :up
// (한 문이 그 막힘을 풀림으로, 결정을 소식으로 읽는다 — docs/hc-lane/watch.md 「종류별 풀림」). 열쇠 없는 옛 반송은 지금 열쇠(hf:reland:<큐 이름>),
// 상한은 그대로 막힘.

import (
	"os"
	"strings"
	"testing"
)

// rlEvK: rlEv에 12칸 열쇠를 넣은 반송 사건(병합기 fail()이 적는 꼴)
func rlEvK(tm, lane, n, why, to, key string) string {
	return strings.TrimSuffix(rlEv(tm, lane, n, why, to), "\t-") + "\t" + key
}

// relandUpFx: 원격 반송 n들(기본 가지에 없는 커밋)·그 레인의 떠 있는 줄과 가짜 hc-lane(report 인자 한 줄 — $DATA/hcfail이 있으면 종료 1)
func relandUpFx(t *testing.T, lane string, ns ...string) {
	t.Helper()
	w, git := bnRepo(t)
	for _, n := range ns {
		rlPush(t, w, git, n)
	}
	bnRow(t, lane)
	os.WriteFile(DATA+"/hc-lane", []byte("#!/bin/sh\n[ -f "+DATA+"/hcfail ] && exit 1\nprintf '%s|' \"$@\" >>"+DATA+"/reports\necho >>"+DATA+"/reports\n"), 0o755)
}

const rlConflict = "착지 실패(종료 3, 충돌 a.go)"

// 열쇠 있는 반송 → 다시 띄움 사건 열쇠 = 그 열쇠 + :up, 장부에 열쇠, 같은 바퀴 두 번 → 사건 한 번. 알림이 처음 실패해도 다음 바퀴가 같은 열쇠로
func TestRelandUpKey(t *testing.T) {
	relandUpFx(t, "l-a", "100-l-a")
	EV = []string{rlEvK("2026-11-22T00:01:00Z", "l-a", "100-l-a", rlConflict, "t9", "hc-merger-fail:100-l-a")}
	os.WriteFile(DATA+"/hcfail", nil, 0o644)
	relandTick()
	if r := qrow("l-a"); r.F(qState) != "wait" || rowMode(r) != mBounced {
		t.Fatalf("같은 이름 다시 띄움: %v", qRows())
	}
	os.Remove(DATA + "/hcfail")
	relandTick()
	relandTick()
	rep, _ := readFile(DATA + "/reports")
	if strings.Count(rep, "\n") != 1 || !strings.Contains(rep, "report|중간|-|반송 다시 띄움 l-a — ") || !strings.Contains(rep, "--key|hc-merger-fail:100-l-a:up|") {
		t.Fatalf("다시 띄움 사건 한 번 · 반송 열쇠 + :up: %q", rep)
	}
	if rl, _ := readFile(DATA + "/reland.tsv"); !strings.Contains(rl, "\thc-merger-fail:100-l-a:up\n") {
		t.Fatalf("장부 다시 띄움 줄에 열쇠: %q", rl)
	}
}

// 맡김(원래 실행이 살아 있음)도 그 반송의 첫 결정 — 열쇠 + :up
func TestRelandUpKeySent(t *testing.T) {
	relandUpFx(t, "l-a", "100-l-a")
	TERMS = []Term{{"here", "here/t5", "claude", "l-a", "idle", "-"}}
	EV = []string{rlEvK("2026-11-22T00:01:00Z", "l-a", "100-l-a", rlConflict, "t9", "hc-merger-fail:100-l-a")}
	relandTick()
	if rep, _ := readFile(DATA + "/reports"); !strings.Contains(rep, "report|중간|-|원래 레인에 보냄 l-a(here/t5)") || !strings.Contains(rep, "--key|hc-merger-fail:100-l-a:up|") {
		t.Fatalf("맡김 사건 · 반송 열쇠 + :up: %q", rep)
	}
}

// 옛 꼴(열쇠 없는 반송 — 옛 판 병합기) → 지금 열쇠 그대로
func TestRelandUpOldBounce(t *testing.T) {
	relandUpFx(t, "l-a", "100-l-a")
	EV = []string{rlEv("2026-11-22T00:01:00Z", "l-a", "100-l-a", rlConflict, "t9")}
	relandTick()
	if rep, _ := readFile(DATA + "/reports"); !strings.Contains(rep, "--key|hf:reland:100-l-a|") || strings.Contains(rep, ":up") {
		t.Fatalf("옛 꼴은 hf:reland 열쇠: %q", rep)
	}
}

// 상한 넘김(옛 판 넣음도 센다) → 열쇠가 있어도 막힘(판단 필요) 그대로, :up 없음
func TestRelandUpOverMax(t *testing.T) {
	relandUpFx(t, "l-a-reland", "300-l-a-reland")
	confLines = append(confLines, "reland_max 1")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n100-l-a\tl-a\tl-a\t넣음\tl-a-reland\t2026-11-22T00:01:00Z\n100-l-a\tl-a\tl-a\t알림\t넣음\t2026-11-22T00:01:00Z\n"), 0o644)
	EV = []string{rlEvK("2026-11-22T01:00:00Z", "l-a-reland", "300-l-a-reland", rlConflict, "t9", "hc-merger-fail:300-l-a-reland")}
	relandTick()
	rep, _ := readFile(DATA + "/reports")
	if !strings.Contains(rep, "report|막힘|-|l-a-reland 병합기 rebase 충돌로 또 반송 — 자동 다시 맞춤 1번 넘음") || strings.Contains(rep, ":up") {
		t.Fatalf("상한은 막힘 그대로: %q", rep)
	}
	if r := qrow("l-a-reland"); r.F(qState) != "up" {
		t.Fatalf("상한이면 줄 그대로: %v", r)
	}
}
