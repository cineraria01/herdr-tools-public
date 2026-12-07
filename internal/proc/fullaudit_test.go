//go:build !windows

package proc

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// gateGo: gate로 감싸 띄우고 「go」를 보낸 뒤 종료 코드
func gateGo(t *testing.T, c *exec.Cmd) int {
	t.Helper()
	w, err := gate(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	c.ExtraFiles[len(c.ExtraFiles)-1].Close()
	if _, err := w.WriteString("go\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	return Code(c.Wait())
}

// withGateSh: 게이트 셸을 그 이름(PATH에서 찾음)으로 — 없으면 지금 값 그대로
func withGateSh(t *testing.T, name string) {
	t.Helper()
	old := gateSh
	t.Cleanup(func() { gateSh = old })
	if p, err := exec.LookPath(name); err == nil {
		gateSh = p
	}
}

// ht-full-audit-fix 6: 물려줄 파일이 많아 게이트 관이 fd 10 이상이면 POSIX sh(dash — 리눅스 /bin/sh)의 재지정은 한 자리 fd만 받아 문법
// 오류로 죽었다. macOS에도 있는 dash를 게이트 셸로 세워 리눅스와 같은 조건에서 본다
func TestGateTwoDigitFD(t *testing.T) {
	withGateSh(t, "dash")
	d := t.TempDir()
	c := exec.Command("sh", "-c", `touch "$1"`, "sh", d+"/ran")
	for i := 0; i < 8; i++ { // fd 3~10 — 게이트 관은 11
		f, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		c.ExtraFiles = append(c.ExtraFiles, f)
	}
	if rc := gateGo(t, c); rc != 0 {
		t.Fatalf("두 자리 fd 게이트(%s): 종료 %d", gateSh, rc)
	}
	if _, err := os.Stat(d + "/ran"); err != nil {
		t.Fatal("명령이 돌지 않았다")
	}
}

// ht-full-audit-fix 6: Args가 빈 Cmd(Path만 — exec는 Path를 argv[0]으로 쓴다)를 감싸도 패닉 없이 돈다. 원래 Args[0]은 argv[0]으로 간다
// (bash 게이트 — macOS /bin/sh. POSIX sh는 argv[0]을 정할 길이 없어 그때는 경로)
func TestGateArgs(t *testing.T) {
	if rc := gateGo(t, &exec.Cmd{Path: "/usr/bin/true"}); rc != 0 {
		t.Fatalf("Args 없는 명령: 종료 %d", rc)
	}
	withGateSh(t, "bash")
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir() + "/a0"
	c := &exec.Cmd{Path: sh, Args: []string{"myname", "-c", `ps -o args= -p $$ >"$1"; :`, "x0", out}}
	if rc := gateGo(t, c); rc != 0 {
		t.Fatalf("종료 %d", rc)
	}
	if b, err := os.ReadFile(out); err != nil || !strings.HasPrefix(string(b), "myname -c ") {
		t.Fatalf("argv[0]이 원래 Args[0]이 아니다: %q %v", b, err)
	}
}
