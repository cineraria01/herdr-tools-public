package main

// 2026-12-07 전수조사(ht-full-audit-fix) 36 실패 시험: 원격 본문 풀기는 맥·리눅스 공통 base64 -d, hc 연결은 hc machine ls --json을
// JSON으로 읽는다(정규식은 칸 차례·중첩 객체·여러 줄에 따라 연결된 기계를 「연결 안 됨」으로 봤다).

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// [36] GNU base64(-D 모름)만 있는 원격에서도 본문이 풀려 끝 표식까지 온다
func TestRemotePortableBase64(t *testing.T) {
	d := t.TempDir()
	real, err := exec.LookPath("base64")
	if err != nil {
		t.Fatal(err)
	}
	r := filepath.Join(d, "r")
	os.MkdirAll(r, 0o755)
	os.WriteFile(filepath.Join(r, "base64"), []byte("#!/bin/sh\ncase ${1-} in -D) echo \"base64: invalid option -- 'D'\" >&2; exit 1 ;; -d) shift; set -- --decode \"$@\" ;; esac\nexec '"+real+"' \"$@\"\n"), 0o755)
	// 원격 bash 대역: 풀린 본문이 이 도구의 원격 부분이면 끝 표식만(진짜 점검 명령은 돌리지 않는다)
	os.WriteFile(filepath.Join(r, "bash"), []byte("#!/bin/sh\ncase \"$2\" in *'worker-mac-check 원격 부분'*) printf 'E\\t끝\\n' ;; esac\n"), 0o755)
	os.WriteFile(filepath.Join(d, "ssh"), []byte("#!/bin/sh\nwhile [ $# -gt 0 ]; do case $1 in -o) shift 2 ;; -n) shift ;; --) shift; break ;; *) break ;; esac; done\nshift\nPATH="+r+":$PATH exec /bin/sh -c \"$*\"\n"), 0o755)
	os.WriteFile(filepath.Join(d, "hc"), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	var b bytes.Buffer
	if rc := checkOne(context.Background(), &b, settings{}, "w1"); rc != 0 || strings.Contains(b.String(), "원격 점검") {
		t.Errorf("rc %d\n%s", rc, b.String())
	}
}

// [36] 실제 hc machine ls --json 꼴(칸이 이름 차례, session이 객체일 수 있음, 들여 쓴 여러 줄)에서 연결을 읽는다
func TestHcMachineLsJSON(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "hc"), []byte(`#!/bin/sh
if [ "$1 $2" = "machine ls" ]; then
  [ "${3-}" = --json ] || { echo "w1 connected"; exit 0; }
  printf '%s\n' "$HC_LS"; exit 0
fi
case "$*" in
  *"show-keychain-info"*) echo 0 ;;
  *"echo \"\$PATH\""*) echo "/opt/homebrew/bin" ;;
  *"gh auth status"*) echo "Logged in to github.com account tester" ;;
esac
`), 0o755)
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	for _, c := range []struct {
		name, ls string
		ok       bool
	}{
		{"session 객체", `{"machines":[{"host":"h","id":"1","name":"w1","session":{"id":"s","since":1},"state":"connected","version":"0.1.22"}]}`, true},
		{"여러 줄", "{\n  \"machines\": [\n    {\n      \"name\": \"w1\",\n      \"state\": \"connected\"\n    }\n  ]\n}", true},
		{"끊김", `{"machines":[{"name":"w1","state":"disconnected"},{"name":"w1x","state":"connected"}]}`, false},
		{"못 읽음", `w1 connected`, false},
	} {
		t.Setenv("HC_LS", c.ls)
		var b bytes.Buffer
		(&checker{w: &b}).hcChecks(context.Background(), settings{brew: "/opt/homebrew/bin"}, "w1")
		if got := !strings.Contains(b.String(), "hc 기계 w1 연결 안 됨"); got != c.ok {
			t.Errorf("%s: 연결 %v, 바람 %v\n%s", c.name, got, c.ok, b.String())
		}
	}
}
