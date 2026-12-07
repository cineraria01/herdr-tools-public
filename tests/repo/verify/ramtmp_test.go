//go:build !windows

package main

// 메모리 디스크(ramtmp.go)의 계약 — 가짜 hdiutil·diskutil(PATH 앞)로: 포맷 전 확인 ①②③ 하나라도 아니면 포맷 명령이 한 번도 안 불림 ·
// 떼기는 메모리 디스크 이미지일 때만 · 켬이면 조각의 TMPDIR이 그 볼륨이고 끝(신호로 끝날 때도)에 뗌 · 끔·macOS 아님·너무 큼이면 아무
// 명령도 안 부름 · 만들기 실패·시간 넘김이면 한 줄 알리고 보통 임시 폴더로 끝까지 · 죽은 pid의 남은 디스크만 치움.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeDisk: 상태는 $FAKE_ST(sectors·mounted·extra), 부름은 $FAKE_ST/log 한 줄씩. 붙인 장치는 늘 /dev/disk9
const fakeDisk = `#!/bin/bash
st=$FAKE_ST
me=$(basename "$0")
echo "$me $*" >>"$st/log"
case "$me $1" in
"hdiutil attach")
  [ -n "${FAKE_ATTACH_SLEEP-}" ] && exec sleep "$FAKE_ATTACH_SLEEP"
  [ "${FAKE_ATTACH_RC:-0}" = 0 ] || exit 1
  echo "${3#ram://}" >"$st/sectors"
  if [ -n "${FAKE_ATTACH_OUT+x}" ]; then printf '%b' "$FAKE_ATTACH_OUT"; else printf '/dev/disk9          \t                               \t\n'; fi ;;
"hdiutil info")
  printf 'framework       : 1\n'
  [ -f "$st/extra" ] && cat "$st/extra"
  if [ -f "$st/sectors" ]; then
    printf '================================================\nimage-path      : %s\nblockcount      : %s\nblocksize       : 512\n' \
      "${FAKE_IMAGE_PATH:-ram://$(cat "$st/sectors")}" "${FAKE_BLOCKS:-$(cat "$st/sectors")}"
    printf '/dev/disk9\t\t\n'
    [ -n "${FAKE_PREMOUNT-}" ] && printf '/dev/disk10s1\tX\t%s\n' "$FAKE_PREMOUNT"
    [ -f "$st/mounted" ] && printf '/dev/disk10\tGUID\t\n/dev/disk10s1\tGUID\t%s\n' "$(cat "$st/mounted")"
  fi
  exit 0 ;;
"diskutil erasevolume")
  [ "${FAKE_ERASE_RC:-0}" = 0 ] || exit 1
  mkdir -p "$FAKE_VOLROOT/$3" && echo "$FAKE_VOLROOT/$3" >"$st/mounted" ;;
"hdiutil detach")
  [ "${FAKE_DETACH_RC:-0}" = 0 ] || exit 1
  [ "$2" = /dev/disk9 ] && rm -f "$st/sectors" "$st/mounted"
  exit 0 ;;
esac
`

// fakeRAM: 가짜 hdiutil·diskutil과 볼륨 뿌리를 차리고 (상태 폴더, 부름 기록 읽기)
func fakeRAM(t *testing.T) (string, func() string) {
	t.Helper()
	B, st, V := t.TempDir(), t.TempDir(), tmp(t)
	for _, n := range []string{"hdiutil", "diskutil"} {
		if err := os.WriteFile(filepath.Join(B, n), []byte(fakeDisk), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", B+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_ST", st)
	t.Setenv("FAKE_VOLROOT", V)
	t.Setenv("HERDR_VERIFY_RAMTMP", "64")
	for _, k := range []string{"FAKE_ATTACH_SLEEP", "FAKE_ATTACH_RC", "FAKE_IMAGE_PATH", "FAKE_BLOCKS", "FAKE_PREMOUNT", "FAKE_ERASE_RC", "FAKE_DETACH_RC"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	os.Unsetenv("FAKE_ATTACH_OUT")
	oGoos, oVol, oTO, oMem := goos, volRoot, ramTimeout, memBytes
	goos, volRoot, ramTimeout, memBytes = "darwin", V, 10*time.Second, func() int64 { return 32 << 30 }
	t.Cleanup(func() { goos, volRoot, ramTimeout, memBytes = oGoos, oVol, oTO, oMem })
	return st, func() string { b, _ := os.ReadFile(filepath.Join(st, "log")); return string(b) }
}

// 붙이기 출력이 이상하거나 확인 ①②③ 하나라도 아니면: 포맷 명령이 한 번도 안 불리고 nil. 떼기는 ①(메모리 디스크)일 때만
func TestRAMRefusesFormat(t *testing.T) {
	for _, c := range []struct {
		name, env, val string
		detach         bool
	}{
		{"빈 출력", "FAKE_ATTACH_OUT", "", false},
		{"여러 줄", "FAKE_ATTACH_OUT", `/dev/disk9\t\t\n/dev/disk10\t\t\n`, false},
		{"다른 꼴", "FAKE_ATTACH_OUT", `disk9\n`, false},
		{"조각 장치", "FAKE_ATTACH_OUT", `/dev/disk9s1\t\t\n`, false},
		{"마운트 칸", "FAKE_ATTACH_OUT", `/dev/disk9\tGUID\t/Volumes/x\n`, false},
		{"① 메모리 디스크 아님", "FAKE_IMAGE_PATH", "/Users/x/disk.dmg", false},
		{"② 크기 다름", "FAKE_BLOCKS", "2048", true},
		{"③ 이미 마운트됨", "FAKE_PREMOUNT", "/Volumes/other", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, calls := fakeRAM(t)
			t.Setenv(c.env, c.val)
			f, read := outFile(t)
			r := ramSetup(f)
			log := calls()
			if r != nil || strings.Contains(log, "erasevolume") || !strings.Contains(read(), "알림 메모리 디스크를 못 만들어") {
				t.Errorf("포맷 없이 nil·알림이어야 r=%v\n%s\n%s", r, log, read())
			}
			if got := strings.Contains(log, "hdiutil detach /dev/disk9"); got != c.detach {
				t.Errorf("떼기 %v여야 %v\n%s", c.detach, got, log)
			}
		})
	}
}

// verifyFake: 가짜 go(TestPlan과 같은 꼴, 부를 때마다 「TMPDIR=… 인자」 한 줄)로 verify를 돌릴 준비. 조각은 herdr-tools/a 하나.
// sleepShard면 조각이 started 파일을 쓰고 5분 잔다
func verifyFake(t *testing.T, sleepShard bool) (golog func() string, run func(stop chan os.Signal) (int, string)) {
	t.Helper()
	R, B := tmp(t), t.TempDir()
	lg := B + "/golog"
	shard := ""
	if sleepShard {
		shard = "  *' herdr-tools/a') touch '" + B + "/started'; exec sleep 300 ;;\n"
	}
	fake := "#!/bin/sh\necho \"TMPDIR=$TMPDIR BOOT=$HERDR_VERIFY_BOOT_TMPDIR $*\" >>'" + lg + "'\ncase \"$*\" in\n" + shard +
		"  'list ./...') printf 'herdr-tools/a\\n' ;;\nesac\nexit 0\n"
	if err := os.WriteFile(B+"/go", []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", B+":"+os.Getenv("PATH"))
	t.Setenv("HERDR_VERIFY_ALL", "")
	t.Setenv("HERDR_VERIFY_JOBS", "")
	t.Setenv("HERDR_VERIFY_NO_LOCK", "1")
	golog = func() string { b, _ := os.ReadFile(lg); return string(b) }
	run = func(stop chan os.Signal) (int, string) {
		f, read := outFile(t)
		if stop == nil {
			stop = make(chan os.Signal)
		}
		return verify(R, nil, stop, f), read()
	}
	if sleepShard {
		t.Setenv("VERIFY_STARTED", B+"/started")
	}
	return golog, run
}

// shardLine: 가짜 go 기록에서 조각(herdr-tools/a) 줄
func shardLine(log string) string {
	for _, l := range strings.Split(log, "\n") {
		if strings.HasSuffix(l, " herdr-tools/a") {
			return l
		}
	}
	return ""
}

// 켬: 조각의 TMPDIR이 그 볼륨의 t/, 원래 임시 폴더는 HERDR_VERIFY_BOOT_TMPDIR, 홀로 도는 cotenant·싼 단계는 그대로, 끝에 뗌
func TestRAMOn(t *testing.T) {
	_, calls := fakeRAM(t)
	golog, run := verifyFake(t, false)
	rc, out := run(nil)
	vol := filepath.Join(volRoot, ramPrefix+strconv.Itoa(os.Getpid()))
	sl, log := shardLine(golog()), calls()
	if rc != 0 || !strings.HasPrefix(sl, "TMPDIR="+vol+"/t/ BOOT="+os.TempDir()+" ") {
		t.Errorf("조각 TMPDIR이 메모리 디스크여야 rc=%d\n%s\n%s", rc, golog(), out)
	}
	for _, l := range strings.Split(golog(), "\n") {
		if l != sl && strings.Contains(l, vol) {
			t.Errorf("조각 밖 단계는 메모리 디스크가 아니어야: %s", l)
		}
	}
	for _, l := range strings.Split(out, "\n") {
		if (strings.HasPrefix(l, "== [") || strings.HasPrefix(l, "-- [")) && (strings.Contains(l, vol) || strings.Contains(l, "HERDR_VERIFY_BOOT_TMPDIR")) {
			t.Errorf("조각 이름표에 메모리 디스크 환경이 없어야(단계 앞 한 줄이 알린다): %s", l)
		}
	}
	if _, err := os.Stat(vol + "/.metadata_never_index"); err != nil {
		t.Errorf(".metadata_never_index가 있어야: %v", err)
	}
	if !strings.Contains(log, "diskutil erasevolume APFS "+ramPrefix+strconv.Itoa(os.Getpid())+" /dev/disk9") ||
		!strings.HasSuffix(log, "hdiutil detach /dev/disk9\n") || strings.Count(log, "hdiutil detach") != 1 {
		t.Errorf("포맷 한 번·끝에 뗌 한 번이어야\n%s", log)
	}
	if !strings.Contains(out, "메모리 디스크 사용량 최대 ") || strings.Index(out, "메모리 디스크 사용량") > strings.Index(out, "검증 시간") {
		t.Errorf("사용량 줄이 검증 시간 줄 앞에\n%s", out)
	}
}

// 끝에 뗄 때 그 장치에 우리 볼륨이 마운트돼 있지 않으면(누가 바꿈) 떼지 않고 알림 한 줄
func TestRAMTeardownNeedsOurVolume(t *testing.T) {
	st, calls := fakeRAM(t)
	f, read := outFile(t)
	r := ramSetup(f)
	if r == nil {
		t.Fatalf("만들어야\n%s\n%s", calls(), read())
	}
	if err := os.WriteFile(filepath.Join(st, "mounted"), []byte(volRoot+"/someone-else\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.teardown(f)
	if strings.Contains(calls(), "hdiutil detach") || !strings.Contains(read(), "알림 메모리 디스크를 못 뗐다") {
		t.Errorf("우리 볼륨이 아니면 안 떼야\n%s\n%s", calls(), read())
	}
}

// 끔·macOS 아님·기계 메모리의 1/4을 넘음: 아무 명령도 안 부르고 조각 TMPDIR은 그대로
func TestRAMOff(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(t *testing.T)
		note string
	}{
		{"HERDR_VERIFY_RAMTMP=0", func(t *testing.T) { t.Setenv("HERDR_VERIFY_RAMTMP", "0") }, ""},
		{"지원 안 하는 OS", func(t *testing.T) { goos = "freebsd" }, ""},
		{"너무 큼", func(t *testing.T) { memBytes = func() int64 { return 128 << 20 } }, "1/4을 넘는다"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, calls := fakeRAM(t)
			c.set(t)
			golog, run := verifyFake(t, false)
			rc, out := run(nil)
			if rc != 0 || calls() != "" || strings.Contains(shardLine(golog()), volRoot) || !strings.Contains(out, c.note) {
				t.Errorf("아무 명령 없이 통과여야 rc=%d\n%s\n%s", rc, calls(), out)
			}
		})
	}
}

// 만들기 실패·시간 넘김·포맷 실패: 한 줄 알리고 보통 임시 폴더로 끝까지 통과
func TestRAMFallback(t *testing.T) {
	for _, c := range []struct{ name, env, val, note string }{
		{"붙이기 실패", "FAKE_ATTACH_RC", "1", "알림 메모리 디스크를 못 만들어"},
		{"붙이기 시간 넘김", "FAKE_ATTACH_SLEEP", "30", "넘김"},
		{"포맷 실패", "FAKE_ERASE_RC", "1", "erasevolume"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, calls := fakeRAM(t)
			ramTimeout = time.Second
			t.Setenv(c.env, c.val)
			golog, run := verifyFake(t, false)
			t0 := time.Now()
			rc, out := run(nil)
			if rc != 0 || strings.Contains(shardLine(golog()), volRoot) || !strings.Contains(out, c.note) ||
				strings.Count(out, "알림 메모리 디스크") != 1 || time.Since(t0) > 20*time.Second {
				t.Errorf("알림 한 줄·보통 임시 폴더로 통과여야 rc=%d %v\n%s\n%s", rc, time.Since(t0), calls(), out)
			}
			if c.env == "FAKE_ERASE_RC" && !strings.Contains(calls(), "hdiutil detach /dev/disk9") {
				t.Errorf("포맷 실패면 붙인 장치를 뗀다\n%s", calls())
			}
		})
	}
}

// 신호로 끝날 때(조각이 도는 중 TERM)도 뗀다
func TestRAMSignal(t *testing.T) {
	_, calls := fakeRAM(t)
	_, run := verifyFake(t, true)
	stop := make(chan os.Signal, 1)
	rcc := make(chan int, 1)
	go func() { rc, _ := run(stop); rcc <- rc }()
	started := os.Getenv("VERIFY_STARTED")
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(started); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	stop <- syscall.SIGTERM
	select {
	case rc := <-rcc:
		if rc != 143 || !strings.HasSuffix(calls(), "hdiutil detach /dev/disk9\n") {
			t.Errorf("끊김: 143·뗌이어야 rc=%d\n%s", rc, calls())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("끊김 뒤 돌아오지 않음")
	}
}

// 죽은 검증이 남긴 디스크: 우리 이름 꼴·메모리 디스크·pid가 죽은 것만 뗀다(산 pid·남의 이름·볼륨 뿌리 밖·메모리 디스크 아님은 그대로)
func TestRAMSweepStale(t *testing.T) {
	st, calls := fakeRAM(t)
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	dead, live := c.Process.Pid, os.Getppid()
	sec := func(dev, path, mount string) string {
		return "================================================\nimage-path      : " + path + "\nblockcount      : 2048\n" +
			dev + "\t\t\n" + dev + "s1\tGUID\t" + mount + "\n"
	}
	extra := sec("/dev/disk20", "ram://2048", volRoot+"/"+ramPrefix+strconv.Itoa(dead)) +
		sec("/dev/disk21", "ram://2048", volRoot+"/"+ramPrefix+strconv.Itoa(live)) +
		sec("/dev/disk22", "/Users/x/disk.dmg", volRoot+"/"+ramPrefix+strconv.Itoa(dead)) +
		sec("/dev/disk23", "ram://2048", volRoot+"/other-"+strconv.Itoa(dead)) +
		sec("/dev/disk24", "ram://2048", "/elsewhere/"+ramPrefix+strconv.Itoa(dead)) +
		sec("/dev/disk25", "ram://2048", volRoot+"/"+ramPrefix+strconv.Itoa(os.Getpid()))
	if err := os.WriteFile(filepath.Join(st, "extra"), []byte(extra), 0o644); err != nil {
		t.Fatal(err)
	}
	f, read := outFile(t)
	sweepStale(f)
	var got []string
	for _, l := range strings.Split(calls(), "\n") {
		if strings.HasPrefix(l, "hdiutil detach") {
			got = append(got, l)
		}
	}
	if strings.Join(got, "\n") != "hdiutil detach /dev/disk20\nhdiutil detach /dev/disk25" {
		t.Errorf("죽은 pid(disk20)·이 프로세스 이름(disk25)만 떼야\n%s\n%s", calls(), read())
	}
}

// fakeLinuxRAM: 리눅스 tmpfs 시험 고리(가짜 shmRoot·isTmpfs·shmAvail·memBytes·numCPU)를 차린다
func fakeLinuxRAM(t *testing.T) string {
	t.Helper()
	shm := tmp(t)
	oGoos, oShm, oTmpfs, oAvail, oMem, oCPU := goos, shmRoot, isTmpfs, shmAvail, memBytes, numCPU
	goos = "linux"
	shmRoot = shm
	isTmpfs = func(p string) bool { return p == shm }
	shmAvail = func(string) int64 { return 8 << 30 }
	memBytes = func() int64 { return 32 << 30 }
	numCPU = func() int { return 8 }
	t.Setenv("HERDR_VERIFY_RAMTMP", "")
	t.Cleanup(func() {
		goos, shmRoot, isTmpfs, shmAvail, memBytes, numCPU = oGoos, oShm, oTmpfs, oAvail, oMem, oCPU
	})
	return shm
}

// 리눅스 tmpfs ① 켜짐: TMPDIR·GOTMPDIR 분리, 사용량 줄, teardown 뒤 폴더 삭제, verify 전체 흐름 맞물림
func TestRAMLinuxOn(t *testing.T) {
	shm := fakeLinuxRAM(t)
	golog, run := verifyFake(t, false)
	rc, out := run(nil)
	vol := filepath.Join(shm, ramPrefix+strconv.Itoa(os.Getpid()))
	sl := shardLine(golog())
	if rc != 0 || !strings.HasPrefix(sl, "TMPDIR="+vol+"/t/ BOOT="+os.TempDir()+" ") {
		t.Fatalf("리눅스 조각 TMPDIR이 shmRoot 아래여야 rc=%d\n%s\n%s", rc, golog(), out)
	}
	if !strings.Contains(out, "메모리 디스크 "+vol+"(800MB,") || !strings.Contains(out, "메모리 디스크 사용량 최대 ") {
		t.Errorf("시작·사용량 줄이 있어야\n%s", out)
	}
	if _, err := os.Stat(vol); !os.IsNotExist(err) {
		t.Errorf("teardown 뒤 vol 폴더를 지워야: %v", err)
	}
	// GOTMPDIR은 shmRoot 밖, 파일 사용량(used)은 r.vol 아래 합만 센다
	f, read := outFile(t)
	r := ramSetup(f)
	if r == nil {
		t.Fatalf("리눅스 ramSetup이 켜져야\n%s", read())
	}
	if r.gotmp == "" || strings.HasPrefix(r.gotmp, shm) {
		t.Errorf("GOTMPDIR은 shmRoot 밖이어야: %q", r.gotmp)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "blob"), make([]byte, 2<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if u := r.used(); u < 2<<20 {
		t.Errorf("r.used()가 r.vol 아래 파일 크기를 세야: %d", u)
	}
	gotmp := r.gotmp
	r.teardown(f)
	if _, err := os.Stat(r.vol); !os.IsNotExist(err) {
		t.Errorf("teardown 뒤 r.vol이 없어야: %v", err)
	}
	if _, err := os.Stat(gotmp); !os.IsNotExist(err) {
		t.Errorf("teardown 뒤 GOTMPDIR이 없어야: %v", err)
	}
	if !strings.Contains(read(), "메모리 디스크 사용량 최대 2MB / 800MB") {
		t.Errorf("사용량 줄에 2MB가 찍혀야\n%s", read())
	}
}

// 리눅스 tmpfs ② 죽은 pid 폴더만 치우고 산 pid·자기 pid·남의 폴더는 남긴다
func TestRAMLinuxSweepStale(t *testing.T) {
	shm := fakeLinuxRAM(t)
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	dead, live, me := c.Process.Pid, os.Getppid(), os.Getpid()
	deadDir := filepath.Join(shm, ramPrefix+strconv.Itoa(dead))
	liveDir := filepath.Join(shm, ramPrefix+strconv.Itoa(live))
	selfDir := filepath.Join(shm, ramPrefix+strconv.Itoa(me))
	otherDir := filepath.Join(shm, "other-"+strconv.Itoa(dead))
	for _, d := range []string{deadDir, liveDir, selfDir, otherDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f, read := outFile(t)
	sweepShmStale(f)
	if _, err := os.Stat(deadDir); !os.IsNotExist(err) {
		t.Errorf("죽은 pid 폴더를 치워야: %v\n%s", err, read())
	}
	for _, d := range []string{liveDir, selfDir, otherDir} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("산 pid·자기 pid·남의 폴더는 남겨야 %s: %v", d, err)
		}
	}
}

// 리눅스 tmpfs ③ 폴백: tmpfs 아님 · 메모리 1/4 초과 · 가용 공간 초과 · 기본 크기 부족 · HERDR_VERIFY_RAMTMP=0
func TestRAMLinuxFallback(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(t *testing.T, shm string)
		note string
	}{
		// noexec tmpfs(보안을 강화한 리눅스·컨테이너의 /dev/shm)도 checkTmpfs가 거짓 — 그 아래 실행 파일이 permission denied로 실패한다
		{"tmpfs 아님·noexec", func(t *testing.T, shm string) { isTmpfs = func(string) bool { return false } }, "가 tmpfs가 아니거나 noexec다"},
		{"메모리 1/4 초과", func(t *testing.T, shm string) {
			t.Setenv("HERDR_VERIFY_RAMTMP", "512")
			memBytes = func() int64 { return 1 << 30 } // 1/4 = 256MB
		}, "1/4을 넘는다"},
		{"shmRoot 가용 공간 초과", func(t *testing.T, shm string) {
			t.Setenv("HERDR_VERIFY_RAMTMP", "512")
			shmAvail = func(string) int64 { return 256 << 20 }
		}, "가용 공간"},
		{"기본 크기가 ramPerCoreMB 미만", func(t *testing.T, shm string) {
			shmAvail = func(string) int64 { return 100 << 20 } // avail/2 = 50MB < 100MB
		}, "알림 메모리 디스크 안 씀"},
		{"HERDR_VERIFY_RAMTMP=0", func(t *testing.T, shm string) {
			t.Setenv("HERDR_VERIFY_RAMTMP", "0")
		}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			shm := fakeLinuxRAM(t)
			c.set(t, shm)
			f, read := outFile(t)
			r := ramSetup(f)
			out := read()
			if r != nil {
				r.teardown(f)
				t.Fatalf("nil 폴백이어야 r=%+v\n%s", r, out)
			}
			if c.note != "" && !strings.Contains(out, c.note) {
				t.Errorf("알림 %q가 있어야\n%s", c.note, out)
			}
		})
	}
}

// 리눅스 기본 크기 계산: 코어 몫 · 메모리 1/4에서 산 다른 검증 폴더 사용량 차감 · shmRoot 가용/2 중 최솟값
func TestRAMLinuxDefaultSize(t *testing.T) {
	shm := fakeLinuxRAM(t)
	numCPU = func() int { return 16 }                // 1600MB
	memBytes = func() int64 { return 2 << 30 }       // 1/4 = 512MB
	shmAvail = func(string) int64 { return 4 << 30 } // /2 = 2048MB
	// 살아 있는 다른 검증 폴더에 12MB 파일 배치 → 512 - 12 = 500MB
	other := filepath.Join(shm, ramPrefix+strconv.Itoa(os.Getppid()))
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "f"), make([]byte, 12<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	f, read := outFile(t)
	r := ramSetup(f)
	if r == nil {
		t.Fatalf("켜져야\n%s", read())
	}
	defer r.teardown(f)
	if r.sizeMB != 500 {
		t.Errorf("sizeMB = %d, 기대 500\n%s", r.sizeMB, read())
	}
}

// 실측(ht-verify-gotmp-fix): 조각 환경(TMPDIR=메모리, HERDR_VERIFY_BOOT_TMPDIR=원래, GOTMPDIR=짓기 폴더)으로 진짜 go test를 돌리면
// 시험 실행 파일(os.Args[0])은 GOTMPDIR 아래에서 돌고(바이너리는 메모리 디스크를 채우지 않음), sandbox를 가져온 시험 안의 t.TempDir()는
// TMPDIR 아래에 생긴다(testing.T.TempDir은 GOTMPDIR을 먼저 쓴다 — sandbox가 비운다). 엿보기 시험은 -overlay로 이 꾸러미(sandbox를
// 가져온다 — sandbox_test.go)에 작업 트리에 쓰지 않고 얹는다
func TestGoTestTempDirOnRAM(t *testing.T) {
	dir, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	src, ram, build := t.TempDir(), t.TempDir(), t.TempDir()
	probe := filepath.Join(src, "probe_test.go")
	if err := os.WriteFile(probe, []byte(`package main

import (
	"fmt"
	"os"
	"testing"
)

func TestGoTmpProbe(t *testing.T) {
	fmt.Printf("ARG0=%s\nTEMP=%s\nGOTMPDIR=%s\n", os.Args[0], t.TempDir(), os.Getenv("GOTMPDIR"))
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ov, err := json.Marshal(map[string]map[string]string{"Replace": {filepath.Join(dir, "zz_gotmpprobe_test.go"): probe}})
	if err != nil {
		t.Fatal(err)
	}
	ovf := filepath.Join(src, "overlay.json")
	if err := os.WriteFile(ovf, ov, 0o644); err != nil {
		t.Fatal(err)
	}
	c := exec.Command("go", "test", "-count=1", "-v", "-vet=off", "-overlay="+ovf, "-run=^TestGoTmpProbe$", ".")
	c.Dir = dir
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); k != "TMPDIR" && k != "GOTMPDIR" && k != "HERDR_VERIFY_BOOT_TMPDIR" && k != "GOFLAGS" {
			c.Env = append(c.Env, kv)
		}
	}
	c.Env = append(c.Env, "TMPDIR="+ram+"/", "HERDR_VERIFY_BOOT_TMPDIR="+os.TempDir(), "GOTMPDIR="+build)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("go test 실패: %v\n%s", err, out)
	}
	got := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			got[k] = v
		}
	}
	if !strings.HasPrefix(got["ARG0"], build+"/") {
		t.Errorf("시험 실행 파일은 GOTMPDIR(%s) 아래여야: %q\n%s", build, got["ARG0"], out)
	}
	if !strings.HasPrefix(got["TEMP"], ram+"/") {
		t.Errorf("t.TempDir()는 TMPDIR(%s) 아래여야: %q\n%s", ram, got["TEMP"], out)
	}
	if got["GOTMPDIR"] != "" {
		t.Errorf("시험 바이너리 안의 GOTMPDIR은 비어야: %q", got["GOTMPDIR"])
	}
}

// /proc/meminfo MemTotal 파싱
func TestLinuxMemBytes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "meminfo")
	if err := os.WriteFile(p, []byte("MemTotal:       16384000 kB\nMemFree:         1000 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := linuxMemBytes(p), int64(16384000)<<10; got != want {
		t.Errorf("linuxMemBytes = %d, 기대 %d", got, want)
	}
	if got := linuxMemBytes(filepath.Join(t.TempDir(), "none")); got != 0 {
		t.Errorf("없는 파일은 0이어야: %d", got)
	}
}
