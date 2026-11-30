package workermac

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Load1: 1분 부하(리눅스 /proc/loadavg, macOS sysctl vm.loadavg). 못 읽으면 ok=false. 병합기 한가함(hc-lane merger --spec-idle)과
// 검증 부하 관문(hc-lane verify-gate)이 같은 값을 쓴다(ht-verify-load-gate — 두 곳에서 따로 재지 않는다)
func Load1() (float64, bool) {
	s := ""
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		s = string(b)
	} else if o, err := exec.Command("sysctl", "-n", "vm.loadavg").Output(); err == nil {
		s = strings.Trim(strings.TrimSpace(string(o)), "{} ")
	}
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(f[0], 64)
	return v, err == nil && v >= 0
}

// Below: 부하가 코어 수의 pct% 밑인가 — 병합기 한가함(merger_idle_load)과 검증 부하 관문(verify_load_max)의 같은 판정
func Below(load float64, cpus, pct int) bool { return load*100 < float64(pct*cpus) }
