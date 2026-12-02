package main

// 2026-12-03 ht-pid-start-check(보고서 J-9): 터미널이 live인데 상주의 맥박 기록(--beat <초>:<파일>)이 바퀴 간격의 3배를 넘게 묵었으면
// 운영 사건 hc-resident-stall만 알린다 — 다시 띄우지 않는다. 같은 멈춤(같은 기록 시각)은 같은 키

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/clitest"
)

func TestBeatStall(t *testing.T) {
	e := setup(t)
	rep := filepath.Join(e.T, "rep")
	clitest.Put(t, filepath.Join(e.stub, "hc-lane"), "#!/bin/sh\nprintf '%s|%s\\n' \"$*\" \"${HC_TERMINAL_ID-없음}\" >>\""+rep+"\"\nexit \"${HC_LANE_FAKE_RC:-0}\"\n")
	clitest.Chmod(t, filepath.Join(e.stub, "hc-lane"), 0o755)
	c := &clitest.C{T: t, Detail: func() string { return "hc 기록:\n" + e.log() + "\nreport:\n" + clitest.Read(rep) }}
	beat := filepath.Join(e.T, "tick.tsv")
	clitest.Put(t, beat, "x\n")
	old := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	if err := os.Chtimes(beat, old, old); err != nil {
		t.Fatal(err)
	}
	g := func(b string, kv ...string) string {
		os.Remove(rep)
		return e.gArgs([]string{"--beat", b, "job1", "--", "faketool"}, append([]string{"HC_FAKE_LS=" + live("t1", "job1"), "HC_TERMINAL_ID=t9"}, kv...)...)
	}

	// 10분 묵음 > 60초×3 → 알림 한 줄, 다시 띄우지 않음
	c.Ok("멈춤: 0이고 띄우지 않음", g("60:"+beat) == "rc 0" && e.runs() == 0)
	r := clitest.Read(rep)
	c.Ok("멈춤: hc-resident-stall 운영 사건 한 줄", strings.Count(r, "\n") == 1 && strings.HasPrefix(r, "report 중간 - 멈춘 상주 — job1 기록 10분 전(") &&
		strings.Contains(r, " --name hc-resident-stall --key guard-stall:job1:"+strconv.FormatInt(old.Unix(), 10)+"|"))
	c.Ok("멈춤: 부른 터미널의 사건으로 적지 않음(HC_TERMINAL_ID 뗌)", strings.HasSuffix(strings.TrimSpace(r), "|없음"))

	// 간격 안(10분 < 300초×3) → 알림 없음
	c.Ok("간격 안: 알림 없음", g("300:"+beat) == "rc 0" && clitest.Read(rep) == "")
	// 긴 정상 바퀴: hc-fill 바퀴가 상한 20분까지 돌아 tick.tsv가 21분 묵음 — 예시 plist 값 480초(×3 = 24분)면 알림 없음(감사 atpfm0u 중간 1)
	long := time.Now().Add(-21 * time.Minute)
	if err := os.Chtimes(beat, long, long); err != nil {
		t.Fatal(err)
	}
	c.Ok("긴 정상 바퀴: 알림 없음", g("480:"+beat) == "rc 0" && clitest.Read(rep) == "")
	if err := os.Chtimes(beat, old, old); err != nil {
		t.Fatal(err)
	}
	// 기록 없음 → 모름, 알림 없음
	c.Ok("기록 없음: 알림 없음", g("60:"+beat+".none") == "rc 0" && clitest.Read(rep) == "")
	// 터미널 없음 → 전처럼 띄우고 맥박은 안 봄
	os.Remove(rep)
	c.Ok("터미널 없음: 띄움", e.gArgs([]string{"--beat", "60:" + beat, "job1", "--", "faketool"}) == "rc 0" && e.runs() == 1 && clitest.Read(rep) == "")
	// 알림 실패 → 기록 파일에 한 줄(다음 부름에 같은 키)
	jl := filepath.Join(e.T, "job.log")
	os.Remove(rep)
	out := e.gArgs([]string{"--log", jl, "--beat", "60:" + beat, "job1", "--", "faketool"}, "HC_FAKE_LS="+live("t1", "job1"), "HC_LANE_FAKE_RC=1")
	c.Ok("알림 실패: 기록에 한 줄", out == "rc 0" && strings.Contains(clitest.Read(jl), "job1: 멈춘 상주 — job1 기록 10분 전") && strings.Contains(clitest.Read(jl), "알림 실패(hc-lane 종료 1)"))
	// 꼴이 틀린 --beat → 2
	for _, b := range []string{"0:" + beat, "x:" + beat, "60:", "60"} {
		c.Ok("꼴 틀림 "+b+": 2", strings.HasSuffix(g(b), "rc 2") && e.runs() == 0)
	}
}

// 예시 plist의 hc-fill 맥박 문턱(<초>×3)이 hc-fill 바퀴 상한(runcmd.go roundMax) + 쉼 60초를 덮는다 — tick.tsv는 바퀴 끝에만 고쳐져
// 정상인 긴 바퀴 동안 묵는다(감사 atpfm0u 중간 1). 상한을 바꾸면 이 시험이 plist 값도 고치라고 알린다
func TestBeatPlistCoversRound(t *testing.T) {
	src, err := os.ReadFile("../hc-fill/runcmd.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`roundMax := (\d+) \* time\.Minute`).FindSubmatch(src)
	pl, err := os.ReadFile("../../launchd/com.herdr-tools.hc-fill.plist")
	if err != nil {
		t.Fatal(err)
	}
	b := regexp.MustCompile(`--beat "(\d+):[^"]*tick\.tsv"`).FindSubmatch(pl)
	if m == nil || b == nil {
		t.Fatalf("바퀴 상한(%q)·plist --beat(%q)를 못 찾음", m, b)
	}
	round, _ := strconv.Atoi(string(m[1]))
	beat, _ := strconv.Atoi(string(b[1]))
	if time.Duration(beat)*beatTimes*time.Second <= time.Duration(round)*time.Minute+60*time.Second {
		t.Fatalf("hc-fill --beat %d초×%d가 바퀴 상한 %d분 + 쉼 60초를 못 덮는다", beat, beatTimes, round)
	}
}
