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
	"runtime"
	"strconv"
	"syscall"
	"time"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/workermac"
)

func init() { register("verify-gate", verifyGateMain, noHelp) }

// vgPoll: 부하를 다시 보는 간격(1분 부하는 천천히 내려온다 — 15초면 충분히 곧)
const vgPoll = 15 * time.Second

// vgEnv: 관문이 바깥에서 받는 것(시험이 바꾼다)
type vgEnv struct {
	load  func() (float64, bool)
	cpus  int
	now   func() time.Time
	sleep func(time.Duration) int // 0 = 다 잤음, 그 밖 = 끊긴 종료 코드(128+신호)
	label func(v string)          // 꼬리표 verify_wait 달기(빈 값 = 떼기)
	w     io.Writer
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
	e := vgEnv{load: workermac.Load1, cpus: runtime.NumCPU(), now: time.Now, w: os.Stdout,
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
		label: vgLabel(os.Getenv("HC_TERMINAL_ID"))}
	return vgGate(e, max, time.Duration(wait)*time.Minute)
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
		l, ok := e.load()
		if !ok {
			fmt.Fprintln(e.w, "검증 관문: 부하를 못 읽어 그대로 시작(모름은 막지 않는다)")
			return 0
		}
		waited := e.now().Sub(t0)
		pct := int(l * 100 / float64(e.cpus))
		if workermac.Below(l, e.cpus, max) {
			fmt.Fprintf(e.w, "검증 관문: 부하 %.1f/%d코어(%d%%) < 기준 %d%% — %d초 기다림\n", l, e.cpus, pct, max, int(waited.Seconds()))
			return 0
		}
		if waited >= wait {
			fmt.Fprintf(e.w, "검증 관문: 부하 %.1f/%d코어(%d%%)가 기준 %d%%를 넘은 채 %d분을 기다려 상한(verify_load_wait)을 넘겼다 — 그대로 시작\n",
				l, e.cpus, pct, max, int(waited.Minutes()))
			return 0
		}
		if m := waited.Truncate(time.Minute); m > said { // 화면·로그에는 1분에 한 줄
			said = m
			fmt.Fprintf(e.w, "검증 대기(부하 %.1f/%d코어 — %d분째, 기준 %d%%·상한 %d분)\n", l, e.cpus, int(m.Minutes()), max, int(wait.Minutes()))
		}
		e.label(fmt.Sprintf("%d:%d:%.2f:%d", t0.Unix(), e.now().Unix(), l, e.cpus))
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
