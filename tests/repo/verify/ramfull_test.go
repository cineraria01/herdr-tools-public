//go:build !windows

package main

// ht-full-audit-fix 1: 메모리 디스크 ENOSPC 거짓 실패 — ① Go 짓기 작업 폴더(GOTMPDIR)는 메모리 디스크가 아니라 원래 임시 폴더 아래 이 검증만의
// 폴더(끝에 지움) ② 기본 크기는 코어 수 × ramPerCoreMB, 기계 메모리 1/4에서 다른 검증의 메모리 디스크를 뺀 몫까지 ③ 조각이 ENOSPC로
// 실패하면 메모리 디스크를 떼고 그 조각을 보통 임시 폴더로 다시 — 가짜 hdiutil·diskutil·go(PATH 앞)로

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeGo: 조각(herdr-tools/a)이 부를 때마다 「TMPDIR=… GOTMPDIR=…」 한 줄을 적고, FAKE_FULL이 있으면 TMPDIR이 볼륨 뿌리 아래일 때 ENOSPC로
// 실패한다. GOTMPDIR이 있으면 그 폴더가 있는지도 적는다
func fakeGo(t *testing.T) (R string, golog func() string) {
	t.Helper()
	R, B := tmp(t), t.TempDir()
	lg := B + "/golog"
	fake := "#!/bin/sh\ncase \"$*\" in\n  'list ./...') printf 'herdr-tools/a\\n' ;;\n" +
		"  *' herdr-tools/a') g=-; [ -n \"${GOTMPDIR-}\" ] && [ -d \"$GOTMPDIR\" ] && g=dir\n" +
		"    echo \"TMPDIR=$TMPDIR GOTMPDIR=${GOTMPDIR-} $g\" >>'" + lg + "'\n" +
		"    case $TMPDIR in \"$FAKE_VOLROOT\"/*) [ -n \"${FAKE_FULL-}\" ] && { echo 'x_test.go:1: write a: no space left on device'; echo '--- FAIL: TestX (0.00s)'; exit 1; } ;; esac ;;\n" +
		"esac\nexit 0\n"
	if err := os.WriteFile(B+"/go", []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", B+":"+os.Getenv("PATH"))
	t.Setenv("HERDR_VERIFY_ALL", "")
	t.Setenv("HERDR_VERIFY_JOBS", "")
	t.Setenv("HERDR_VERIFY_NO_LOCK", "1")
	t.Setenv("FAKE_FULL", "")
	return R, func() string { b, _ := os.ReadFile(lg); return string(b) }
}

func TestRAMGoTmpOffDisk(t *testing.T) {
	_, calls := fakeRAM(t)
	R, golog := fakeGo(t)
	f, read := outFile(t)
	if rc := verify(R, nil, make(chan os.Signal), f); rc != 0 {
		t.Fatalf("rc=%d\n%s\n%s", rc, calls(), read())
	}
	l := strings.TrimSpace(golog())
	vol := filepath.Join(volRoot, ramPrefix+strconv.Itoa(os.Getpid()))
	_, rest, _ := strings.Cut(l, " GOTMPDIR=")
	g, _, _ := strings.Cut(rest, " ")
	if !strings.HasPrefix(l, "TMPDIR="+vol+"/t/ ") || g == "" || strings.HasPrefix(g, vol) || !strings.HasSuffix(l, " dir") {
		t.Fatalf("TMPDIR은 메모리 디스크, GOTMPDIR은 그 밖의 있는 폴더여야: %q", l)
	}
	if _, err := os.Stat(g); !os.IsNotExist(err) {
		t.Errorf("끝나면 GOTMPDIR을 지워야: %v", err)
	}
}

func TestRAMDefaultSize(t *testing.T) {
	for _, c := range []struct {
		name    string
		cores   int
		mem     int64
		otherMB int64 // 산 다른 검증의 메모리 디스크
		want    string
	}{
		{"코어 수 × 몫", 4, 32 << 30, 0, "ram://" + strconv.Itoa(4*ramPerCoreMB<<11)},
		{"1/4에서 다른 검증 몫을 뺌", 4, 4 << 30, 700, "ram://" + strconv.Itoa((1024-700)<<11)},
		{"남은 몫이 조각 하나 몫 아래 — 안 씀", 4, 4 << 30, 1000, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, calls := fakeRAM(t)
			os.Unsetenv("HERDR_VERIFY_RAMTMP")
			oc := numCPU
			numCPU = func() int { return c.cores }
			memBytes = func() int64 { return c.mem }
			t.Cleanup(func() { numCPU = oc })
			if c.otherMB > 0 {
				live := os.Getppid()
				extra := "================================================\nimage-path      : ram://x\nblockcount      : " +
					strconv.FormatInt(c.otherMB<<11, 10) + "\n/dev/disk30\t\t\n/dev/disk30s1\tGUID\t" + volRoot + "/" + ramPrefix + strconv.Itoa(live) + "\n"
				if err := os.WriteFile(filepath.Join(st, "extra"), []byte(extra), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			f, read := outFile(t)
			r := ramSetup(f)
			defer r.teardown(f)
			log := calls()
			if c.want == "" {
				if r != nil || strings.Contains(log, "attach") || !strings.Contains(read(), "알림 메모리 디스크 안 씀") {
					t.Fatalf("안 써야\n%s\n%s", log, read())
				}
				return
			}
			if r == nil || !strings.Contains(log, "hdiutil attach -nomount "+c.want+"\n") {
				t.Fatalf("%s 로 붙여야\n%s\n%s", c.want, log, read())
			}
		})
	}
}

func TestRAMFullFallback(t *testing.T) {
	_, calls := fakeRAM(t)
	R, golog := fakeGo(t)
	t.Setenv("FAKE_FULL", "1")
	f, read := outFile(t)
	rc := verify(R, nil, make(chan os.Signal), f)
	out, log := read(), calls()
	ls := strings.Split(strings.TrimSpace(golog()), "\n")
	if rc != 0 || len(ls) != 2 || !strings.HasPrefix(ls[0], "TMPDIR="+volRoot) || strings.HasPrefix(ls[1], "TMPDIR="+volRoot) {
		t.Fatalf("메모리 디스크에서 ENOSPC → 보통 임시 폴더로 다시 통과여야 rc=%d\n%s\n%s\n%s", rc, golog(), log, out)
	}
	if !strings.Contains(out, "보통 임시 폴더로 다시") || strings.Count(log, "hdiutil detach") != 1 ||
		strings.Index(out, "메모리 디스크 사용량") > strings.Index(out, "-- 보통 임시 폴더로 다시") {
		t.Fatalf("다시 돌기 전에 한 번 떼야\n%s\n%s", log, out)
	}
}
