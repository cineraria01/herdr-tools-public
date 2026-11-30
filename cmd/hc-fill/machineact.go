package main

// machineAct — 기계 실행 중 조정 한 곳(ht-machine-out, 2026-12-01 사용자 「바로 사용함 사용안함, 그리고 자리수, 순위 등등을 조정 가능하도록」
// 「급하게 그 컴퓨터를 워커 순위에서 빼거나, 워커로 이번 일까지만 하고 다음 일부터는 안하게」). 명령줄(machineCmd)과 웹 화면이 이 함수만 부른다.
// 받기 상태는 손잡이 pause@<기계> 하나의 값(업계의 cordon/drain 꼴 두 단계 — 사용자 「새 일만 막기 (추천)」: 하던 일은 멈추거나 옮기지 않는다):
//   받기(accept) 지움·0 · 이번 일까지만(drain) 1 · 빼기(out) 2. 판정은 아래 machHold 한 곳

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"herdr-tools/internal/knob"
	"herdr-tools/internal/opsstate"
)

// 받기 상태(손잡이 pause@<기계>): 0 받는 중 · 1 이번 일까지만(새 레인 안 받음) · 2 뺌(병합 검증·착지 실행도 안 받음).
// 멈춤을 읽는 곳은 모두 machHold로 — 새 레인 막기(machRoom·부하 재기·advise)는 machPaused(1·2), 병합 검증 목록 빼기(specverifiers.go)는 holdOut(2)만
const holdOut = 2

// machHold: 그 기계의 받기 상태(살아 있는 손잡이 > 설정 파일 > 0)
func machHold(m string) int {
	n, _, _ := machHoldAt(m, time.Now())
	return n
}

// machHoldAt: 받기 상태와 기한(유닉스 초, 0 = 계속)·출처(「실행 중 조정」·「설정 파일」, 받는 중의 기본이면 빈 글)
func machHoldAt(m string, now time.Time) (int, int64, string) {
	d, _ := knob.Find("pause@" + m)
	v, src, e := knob.Resolve(d, knobEntries(), knobFile(), "", now)
	n, _ := strconv.Atoi(v)
	switch {
	case src == knob.FromKnob && e != nil:
		return n, e.Until, "실행 중 조정"
	case src == knob.FromFile:
		return n, 0, "설정 파일"
	}
	return 0, 0, ""
}

func machPaused(m string) bool { return machHold(m) > 0 }

// withAccept: 상태 한 장 기계 줄에 받기 상태 칸(대기열 밖 기계 nq는 빈 칸 그대로)
func withAccept(x opsstate.Machine, nq bool, now time.Time) opsstate.Machine {
	if !nq {
		lv, until, from := machHoldAt(x.Name, now)
		x.Accept, x.AcceptUntil, x.AcceptFrom = opsstate.AcceptWord(lv), until, from
		x.OutPending = lv == holdOut && !outReached(x.Name)
	}
	return x
}

// 동작 — 명령줄 인자 --<동작>과 같은 낱말
const (
	maAccept = "resume"      // 받기: 이번 일까지만·뺌을 모두 푼다
	maDrain  = "pause"       // 이번 일까지만: 새 레인을 안 받음
	maOut    = "out"         // 빼기: 새 레인 + 병합 검증·착지 실행도 안 받음
	maSeats  = "seats"       // 자리 상한(값 n 또는 -)
	maTier   = "tier"        // 순위 0~9(값 n 또는 -)
	maPinned = "pinned-only" // 지목한 레인만
	maAll    = "all-lanes"   // 모든 레인(지목만 풂)
)

// machReq: 조정 하나 — Val은 seats·tier만, For는 분(빈 값 = 계속), By는 누가(빈 값 = 부른 터미널 주소 또는 사람, 웹은 「web:<기기>」)
type machReq struct {
	M, Act, Val, For, Why, By string
	Force, Dry                bool
}

// machKnob: 동작의 손잡이 이름
func (r machReq) knob() string {
	return map[string]string{maAccept: "pause@", maDrain: "pause@", maOut: "pause@", maSeats: "seats@", maTier: "tier@",
		maPinned: "pinned_only@", maAll: "pinned_only@"}[r.Act] + r.M
}

// machineAct: 조정 하나를 손잡이에 쓰고 일지(knob set·unset 줄 — 누가·전 값)와 조정 기록(machine.log)에 남긴다
// machActMu: machineAct를 하나씩 — 손잡이 캐시를 다시 쓰니 웹 처리기(요청마다 고루틴)가 함께 불러도 경쟁하지 않게(감사 atpbxzd 낮음 1)
var machActMu sync.Mutex

// 앞뒤로 손잡이를 새로 읽게 한다 — 오래 도는 프로세스(웹)가 여러 번 부르거나 뒤에 상태를 읽어도 지금 파일 기준
func machineAct(r machReq, now time.Time) error {
	machActMu.Lock()
	defer machActMu.Unlock()
	reload := func() { knobOnce, knobES = sync.Once{}, nil }
	reload()
	defer reload()
	if !machineKnown(r.M) {
		return fmt.Errorf("설정에 없는 기계: %s — machine 줄의 이름만", r.M)
	}
	if r.knob() == r.M {
		return fmt.Errorf("모르는 동작: %q", r.Act)
	}
	unset := r.Val == "-"
	if r.Act == maAccept { // 설정 파일에 정해 둔 멈춤이 있으면 지워도 산다 — 0으로 덮는다(--all-lanes와 같은 까닭)
		c, ok := knobFile()[r.knob()]
		unset = !ok || c.Value == "0"
	}
	if r.For != "" && (unset || r.Act == maAccept) {
		return fmt.Errorf("--for는 값을 두는 조정에만(받기·- 는 기한이 없다)")
	}
	var a []string
	if unset {
		a = []string{r.knob(), "--why", r.Why}
	} else {
		// --all-lanes·받기는 0으로 둔다(지우면 설정 파일에 정해 둔 1이 다시 산다)
		v := map[string]string{maDrain: "1", maOut: "2", maPinned: "1", maAll: "0", maAccept: "0"}[r.Act]
		if v == "" {
			v = r.Val
		}
		why := r.Why
		if r.Act == maAccept && strings.TrimSpace(why) == "" {
			why = "받기(--resume) — 설정 파일의 멈춤을 덮음"
		}
		a = []string{r.knob(), v, "--why", why}
		if r.For != "" {
			a = append(a, "--for", r.For)
		}
	}
	if r.Force {
		a = append(a, "--force")
	}
	if r.Dry {
		a = append(a, "--dry-run")
	}
	var err error
	if unset {
		err = knobUnsetAs(a, now, r.By)
	} else {
		err = knobSetAs(a, now, r.By)
	}
	if err != nil || r.Dry { // 미리 보기는 조정 기록도 안 남긴다
		return err
	}
	what := r.Act
	if r.Act == maSeats || r.Act == maTier {
		what += " " + r.Val
	}
	by := r.By
	if by == "" {
		by = knobBy()
	}
	if e := appendLine(DATA+"/machine.log", strings.Join([]string{stampLog(), by, r.M, what, dash(flat1(r.For)), dash(flat1(r.Why))}, "\t")); e != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 조정 기록을 남기지 못함: %v\n", e)
	}
	return nil
}
