package main

// 고아 동료 터미널(peer_reap.go): 라벨 hc-peer=1·hc-peer-owner의 주인이 이번 hc ls에 살아 있지 않고 쉰 지 R2 문턱이 지난 동료만
// settle(쉼 판정) → closeTerm 길로 닫는다. 주인이 살아 있거나 동료가 working이면 남긴다(쓸기 한 바퀴를 가짜 hc로 — dry-run)

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// peerGet: 가짜 hc get 답 — 동료 터미널(codex — 세션 자료 없음이라 쉼 판정은 규칙 그대로), 주인 owner, 쉰 지 idle분
func peerGet(addr, owner, state, cwd string, idle int) string {
	now := time.Now().UnixMilli()
	return `{"address":"` + addr + `","name":"peer-` + addr + `","state":"live","agent":"codex","status":{"state":"` + state + `","app":"codex"},` +
		`"labels":{"hc-peer":"1","hc-peer-agent":"codex","hc-peer-owner":"` + owner + `"},"created_ms":` + strconv.FormatInt(now-3*3600_000, 10) +
		`,"status_ms":` + strconv.FormatInt(now-int64(idle)*60_000, 10) + `,"turn":4,"cwd":"` + cwd + `"}`
}

// peerSweepDry: 가짜 hc(get <주소>는 gets 그대로, 그 밖은 실패)로 쓸기 한 바퀴(dry-run)의 출력
func peerSweepDry(t *testing.T, list []any, gets map[string]string) string {
	t.Helper()
	d := t.TempDir()
	h, bin := filepath.Join(d, "home"), filepath.Join(d, "bin")
	for _, p := range []string{h, bin} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sh := "#!/bin/sh\ncase \"$1 $2\" in\n"
	for a, g := range gets {
		sh += "  \"get " + a + "\") echo '" + g + "' ;;\n"
	}
	sh += "  *) exit 1 ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "hc"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HOME", h)
	oldT, oldL, oldLim := tasksDir, laneDir, lim
	t.Cleanup(func() { tasksDir, laneDir, lim = oldT, oldL, oldLim })
	tasksDir, laneDir, lim = filepath.Join(h, ".claude-tasks"), filepath.Join(d, "lane"), limits{30, 30, 360}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	sweepTerminals(list, true)
	os.Stdout = old
	w.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func brief(addr, status string) map[string]any {
	return map[string]any{"address": addr, "name": "peer-" + addr, "state": "live", "status": status, "agent": "codex"}
}

// linkedWT: 링크된 git 작업 트리 꼴의 폴더(.git이 파일) — 동료는 보통 리드의 작업 트리에서 돈다
func linkedWT(t *testing.T) string {
	wt := filepath.Join(t.TempDir(), "wt")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: /nonexistent/.git/worktrees/wt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return wt
}

// ③ 주인 죽음 + 쉰 지 R2 문턱 넘음 → settle을 거쳐 R2(작업 트리 안이어도 — 동료를 닫아도 작업 트리는 건드리지 않는다)
func TestPeerOrphanReaped(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	wt := linkedWT(t)
	out := peerSweepDry(t, []any{brief("t9", "idle"), brief("t8", "done")},
		map[string]string{"t9": peerGet("t9", "t1", "idle", gone, 31), "t8": peerGet("t8", "t1", "done", wt, 45)})
	for _, want := range []string{"닫을 것: R2 t9 peer-t9", "닫을 것: R2 t8 peer-t8"} {
		if !strings.Contains(out, want) {
			t.Errorf("주인 없는 동료를 R2로 안 닫음 %q:\n%s", want, out)
		}
	}
}

// ① 주인 살아 있음(접두 붙은 다른 기계 꼴 포함) → 유지 — 쉰 지 R3 문턱을 넘어도
func TestPeerOwnerAliveKept(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	owner := map[string]any{"address": "box-1/t1", "name": "lead", "state": "live", "status": "working", "agent": "claude"}
	out := peerSweepDry(t, []any{owner, brief("t9", "idle")}, map[string]string{"t9": peerGet("t9", "t1", "idle", gone, 400)})
	if strings.Contains(out, "닫을 것:") || !strings.Contains(out, "남김: t9 peer-t9 — 보호: 동료 주인 t1 살아 있음") {
		t.Fatalf("주인이 살아 있는 동료를 닫으려 함:\n%s", out)
	}
}

// ② 주인 죽음 + working → 유지(쓸기 목록에도 안 들고, 판정도 idle·done 아님). 쉰 지 R2 전이면 고아여도 남김
func TestPeerOrphanWorkingOrFreshKept(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	out := peerSweepDry(t, []any{brief("t9", "working"), brief("t7", "idle")},
		map[string]string{"t9": peerGet("t9", "t1", "working", gone, 120), "t7": peerGet("t7", "t1", "idle", gone, 5)})
	if strings.Contains(out, "닫을 것:") || strings.Contains(out, "peer-t9") || !strings.Contains(out, "남김: t7 peer-t7 — 고아 동료(주인 t1 없음), 쉰 지 5분(R2 30분 전)") {
		t.Fatalf("working·갓 쉰 고아 동료 판정 틀림:\n%s", out)
	}
	now := float64(time.Now().UnixMilli())
	tm := map[string]any{"address": "t9", "state": "live", "status": map[string]any{"state": "working", "app": "codex"},
		"labels": map[string]any{"hc-peer": "1", "hc-peer-owner": "t1"}, "status_ms": now - 9*3600_000}
	if rule, why := judge(tm, facts{peer: peerFact{owner: "t1", alive: no}}, now, nil); rule != "" || why != "idle·done 아님" {
		t.Fatalf("working 고아 동료: %q %q", rule, why)
	}
}

// 감사 atprtzs-bvpvw2 M1: 다른 기계(--on)에서 띄운 동료의 주인 라벨은 「<띄운 기계>/<tN>」 — 그 기계가 이 기계면 접두를 떼고 이 기계
// 목록과 견준다. 다른 기계(또는 「?」·이 기계 이름 모름)면 주인 생사를 모르니 동료 규칙(주인 살아 있음 보호·고아 R2) 밖으로 떨어져 옛 규칙
// 그대로다(결함 c18edfcc8d15 — 모름 보호로 R3 안전망까지 막아 주인이 사라져도 영원히 안 닫혔다): 작업 트리 보호, R3 전 남김, R3 지나면 닫음
func TestPeerRemoteOwner(t *testing.T) {
	old := peerSelf
	t.Cleanup(func() { peerSelf = old })
	peerSelf = func() string { return "box-1" }
	gone := filepath.Join(t.TempDir(), "gone")
	wt := linkedWT(t)
	out := peerSweepDry(t, []any{brief("t9", "idle"), brief("t8", "idle"), brief("t7", "idle"), brief("t6", "idle"),
		brief("t3", "idle"), brief("t4", "idle"),
		map[string]any{"address": "t1", "name": "lead", "state": "live", "status": "working", "agent": "claude"}},
		map[string]string{"t9": peerGet("t9", "w9/t5", "idle", gone, 400), "t8": peerGet("t8", "?/t5", "idle", gone, 400),
			"t7": peerGet("t7", "box-1/t1", "idle", gone, 400), "t6": peerGet("t6", "box-1/t5", "idle", gone, 31),
			"t3": peerGet("t3", "w9/t5", "idle", gone, 31), "t4": peerGet("t4", "w9/t5", "idle", wt, 400)})
	for _, want := range []string{
		"닫을 것: R3 t9 peer-t9", // 다른 기계 주인: R3(6시간) 지나면 옛 판처럼 닫음
		"닫을 것: R3 t8 peer-t8", // 「?」 주인도 같다
		"남김: t7 peer-t7 — 보호: 동료 주인 box-1/t1 살아 있음",
		"닫을 것: R2 t6 peer-t6", // 이 기계 접두 주인이 없음 = 고아
		"남김: t3 peer-t3 — worker 아님, 쉰 지 31분(R3 6시간 전)", // 다른 기계 주인 + R3 전: 고아 R2로 닫지 않음
		"남김: t4 peer-t4 — 작업 트리 남음",                     // 다른 기계 주인 + 작업 트리: R3 지나도 남김(옛 판과 같다)
	} {
		if !strings.Contains(out, want) {
			t.Errorf("원격 주인 판정 %q 없음:\n%s", want, out)
		}
	}
	if strings.Count(out, "닫을 것:") != 3 {
		t.Errorf("닫을 것 수가 3이 아님:\n%s", out)
	}
	peerSelf = func() string { return "" } // 이 기계 이름 모름: 접두 있는 주인은 모두 다른 기계 주인 꼴
	p := map[string]any{"address": "t9", "labels": map[string]any{"hc-peer": "1", "hc-peer-owner": "box-1/t1"}}
	if got := peerFacts(p, []any{map[string]any{"address": "t9", "state": "live"}}); got.alive != missing || !got.remote {
		t.Errorf("이 기계 이름 모름인데 %+v", got)
	}
}

// 같은 기계 주인인데 이번 목록에 동료 자신도 없음(목록을 못 믿음) = 모름 보호 — 원격 주인과 달리 R3 문턱을 넘어도 닫지 않는다
func TestPeerUntrustedListKept(t *testing.T) {
	now := float64(time.Now().UnixMilli())
	tm := map[string]any{"address": "t9", "state": "live", "status": map[string]any{"state": "idle", "app": "codex"},
		"labels": map[string]any{"hc-peer": "1", "hc-peer-owner": "t1"}, "status_ms": now - 9*3600_000, "turn": 4.0}
	f := facts{worktree: no, unlanded: no, peer: peerFacts(tm, []any{map[string]any{"address": "t5", "state": "live"}})}
	if rule, why := judge(tm, f, now, nil); rule != "" || why != "보호: 동료 주인 t1 살았는지 모름(hc ls에 자기도 없음)" {
		t.Fatalf("목록을 못 믿는 같은 기계 동료: %q %q", rule, why)
	}
}

// 주인 맞춤: 같은 주소·기계 접두를 뗀 끝 칸·부모 칸이 살아 있으면 살아 있음, 이번 목록에 자기도 없으면 모름(닫지 않는 쪽)
func TestPeerFacts(t *testing.T) {
	peer := map[string]any{"address": "t9", "labels": map[string]any{"hc-peer": "1", "hc-peer-owner": "t1"}}
	live := func(a string) any { return map[string]any{"address": a, "state": "live"} }
	self := live("t9")
	cases := []struct {
		t    map[string]any
		list []any
		want peerFact
	}{
		{peer, []any{self}, peerFact{owner: "t1", alive: no}},
		{peer, []any{self, live("t1")}, peerFact{owner: "t1", alive: yes}},
		{peer, []any{self, live("box-1/t1")}, peerFact{owner: "t1", alive: yes}},
		{peer, []any{self, map[string]any{"address": "t1", "state": "finished"}}, peerFact{owner: "t1", alive: no}},
		{peer, []any{self, map[string]any{"address": "t1"}}, peerFact{owner: "t1", alive: yes}}, // 상태 칸 꼴 틀림 = 살아 있다고 본다
		{peer, []any{live("t5")}, peerFact{owner: "t1", alive: missing}},                        // 목록에 자기도 없음 = 목록을 못 믿음
		{map[string]any{"address": "t9", "parent": "t3", "labels": map[string]any{"hc-peer": "1", "hc-peer-owner": "t1"}}, []any{self, live("t3")}, peerFact{owner: "t1", alive: yes}},
		{map[string]any{"address": "t9", "labels": map[string]any{"hc-peer": "1"}}, []any{self}, peerFact{}},
		{map[string]any{"address": "t9", "labels": map[string]any{"hc-peer-owner": "t1"}}, []any{self}, peerFact{}},
	}
	for i, c := range cases {
		if got := peerFacts(c.t, c.list); got != c.want {
			t.Errorf("%d: %+v, 바란 것 %+v", i, got, c.want)
		}
	}
}
