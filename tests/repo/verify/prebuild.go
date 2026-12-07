//go:build !windows

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

// prebuildCmds: root/cmd 아래 하위 명령 폴더들을 clitest.Bin과 같은 환경·태그(-tags herdrtest, CGO_ENABLED=0, GOFLAGS/GOOS/GOARCH 비움)로
// 한 번에 병렬 빌드(동시 min(n, 8))해 임시 폴더 herdr-verify-bin.<pid>.*에 두고 .root(실제 루트 경로)를 적는다.
// cmd/ 폴더가 비었거나 없으면 조용히 건너뛰고("", 0), 빌드 실패면 알림 한 줄 뒤 폴더를 지우고 폴백("", 0),
// 신호로 끊기면 도는 빌드 무리를 끄고 폴더를 지운 뒤 128+신호로 즉시 끝난다.
func prebuildCmds(root string, n int, stop <-chan os.Signal, w *os.File) (string, int) {
	ents, err := os.ReadDir(filepath.Join(root, "cmd"))
	if err != nil {
		return "", 0
	}
	var names []string
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return "", 0
	}
	sort.Strings(names)
	dir, err := os.MkdirTemp("", fmt.Sprintf("herdr-verify-bin.%d.", os.Getpid()))
	if err != nil {
		fmt.Fprintf(w, "알림 사전 빌드 폴더를 못 만들어 조각마다 직접 짓는다: %v\n", err)
		return "", 0
	}
	buildEnv := prebuildEnv()
	par := max(1, min(n, 8))
	type buildEnd struct {
		name string
		err  error
		out  string
	}
	ends := make(chan buildEnd, len(names))
	running := map[string]int{}
	queue := slices.Clone(names)
	var firstFail, firstOut string
	var firstErr error
	t0 := time.Now()
	for len(queue) > 0 || len(running) > 0 {
		for len(queue) > 0 && len(running) < par && firstFail == "" {
			name := queue[0]
			queue = queue[1:]
			c := exec.Command("go", "build", "-tags", "herdrtest", "-o", filepath.Join(dir, name), "./cmd/"+name)
			c.Dir = root
			c.Env = buildEnv
			var buf bytes.Buffer
			c.Stdout, c.Stderr = &buf, &buf
			c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := c.Start(); err != nil {
				firstFail, firstErr = name, err
				queue = nil
				break
			}
			running[name] = c.Process.Pid
			go func(nm string, cmd *exec.Cmd, b *bytes.Buffer) {
				err := cmd.Wait()
				ends <- buildEnd{name: nm, err: err, out: b.String()}
			}(name, c, &buf)
		}
		if len(running) == 0 {
			break
		}
		select {
		case e := <-ends:
			delete(running, e.name)
			if e.err != nil && firstFail == "" {
				firstFail, firstErr, firstOut = e.name, e.err, e.out
				queue = nil
			}
		case s := <-stop:
			var live []int
			for _, pg := range running {
				live = append(live, pg)
			}
			ended := make(chan struct{}, len(live))
			go func() {
				for range live {
					<-ends
					ended <- struct{}{}
				}
			}()
			stopGroups(live, ended)
			os.RemoveAll(dir) //nolint:errcheck // 끊김 정리
			fmt.Fprintf(w, "끊김(%v) — 사전 빌드 무리를 껐다\n", s)
			return "", sigRC(s)
		}
	}
	if firstFail != "" {
		os.RemoveAll(dir) //nolint:errcheck // 실패 폴백 정리
		msg := strings.TrimSpace(firstOut)
		if msg != "" {
			msg = " " + strings.SplitN(msg, "\n", 2)[0]
		}
		fmt.Fprintf(w, "알림 사전 빌드 실패(./cmd/%s: %v%s) — 조각마다 직접 짓는다\n", firstFail, firstErr, msg)
		return "", 0
	}
	absRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		absRoot, err = filepath.Abs(root)
		if err != nil {
			absRoot = root
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".root"), []byte(absRoot+"\n"), 0o644); err != nil {
		os.RemoveAll(dir) //nolint:errcheck // 실패 폴백 정리
		fmt.Fprintf(w, "알림 사전 빌드 .root 기록 실패(%v) — 조각마다 직접 짓는다\n", err)
		return "", 0
	}
	fmt.Fprintf(w, "사전 빌드 %d개(%.1f초) — 조각에 공유\n", len(names), time.Since(t0).Seconds())
	return dir, 0
}

// prebuildEnv: clitest.Bin의 build와 같은 빌드 환경(조종 변수 제거 + CGO_ENABLED=0·GOFLAGS/GOOS/GOARCH 비움)
func prebuildEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return ctlVar(k) || k == "CGO_ENABLED" || k == "GOFLAGS" || k == "GOOS" || k == "GOARCH"
	})
	return append(env, "CGO_ENABLED=0", "GOFLAGS=", "GOOS=", "GOARCH=")
}
