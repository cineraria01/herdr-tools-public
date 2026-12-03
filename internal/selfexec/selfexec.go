// Package selfexec: 오래 도는 고리가 새로 깔린 판으로 스스로 넘어간다(reexec-longrun, 2026-11-24 — 배포해도 화면 맞춤 감시·루프 감독이
// 손으로 다시 띄울 때까지 옛 판으로 돌았다). 뜰 때 잡은 자기 실행 파일의 stat이 바뀌었으면 같은 경로·인자·환경으로 exec한다 — pid·작업 폴더·
// 표준 입출력은 그대로라 launchd·지킴이·hc 터미널 어느 쪽이 띄웠든 그 자리에서 이어 돈다.
//
// 부르는 쪽은 바퀴 사이(이번 바퀴 일을 마치고 다음 바퀴 전)에서만 Check를 부른다. 그 자리에는 쥔 바퀴 잠금이 없다. 프로세스 수명 내내 쥔
// 커널 잠금(lockx)은 CLOEXEC라 exec 때 풀리고 새 판이 시작하며 다시 쥔다. 이 실행이 띄워 기다리는 자식(proc.Start·Run·Wait)이 있으면
// 하지 않는다 — exec하면 그 자식을 고아로 남긴다. 메모리 상태는 새 판에서 처음부터다.
package selfexec

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/holders"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/oplog"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/resident"
	"herdr-tools/internal/version"
)

// Self: 지켜보는 자기 실행 파일. nil이면(경로를 못 잡음) Check는 아무것도 하지 않는다
type Self struct {
	who, path string
	st, next  os.FileInfo                                // 지금 판, 처음 본 바뀐 판(다음 바퀴에도 같으면 다 쓰인 것)
	bad, off  os.FileInfo                                // 안 뜬 새 판·손잡이 끔을 알린 새 판(같은 파일에 기록 한 줄)
	badAt     time.Time                                  // 안 뜬 새 판을 마지막으로 띄워 본 때
	exec      func(bin string, argv, env []string) error // 시험이 바꾼다
	probe     func(bin string) (string, error)           // 새 판 --version(판 문자열) — 시험이 바꾼다
	log       func(line string)                          // 다시 실행·실패 한 줄
	outPath   func() (string, error)                     // 표준 출력 파일 경로(기록 돌리기) — 시험이 바꾼다
	stateDir  string                                     // 못 돌림 알림 도장을 두는 곳(resident.Dir)
}

// badRetry: 안 뜬 새 판을 그대로 두면 이만큼마다 한 번 다시 띄워 본다(바뀌면 다음 바퀴에 바로) — 바퀴마다(2초) 깨진 파일을 띄우지 않게
const badRetry = 10 * time.Minute

// New: 지금 실행 파일을 잡는다. log는 그 도구의 기록 줄(nil이면 표준 오류에 「who: …」). 못 잡으면 nil — Check가 그냥 지나간다
func New(who string, log func(line string)) *Self {
	p, err := os.Executable()
	if err != nil {
		return nil
	}
	s := at(who, p, log)
	if s != nil { // 판 표시(stale-resident-check): 이 판으로 떴다는 것을 상태 폴더에 — 스스로 넘어간 새 판도 New에서 다시 쓴다
		if err := resident.Save(who, p, s.st); err != nil {
			s.log("판 표시를 못 남김(" + err.Error() + ") — 상주 판 점검이 이 프로세스를 판 모름으로 본다")
		}
	}
	return s
}

func at(who, p string, log func(string)) *Self {
	st, err := os.Stat(p)
	if err != nil {
		return nil
	}
	if log == nil {
		log = func(l string) { fmt.Fprintf(os.Stderr, "%s: %s\n", who, l) }
	}
	return &Self{who: who, path: p, st: st, exec: execve, probe: probe, log: log, outPath: stdoutPath, stateDir: resident.Dir()}
}

// probe: 새 판이 실제로 뜨고 판 문자열(「<도구> (Go[ <커밋>])」, version.String)을 내는지 — 아니면 오류(덜 쓰임·깨짐·다른 것)
func probe(bin string) (string, error) {
	out, err := proc.OutputMax(exec.Command(bin, "--version"), 10*time.Second)
	if err != nil {
		return "", err
	}
	l, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if !strings.Contains(l, " (Go") || !strings.HasSuffix(l, ")") {
		return "", fmt.Errorf("--version 출력이 판 문자열이 아니다: %q", l)
	}
	return l, nil
}

// knobOff: 이 기계 resident_reexec=0(손잡이 > 설정 파일 > 기본). 손잡이 저장 파일을 못 읽으면 켬 — 넘어가기는 안전한 기본이다
func knobOff() bool {
	h, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	v, err := knob.Local(h, "resident_reexec", nil, time.Now())
	return err == nil && v == "0"
}

// Check: 실행 파일이 바뀌었고 그 바뀐 stat이 두 바퀴 연속 같으면(손 cp·제자리 쓰기로 반쯤 쓴 판을 exec하지 않게) 새 판으로 exec.
// exec 전에 손잡이(resident_reexec=0이면 넘어가지 않음)와 새 판 --version을 본다: 안 뜨면 이 판으로 계속(badRetry마다 다시 봄),
// 판 문자열이 이 판과 같으면(커밋이 있는 판끼리 — 파일만 다시 쓰임) exec 없이 그 파일을 지금 판으로·판 표시도 그 파일로.
// 성공하면 돌아오지 않는다. 실패하면 한 줄 남기고 그 판을 지금 판으로 삼아(같은 판으로 다시 시도하지 않는다) 돌아온다
func (s *Self) Check() {
	if s == nil {
		return
	}
	st, err := os.Stat(s.path)
	if err != nil || same(st, s.st) {
		s.next = nil // 못 읽음(까는 중)은 다음 바퀴에
		return
	}
	if s.next == nil || !same(st, s.next) {
		s.next = st
		return
	}
	if proc.Busy() {
		return // 띄워 기다리는 자식이 끝난 뒤 바퀴에
	}
	if knobOff() {
		if s.off == nil || !same(st, s.off) {
			s.off = st
			s.log("새 판이 깔렸지만 손잡이 resident_reexec=0 — 넘어가지 않고 이 판으로 계속(손으로 다시 띄울 때까지)")
		}
		return
	}
	if s.bad != nil && same(st, s.bad) && time.Since(s.badAt) < badRetry {
		return
	}
	v, err := s.probe(s.path)
	if err != nil {
		if s.bad == nil || !same(st, s.bad) {
			s.log(fmt.Sprintf("새 판이 뜨지 않는다(%s --version: %v) — 넘어가지 않고 이 판으로 계속, 다시 깔리면 그 판으로", s.path, err))
		}
		s.bad, s.badAt = st, time.Now()
		return
	}
	if version.Commit != "" && strings.HasSuffix(v, "(Go "+version.Commit+")") {
		s.st, s.next = st, nil
		if err := resident.Save(s.who, s.path, st); err != nil {
			s.log("판 표시를 못 남김(" + err.Error() + ")")
		}
		s.log(fmt.Sprintf("실행 파일만 다시 쓰였다(같은 판 %s) — 다시 실행하지 않는다", version.Commit))
		return
	}
	old := s.st.ModTime().Format(time.DateTime)
	if version.Commit != "" {
		old = version.Commit + " " + old
	}
	s.log(fmt.Sprintf("넘겨줌 %s 새 판이 깔렸다(옛 판 %s → 새 판 %s %s) — 새 판으로 이어 돈다", s.path, old, v, st.ModTime().Format(time.DateTime)))
	s.rotateLog()
	err = s.exec(s.path, os.Args, os.Environ())
	s.log(fmt.Sprintf("새 판으로 exec 실패(%v) — 이 판으로 계속", err))
	s.st, s.next = st, nil
}

// DefaultLogMax: 기록 상한 기본값 — 지킴이(hc-launchd-guard --log)와 넘겨줌 직전 돌리기가 같은 값을 쓴다
const DefaultLogMax = 8 << 20

// LogMax: 기록 상한 바이트 HC_LAUNCHD_GUARD_LOG_MAX(없으면 DefaultLogMax, 0 = 돌리지 않음). 못 읽으면 warn에 한 줄 남기고 기본값.
// 지킴이와 넘겨줌 직전 돌리기가 같이 부른다(한 뜻)
func LogMax(warn func(string)) int64 {
	if v := os.Getenv("HC_LAUNCHD_GUARD_LOG_MAX"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
			return n
		}
		warn(fmt.Sprintf("경고 — HC_LAUNCHD_GUARD_LOG_MAX=%q 를 읽지 못해 기본 %d바이트", v, DefaultLogMax))
	}
	return DefaultLogMax
}

// rotateAlertEvery: 기록을 못 돌릴 꼴이면 넘겨줌마다가 아니라 이만큼에 한 번 알린다(상태 폴더의 도장 — exec 뒤 새 판에도 이어진다)
const rotateAlertEvery = 24 * time.Hour

// rotateLog: 넘겨줌 직전 기록 돌리기 — 지킴이(hc-launchd-guard)는 터미널이 살아 있으면 기록을 안 돌려, 같은 터미널에서 새 판으로
// 이어 도는 상주 도구의 기록이 상한을 넘어 자랐다(ht-smalls-1130 — watch.log 26MB). 표준 출력이 보통 파일이고 상한(LogMax — 지킴이와
// 같은 값·뜻, 0이면 안 돌림)을 넘었으면 <파일>.1로 복사하고 비운다(copytruncate — 쓰는 fd는 O_APPEND라 그대로 비운 끝에 잇는다).
// 파일 이름은 지킴이가 준 HC_LAUNCHD_GUARD_LOG(표준 출력과 같은 파일일 때), 아니면 표준 출력 자체에서 찾는다 — 그 환경이 생기기 전에
// 뜬 상주는 몇 번을 넘어가도 환경이 안 생긴다(ht-recheck-smalls-b, watch.log 27.8MB). 표준 출력이 터미널·파이프면 돌릴 것이 없다.
// 이름을 못 찾거나 옮기지 못하면 하루 한 번 기록 한 줄 + 운영 기록(oplog 경고). 지킴이처럼 한 세대
func (s *Self) rotateLog() {
	out, err := os.Stdout.Stat()
	if err != nil || !out.Mode().IsRegular() {
		return
	}
	max := LogMax(s.log)
	if max <= 0 || out.Size() <= max {
		return
	}
	p := os.Getenv("HC_LAUNCHD_GUARD_LOG")
	if st, err := os.Stat(p); p == "" || err != nil || !os.SameFile(st, out) {
		if p, err = s.outPath(); err == nil {
			if st, err = os.Stat(p); err == nil && !os.SameFile(st, out) {
				err = fmt.Errorf("찾은 이름 %s은 표준 출력과 다른 파일", p)
			}
		}
		if err != nil {
			s.cantRotate(fmt.Sprintf("기록(표준 출력)이 %d바이트(상한 %d)인데 파일 이름을 못 찾아 돌리지 못했다: %v", out.Size(), max, err))
			return
		}
	}
	if err := copyFile(p, p+".1"); err != nil {
		s.cantRotate(fmt.Sprintf("기록 %s이 %d바이트(상한 %d)인데 옮기지 못해 그대로 잇는다: %v", p, out.Size(), max, err))
		return
	}
	if err := os.Truncate(p, 0); err != nil {
		s.cantRotate(fmt.Sprintf("기록 %s을 %s.1로 복사했는데 비우지 못했다: %v", p, p, err))
		return
	}
	s.log(fmt.Sprintf("기록 %s이 %d바이트(상한 %d)라 %s.1로 옮기고 비웠다", p, out.Size(), max, p))
}

// cantRotate: 못 돌린 까닭 한 줄 — 상태 폴더 도장(rotate-alert.<도구>)이 rotateAlertEvery 안이면 남기지 않는다
func (s *Self) cantRotate(msg string) {
	stamp := filepath.Join(s.stateDir, "rotate-alert."+strings.ReplaceAll(s.who, " ", "-"))
	if st, err := os.Stat(stamp); err == nil && time.Since(st.ModTime()) < rotateAlertEvery {
		return
	}
	err := os.MkdirAll(s.stateDir, 0o755)
	if err == nil {
		err = os.WriteFile(stamp, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644)
	}
	if err != nil {
		msg += "(도장을 못 남겨 다음 넘겨줌에도 알린다: " + err.Error() + ")"
	}
	s.log(msg + " — 하루 한 번 알림")
	oplog.Log(s.who, "handoff", oplog.Warn, -1, msg)
}

// stdoutPath: 표준 출력(fd 1)으로 열린 파일의 경로 — 리눅스는 /proc, 그 밖(macOS)은 이 pid의 fd 1만 묻는 lsof(10초 상한).
// 넘겨줌 직전에 상한을 넘었을 때만 부른다
func stdoutPath() (string, error) {
	if runtime.GOOS == "linux" {
		return os.Readlink("/proc/self/fd/1")
	}
	b, err := proc.OutputMax(exec.Command(holders.Path(), "-w", "-a", "-p", strconv.Itoa(os.Getpid()), "-d", "1", "-Fn"), 10*time.Second)
	if err != nil {
		return "", fmt.Errorf("lsof: %w", err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "n/") {
			return l[1:], nil
		}
	}
	return "", fmt.Errorf("lsof 출력에 fd 1의 이름이 없다")
}

func copyFile(from, to string) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

func same(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size()
}
