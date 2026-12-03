//go:build !windows

package main

// ht-busy-one-sheet(2026-12-03 — 사용자 「쉬는중이라고 나오면서 90% … 맞지 않지 않나?」 → 「위와 비슷한 부분들 모두 조사후 수정」): 기계마다 한 장(sheetOf)과
// 바쁨 판정 하나(busy.Busy). 배치(같은 등급 안 차례·등급 건너뜀·모두 바쁨·부하 여유·빈 자리 글)가 그것만 본다. 가짜 상태·가짜 ps로만 — 부하 재현 없음

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"herdr-tools/internal/busy"
)

// 오늘 02:13 재현: 같은 등급에 mini-m4 같은 기계 a(레인 1 + 병합 검증 1 — 검증 둘, 코어당 2.07)와 검증 없는 b(레인 1, 코어당 1.90 — 띠 안).
// 고치기 전에는 부하가 비슷하고 쓴 자리가 같아 설정 차례 앞 a를 골랐다 → 검증이 도는 a는 같은 등급 안에서 뒤로, b를 고른다
func TestBusySheet0213SameTier(t *testing.T) {
	reround := tierFix(t)
	tierSet(t, reround, "tier_busy", "300") // 그때 값(12-01 지휘) — 기본 100이면 둘 다 「바쁨」
	SEATS = []string{"a", "b"}
	ld := map[string]mLoad{
		"a": {L1: 20.7, Cores: 10, OK: true, Ver: 2, VerOK: true, Gates: 1, GatesOK: true},
		"b": {L1: 22.8, Cores: 12, OK: true, VerOK: true, GatesOK: true},
	}
	if got := tierPlace(t, ld, "a,b"); got != "b" {
		t.Fatalf("검증 둘이 도는 a 대신 같은 등급의 검증 없는 b: %q", got)
	}
	if lv, why := busyLv("a", ld["a"], 3); lv != busy.Verifying || why != "검증 2(레인 1 · 병합 1)" {
		t.Fatalf("a 단계: %v %q", lv, why)
	}
	// 그런 기계만 남으면(같은 등급에 검증 없는 기계가 없음) 다음 등급으로 넘기지는 않는다 — 검증 하나로 맨 뒤 등급까지 밀리던 12-01
	ld["b"] = mLoad{L1: 2, Cores: 12, OK: true, VerOK: true}
	tierSet(t, reround, "tier@b", "7")
	if got := tierPlace(t, ld, "a,b"); got != "a" {
		t.Fatalf("등급 5에 검증 중 a뿐 → 그래도 a(등급 7 b로 안 넘김): %q", got)
	}
}

// 못 잰 기계는 한가함으로 안 친다(J-5): 설정 차례 앞 a가 부하 모름, b는 잰 한가함 → b. 고치기 전에는 모름이 설정 차례 자리를 지켜 a였다
func TestBusySheetUnknownNotIdle(t *testing.T) {
	tierFix(t)
	ld := map[string]mLoad{"b": {L1: 1, Cores: 8, OK: true, VerOK: true, GatesOK: true}}
	if got := tierPlace(t, ld, "a,b"); got != "b" {
		t.Fatalf("부하 모름 a보다 잰 한가함 b: %q", got)
	}
	if lv, why := busyLv("a", mLoad{}, 1); lv != busy.Unknown || why != "부하 모름" {
		t.Fatalf("a 단계: %v %q", lv, why)
	}
}

// WSL 바탕 PC CPU가 높으면 그 WSL이 바쁨(부하 여유 넘침과 같은 이어짐) — 이 기계 CPU는 10%. 바탕 기계 줄은 load.tsv(→ 상태 한 장·웹)에 없다
func TestBusySheetWSLHostCPU(t *testing.T) {
	s := sfSetup(t, "5", "4", []string{"seat_flex@here=1"})
	t.Cleanup(func() { HOSTNOW = nil })
	sfLanes(s, 1)
	for _, i := range []int{0, 2, 3} {
		s.at(i)
		s.measure("here", 10, 0.4, 20)
		HOSTNOW = map[string]hostM{"here": {Got: true, CPU: 95, DiskF: 40 * gib, At: s.clk}}
		s.turn()
	}
	s.measure("here", 10, 0.4, 20)
	HOSTNOW = map[string]hostM{"here": {Got: true, CPU: 95, DiskF: 40 * gib, At: s.clk}}
	if h := flexHot("here"); h != "부하 높음 바탕 PC CPU 95%" {
		t.Fatalf("바탕 PC CPU 95%% 3분 → 바쁨: %q", h)
	}
	sh := sheetOf("here", LOADS["here"], loadRecs(), hostRecs(), s.clk)
	if !sh.Host || sh.HostCPU != 95 || sh.HostDiskF != 40*gib {
		t.Fatalf("한 장에 바탕 PC: %+v", sh)
	}
	b, err := os.ReadFile(DATA + "/load.tsv")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if !strings.HasPrefix(l, "here\t") {
			t.Fatalf("load.tsv에 기계 here 말고 줄(바탕 기계?): %q", l)
		}
	}
	HOSTNOW = map[string]hostM{"here": {Got: true, CPU: 20, DiskF: 40 * gib, At: s.clk}}
	if h := flexHot("here"); h != "" {
		t.Fatalf("바탕 PC CPU 20%% → 바쁨 아님: %q", h)
	}
}

// 바탕 PC 조각(hostSnip): 가짜 /proc(커널 이름 microsoft)·가짜 powershell.exe → 「hostsys …」 한 줄 → hostParse. WSL 아니면 줄 없음
func TestBusySheetHostSnip(t *testing.T) {
	d := t.TempDir()
	if err := os.MkdirAll(d+"/proc/sys/kernel", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d+"/powershell.exe", []byte("#!/bin/sh\necho 'sys 100 95.0 1000 500 2000 800'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(rel string) string {
		if err := os.WriteFile(d+"/proc/sys/kernel/osrelease", []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
		c := exec.Command("sh", "-c", sysOnlySnip)
		c.Env = append(os.Environ(), "HC_FILL_SYS_ROOT="+d, "PATH="+d+":"+os.Getenv("PATH"))
		out, _ := c.Output()
		return string(out)
	}
	out := run("6.18.58.1-microsoft-standard-WSL2\n")
	if h := hostParse(out, 7); !h.Got || h.CPU != 95 || h.DiskF != 800 || h.At != 7 {
		t.Fatalf("WSL → 바탕 PC 수치: %+v\n%s", h, out)
	}
	if h := hostParse(run("25.1.0\n"), 7); h.Got {
		t.Fatalf("WSL 아님 → 바탕 줄 없음: %+v", h)
	}
	if h := hostParse("hostsys - - - - - -\n", 7); !h.Got || h.CPU != -1 || h.DiskF != -1 {
		t.Fatalf("못 잼 → 바탕은 있고 값은 모름: %+v", h)
	}
}

// 같은 입력 → 같은 출력: 병합기 --spec-idle이 내는 줄(busy.FromPS → String)을 대기열 부하 조각 읽기(loadParse)가 같은 값으로 읽는다
func TestBusySheetSameProbe(t *testing.T) {
	ps := "10 1 /u/.local/bin/hc-merger --spec-verify abc main\n30 1 bash .claude/herdr-verify.sh\n"
	p := busy.FromPS(ps, 999, 20.7, 10)
	l := loadParse("load 20.70 10\n" + p.String() + "\n")
	q, ok := busy.ParseProbe(p.String())
	if !ok || !l.VerOK || l.Ver != q.Ver || l.Gates != q.Gates || l.GatesOK != q.GatesKnown || l.Ver != 2 || l.Gates != 1 {
		t.Fatalf("대기열 %+v · 병합기 %+v", l, q)
	}
	sh := sheetOf("x", l, nil, nil, 1)
	if sh.VerLane != 1 || sh.VerMerge != 1 || !sh.VerOK {
		t.Fatalf("한 장 갈래: %+v", sh)
	}
}

// J-13: 레인상한이 쉬는 제출된 레인(이 실행의 마지막 사건이 제출 — 검증은 병합기 기계에서)을 안 센다. 실제 반송은 병합기 터미널 주소·병합기 실행의
// 막힘 사건 + 레인 터미널로 맡김 글(relandSend)이라 레인의 마지막 사건은 「제출」 그대로다 — 레인이 다시 일하면(working) 센다(감사 atpfnua-jsks16 중간 1)
func TestBusySheetSubmittedNotLaneCap(t *testing.T) {
	x := swSetup(t, "3", "1")
	x.lane("sub", "idle")
	key := "here/sub@1795200000000"
	try := strings.Join([]string{"sub", "rl1", LOCAL, "-", "-", "here/sub", key}, "\t") + "\n"
	if err := os.WriteFile(DATA+"/try.tsv", []byte(try), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := func(st string) string {
		return strings.Join([]string{"2026-12-03T02:44:00Z", LOCAL, "here/sub", "sub", st, "abc", "-", "3", "-", key}, "\t")
	}
	ROWS = nil // 레인 터미널은 x.lane이 TERMS에 넣었다
	for _, r := range x.q {
		ROWS = append(ROWS, splitRow(r))
	}
	t.Cleanup(func() { ROWS, TERMS, EV = nil, nil, nil })
	mc := machines()[0]
	EV = []string{ev("완료")}
	if n, why := machRoom(mc, false); n != 0 || why != "레인상한 참" {
		t.Fatalf("제출 전 → 레인상한 참: %d %q", n, why)
	}
	EV = append(EV, ev("제출"))
	if n, why := machRoom(mc, false); n != 1 {
		t.Fatalf("제출됨 → 레인상한에서 뺌(빈 1): %d %q", n, why)
	}
	// 반송: 병합기 쪽 사건(다른 터미널·다른 실행) — 레인의 마지막 사건은 여전히 제출
	EV = append(EV, strings.Join([]string{"2026-12-03T02:50:00Z", "ctl", "t-merger", "sub", "막힘", "-", "-", "-", "-", "t-merger@1795200009999"}, "\t"))
	if n, _ := machRoom(mc, false); n != 1 {
		t.Fatalf("맡김 글을 받기 전(쉼) → 아직 안 셈: %d", n)
	}
	// 턴 끝(idle)이지만 안에서 일이 돎(쉼 한 문 — ht-rest-one-door) → 센다, 모름 → 센다(비우기 미룸)
	t.Setenv("PATH", DATA+":"+os.Getenv("PATH"))
	for _, line := range []string{restBusyBg, restOldLine} {
		restSay(t, DATA, "sub", line)
		RESTSEEN = nil
		if n, why := machRoom(mc, false); n != 0 || why != "레인상한 참" {
			t.Fatalf("%q: 턴 끝이지만 쉼 아님 → 셈: %d %q", line, n, why)
		}
	}
	restSay(t, DATA, "sub", "")
	RESTSEEN = nil
	for i := range TERMS { // 맡김 글을 받아 rebase·수정 중
		if TERMS[i].Name == "sub" {
			TERMS[i].Status = "working"
		}
	}
	if n, why := machRoom(mc, false); n != 0 || why != "레인상한 참" {
		t.Fatalf("반송 맡김으로 다시 일함 → 다시 셈: %d %q", n, why)
	}
}

// S-3: 「부하 여유 n」이 바퀴 밖(status·상태 한 장 — 터미널 표 없음)에서도 바퀴 끝 수 그대로(고치기 전 늘 0)
func TestBusySheetFlexHaveOutside(t *testing.T) {
	s := sfSetup(t, "5", "4", []string{"seat_flex@here=1"})
	sfLanes(s, 5) // 바닥 4 + 부하 여유 1
	s.measure("here", 10, 0.2, 20)
	s.turn()
	mc := machines()[0]
	if in := flexTag(mc, "4"); !strings.Contains(in, "부하 여유 1") {
		t.Fatalf("바퀴 안: %q", in)
	}
	old := TERMS
	TERMS = nil
	defer func() { TERMS = old }()
	if out := flexTag(mc, "4"); !strings.Contains(out, "자리 5(바닥 4 + 부하 여유 1") {
		t.Fatalf("바퀴 밖도 바퀴 끝 수: %q", out)
	}
}

// S-3: 빈 자리 글 — 코어당 4.27(load_busy 3.0 넘음)인 기계는 machRoom이 1이어도 0과 까닭, 지목만도 0
func TestBusySheetRoomShown(t *testing.T) {
	lpFix(t)
	LOADS = map[string]mLoad{"a": {L1: 42.7, Cores: 10, OK: true, Ver: 2, VerOK: true}, "b": {L1: 1, Cores: 10, OK: true, VerOK: true}}
	ms := machines()
	if n, why := roomShown(ms[0], nil, nowUnix()); n != 0 || why != "바쁨(코어당 4.27) — 빈 3 셈에서 뺌" {
		t.Fatalf("a 바쁨: %d %q", n, why)
	}
	if n, why := roomShown(ms[1], nil, nowUnix()); n != 3 || why != "" {
		t.Fatalf("b 한가함: %d %q", n, why)
	}
}
