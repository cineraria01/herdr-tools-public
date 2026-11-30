//go:build !windows

package main

// 고아를 넘겨받는 쪽 — internal/proc/adopt.go(proc.Adopters)와 같은 판정이다. 이 본문은 표준 라이브러리만 쓰므로(레인이 internal을
// 깨도 검증은 지어지게) 옮겨 둔다. macOS는 1(launchd)뿐, 리눅스는 1과 자식 거두기를 켠 조상(systemd --user 등) —
// 「부모가 1」로만 보면 리눅스에서 떼어 띄운 고아를 하나도 못 봤다(2026-11-30 ht-linux-verify). 고치면 둘 다 — 같은 답은
// adopt_test.go가 본다.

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
	adoptSet  map[int]bool
)

// adopted: ppid가 고아를 넘겨받는 쪽인가
func adopted(ppid int) bool {
	adoptOnce.Do(func() {
		adoptSet = map[int]bool{1: true}
		if runtime.GOOS == "linux" {
			if p := probeAdopter(); p > 0 {
				adoptSet[p] = true
			}
		}
	})
	return adoptSet[ppid]
}

// probeAdopter: sh가 떼어 띄운 sleep(고아)의 부모를 /proc에서 읽고 그 sleep만 끈다. 모르면 0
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
	s := string(b)
	i := strings.LastIndexByte(s, ')') // pid (comm) state ppid … — comm에 「)」가 들 수 있다
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 {
		return 0
	}
	pp, err := strconv.Atoi(f[1])
	if err != nil || pp == os.Getpid() {
		return 0
	}
	return pp
}
