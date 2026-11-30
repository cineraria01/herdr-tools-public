//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/proc"
)

// 고아를 넘겨받는 쪽의 두 벌(이 꾸러미 adopt.go · internal/proc/adopt.go)이 같은 답을 낸다 — 같은 집합, 그리고 지금 떼어 띄운
// 고아의 실제 부모를 둘 다 넘겨받는 쪽으로 본다(시험 파일은 internal을 가져와도 된다: 표준 라이브러리 규칙은 본문만)
func TestAdoptedMatchesProc(t *testing.T) {
	adopted(0) // 집합을 잰다
	if want := proc.Adopters(); len(adoptSet) != len(want) {
		t.Fatalf("집합이 다르다: verify %v · proc %v", adoptSet, want)
	} else {
		for p := range want {
			if !adoptSet[p] {
				t.Fatalf("집합이 다르다: verify %v · proc %v", adoptSet, want)
			}
		}
	}
	out, err := exec.Command("/bin/sh", "-c", `sleep 30 </dev/null >/dev/null 2>&1 & echo $!`).Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	if pr, err := os.FindProcess(pid); err == nil {
		t.Cleanup(func() { pr.Kill() }) //nolint:errcheck // 띄운 그 sleep만
	}
	pp := 0
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		b, err := exec.Command("ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			t.Fatal(err)
		}
		if pp, _ = strconv.Atoi(strings.TrimSpace(string(b))); pp != 0 && pp != os.Getpid() {
			break
		}
	}
	if !adopted(pp) || !proc.Adopted(pp) {
		t.Fatalf("고아 %d의 부모 %d: verify %v · proc %v", pid, pp, adopted(pp), proc.Adopted(pp))
	}
}
