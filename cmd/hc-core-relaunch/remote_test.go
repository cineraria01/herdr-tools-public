package main

// 2026-12-07 전수조사(ht-full-audit-fix) 43: 원격 조각(remote.sh)이 멈춘(SIGSTOP) herdr-core connect를 남기지 않는다.
// launchd 대역: bootstrap은 plist의 안쪽 작업을 배경으로 띄우고, print는 그 작업이 살아 있으면 state = running, bootout은 TERM 뒤 1초에 KILL
// (launchd의 끝내기 꼴). 「connect」는 이 시험이 띄운 sleep 하나(정확한 pid — 끝에 거둔다)

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func remoteRig(t *testing.T, restartSec string) (home string, conn *exec.Cmd, run func() (string, error)) {
	t.Helper()
	home = t.TempDir()
	b := filepath.Join(home, ".local/bin")
	os.MkdirAll(b, 0o755)
	st := filepath.Join(home, "st")
	os.MkdirAll(st, 0o755)
	w := func(p, body string) {
		if err := os.WriteFile(p, []byte("#!/bin/bash\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w(filepath.Join(b, "herdr-core"), "exit 0")
	w(filepath.Join(b, "pgrep"), `case "$*" in *"herdr-core connect"*) cat "$ST/conn" ;; esac; exit 0`)
	w(filepath.Join(b, "launchctl"), `case $1 in
  bootstrap) p=$(sed -n 's:.*<string>\(.*core-restart.sh\)</string>.*:\1:p' "$3"); bash "$p" >/dev/null 2>&1 & echo $! >"$ST/job"; echo "bootstrap" >>"$ST/log" ;;
  print) j=$(cat "$ST/job" 2>/dev/null); [ -n "$j" ] && kill -0 "$j" 2>/dev/null || { echo "	state = not running"; exit 0; }; echo "	state = running" ;;
  bootout) j=$(cat "$ST/job" 2>/dev/null); echo "bootout" >>"$ST/log"; [ -n "$j" ] && { kill -TERM "$j" 2>/dev/null; sleep 1; kill -KILL "$j" 2>/dev/null; }; exit 0 ;;
esac`)
	w(filepath.Join(home, "loginsh"), "sleep "+restartSec) // 로그인 셸에서 도는 server restart --fresh 대역
	conn = exec.Command("sleep", "120")
	if err := conn.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Process.Kill(); conn.Wait() })
	os.WriteFile(filepath.Join(st, "conn"), []byte(strconv.Itoa(conn.Process.Pid)+"\n"), 0o644)
	run = func() (string, error) {
		c := exec.Command("bash", "-s")
		c.Stdin = strings.NewReader(remote)
		c.Env = append(os.Environ(), "HOME="+home, "ST="+st, "SHELL="+filepath.Join(home, "loginsh"), "PATH="+b+":/usr/bin:/bin")
		o, err := c.CombinedOutput()
		return string(o), err
	}
	return home, conn, run
}

func procState(t *testing.T, pid int) string {
	t.Helper()
	o, _ := exec.Command("ps", "-o", "state=", "-p", strconv.Itoa(pid)).Output()
	return strings.TrimSpace(string(o))
}

// [43] 안쪽 재시작이 10초를 넘겨도 바깥이 끊지 않고 끝을 기다린다 — connect는 풀려 있다(옛 판: 10초 뒤 bootout → 앞에서 돌던 재시작 탓에
// TERM 덫이 미뤄지다 KILL로 덫 없이 죽어 connect가 멈춘 채 남았다)
func TestRemoteWaitsInnerAndResumesConnect(t *testing.T) {
	_, conn, run := remoteRig(t, "11")
	out, err := run()
	if s := procState(t, conn.Process.Pid); err != nil || strings.HasPrefix(s, "T") {
		t.Fatalf("connect 상태 %q (T = 멈춤) err %v\n%s", s, err, out)
	}
}

// [43] 안쪽 작업이 덫 없이(KILL) 죽어도 바깥 안전망이 이 사용자의 connect를 푼다
func TestRemoteInnerKilledResumes(t *testing.T) {
	_, conn, run := remoteRig(t, "0; kill -KILL $PPID")
	out, err := run()
	if s := procState(t, conn.Process.Pid); err != nil || strings.HasPrefix(s, "T") {
		t.Fatalf("connect 상태 %q err %v\n%s", s, err, out)
	}
}

// [43] 앞 회차 작업이 아직 돌면 plist·스크립트를 덮지도 끊지도 않고 멈춘다. 끝나 실려만 있는 앞 작업은 먼저 내린 뒤 올린다(bootstrap 실패 방지)
func TestRemotePreviousJob(t *testing.T) {
	home, conn, run := remoteRig(t, "0")
	st := filepath.Join(home, "st")
	prev := exec.Command("sleep", "30")
	if err := prev.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { prev.Process.Kill(); prev.Wait() }()
	os.WriteFile(filepath.Join(st, "job"), []byte(strconv.Itoa(prev.Process.Pid)+"\n"), 0o644)
	out, err := run()
	if err == nil || !strings.Contains(out, "아직 돈다") || strings.Contains(readFile(filepath.Join(st, "log")), "bootstrap") {
		t.Fatalf("앞 작업이 도는데: err %v\n%s\n%s", err, out, readFile(filepath.Join(st, "log")))
	}
	prev.Process.Kill()
	prev.Wait()
	out, err = run()
	if lg := readFile(filepath.Join(st, "log")); err != nil || !strings.HasPrefix(lg, "bootout\nbootstrap\n") {
		t.Fatalf("앞 작업이 끝난 뒤: err %v 기록 %q\n%s", err, lg, out)
	}
	if s := procState(t, conn.Process.Pid); strings.HasPrefix(s, "T") {
		t.Fatalf("connect 멈춘 채: %q", s)
	}
}

func readFile(p string) string { b, _ := os.ReadFile(p); return string(b) }
