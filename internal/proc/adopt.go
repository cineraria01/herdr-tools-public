package proc

// 고아를 넘겨받는 쪽(2026-11-30 ht-linux-verify): 부모가 죽은 프로세스는 macOS에서 늘 1(launchd)이 넘겨받지만, 리눅스는
// 자식 거두기(PR_SET_CHILD_SUBREAPER)를 켠 가장 가까운 조상 — systemd 사용자 관리자(systemd --user) 등 — 이 넘겨받는다.
// 「부모가 1」로만 고아를 가르면 리눅스에서는 고아를 하나도 못 본다(hc-sweep 고아 쓸기·시험 고아 점검, 검증의 고아 검사).
// 그 조상을 바깥에서 읽을 길이 없어, 리눅스에서만 짧은 sleep 하나를 떼어 띄워 넘겨받은 부모를 한 번 보고 바로 끈다.
// 같은 판정이 tests/repo/verify/adopt.go에 한 벌 더 있다(검증 본문은 표준 라이브러리만 — 고치면 둘 다, 같은 답은
// tests/repo/verify/adopt_test.go가 본다).

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

var (
	adoptOnce sync.Once
	adopters  map[int]bool
)

// Adopters: 고아를 넘겨받는 pid 집합 — 늘 1, 리눅스는 이 프로세스 아래에서 떨어진 고아를 넘겨받는 조상도(재 보지 못하면 1만)
func Adopters() map[int]bool {
	adoptOnce.Do(func() {
		adopters = map[int]bool{1: true}
		if runtime.GOOS == "linux" {
			if p := probeAdopter(); p > 0 {
				adopters[p] = true
			}
		}
	})
	return adopters
}

// Adopted: ppid가 고아를 넘겨받는 쪽인가(부모가 죽어 넘겨진 프로세스의 부모 자리)
func Adopted(ppid int) bool { return Adopters()[ppid] }

// probeAdopter: sh가 sleep을 떼어 띄우고 끝나면 sleep은 고아다 — 그 부모를 /proc에서 읽고 그 pid만 끈다. 모르면 0
func probeAdopter() int {
	out, err := exec.Command("/bin/sh", "-c", `sleep 30 </dev/null >/dev/null 2>&1 & echo $!`).Output()
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || pid <= 1 {
		return 0
	}
	if pr, err := os.FindProcess(pid); err == nil {
		defer pr.Kill() // 띄운 그 sleep만
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	// pid (comm) state ppid … — comm에 「)」가 들 수 있어 마지막 「)」 뒤부터 센다
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 {
		return 0
	}
	pp, err := strconv.Atoi(f[1])
	if err != nil || pp == os.Getpid() {
		return 0 // 이 프로세스 자신이 거두는 쪽이면 바깥 고아의 부모가 아니다
	}
	return pp
}
