//go:build !windows

package main

// 메모리 디스크 임시 폴더(2026-11-24 verify-ramdisk): 무거운 단계의 병목은 CPU가 아니라 디스크의 작은 쓰기였다(시험들이 임시 폴더에
// git 저장소를 만들고 커밋·push하기를 수없이 되풀이 — 5KB 쓰기 초당 약 1만 번에서 멈춤, 자리 수와 무관). TMPDIR을 메모리 디스크로
// 주면 워커 맥 10코어에서 542 → 309초였다. 그래서 macOS에서 무거운 단계 앞에 메모리 디스크(APFS, 대소문자 구분 없음 — 부팅 볼륨과
// 같은 꼴)를 만들어 조각의 TMPDIR로 주고, 끝나면(신호로 끝날 때도) 뗀다 — 메모리는 떼야 돌아온다.
//
//	HERDR_VERIFY_RAMTMP   없음 = 켬(ramDefault — 코어 수 × ramPerCoreMB, 기계 메모리 1/4에서 다른 검증의 메모리 디스크를 뺀 몫까지) · 0 = 끔 · <MB> = 그 크기
//
// 메모리 디스크가 가득 차 조각이 ENOSPC(no space left on device)로 실패하면 조각 단계 뒤 메모리 디스크를 떼고 그 조각들을 보통 임시
// 폴더로 다시 돌린다(verify — ht-full-audit-fix).
//
// 기계 메모리의 1/4을 넘는 크기면 켜지 않는다(작은 기계 보호). 만들지 못하면(명령 실패·시간 넘김·확인 실패) 한 줄 알리고 보통 임시
// 폴더로 그대로 검증한다 — 메모리 디스크 때문에 검증이 실패로 끝나지 않는다.
//
// 지우기 안전: 포맷(diskutil erasevolume)은 바로 그 호출에서 방금 붙인 장치 하나에만 한다 — 붙이기 출력이 「/dev/disk<수>」 한 줄이고,
// hdiutil info에서 그 장치가 ① 메모리 디스크 이미지(image-path ram://…) ② 크기가 요청한 섹터 수 ③ 마운트된 볼륨이 없을 때만.
// 떼기는 ①을, 치우기는 ①과 우리 이름 꼴(herdr-verify-ram-<pid>)을 hdiutil info에서 다시 확인한 뒤에만 그 이미지의 장치를 뗀다.
// 장치 번호를 추측하거나 이름만으로 고르지 않고, 명령은 exec 인자로만 넘긴다(셸 문자열 없음).
// 죽은 검증이 남긴 디스크: 시작할 때 우리 이름 꼴 볼륨 가운데 이름의 pid가 죽은(또는 이 프로세스 자신인 — 아직 아무것도 안 만들었다) 것만 뗀다.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// ramPerCoreMB: 기본 크기의 조각 자리(코어) 하나 몫 — 2026-11-24 워커 맥 10코어 실측 최대 사용 354MB(그때는 Go 짓기 작업 폴더까지
	// 메모리 디스크에 있었다)를 코어로 나눈 약 35MB의 약 3배. 옛 고정 기본 1024MB는 그 기계에서 이 값 × 10과 같다(docs/repo/tests.md 「메모리 디스크」)
	ramPerCoreMB = 100
	ramPrefix    = "herdr-verify-ram-"
)

// 시험 고리: OS·볼륨 뿌리·리눅스 tmpfs 뿌리·명령 상한·기계 메모리·코어 수
var (
	numCPU      = runtime.NumCPU
	goos        = runtime.GOOS
	volRoot     = "/Volumes"
	shmRoot     = "/dev/shm"
	isTmpfs     = checkTmpfs
	meminfoPath = "/proc/meminfo"
	shmAvail    = func(path string) int64 {
		var st syscall.Statfs_t
		if syscall.Statfs(path, &st) != nil {
			return 0
		}
		return int64(st.Bavail) * int64(st.Bsize)
	}
	ramTimeout = time.Minute
	memBytes   = func() int64 {
		if goos == "linux" {
			return linuxMemBytes(meminfoPath)
		}
		out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
		if err != nil {
			return 0
		}
		n, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
		return n
	}
)

// ramDisk: 붙여 포맷한 메모리 디스크(또는 리눅스 tmpfs 임시 폴더). dir은 조각의 TMPDIR
type ramDisk struct {
	dev, name, vol, dir string
	gotmp               string // GOTMPDIR(원래 임시 폴더 아래, 떼기 때 지움) — 못 만들었으면 빈 값(go 작업 폴더도 메모리 디스크에)
	sizeMB              int
	linux               bool
	took                time.Duration
	peak                int64 // 바이트
	stop                chan struct{}
	done                sync.WaitGroup
	mu                  sync.Mutex
	closed              bool
}

// ramMB: HERDR_VERIFY_RAMTMP → 크기(MB), 0이면 끔, -1이면 기본(ramDefault — 이 기계 메모리·코어·쓰이는 메모리 디스크로 정함)
func ramMB(w *os.File) int {
	v := os.Getenv("HERDR_VERIFY_RAMTMP")
	switch n, err := strconv.Atoi(v); {
	case v == "":
		return -1
	case err != nil || n < 0:
		fmt.Fprintf(w, "verify: HERDR_VERIFY_RAMTMP=%q 는 0 또는 MB 수가 아니라 기본 크기로 한다\n", v)
		return -1
	default:
		return n
	}
}

// ramDefault: 기본 크기(MB) — 조각 자리(코어 수)마다 ramPerCoreMB, 단 기계 메모리의 1/4에서 지금 붙어 있는 다른 검증의 메모리
// 디스크(우리 이름 꼴, 산 pid — sweepStale 뒤라 죽은 것은 없다) 크기를 뺀 몫까지(함께 도는 검증 둘이 합쳐 1/4을 넘지 않게).
// 그 크기는 다 쓰면 메모리를 그만큼 쥘 수 있는 상한이라 쓴 양이 아니라 크기를 뺀다. hdiutil info를 못 읽으면 모르는 몫 — 0(안 씀)
func ramDefault(mem int64, w *os.File) int {
	ims, err := images()
	if err != nil {
		fmt.Fprintf(w, "알림 메모리 디스크 안 씀 — 붙어 있는 메모리 디스크를 못 읽었다: %v\n", err)
		return 0
	}
	left := mem / 4
	for _, im := range ims {
		if !isRAM(im) || !slices.ContainsFunc(im.mounts, func(m string) bool { return filepath.Dir(m) == volRoot && ourVol.MatchString(filepath.Base(m)) }) {
			continue
		}
		if n, err := strconv.ParseInt(im.blocks, 10, 64); err == nil {
			left -= n * 512
		}
	}
	return int(min(int64(numCPU())*ramPerCoreMB, max(left, 0)>>20))
}

// ramCmd: 상한(ramTimeout)을 둔 명령. 표준 출력과 오류
func ramCmd(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ramTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.WaitDelay = 2 * time.Second // 출력을 붙든 손자가 있어도 상한 뒤 돌아온다
	var errb strings.Builder
	c.Stderr = &errb
	out, err := c.Output()
	if ctx.Err() != nil {
		return string(out), fmt.Errorf("%s %s: %v 넘김", name, strings.Join(args, " "), ramTimeout)
	}
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %v %s", name, strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return string(out), nil
}

// image: hdiutil info의 이미지 한 덩이. devs는 「/dev/…」 줄의 장치, mounts는 그 장치들의 마운트 위치(비지 않은 것만)
type image struct {
	path   string
	blocks string
	devs   []string
	mounts []string
}

// images: hdiutil info를 이미지 덩이로(「====…」 줄이 덩이를 나눈다)
func images() ([]image, error) {
	out, err := ramCmd("hdiutil", "info")
	if err != nil {
		return nil, err
	}
	var ims []image
	var cur *image
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		l := sc.Text()
		switch {
		case strings.HasPrefix(l, "===="):
			ims = append(ims, image{})
			cur = &ims[len(ims)-1]
		case cur == nil:
		case strings.HasPrefix(l, "/dev/"):
			f := strings.Split(l, "\t")
			cur.devs = append(cur.devs, strings.TrimSpace(f[0]))
			if len(f) >= 3 && strings.TrimSpace(f[2]) != "" {
				cur.mounts = append(cur.mounts, strings.TrimSpace(strings.Join(f[2:], "\t")))
			}
		default:
			k, v, ok := strings.Cut(l, ":")
			if !ok {
				continue
			}
			switch strings.TrimSpace(k) {
			case "image-path":
				cur.path = strings.TrimSpace(v)
			case "blockcount":
				cur.blocks = strings.TrimSpace(v)
			}
		}
	}
	return ims, nil
}

// imageOf: dev를 「/dev/…」 줄의 첫 장치로 가진 이미지(정확히 하나). 없거나 여럿이면 오류
func imageOf(dev string) (image, error) {
	ims, err := images()
	if err != nil {
		return image{}, err
	}
	var hit []image
	for _, im := range ims {
		if len(im.devs) > 0 && im.devs[0] == dev {
			hit = append(hit, im)
		}
	}
	if len(hit) != 1 {
		return image{}, fmt.Errorf("hdiutil info에 %s 이미지가 %d개", dev, len(hit))
	}
	return hit[0], nil
}

func isRAM(im image) bool { return strings.HasPrefix(im.path, "ram://") }

var devLine = regexp.MustCompile(`^/dev/disk[0-9]+$`)

// attachedDev: 붙이기 표준 출력 → 장치. 비지 않은 줄이 정확히 하나이고 그 첫 칸이 /dev/disk<수>, 나머지 칸이 비었을 때만
func attachedDev(out string) (string, error) {
	var ls []string
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) != "" {
			ls = append(ls, l)
		}
	}
	if len(ls) != 1 {
		return "", fmt.Errorf("붙이기 출력이 한 줄이 아님: %q", out)
	}
	f := strings.Fields(ls[0])
	if len(f) != 1 || !devLine.MatchString(f[0]) {
		return "", fmt.Errorf("붙이기 출력이 /dev/disk<수>가 아님: %q", out)
	}
	return f[0], nil
}

// checkFresh: 포맷 전 확인 ①②③. 통과면 nil
func checkFresh(dev string, sectors int64) error {
	im, err := imageOf(dev)
	switch {
	case err != nil:
		return err
	case !isRAM(im):
		return fmt.Errorf("%s 는 메모리 디스크가 아님(image-path %q)", dev, im.path)
	case im.blocks != strconv.FormatInt(sectors, 10):
		return fmt.Errorf("%s 크기 %s 섹터 ≠ 요청 %d", dev, im.blocks, sectors)
	case len(im.mounts) > 0:
		return fmt.Errorf("%s 에 이미 마운트된 볼륨이 있음(%s)", dev, strings.Join(im.mounts, ", "))
	}
	return nil
}

// detachRAM: dev가 메모리 디스크 이미지의 장치일 때만(그리고 want가 있으면 그 이미지에 want 마운트가 있을 때만) 뗀다
func detachRAM(dev, want string) error {
	im, err := imageOf(dev)
	if err != nil {
		return err
	}
	if !isRAM(im) {
		return fmt.Errorf("%s 는 메모리 디스크가 아니라 안 뗀다(image-path %q)", dev, im.path)
	}
	if want != "" && !contains(im.mounts, want) {
		return fmt.Errorf("%s 에 %s 마운트가 없어 안 뗀다(%s)", dev, want, strings.Join(im.mounts, ", "))
	}
	if _, err := ramCmd("hdiutil", "detach", dev); err != nil {
		if _, err2 := ramCmd("hdiutil", "detach", dev, "-force"); err2 != nil {
			return fmt.Errorf("%v; -force: %v", err, err2)
		}
	}
	return nil
}

func contains(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

var ourVol = regexp.MustCompile(`^` + regexp.QuoteMeta(ramPrefix) + `([0-9]+)$`)

// sweepStale: 죽은 검증이 남긴 우리 이름 꼴 메모리 디스크를 뗀다(이름의 pid가 죽었거나 이 프로세스 자신)
func sweepStale(w *os.File) {
	ims, err := images()
	if err != nil {
		fmt.Fprintf(w, "알림 메모리 디스크 치우기: %v\n", err)
		return
	}
	for _, im := range ims {
		if !isRAM(im) || len(im.devs) == 0 {
			continue
		}
		for _, m := range im.mounts {
			if filepath.Dir(m) != volRoot {
				continue
			}
			s := ourVol.FindStringSubmatch(filepath.Base(m))
			if s == nil {
				continue
			}
			pid, _ := strconv.Atoi(s[1])
			if pid != os.Getpid() && !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
				continue // 살아 있음(EPERM도 산 것)
			}
			if err := detachRAM(im.devs[0], m); err != nil {
				fmt.Fprintf(w, "알림 죽은 검증(pid %d)의 메모리 디스크를 못 뗌: %v\n", pid, err)
			} else {
				fmt.Fprintf(w, "치움 죽은 검증(pid %d)의 메모리 디스크 %s\n", pid, m)
			}
		}
	}
}

// ramSetup: 켜져 있으면 메모리 디스크(macOS) 또는 tmpfs 임시 폴더(리눅스)를 만들어 돌려준다. 끔·지원 안 하는 OS·너무 큼·만들기 실패면 nil(실패는 한 줄 알림)
func ramSetup(w *os.File) *ramDisk {
	mb := ramMB(w)
	if mb == 0 {
		return nil
	}
	if goos == "linux" {
		return ramSetupLinux(mb, w)
	}
	if goos != "darwin" {
		return nil
	}
	m := memBytes()
	if m <= 0 {
		fmt.Fprintln(w, "알림 메모리 디스크 안 씀 — 기계 메모리(sysctl hw.memsize)를 못 읽었다")
		return nil
	} else if int64(mb)<<20 > m/4 {
		fmt.Fprintf(w, "알림 메모리 디스크 안 씀 — %dMB가 기계 메모리(%dMB)의 1/4을 넘는다(HERDR_VERIFY_RAMTMP=<MB>로 줄이거나 0으로 끈다)\n", mb, m>>20)
		return nil
	}
	t0 := time.Now()
	sweepStale(w)
	if mb < 0 {
		if mb = ramDefault(m, w); mb < ramPerCoreMB { // 조각 하나 몫도 안 남았다 — 다른 검증의 메모리 디스크가 1/4을 거의 다 쥠
			fmt.Fprintf(w, "알림 메모리 디스크 안 씀 — 기계 메모리의 1/4에서 다른 검증의 메모리 디스크를 빼면 %dMB뿐이다\n", max(mb, 0))
			return nil
		}
	}
	r, err := ramMake(mb)
	if err != nil {
		fmt.Fprintf(w, "알림 메모리 디스크를 못 만들어 보통 임시 폴더로 검증한다: %v\n", err)
		return nil
	}
	if d, err := os.MkdirTemp("", "herdr-verify-gotmp."); err != nil {
		fmt.Fprintf(w, "알림 Go 작업 폴더(GOTMPDIR)를 못 만들어 메모리 디스크에 둔다: %v\n", err)
	} else {
		r.gotmp = d
	}
	r.took = time.Since(t0)
	r.stop = make(chan struct{})
	r.done.Add(1)
	go r.watch()
	fmt.Fprintf(w, "메모리 디스크 %s(%dMB, %.1f초) — 무거운 단계의 TMPDIR\n", r.vol, mb, r.took.Seconds())
	return r
}

// ramMake: 붙이기 → 확인 ①②③ → 포맷 → 마운트 확인 → .metadata_never_index·t 폴더. 붙인 뒤 실패면 (①을 확인하고) 뗀다
func ramMake(mb int) (*ramDisk, error) {
	sectors := int64(mb) << 11 // 512바이트 섹터
	out, err := ramCmd("hdiutil", "attach", "-nomount", "ram://"+strconv.FormatInt(sectors, 10))
	if err != nil {
		return nil, err // 장치를 모른다 — 떼지 않는다(추측 금지)
	}
	dev, err := attachedDev(out)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*ramDisk, error) {
		if e := detachRAM(dev, ""); e != nil {
			return nil, fmt.Errorf("%v (붙인 %s 떼기도 실패: %v)", err, dev, e)
		}
		return nil, err
	}
	if err := checkFresh(dev, sectors); err != nil {
		return fail(err)
	}
	name := ramPrefix + strconv.Itoa(os.Getpid())
	if _, err := ramCmd("diskutil", "erasevolume", "APFS", name, dev); err != nil {
		return fail(err)
	}
	vol := filepath.Join(volRoot, name)
	im, err := imageOf(dev)
	if err != nil {
		return fail(err)
	}
	if !contains(im.mounts, vol) {
		return fail(fmt.Errorf("포맷한 %s 가 %s 에 마운트되지 않음(%s)", dev, vol, strings.Join(im.mounts, ", ")))
	}
	dir := filepath.Join(vol, "t")
	if err := os.WriteFile(filepath.Join(vol, ".metadata_never_index"), nil, 0o644); err != nil {
		return fail(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fail(err)
	}
	return &ramDisk{dev: dev, name: name, vol: vol, dir: dir, sizeMB: mb}, nil
}

// linuxMemBytes: /proc/meminfo의 MemTotal 줄을 바이트로 읽는다. 못 읽으면 0
func linuxMemBytes(path string) int64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		l := sc.Text()
		if !strings.HasPrefix(l, "MemTotal:") {
			continue
		}
		f := strings.Fields(l)
		if len(f) < 2 {
			return 0
		}
		n, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || n <= 0 {
			return 0
		}
		if len(f) >= 3 {
			switch strings.ToLower(f[2]) {
			case "kb":
				return n << 10
			case "mb":
				return n << 20
			case "gb":
				return n << 30
			}
		}
		return n
	}
	return 0
}

// dirBytes: dir 아래 일반 파일 크기의 합(바이트). 걷는 중 사라진 임시 파일 오류는 무시
func dirBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			total += fi.Size()
		}
		return nil
	})
	return total
}

// sweepShmStale: 리눅스 shmRoot 아래 죽은 검증(pid가 ESRCH, 자기 pid 제외)의 herdr-verify-ram-<pid> 폴더만 치운다
func sweepShmStale(w *os.File) {
	ents, err := os.ReadDir(shmRoot)
	if err != nil {
		return
	}
	me := os.Getpid()
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		s := ourVol.FindStringSubmatch(e.Name())
		if s == nil {
			continue
		}
		pid, _ := strconv.Atoi(s[1])
		if pid == me || !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			continue
		}
		p := filepath.Join(shmRoot, e.Name())
		if err := os.RemoveAll(p); err != nil {
			fmt.Fprintf(w, "알림 죽은 검증(pid %d)의 메모리 임시 폴더를 못 치움: %v\n", pid, err)
		} else {
			fmt.Fprintf(w, "치움 죽은 검증(pid %d)의 메모리 임시 폴더 %s\n", pid, p)
		}
	}
}

// otherShmUsed: shmRoot 아래 살아 있는 다른 검증 폴더들의 현재 사용 바이트 합
func otherShmUsed() int64 {
	ents, err := os.ReadDir(shmRoot)
	if err != nil {
		return 0
	}
	me := os.Getpid()
	var total int64
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		s := ourVol.FindStringSubmatch(e.Name())
		if s == nil {
			continue
		}
		pid, _ := strconv.Atoi(s[1])
		if pid == me {
			continue
		}
		total += dirBytes(filepath.Join(shmRoot, e.Name()))
	}
	return total
}

// ramSetupLinux: 리눅스 tmpfs(shmRoot) 위에 검증 전용 메모리 임시 폴더를 만든다. 조건 미달·실패면 한 줄 알림 뒤 nil 폴백
func ramSetupLinux(mb int, w *os.File) *ramDisk {
	if st, err := os.Stat(shmRoot); err != nil || !st.IsDir() || !isTmpfs(shmRoot) {
		fmt.Fprintf(w, "알림 메모리 디스크 안 씀 — %s 가 tmpfs가 아니거나 noexec다\n", shmRoot)
		return nil
	}
	m := memBytes()
	if m <= 0 {
		fmt.Fprintln(w, "알림 메모리 디스크 안 씀 — 기계 메모리(/proc/meminfo MemTotal)를 못 읽었다")
		return nil
	}
	if mb > 0 && int64(mb)<<20 > m/4 {
		fmt.Fprintf(w, "알림 메모리 디스크 안 씀 — %dMB가 기계 메모리(%dMB)의 1/4을 넘는다(HERDR_VERIFY_RAMTMP=<MB>로 줄이거나 0으로 끈다)\n", mb, m>>20)
		return nil
	}
	t0 := time.Now()
	sweepShmStale(w)
	avail := shmAvail(shmRoot)
	if avail <= 0 {
		fmt.Fprintf(w, "알림 메모리 디스크 안 씀 — %s 가용 공간을 못 읽었다\n", shmRoot)
		return nil
	}
	if mb > 0 && int64(mb)<<20 > avail {
		fmt.Fprintf(w, "알림 메모리 디스크 안 씀 — %dMB가 %s 가용 공간(%dMB)을 넘는다(HERDR_VERIFY_RAMTMP=<MB>로 줄이거나 0으로 끈다)\n", mb, shmRoot, avail>>20)
		return nil
	}
	if mb < 0 {
		left := max(m/4-otherShmUsed(), 0) >> 20
		mb = int(min(int64(numCPU())*ramPerCoreMB, left, (avail/2)>>20))
		if mb < ramPerCoreMB {
			fmt.Fprintf(w, "알림 메모리 디스크 안 씀 — %s·기계 메모리 여유가 %dMB뿐이다\n", shmRoot, max(mb, 0))
			return nil
		}
	}
	name := ramPrefix + strconv.Itoa(os.Getpid())
	vol := filepath.Join(shmRoot, name)
	dir := filepath.Join(vol, "t")
	if err := os.Mkdir(vol, 0o700); err != nil {
		fmt.Fprintf(w, "알림 메모리 디스크를 못 만들어 보통 임시 폴더로 검증한다: %v\n", err)
		return nil
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		os.RemoveAll(vol) //nolint:errcheck // 반쪽 폴더 정리
		fmt.Fprintf(w, "알림 메모리 디스크를 못 만들어 보통 임시 폴더로 검증한다: %v\n", err)
		return nil
	}
	r := &ramDisk{name: name, vol: vol, dir: dir, sizeMB: mb, linux: true}
	if d, err := os.MkdirTemp("", "herdr-verify-gotmp."); err != nil {
		fmt.Fprintf(w, "알림 Go 작업 폴더(GOTMPDIR)를 못 만들어 메모리 디스크에 둔다: %v\n", err)
	} else {
		r.gotmp = d
	}
	r.took = time.Since(t0)
	r.stop = make(chan struct{})
	r.done.Add(1)
	go r.watch()
	fmt.Fprintf(w, "메모리 디스크 %s(%dMB, %.1f초) — 무거운 단계의 TMPDIR\n", r.vol, mb, r.took.Seconds())
	return r
}

// used: 볼륨의 쓰인 바이트(리눅스는 공용 tmpfs 전체가 아니라 r.vol 아래 파일 크기 합)
func (r *ramDisk) used() int64 {
	if r.linux {
		return dirBytes(r.vol)
	}
	var st syscall.Statfs_t
	if syscall.Statfs(r.vol, &st) != nil {
		return 0
	}
	return int64(st.Blocks-st.Bfree) * int64(st.Bsize)
}

// watch: 2초마다 사용량을 재 최대를 남긴다(가득 차 ENOSPC로 시험이 거짓 실패했는지 알아보게)
func (r *ramDisk) watch() {
	defer r.done.Done()
	for {
		u := r.used()
		r.mu.Lock()
		r.peak = max(r.peak, u)
		r.mu.Unlock()
		select {
		case <-r.stop:
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// env: 조각에 더할 환경 — TMPDIR은 메모리 디스크, HERDR_VERIFY_BOOT_TMPDIR은 원래 임시 폴더(부팅 볼륨이 필요한 시험용).
// GOTMPDIR(go 명령의 짓기·링크 작업 폴더 — -race 시험 바이너리 하나가 수십~수백 MB)는 원래 임시 폴더 아래 이 검증만의 폴더로 — 메모리
// 디스크에는 시험의 작은 임시 폴더만 올라간다(ht-full-audit-fix: 바이너리가 메모리 디스크를 채워 ENOSPC 거짓 실패)
func (r *ramDisk) env() []string {
	if r == nil {
		return nil
	}
	e := []string{"TMPDIR=" + r.dir + "/", "HERDR_VERIFY_BOOT_TMPDIR=" + os.TempDir()}
	if r.gotmp != "" {
		e = append(e, "GOTMPDIR="+r.gotmp)
	}
	return e
}

// teardown: 사용량 한 줄과 떼기. nil이거나 이미 뗐으면 아무것도 안 한다(신호 길의 defer와 끝 줄 앞 부름이 겹쳐도)
func (r *ramDisk) teardown(w *os.File) {
	if r == nil || r.closed {
		return
	}
	r.closed = true
	close(r.stop)
	r.done.Wait()
	peak := max(r.peak, r.used())
	t0 := time.Now()
	var err error
	if r.linux {
		err = os.RemoveAll(r.vol)
	} else {
		err = detachRAM(r.dev, r.vol)
	}
	full := ""
	if peak*10 >= int64(r.sizeMB)<<20*9 {
		full = " — 거의 가득 참: ENOSPC로 시험이 거짓 실패했을 수 있다(HERDR_VERIFY_RAMTMP=<MB>로 늘리거나 0으로 끈다)"
	}
	fmt.Fprintf(w, "메모리 디스크 사용량 최대 %dMB / %dMB, 만들기 %.1f초 · 떼기 %.1f초%s\n", peak>>20, r.sizeMB, r.took.Seconds(), time.Since(t0).Seconds(), full)
	if err != nil {
		fmt.Fprintf(w, "알림 메모리 디스크를 못 뗐다(다음 검증이 시작할 때 치운다): %v\n", err)
	}
	if r.gotmp != "" {
		os.RemoveAll(r.gotmp) //nolint:errcheck // 짓기 작업 찌꺼기
	}
}

// roots: 이 검증만의 폴더 — 볼륨 뿌리(조각의 TMPDIR은 그 아래)와 Go 작업 폴더(GOTMPDIR — 시험 바이너리가 거기서 돈다). 없으면 nil
func (r *ramDisk) roots() []string {
	if r == nil {
		return nil
	}
	if r.gotmp == "" {
		return []string{r.vol}
	}
	return []string{r.vol, r.gotmp}
}

// full: 그 조각 출력이 메모리 디스크가 가득 차 실패한 꼴인가(아직 붙어 있을 때만 — 뗀 뒤 다시 돈 것은 보통 실패)
func (r *ramDisk) full(out string) bool {
	return r != nil && !r.closed && strings.Contains(out, syscall.ENOSPC.Error())
}
