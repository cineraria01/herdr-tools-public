package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/knob"
)

// fakeLeak: 가짜 ps·top·sysctl·검증 셈. 부른 명령 줄을 적는다
type fakeLeak struct {
	calls    []string
	ps       string         // ps -A 표
	again    map[int]string // ps -p <pid>의 한 줄(없으면 처음 표의 그 줄)
	top      map[int]string // pid → MEM 글
	idle     string         // --spec-idle 출력
	idleRC   int
	topFails bool
}

func (f *fakeLeak) run(_ time.Duration, _ []string, name string, args ...string) result {
	k := filepath.Base(name) + " " + strings.Join(args, " ")
	f.calls = append(f.calls, k)
	switch {
	case k == "ps -A -o pid=,uid=,comm=":
		return result{out: f.ps}
	case strings.HasPrefix(k, "ps -o pid=,uid=,comm= -p "):
		var pid int
		fmt.Sscan(args[len(args)-1], &pid)
		if l, ok := f.again[pid]; ok {
			return result{out: l}
		}
		for _, l := range strings.Split(f.ps, "\n") {
			if p, _, _, ok := psLine(l); ok && p == pid {
				return result{out: l + "\n"}
			}
		}
		return result{rc: 1}
	case strings.HasPrefix(k, "top "):
		if f.topFails {
			return result{rc: 1}
		}
		out := "Processes: 1 total\nPhysMem: 15G used\n\nPID  MEM   \n"
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-pid" {
				var p int
				fmt.Sscan(args[i+1], &p)
				if m, ok := f.top[p]; ok {
					out += fmt.Sprintf("%d  %s\n", p, m)
				}
			}
		}
		return result{out: out}
	case k == "sysctl -n vm.swapusage":
		return result{out: "total = 18432.00M  used = 18100.00M  free = 332.00M  (encrypted)\n"}
	case k == "hc-lane merger --spec-idle":
		return result{out: f.idle, rc: f.idleRC}
	}
	return result{rc: 127}
}

type leakOut struct {
	lines, sent []string
	killed      []int
	f           *fakeLeak
}

func leakT(t *testing.T, f *fakeLeak, dry bool, names ...string) leakOut {
	t.Helper()
	oos, oterm, otd := leakOS, leakTerm, tasksDir
	t.Cleanup(func() { leakOS, leakTerm, tasksDir = oos, oterm, otd })
	leakOS, tasksDir = "darwin", t.TempDir()
	o := leakOut{f: f}
	leakTerm = func(p int) error { o.killed = append(o.killed, p); return nil }
	if names == nil {
		names = []string{"ExampleDecoderXPC"}
	}
	o.lines = leakCheck(names, 8, "hc-lane", "worker-a", filepath.Join(t.TempDir(), "kills"), dry, f.run, func(msg, key string) bool {
		o.sent = append(o.sent, msg+"|"+key)
		return true
	}, time.Now())
	return o
}

var me = os.Getuid()

// 큰 보조 프로세스 하나(45GB) + 같은 이름 작은 것 + 목록에 없는 큰 것 + 다른 사용자 것
func leakPS() string {
	return fmt.Sprintf("  501 %d /System/Library/Frameworks/Ex.framework/XPCServices/ExampleDecoderXPC\n"+
		"  502 %d /System/Library/Frameworks/Ex.framework/XPCServices/ExampleDecoderXPC\n"+
		"  503 %d /Applications/Big App.app/Contents/MacOS/Big App\n"+
		"  504 %d /usr/libexec/ExampleDecoderXPC\n", me, me, me, me+1)
}

func leakTop() map[int]string { return map[int]string{501: "45G", 502: "300M", 503: "60G", 504: "50G"} }

func TestLeakKillsOnlyThatPid(t *testing.T) {
	f := &fakeLeak{ps: leakPS(), top: leakTop(), idle: "load=1.00 cpus=8 verifies=0 gates=0\n"}
	o := leakT(t, f, false)
	if fmt.Sprint(o.killed) != "[501]" {
		t.Fatalf("그 pid 하나에만 TERM이어야: %v %v", o.killed, o.lines)
	}
	if len(o.sent) != 1 || !strings.Contains(o.sent[0], "ExampleDecoderXPC pid 501 48.32GB 끔 — 스왑 18100.00M") {
		t.Fatalf("사건: %v", o.sent)
	}
	b, err := os.ReadFile(filepath.Join(tasksDir, "closed.log"))
	if err != nil || !strings.Contains(string(b), "leak:ExampleDecoderXPC:501") {
		t.Fatalf("정리 기록: %q %v", b, err)
	}
	// 목록에 없는 큰 것(503)·다른 사용자 것(504)은 메모리도 재지 않는다
	for _, c := range f.calls {
		if strings.HasPrefix(c, "top ") && (strings.Contains(c, "-pid 503") || strings.Contains(c, "-pid 504")) {
			t.Fatalf("대상 밖을 잼: %s", c)
		}
	}
}

func TestLeakNoKill(t *testing.T) {
	idle0 := "load=1.00 cpus=8 verifies=0 gates=0\n"
	for _, c := range []struct {
		name  string
		f     *fakeLeak
		names []string
	}{
		{"검증 1", &fakeLeak{ps: leakPS(), top: leakTop(), idle: "load=1.00 cpus=8 verifies=1 gates=0\n"}, nil},
		{"검증 셈 실패", &fakeLeak{ps: leakPS(), top: leakTop(), idleRC: 1}, nil},
		{"검증 셈 꼴 모름", &fakeLeak{ps: leakPS(), top: leakTop(), idle: "load=1.00 cpus=8\n"}, nil},
		{"목록에 없는 큰 것만", &fakeLeak{ps: leakPS(), top: leakTop(), idle: idle0}, []string{"Nope"}},
		{"부분 일치 아님", &fakeLeak{ps: leakPS(), top: leakTop(), idle: idle0}, []string{"DecoderXPC"}},
		{"다른 사용자 것", &fakeLeak{ps: fmt.Sprintf("  504 %d /usr/libexec/ExampleDecoderXPC\n", me+1), top: leakTop(), idle: idle0}, nil},
		{"문턱 아래", &fakeLeak{ps: leakPS(), top: map[int]string{501: "7.4G", 502: "300M"}, idle: idle0}, nil}, // top G는 2^30 — 7.4G = 7.95GB(10^9) < 8
		{"못 잼(top 실패)", &fakeLeak{ps: leakPS(), top: leakTop(), idle: idle0, topFails: true}, nil},
		{"못 잼(꼴 모름)", &fakeLeak{ps: leakPS(), top: map[int]string{501: "45Q"}, idle: idle0}, nil},
		{"pid의 이름이 바뀜", &fakeLeak{ps: leakPS(), top: leakTop(), idle: idle0, again: map[int]string{501: fmt.Sprintf("501 %d /bin/other\n", me)}}, nil},
		{"pid의 주인이 바뀜", &fakeLeak{ps: leakPS(), top: leakTop(), idle: idle0, again: map[int]string{501: fmt.Sprintf("501 %d /x/ExampleDecoderXPC\n", me+1)}}, nil},
	} {
		o := leakT(t, c.f, false, c.names...)
		if len(o.killed)+len(o.sent) != 0 {
			t.Fatalf("%s: 끔 %v %v %v", c.name, o.killed, o.sent, o.lines)
		}
	}
}

// 끄기 직전 다시 볼 때 그 pid가 없음 → 안 끔
func TestLeakGoneBeforeKill(t *testing.T) {
	f := &fakeLeak{ps: leakPS(), top: leakTop(), idle: "load=1.00 cpus=8 verifies=0 gates=0\n", again: map[int]string{501: "\n"}}
	o := leakT(t, f, false)
	if len(o.killed) != 0 || !strings.Contains(strings.Join(o.lines, "\n"), "바뀜") {
		t.Fatalf("%v %v", o.killed, o.lines)
	}
}

// 기본(손잡이 없음)·「-」·범위 밖 이름 → 아무 호출도 없음
func TestLeakDefaultOff(t *testing.T) {
	if n := leakNames("-"); n != nil {
		t.Fatal(n)
	}
	if n := leakNames("A,B"); fmt.Sprint(n) != "[A B]" {
		t.Fatal(n)
	}
	ob, otd := binDir, tasksDir
	t.Cleanup(func() { binDir, tasksDir = ob, otd })
	binDir, tasksDir = t.TempDir(), t.TempDir()
	for _, kv := range []map[string]string{nil, {"sweep_leak_procs": "-"}, {"sweep_leak_procs": "Big App"}, {"sweep_leak_procs": "/usr/libexec/X"}} {
		var calls []string
		leakRun(false, func(_ time.Duration, _ []string, name string, args ...string) result {
			calls = append(calls, name)
			return result{}
		}, kv)
		if len(calls) != 0 {
			t.Fatalf("%v: 끔인데 부름: %v", kv, calls)
		}
	}
}

// 손잡이(ht-leak-knob): 기계 줄 sweep_leak_procs@<이 기계>가 공통보다 앞서고(「-」면 이 기계만 끔), 다른 기계 줄은 영향 없음. gb 범위 밖은 8
func TestLeakKnobs(t *testing.T) {
	for _, c := range []struct {
		kv    map[string]string
		names string
		gb    float64
	}{
		{nil, "[]", 8},
		{map[string]string{"sweep_leak_procs": "X"}, "[X]", 8},
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_procs@box-1": "-"}, "[]", 8},
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_procs@box-2": "-"}, "[X]", 8},
		{map[string]string{"sweep_leak_procs@box-1": "Y,Z"}, "[Y Z]", 8},
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_gb": "0.01"}, "[X]", 0.01},
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_gb": "0"}, "[X]", 8},
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_gb": "-3"}, "[X]", 8},
	} {
		n, g, bad := leakKnobs(c.kv, "box-1", "")
		if fmt.Sprint(n) != c.names || g != c.gb || bad != "" {
			t.Errorf("%v → %v %g %q, 바람 %s %g", c.kv, n, g, bad, c.names, c.gb)
		}
	}
}

// 이 기계 줄이 있는데 못 읽으면(값 꼴 틀림·대소문자 다른 기계 이름·이 기계 이름 모름) 공통 값으로 떨어지지 않고 그 기계는 끄지 않는다 + 까닭
// (ht-recheck-smalls-b — 빼려던 기계에서 끄기가 돌았다). 설정 파일은 꼴 틀린 줄을 읽을 때 버리니(knob.ParseConf) 그 글을 따로 본다
func TestLeakKnobsBadMachineLine(t *testing.T) {
	for _, c := range []struct {
		kv      map[string]string
		conf    string
		machine string
		bad     string // 까닭 글 조각("" = 못 읽은 줄 없음)
		names   string
	}{
		// 저장 파일·참조의 꼴 틀린 값
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_procs@box-1": "a b"}, "", "box-1", "sweep_leak_procs@box-1", "[]"},
		// 설정 파일이 버린 줄
		{map[string]string{"sweep_leak_procs": "X"}, "sweep_leak_procs X\nsweep_leak_procs@box-1 끔\n", "box-1", "끔", "[]"},
		// 대소문자 다른 기계 이름
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_procs@BOX-1": "-"}, "", "box-1", "sweep_leak_procs@BOX-1", "[]"},
		// 설정 파일의 대소문자 다른 이름
		{map[string]string{"sweep_leak_procs": "X"}, "sweep_leak_procs@Box-1\t-\t# 빼기\n", "box-1", "sweep_leak_procs@Box-1", "[]"},
		// 이 기계 이름 모름 + 기계 줄 있음
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_procs@box-2": "-"}, "", "", "이 기계 이름", "[]"},
		// 이름 모름이어도 기계 줄이 없으면 공통
		{map[string]string{"sweep_leak_procs": "X"}, "", "", "", "[X]"},
		// 다른 기계의 틀린 줄은 이 기계와 무관
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_procs@box-2": "끔"}, "sweep_leak_procs@box-22 끔\n", "box-1", "", "[X]"},
		// 살아 있는 맞는 줄이 이긴다
		{map[string]string{"sweep_leak_procs": "X", "sweep_leak_procs@box-1": "-"}, "sweep_leak_procs@box-1 끔\n", "box-1", "", "[]"},
	} {
		n, _, bad := leakKnobs(c.kv, c.machine, c.conf)
		if fmt.Sprint(n) != c.names || (c.bad == "") != (bad == "") || !strings.Contains(bad, c.bad) {
			t.Errorf("%v %q @%q → %v %q, 바람 %s %q", c.kv, c.conf, c.machine, n, bad, c.names, c.bad)
		}
	}
}

// 끝에서 끝: 설정 파일만 있는 워커에 「sweep_leak_procs@<이 기계> 끔」 → ps도 안 부르고(끄기 안 돎) 하루 한 번 키로 알림 한 줄
func TestLeakBadMachineLineNoKillAlerts(t *testing.T) {
	oh, ob, otd := home, binDir, tasksDir
	t.Cleanup(func() { home, binDir, tasksDir = oh, ob, otd })
	home, binDir, tasksDir = t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HC_LANE_MACHINE", "box-1")
	cd := t.TempDir()
	t.Setenv("HERDR_TOOLS_CONFIG", cd)
	if err := os.WriteFile(filepath.Join(cd, knob.ConfName), []byte("sweep_leak_procs ExampleDecoderXPC\nsweep_leak_procs@box-1 끔\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeLeak{ps: leakPS(), top: leakTop(), idle: "load=1.00 cpus=8 verifies=0 gates=0\n"}
	leakRun(false, f.run, knobVals(time.Now()))
	all := strings.Join(f.calls, "\n")
	if strings.Contains(all, "ps -A") || !strings.Contains(all, "hc-lane report 중간 - ") || !strings.Contains(all, "hc-leak-knob:box-1:"+time.Now().Format("2006-01-02")) {
		t.Fatalf("부른 것 %v", f.calls)
	}
}

// 설정 파일 config 없이(워커 맥) 손잡이 설정 파일 knobs.tsv의 sweep_leak_procs만으로 끄기 단계가 돈다 — 이 기계 줄 「-」면 아무 호출도 없음
func TestLeakKnobFileOnly(t *testing.T) {
	oh, ob, otd := home, binDir, tasksDir
	t.Cleanup(func() { home, binDir, tasksDir = oh, ob, otd })
	home, binDir, tasksDir = t.TempDir(), t.TempDir(), t.TempDir() // 저장 파일·설정 도구 없음
	t.Setenv("HC_LANE_MACHINE", "box-1")
	cd := t.TempDir()
	t.Setenv("HERDR_TOOLS_CONFIG", cd)
	oos := leakOS
	t.Cleanup(func() { leakOS = oos })
	leakOS = "darwin"
	for _, c := range []struct {
		file string
		runs bool
	}{
		{"sweep_leak_procs ExampleDecoderXPC\n", true},
		{"sweep_leak_procs ExampleDecoderXPC\nsweep_leak_procs@box-2 -\n", true},
		{"sweep_leak_procs ExampleDecoderXPC\nsweep_leak_procs@box-1 -\n", false},
	} {
		if err := os.WriteFile(filepath.Join(cd, knob.ConfName), []byte(c.file), 0o644); err != nil {
			t.Fatal(err)
		}
		f := &fakeLeak{ps: leakPS(), top: leakTop(), idle: "load=1.00 cpus=8 verifies=0 gates=0\n"}
		leakRun(true, f.run, knobVals(time.Now()))
		if ran := strings.Contains(strings.Join(f.calls, "\n"), "ps -A"); ran != c.runs {
			t.Errorf("%q: 돎 %v, 바람 %v (%v)", c.file, ran, c.runs, f.calls)
		}
	}
}

func TestLeakDryRunPrintsOnly(t *testing.T) {
	f := &fakeLeak{ps: leakPS(), top: leakTop(), idle: "load=1.00 cpus=8 verifies=0 gates=0\n"}
	o := leakT(t, f, true)
	if len(o.killed)+len(o.sent) != 0 || len(o.lines) != 1 || !strings.Contains(o.lines[0], "끌 것: ExampleDecoderXPC pid 501 48.32GB") {
		t.Fatalf("%v %v %v", o.killed, o.sent, o.lines)
	}
	if _, err := os.Stat(filepath.Join(tasksDir, "closed.log")); err == nil {
		t.Fatal("dry-run이 기록을 씀")
	}
	// 검증이 돌면 dry-run도 건너뜀을 찍는다
	f = &fakeLeak{ps: leakPS(), top: leakTop(), idle: "load=1.00 cpus=8 verifies=2 gates=0\n"}
	if o = leakT(t, f, true); len(o.lines) != 1 || !strings.Contains(o.lines[0], "검증 2 도는 중 — 이번 바퀴는 건너뜀") {
		t.Fatal(o.lines)
	}
}

// 같은 이름 큰 것 둘 → 한 바퀴에 하나(가장 큰 것)만
func TestLeakOnePerName(t *testing.T) {
	f := &fakeLeak{ps: leakPS(), top: map[int]string{501: "20G", 502: "30G"}, idle: "load=1.00 cpus=8 verifies=0 gates=0\n"}
	if o := leakT(t, f, false); fmt.Sprint(o.killed) != "[502]" {
		t.Fatal(o.killed)
	}
}

// 하루 세 번 넘게 끄면 「되풀이」 한 번(끄기는 계속)
func TestLeakRepeat(t *testing.T) {
	st := filepath.Join(t.TempDir(), "kills")
	now := time.Now()
	old := fmt.Sprintf("%d\tX\n", now.Add(-25*time.Hour).Unix())
	if err := os.WriteFile(st, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	var got []int
	for i := 0; i < 5; i++ {
		got = append(got, leakCount(st, "X", now))
	}
	leakCount(st, "Y", now)
	if fmt.Sprint(got) != "[1 2 3 4 5]" {
		t.Fatalf("하루 넘은 줄을 셈: %v", got)
	}
	b, _ := os.ReadFile(st)
	if strings.Contains(string(b), old) || strings.Count(string(b), "\n") != 6 {
		t.Fatalf("%q", b)
	}
}

func TestLeakLinuxMem(t *testing.T) {
	ord, oos := procRoot, leakOS
	t.Cleanup(func() { procRoot, leakOS = ord, oos })
	procRoot, leakOS = t.TempDir(), "linux"
	os.MkdirAll(filepath.Join(procRoot, "7"), 0o755)
	os.MkdirAll(filepath.Join(procRoot, "8"), 0o755)
	os.WriteFile(filepath.Join(procRoot, "7", "status"), []byte("Name:\tx\nVmRSS:\t 1048576 kB\nVmSwap:\t 8388608 kB\n"), 0o644)
	os.WriteFile(filepath.Join(procRoot, "8", "status"), []byte("Name:\tx\nVmRSS:\t 1048576 kB\n"), 0o644) // VmSwap 줄 없음 = 스왑 없이 지은 커널 → 0
	os.MkdirAll(filepath.Join(procRoot, "10"), 0o755)
	os.WriteFile(filepath.Join(procRoot, "10", "status"), []byte("Name:\tx\nState:\tZ (zombie)\n"), 0o644) // VmRSS 없음 = 모름
	os.WriteFile(filepath.Join(procRoot, "meminfo"), []byte("SwapTotal:  4194304 kB\nSwapFree:   1048576 kB\n"), 0o644)
	m := leakMem(nil, []int{7, 8, 9, 10})
	if len(m) != 2 || m[7] != 9.0*(1<<30)/1e9 || m[8] != 1.0*(1<<30)/1e9 { // /proc의 kB는 1024바이트 — GB는 디스크 쪽과 같은 10^9바이트(ht-recheck-smalls-b)
		t.Fatal(m)
	}
	if s := leakSwap(nil); s != "3.2GB" {
		t.Fatal(s)
	}
}

// top의 K·M·G·T는 1024 배수 바이트 — 손잡이 sweep_leak_gb·출력의 GB는 같은 꾸러미 디스크 쪽(gb = 1e9)과 같은 10^9바이트
func TestTopSize(t *testing.T) {
	for in, want := range map[string]float64{"45G": 45.0 * (1 << 30) / 1e9, "4224K": 4224.0 * (1 << 10) / 1e9, "1536M+": 1536.0 * (1 << 20) / 1e9, "2T": 2.0 * (1 << 40) / 1e9, "8000M": 8.388608} {
		if g, ok := topSize(in); !ok || g != want {
			t.Fatalf("%s: %v %v", in, g, ok)
		}
	}
	for _, in := range []string{"", "G", "45", "45Q", "-"} {
		if _, ok := topSize(in); ok {
			t.Fatalf("%q를 읽음", in)
		}
	}
}
