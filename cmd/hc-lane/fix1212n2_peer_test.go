package main

// ht-audit-fix-1212 N2 L7: peer read --wait는 send·spawn으로 맡긴 일이 끝나기를 기다린다 — 보낸 직전 turn(그 터미널 created_ms와 함께)을
// 기억해, 아직 idle이고 turn이 그대로면(아직 시작 안 함) 옛 화면을 답으로 주지 않는다. turn이 오르거나(턴 끝), 보낸 뒤 blocked·error로
// 바뀌었거나(status_ms가 보낸 직전보다 뒤), 끝났으면 그때 화면을 준다. --wait 0(지금 화면)은 그대로

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func peerGetT9(t *testing.T, d, status string, turn, statusMs, created int) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"address": "t9", "state": "live", "status": map[string]string{"state": status}, "cwd": "/r",
		"name": "peer-a", "pid": 5, "created_ms": created, "turn": turn, "status_ms": statusMs, "labels": map[string]string{"hc-peer": "1"},
		"foreground": map[string]any{"argv": []string{"codex"}, "pid": 7}})
	n2w(t, filepath.Join(d, "get.t9"), string(b)+"\n")
}

func TestFixNTwoPeerReadAfterSend(t *testing.T) {
	d := peerFake(t)
	peerGetT9(t, d, "idle", 3, 1000, 1)
	if _, e, rc := peerCall(t, "", "send", "t9", "후속"); rc != 0 {
		t.Fatalf("send rc %d %s", rc, e)
	}
	// 보낸 직후: 아직 idle·turn 3 그대로 — 옛 화면을 주지 않는다
	o, e, rc := peerCall(t, "", "read", "t9", "--wait", "1")
	if rc != 1 || strings.Contains(o, "a\nb") || !strings.Contains(e, "아직") {
		t.Fatalf("보낸 직후 idle·turn 그대로: rc %d 출력 %q 오류 %q", rc, o, e)
	}
	// --wait 0은 지금 화면 그대로(기다림 없음)
	if o, _, rc := peerCall(t, "", "read", "t9"); rc != 0 || !strings.Contains(o, "b\nc") {
		t.Fatalf("--wait 0은 그대로: rc %d %q", rc, o)
	}
	// 턴이 끝나 turn 4·idle — 결과를 준다
	peerGetT9(t, d, "idle", 4, 3000, 1)
	o, e, rc = peerCall(t, "", "read", "t9", "--wait", "1", "--json")
	var r peerReadRes
	if rc != 0 || json.Unmarshal([]byte(o), &r) != nil || r.Turn != "4" || r.Screen != "a\nb\nc" {
		t.Fatalf("turn 오른 뒤: rc %d %q %s", rc, o, e)
	}
	// 받은 뒤에는 기억을 지운다 — 같은 turn으로 다시 읽어도 바로 준다
	if o, _, rc := peerCall(t, "", "read", "t9", "--wait", "1"); rc != 0 || !strings.Contains(o, "turn 4") {
		t.Fatalf("받은 뒤 다시 읽기: rc %d %q", rc, o)
	}
}

func TestFixNTwoPeerReadBlocked(t *testing.T) {
	d := peerFake(t)
	peerGetT9(t, d, "done", 3, 1000, 1)
	if _, e, rc := peerCall(t, "", "send", "t9", "후속"); rc != 0 {
		t.Fatalf("send rc %d %s", rc, e)
	}
	// 보낸 뒤 막힘(질문·권한 창) — turn은 그대로지만 상태가 보낸 뒤 바뀌었다: 화면을 준다(사람이 볼 것)
	peerGetT9(t, d, "blocked", 3, 2000, 1)
	if o, e, rc := peerCall(t, "", "read", "t9", "--wait", "1"); rc != 0 || !strings.Contains(o, "status blocked") {
		t.Fatalf("보낸 뒤 blocked: rc %d %q %s", rc, o, e)
	}
}

func TestFixNTwoPeerReadReused(t *testing.T) {
	d := peerFake(t)
	peerGetT9(t, d, "idle", 3, 1000, 1)
	if _, e, rc := peerCall(t, "", "send", "t9", "후속"); rc != 0 {
		t.Fatalf("send rc %d %s", rc, e)
	}
	// 같은 주소에 다른 터미널(created_ms 다름) — 그 기억은 이 터미널 것이 아니다: 지금처럼 준다
	peerGetT9(t, d, "idle", 0, 5000, 2)
	if o, e, rc := peerCall(t, "", "read", "t9", "--wait", "1"); rc != 0 || !strings.Contains(o, "turn 0") {
		t.Fatalf("다른 터미널: rc %d %q %s", rc, o, e)
	}
}

func TestFixNTwoPeerReadSpawn(t *testing.T) {
	d := peerFake(t)
	peerGetT9(t, d, "idle", 0, 1000, 7)
	if o, e, rc := peerCall(t, "", "spawn", "--agent", "codex", "--name", "rv1", "--", "봐"); rc != 0 || !strings.HasPrefix(o, "t9\t") {
		t.Fatalf("spawn rc %d %q %s", rc, o, e)
	}
	// 막 떠 첫 지시 전 idle(turn 0) — 시작 화면을 답으로 주지 않는다
	if _, e, rc := peerCall(t, "", "read", "t9", "--wait", "1"); rc != 1 || !strings.Contains(e, "아직") {
		t.Fatalf("막 뜬 동료: rc %d %s", rc, e)
	}
	peerGetT9(t, d, "done", 1, 9000, 7)
	if o, e, rc := peerCall(t, "", "read", "t9", "--wait", "1"); rc != 0 || !strings.Contains(o, "turn 1") {
		t.Fatalf("첫 턴 끝: rc %d %q %s", rc, o, e)
	}
	if _, err := os.Stat(peerPendPath("t9")); !os.IsNotExist(err) {
		t.Fatalf("받은 뒤 기억이 남음: %v", err)
	}
}

// 감사 1차 보완: spawn은 첫 지시를 띄울 때 넘기니(인자) 맡긴 때의 turn은 새 터미널의 0이다 — 띄운 뒤 hc get 때 이미 첫 턴이 끝나
// turn 1이어도 그 값을 기억하지 않는다(옛 판은 1을 기억해 끝난 답을 상한까지 「아직」으로 막았다)
func TestFixNTwoPeerSpawnFastTurn(t *testing.T) {
	d := peerFake(t)
	peerGetT9(t, d, "done", 1, 9000, 7)
	if o, e, rc := peerCall(t, "", "spawn", "--agent", "codex", "--name", "rv2", "--", "봐"); rc != 0 || !strings.HasPrefix(o, "t9\t") {
		t.Fatalf("spawn rc %d %q %s", rc, o, e)
	}
	if o, e, rc := peerCall(t, "", "read", "t9", "--wait", "1"); rc != 0 || !strings.Contains(o, "turn 1") {
		t.Fatalf("이미 끝난 첫 턴: rc %d %q %s", rc, o, e)
	}
}
