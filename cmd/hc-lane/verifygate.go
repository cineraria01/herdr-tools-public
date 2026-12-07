package main

// verify-gate: 저장소 검증 부하 관문(2026-11-30 ht-verify-load-gate, docs/hc-lane/verify-load-gate.md — 사용자 「상한 자동 계산 + 검증은
// 부하 보고 시작」). 레인 수(자리)는 부하를 못 막는다 — CPU를 다 쓰는 것은 검증이다. 업계의 부하 기반 수용 제어(make -l·GNU parallel --load)
// 처럼 무거운 검증은 이 기계의 1분 부하가 코어 수의 verify_load_max % 밑일 때만 시작하고, 아니면 기다린다.
//
//	hc-lane verify-gate
//
// 저장소의 검증 스크립트가 무거운 검증 직전에 저장소 뿌리에서 부른다(다른 저장소도 같은 한 줄 — 문서). 종료 0 = 시작해도 됨(늘 — 부하 낮음·
// 기다림 상한 넘김·부하 모름·손잡이 0·병합 검증 자리), 128+신호 = 기다리다 끊김. 부하 판정은 병합기 한가함(--spec-idle)과 같은 값·같은
// 셈(workermac.Load1·Below, runtime.NumCPU). 기다리는 동안 이 터미널($HC_TERMINAL_ID)에 꼬리표 verify_wait=<시작>:<잰 때>:<부하>:<코어>를
// 달아 hc-fill status·상황판의 그 레인 단계 글에 「검증 대기(부하 x/코어 — n분째)」가 보이게 하고, 끝나면 뗀다.

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/lockx"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/verified"
	"herdr-tools/internal/workermac"
)

func init() { register("verify-gate", verifyGateMain, noHelp) }

// vgPoll: 부하를 다시 보는 간격(1분 부하는 천천히 내려온다 — 15초면 충분히 곧)
const vgPoll = 15 * time.Second

// vgAdmitGrace: 직전 통과자가 본문 검증 프로세스를 띄울 최소 유예(동시 통과·부하 시차 겹침 방지)
const vgAdmitGrace = 5 * time.Second

// vgEnv: 관문이 바깥에서 받는 것(시험이 바꾼다)
type vgEnv struct {
	load      func() (float64, bool)
	verifies  func() (int, bool) // nil이면 검사 생략(기존 단위 시험 호환)
	admitLock string             // 빈 값이면 직렬화 파일 생략(기존 단위 시험 호환)
	grace     time.Duration      // 0이면 vgAdmitGrace
	cpus      int
	now       func() time.Time
	sleep     func(time.Duration) int // 0 = 다 잤음, 그 밖 = 끊긴 종료 코드(128+신호)
	label     func(v string)          // 꼬리표 verify_wait 달기(빈 값 = 떼기)
	w         io.Writer
}

func verifyGateMain(a []string) int {
	if len(a) != 0 {
		fmt.Fprintln(os.Stderr, "hc-lane verify-gate: 인자를 받지 않는다")
		return 2
	}
	if os.Getenv("HERDR_VERIFY_GATE") == "1" { // 병합기가 자리를 준 병합 검증 — 부하를 보지 않고 맡긴다(merger-spec-verify.md 「병합 검증 자리」)
		fmt.Println("검증 관문: 병합 검증 자리(HERDR_VERIFY_GATE=1) — 부하를 보지 않고 시작")
		return 0
	}
	max, wait := vgKnobs(os.Stderr)
	sc := make(chan os.Signal, 1)
	signal.Notify(sc, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer signal.Stop(sc)
	e := vgEnv{
		load:      workermac.Load1,
		verifies:  vgCountVerifies,
		admitLock: vgAdmitLockPath(),
		grace:     vgAdmitGrace,
		cpus:      runtime.NumCPU(),
		now:       time.Now,
		w:         os.Stdout,
		sleep: func(d time.Duration) int {
			select {
			case s := <-sc:
				if n, ok := s.(syscall.Signal); ok {
					return 128 + int(n)
				}
				return 130
			case <-time.After(d):
				return 0
			}
		},
		label: vgLabel(os.Getenv("HC_TERMINAL_ID")),
	}
	return vgGate(e, max, time.Duration(wait)*time.Minute)
}

type vgCheck struct {
	load    float64
	loadOK  bool
	below   bool
	active  int
	inGrace bool
	admit   bool
}

// vgAdmitLockPath: 관문 통과 직렬화·직전 통과 시각 기록 파일(사용자 캐시 폴더 herdr-tools/verify-gate-admit.lock)
func vgAdmitLockPath() string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "herdr-tools", "verify-gate-admit.lock")
}

// vgVerifyGateMark: 관문에서 대기 중인 hc-lane verify-gate 프로세스인가
func vgVerifyGateMark(args string) bool {
	f := strings.Fields(args)
	return len(f) > 1 && filepath.Base(f[0]) == "hc-lane" && f[1] == "verify-gate"
}

// vgActiveVerifies: ps 표에서 실제 본문이 도는 다른 전체 검증 나무 수(뿌리 vgFullMark — 조상에 뿌리가 없는 것만).
// busy.VerifyCount(병합기 고르기 — 단발 시험도 센다)와 달리 단발 시험은 세지 않는다. 자기 조상(self)과 자손 가운데 hc-lane verify-gate가
// 살아 있어 관문에서 대기 중인 다른 나무는 빼고 센다(관문 대기 중인 검증끼리 서로를 보고 기다리는 라이브락 방지).
func vgActiveVerifies(ps string, self int) int {
	type row struct {
		pid, ppid  int
		full, gate bool
	}
	pp, full := map[int]int{}, map[int]bool{}
	var rows []row
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil {
			continue
		}
		pp[pid], full[pid] = ppid, vgFullMark(f[2:])
		rows = append(rows, row{pid: pid, ppid: ppid, full: full[pid], gate: vgVerifyGateMark(strings.Join(f[2:], " "))})
	}
	mine := map[int]bool{}
	for p, k := self, 0; p > 1 && k < 256 && !mine[p]; p, k = pp[p], k+1 {
		mine[p] = true
	}
	waiting := map[int]bool{}
	for _, r := range rows {
		if !r.gate || mine[r.pid] {
			continue
		}
		for p, k := r.pid, 0; p > 1 && k < 256 && !mine[p] && !waiting[p]; p, k = pp[p], k+1 {
			waiting[p] = true
		}
	}
	n := 0
	for _, r := range rows {
		if !r.full || mine[r.pid] || waiting[r.pid] {
			continue
		}
		root := true // 조상에 다른 뿌리가 있으면 같은 나무(껍데기와 그 자식은 하나)
		for p, k := r.ppid, 0; p > 1 && k < 256 && !waiting[p]; p, k = pp[p], k+1 {
			if full[p] && !mine[p] {
				root = false
				break
			}
		}
		if root {
			n++
		}
	}
	return n
}

// vgFullMark: 저장소 전체 검증 나무의 뿌리 — 명령 줄에 검증 스크립트가 든 것, 병합 검증(--spec-verify·--land-run), hc-lane land,
// 검증 스크립트가 exec로 바뀐 전체 검증 실행기(실행 파일 이름이 -verify로 끝남 — 그 자식이 잠깐 쉬어도 실행기로 잡힌다).
// 옆 레인이 스크립트 밖에서 단발로 돌리는 단일 패키지 go test·pytest(busy heavyMark)는 뿌리가 아니다 — 부하로만 본다
// (16코어 부하 8%인데 옆 레인의 단발 go test 한 줄로 전체 검증이 13분 넘게 굶었다, 2026-12-08 ht-hcfill-place-flake)
func vgFullMark(f []string) bool {
	if len(f) == 0 {
		return false
	}
	if strings.Contains(strings.Join(f, " "), verified.Script) || slices.Contains(f, "--spec-verify") || slices.Contains(f, "--land-run") ||
		strings.HasSuffix(filepath.Base(f[0]), "-verify") {
		return true
	}
	return len(f) > 1 && filepath.Base(f[0]) == "hc-lane" && f[1] == "land"
}

// vgCountVerifies: 이 기계에서 본문이 도는 다른 검증 나무 수. ps를 못 읽으면 ok=false(모름은 막지 않는다)
func vgCountVerifies() (int, bool) {
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=,args=").Output()
	if err != nil {
		return 0, false
	}
	return vgActiveVerifies(string(out), os.Getpid()), true
}

// vgTryAdmit: 판정 순간에만 admitLock(flock)을 짧게 쥐고 직전 통과 유예·실행 중 검증 나무·1분 부하를 함께 본다.
// 잠금을 쥔 채 sleep하지 않는다(이 함수가 반환할 때 defer로 즉시 푼다).
func vgTryAdmit(e vgEnv, max int) vgCheck {
	locked := false
	if e.admitLock != "" {
		if os.MkdirAll(filepath.Dir(e.admitLock), 0o755) == nil {
			if f, err := lockx.Lock(e.admitLock); err == nil {
				defer f.Close()
				locked = true
			}
		}
	}
	l, ok := e.load()
	if !ok {
		return vgCheck{loadOK: false, admit: true}
	}
	active := 0
	if e.verifies != nil {
		if n, vok := e.verifies(); vok {
			active = n
		}
	}
	inGrace := false
	if locked {
		grace := e.grace
		if grace <= 0 {
			grace = vgAdmitGrace
		}
		if b, err := os.ReadFile(e.admitLock); err == nil {
			if ns, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && ns > 0 {
				if el := e.now().Sub(time.Unix(0, ns)); el >= 0 && el < grace {
					inGrace = true
				}
			}
		}
	}
	below := workermac.Below(l, e.cpus, max)
	if below && active == 0 && !inGrace {
		if locked {
			_ = os.WriteFile(e.admitLock, []byte(strconv.FormatInt(e.now().UnixNano(), 10)+"\n"), 0o644)
		}
		return vgCheck{load: l, loadOK: true, below: true, admit: true}
	}
	return vgCheck{load: l, loadOK: true, below: below, active: active, inGrace: inGrace}
}

// vgTouchAdmit: 상한 넘김으로 통과할 때 직전 통과 시각을 짧게 기록한다(실패는 무시)
func vgTouchAdmit(e vgEnv) {
	if e.admitLock == "" || os.MkdirAll(filepath.Dir(e.admitLock), 0o755) != nil {
		return
	}
	f, err := lockx.Lock(e.admitLock)
	if err != nil {
		return
	}
	defer f.Close()
	_ = os.WriteFile(e.admitLock, []byte(strconv.FormatInt(e.now().UnixNano(), 10)+"\n"), 0o644)
}

// vgGate: 관문 본체. max는 %(0이면 끔 — 아무것도 안 찍고 바로), wait는 기다림 상한
func vgGate(e vgEnv, max int, wait time.Duration) int {
	if max <= 0 {
		return 0
	}
	t0 := e.now()
	labeled, said := false, time.Duration(-1)
	defer func() {
		if labeled {
			e.label("")
		}
	}()
	for {
		c := vgTryAdmit(e, max)
		if !c.loadOK {
			fmt.Fprintln(e.w, "검증 관문: 부하를 못 읽어 그대로 시작(모름은 막지 않는다)")
			return 0
		}
		waited := e.now().Sub(t0)
		pct := int(c.load * 100 / float64(e.cpus))
		if c.admit {
			fmt.Fprintf(e.w, "검증 관문: 부하 %.1f/%d코어(%d%%) < 기준 %d%% — %d초 기다림\n", c.load, e.cpus, pct, max, int(waited.Seconds()))
			return 0
		}
		if waited >= wait {
			vgTouchAdmit(e)
			if !c.below {
				fmt.Fprintf(e.w, "검증 관문: 부하 %.1f/%d코어(%d%%)가 기준 %d%%를 넘은 채 %d분을 기다려 상한(verify_load_wait)을 넘겼다 — 그대로 시작\n",
					c.load, e.cpus, pct, max, int(waited.Minutes()))
			} else {
				fmt.Fprintf(e.w, "검증 관문: 다른 검증 대기(부하 %.1f/%d코어(%d%%))로 %d분을 기다려 상한(verify_load_wait)을 넘겼다 — 그대로 시작\n",
					c.load, e.cpus, pct, int(waited.Minutes()))
			}
			return 0
		}
		if m := waited.Truncate(time.Minute); m > said { // 화면·로그에는 1분에 한 줄
			said = m
			switch {
			case !c.below:
				fmt.Fprintf(e.w, "검증 대기(부하 %.1f/%d코어 — %d분째, 기준 %d%%·상한 %d분)\n", c.load, e.cpus, int(m.Minutes()), max, int(wait.Minutes()))
			case c.active > 0:
				fmt.Fprintf(e.w, "검증 대기(다른 검증 %d개 실행 중 · 부하 %.1f/%d코어 — %d분째, 기준 %d%%·상한 %d분)\n", c.active, c.load, e.cpus, int(m.Minutes()), max, int(wait.Minutes()))
			default:
				fmt.Fprintf(e.w, "검증 대기(직전 통과 유예 · 부하 %.1f/%d코어 — %d분째, 기준 %d%%·상한 %d분)\n", c.load, e.cpus, int(m.Minutes()), max, int(wait.Minutes()))
			}
		}
		e.label(fmt.Sprintf("%d:%d:%.2f:%d", t0.Unix(), e.now().Unix(), c.load, e.cpus))
		labeled = true
		if rc := e.sleep(vgPoll); rc != 0 {
			fmt.Fprintf(e.w, "끊김 — 검증 대기 %d초에서\n", int(e.now().Sub(t0).Seconds()))
			return rc
		}
	}
}

// vgLabel: 이 터미널에 꼬리표 verify_wait를 다는 함수(터미널 밖이면 아무것도 안 함). 보이는 글만이라 실패는 버린다(관문을 막지 않는다)
func vgLabel(term string) func(string) {
	return func(v string) {
		if term == "" {
			return
		}
		c := exec.Command("hc", "label", term, "verify_wait="+v)
		c.Stdout, c.Stderr = io.Discard, io.Discard
		_ = proc.RunMax(c, 5*time.Second) // 보이는 글만 — 못 달아도 관문은 그대로
	}
}

// vgKnobs: verify_load_max(%)·verify_load_wait(분). 환경 변수 HERDR_VERIFY_LOAD_MAX가 앞서고, 그다음 이 기계 손잡이 저장 파일(지휘 기계),
// 없으면 이 저장소(작업 폴더) origin의 원격 참조 refs/herdr/knobs, 거기 없는 값은 손잡이 설정 파일, 그것도 없으면 기본(hc-sweep knobVals와 같은 길)
func vgKnobs(stderr io.Writer) (max, wait int) {
	if os.Getenv("HERDR_VERIFY_LOAD_MAX") == "0" { // 끔(병합기가 띄운 검증·시험) — 저장 파일·원격 참조를 읽지 않는다(감사 atpajgb 낮음 3)
		return 0, 0
	}
	now := time.Now()
	vals := knob.Remote{}
	home := os.Getenv("HOME")
	if _, err := os.Stat(knob.Path(home)); err == nil {
		es, err := knob.Load(knob.Path(home))
		if err != nil {
			fmt.Fprintf(stderr, "hc-lane verify-gate: 손잡이를 못 읽어 설정 파일·기본으로: %v\n", err)
		}
		for n, e := range es {
			if e.Live(now) {
				vals[n] = e.Value
			}
		}
	} else if dir, err := os.Getwd(); err == nil {
		r, st := knob.ReadRemote(dir, io.Discard, now)
		if st == gitx.Unknown {
			fmt.Fprintf(stderr, "hc-lane verify-gate: 손잡이 참조를 못 읽어 설정 파일·기본으로(%s)\n", dir)
		}
		vals = r
	}
	vals = vals.With(knob.LoadConf(knob.ConfPath(), stderr))
	if v := os.Getenv("HERDR_VERIFY_LOAD_MAX"); v != "" {
		vals["verify_load_max"] = v
	}
	return vgInt(vals, "verify_load_max"), vgInt(vals, "verify_load_wait")
}

// vgInt: 손잡이 값(없거나 범위 밖이면 표의 기본)
func vgInt(vals knob.Remote, name string) int {
	d, _ := knob.Find(name)
	v, ok := vals[name]
	if !ok || d.Check(v) != nil {
		v = d.Default
	}
	n, _ := strconv.Atoi(v)
	return n
}
