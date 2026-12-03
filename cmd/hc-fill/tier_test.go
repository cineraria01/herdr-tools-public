//go:build !windows

package main

// ht-machine-tier(2026-11-30 — 사용자 「wsl 자원을 첫번째로 쓰도록 … 워커들 1순위」 (팬 소리 큰 기계는) 「워커들이 다 일해서 더이상 워커가 없을때」,
// 방식 「등급 방식으로 하자」 — Slurm 노드 Weight 꼴): 손잡이 tier@<기계>(작을수록 먼저, 없으면 기본 등급). 후보 가운데 가장 앞 등급만
// 먼저 보고 그 안에서는 지금 부하 차례, 앞 등급이 자리 참이면 다음 등급. 앞 등급 기계가 코어당 tier_busy를 넘으면 그 바퀴는 건너뛴다

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/knob"
)

// tierFix: 기계 넷 f(앞)·a·b(기본)·z(뒤 후보) — 모두 자리 3, 연결됨. 손잡이는 시험마다
func tierFix(t *testing.T) (reround func()) {
	t.Helper()
	reround = lpFix(t)
	LOCAL, CONN = "a", []string{"b", "f", "z"}
	confLines = []string{"local a", "machine f 3 -", "machine a 3 -", "machine b 3 -", "machine z 3 -",
		"repo p f /r/f", "repo p a /r/a", "repo p b /r/b", "repo p z /r/z"}
	return reround
}

func tierPlace(t *testing.T, ld map[string]mLoad, only string) string {
	t.Helper()
	LOADS, NOW, dry = ld, nil, true
	defer func() { dry = false }()
	place("l1", "p", DATA+"/brief.md", only, "-", "-", "")
	return strings.Join(NOW, ",")
}

// 코어당 f 0.6 · a·b 0.4(f와 load_band 25% 안 — 비슷함) · z 0.0(a·b보다 띠 넘게 가벼움)
var tierLd = map[string]mLoad{
	"f": {L1: 4.8, Cores: 8, OK: true}, "a": {L1: 3.2, Cores: 8, OK: true},
	"b": {L1: 3.2, Cores: 8, OK: true}, "z": {L1: 0, Cores: 8, OK: true},
}

func tierSet(t *testing.T, reround func(), k, v string) {
	t.Helper()
	if err := knobSet([]string{k, v, "--why", "등급 시험"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	reround()
}

// 손잡이 없음 → 지금과 같음(가장 한가한 z) · 등급 1 f에 자리 남음 → 더 가벼운 기본 등급이 있어도 f
func TestTierFrontFirst(t *testing.T) {
	reround := tierFix(t)
	if got := tierPlace(t, tierLd, "-"); got != "z" {
		t.Fatalf("손잡이 없음: 지금처럼 가장 한가한 z: %q", got)
	}
	tierSet(t, reround, "tier@f", "1")
	for i := 0; i < 2; i++ { // 같은 바퀴 두 번 → 같은 답
		if got := tierPlace(t, tierLd, "-"); got != "f" {
			t.Fatalf("%d번째: 등급 1 f에 자리 남음 → f: %q", i+1, got)
		}
	}
	if !strings.Contains(machAdj("f"), "등급 1") {
		t.Fatalf("기계 줄 조정에 등급: %q", machAdj("f"))
	}
	if strings.Contains(machAdj("a"), "등급") {
		t.Fatalf("기본 등급은 조정 칸에 안 보임: %q", machAdj("a"))
	}
}

// 등급 1 자리 참 → 기본 등급에서 지금 부하 차례(z가 기본 등급이면 z)
func TestTierFrontFullFallsBack(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "tier@f", "1")
	SEATS = []string{"f", "f", "f"}
	if got := tierPlace(t, tierLd, "-"); got != "z" {
		t.Fatalf("f 참 → 기본 등급 부하 차례 z: %q", got)
	}
}

// 마지막 등급 z가 가장 가벼워도 앞 등급(f·a·b)에 후보가 있으면 안 감 · 앞이 모두 자리 참이면 감
func TestTierLastOnlyWhenFrontFull(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "tier@z", "9")
	if got := tierPlace(t, tierLd, "-"); got != "f" {
		t.Fatalf("z 뒤 등급: 기본 등급 f·a·b 가운데 부하 비슷 — 설정 차례 f: %q", got)
	}
	SEATS = []string{"f", "f", "f", "a", "a", "a", "b", "b", "b"}
	if got := tierPlace(t, tierLd, "-"); got != "z" {
		t.Fatalf("앞 등급 모두 자리 참 → z: %q", got)
	}
}

// 등급 1이 과부하 문턱(tier_busy 기본 100%) 넘음 → 그 바퀴는 기본 등급, 까닭 「앞 등급 과부하」 · 다음 바퀴에 내려가면 다시 등급 1
func TestTierFrontBusySkip(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "tier@f", "1")
	hot := map[string]mLoad{"f": {L1: 12, Cores: 8, OK: true}, "a": tierLd["a"], "b": tierLd["b"], "z": tierLd["z"]} // f 1.5
	if got := tierPlace(t, hot, "-"); got != "z" || MWHY["f"] != "앞 등급 과부하" {
		t.Fatalf("f 과부하 → 기본 등급 z: %q 까닭 %q", got, MWHY["f"])
	}
	if got := tierPlace(t, tierLd, "-"); got != "f" {
		t.Fatalf("다음 바퀴 f 0.6 → 다시 f: %q", got)
	}
	// 부하 모름은 과부하가 아니다
	unk := map[string]mLoad{"a": tierLd["a"], "b": tierLd["b"], "z": tierLd["z"]}
	if got := tierPlace(t, unk, "-"); got != "f" {
		t.Fatalf("f 부하 모름 → 과부하 아님 f: %q", got)
	}
	// tier_busy 0이면 안전판 끔
	tierSet(t, reround, "tier_busy", "0")
	if got := tierPlace(t, hot, "-"); got != "f" {
		t.Fatalf("tier_busy 0: 과부하여도 f: %q", got)
	}
}

// --only <마지막 등급 기계> 한 대 지목 → 바로 띄움 · --only로 고른 기계들 안에서도 등급
func TestTierOnly(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "tier@z", "9")
	if got := tierPlace(t, tierLd, "z"); got != "z" {
		t.Fatalf("--only z: z에: %q", got)
	}
	tierSet(t, reround, "tier@b", "1")
	if got := tierPlace(t, tierLd, "a,b"); got != "b" {
		t.Fatalf("--only a,b · b 등급 1: b: %q", got)
	}
}

// 모두 바쁨 관문(load_busy)은 등급과 상관없이 모든 후보를 보고, 굶음 막기는 후보가 있는 가장 앞 등급 안에서 가장 덜 바쁜 기계 —
// 더 덜 바쁜 맨 뒤 등급으로 건너뛰지 않는다(지휘 t3yx 11-30 ③). 앞 등급이 자리 참이면 다음 등급 안에서
func TestTierAllBusyStarve(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "tier@f", "1")
	tierSet(t, reround, "tier@z", "9")
	ld := map[string]mLoad{"f": {L1: 40, Cores: 10, OK: true}, "a": {L1: 36, Cores: 10, OK: true},
		"b": {L1: 34, Cores: 10, OK: true}, "z": {L1: 31, Cores: 10, OK: true}} // 모두 3.0 넘음 — z가 가장 덜, 그다음 b
	if got := tierPlace(t, ld, "-"); got != "" || MWHY["f"] != "모두 바쁨" {
		t.Fatalf("모두 바쁨: 안 띄움: %q 까닭 %q", got, MWHY["f"])
	}
	PADDED = time.Now().Add(-40 * time.Minute).Format("2006-01-02T15:04")
	if got := tierPlace(t, ld, "-"); got != "f" {
		t.Fatalf("굶음 막기: 후보가 있는 가장 앞 등급(f뿐) 안에서 — 맨 뒤 z로 건너뛰지 않음: %q", got)
	}
	SEATS = []string{"f", "f", "f"}
	if got := tierPlace(t, ld, "-"); got != "b" {
		t.Fatalf("굶음 막기: f 참 → 기본 등급(a·b) 안에서 가장 덜 바쁜 b: %q", got)
	}
	SEATS = []string{"f", "f", "f", "a", "a", "a", "b", "b", "b"}
	if got := tierPlace(t, ld, "-"); got != "z" {
		t.Fatalf("굶음 막기: 앞이 모두 참 → z: %q", got)
	}
	// 손잡이 없음(한 등급) → 지금처럼 모든 후보 가운데 가장 덜 바쁜 z
	SEATS = nil
	tierSet(t, reround, "tier@f", "5")
	tierSet(t, reround, "tier@z", "5")
	if got := tierPlace(t, ld, "-"); got != "z" {
		t.Fatalf("한 등급: 가장 덜 바쁜 z: %q", got)
	}
}

// 등급 넷(1·5·7·9 — 앞·기본·뒤·맨 뒤)이 차례로 넘어감(지휘 t3yx 11-30 ①): 앞 참 → 기본, 기본도 참 → 뒤, 뒤도 참 → 맨 뒤.
// 중간 등급 기계가 과부하면 그 기계만 건너뜀(그 앞뒤 등급 차례는 그대로)
func TestTierFourSteps(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "tier@f", "1") // a는 기본 5
	tierSet(t, reround, "tier@b", "7")
	tierSet(t, reround, "tier@z", "9")
	for _, c := range []struct {
		seats []string
		want  string
	}{
		{nil, "f"},
		{[]string{"f", "f", "f"}, "a"},
		{[]string{"f", "f", "f", "a", "a", "a"}, "b"},
		{[]string{"f", "f", "f", "a", "a", "a", "b", "b", "b"}, "z"},
	} {
		SEATS = c.seats
		if got := tierPlace(t, tierLd, "-"); got != c.want {
			t.Fatalf("자리 참 %v: %s에 떠야: %q", c.seats, c.want, got)
		}
	}
	hot := func(m string) map[string]mLoad { // m만 코어당 1.5(tier_busy 1.00 넘음)
		ld := map[string]mLoad{}
		for k, v := range tierLd {
			ld[k] = v
		}
		ld[m] = mLoad{L1: 12, Cores: 8, OK: true}
		return ld
	}
	SEATS = []string{"f", "f", "f"}
	if got := tierPlace(t, hot("a"), "-"); got != "b" || MWHY["a"] != "앞 등급 과부하" {
		t.Fatalf("f 참 · 기본 a 과부하 → a만 건너뛰고 뒤 b: %q 까닭 %q", got, MWHY["a"])
	}
	SEATS = []string{"f", "f", "f", "a", "a", "a"}
	if got := tierPlace(t, hot("b"), "-"); got != "z" || MWHY["b"] != "앞 등급 과부하" {
		t.Fatalf("f·a 참 · 뒤 b 과부하 → 맨 뒤 z: %q 까닭 %q", got, MWHY["b"])
	}
	SEATS = nil
	if got := tierPlace(t, hot("a"), "-"); got != "f" {
		t.Fatalf("자리 남는 앞 f가 그대로 먼저(중간 과부하는 무관): %q", got)
	}
}

// 지목만(pinned_only@)이 먼저 거르고 남은 후보에 등급 — 맨 뒤 등급 기계에 지목만이 걸려 있으면 앞이 모두 참이어도 안 감, 지목하면 감
func TestTierPinnedOnly(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "tier@z", "9")
	tierSet(t, reround, "pinned_only@z", "1")
	SEATS = []string{"f", "f", "f", "a", "a", "a", "b", "b", "b"}
	if got := tierPlace(t, tierLd, "-"); got != "" || MWHY["z"] != "지목만" {
		t.Fatalf("지목만 z: 앞이 모두 참이어도 일반 레인은 기다림: %q 까닭 %q", got, MWHY["z"])
	}
	if got := tierPlace(t, tierLd, "z"); got != "z" {
		t.Fatalf("--only z 지목: z: %q", got)
	}
	tierSet(t, reround, "pinned_only@z", "0") // 지휘가 지목만을 풀고 등급으로 — 앞이 모두 참일 때만 z
	if got := tierPlace(t, tierLd, "-"); got != "z" {
		t.Fatalf("지목만 풂 · 앞 모두 참 → z: %q", got)
	}
	SEATS = nil
	if got := tierPlace(t, tierLd, "-"); got != "f" {
		t.Fatalf("지목만 풂 · 앞 자리 남음 → z 아님(f): %q", got)
	}
}

// 자동 감사 줄은 등급을 안 탄다(부하 차례도 안 탐 — 그 레인의 기계)
func TestTierAudit(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "tier@f", "9")
	AK = "audit=l0"
	t.Cleanup(func() { AK = "-" })
	if got := tierPlace(t, tierLd, "-"); got != "f" {
		t.Fatalf("감사: 등급 9여도 설정 차례 f: %q", got)
	}
	AK = "-"
	if got := tierPlace(t, tierLd, "-"); got != "z" {
		t.Fatalf("보통 레인: f 뒤 등급 → 기본 등급 부하 차례 z: %q", got)
	}
}

// 가벼운 일만 기계(light_only@)와 등급(지휘 t3yx 11-30 「등급이 먼저, 그 등급 안에서 light_only 규칙 그대로」): 가벼운 일만 a는 기본 등급.
// 앞 등급 f에 자리가 있으면(과부하 아님) 가벼운 레인도 f · f 참이면 기본 등급 안에서 a를 앞으로(b·z가 더 가벼워도) · 보통 레인은 a에 안 감
func TestTierLight(t *testing.T) {
	reround := tierFix(t)
	t.Cleanup(func() { LIGHT, LIGHTWHY = false, "" })
	tierSet(t, reround, "light_only@a", "1")
	LIGHT = true
	if got := tierPlace(t, tierLd, "-"); got != "a" {
		t.Fatalf("등급 없음: 지금처럼 가벼운 레인은 가벼운 일만 a 먼저: %q", got)
	}
	tierSet(t, reround, "tier@f", "1")
	if got := tierPlace(t, tierLd, "-"); got != "f" {
		t.Fatalf("앞 등급 f 자리 남음: 가벼운 레인도 f: %q", got)
	}
	hot := map[string]mLoad{"f": {L1: 12, Cores: 8, OK: true}, "a": tierLd["a"], "b": tierLd["b"], "z": tierLd["z"]}
	if got := tierPlace(t, hot, "-"); got != "a" {
		t.Fatalf("앞 등급 f 과부하: 기본 등급 안에서 가벼운 일만 a: %q", got)
	}
	SEATS = []string{"f", "f", "f"}
	if got := tierPlace(t, tierLd, "-"); got != "a" {
		t.Fatalf("f 참: 기본 등급 안에서 가벼운 일만 a를 앞으로(z가 더 가벼워도): %q", got)
	}
	LIGHT = false
	if got := tierPlace(t, tierLd, "-"); got != "z" || MWHY["a"] != "가벼운 일만" {
		t.Fatalf("보통 레인: a에 안 감 — 기본 등급 부하 차례 z: %q 까닭 %q", got, MWHY["a"])
	}
}

// ht-steer-even-round: 같은 등급·부하 비슷한 기계 넷 — 한 바퀴에 레인 셋이면 한 대에 하나씩(고치기 전: 셋 모두 설정 차례 첫 f),
// 레인 여섯이면 넷에 하나씩 뒤 앞 둘에 하나 더. 등급이 다르면 등급이 먼저(쓴 자리가 많아도 앞 등급 f에 자리가 남으면 f)
func TestTierEvenRound(t *testing.T) {
	reround := tierFix(t)
	ld := map[string]mLoad{"f": {L1: 1.6, Cores: 8, OK: true}, "a": {L1: 2.16, Cores: 8, OK: true},
		"b": {L1: 1.68, Cores: 8, OK: true}, "z": {L1: 1.76, Cores: 8, OK: true}} // 0.20·0.27·0.21·0.22
	round := func(n int) string {
		LOADS, NOW, dry = ld, nil, true
		defer func() { dry = false }()
		for i := 1; i <= n; i++ {
			place(fmt.Sprintf("l%d", i), "p", DATA+"/brief.md", "-", "-", "-", "")
		}
		return strings.Join(NOW, ",")
	}
	if got := round(3); got != "f,a,b" {
		t.Fatalf("한 바퀴 레인 셋: 한 대에 하나씩 f,a,b: %q", got)
	}
	if got := round(6); got != "f,a,b,z,f,a" {
		t.Fatalf("한 바퀴 레인 여섯: %q", got)
	}
	tierSet(t, reround, "tier@f", "1")
	if got := round(3); got != "f,f,f" {
		t.Fatalf("등급 1 f(자리 3): 등급이 먼저 — 셋 모두 f: %q", got)
	}
}

// 순수 함수: 같은 등급 안의 차례는 loadOrder 그대로 · 등급이 모두 같으면 loadOrder와 같다 · 과부하 앞 등급은 뒤로(모두 과부하면 등급 차례)
func TestTierOrder(t *testing.T) {
	ms := lsMs("f", "a", "b", "z")
	ld := map[string]mLoad{"f": {L1: 4.8, Cores: 8, OK: true}, "a": {L1: 2, Cores: 8, OK: true},
		"b": {L1: 0.8, Cores: 8, OK: true}, "z": {L1: 0, Cores: 8, OK: true}}
	same := func(string) int { return tierDef }
	hot := map[string]mLoad{"f": {L1: 12, Cores: 8, OK: true}, "a": {L1: 4, Cores: 8, OK: true},
		"b": {L1: 0.8, Cores: 8, OK: true}, "z": {L1: 0, Cores: 8, OK: true}}
	for _, l := range []map[string]mLoad{ld, hot, nil} { // 등급이 모두 같으면 과부하가 있어도 loadOrder 그대로(건너뛸 다음 등급이 없다)
		got, skip := tierOrder(ms, l, 0.1, 1, same)
		if lsNames(got) != lsNames(loadOrder(ms, l, 0.1)) || skip != nil {
			t.Fatalf("등급 같음: %s skip %v, loadOrder %s", lsNames(got), skip, lsNames(loadOrder(ms, l, 0.1)))
		}
	}
	tr := map[string]int{"f": 1, "a": 1, "b": 5, "z": 9}
	tf := func(m string) int { return tr[m] }
	if got, skip := tierOrder(ms, ld, 0.1, 1, tf); lsNames(got) != "a,f,b,z" || skip != nil {
		t.Fatalf("등급 1 안 부하 차례 a(0.25),f(0.6) → b → z: %s skip %v", lsNames(got), skip)
	}
	if got, skip := tierOrder(ms, hot, 0.1, 1, tf); lsNames(got) != "a,b,z,f" || strings.Join(skip, ",") != "f" {
		t.Fatalf("f 과부하 → 맨 뒤: %s skip %v", lsNames(got), skip)
	}
	if got, skip := tierOrder(ms, hot, 0.1, 0, tf); lsNames(got) != "a,f,b,z" || skip != nil {
		t.Fatalf("tbusy 0 → 안전판 끔: %s skip %v", lsNames(got), skip)
	}
	allHot := map[string]mLoad{"f": {L1: 12, Cores: 8, OK: true}, "z": {L1: 16, Cores: 8, OK: true}}
	if got, skip := tierOrder(lsMs("z", "f"), allHot, 0.1, 1, tf); lsNames(got) != "f,z" || skip != nil {
		t.Fatalf("모두 과부하 → 등급 차례 f,z, 건너뜀 없음: %s skip %v", lsNames(got), skip)
	}
}

// 같은 등급에서 과부하(load_busy 초과)로 뒤로 밀린 light_only 기계가 한가한 기계 앞으로 튀어나오지 않아야 한다
func TestTierLightHotNoJump(t *testing.T) {
	reround := tierFix(t)
	t.Cleanup(func() { LIGHT, LIGHTWHY = false, "" })
	tierSet(t, reround, "light_only@a", "1")
	LIGHT = true
	hotA := map[string]mLoad{
		"f": tierLd["f"], "a": {L1: 28, Cores: 8, OK: true}, // a만 코어당 3.5(load_busy 3.0 넘음)
		"b": tierLd["b"], "z": tierLd["z"],
	}
	if got := tierPlace(t, hotA, "-"); got != "z" {
		t.Fatalf("같은 등급 과부하 light_only a는 한가한 z 앞으로 오면 안 됨: %q", got)
	}
}

// 설정 파일의 다른 등급을 실행 중 손잡이로 기본 등급(5)으로 덮거나 기한부로 5를 두면 조정 글·태그에 남아야 한다
func TestTierAdjDefaultOverride(t *testing.T) {
	reround := tierFix(t)
	if err := os.MkdirAll(filepath.Dir(knob.ConfPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(knob.ConfPath(), []byte("tier@f 0 # 설정\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reround()
	tierSet(t, reround, "tier@f", "5")
	tags, full := machAdjTags("f")
	if !has(tags, "등급 5") || !strings.Contains(full, "등급 5(") {
		t.Fatalf("설정 파일 0을 5로 덮음 → 태그·설명에 등급 5가 남아야: tags=%v full=%q", tags, full)
	}
	if err := knobSet([]string{"tier@a", "5", "--for", "30", "--why", "임시 기본"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	reround()
	tags, full = machAdjTags("a")
	if !has(tags, "등급 5") || !strings.Contains(full, "까지") {
		t.Fatalf("기한부 기본 등급 5 → 태그·기한이 남아야: tags=%v full=%q", tags, full)
	}
	tierSet(t, reround, "tier@b", "5")
	if tags, _ := machAdjTags("b"); has(tags, "등급 5") {
		t.Fatalf("설정 없고 무기한 기본 5는 평소처럼 숨김: %v", tags)
	}
}

// loadGate 굶음 막기: 부하 모름(OK=false)인 과부하 기계가 부하를 아는 기계보다 Per()==0으로 우선되면 안 된다
func TestLoadGateUnknownLoadNotBest(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "seat_flex@f", "1")
	tierSet(t, reround, "seat_flex_hold", "0")
	oldSys := SYSONLY
	SYSONLY = map[string]sysM{"f": {Got: true, CPU: 95}}
	t.Cleanup(func() { SYSONLY = oldSys })
	ld := map[string]mLoad{"f": {OK: false}, "a": {L1: 40, Cores: 10, OK: true}}
	g, why := loadGate(lsMs("f", "a"), ld, 3.0, 40*time.Minute, 30*time.Minute)
	if len(g) != 1 || g[0].Name != "a" || why == "" {
		t.Fatalf("부하를 아는 a를 골라야(f는 OK=false): got=%v why=%q", lsNames(g), why)
	}
}
