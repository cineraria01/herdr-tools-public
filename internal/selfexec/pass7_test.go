package selfexec

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"testing"
)

func TestStdoutPathFindsLsofOutsidePATH(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS launchd PATH(lsof=/usr/sbin/lsof) 회귀 시험")
	}
	if _, err := os.Stat("/usr/sbin/lsof"); err != nil {
		t.Skip("/usr/sbin/lsof 없음")
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	_, err := stdoutPath()
	if errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("launchd 기본 PATH에서 /usr/sbin/lsof를 찾지 못함: %v", err)
	}
}
