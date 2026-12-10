package main

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"herdr-tools/internal/lockx"
)

// fill-reject-hold 시험 차림: 기계 둘(here 로컬·far 원격, 차례 here → far), 대기열에 레인 줄 하나(줄 ID r1), 가짜 hc-lane — 띄우기는
// 기계마다 HC_T_RC_<기계>로 끝나고(기본 1) 인자를 calls에, report(사건)는 reports에 적는다. 가짜 hc는 원격 run 지시문 자리만 답한다
type rejT struct {
	t    *testing.T
	d    string
	rows func() []Row
}

func rejSetup(t *testing.T) *rejT {
	DATA = t.TempDir()
	d := DATA
	HOME = d
	Q, OWNF, OWND = d+"/queue.tsv", d+"/own.tsv", d+"/own"
	LOCAL, dry, P, CONN, AGUNK, SEATS, NOW, NOWL, ROWS, TERMS, OREC = "here", false, "", []string{"far"}, nil, nil, nil, nil, nil, nil, nil
	AK, AUD, NEED, RSRC, EARLYF, COORD, TASK, LAUNCH = "-", "", "", srcNew, "", "", "{run}", "agent {task}"
	confLines = []string{"machine here 5 -", "machine far 5 -", "repo p here " + d + "/r", "repo p far /far/r"}
	RID, proj, stuck, SB = "r1", "p", "-", d+"/brief.md"
	// 앞 시험의 바퀴(run2.go·sysm.go sysTick)가 실제 기계를 재어 남긴 부하 전역 — 남으면 here가 바쁨으로 far 뒤로 가 시도 차례가 흔들린다.
	// 손잡이 캐시도 이 HOME으로 다시 읽게 비운다(앞 시험 HOME의 tier@·seat_flex@가 차례를 바꾸지 않게)
	LOADS, MWHY, SYSONLY, SYSTRY, HOSTNOW, FLEXOFFER, PADDED = nil, nil, nil, nil, nil, nil, ""
	knobOnce, knobES = sync.Once{}, nil
	rejW(t, d+"/hc-lane", `#!/bin/sh
case "$1" in
report) printf '%s\n' "$*" >>"$HC_T/reports"; exit 0 ;;
coord) echo t0; exit 0 ;;
--print-steps) echo steps; exit 0 ;;
lease) echo "$*" >>"$HC_T/lease-calls"
  if [ "$2" = drop ]; then
    a="$*"; case " $a " in *" --expect "*) e=${a##*--expect }; e=${e%% *}
      [ -z "${HC_T_DROP_EXPECT_MISS-}" ] && [ "$e" = "$(cut -d' ' -f1 "$HC_T/lease")" ] || exit 3 ;; esac
    rm -f "$HC_T/lease"; exit "${HC_T_DROP_RC:-0}"
  fi
  case "$*" in *" --on "*) [ -z "${HC_T_LEASE_ON_FAIL-}" ] || exit 1 ;; esac
  [ "${HC_T_LEASE_RC:-0}" = 0 ] || { echo "hc-lane lease: show하지 못했다(가짜)" >&2; exit "$HC_T_LEASE_RC"; }
  cat "$HC_T/lease" 2>/dev/null || echo -; exit 0 ;;
esac
m=here; [ "$1" = --on ] && m=$2
echo "$m" >>"$HC_T/calls"
eval "rc=\${HC_T_RC_$m:-1}"
if [ -n "${HC_T_HELD-}" ]; then # 임대를 남이 쥠(새 판 hc-lane): 「풀리면 다시」 한 줄 + 「이미 돎」
  echo "hc-lane: 풀리면 다시: 임대 $(cut -d' ' -f1 "$HC_T/lease")" >&2
  echo "hc-lane: 이미 돎 — refs/hc-lanes/l1 를 w1의 실행이 2026-11-28T03:54:00Z부터 쥐고 있다(그 이름의 살아 있는 터미널 없음(w1/l1))" >&2
  exit "$rc"
fi
[ "$rc" = 11 ] && echo "hc-lane: 원격 브랜치 origin/l1 가 이미 있다. 다른 이름은 --branch <이름>" >&2
[ "$rc" = 1 ] && echo "hc-lane: git fetch 실패" >&2
exit "$rc"
`)
	rejW(t, d+"/hc", `#!/bin/sh
if [ "$1" = get ]; then
  [ "${HC_T_GET_RC:-0}" = 0 ] || exit "$HC_T_GET_RC"
  [ "$2" = "${HC_T_LIVE-}" ] && { echo "{\"address\":\"$2\",\"name\":\"l1\",\"created_ms\":1700000000000,\"state\":\"live\"}"; exit 0; }
  echo '{"error":{"kind":"not_found"}}' >&2; exit 3
fi
cat >/dev/null; echo /far/runs/l1-run.md
`)
	rejW(t, d+"/brief.md", "# 일\n본문\n")
	rejW(t, Q, strings.Join([]string{"l1", "p", d + "/brief.md", "-", "-", "wait", "-", "-", "-", "t", "-", "t9", "normal", "-", "-", "-", "r1"}, "\t")+"\n")
	for _, f := range []string{"hc-lane", "hc"} {
		if err := os.Chmod(d+"/"+f, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HC_T", d)
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	return &rejT{t: t, d: d}
}

func rejW(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (x *rejT) read(f string) string {
	b, _ := os.ReadFile(x.d + "/" + f)
	return string(b)
}

func (x *rejT) place() {
	NOW, OFF = nil, ""
	place("l1", "p", x.d+"/brief.md", "-", "-", "t9", "")
}

// ①⑤ 확정 거절(종료 11): 한 번만 시도(다른 기계로 넘기지 않음), 막힘 사건 1번, 다음 바퀴에 다시 안 띄움
func TestRejectHolds(t *testing.T) {
	x := rejSetup(t)
	t.Setenv("HC_T_RC_here", "11")
	x.place()
	if got := x.read("calls"); got != "here\n" {
		t.Fatalf("시도 %q, 바람 here 한 번(far로 넘기지 않음)", got)
	}
	if !bad || placed {
		t.Fatalf("bad %v placed %v", bad, placed)
	}
	if w := rejWhy("l1", "r1"); !strings.Contains(w, "원격 브랜치 origin/l1 가 이미 있다") || !strings.Contains(w, "@here") {
		t.Fatalf("까닭 %q", w)
	}
	for i := 0; i < 3; i++ {
		x.place()
	}
	if got := x.read("calls"); got != "here\n" {
		t.Fatalf("멈춘 뒤에도 띄움 %q", got)
	}
	rep := x.read("reports")
	if strings.Count(rep, "report 막힘") != 1 || !strings.Contains(rep, "l1 띄우기 거절 — 원격 브랜치") || !strings.Contains(rep, "--to t9") || !strings.Contains(rep, "hc-fill retry l1") {
		t.Fatalf("사건 %q, 바람 주인에게 한 번", rep)
	}
	if lc := x.read("lease-calls"); lc != "" { // ⑤ 「풀리면 다시」가 없는 거절은 임대를 보지 않는다(지휘의 retry를 기다림)
		t.Fatalf("임대 조회 %q, 바람 없음", lc)
	}
}

// 사건 넘기기가 실패하면 다음 바퀴에 다시(같은 키)
func TestRejectTellRetriesOnReportFail(t *testing.T) {
	x := rejSetup(t)
	t.Setenv("HC_T_RC_here", "11")
	orig := x.read("hc-lane")
	rejW(t, x.d+"/hc-lane", strings.Replace(orig, "report) printf '%s\\n' \"$*\" >>\"$HC_T/reports\"; exit 0", "report) printf '%s\\n' \"$*\" >>\"$HC_T/reports\"; exit 1", 1))
	x.place()
	if r := rejRow("l1", "r1", "reject"); r == nil || r.F(rjTold) != "-" {
		t.Fatalf("못 알린 기록 %q", r)
	}
	rejW(t, x.d+"/hc-lane", orig)
	x.place()
	r := rejRow("l1", "r1", "reject")
	if r == nil || !strings.HasPrefix(r.F(rjTold), "hf:l1:reject:r1:") {
		t.Fatalf("다시 알린 키 %q", r)
	}
	if n := strings.Count(x.read("reports"), "report 막힘"); n != 2 {
		t.Fatalf("report %d번, 바람 2(실패 1 + 다시 1)", n)
	}
	if got := x.read("calls"); got != "here\n" {
		t.Fatalf("시도 %q", got)
	}
}

// ② retry: 기록을 지워 다음 바퀴에 다시 시도. edit도 푼다(rejDrop)
func TestRejectRetry(t *testing.T) {
	x := rejSetup(t)
	t.Setenv("HC_T_RC_here", "11")
	x.place()
	if rejDrop("l1", rejFreed) != 1 {
		t.Fatal("retry가 기록을 못 지움")
	}
	t.Setenv("HC_T_RC_here", "1")
	x.place()
	if got := x.read("calls"); got != "here\nhere\nfar\n" {
		t.Fatalf("retry 뒤 시도 %q, 바람 here 다시(그리고 일시 실패라 far)", got)
	}
	if rejWhy("l1", "r1") != "" {
		t.Fatal("retry 뒤에도 멈춤")
	}
}

// 명령 수준: retry(대기열에 없으면 종료 2, 멈춘 줄을 풂)·edit(고치면 함께 풂) — 감사 낮음-3
func TestRejectCmdRetryEdit(t *testing.T) {
	x := rejSetup(t)
	t.Setenv("HC_T_RC_here", "11")
	if rc := withQ(func() { retryCmd([]string{"nope"}) }); rc != 2 {
		t.Fatalf("없는 레인 retry 종료 %d, 바람 2", rc)
	}
	x.place()
	if rc := withQ(func() { retryCmd([]string{"l1"}) }); rc != 0 || rejWhy("l1", "r1") != "" {
		t.Fatalf("retry 종료 %d, 남은 거절 %q", rc, rejWhy("l1", "r1"))
	}
	x.place()
	if rejWhy("l1", "r1") == "" {
		t.Fatal("다시 거절됐는데 안 멈춤")
	}
	if rc := withQ(func() { editCmd([]string{"l1", "--priority", "high"}) }); rc != 0 || rejWhy("l1", "r1") != "" {
		t.Fatalf("edit 종료 %d, 남은 거절 %q", rc, rejWhy("l1", "r1"))
	}
	if got := x.read("calls"); got != "here\nhere\n" {
		t.Fatalf("시도 %q", got)
	}
	if rep := x.read("reports"); strings.Count(rep, "report 막힘") != 2 || !strings.Contains(rep, "@here 한 곳의 것") {
		t.Fatalf("사건 %q, 바람 거절마다 한 번(기계 한정 안내 함께)", rep)
	}
}

// rm 뒤 다시 add한 줄(새 줄 ID)은 옛 거절에 묶이지 않는다
func TestRejectNewRowID(t *testing.T) {
	x := rejSetup(t)
	t.Setenv("HC_T_RC_here", "11")
	x.place()
	RID = "r2"
	rejW(t, Q, strings.Replace(x.read("queue.tsv"), "\tr1\n", "\tr2\n", 1))
	t.Setenv("HC_T_RC_here", "1")
	x.place()
	if got := x.read("calls"); got != "here\nhere\nfar\n" {
		t.Fatalf("새 줄 시도 %q", got)
	}
}

// ③⑥ 일시 실패(1)·모르는 종료(42 — 미확정)는 멈추지 않고 다음 바퀴에 다시
func TestRejectTransientRetries(t *testing.T) {
	x := rejSetup(t)
	x.place()      // here 1 → far 1 — 확정 실패 판이라 2분 쉼(launch_backoff.go)
	lfExpire(t, x) // 쉼 창이 지난 차림 — 이 시험은 일시 실패 셈(rejFail)만 본다
	t.Setenv("HC_T_RC_here", "42")
	x.place() // here 42: 미확정 — 이 바퀴는 그만(지금처럼)
	if got := x.read("calls"); got != "here\nfar\nhere\n" {
		t.Fatalf("시도 %q", got)
	}
	if rejWhy("l1", "r1") != "" {
		t.Fatal("일시 실패·모르는 종료로 멈춤")
	}
	if r := rejRow("l1", "r1", "fail"); r == nil || !strings.Contains(r.F(rjWhy), "종료 42") {
		t.Fatalf("일시 실패 기록 %q", r)
	}
	if strings.Contains(x.read("reports"), "report") {
		t.Fatalf("상한 전에 알림 %q", x.read("reports"))
	}
}

// ④ 일시 실패가 상한(launch_fail_warn분)을 넘김 → 사건 1번(되풀이 안 함). 0이면 끔
func TestRejectTransientWarnOnce(t *testing.T) {
	x := rejSetup(t)
	confLines = append(confLines, "launch_fail_warn 5")
	old := strconv.FormatInt(time.Now().Add(-6*time.Minute).Unix(), 10)
	recent := strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)
	rejW(t, x.d+"/reject.tsv", strings.Join([]string{"r1", "l1", "fail", old, recent, "-", "-", "x"}, "\t")+"\n")
	t.Setenv("HC_T_RC_here", "42") // 미확정(모르는 종료)은 바퀴마다 다시 — 확정 실패(1)는 쉬어 간다(launch_backoff_test.go)
	for i := 0; i < 3; i++ {
		x.place()
	}
	rep := x.read("reports")
	if strings.Count(rep, "report 막힘") != 1 || !strings.Contains(rep, "l1 띄우기가 6분째 실패") || !strings.Contains(rep, "--key hf:l1:fail:r1:"+old) {
		t.Fatalf("사건 %q, 바람 한 번", rep)
	}
	if got := strings.Count(x.read("calls"), "\n"); got != 3 {
		t.Fatalf("시도 %d번, 바람 3(바퀴마다 계속 — 미확정이라 here에서 그 바퀴 그만)", got)
	}
	// 성공하면 지운다
	rejOK("l1")
	if rejRow("l1", "r1", "fail") != nil {
		t.Fatal("성공 뒤에도 일시 실패 기록")
	}
}

// 상한 0: 세지도 알리지도 않음 · 마지막 실패 뒤 상한보다 오래 쉬었으면 새로 센다
func TestRejectTransientOffAndReset(t *testing.T) {
	x := rejSetup(t)
	confLines = append(confLines, "launch_fail_warn 0")
	x.place()
	if rejRow("l1", "r1", "fail") != nil || x.read("reports") != "" {
		t.Fatal("끔인데 셈")
	}
	confLines[len(confLines)-1] = "launch_fail_warn 5"
	stale := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	rejW(t, x.d+"/reject.tsv", strings.Join([]string{"r1", "l1", "fail", stale, stale, "-", "-", "x"}, "\t")+"\n")
	lfExpire(t, x) // 첫 바퀴 확정 실패의 쉼 창이 지난 차림(launch_backoff.go)
	x.place()
	if r := rejRow("l1", "r1", "fail"); r == nil || r.F(rjFirst) == stale || x.read("reports") != "" {
		t.Fatalf("오래 쉰 뒤 새로 세지 않음 %q · %q", r, x.read("reports"))
	}
}

// rejOtherRetry: 다른 프로세스의 hc-fill retry 흉내(launch_backoff_test.go lfOtherRetry와 같은 꼴) — retry 틈(lfGapHook)마다 대기열
// 잠금을 제 fd로 비켜 잡아 보고, 잡히면 그 틈에 띄우기 거절 기록을 지운다(한 번). 못 잡으면(이 프로세스가 쥠) 끼지 못한다 — 막힌 수를 센다
func rejOtherRetry(t *testing.T, x *rejT) (busy *int) {
	t.Helper()
	busy = new(int)
	done := false
	lfGapHook = func() {
		if done {
			return
		}
		f, b, err := lockx.TryLock(DATA + "/queue.lock")
		if err != nil {
			t.Fatal(err)
		}
		if b {
			*busy++
			return
		}
		defer f.Close()
		rejW(t, x.d+"/reject.tsv", "")
		done = true
	}
	t.Cleanup(func() { lfGapHook = nil })
	return busy
}

// rejFail이 기록을 잠금 밖에서 읽고 잠금 안에서 쓰면, 그 틈에 retry(rejDrop)가 지운 일시 실패 기록을 처음 시각 그대로 되살린다 —
// 읽기·판정·쓰기가 한 잠금 안(rejUpdate)이라 retry는 그 틈에 끼지 못하고(잠금 막힘) 뒤에 지운다
func TestRejectFailAtomicVsRetry(t *testing.T) {
	x := rejSetup(t)
	confLines = append(confLines, "launch_fail_warn 5")
	first := strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)
	rejW(t, x.d+"/reject.tsv", strings.Join([]string{"r1", "l1", "fail", first, first, "-", "-", "x"}, "\t")+"\n")
	busy := rejOtherRetry(t, x)
	rejFail("l1", "git fetch 실패", "t9", "-")
	if *busy == 0 {
		t.Fatalf("기록을 읽은 뒤·쓰기 전 틈에 대기열 잠금이 비어 있었다 — retry가 끼어 지운 기록이 되살아남: %q", x.read("reject.tsv"))
	}
	if r := rejRow("l1", "r1", "fail"); r == nil || r.F(rjFirst) != first || r.F(rjWhy) != "git fetch 실패" {
		t.Fatalf("이어 센 기록 %q, 바람 처음 %s 그대로·까닭 갱신", r, first)
	}
	if rejDrop("l1", rejFreed) != 1 || rejRow("l1", "r1", "fail") != nil {
		t.Fatalf("retry 뒤 남은 기록 %q", rejRow("l1", "r1", "fail"))
	}
}

// rejTell이 막힘을 알린 뒤 알림 키를 적기 전에 retry가 기록을 지웠으면 그 기록을 되살리지 않는다(잠금 안에서 같은 처음 시각 줄이 있을 때만 적음)
func TestRejectTellNoRevive(t *testing.T) {
	x := rejSetup(t)
	rejW(t, x.d+"/reject.tsv", strings.Join([]string{"r1", "l1", "reject", "1700000000", "1700000000", "-", "here", "막힘 (@here)", "-"}, "\t")+"\n")
	r := rejRow("l1", "r1", "reject")
	rejOtherRetry(t, x)
	rejTell(r, "t9", "l1 띄우기 거절")
	if !strings.Contains(x.read("reports"), "--key hf:l1:reject:r1:1700000000") {
		t.Fatalf("막힘을 알리지 않음: %q", x.read("reports"))
	}
	if b := x.read("reject.tsv"); b != "" {
		t.Fatalf("retry가 지운 기록이 알림 키 쓰기로 되살아남: %q", b)
	}
}

// rejTell은 잠금 안에서 처음 시각이 다른 줄(그 사이 새로 센 기록)에 옛 키를 적지 않는다
func TestRejectTellOtherFirst(t *testing.T) {
	x := rejSetup(t)
	row := func(first string) string {
		return strings.Join([]string{"r1", "l1", "fail", first, first, "-", "-", "x"}, "\t") + "\n"
	}
	rejW(t, x.d+"/reject.tsv", row("1700000000"))
	r := rejRow("l1", "r1", "fail")
	rejW(t, x.d+"/reject.tsv", row("1700000600"))
	rejTell(r, "t9", "l1 띄우기가 실패")
	if got := rejRow("l1", "r1", "fail"); got == nil || got.F(rjTold) != "-" || got.F(rjFirst) != "1700000600" {
		t.Fatalf("새로 센 기록 %q, 바람 처음 1700000600·알림 키 없음", got)
	}
}
