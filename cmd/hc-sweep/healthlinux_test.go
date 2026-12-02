package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/jobtmp"
	"herdr-tools/internal/resident"
	"herdr-tools/internal/rest"
	"herdr-tools/internal/upstream"
)

// ht-sweep-linux-health: 건강 점검 길이 리눅스에서도 돈다(판 기록·상주 판·시험 고아). 잠자기·키체인은 macOS만, Windows는 아무것도 안 함.
// OS 판정 한 곳(healthOS)을 바꿔 가짜 ps·hc·hc-lane으로 돌린다

// lxFake: 부른 명령을 적고 ps·hc·hc-lane에 가짜로 답한다
type lxFake struct {
	calls []string
	procs []lxProc
}

type lxProc struct {
	pid, ppid int
	start     time.Time
	cmd       string
}

func (f *lxFake) run(_ time.Duration, _ []string, name string, args ...string) result {
	b := filepath.Base(name)
	f.calls = append(f.calls, b+" "+strings.Join(args, " "))
	switch {
	case b == "ps" && len(args) == 3 && args[0] == "-axww":
		var o strings.Builder
		for _, p := range f.procs {
			o.WriteString(strconv.Itoa(p.pid) + " ")
			if strings.HasPrefix(args[2], "pid=,ppid=") { // 시험 고아 점검 꼴
				o.WriteString(strconv.Itoa(p.ppid) + " 0.1 ")
			}
			o.WriteString(p.start.Format("Mon Jan _2 15:04:05 2006") + " " + p.cmd + "\n")
		}
		return result{out: o.String()}
	case b == "hc" && len(args) == 2 && args[0] == "server" && args[1] == "status":
		return result{out: `{"version":"0.1.22"}` + "\n"}
	case b == "hc-lane":
		return result{}
	}
	return result{rc: 127}
}

// reports: --name가 name인 hc-lane report 수
func (f *lxFake) reports(name string) int {
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "hc-lane report ") && strings.Contains(c, " --name "+name) {
			n++
		}
	}
	return n
}

func (f *lxFake) ran(cmd string) bool {
	for _, c := range f.calls {
		if strings.HasPrefix(c, cmd+" ") {
			return true
		}
	}
	return false
}

// lxSetup: OS 판정·상태 자리·세션 폴더·고아를 넘겨받는 조상을 시험 것으로. 세션 파일 쓰기(판)를 돌려준다
func lxSetup(t *testing.T, osName string) func(ver string) {
	t.Helper()
	oldOS, oldA, oldS := healthOS, isAdopter, rest.SessDir
	t.Cleanup(func() { healthOS, isAdopter, rest.SessDir = oldOS, oldA, oldS })
	healthOS = osName
	isAdopter = func(p int) bool { return p == 1 || p == 282 } // 282 = systemd --user(리눅스가 고아를 넘겨주는 조상)
	st := t.TempDir()
	t.Setenv("XDG_STATE_HOME", st)
	t.Setenv("HERDR_UPSTREAM_FILE", filepath.Join(st, "upstream.json"))
	t.Setenv("HC_SWEEP_HEALTH", "")
	t.Setenv("HC_LANE_MACHINE", "box-l")
	rest.SessDir = t.TempDir()
	return func(ver string) {
		b, _ := json.Marshal(map[string]string{"version": ver})
		if err := os.WriteFile(filepath.Join(rest.SessDir, strconv.Itoa(os.Getpid())+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// 시험 고아(부모가 systemd --user인 herdr-test-bin 경로)가 문턱을 넘으면 hc-test-orphan 1번, 잠자기·키체인은 안 잼
func TestHealthLinuxTestOrphan(t *testing.T) {
	lxSetup(t, "linux")
	f := &lxFake{procs: []lxProc{{2027768, 282, time.Now().Add(-42 * time.Hour), "/home/u/.hctmp.noindex/ZUZl2p/herdr-test-bin.1112629.1/hc-fill watch --every 1"}}}
	capture(t, func() { healthRun(false, f.run, 5*time.Minute, 30*time.Minute) })
	capture(t, func() { healthRun(false, f.run, 5*time.Minute, 30*time.Minute) })
	if n := f.reports("hc-test-orphan"); n != 1 {
		t.Fatalf("hc-test-orphan 1번이어야: %d\n%s", n, strings.Join(f.calls, "\n"))
	}
	if f.ran("pmset") || f.ran("security") {
		t.Fatalf("리눅스에서 macOS 점검을 부름:\n%s", strings.Join(f.calls, "\n"))
	}
}

// macOS는 그대로(잠자기·키체인도 잼), Windows는 아무것도 안 함
func TestHealthOSSplit(t *testing.T) {
	lxSetup(t, "darwin")
	f := &lxFake{}
	capture(t, func() { healthRun(false, f.run, 5*time.Minute, 30*time.Minute) })
	if !f.ran("pmset") || !f.ran("security") || !f.ran("ps") {
		t.Fatalf("macOS: 다섯 점검 모두여야:\n%s", strings.Join(f.calls, "\n"))
	}
	healthOS = "windows"
	f = &lxFake{}
	capture(t, func() { healthRun(false, f.run, 5*time.Minute, 30*time.Minute) })
	if len(f.calls) != 0 {
		t.Fatalf("Windows는 아무것도 안 해야: %q", f.calls)
	}
}

// 새 Claude 판을 본 바퀴는 닫기 보류(쉼 판정이 보는 Hold), 실물 점검 통과 뒤에는 풀림
func TestHealthLinuxUpstreamHold(t *testing.T) {
	session := lxSetup(t, "linux")
	f := &lxFake{procs: []lxProc{{41, 1, time.Now().Add(-time.Hour), "/usr/bin/zsh -l"}}}
	session("2.0.0")
	capture(t, func() { healthRun(false, f.run, 5*time.Minute, 30*time.Minute) }) // 처음 기준(믿음)
	session("2.0.1")
	capture(t, func() { healthRun(false, f.run, 5*time.Minute, 30*time.Minute) })
	rec, err := upstream.Load(upstream.Path())
	if err != nil || rec == nil {
		t.Fatalf("리눅스에서 판 기록이 없음: %v", err)
	}
	if rec.Hold("2.0.0") != "" || !strings.Contains(rec.Hold("2.0.1"), "아직 확인 안 됨") || f.reports("hc-upstream") != 1 {
		t.Fatalf("새 판만 보류·소식 1번: %q %q %d", rec.Hold("2.0.0"), rec.Hold("2.0.1"), f.reports("hc-upstream"))
	}
	var s sent
	probeApply("box-l", upstream.Path(), rec.Live, upstream.ID("2.0.1", "0.1.22"), "pass", nil, s.rep(true))
	if rec, _ = upstream.Load(upstream.Path()); rec.Hold("2.0.1") != "" {
		t.Fatalf("점검 통과 뒤에도 보류: %q", rec.Hold("2.0.1"))
	}
}

// 리눅스 실물 점검: 배경 작업 출력은 세션 TMPDIR(작업 임시 폴더) 아래 claude-<uid>에 있다 — 점검의 「① 도는 배경 셸」이 그 파일을 찾는다
// (감사 atpfh6k-g9fdk4 중간 1 — /tmp/claude-<uid>만 보면 늘 못 봄 → 결과 모름 → 보류가 안 풀림)
func TestProbeTasksLinuxTMPDIR(t *testing.T) {
	oT, oP := rest.TaskRoot, rest.ProcDir
	t.Cleanup(func() { rest.TaskRoot, rest.ProcDir = oT, oP })
	rest.TaskRoot, rest.ProcDir = filepath.Join(t.TempDir(), "claude-1"), t.TempDir()
	job := t.TempDir()
	f := filepath.Join(job, "claude-1", "-p", "s7", "tasks", "b1.output")
	os.MkdirAll(filepath.Dir(f), 0o755)
	os.WriteFile(f, nil, 0o644)
	p := &prober{sess: map[string]any{"sessionId": "s7", "pid": 7.0}, sid: "s7"}
	if got := p.tasks(); len(got) != 0 {
		t.Fatalf("환경을 못 읽으면 TaskRoot만: %q", got)
	}
	os.MkdirAll(filepath.Join(rest.ProcDir, "7"), 0o755)
	os.WriteFile(filepath.Join(rest.ProcDir, "7", "environ"), []byte("TMPDIR="+job+"/\x00"), 0o644)
	if got := p.tasks(); len(got) != 1 || got[0] != f {
		t.Fatalf("세션 TMPDIR 아래 출력 파일을 찾아야: %q", got)
	}
}

// 끝난 상주의 판 표시를 치운다
func TestHealthLinuxResidentPrune(t *testing.T) {
	lxSetup(t, "linux")
	dir := resident.DirFor(os.Getenv("XDG_STATE_HOME"), home)
	if err := resident.Write(dir, resident.Mark{Who: "hc-fill", Pid: 999991, Args: []string{"hc-fill", "web"}}); err != nil {
		t.Fatal(err)
	}
	f := &lxFake{procs: []lxProc{{41, 1, time.Now().Add(-time.Hour), "/usr/bin/zsh -l"}}}
	out := capture(t, func() { healthRun(false, f.run, 5*time.Minute, 30*time.Minute) })
	if ms, _ := resident.Load(dir); len(ms) != 0 || !strings.Contains(out, "판 표시 1장 지움") {
		t.Fatalf("죽은 상주의 표시가 남음: %v\n%s", ms, out)
	}
}

// 레인 없는 기계(실물 점검이 한 번도 안 옴)의 보류는 「점검 안 함」 — 종료 1로 남지 않는다. 점검이 한 번이라도 온 기계는 그대로 1
func TestUpstreamPrintNeverProbed(t *testing.T) {
	p := filepath.Join(t.TempDir(), "upstream.json")
	os.WriteFile(p, []byte(`{"hc":"0.1.22","live":["claude-2.1.333_hc-0.1.22"],"bundles":{`+
		`"claude-2.1.332_hc-0.1.22":{"state":"trusted","base":true,"seen":"x"},`+
		`"claude-2.1.333_hc-0.1.22":{"state":"pending","seen":"x"}}}`), 0o644)
	rc := 0
	out := capture(t, func() { rc = upstreamPrint(p) })
	if rc != 0 || !strings.Contains(out, "claude-2.1.333_hc-0.1.22: pending · 점검 안 함(") {
		t.Fatalf("레인 없는 기계: rc %d\n%s", rc, out)
	}
	os.WriteFile(p, []byte(`{"hc":"0.1.22","installed":"claude-2.1.332_hc-0.1.22","bundles":{`+
		`"claude-2.1.332_hc-0.1.22":{"state":"trusted","base":true,"seen":"x","probed":"2026-12-01T00:00:00Z","result":"pass"},`+
		`"claude-2.1.333_hc-0.1.22":{"state":"pending","seen":"x"}}}`), 0o644)
	if out = capture(t, func() { rc = upstreamPrint(p) }); rc != 1 || !strings.Contains(out, "pending · 점검 - -") {
		t.Fatalf("점검이 오는 기계는 보류 1: rc %d\n%s", rc, out)
	}
}

// 터미널 0 기계의 작업 임시 폴더: 「hc ls 성공·이 기계 터미널 0」이 emptyTrust바퀴 이어지면 표식 있는 폴더를 거둔다.
// n−1바퀴·중간에 이 기계 터미널이 보임·터미널 안(지킴이)에서 돎은 안 지운다
func TestJobTmpEmptyRounds(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	oldRoot := jobRootDir
	t.Cleanup(func() { jobRootDir = oldRoot })
	jobRootDir = realpath(t.TempDir())
	mk := func() string {
		p := filepath.Join(jobRootDir, "Ab1Cd2")
		os.MkdirAll(p, 0o755)
		old := time.Now().Add(-2 * time.Hour)
		os.WriteFile(filepath.Join(p, jobtmp.Marker), []byte("t9\nlane-a\n"+strconv.FormatInt(old.Unix(), 10)+"\n"), 0o644)
		os.Chtimes(filepath.Join(p, jobtmp.Marker), old, old)
		os.Chtimes(p, old, old)
		return p
	}
	term := func(a, name string) map[string]any {
		return map[string]any{"terminals": []any{map[string]any{"address": a, "state": "live", "name": name}}}
	}
	empty, local := term("other/t1", "x"), term("t9", "lane-a") // local: 폴더 주인이 살아 있음(믿는 목록이라도 안 지움)
	round := func(ls map[string]any) { capture(t, func() { jobOrphans(ls, false) }) }

	t.Setenv("HC_TERMINAL_ID", "")
	p := mk()
	round(empty)
	round(empty)
	round(local) // 이어짐이 끊김
	round(empty)
	round(empty)
	if !exists(p) {
		t.Fatal("이어진 0이 emptyTrust−1바퀴인데 지움")
	}
	round(map[string]any{"error": "x", "terminals": []any{}}) // 못 믿는 목록도 끊김
	round(empty)
	round(empty)
	if !exists(p) {
		t.Fatal("못 믿는 목록 뒤 2바퀴인데 지움")
	}
	round(empty)
	if exists(p) {
		t.Fatal("0이 3바퀴 이어졌는데 안 지움")
	}

	t.Setenv("HC_TERMINAL_ID", "t5") // 지킴이 터미널 안: 0은 잘린 목록
	p = mk()
	for range 5 {
		round(empty)
	}
	if !exists(p) {
		t.Fatal("터미널 안에서 돈 쓸기가 빈 목록을 믿음")
	}
}
