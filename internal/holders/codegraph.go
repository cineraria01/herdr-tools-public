package holders

// 작업 트리 전용 CodeGraph 데몬 사전 정상 종료(2026-12-09 ht-group-lead-hardening C-4) — 레인 세션이 끝나도 그 작업 트리의
// `codegraph serve --mcp --path <작업 트리>`가 .codegraph를 쥐고 남아 hc-lane clean의 holdGate가 「쥔 프로세스」로 멈췄다(다음 바퀴까지 정리 지연).
// 쥔 프로세스 0 판정(Check)은 그대로 최종 안전망이고, 이 함수는 그 앞에서 그 작업 트리의 데몬 하나에만 SIGTERM을 보낸다.
// 이 기계 clean(holdGate 직전)과 다른 기계 clean(그 기계의 `hc-sweep --quiesce-cg`)이 같은 판정을 쓴다.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"herdr-tools/internal/proc"
)

// cgWait·cgStep: SIGTERM 뒤 끝나기를 기다리는 상한과 간격
const cgWait, cgStep = 3 * time.Second, 100 * time.Millisecond

// cgArgs: 그 pid의 명령 줄(ps -o args=) — 못 읽으면 ""(끝났거나 ps 없음). 시험이 바꾼다
var cgArgs = func(pid int) string {
	c := exec.Command("ps", "-o", "args=", "-p", strconv.Itoa(pid))
	c.Env = append(os.Environ(), "LC_ALL=C")
	b, err := proc.OutputMax(c, 2*time.Second)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// StopCodegraph: <wt>/.codegraph/daemon.pid(JSON pid·socketPath)가 가리키는 데몬이 바로 그 작업 트리의 데몬일 때만 그 pid에 SIGTERM을 보내고
// 최대 3초(100ms 간격) 끝나기를 기다린다. 「그 작업 트리의 데몬」: socketPath의 실제 경로(EvalSymlinks)가 <wt>/.codegraph/daemon.sock의 실제 경로와
// 같고, pid > 1이며, ps 명령 줄에 codegraph가 있고, 명령 줄의 --path 값이 이 작업 트리(--path 없음은 아님 — pid가 다른 작업 트리의 데몬이나
// --path 없는 MCP 클라이언트에 재사용됐을 때 오살 방지). 하나라도 아니면 보내지 않는다. 실패해도 치명이 아니다(쥔 프로세스 0은 부른 쪽 Check가 본다).
// 돌려줌: 운영 기록용 한 줄(파일이 없으면 "")
func StopCodegraph(wt string) string {
	dir := filepath.Join(wt, ".codegraph")
	b, err := os.ReadFile(filepath.Join(dir, "daemon.pid"))
	if err != nil {
		return ""
	}
	var d struct {
		PID        int    `json:"pid"`
		SocketPath string `json:"socketPath"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return "codegraph 데몬 종료 건너뜀: daemon.pid를 읽지 못함: " + err.Error()
	}
	if d.PID <= 1 {
		return fmt.Sprintf("codegraph 데몬 종료 건너뜀: pid %d", d.PID)
	}
	want, err1 := filepath.EvalSymlinks(filepath.Join(dir, "daemon.sock"))
	got, err2 := filepath.EvalSymlinks(d.SocketPath)
	if err1 != nil || err2 != nil || d.SocketPath == "" || got != want {
		return fmt.Sprintf("codegraph 데몬 종료 건너뜀: 소켓 %q가 이 작업 트리의 것이 아님(pid %d)", d.SocketPath, d.PID)
	}
	args := cgArgs(d.PID)
	if !strings.Contains(args, "codegraph") || !cgPathIs(args, wt) {
		return fmt.Sprintf("codegraph 데몬 종료 건너뜀: pid %d는 이 작업 트리의 codegraph가 아님(%q)", d.PID, cut(args, 160))
	}
	p, err := os.FindProcess(d.PID)
	if err == nil {
		err = p.Signal(syscall.SIGTERM)
	}
	if err != nil {
		return fmt.Sprintf("codegraph 데몬 pid %d에 SIGTERM 실패: %v", d.PID, err)
	}
	for end := time.Now().Add(cgWait); time.Now().Before(end); time.Sleep(cgStep) {
		if p.Signal(syscall.Signal(0)) != nil {
			return fmt.Sprintf("codegraph 데몬 pid %d 정상 종료", d.PID)
		}
	}
	return fmt.Sprintf("codegraph 데몬 pid %d가 SIGTERM 뒤 %s 안에 끝나지 않음", d.PID, cgWait)
}

// cgPathIs: 명령 줄에 --path <폴더>(또는 --path=<폴더>)가 있고 그 폴더가 wt인가(실제 경로로 견줌). --path가 없으면 거짓 — 세션별 MCP
// 클라이언트(`node …/codegraph serve --mcp`)는 --path가 없어, 데몬이 죽어 남은 daemon.pid의 pid가 클라이언트에 재사용되면 그것을 죽였다(감사 L9)
func cgPathIs(args, wt string) bool {
	f := strings.Fields(args)
	v, has := "", false
	for i, a := range f {
		switch {
		case a == "--path" && i+1 < len(f):
			v, has = f[i+1], true
		case strings.HasPrefix(a, "--path="):
			v, has = strings.TrimPrefix(a, "--path="), true
		}
	}
	return has && v != "" && same(v, wt)
}

func same(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, e1 := filepath.EvalSymlinks(a)
	rb, e2 := filepath.EvalSymlinks(b)
	return e1 == nil && e2 == nil && ra == rb
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
