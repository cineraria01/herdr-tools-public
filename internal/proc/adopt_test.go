//go:build !windows

package proc

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 고아를 넘겨받는 쪽: 1은 늘 들고, macOS는 1뿐(옛 「부모가 1」과 같은 뜻). 리눅스는 떼어 띄운 고아의 실제 부모가 집합 안에 있다
// (systemd --user처럼 자식 거두기를 켠 조상 밑에서 돌면 1이 아니다 — 그래서 「부모가 1」 고아 검사가 리눅스에서 고아를 못 봤다)
func TestAdoptersHoldRealOrphanParent(t *testing.T) {
	a := Adopters()
	if !a[1] || !Adopted(1) {
		t.Fatalf("1이 없다: %v", a)
	}
	if runtime.GOOS == "darwin" && len(a) != 1 {
		t.Fatalf("macOS는 1뿐이어야: %v", a)
	}
	out, err := exec.Command("/bin/sh", "-c", `sleep 30 </dev/null >/dev/null 2>&1 & echo $!`).Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	pr, _ := os.FindProcess(pid)
	t.Cleanup(func() { pr.Kill() })
	pp := 0
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		b, err := exec.Command("ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			t.Fatal(err)
		}
		if pp, _ = strconv.Atoi(strings.TrimSpace(string(b))); pp != os.Getpid() && pp != 0 {
			break
		}
	}
	if !Adopted(pp) {
		t.Fatalf("떼어 띄운 고아 %d의 부모 %d가 넘겨받는 쪽 %v에 없다", pid, pp, a)
	}
}
