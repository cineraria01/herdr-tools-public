package main

import (
	"os/exec"
	"strconv"
)

// lockfArgv: 「lockf [-k] [-s] [-t 초] <파일> <명령…>」(macOS lockf(1) — 제품 잠금 lockx와 같은 flock(2))을 이 기계에서 도는 argv로.
// lockf가 있으면 그대로, 없으면(리눅스) flock(1)로 옮긴다: -t 0 → -n, -t N → -w N, 바쁨은 lockf처럼 종료 75(-E 75). -k·-s는 뜻이
// 없어 뺀다(flock은 잠금 파일을 지우지 않고 말이 없다). tests/hcfill의 같은 이름 도우미와 같은 글
func lockfArgv(args ...string) []string {
	if _, err := exec.LookPath("lockf"); err == nil {
		return append([]string{"lockf"}, args...)
	}
	out := []string{"flock", "-E", "75"}
	for len(args) > 0 {
		switch args[0] {
		case "-k", "-s":
			args = args[1:]
			continue
		case "-t":
			if n, err := strconv.Atoi(args[1]); err == nil && n == 0 {
				out = append(out, "-n")
			} else {
				out = append(out, "-w", args[1])
			}
			args = args[2:]
			continue
		}
		break
	}
	return append(out, args...)
}
