//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// 사전 빌드 ①: cmd/* 폴더가 있으면 조각 단계 전에 병렬 빌드해 .root를 적고 조각에 HERDR_VERIFY_BINDIR로 넘기며 끝에 지운다
func TestPrebuildCmdsAndCleanup(t *testing.T) {
	R, B := tmp(t), t.TempDir()
	for _, n := range []string{"alpha", "beta", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(R, "cmd", n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(R, "cmd", "notdir"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	buildLog := filepath.Join(B, "build.log")
	shardLog := filepath.Join(B, "shard.log")
	fake := `#!/bin/sh
case "$*" in
  'list ./...') printf 'herdr-tools/a\n' ;;
  build*)
    echo "ENV CGO=$CGO_ENABLED GOFLAGS=[$GOFLAGS] GOOS=[$GOOS] GOARCH=[$GOARCH] ARGS=$*" >>'` + buildLog + `'
    out=
    for a in "$@"; do
      if [ "$prev" = -o ]; then out=$a; fi
      prev=$a
    done
    printf '#!/bin/sh\necho built\n' >"$out"
    chmod +x "$out" ;;
  *' herdr-tools/a')
    r=$(cat "$HERDR_VERIFY_BINDIR/.root" 2>/dev/null)
    lsbin=$(ls "$HERDR_VERIFY_BINDIR" 2>/dev/null | tr '\n' ',')
    echo "BINDIR=$HERDR_VERIFY_BINDIR ROOT=$r FILES=$lsbin" >>'` + shardLog + `' ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(B, "go"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", B+":"+os.Getenv("PATH"))
	t.Setenv("HERDR_VERIFY_NO_LOCK", "1")
	t.Setenv("HERDR_VERIFY_ALL", "")
	t.Setenv("HERDR_VERIFY_JOBS", "4")
	t.Setenv("CGO_ENABLED", "1")
	t.Setenv("GOFLAGS", "-mod=readonly")

	f, read := outFile(t)
	rc := verify(R, nil, make(chan os.Signal), f)
	out := read()
	if rc != 0 {
		t.Fatalf("통과여야 rc=%d\n%s", rc, out)
	}
	bbytes, _ := os.ReadFile(buildLog)
	bl := string(bbytes)
	if !strings.Contains(bl, "CGO=0 GOFLAGS=[] GOOS=[] GOARCH=[] ARGS=build -tags herdrtest -o ") ||
		!strings.Contains(bl, "./cmd/alpha") || !strings.Contains(bl, "./cmd/beta") ||
		strings.Contains(bl, ".hidden") || strings.Contains(bl, "notdir") {
		t.Errorf("사전 빌드 환경·대상이 맞아야\n%s", bl)
	}
	sbytes, _ := os.ReadFile(shardLog)
	sl := strings.TrimSpace(string(sbytes))
	if !strings.Contains(sl, "ROOT="+R) || !strings.Contains(sl, "FILES=alpha,beta,") {
		t.Errorf("조각이 .root와 빌드된 도구를 받아야: %q\n%s", sl, out)
	}
	_, rest, _ := strings.Cut(sl, "BINDIR=")
	dir, _, _ := strings.Cut(rest, " ")
	if dir == "" {
		t.Fatalf("BINDIR이 비었다: %q", sl)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("verify 끝나면 사전 빌드 폴더를 지워야: %s (%v)", dir, err)
	}
}

// 사전 빌드 ②: 빌드 실패 시 알림 한 줄 뒤 사전 빌드 폴더를 지우고 HERDR_VERIFY_BINDIR 없이 폴백 통과
func TestPrebuildFailFallback(t *testing.T) {
	R, B := tmp(t), t.TempDir()
	if err := os.MkdirAll(filepath.Join(R, "cmd", "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	shardLog := filepath.Join(B, "shard.log")
	fake := `#!/bin/sh
case "$*" in
  'list ./...') printf 'herdr-tools/a\n' ;;
  build*) echo "compile err" >&2; exit 1 ;;
  *' herdr-tools/a') echo "BINDIR=${HERDR_VERIFY_BINDIR:-none}" >>'` + shardLog + `' ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(B, "go"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", B+":"+os.Getenv("PATH"))
	t.Setenv("HERDR_VERIFY_NO_LOCK", "1")
	t.Setenv("HERDR_VERIFY_ALL", "")
	t.Setenv("HERDR_VERIFY_JOBS", "2")
	t.Setenv("HERDR_VERIFY_BINDIR", "/should/be/scrubbed")

	f, read := outFile(t)
	rc := verify(R, nil, make(chan os.Signal), f)
	out := read()
	if rc != 0 || !strings.Contains(out, "알림 사전 빌드 실패") {
		t.Fatalf("실패 폴백으로 통과·알림이어야 rc=%d\n%s", rc, out)
	}
	sbytes, _ := os.ReadFile(shardLog)
	if got := strings.TrimSpace(string(sbytes)); got != "BINDIR=none" {
		t.Errorf("폴백 시 조각에 HERDR_VERIFY_BINDIR이 없어야: %q", got)
	}
}

// 사전 빌드 ③: 신호로 끊기면 도는 빌드 무리를 끄고 128+신호로 즉시 종료
func TestPrebuildSignal(t *testing.T) {
	R, B := tmp(t), t.TempDir()
	if err := os.MkdirAll(filepath.Join(R, "cmd", "slow"), 0o755); err != nil {
		t.Fatal(err)
	}
	started := filepath.Join(B, "started")
	fake := "#!/bin/sh\nif [ \"$1\" = build ]; then touch '" + started + "'; exec sleep 300; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(B, "go"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", B+":"+os.Getenv("PATH"))
	stop := make(chan os.Signal, 1)
	f, read := outFile(t)
	done := make(chan int, 1)
	go func() {
		_, rc := prebuildCmds(R, 2, stop, f)
		done <- rc
	}()
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(started); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	stop <- syscall.SIGTERM
	select {
	case rc := <-done:
		if rc != 143 {
			t.Fatalf("신호 끊김 143이어야 rc=%d\n%s", rc, read())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("사전 빌드 끊김 뒤 돌아오지 않음")
	}
}
