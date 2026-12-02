package main

// ht-watch-words(2026-12-03, 조사 보고서 J-10 · S-9): 지휘 알림·도구 글이 사실과 다르게 말하던 자리.
// ① 「연결 안 됨」은 hc machine ls 끊김만 — 연결됐는데 사건 읽기가 실패(60초 넘김 등)하면 「사건 못 읽음 <기계>(<까닭>)」, 짝 글도 맞춘다
// ② 묵어(2시간) 버린 이 지휘 몫 사건은 버리되, 보낼 수 있게 된 첫 바퀴에 「못 보낸 소식 n건(착지 k · 막힘 j)」 한 줄 — 새 판으로 넘어가도 이어 센다
// ③ stats 「자리 점유」는 터미널 수명이라고 글에 적는다
// ④ 임대 기계 칸은 이 기계의 hc 이름(hostname -s 아님 — WSL 워커의 hostname은 바탕 Windows 기계 이름)

import (
	"os"
	"strings"
	"testing"
	"time"
)

// ① 읽기 실패의 까닭 한 구절
func TestWatchWordsReadWhy(t *testing.T) {
	for _, c := range []struct {
		rc       int
		se, want string
	}{
		{124, "[hc] timed out after 60003 ms: ended\n", "60초 넘김"},
		{1, `{"error":{"kind":"unreachable","message":"down"}}`, "hc unreachable: down"},
		{2, "sh: boom\nmore\n", "종료 2: sh: boom"},
		{5, "", "종료 5"},
	} {
		if got := rdWhy(c.rc, c.se); got != c.want {
			t.Errorf("rdWhy(%d, %q) = %q, want %q", c.rc, c.se, got, c.want)
		}
	}
}

// ① 원격 사건 읽기가 시간을 넘기면 「모름」 줄은 그대로(hc-fill이 읽는다) 두고 그 기계는 읽기 실패로 적힌다 — hc machine ls 끊김(unk)은 까닭 없음
func TestWatchWordsEvreadWhy(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(d+"/hc", []byte("#!/bin/sh\necho '[hc] timed out after 60003 ms: ended' >&2\nexit 124\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	e := &ev{ed: d, ems: []string{"busy"}, unk: []string{"off"}}
	_, win := e.evreadCtx(10, 0)
	if strings.Join(win, ",") != "모름 off,모름 busy" {
		t.Fatalf("모름 줄: %q", win)
	}
	if e.rdwhy["busy"] != "60초 넘김" || e.rdwhy["off"] != "" {
		t.Fatalf("읽기 실패 까닭: %v", e.rdwhy)
	}
}

// ① 표식·글·짝: 끊김은 「연결 안 됨」/「다시 닿음」, 읽기 실패는 「사건 못 읽음(까닭)」/「사건 다시 읽음」, 쪽이 바뀌면 다시 알림
func TestWatchWordsUnreachSplit(t *testing.T) {
	sent := t.TempDir() + "/sent"
	e := &ev{ec: "wait", wsf: sent, ems: []string{"busy"}, unk: []string{"off"}, rdwhy: map[string]string{"busy": "60초 넘김"}}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HERDR_TOOLS_CONFIG", t.TempDir())
	told := e.unreachRound(map[string]string{}, []string{"off", "busy"})
	if told["off"] != unreachMark || told["busy"] != unreadMark {
		t.Fatalf("표식: %v", told)
	}
	if b, _ := os.ReadFile(sent); string(b) != unreachMark+tab+"off\n"+unreadMark+tab+"busy\n" {
		t.Fatalf("보냄 기록: %q", b)
	}
	if r := unreachTold(sent); r["busy"] != unreadMark || r["off"] != unreachMark {
		t.Fatalf("새 판이 되살린 표식: %v", r)
	}
	if w := unreachWord(unreadMark, "busy", "60초 넘김"); w != "사건 못 읽음 busy(60초 넘김) — 다시 읽으면 한 번 더 알린다" {
		t.Errorf("읽기 실패 글: %q", w)
	}
	if w := unreachWord(unreachMark, "off", ""); !strings.HasPrefix(w, "연결 안 됨 off") {
		t.Errorf("끊김 글: %q", w)
	}
	if reachWord(unreadMark, "busy") != "사건 다시 읽음 busy" || reachWord(unreachMark, "off") != "다시 닿음 off" {
		t.Error("짝 글이 알린 쪽과 다르다")
	}
	// 같은 쪽이 이어지면 다시 안 냄 · 읽기 실패이던 기계가 끊기면 「연결 안 됨」을 한 번 · 읽혔으면 짝
	if d, u, g := unreachStep(told, []string{"busy"}, map[string]string{"busy": "x"}, []string{"busy", "off"}, false); len(d)+len(g) != 0 || strings.Join(u, ",") != "off" {
		t.Errorf("이어짐·다시 닿음: %v %v %v", d, u, g)
	}
	if d, _, _ := unreachStep(told, []string{"busy"}, nil, nil, false); strings.Join(d, ",") != "busy" {
		t.Errorf("읽기 실패 → 끊김은 다시 알림: %v", d)
	}
}

// ② 묵어 버린 이 지휘 몫: 수를 세고 보냄 기록에 남겨 새 판이 이어 세고, 보낼 수 있는 바퀴에 한 줄 보낸 뒤 셈을 비운다
func TestWatchWordsLost(t *testing.T) {
	k := newCwdKit(t)
	if err := os.WriteFile(k.d+"/bin/hc", []byte(cwdFake[:len(cwdFake)-len("esac\nexit 0\n")]+
		"send) printf '%s\\n' \"$3\" >>\"$D/send\"; exit 0 ;;\nesac\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	land := gl(now.Add(-15*time.Hour), "t8", "lane-a", "착지", "abc", "-", "*", "-", "")
	news := gl(now.Add(-14*time.Hour), "t8", "lane-a", "완료", "끝", "-", "*", "-", "")
	blk := gl(now.Add(-30*time.Hour), "t9", "lane-b", "막힘", "사람 손", "-", "*", "-", "")
	e := &ev{ed: k.d + "/st/hc-lane", cur: k.d + "/cur.ca", wto: "ca", wsf: k.d + "/st/hc-lane/sent", win: []string{land, news, blk}}
	k.acoordAt("ca", 100, "")
	k.acoordAt("cb", 200, "")
	if out := e.gate([]string{land, news, blk}); len(out) != 0 {
		t.Fatalf("묵은 것은 그대로 안 보냄: %q", out)
	}
	want := "hc-lane watch: 못 보낸 소식 3건(착지 1 · 막힘 1) — 보내지 못한 채 120분 넘게 묵어 버렸다. 목록은 hc-lane events --since " + events0(blk)
	if got := e.lost.lostText(); got != want {
		t.Fatalf("셈 글:\n got %q\nwant %q", got, want)
	}
	if got := lostTold(e.wsf, "ca").lostText(); got != want {
		t.Fatalf("새 판이 보냄 기록에서 이어 셈: %q", got)
	}
	if lostTold(e.wsf, "cb").n != 0 {
		t.Fatal("다른 지휘 몫과 섞임")
	}
	e.lostSend()
	if b, _ := os.ReadFile(k.d + "/send"); strings.TrimSpace(string(b)) != want {
		t.Fatalf("지휘에게 한 줄: %q", b)
	}
	if e.lost.n != 0 || lostTold(e.wsf, "ca").n != 0 {
		t.Fatal("보낸 뒤 셈이 남음")
	}
	e.lostSend() // 셀 것이 없으면 안 보냄
	if b, _ := os.ReadFile(k.d + "/send"); strings.Count(string(b), "\n") != 1 {
		t.Fatalf("두 번 보냄: %q", b)
	}
}

// ② 감사 atpfniy-c1zuco 중간 1: 앞 대표 ca가 이미 센 사건은 ca가 끝난 뒤 새 커서로 뜬 대표 cb가 다시 세지 않고, 아무도 안 센 사건이라도
// 그 지휘가 생기기 전 것이면 세지 않는다(그 지휘가 못 받은 소식이 아니다)
func TestWatchWordsLostOnce(t *testing.T) {
	k := newCwdKit(t)
	now := time.Now()
	land := gl(now.Add(-20*time.Hour), "t8", "lane-a", "착지", "abc", "-", "*", "-", "")
	sent := k.d + "/st/hc-lane/sent"
	gone := func(a string) {
		for _, p := range []string{k.d + "/get." + a, k.d + "/st/hc-lane/coord." + a} {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	k.acoordAt("ca", 100, "")
	ea := &ev{ed: k.d + "/st/hc-lane", cur: k.d + "/cur.ca", wto: "ca", wsf: sent, win: []string{land}}
	ea.gate([]string{land})
	if ea.lost.n != 1 {
		t.Fatalf("ca가 셈: %+v", ea.lost)
	}
	gone("ca")
	k.acoordAt("cb", 200, "") // 사건 전에 생겼지만 ca가 이미 센 사건
	eb := &ev{ed: k.d + "/st/hc-lane", cur: k.d + "/cur.cb", wto: "cb", wsf: sent, win: []string{land}}
	eb.gate([]string{land})
	if eb.lost.n != 0 || lostTold(sent, "cb").n != 0 {
		t.Fatalf("ca가 센 사건을 cb가 다시 셈: %+v", eb.lost)
	}
	land2 := gl(now.Add(-3*time.Hour), "t9", "lane-c", "착지", "def", "-", "*", "-", "")
	gone("cb")
	k.acoordAt("cc", int(now.Add(-time.Hour).UnixMilli()), "") // 사건 뒤에 생김
	ec := &ev{ed: k.d + "/st/hc-lane", cur: k.d + "/cur.cc", wto: "cc", wsf: sent, win: []string{land2}}
	ec.gate([]string{land2})
	if ec.lost.n != 0 {
		t.Fatalf("생기기 전 사건을 셈: %+v", ec.lost)
	}
	if b, _ := os.ReadFile(k.d + "/st/hc-lane/watch.log"); !strings.Contains(string(b), "안 보냄(묵음") {
		t.Fatalf("버리기·기록 줄은 그대로: %q", b)
	}
}

// events0: 사건 줄의 시각 칸
func events0(l string) string { return strings.SplitN(l, tab, 2)[0] }

// ④ 임대 기계 칸 = 이 기계의 hc 이름(HC_LANE_MACHINE → Tailscale), 「이미 돎」은 그 이름이 이 기계면 이 기계 주소로 주인을 찾는다
func TestWatchWordsLeaseMachine(t *testing.T) {
	t.Setenv("HC_LANE_MACHINE", "box-wsl")
	if h, _ := os.Hostname(); strings.HasPrefix(h, "box-wsl") {
		t.Skip("호스트 이름이 시험 값과 같다")
	}
	on = ""
	if w := leaseWho(); w != "box-wsl" {
		t.Fatalf("leaseWho = %q, want box-wsl", w)
	}
	d := t.TempDir()
	if err := os.WriteFile(d+"/hc", []byte("#!/bin/sh\n[ \"$1\" = get ] && echo \"$2\" >>\""+d+"/got\"\necho '{\"error\":{\"kind\":\"not_found\"}}' >&2\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	leaseHolder("hc-lane lease l1 box-wsl 2026-12-03T00:00:00Z")
	leaseHolder("hc-lane lease l2 far 2026-12-03T00:00:00Z")
	if b, _ := os.ReadFile(d + "/got"); string(b) != "l1\nfar/l2\n" {
		t.Fatalf("주인 찾은 주소: %q", b)
	}
}
