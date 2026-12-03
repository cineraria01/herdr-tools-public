package main

// 기계 수치(2026-11-30 ht-web-board, docs/ops/web.md — 사용자 「얼마동안 구동중인지, 그리고 서버의 용량, cpu 사용량, 메모리 남은것, ssd 용량 등을
// 데시보드에서」 → 모으는 길 「있는 hc 통로로 가서 읽기 (추천)」): 모든 기계를 sysTick이 2분마다 같은 hc exec 통로로 부하·수치 조각을 불러 잰다
// (2026-11-30 ht-board-fix 전에는 부하 조각 loadSnip에 붙어 있었다 — macOS CPU 표본이 1초가 되자 바퀴 차례 단계마다 1초씩 늘어 따로 뗐다).
// 잰 값은 load.tsv 끝 칸(loadEnd)에 잰 때와 함께 남고, hc-fill state가 machines[]에 싣는다(모름은 null — 0으로 적지 않는다)

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"herdr-tools/internal/machineos"
	"herdr-tools/internal/proc"
)

// sysM: 가동 시간(초)·CPU 사용률(%)·메모리 전체·남은 것·홈 볼륨 전체·남은 것(바이트). Got 거짓이면 모두 모름(0값 = 못 잼), 참이어도 칸마다
// 음수 = 그 칸만 모름. At 잰 때(loadEnd가 넣음)
type sysM struct {
	Got                      bool
	Up                       int64
	CPU                      float64
	MemT, MemF, DiskT, DiskF int64
	At                       int64
	Act                      string // hc-sweep SSD 처리 한 줄(sweepact — 없으면 빈 값)
}

// sysSnip: 「sys <가동 초> <CPU %> <메모리 전체> <메모리 남음> <홈 볼륨 전체> <홈 볼륨 남음>」 한 줄(못 잰 칸은 「-」).
// 리눅스는 /proc(CPU는 /proc/stat을 0.2초 사이 두 번, 메모리 남음 = MemAvailable). macOS는 sysctl·iostat·vm_stat — CPU는 iostat 둘째 표본(1초 동안)의
// 100 − id. 프로세스 %cpu(감쇠 평균) 합 ÷ 코어는 빌드·시험 중 짧게 사는 프로세스를 못 잡아 top 표본 93.6%일 때 15%로 읽혔다(2026-11-30 ht-board-fix
// 워커 한 대 부하 11.4/12). iostat 첫 줄은 부팅 뒤 평균이라 버리고, 칸은 머리 줄의 「id」 자리로 찾는다. 조각이 1초 늘어난다(기계마다 동시에 부름). 메모리 남음은
// 전체에서 활성 상태 보기의 「사용된 메모리」(앱 메모리 = 익명 − 제거 가능, + 고정 + 압축)를 뺀 것. 홈 볼륨은 df -kP $HOME(macOS는 데이터 볼륨,
// 남음 = 쓸 수 있는 공간). 큰 수는 awk %.0f로(%d를 32비트로 자르는 awk가 있다). HC_FILL_SYS_ROOT는 시험이 가짜 /proc을 쓰려고만(원격 셸엔 없다)
const sysSnip = `{ R=${HC_FILL_SYS_ROOT:-}; if [ -r "$R/proc/meminfo" ]; then up=$(cut -d' ' -f1 "$R/proc/uptime"); a=$(head -n1 "$R/proc/stat"); sleep 0.2; ` +
	`b=$(head -n1 "$R/proc/stat"); cpu=$(printf '%s\n%s\n' "$a" "$b" | awk '{t=0; for(i=2;i<=NF&&i<=9;i++) t+=$i; d=$5+$6; if(NR==1){t0=t;d0=d} else if(t>t0) printf "%.1f", 100*(1-(d-d0)/(t-t0))}'); ` +
	`mem=$(awk '/^MemTotal:/{t=$2} /^MemAvailable:/{a=$2} END{if(t>0&&a!="") printf "%.0f %.0f", t*1024, a*1024}' "$R/proc/meminfo"); ` +
	`else bt=$(sysctl -n kern.boottime | sed -n 's/^{ sec = \([0-9]*\),.*/\1/p'); [ -n "$bt" ] && up=$(( $(date +%s) - bt )); ` +
	`cpu=$(iostat -n 0 -c 2 -w 1 | awk '!k{for(i=1;i<=NF;i++) if($i=="id") k=i; next} {v=$k} END{if(k && v ~ /^[0-9.]+$/ && v<=100) printf "%.1f", 100-v}'); t=$(sysctl -n hw.memsize); ` +
	`mem=$(vm_stat | awk -v t="$t" '/page size of/{ps=$8} /^Anonymous pages/{an=$3} /^Pages purgeable/{pu=$3} /^Pages wired down/{w=$4} /^Pages occupied by compressor/{c=$5} END{if(ps>0&&t>0) printf "%.0f %.0f", t, t-(an-pu+w+c)*ps}'); fi; ` +
	`dsk=$(df -kP "$HOME" | awk 'NR==2{printf "%.0f %.0f", $2*1024, $4*1024}'); printf 'sys %s %s %s %s\n' "${up:--}" "${cpu:--}" "${mem:-- -}" "${dsk:-- -}"; ` +
	`sa=$(head -n 1 "${XDG_STATE_HOME:-$HOME/.local/state}/hc-sweep/disk-act") && printf 'sweepact %s\n' "$sa"; } 2>/dev/null; `

// sysSnip 끝 줄 「sweepact <초> <auto|done|human> <글>」: 그 기계 hc-sweep이 남긴 SSD 처리 한 줄(docs/ops/auto-handle.md — 낮지 않으면 파일이 없어 줄도 없다)

// loadLine1: 「load <1분 부하> <코어 수>」 한 줄을 내는 조각 머리(loadSnip·sysOnlySnip이 같이 쓴다)
const loadLine1 = `{ l=$(cut -d' ' -f1 /proc/loadavg 2>/dev/null) || l=$(sysctl -n vm.loadavg | awk '{print $2}'); c=$(getconf _NPROCESSORS_ONLN 2>/dev/null || sysctl -n hw.ncpu); printf 'load %s %s\n' "$l" "$c"; `

// sysOnlySnip: sysTick이 부르는 조각 — 부하와 수치(WSL이면 바탕 PC 수치 한 줄 더 — hostSnip)
var sysOnlySnip = loadLine1 + sysSnip + hostSnip() + `} 2>/dev/null || :`

// hostSnip: WSL 안이면(커널 이름에 microsoft) 바탕 Windows를 같은 winSnip으로 재서 「hostsys <winSnip 여섯 칸>」 한 줄(못 재면 칸 모두 「-」).
// WSL의 Windows 연동(powershell.exe)으로 그 WSL이 도는 바로 그 PC를 잰다 — 바탕 기계와 WSL 기계의 짝 설정이 따로 없다(2026-12-03 사용자
// 「재서 판정에만 쓰기」 — 상황판에 바탕 기계 줄은 그대로 없다, host_only). 상한 20초(PowerShell 첫 기동). HC_FILL_SYS_ROOT는 시험의 가짜 /proc
func hostSnip() string {
	// powershell.exe는 hc exec의 PATH에 없어(실물 hyeongsu-wsl 12-03) 전체 경로로 대신한다
	return `if grep -qi microsoft "$R/proc/sys/kernel/osrelease"; then w=/mnt/c/Windows/System32; p=$(command -v powershell.exe || echo "$w/WindowsPowerShell/v1.0/powershell.exe"); ` +
		`t=$(command -v timeout) && t="$t 20"; h=$($t "$p" ` + strings.Join(winArgs()[1:], " ") + ` </dev/null | tr -d '\r'); ` +
		`case "$h" in "sys "*) printf 'host%s\n' "$h";; *) echo 'hostsys - - - - - -';; esac; fi; `
}

// hostM: 바탕 PC 수치 — CPU %(-1 모름)·홈 드라이브 남음(바이트, -1 모름)·잰 때. Got 거짓 = 바탕 없음(WSL 아님·기록 없음)
type hostM struct {
	Got   bool
	CPU   float64
	DiskF int64
	At    int64
}

// hostParse: 조각 출력의 「hostsys …」 줄(없으면 Got 거짓) — 칸 읽기는 sysParse 그대로
func hostParse(out string, now int64) hostM {
	for _, ln := range strings.Split(out, "\n") {
		if f := strings.Fields(ln); len(f) > 0 && f[0] == "hostsys" {
			f[0] = "sys"
			s := sysParse(f)
			if !s.Got {
				return hostM{Got: true, CPU: -1, DiskF: -1, At: now}
			}
			return hostM{Got: true, CPU: s.CPU, DiskF: s.DiskF, At: now}
		}
	}
	return hostM{}
}

// HOSTNOW: 이번 바퀴 sysTick이 잰 바탕 PC(WSL 기계 → 수치, loadMu). hostRecs는 이것을 지난 기록(<DATA>/host.tsv) 위에 얹는다
var HOSTNOW map[string]hostM

// hostRecs: 기계 → 바탕 PC 마지막 수치(이번 바퀴 잰 것, 없으면 host.tsv — 「기계 CPU% 디스크남음 잰때」, 모름 「-」)
func hostRecs() map[string]hostM {
	o := map[string]hostM{}
	for _, r := range readRows(DATA + "/host.tsv") {
		at, err := strconv.ParseInt(r.F(hoAt), 10, 64)
		if err != nil || at <= 0 {
			continue
		}
		h := hostM{Got: true, CPU: -1, DiskF: -1, At: at}
		if v, err := strconv.ParseFloat(r.F(hoCPU), 64); err == nil && v >= 0 && v <= 100 {
			h.CPU = v
		}
		if v, err := strconv.ParseInt(r.F(hoDisk), 10, 64); err == nil && v >= 0 {
			h.DiskF = v
		}
		o[r.F(hoMach)] = h
	}
	loadMu.Lock()
	for m, h := range HOSTNOW {
		o[m] = h
	}
	loadMu.Unlock()
	return o
}

// hostSave: 바퀴의 sysTick 끝 — 바탕 PC 기록을 host.tsv에(이번에 잰 것으로 바꾸고 나머지는 그대로). 짝 없는 기록은 하루 뒤 버린다
func hostSave(now int64) {
	var b strings.Builder
	ms := []string{}
	all := hostRecs()
	for m := range all {
		ms = append(ms, m)
	}
	sort.Strings(ms)
	for _, m := range ms {
		h := all[m]
		if now-h.At > noQueueKeep {
			continue
		}
		cpu, dk := "-", "-"
		if h.CPU >= 0 {
			cpu = strconv.FormatFloat(h.CPU, 'f', 1, 64)
		}
		if h.DiskF >= 0 {
			dk = strconv.FormatInt(h.DiskF, 10)
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%d\n", m, cpu, dk, h.At)
	}
	if err := writeAtomic(DATA+"/host.tsv", b.String()); err != nil {
		say("경고: 바탕 PC 기록을 못 씀 — %v", err)
	}
}

// sysParse: 「sys …」 줄의 칸 → 수치(칸 수가 틀리면 모두 모름, 칸 하나가 틀리면 그 칸만 — 남음이 전체보다 크면 그 짝 둘 다 모름)
func sysParse(f []string) sysM {
	if len(f) != 7 || f[0] != "sys" {
		return sysM{}
	}
	o := sysM{Got: true, Up: -1, CPU: -1, MemT: -1, MemF: -1, DiskT: -1, DiskF: -1}
	if v, err := strconv.ParseFloat(f[1], 64); err == nil && v >= 0 {
		o.Up = int64(v)
	}
	if v, err := strconv.ParseFloat(f[2], 64); err == nil && v >= 0 && v <= 100 {
		o.CPU = v
	}
	pair := func(a, b string) (int64, int64) {
		t, e1 := strconv.ParseInt(a, 10, 64)
		r, e2 := strconv.ParseInt(b, 10, 64)
		if e1 != nil || e2 != nil || t <= 0 || r < 0 || r > t {
			return -1, -1
		}
		return t, r
	}
	o.MemT, o.MemF = pair(f[3], f[4])
	o.DiskT, o.DiskF = pair(f[5], f[6])
	return o
}

// sysNext: 이번에 읽은 조각의 수치(got — 줄이 없으면 Got 거짓)면 잰 때를 넣어 그것, 아니면 지난 수치(잰 때 그대로 — 모름을 새 값으로 덮지 않는다)
func sysNext(prev, got sysM, now time.Time) sysM {
	if !got.Got {
		return prev
	}
	got.At = now.Unix()
	return got
}

// sysCols: load.tsv 끝 여덟 칸(수치 일곱 + hc-sweep SSD 처리 한 줄, 앞 탭 포함, 모름·없음 「-」)
func sysCols(s sysM) string {
	n := func(v int64) string {
		if !s.Got || v < 0 {
			return "-"
		}
		return strconv.FormatInt(v, 10)
	}
	cpu := "-"
	if s.Got && s.CPU >= 0 {
		cpu = strconv.FormatFloat(s.CPU, 'f', 1, 64)
	}
	at := "-"
	if s.Got && s.At > 0 {
		at = strconv.FormatInt(s.At, 10)
	}
	act := "-"
	if s.Got && s.Act != "" {
		act = flat1(s.Act)
	}
	return "\t" + strings.Join([]string{n(s.Up), cpu, n(s.MemT), n(s.MemF), n(s.DiskT), n(s.DiskF), at, act}, "\t")
}

// sysRow: load.tsv 줄의 수치 칸(칸이 없는 옛 줄·잰 때 모름이면 못 잼) — sysParse와 같은 검사
func sysRow(r Row) sysM {
	at, err := strconv.ParseInt(r.F(loSysAt), 10, 64)
	if err != nil || at <= 0 {
		return sysM{}
	}
	s := sysParse([]string{"sys", r.F(loUp), r.F(loCPU), r.F(loMemT), r.F(loMemF), r.F(loDiskT), r.F(loDiskF)})
	s.At = at
	if a := r.F(loAct); a != "-" {
		s.Act = a
	}
	return s
}

// sysEvery: 수치만 재는 간격(초) — 격리 점검 조각(저장소 읽기)과 같은 2분
const sysEvery = 120

// winSnip: sh가 없는 기계(기계 OS 등록부 internal/machineos가 Windows라 한 기계)에서 같은 「sys …」 한 줄을 내는 PowerShell 조각. 가동은 LastBootUpTime,
// CPU는 Win32_Processor LoadPercentage 평균, 메모리는 TotalVisibleMemorySize·FreePhysicalMemory(KB), 볼륨은 홈 드라이브 Win32_LogicalDisk.
// 못 읽은 값은 -1·0(sysParse가 그 칸만 모름으로), 숫자는 InvariantCulture(소수점 쉼표 지역 설정에서도 같은 꼴). 인자 따옴표가 hc·Windows 명령 줄을
// 거치며 바뀌지 않게 -EncodedCommand(UTF-16LE base64)로 넘긴다(winArgs)
const winSnip = `$ErrorActionPreference='SilentlyContinue'; $o=Get-CimInstance Win32_OperatingSystem; ` +
	`$c=(Get-CimInstance Win32_Processor | Measure-Object -Property LoadPercentage -Average).Average; if($c -eq $null){$c=-1}; ` +
	`$hd=$env:HOMEDRIVE; if(-not $hd){$hd=$env:SystemDrive}; if(-not $hd){$hd='C:'}; ` + // WSL 연동으로 띄우면 HOMEDRIVE가 비어 디스크가 0 0(모름)이었다(실물 hyeongsu-wsl 12-03)
	`$d=Get-CimInstance Win32_LogicalDisk | Where-Object { $_.DeviceID -eq $hd } | Select-Object -First 1; ` +
	`$u=-1; if($o.LastBootUpTime){$u=((Get-Date)-$o.LastBootUpTime).TotalSeconds}; ` +
	`[string]::Format([cultureinfo]::InvariantCulture, 'sys {0:F0} {1:F1} {2:F0} {3:F0} {4:F0} {5:F0}', [double]$u, [double]$c, ` +
	`[double]$o.TotalVisibleMemorySize*1024, [double]$o.FreePhysicalMemory*1024, [double]$d.Size, [double]$d.FreeSpace)`

// winArgs: hc exec 뒤에 붙일 PowerShell 명령 줄
func winArgs() []string {
	u := utf16.Encode([]rune(winSnip))
	b := make([]byte, 2*len(u))
	for i, r := range u {
		binary.LittleEndian.PutUint16(b[2*i:], r)
	}
	return []string{"powershell", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(b)}
}

// sysExecF: hc exec --on <기계> -- <argv>의 표준 출력·표준 오류·종료 코드(proc 상한). 표준 오류는 판정에 쓰지 않는다(sh 없음은 sysOSF).
// 함수 칸 — 시험이 가짜 hc를 끼운다
var sysExecF = func(m string, argv ...string) (string, string, int) {
	a := append([]string{"exec", "--on", m, "--"}, argv...)
	tickCall("hc", a)
	x := exec.Command("hc", a...)
	var o, e bytes.Buffer
	x.Stdout, x.Stderr = &o, &e
	rc := proc.Code(proc.RunMax(x, proc.Limit(x.Args)))
	return o.String(), e.String(), rc
}

// sysOSF: 기계 OS(machineos.Of — 등록부, 없으면 그 기계에 묻는다). 함수 칸 — 시험이 바꿔 끼운다
var sysOSF = func(m string) string { return machineos.Of(context.Background(), m) }

// sysMeasure: 대기열 밖 기계 하나의 부하·수치와 못 잰 까닭(잼 = 빈 값). sh 조각이 먼저, 안 되면 기계 OS 등록부가 Windows라 할 때만(이름·오류 글로
// 가리지 않는다) PowerShell 조각 — 부하(load 줄)는 없고 수치만
func sysMeasure(m string) (mLoad, string) {
	if m == LOCAL {
		out, rc := onm(nil, m, sysOnlySnip)
		if l := loadParse(out); rc == 0 && l.OK {
			return l, sysWhyOf(l)
		}
		return mLoad{}, fmt.Sprintf("재기 실패(종료 %d)", rc)
	}
	out, _, rc := sysExecF(m, "sh", "-c", X+sysOnlySnip, "_")
	if rc == 0 {
		if l := loadParse(out); l.OK {
			return l, sysWhyOf(l)
		}
		return mLoad{}, "재기 출력의 꼴이 틀림"
	}
	if sysOSF(m) != machineos.Windows {
		return mLoad{}, fmt.Sprintf("재기 실패(hc exec 종료 %d)", rc)
	}
	out, _, rc = sysExecF(m, winArgs()...)
	for _, ln := range strings.Split(out, "\n") {
		if f := strings.Fields(ln); rc == 0 && len(f) > 0 && f[0] == "sys" {
			if s := sysParse(f); s.Got {
				return mLoad{Sys: s}, ""
			}
		}
	}
	return mLoad{}, fmt.Sprintf("sh 없음 — PowerShell로도 못 잼(종료 %d)", rc)
}

// sysWhyOf: 부하는 읽혔는데 수치 줄이 없으면(옛 셸 등) 그 까닭
func sysWhyOf(l mLoad) string {
	if !l.Sys.Got {
		return "수치 줄 없음(부하만 읽힘)"
	}
	return ""
}

// noQueueNames: 설정 machine 줄이 없는 기계 — 이 기계(LOCAL) 먼저, 그다음 names 차례(겹침 없이). 손잡이 host_only 기계는 빼서 카드·재기(sysTick·
// load.tsv 줄) 모두 없다
func noQueueNames(names []string) []string {
	var o []string
	for _, m := range append([]string{LOCAL}, names...) {
		if m != "" && !machineKnown(m) && !has(o, m) && !hostOnly(m) {
			o = append(o, m)
		}
	}
	return o
}

// hostOnly: 손잡이 host_only(바탕 운영체제만 있는 기계 — 실제 일은 그 안의 WSL 등, 2026-11-30 사용자 결정)에 든 기계인가. 상황판에 안 보이고 재지 않는다
func hostOnly(m string) bool { return inlist(m, strings.ReplaceAll(conf("host_only"), " ", "")) }

// noQueueKeep: 끊긴 대기열 밖 기계 줄을 남기는 동안(초) — 마지막 잰 때·시도 때가 이보다 오래면 load.tsv에서 뺀다
const noQueueKeep = 86400

// loadNoQueueRows: load.tsv의 대기열 밖 기계 줄(loadEnd 끝) — 연결된 것과 지난 기록에 있던 것(끊긴 기계도 noQueueKeep 동안 지난 수치·잰 때를 남긴다).
// 자리·바쁨·검증·빈 자리 칸은 모름(「-」·0), 까닭 칸은 마지막 재기 시도의 못 잰 까닭, 치우침 보낸 때 칸은 마지막 재기 시도 때(sysTick 간격)
func loadNoQueueRows(old map[string]loadRec, now time.Time) string {
	names := append([]string(nil), CONN...)
	for m := range old {
		names = append(names, m)
	}
	sort.Strings(names) // 지도 차례에 흔들리지 않게
	var b strings.Builder
	for _, m := range noQueueNames(names) {
		x, seen := old[m]
		loadMu.Lock()
		l, got := LOADS[m]
		why, tried := SYSTRY[m]
		loadMu.Unlock()
		if !seen && !tried || !tried && !has(CONN, m) && now.Unix()-max(x.l.At, x.l.Sys.At, x.sent) > noQueueKeep {
			continue // 끊긴 지 하루 넘은(hc 등록에서 지운 것 포함) 줄은 버린다 — 지난 기록 열쇠만으로 영원히 남지 않게(감사 atpa73i 낮음 1)
		}
		if got && l.OK {
			x.l.L1, x.l.Cores, x.l.OK, x.l.At = l.L1, l.Cores, true, now.Unix()
		}
		if got {
			x.l.Sys = sysNext(x.l.Sys, l.Sys, now)
		}
		if tried {
			x.why, x.sent = why, now.Unix()
		}
		l1, c, at := "-", "-", "-"
		if x.l.OK {
			l1, c, at = strconv.FormatFloat(x.l.L1, 'f', 2, 64), strconv.Itoa(x.l.Cores), strconv.FormatInt(x.l.At, 10)
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t0\t0\t%s\t0\t%d\t-\t-\t-\t-\t-%s\n", m, l1, c, at, dash(flat1(x.why)), x.sent, sysCols(x.l.Sys))
	}
	return b.String()
}

// SYSTRY: 이번 바퀴 sysTick이 잰 대기열 밖 기계 → 못 잰 까닭(잼 = 빈 값). loadEnd가 그 줄의 까닭·잰 시도 때 칸에 적는다(loadMu)
var SYSTRY map[string]string

// SYSONLY: 이번 바퀴 sysTick이 잰 대기열 기계 → 수치. loadEnd가 그 기계 기록의 수치 칸에만 얹는다 — 배치 판정이 쓰는 LOADS에 넣으면 그 바퀴에
// 부하 조각이 안 읽은 기계의 검증 수(verifies·gates)가 모름으로 덮였다(감사 atpacy3 중간 1)
var SYSONLY map[string]sysM

// sysTick: 기계 수치는 모두 여기서 잰다(기계마다 한 번 동시에 — 단계 하나라 CPU 표본 1초가 바퀴에 한 번만 붙고, 잰 지 sysEvery 안이면 안 부름).
// 설정 machine 줄 기계는 마지막 잰 때가 sysEvery 넘었으면 부하·수치 조각을 불러 수치만 SYSONLY에 둔다(loadEnd가 기록의 수치 칸에만 얹는다 —
// 배치 판정의 LOADS·검증 수는 안 건드림). 설정 machine 줄이 없는
// 연결된 hc 기계(루프 기계·리눅스 서버·Windows — 웹 상황판, ht-web-board-all)는 마지막 시도가 sysEvery 넘게 지났으면 같은 조각으로(sysMeasure).
// host_only·연결 안 됨·dry-run은 안 읽는다(모름)
func sysTick() {
	if dry {
		return
	}
	old := loadRecs()
	now := nowUnix()
	loadMu.Lock()
	SYSTRY, SYSONLY, HOSTNOW = map[string]string{}, map[string]sysM{}, map[string]hostM{}
	loadMu.Unlock()
	var wg sync.WaitGroup
	for _, m := range noQueueNames(CONN) {
		if m != LOCAL && !connHas(m) || now-max(old[m].l.At, old[m].l.Sys.At, old[m].sent) < sysEvery {
			continue
		}
		wg.Add(1)
		go func(m string) {
			defer wg.Done()
			l, why := sysMeasure(m)
			loadMu.Lock()
			SYSTRY[m] = why
			loadMu.Unlock()
			if l.OK || l.Sys.Got {
				loadPut(m, l)
			}
		}(m)
	}
	for _, mc := range machines() {
		m := mc.Name
		// 대기열 기계도 수치는 여기서만 잰다(부하 조각 loadSnip은 수치를 안 실음 — 바퀴 차례 단계마다 CPU 표본 1초가 붙었다, ht-board-fix)
		// ponytail: 수치 줄을 못 내는 기계(옛 셸)는 잰 때가 안 생겨 바퀴마다 다시 부른다 — 그런 기계가 생기면 시도 때를 load.tsv에
		if hostOnly(m) || m != LOCAL && !connHas(m) || now-old[m].l.Sys.At < sysEvery {
			continue
		}
		wg.Add(1)
		go func(m string) {
			defer wg.Done()
			out, rc := onm(nil, m, sysOnlySnip)
			if l := loadParse(out); rc == 0 && l.Sys.Got {
				loadMu.Lock()
				SYSONLY[m] = l.Sys
				if h := hostParse(out, now); h.Got { // WSL의 바탕 PC — 그 기계 한 장에만(상황판 기계 줄은 없다)
					HOSTNOW[m] = h
				}
				loadMu.Unlock()
			}
		}(m)
	}
	wg.Wait()
	if len(HOSTNOW) > 0 { // 이번에 잰 바탕 PC가 있을 때만(감사 atpfnua-jsks16 낮음 3 — 바퀴마다 같은 내용을 다시 썼다)
		hostSave(now)
	}
}
