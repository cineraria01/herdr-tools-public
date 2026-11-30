package hclane_test

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"herdr-tools/internal/clitest"
)

// 감독(superv)은 시험이 무리에 보내는 INT·TERM·HUP·QUIT(셸 Ctrl-C 꼴)에 끼어들지 않는다 — 무리의 명령이 그 신호를 스스로
// 처리해 끝내는 동안 감독이 무리째 KILL하면 시험은 명령의 종료 코드 대신 137을 본다. 옛 판은 감독의 시간 상한 `sleep`이
// 기본 처리로 그 신호에 죽어 곧바로 `kill -9 0`을 돌았다(s15s-16이 한 리눅스 기계에서 늘 137로 진 까닭, 2026-11-30).
// 명령은 그 신호를 무시하고 1초 뒤 42로 끝난다 — 감독이 끼어들면 SIGKILL로 끝난다
func TestBgSupervisorIgnoresGroupSignals(t *testing.T) {
	for name, s := range map[string]syscall.Signal{"INT": syscall.SIGINT, "TERM": syscall.SIGTERM, "HUP": syscall.SIGHUP, "QUIT": syscall.SIGQUIT} {
		t.Run(name, func(t *testing.T) {
			// 이 시험 프로세스가 그 신호를 무시한 채 떴어도 감독은 기본값으로 뜨게(Go는 fork 뒤 처리기만 기본값으로 돌린다)
			ch := make(chan os.Signal, 1)
			signal.Notify(ch, s)
			sup, hold := superv(t)
			signal.Stop(ch)
			defer func() {
				syscall.Kill(-sup.Process.Pid, syscall.SIGKILL)
				hold.Close()
				sup.Wait()
			}()
			d := clitest.TempDir(t)
			c := exec.Command("/bin/sh", "-c", `trap '' "$2"; : >"$1"; sleep 1; exit 42`, "sh", d+"/ready", name)
			c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: sup.Process.Pid}
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			clitest.WaitFile(t, d+"/ready", 30*time.Second)
			if err := syscall.Kill(-sup.Process.Pid, s); err != nil {
				t.Fatal(err)
			}
			err := c.Wait()
			if ws, ok := c.ProcessState.Sys().(syscall.WaitStatus); !ok || !ws.Exited() || ws.ExitStatus() != 42 {
				t.Errorf("무리에 %v 뒤 명령이 제 종료 코드(42)로 끝나지 않았다: %v — 감독이 무리째 KILL했다", s, err)
			}
		})
	}
}
