//go:build !windows

package main

// ht-pinned-only(2026-11-29): 지목된 레인만 받는 기계(pinned_only@<기계> 1 — 쿠버네티스 제어 노드의 taint·toleration 꼴).
// 켜면 그 기계는 그 기계를 지목한 레인만 새로 받는다. 지목 = ① 줄의 --only가 그 기계를 적었다 ② 그 줄의 정적 후보(능력·repo·무게)에
// 조정 안 걸린 기계가 하나도 없다. 감사·떠 있는 레인·같은 기계 이어 띄우기(revive)는 그대로

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func poSet(t *testing.T, reround func(), k, m, v string) {
	t.Helper()
	if err := knobSet([]string{k + m, v, "--why", "지휘 기계"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	reround()
}

func poPlace(t *testing.T, ld map[string]mLoad, only string) string {
	t.Helper()
	LOADS, NOW, dry = ld, nil, true
	defer func() { dry = false }()
	place("l1", "p", DATA+"/brief.md", only, "-", "-", "")
	return strings.Join(NOW, ",")
}

// b가 훨씬 한가하다 — 부하 셈은 b를 먼저 고른다(⑤ 그래도 일반 레인은 b에 안 감)
var poIdleB = map[string]mLoad{"a": {L1: 20, Cores: 12, OK: true}, "b": {L1: 1.2, Cores: 8, OK: true}}

// ⑩ 끔 → 지금 동작 · ① 일반 레인 → 안 감(a 참이면 기다림) · ⑤ 부하 · ② --only 지목 · 두 번째 실행 같은 답 · 바퀴 사이 바꿈 → 다음 바퀴부터
func TestPinnedOnlyPlace(t *testing.T) {
	reround := lpFix(t)
	if got := poPlace(t, poIdleB, "-"); got != "b" {
		t.Fatalf("손잡이 없음: 부하 낮은 b: %q", got)
	}
	poSet(t, reround, "pinned_only@", "b", "0")
	if got := poPlace(t, poIdleB, "-"); got != "b" {
		t.Fatalf("pinned_only@b 0: 지금과 같음 b: %q", got)
	}
	poSet(t, reround, "pinned_only@", "b", "1")
	for i := 0; i < 2; i++ { // 같은 바퀴 두 번 → 같은 답
		if got := poPlace(t, poIdleB, "-"); got != "a" || MWHY["b"] != "지목만" {
			t.Fatalf("%d번째: 일반 레인은 b가 한가해도 a: %q 까닭 %q", i+1, got, MWHY["b"])
		}
	}
	SEATS = []string{"a", "a", "a"} // a 참 → b 비었어도 기다림
	if got := poPlace(t, poIdleB, "-"); got != "" {
		t.Fatalf("a 참: 일반 레인은 기다려야: %q", got)
	}
	if got := poPlace(t, poIdleB, "b"); got != "b" {
		t.Fatalf("--only b 지목: b에 떠야: %q", got)
	}
	if got := poPlace(t, poIdleB, "a,b"); got != "b" {
		t.Fatalf("--only a,b(b를 적음) · a 참: b에 떠야: %q", got)
	}
	poSet(t, reround, "pinned_only@", "b", "0") // 바퀴 사이에 끔 → 다음 바퀴부터 지금 동작
	if got := poPlace(t, poIdleB, "-"); got != "b" {
		t.Fatalf("다시 끔: b: %q", got)
	}
	poSet(t, reround, "pinned_only@", "b", "1")
	if !strings.Contains(machAdj("b"), "지목만") {
		t.Fatalf("기계 줄 조정: %q", machAdj("b"))
	}
}

// ⑥ load_starve를 넘긴 일반 레인도 b로 안 감
func TestPinnedOnlyStarve(t *testing.T) {
	reround := lpFix(t)
	poSet(t, reround, "pinned_only@", "b", "1")
	ld := map[string]mLoad{"a": {L1: 40, Cores: 12, OK: true}, "b": {L1: 30, Cores: 10, OK: true}} // 둘 다 바쁨, b가 덜
	PADDED = time.Now().Add(-40 * time.Minute).Format("2006-01-02T15:04")
	if got := poPlace(t, ld, "-"); got == "b" || strings.Contains(got, "b") {
		t.Fatalf("굶은 일반 레인도 b에 안 간다: %q", got)
	}
}

// ③ 능력이 b에만 → 뜸 · ④ 능력을 조정 안 걸린 c도 가짐 → c(c 참이면 기다림)
func TestPinnedOnlyNeed(t *testing.T) {
	reround := lpFix(t)
	t.Cleanup(func() { NEED = "" })
	CONN = []string{"b", "c"}
	confLines = append(confLines, "machine c 3 -", "repo p c /r/c", "machine-has b gpu")
	poSet(t, reround, "pinned_only@", "b", "1")
	ld := map[string]mLoad{"a": {L1: 1, Cores: 12, OK: true}, "b": {L1: 1, Cores: 8, OK: true}, "c": {L1: 9, Cores: 8, OK: true}}
	NEED = "gpu"
	if got := poPlace(t, ld, "-"); got != "b" {
		t.Fatalf("능력이 b에만: b에 떠야: %q", got)
	}
	confLines = append(confLines, "machine-has c gpu")
	reround()
	if got := poPlace(t, ld, "-"); got != "c" {
		t.Fatalf("능력을 c도 가짐: c(부하 높아도): %q", got)
	}
	SEATS = []string{"c", "c", "c"}
	if got := poPlace(t, ld, "-"); got != "" {
		t.Fatalf("c 참: 기다림: %q", got)
	}
}

// ⑦ b 레인의 감사 → b(a가 참이어도 · 손잡이와 무관)
func TestPinnedOnlyAudit(t *testing.T) {
	reround := lpFix(t)
	poSet(t, reround, "pinned_only@", "b", "1")
	AK = "audit=l0"
	t.Cleanup(func() { AK = "-" })
	SEATS = []string{"a", "a", "a"}
	if got := poPlace(t, poIdleB, "-"); got != "b" {
		t.Fatalf("감사는 b에: %q", got)
	}
}

// ⑨ 다른 조정과 함께 — 지목한 레인(--only b)이 뜨는가
func TestPinnedOnlyWithOthers(t *testing.T) {
	t.Cleanup(func() { LIGHT, LIGHTWHY = false, "" })
	for _, c := range []struct {
		knob, val string
		light     bool
		want      string
	}{
		{"pause@", "1", false, ""},       // 멈춤이 앞선다 — 지목해도 못 뜸
		{"seats@", "0", false, ""},       // 자리 0 — 못 뜸
		{"seats@", "2", false, "b"},      // 자리만 줄임 — 뜸
		{"light_only@", "1", false, ""},  // 가벼운 일만 — 보통 레인은 지목해도 못 뜸
		{"light_only@", "1", true, "b"},  // 가벼운 레인 지목 — 뜸
		{"light_only@", "0", false, "b"}, // 끈 손잡이 — 지목만 남음
	} {
		reround := lpFix(t)
		poSet(t, reround, "pinned_only@", "b", "1")
		poSet(t, reround, c.knob, "b", c.val)
		LIGHT = c.light
		if got := poPlace(t, poIdleB, "b"); got != c.want {
			t.Errorf("%s%s=%s 가벼움 %v: %q, 원하는 값 %q", c.knob, "b", c.val, c.light, got, c.want)
		}
	}
}

// 외부 가정: 범위 밖 값은 거절, 설정 파일의 엉뚱한 값은 끔
func TestPinnedOnlyBadValue(t *testing.T) {
	knobFix(t)
	if err := knobSet([]string{"pinned_only@b", "2", "--why", "x"}, time.Now()); err == nil {
		t.Fatal("범위 밖 값 2를 받았다")
	}
}

// hc-fill machine <기계> --pinned-only|--all-lanes(--why 꼭) · 기계 줄 「조정」 · 설정 파일 값(1은 켬, 범위 밖 2는 버리고 끔) · --all-lanes가 설정 파일 1을 덮는다
func TestPinnedOnlyMachineCmd(t *testing.T) {
	k := newFillKit(t)
	adj := func() string {
		out, se, rc := k.run(t, "machine")
		if rc != 0 {
			t.Fatalf("machine: %d %q", rc, se)
		}
		return out
	}
	if _, _, rc := k.run(t, "machine", "box", "--pinned-only"); rc == 0 {
		t.Fatal("--why 없이 받았다")
	}
	if _, se, rc := k.run(t, "machine", "box", "--pinned-only", "--why", "지휘 기계"); rc != 0 {
		t.Fatalf("--pinned-only: %d %q", rc, se)
	}
	if o := adj(); !strings.Contains(o, "조정 지목만(") || !strings.Contains(o, "지휘 기계") {
		t.Fatalf("기계 줄에 지목만: %q", o)
	}
	if _, se, rc := k.run(t, "machine", "box", "--all-lanes", "--why", "다시 일반"); rc != 0 {
		t.Fatalf("--all-lanes: %d %q", rc, se)
	}
	if o := adj(); strings.Contains(o, "지목만") {
		t.Fatalf("끈 뒤 지목만이 남음: %q", o)
	}
	if _, se, rc := k.run(t, "knob", "unset", "pinned_only@box"); rc != 0 {
		t.Fatalf("unset: %d %q", rc, se)
	}
	for _, v := range []string{"2", "1"} { // 차례 고정 — 끝에 1이 남아 아래 --all-lanes가 덮는지 본다
		want := v == "1"
		if err := os.WriteFile(k.home+"/conf/knobs.tsv", []byte("pinned_only@box "+v+" # 설정\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(adj(), "지목만"); got != want {
			t.Fatalf("설정 파일 값 %s: 지목만 %v", v, got)
		}
	}
	if _, se, rc := k.run(t, "machine", "box", "--all-lanes", "--why", "잠깐 일반"); rc != 0 {
		t.Fatalf("--all-lanes: %d %q", rc, se)
	}
	if o := adj(); strings.Contains(o, "지목만") {
		t.Fatalf("--all-lanes(0)가 설정 파일 1을 덮어야: %q", o)
	}
}

// ⑧ 그 기계에서 돌던 줄(작업 트리가 거기)을 이어 띄우기 — 손잡이와 무관하게 지금대로
func TestPinnedOnlyRevive(t *testing.T) {
	k := rvFx(t)
	confLines = append(confLines, "machine m 3 -")
	knobOnce, knobES = sync.Once{}, nil
	t.Cleanup(func() { knobOnce, knobES = sync.Once{}, nil })
	if err := knobSet([]string{"pinned_only@m", "1", "--why", "지휘 기계"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	knobOnce, knobES = sync.Once{}, nil
	if !machPinned("m") {
		t.Fatal("손잡이가 안 켜졌다 — 시험이 헛돈다")
	}
	if rc, line := reviveRow("w1", "명령"); rc != rvDone || k.launches() != 1 {
		t.Fatalf("이어 띄움이어야: %d %q", rc, line)
	}
}

// advise·ls: 일반 대기 줄의 띄울 곳에 b가 없다, 지목한 줄에는 있다
func TestPinnedOnlyAdviseWait(t *testing.T) {
	reround := lpFix(t)
	poSet(t, reround, "pinned_only@", "b", "1")
	code := wtBrief(t, "파일: cmd/a.go\n")
	if w := adviseWait(pad16("l9", "p", code, "-", "-", "wait"), time.Now()); strings.Join(w.Can, ",") != "a" {
		t.Fatalf("일반 줄: Can %v", w.Can)
	}
	if w := adviseWait(pad16("l8", "p", code, "-", "b", "wait"), time.Now()); strings.Join(w.Can, ",") != "b" {
		t.Fatalf("--only b 줄: Can %v", w.Can)
	}
	// ls 비고: 일반 줄은 「지목만 빼고 b」, 지목한 줄은 없음
	if n := pinWaitNote(pad16("l9", "p", code, "-", "-", "wait")); n != "지목만 빼고 b" {
		t.Fatalf("일반 줄 ls 비고: %q", n)
	}
	if n := pinWaitNote(pad16("l8", "p", code, "-", "b", "wait")); n != "" {
		t.Fatalf("지목한 줄 ls 비고: %q", n)
	}
}
