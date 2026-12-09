package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/lockx"
)

// ht-group-lead-hardening C-3: 띄우기 확정 실패(launch 1 — 앞 폴더를 쥔 쪽 있어 넘김 75·거절 11·미확정 빼고)가 이어지면 2·4·8분 쉬어 가며
// 다시 띄우고, 4번째에 주인 지휘에 막힘 한 번 뒤 자동 재시도를 멈춘다. 띄움·retry·edit·rm이 기록을 지운다.
// 차림은 rejSetup(기계 here·far, 가짜 hc-lane은 기계마다 HC_T_RC_<기계>로 끝남 — 기본 1 「git fetch 실패」)

// lfT: 차림 + 일지를 임시 파일로(retry·edit·rm의 jot가 진짜 일지에 쓰지 않게)
func lfT(t *testing.T) *rejT {
	x := rejSetup(t)
	t.Setenv("HERDR_TOOLS_JOURNAL", x.d+"/journal.jsonl")
	return x
}

// lfSeed: 그 레인 기록을 바로 적는다(연속 n번, 처음 first, 다음 시도는 지난 때 — 쉼이 끝난 차림)
func lfSeed(t *testing.T, x *rejT, n int, first string) {
	t.Helper()
	past := strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)
	rejW(t, x.d+"/launch-fail.tsv", strings.Join([]string{"l1", strconv.Itoa(n), past, past, "git fetch 실패", "r1", first, "-"}, "\t")+"\n")
}

// lfExpire: 쉼 창을 지난 것으로(다음 시도 칸만 지난 때로)
func lfExpire(t *testing.T, x *rejT) {
	t.Helper()
	r := lfRow("l1", "r1")
	if r == nil {
		t.Fatal("백오프 기록이 없다")
	}
	rejW(t, x.d+"/launch-fail.tsv", strings.Join(r.Set(lfNext, strconv.FormatInt(time.Now().Add(-time.Second).Unix(), 10)), "\t")+"\n")
}

// ① 1·2·3번째 확정 실패: 2·4·8분 쉼 창 동안은 띄우지 않고 「안 띄움 … 백오프 (n회, 남은 m분)」, 창이 지나면 다시 시도. 알림 없음
func TestLaunchBackoffWindows(t *testing.T) {
	x := lfT(t)
	for i, win := range []int64{120, 240, 480} {
		x.place()
		r := lfRow("l1", "r1")
		if r == nil || r.F(lfCount) != strconv.Itoa(i+1) || int64(num(r.F(lfNext)))-int64(num(r.F(lfLast))) != win {
			t.Fatalf("%d번째 실패 기록 %q, 바람 셈 %d·쉼 %d초", i+1, r, i+1, win)
		}
		calls := x.read("calls")
		out := captureOut(t, x.place)
		want := "안 띄움 l1: 띄우기 연속 실패 백오프 (" + strconv.Itoa(i+1) + "회, 남은 " + strconv.FormatInt(win/60, 10) + "분)"
		if x.read("calls") != calls || !bad || placed || !strings.Contains(out, want) {
			t.Fatalf("쉼 창 안에서 띄움 또는 안내 없음: 시도 %q→%q bad %v 출력 %q", calls, x.read("calls"), bad, out)
		}
		lfExpire(t, x)
	}
	if got := strings.Count(x.read("calls"), "\n"); got != 6 {
		t.Fatalf("시도 %d번, 바람 6(바퀴 셋 × here·far)", got)
	}
	if rep := x.read("reports"); strings.Contains(rep, "launch-fail") {
		t.Fatalf("4번째 전에 알림: %q", rep)
	}
}

// ② 4번째 확정 실패: 주인 지휘에 막힘 한 번(hf:<레인>:launch-fail:<처음 시각>) 뒤 쉼 창이 지나도 다시 띄우지 않는다(헛돌기 멈춤)
func TestLaunchBackoffBlocksAt4(t *testing.T) {
	x := lfT(t)
	first := strconv.FormatInt(time.Now().Add(-20*time.Minute).Unix(), 10)
	lfSeed(t, x, 3, first)
	x.place()
	rep := x.read("reports")
	if strings.Count(rep, "report 막힘") != 1 || !strings.Contains(rep, "--key hf:l1:launch-fail:"+first) || !strings.Contains(rep, "--to t9") ||
		!strings.Contains(rep, "연속 4번") || !strings.Contains(rep, "hc-fill retry l1") {
		t.Fatalf("막힘 사건 %q, 바람 주인에게 한 번", rep)
	}
	calls := x.read("calls")
	for i := 0; i < 3; i++ {
		lfExpire(t, x)
		out := captureOut(t, x.place)
		if !strings.Contains(out, "멈춤 l1: 띄우기 연속 실패 4회") || !bad {
			t.Fatalf("멈춘 줄 안내 %q bad %v", out, bad)
		}
	}
	if x.read("calls") != calls || strings.Count(x.read("reports"), "report 막힘") != 1 {
		t.Fatalf("멈춘 뒤에도 띄움·알림: 시도 %q→%q 사건 %q", calls, x.read("calls"), x.read("reports"))
	}
}

// ③ retry·edit·rm·띄움 성공이 기록을 지운다 — retry 뒤 다음 바퀴에 바로 다시 띄우고, 알린 막힘은 풀림(:up) 한 번
func TestLaunchBackoffReset(t *testing.T) {
	x := lfT(t)
	lfSeed(t, x, 3, "1700000000")
	x.place() // 4번째 — 막힘·멈춤
	if rc := withQ(func() { retryCmd([]string{"l1"}) }); rc != 0 || lfRow("l1", "r1") != nil {
		t.Fatalf("retry 종료 %d, 남은 기록 %q", rc, lfRow("l1", "r1"))
	}
	if rep := x.read("reports"); !strings.Contains(rep, "--key hf:l1:launch-fail:1700000000:up") {
		t.Fatalf("retry가 알린 막힘을 풀지 않음: %q", rep)
	}
	calls := x.read("calls")
	x.place()
	if x.read("calls") == calls {
		t.Fatal("retry 뒤 다음 바퀴에 띄우지 않음")
	}
	lfSeed(t, x, 2, "1700000000")
	if rc := withQ(func() { editCmd([]string{"l1", "--priority", "high"}) }); rc != 0 || lfRow("l1", "r1") != nil {
		t.Fatalf("edit 종료 %d, 남은 기록 %q", rc, lfRow("l1", "r1"))
	}
	lfSeed(t, x, 2, "1700000000")
	placeEnd("l1", "t9", "-", true, false)
	if lfRow("l1", "r1") != nil {
		t.Fatal("띄운 뒤에도 백오프 기록")
	}
	lfSeed(t, x, 2, "1700000000")
	if rc := withQ(func() { rmCmd([]string{"l1"}) }); rc != 0 {
		t.Fatalf("rm 종료 %d", rc)
	}
	if b := x.read("launch-fail.tsv"); strings.Contains(b, "l1\t") {
		t.Fatalf("rm 뒤에도 기록 %q", b)
	}
}

// ④ 넘김(hc-lane 75 — 앞 실행 폴더를 쥔 쪽 있음)·거절(11)·미확정(모르는 종료 42)은 확정 실패가 아니라 세지 않는다. 한 판에 확정 실패 뒤
// 거절(here 1 → far 11)이면 그 줄은 거절 멈춤이 맡는다 — 세지 않는다(retry 한 번에 두 기록·일지 두 줄이 되지 않게)
func TestLaunchBackoffSkipsNonFailures(t *testing.T) {
	for _, c := range []struct{ here, far string }{{"75", "75"}, {"11", "1"}, {"42", "1"}, {"1", "11"}} {
		x := lfT(t)
		t.Setenv("HC_T_RC_here", c.here)
		t.Setenv("HC_T_RC_far", c.far)
		x.place()
		if r := lfRow("l1", "r1"); r != nil {
			t.Fatalf("here %s far %s: 확정 실패가 아닌데 셈 %q", c.here, c.far, r)
		}
		if os.Getenv("HC_T_RC_here") == "75" && !strings.Contains(x.read("calls"), "far") {
			t.Fatalf("넘김 뒤 다음 기계로 안 감: %q", x.read("calls"))
		}
	}
}

// lfOtherRetry: 다른 프로세스의 hc-fill retry 흉내 — 틈(lfGapHook)마다 대기열 잠금을 제 fd로 비켜 잡아 보고(flock은 fd마다라 같은
// 프로세스여도 막힌다), 잡히면 그 틈에 기록을 지운다(한 번). 못 잡으면(이 프로세스가 쥠) 끼지 못한다 — 막힌 수를 센다
func lfOtherRetry(t *testing.T, x *rejT) (busy *int) {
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
		rejW(t, x.d+"/launch-fail.tsv", "")
		done = true
	}
	t.Cleanup(func() { lfGapHook = nil })
	return busy
}

// ⑤ 결함 41400eea8912: lfFail이 기록을 잠금 밖에서 읽고 잠금 안에서 쓰면, 그 틈에 retry(lfDrop)가 지운 기록을 n+1로 되살린다 —
// 읽기·셈·쓰기가 한 잠금 안이라 retry는 그 틈에 끼지 못하고(잠금 막힘) 뒤에 지운다
func TestLaunchBackoffFailAtomicVsRetry(t *testing.T) {
	x := lfT(t)
	lfSeed(t, x, 1, "1700000000")
	busy := lfOtherRetry(t, x)
	lfFail("l1", "t9", "-", "git fetch 실패")
	if *busy == 0 {
		t.Fatalf("기록을 읽은 뒤·쓰기 전 틈에 대기열 잠금이 비어 있었다 — retry가 끼어 지운 기록이 되살아남: %q", x.read("launch-fail.tsv"))
	}
	if r := lfRow("l1", "r1"); r == nil || r.F(lfCount) != "2" {
		t.Fatalf("셈 %q, 바람 2", r)
	}
	if lfDrop("l1", "retry") != 1 || lfRow("l1", "r1") != nil {
		t.Fatalf("retry 뒤 남은 기록 %q", lfRow("l1", "r1"))
	}
}

// ⑥ lfTell이 막힘을 알린 뒤 알림 키를 적기 전에 retry가 기록을 지웠으면 그 기록을 되살리지 않는다(잠금 안에서 같은 처음 시각 줄이 있을 때만 적음)
func TestLaunchBackoffTellNoRevive(t *testing.T) {
	x := lfT(t)
	lfSeed(t, x, lfStop, "1700000000")
	r := lfRow("l1", "r1")
	lfOtherRetry(t, x)
	lfTell(r, "t9")
	if !strings.Contains(x.read("reports"), "--key hf:l1:launch-fail:1700000000") {
		t.Fatalf("막힘을 알리지 않음: %q", x.read("reports"))
	}
	if b := x.read("launch-fail.tsv"); b != "" {
		t.Fatalf("retry가 지운 기록이 알림 키 쓰기로 되살아남: %q", b)
	}
}
