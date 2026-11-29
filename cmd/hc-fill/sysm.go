package main

// 기계 수치(2026-11-30 ht-web-board, docs/ops/web.md — 사용자 「얼마동안 구동중인지, 그리고 서버의 용량, cpu 사용량, 메모리 남은것, ssd 용량 등을
// 데시보드에서」 → 모으는 길 「있는 hc 통로로 가서 읽기 (추천)」): 부하를 읽는 그 조각(loadSnip)에 한 줄을 더해 같은 호출로 잰다.
// 저장소 줄이 없어 그 조각을 안 부르는 기계(병합 검증 전용 등)만 sysTick이 같은 간격(2분)으로 부하·수치 조각을 따로 부른다.
// 잰 값은 load.tsv 끝 칸(loadEnd)에 잰 때와 함께 남고, hc-fill state가 machines[]에 싣는다(모름은 null — 0으로 적지 않는다)

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

// sysM: 가동 시간(초)·CPU 사용률(%)·메모리 전체·남은 것·홈 볼륨 전체·남은 것(바이트). Got 거짓이면 모두 모름(0값 = 못 잼), 참이어도 칸마다
// 음수 = 그 칸만 모름. At 잰 때(loadEnd가 넣음)
type sysM struct {
	Got                      bool
	Up                       int64
	CPU                      float64
	MemT, MemF, DiskT, DiskF int64
	At                       int64
}

// sysSnip: 「sys <가동 초> <CPU %> <메모리 전체> <메모리 남음> <홈 볼륨 전체> <홈 볼륨 남음>」 한 줄(못 잰 칸은 「-」).
// 리눅스는 /proc(CPU는 /proc/stat을 0.2초 사이 두 번, 메모리 남음 = MemAvailable). macOS는 sysctl·ps·vm_stat — CPU는 프로세스 %cpu(최근 감쇠 평균) 합 ÷
// 코어 수(2026-11-30 워커 넷 실측: top 1초 표본과 1~2%p 안, top -l 1 한 표본은 top 자신 몫으로 5~10%p 부풀고 0.2초 더 듦). 메모리 남음은
// 전체에서 활성 상태 보기의 「사용된 메모리」(앱 메모리 = 익명 − 제거 가능, + 고정 + 압축)를 뺀 것. 홈 볼륨은 df -kP $HOME(macOS는 데이터 볼륨,
// 남음 = 쓸 수 있는 공간). 큰 수는 awk %.0f로(%d를 32비트로 자르는 awk가 있다). HC_FILL_SYS_ROOT는 시험이 가짜 /proc을 쓰려고만(원격 셸엔 없다)
const sysSnip = `{ R=${HC_FILL_SYS_ROOT:-}; if [ -r "$R/proc/meminfo" ]; then up=$(cut -d' ' -f1 "$R/proc/uptime"); a=$(head -n1 "$R/proc/stat"); sleep 0.2; ` +
	`b=$(head -n1 "$R/proc/stat"); cpu=$(printf '%s\n%s\n' "$a" "$b" | awk '{t=0; for(i=2;i<=NF&&i<=9;i++) t+=$i; d=$5+$6; if(NR==1){t0=t;d0=d} else if(t>t0) printf "%.1f", 100*(1-(d-d0)/(t-t0))}'); ` +
	`mem=$(awk '/^MemTotal:/{t=$2} /^MemAvailable:/{a=$2} END{if(t>0&&a!="") printf "%.0f %.0f", t*1024, a*1024}' "$R/proc/meminfo"); ` +
	`else bt=$(sysctl -n kern.boottime | sed -n 's/^{ sec = \([0-9]*\),.*/\1/p'); [ -n "$bt" ] && up=$(( $(date +%s) - bt )); ` +
	`cpu=$(ps -A -o %cpu= | awk -v n="$(sysctl -n hw.ncpu)" '{s+=$1} END{if(n>0){v=s/n; if(v>100)v=100; printf "%.1f", v}}'); t=$(sysctl -n hw.memsize); ` +
	`mem=$(vm_stat | awk -v t="$t" '/page size of/{ps=$8} /^Anonymous pages/{an=$3} /^Pages purgeable/{pu=$3} /^Pages wired down/{w=$4} /^Pages occupied by compressor/{c=$5} END{if(ps>0&&t>0) printf "%.0f %.0f", t, t-(an-pu+w+c)*ps}'); fi; ` +
	`dsk=$(df -kP "$HOME" | awk 'NR==2{printf "%.0f %.0f", $2*1024, $4*1024}'); printf 'sys %s %s %s %s\n' "${up:--}" "${cpu:--}" "${mem:-- -}" "${dsk:-- -}"; } 2>/dev/null; `

// loadLine1: 「load <1분 부하> <코어 수>」 한 줄을 내는 조각 머리(loadSnip·sysOnlySnip이 같이 쓴다)
const loadLine1 = `{ l=$(cut -d' ' -f1 /proc/loadavg 2>/dev/null) || l=$(sysctl -n vm.loadavg | awk '{print $2}'); c=$(getconf _NPROCESSORS_ONLN 2>/dev/null || sysctl -n hw.ncpu); printf 'load %s %s\n' "$l" "$c"; `

// sysOnlySnip: sysTick이 부르는 조각 — 부하와 수치만
const sysOnlySnip = loadLine1 + sysSnip + `} 2>/dev/null || :`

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

// sysCols: load.tsv 끝 일곱 칸(앞 탭 포함, 모름 「-」)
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
	return "\t" + strings.Join([]string{n(s.Up), cpu, n(s.MemT), n(s.MemF), n(s.DiskT), n(s.DiskF), at}, "\t")
}

// sysRow: load.tsv 줄의 수치 칸(칸이 없는 옛 줄·잰 때 모름이면 못 잼) — sysParse와 같은 검사
func sysRow(r Row) sysM {
	at, err := strconv.ParseInt(r.F(loSysAt), 10, 64)
	if err != nil || at <= 0 {
		return sysM{}
	}
	s := sysParse([]string{"sys", r.F(loUp), r.F(loCPU), r.F(loMemT), r.F(loMemF), r.F(loDiskT), r.F(loDiskF)})
	s.At = at
	return s
}

// sysEvery: 수치만 재는 간격(초) — 격리 점검 조각(저장소 읽기)과 같은 2분
const sysEvery = 120

// sysTick: 저장소 줄이 없는 기계(격리 점검 조각을 안 부름)는 이번 바퀴에 부하를 못 읽었고 마지막 수치가 sysEvery 넘게 묵었으면 부하·수치만
// 따로 읽는다(기계마다 한 번 동시에). 연결 안 됨·dry-run은 안 읽는다(모름)
func sysTick() {
	if dry {
		return
	}
	old := loadRecs()
	now := nowUnix()
	var wg sync.WaitGroup
	for _, mc := range machines() {
		m := mc.Name
		loadMu.Lock()
		_, have := LOADS[m]
		loadMu.Unlock()
		// 부하만 읽히고 수치를 못 재는 기계(옛 셸 등)도 바퀴마다 다시 부르지 않게 둘 가운데 나중 것으로
		if have || len(repoPaths(m)) > 0 || m != LOCAL && !connHas(m) || now-max(old[m].l.At, old[m].l.Sys.At) < sysEvery {
			continue
		}
		wg.Add(1)
		go func(m string) {
			defer wg.Done()
			if out, rc := onm(nil, m, sysOnlySnip); rc == 0 {
				if l := loadParse(out); l.OK {
					loadPut(m, l)
				}
			}
		}(m)
	}
	wg.Wait()
}
