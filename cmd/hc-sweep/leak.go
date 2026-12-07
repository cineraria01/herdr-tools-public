package main

// 메모리 새는 보조 프로세스 끄기(2026-11-30 ht-sweep-leak, docs/hc-sweep/orphans.md 「메모리 새는 보조 프로세스」): 손잡이 sweep_leak_procs
// (이름 쉼표 목록, 기본 「-」 = 끔, 기계 줄 sweep_leak_procs@<기계>가 앞선다 — 워커 맥에는 설정 파일 config가 없어 손잡이로, ht-leak-knob)에
// 이름이 정확히 같고 이 사용자 것인 프로세스 가운데 메모리가 sweep_leak_gb(기본 8)를 넘는 것이 있고, 이 기계에 도는 검증이 0(hc-lane merger
// --spec-idle의 verifies= — 병합기와 같은 셈)이면 그 pid 하나에 SIGTERM. 이름마다 한 바퀴에 하나(가장 큰 것), 끄기 직전 그 pid의 이름·주인을
// 다시 본다(pid 재사용). 못 재면(메모리·검증·다시 보기) 모름 = 끄지 않는다. SIGKILL·sudo·다른 사용자는 없다.
// 「프로세스 강제 종료는 자동으로 하지 않는다」(docs/ops/auto-handle.md)의 단 하나의 예외라 좁게 둔다

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"herdr-tools/internal/atomic"
	"herdr-tools/internal/knob"
)

// 시험이 바꾼다
var (
	leakOS   = runtime.GOOS
	procRoot = "/proc"
	leakTerm = func(pid int) error { // 그 pid 하나에 TERM(무리·KILL 없음)
		p, err := os.FindProcess(pid)
		if err != nil {
			return err
		}
		return p.Signal(syscall.SIGTERM)
	}
)

// leakRepeat: 같은 이름을 24시간에 이만큼 넘게 끄면 「되풀이」 사건 한 번(끄기는 계속)
const leakRepeat = 3

type leakProc struct {
	pid  int
	name string
	gb   float64
}

func leakRun(dry bool, r runner, kv map[string]string) {
	conf, _ := os.ReadFile(knob.ConfPath()) // 없음·못 읽음 = 버린 줄 없음(읽은 값은 kv에 이미 있다)
	machine := ""
	if leakHasMachineLine(kv, string(conf)) { // 기계 줄이 없으면 이 기계 이름을 묻지 않는다(공통 값만)
		machine = nasMachine(r)
	}
	names, limGB, bad := leakKnobs(kv, machine, string(conf))
	lane := filepath.Join(binDir, "hc-lane")
	if !executable(lane) {
		lane = "hc-lane"
	}
	report := func(msg, key string) bool { return laneReport(r, lane, "hc-leak", msg, key) }
	if bad != "" {
		msg := "새는 프로세스 끄기 손잡이: " + bad + " — 이 기계는 끄지 않음(그 줄을 고치면 다음 쓸기부터)"
		fmt.Println(msg)
		if !dry && !report(msg, "hc-leak-knob:"+cmp.Or(machine, "모름")+":"+time.Now().Format("2006-01-02")) {
			fmt.Println("새는 프로세스 손잡이 알림 실패(hc-lane report)")
		}
		return
	}
	if len(names) == 0 {
		return // 기본 끔 — 아무것도 부르지 않는다
	}
	if machine == "" { // 기계 줄이 없어 안 물었다 — 사건 글의 기계 칸
		machine = cmp.Or(nasMachine(r), "이 기계")
	}
	state := filepath.Join(stateHome(), "hc-sweep", "leak-kills")
	for _, l := range leakCheck(names, limGB, lane, machine, state, dry, r, report, time.Now()) {
		fmt.Println(l)
	}
}

const leakMachinePre = "sweep_leak_procs@"

// leakKnobs: 손잡이 sweep_leak_procs@<이 기계>(없으면 공통 sweep_leak_procs)의 이름들과 sweep_leak_gb(공통 범위 밖은 knobVal이 기본 끔·8로).
// machine은 이 기계 이름(toolcfg.Self — 모르면 ""), conf는 손잡이 설정 파일 글(꼴 틀린 줄은 읽을 때 버려져 kv에 없다).
// 이 기계 줄이 있는데 못 읽으면(값 꼴 틀림·대소문자 다른 기계 이름·이 기계 이름을 모르는데 기계 줄이 있음) 공통 값으로 떨어지지 않고
// bad에 까닭 — 그 기계는 끄지 않는다(「모름이면 끄지 않음」, ht-recheck-smalls-b — 빼려던 기계에서 끄기가 돌았다)
func leakKnobs(kv map[string]string, machine, conf string) (names []string, gb float64, bad string) {
	gb, _ = strconv.ParseFloat(knobVal(kv, "sweep_leak_gb"), 64)
	if machine == "" {
		if leakHasMachineLine(kv, conf) {
			return nil, gb, "이 기계 이름을 몰라(HC_LANE_MACHINE·Tailscale 자기 이름 없음) 기계 줄 " + leakMachinePre + "<기계>가 이 기계 것인지 모름"
		}
		return leakNames(knobVal(kv, "sweep_leak_procs")), gb, ""
	}
	exact := leakMachinePre + machine
	if v, ok := kv[exact]; ok {
		d, _ := knob.Find(exact)
		if err := d.Check(v); err != nil {
			return nil, gb, fmt.Sprintf("기계 줄 %s %q를 못 읽음(%v)", exact, v, err)
		}
		return leakNames(v), gb, "" // 살아 있는 맞는 줄이 이긴다
	}
	for _, l := range leakMachineLines(kv, conf) {
		if strings.EqualFold(l[0], exact) {
			return nil, gb, fmt.Sprintf("기계 줄 %s %q를 못 읽음(대소문자 다른 기계 이름이거나 꼴 틀림 — 이 기계는 %s)", l[0], l[1], machine)
		}
	}
	return leakNames(knobVal(kv, "sweep_leak_procs")), gb, ""
}

// leakMachineLines: 기계 줄들(「이름, 값」) — 살아 있는 손잡이 kv와 설정 파일 글의 줄(버린 줄 포함, 「이름 값 # 까닭」의 앞 두 마디)
func leakMachineLines(kv map[string]string, conf string) [][2]string {
	var ls [][2]string
	for n, v := range kv {
		if len(n) > len(leakMachinePre) && strings.EqualFold(n[:len(leakMachinePre)], leakMachinePre) {
			ls = append(ls, [2]string{n, v})
		}
	}
	for _, line := range strings.Split(conf, "\n") {
		body, _, _ := strings.Cut(line, "#")
		f := strings.Fields(body)
		if len(f) > 0 && len(f[0]) > len(leakMachinePre) && strings.EqualFold(f[0][:len(leakMachinePre)], leakMachinePre) {
			ls = append(ls, [2]string{f[0], strings.Join(f[1:], " ")})
		}
	}
	return ls
}

func leakHasMachineLine(kv map[string]string, conf string) bool {
	return len(leakMachineLines(kv, conf)) > 0
}

// leakNames: 「a,b」 → 이름들(「-」는 없음 — 꼴은 손잡이가 이미 봤다)
func leakNames(v string) []string {
	if v == "-" || v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

// leakCheck: 한 바퀴. 찍을 줄들을 돌려준다
func leakCheck(names []string, limGB float64, lane, machine, state string, dry bool, r runner, report func(msg, key string) bool, now time.Time) []string {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	res := r(20*time.Second, nil, "ps", "-A", "-o", "pid=,uid=,comm=")
	if res.err != nil || res.rc != 0 {
		return []string{"새는 프로세스: ps 실패 — 건너뜀"}
	}
	var cand []leakProc
	for _, line := range strings.Split(res.out, "\n") {
		pid, uid, name, ok := psLine(line)
		if ok && want[name] && uid == os.Getuid() && pid != os.Getpid() {
			cand = append(cand, leakProc{pid: pid, name: name})
		}
	}
	if len(cand) == 0 {
		return nil
	}
	pids := make([]int, len(cand))
	for i, c := range cand {
		pids[i] = c.pid
	}
	mem := leakMem(r, pids)
	big := map[string]leakProc{} // 이름마다 가장 큰 것 하나
	var lines []string
	for _, c := range cand {
		g, ok := mem[c.pid]
		if !ok {
			lines = append(lines, fmt.Sprintf("새는 프로세스: %s pid %d 메모리 모름 — 끄지 않음", c.name, c.pid))
			continue
		}
		if c.gb = g; g > limGB && g > big[c.name].gb {
			big[c.name] = c
		}
	}
	if len(big) == 0 {
		return lines
	}
	var over []leakProc
	for _, c := range big {
		over = append(over, c)
	}
	sort.Slice(over, func(i, j int) bool { return over[i].name < over[j].name })
	n, ok := leakVerifies(r, lane)
	for _, c := range over {
		what := fmt.Sprintf("%s pid %d %.2fGB(문턱 %gGB)", c.name, c.pid, c.gb, limGB)
		switch {
		case !ok:
			lines = append(lines, "새는 프로세스: 도는 검증 수 모름 — 끄지 않음: "+what)
			continue
		case n > 0:
			lines = append(lines, fmt.Sprintf("새는 프로세스: 검증 %d 도는 중 — 이번 바퀴는 건너뜀: %s", n, what))
			continue
		case dry:
			lines = append(lines, "새는 프로세스 끌 것: "+what)
			continue
		}
		if !leakSame(r, c) {
			lines = append(lines, "새는 프로세스: 그 사이 pid의 이름·주인이 바뀜 — 끄지 않음: "+what)
			continue
		}
		swap := leakSwap(r)
		if err := leakTerm(c.pid); err != nil {
			lines = append(lines, "새는 프로세스: 끄기 실패: "+what+": "+err.Error())
			record(fmt.Sprintf("leak:%s:%d", c.name, c.pid), c.name, "메모리 큰 보조 프로세스 끄기 실패: "+err.Error(), "-", "-", what)
			continue
		}
		msg := fmt.Sprintf("%s pid %d %.2fGB 끔 — 스왑 %s (%s, 문턱 sweep_leak_gb %g, 검증 0)", c.name, c.pid, c.gb, swap, machine, limGB)
		lines = append(lines, "새는 프로세스 끔: "+msg)
		record(fmt.Sprintf("leak:%s:%d", c.name, c.pid), c.name, "메모리 큰 보조 프로세스 끔(SIGTERM)", "-", "-", msg)
		if !report(msg, fmt.Sprintf("hc-leak:%s:%d:%s", c.name, c.pid, hStamp(now))) {
			lines = append(lines, "새는 프로세스 알림 실패(hc-lane report)")
		}
		if k := leakCount(state, c.name, now); k == leakRepeat+1 {
			rep := fmt.Sprintf("%s를 24시간에 %d번 끔(%s) — 되풀이, 사람이 본다(끄기는 계속, 멈추려면 손잡이 sweep_leak_procs에서 빼거나 이 기계만 sweep_leak_procs@%s -)", c.name, k, machine, machine)
			report(rep, "hc-leak-repeat:"+c.name+":"+now.Format("2006-01-02"))
			lines = append(lines, "새는 프로세스 되풀이: "+rep)
		}
	}
	return lines
}

// psLine: 「pid uid comm」 한 줄 — comm은 경로일 수 있고 빈칸이 들 수 있다(macOS). 이름은 그 끝 마디
func psLine(line string) (pid, uid int, name string, ok bool) {
	f := strings.Fields(line)
	if len(f) < 3 {
		return 0, 0, "", false
	}
	pid, e1 := strconv.Atoi(f[0])
	uid, e2 := strconv.Atoi(f[1])
	// shortcut: 리눅스 comm은 15자로 잘린다 — 더 긴 이름은 목록에 잘린 그대로 적는다, 필요해지면 /proc/<pid>/exe로
	return pid, uid, filepath.Base(strings.Join(f[2:], " ")), e1 == nil && e2 == nil && pid > 1
}

// leakSame: 끄기 직전 그 pid가 아직 같은 이름·이 사용자 것인가(못 보면 아님)
func leakSame(r runner, c leakProc) bool {
	res := r(10*time.Second, nil, "ps", "-o", "pid=,uid=,comm=", "-p", strconv.Itoa(c.pid))
	if res.err != nil || res.rc != 0 {
		return false
	}
	pid, uid, name, ok := psLine(strings.TrimSpace(res.out))
	return ok && pid == c.pid && uid == os.Getuid() && name == c.name
}

// leakVerifies: 이 기계에 도는 검증 수(hc-lane merger --spec-idle의 verifies=). 못 재면 ok=false
func leakVerifies(r runner, lane string) (int, bool) {
	res := r(30*time.Second, nil, lane, "merger", "--spec-idle")
	if res.err != nil || res.rc != 0 {
		return 0, false
	}
	first, _, _ := strings.Cut(res.out, "\n")
	for _, kv := range strings.Fields(first) {
		if v, ok := strings.CutPrefix(kv, "verifies="); ok {
			n, err := strconv.Atoi(v)
			return n, err == nil && n >= 0
		}
	}
	return 0, false
}

// leakMem: pid → 메모리 GB. macOS는 top의 MEM(스왑·압축분까지 — ps rss로는 안 보인다), 리눅스는 VmRSS+VmSwap(VmSwap 줄 없으면 0). 못 잰 pid는 빠진다
func leakMem(r runner, pids []int) map[int]float64 {
	m := map[int]float64{}
	switch leakOS {
	case "darwin":
		args := []string{"-l", "1", "-stats", "pid,mem"}
		for _, p := range pids {
			args = append(args, "-pid", strconv.Itoa(p))
		}
		res := r(30*time.Second, nil, "top", args...)
		if res.err != nil || res.rc != 0 {
			return m
		}
		head := false
		for _, line := range strings.Split(res.out, "\n") {
			f := strings.Fields(line)
			if len(f) == 2 && f[0] == "PID" && f[1] == "MEM" {
				head = true
				continue
			}
			if !head || len(f) != 2 {
				continue
			}
			pid, err := strconv.Atoi(f[0])
			if g, ok := topSize(f[1]); err == nil && ok {
				m[pid] = g
			}
		}
	case "linux":
		for _, p := range pids {
			b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(p), "status"))
			if err != nil {
				continue
			}
			// VmRSS가 있어야 잰 것(좀비·커널 스레드는 없다). VmSwap 줄은 스왑 없이 지은 커널(CONFIG_SWAP=n)에 없다 — 그때는 0
			kb, rss := 0.0, false
			for _, line := range strings.Split(string(b), "\n") {
				f := strings.Fields(line)
				if len(f) == 3 && (f[0] == "VmRSS:" || f[0] == "VmSwap:") && f[2] == "kB" {
					if v, err := strconv.ParseFloat(f[1], 64); err == nil {
						kb += v
						rss = rss || f[0] == "VmRSS:"
					}
				}
			}
			if rss {
				m[p] = kb * 1024 / gb // /proc의 kB는 1024바이트
			}
		}
	}
	return m
}

// topSize: top의 크기 글(「4224K」·「45G」·「1.2M+」 — K·M·G·T는 1024 배수 바이트) → GB(10^9바이트, 같은 꾸러미 디스크 쪽 gb와 한 뜻 —
// 손잡이 sweep_leak_gb·출력 글의 GB. ht-recheck-smalls-b 전에는 2^30으로 셌다)
func topSize(s string) (float64, bool) {
	s = strings.TrimRight(s, "+-")
	if s == "" {
		return 0, false
	}
	mul := map[byte]float64{'B': 1, 'K': 1 << 10, 'M': 1 << 20, 'G': 1 << 30, 'T': 1 << 40}[s[len(s)-1]]
	v, err := strconv.ParseFloat(s[:len(s)-1], 64)
	return v * mul / gb, err == nil && mul > 0 && v >= 0
}

// leakSwap: 끄기 전 스왑 사용 글(사건 글에만 — 못 읽으면 「모름」)
func leakSwap(r runner) string {
	switch leakOS {
	case "darwin":
		res := r(10*time.Second, nil, "sysctl", "-n", "vm.swapusage")
		if _, after, ok := strings.Cut(res.out, "used = "); res.err == nil && res.rc == 0 && ok {
			if f := strings.Fields(after); len(f) > 0 {
				return f[0]
			}
		}
	case "linux":
		b, err := os.ReadFile(filepath.Join(procRoot, "meminfo"))
		if err != nil {
			break
		}
		kv := map[string]float64{}
		for _, line := range strings.Split(string(b), "\n") {
			if f := strings.Fields(line); len(f) >= 2 {
				kv[f[0]], _ = strconv.ParseFloat(f[1], 64)
			}
		}
		if t, ok := kv["SwapTotal:"]; ok {
			return fmt.Sprintf("%.1fGB", (t-kv["SwapFree:"])*1024/gb)
		}
	}
	return "모름"
}

// leakCount: 끈 기록(「<유닉스 초>\t<이름>」)에 이번 것을 더하고 24시간 안의 같은 이름 수를 돌려준다. 하루 넘은 줄은 고쳐 쓸 때 뺀다
func leakCount(state, name string, now time.Time) int {
	var keep []string
	n := 0
	if b, err := os.ReadFile(state); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			sec, nm, ok := strings.Cut(line, "\t")
			t, err := strconv.ParseInt(sec, 10, 64)
			if !ok || err != nil || now.Sub(time.Unix(t, 0)) > 24*time.Hour {
				continue
			}
			keep = append(keep, line)
			if nm == name {
				n++
			}
		}
	}
	keep = append(keep, fmt.Sprintf("%d\t%s", now.Unix(), name))
	if os.MkdirAll(filepath.Dir(state), 0o755) == nil {
		atomic.WriteFile(state, []byte(strings.Join(keep, "\n")+"\n"), 0o644)
	}
	return n + 1
}
