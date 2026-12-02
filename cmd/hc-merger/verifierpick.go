package main

// 무거운 검증을 어디서 돌릴지 — 고르기 한 곳(ht-merger-pick-one, 2026-11-30 사용자 「둘 다 다시 짜기」. 앞선 갈래 merger-verifier-pick 11-24 ·
// ht-merger-gate-slot 11-26 · ht-merger-land-offload 11-26의 landPick·landBest를 하나로). 한 바퀴의 무거운 검증 전부(맨 앞 추측·맨 앞 착지
// 실행·맨 앞 혼자·앞 무리·뒤 추측·미리 줄)를 specPick 하나가 같은 잰 값(이 바퀴 처음 한 번)과 같은 busy(이 바퀴에 맡긴 기계)로 배정한다.
// 결정표는 docs/hc-lane/merger.md 「검증 기계 고르기」, 표 시험은 pick_test.go.
//
//   - 재기: 후보 기계마다 싼 확인 한 번(hc exec --on <기계> --json --timeout <상한> -- hc-lane merger --spec-idle — 그 기계에서 도는
//     저장소 검증 수·1분 부하·코어 수, 읽기만). 확인을 못 한 기계(안 닿음·시간 넘김·꼴이 다름)는 모름 — 고르지 않는다.
//   - 기준 하나: 「도는 검증 0」인 기계를 검증 기계 목록 차례로(사람이 정한 우선순위 — 빠른 기계 앞, 시끄러운 기계 맨 뒤). 부하는 거르지
//     않고 차례에만: 코어당 부하가 손잡이 idle_load %(기본 50)를 넘은 검증 0 기계는 상한 안 검증 0 기계 뒤(방금 「내줌」으로 비운 기계를
//     남은 1분 부하로 바쁨으로 보지 않게 — 11-30 17:02·18:02). 그다음 병합 검증 자리(ht-merger-gate-slot — 손잡이 merger_gate@<기계> 1 ·
//     그 기계에 병합 검증 0, 코어당 부하 낮은 차례, HERDR_VERIFY_GATE=1로 레인 검증과 다른 잠금. 미리 줄은 안 씀).
//   - 맨 앞이 먼저: 맨 앞이 이 바퀴 직접 검증으로 갈 것이 짓기 전에 정해지면(landFirst — landon.go) 착지 실행 기계를 뒤 추측·미리 줄보다
//     먼저 고르고 busy에 적는다(11-30 11:31·17:03 — 둘째 제출 추측을 띄운 기계에 맨 앞 착지를 보내 스스로 기다림).
//   - 일꾼(--spec-verify)은 검증 전에 같은 확인을 손잡이 busy_wait 초(기본 30) 동안 본다. 도는 검증이 0이 아니면(병합 검증 자리를 받은
//     일꾼은 다른 병합 검증이 돌면) 검증하지 않고 spec 참조를 state=busy(그 기계, 본문에 기다린 것 한 줄)로 고쳐 쓰고 끝난다 — 부하로는
//     바쁨이 아니다. 「바쁨」은 통과도 실패도 아니다(반송·범인 판정에 안 쓴다).
//   - 병합기는 맨 앞이 「바쁨」이면 기다림 상한을 기다리지 않고 그 바퀴에 바쁨을 낸 기계들을 뺀 기계로 다시 띄운다. 같은 제출의
//     바쁨이 손잡이 busy_max(기본 2)번을 넘거나 남은 기계가 없으면 손잡이 front_local대로.
//
// 손잡이는 모두 병합기 일지 폴더의 파일(바퀴마다 읽어 바로 먹는다) > 환경 변수 > 기본. 일꾼 쪽 값(busy_wait)은 병합기가 띄울 때 넘긴다.

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"herdr-tools/internal/busy"
	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/verified"
)

// idleInfo: 한 기계의 한가함 재기
type idleInfo struct {
	load       float64
	cpus       int
	verifies   int  // 도는 저장소 검증 나무 수(verifyCount) — 병합 검증 포함
	gates      int  // 그 가운데 병합 검증(추측 일꾼·착지 실행 — ht-merger-gate-slot)
	gatesKnown bool // gates 칸이 있었다(옛 판 워커의 3칸 꼴은 모름 — 병합 검증 자리로 고르지 않는다)
}

func (i idleInfo) String() string { return i.probe().String() }

// free: 도는 검증 0 — 고르기의 기준 하나(부하는 차례에만 — pickState)
func (i idleInfo) free() bool { return i.verifies == 0 }

// pickState: 잰 값 하나 → 고르기 상태와 까닭(결정표 — docs/hc-lane/merger.md 「검증 기계 고르기」). ok=false(못 잼)면 모름.
// 판정은 대기열 배치와 같은 한 장(busy.ProbeSheet)과 바쁨 판정 하나(busy.Busy) — 문턱만 이 고르기의 손잡이 idle_load(코어당 부하 상한 %).
// 검증 중(레인 갈래 — 레인이 바로 돌리는 시험·렌더 포함 — 이든 병합 갈래든)이면 고르지 않고, 검증 0인데 문턱을 넘으면 검증 0 기계 뒤.
// gate = 그 기계가 병합 검증 자리를 받음(merger_gate@<기계> 1). 까닭은 busy.Busy의 글(「검증 2(레인 1 · 병합 1)」·「코어당 0.85」)
func pickState(i idleInfo, ok bool, pct int, gate bool) (int, string) {
	if !ok {
		return idUnknown, ""
	}
	s := busy.ProbeSheet(i.probe(), 1)
	lv, why := busy.Busy(s, busy.Th{Load: float64(pct) / 100, Now: 1})
	switch {
	case lv == busy.Idle:
		return idIdle, why
	case lv == busy.Unknown:
		return idUnknown, why
	case s.Ver() == 0: // 바쁨(문턱 넘음)이지만 검증 0 — 방금 「내줌」으로 비운 기계의 남은 1분 부하(11-30 17:02·18:02)
		return idHot, why
	case gate && i.gateFree():
		return idGate, why
	}
	if lv == busy.Hot { // 부하 넘음이 먼저 나온 까닭 — 검증 갈래도 붙인다(고르지 않는 까닭은 검증)
		_, vw := busy.Busy(s, busy.Th{Now: 1})
		why = vw + " · " + why
	}
	return idBusy, why
}

// probe: 고르기 값 → 재기(busy.Probe)
func (i idleInfo) probe() busy.Probe {
	return busy.Probe{Load: i.load, Cpus: i.cpus, Ver: i.verifies, Gates: i.gates, GatesKnown: i.gatesKnown}
}

// gateFree: 병합 검증 자리가 빔 — 도는 병합 검증 0(gates 칸을 모르면 false)
func (i idleInfo) gateFree() bool { return i.gatesKnown && i.gates == 0 }

// parseIdle: --spec-idle의 출력 한 줄(「load= cpus= verifies=」, 새 판은 「 gates=」를 더). 꼴이 다르면 ok=false(모름).
// 옛 판 병합기는 4칸 꼴을 모름으로 읽는다 — 섞여 돌 때 고르지 않을 뿐 틀리게 고르지 않는다. 읽기는 대기열 부하 조각과 같은 busy.ParseProbe 하나
func parseIdle(s string) (idleInfo, bool) {
	p, ok := busy.ParseProbe(s)
	return idleOf(p), ok
}

// idleOf: 한가함 재기(busy.Probe) → 고르기 값
func idleOf(p busy.Probe) idleInfo {
	return idleInfo{load: p.Load, cpus: p.Cpus, verifies: p.Ver, gates: p.Gates, gatesKnown: p.GatesKnown}
}

// idleProbe: 이 기계를 잰다(시험이 바꾼다)
var idleProbe = localIdle

// localIdle: 1분 부하·코어 수·도는 저장소 검증 수 — 대기열 바퀴의 기계 한 장이 받는 것과 같은 재기(busy.Measure). 못 재면 ok=false
func localIdle() (idleInfo, bool) {
	p, ok := busy.Measure()
	return idleOf(p), ok
}

// verifyCount: 도는 검증 나무 수와 그 가운데 병합 검증 수 — 표식·셈은 busy.VerifyCount 한 곳
func verifyCount(ps string, self int) (n, gates int) { return busy.VerifyCount(ps, self) }

// specIdleMain: hc-lane merger --spec-idle — 이 기계의 한가함 한 줄(병합기가 hc exec --on으로 부른다). 못 재면 종료 1.
// --repo-read <폴더>…이면 이어서 저장소 읽기 점검 줄들(reporead.go — hc-fill이 부른다). 옛 판은 인자를 거절해(종료 2) 그 줄이 없다 = 모름
// --remote-auth --repo-read <폴더>…이면 그 폴더들로 원격 로그인·쓰기 자격 점검 줄도(remoteauth.go — 점검 줄들 앞에, 한가함·읽기와 함께 돌려 시간을 늘리지 않음).
// --repo-read면 키체인·임시 폴더(env HC_LANE_PROBE_POOL이면 풀도) 점검 줄을 맨 앞에(probe.go)
func specIdleMain(a []string) int {
	ra := len(a) > 0 && a[0] == "--remote-auth"
	if ra {
		a = a[1:]
	}
	rr := len(a) > 0 && a[0] == "--repo-read"
	if !rr && (len(a) != 0 || ra) {
		fmt.Fprintln(os.Stderr, "hc-lane merger: --spec-idle 은 [--remote-auth] --repo-read <폴더>… 말고는 인자를 받지 않는다")
		return 2
	}
	auth := make(chan []string, 1)
	if ra {
		go func() { auth <- remoteAuth(a[1:]) }()
	}
	probes := make(chan []string, 1)
	if rr {
		go func() { probes <- probeLines() }() // 키체인·임시 폴더·풀(probe.go — 읽기 점검과 함께 돌아 시간을 늘리지 않음)
	}
	i, ok := idleProbe()
	if ok {
		fmt.Println(i)
	}
	if rr {
		ls := repoRead(a[1:])
		if ra {
			ls = append(<-auth, ls...)
		}
		for _, l := range append(<-probes, ls...) {
			fmt.Println(l)
		}
	}
	if !ok {
		fmt.Fprintln(os.Stderr, "hc-lane merger: --spec-idle — 부하·도는 검증을 재지 못했다")
		return 1
	}
	return 0
}

// knobInt: 정수 손잡이 — 공통 손잡이 merger_<파일>(knobs.go) > <병합기 일지 폴더>/<파일>(옛 길, 바퀴마다 읽어 바로 먹는다) > 환경 변수 > 기본
func (m *M) knobInt(file, env string, def, min int) int {
	return intSetting(env, m.knobStr(file, env), def, min)
}

// idleLoad: 손잡이 idle_load(HC_LANE_SPEC_IDLE_LOAD, %, 기본 50) — 검증 0 기계 가운데 코어당 부하가 이만큼을 넘으면 차례 뒤(pickState)
func (m *M) idleLoad() int { return m.knobInt("idle_load", "HC_LANE_SPEC_IDLE_LOAD", 50, 1) }

// busyWait: 손잡이 busy_wait(HC_LANE_SPEC_BUSY_WAIT, 초, 기본 30) — 일꾼이 그 기계의 도는 검증 0을 기다리는 상한, 넘으면 「바쁨」
func (m *M) busyWait() int { return m.knobInt("busy_wait", "HC_LANE_SPEC_BUSY_WAIT", 30, 0) }

// busyMax: 손잡이 busy_max(HC_LANE_SPEC_BUSY_MAX, 번, 기본 2) — 같은 맨 앞 제출의 「바쁨」이 이만큼을 넘으면 다시 고르지 않고 front_local
func (m *M) busyMax() int { return m.knobInt("busy_max", "HC_LANE_SPEC_BUSY_MAX", 2, 0) }

// idleMax: 한가함 확인 한 번의 상한(HC_LANE_SPEC_IDLE_MAX, 초, 기본 15)
func idleMax() int {
	return intSetting("HC_LANE_SPEC_IDLE_MAX", os.Getenv("HC_LANE_SPEC_IDLE_MAX"), 15, 1)
}

// 고르기 상태(pickState) — 고르는 차례 idIdle → idHot → idGate. landLive도 idUnknown·idIdle·idBusy를 살아 있음 값으로 빌려 쓴다
const (
	idUnknown = iota // 못 잼 — 고르지 않음
	idIdle           // 검증 0 · 코어당 부하 idle_load% 밑
	idBusy           // 검증 중 — 고르지 않음(착지 실행만 모두 검증 중일 때 — landon.go landChoose)
	idGate           // 검증 중이지만 병합 검증 자리가 빔(손잡이 merger_gate@<기계> 1)
	idHot            // 검증 0 · 코어당 부하 idle_load% 넘음 — 상한 안 검증 0 기계 뒤
)

// pickWord: 고르기 상태의 글(「검증 기계 고르기 — …」 줄·착지 실행 까닭)
var pickWord = [...]string{"모름", "검증 0", "검증 중", "병합 검증 자리", "검증 0·부하 높음"}

// gateOn: 손잡이 merger_gate@<기계>가 1(병합 검증 자리를 받은 기계)
func gateOn(mach string) bool { return rk["merger_gate@"+mach] == "1" }

// cordoned: hc-fill이 저장소 읽기 막힘으로 격리한 기계(원격 손잡이 참조의 cordon@<기계> — 기한이 지났거나 없으면 모름 = 빼지 않음,
// docs/hc-fill/cordon.md). 추측·범인 가리기·미리 검증·나눠 검증·착지 실행 기계로 고르지 않는다. 이미 맡긴 검증은 건드리지 않는다
func cordoned(mach string) bool { return rk[knob.CordonPre+mach] == "1" }

// gateEnv: 그 기계에 띄우는 병합 검증(추측 일꾼·착지 실행)에 줄 env 인자 — 자리를 받은 기계만 HERDR_VERIFY_GATE=1
func gateEnv(mach string) []string {
	if gateOn(mach) {
		return []string{"HERDR_VERIFY_GATE=1"}
	}
	return nil
}

// probeRemote: 그 기계의 한가함(hc exec --on). hc 실패·시간 넘김·0이 아닌 종료·꼴이 다르면 ok=false(모름)와 그 까닭
func probeRemote(mach string) (idleInfo, bool, string) {
	lim := idleMax()
	o, rc, e := boundedRun(time.Duration(lim+10)*time.Second, "hc", nil, "exec", "--on", mach, "--json", "--timeout", strconv.Itoa(lim),
		"--", "hc-lane", "merger", "--spec-idle")
	if rc == 142 {
		return idleInfo{}, false, "시간 넘김"
	}
	r, err := hcjson.ParseExec([]byte(o), []byte(e), rc)
	switch {
	case err != nil:
		return idleInfo{}, false, bcut(80, flat(err.Error()))
	case r.Code != 0 || r.TimedOut:
		return idleInfo{}, false, fmt.Sprintf("종료 %d", r.Code)
	}
	i, ok := parseIdle(string(r.Stdout))
	if !ok {
		return idleInfo{}, false, "꼴이 다름"
	}
	return i, true, ""
}

// idleProbeAll: 이 바퀴 처음 고를 때 — 후보(병합기 기계·도는 추측이 있는 기계 뺌) 전부를 함께 재어 c.idle에 둔다
func (m *M) idleProbeAll(c *specCtx, busy map[string]bool) {
	if c.idle != nil {
		return
	}
	c.idle, c.perCore = map[string]int{}, map[string]float64{}
	pct := m.idleLoad()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var notes, skipped []string
	why := map[string]string{} // 기계 → 잰 값(못 재면 까닭)
	for _, v := range c.vers {
		// 재지 않는 기계도 까닭과 함께 찍는다 — 목록의 기계가 줄에서 빠져 보이지 않게(spec-script-land 다)
		if v.Machine == m.mme {
			skipped = append(skipped, v.Machine+" 병합기 기계")
			continue
		}
		if busy[v.Machine] {
			skipped = append(skipped, v.Machine+" 추측 도는 중")
			continue
		}
		if cordoned(v.Machine) {
			skipped = append(skipped, v.Machine+" 격리(저장소 읽기 막힘)")
			continue
		}
		wg.Add(1)
		go func(mach string) {
			defer wg.Done()
			i, ok, txt := probeRemote(mach)
			st, bw := pickState(i, ok, pct, gateOn(mach))
			if ok {
				txt = i.String()
				if bw != "" {
					txt = bw + " · " + txt
				}
			}
			mu.Lock()
			defer mu.Unlock()
			c.idle[mach], why[mach] = st, txt
			if ok {
				c.perCore[mach] = i.load / float64(i.cpus)
			}
		}(v.Machine)
	}
	wg.Wait()
	for _, v := range c.vers { // 목록 차례로(고르는 차례와 같게)
		if st, ok := c.idle[v.Machine]; ok {
			notes = append(notes, v.Machine+" "+pickWord[st]+"("+why[v.Machine]+")")
		}
	}
	if len(notes) > 0 {
		fmt.Printf("hc-lane merger: 검증 기계 고르기 — %s (한 장과 바쁨 판정 — 검증은 레인 검증·레인이 바로 돌리는 시험·렌더·병합 검증 모두. 차례: 검증 0 → 검증 0·부하 높음(idle_load %d%%) → 병합 검증 자리, 같은 칸은 목록 차례)\n",
			strings.Join(append(notes, skipped...), " · "), pct)
	}
}

// specPick: 고르기 한 곳 — 맡길 검증 기계. 목록 차례로, skip(이 제출에 바쁨을 낸 기계·착지의 죽은 기계·손잡이 목록 밖)은 빼고, avoid가
// 아닌 것을 먼저(없으면 avoid). 차례는 검증 0(idIdle) → 검증 0·부하 높음(idHot) → gate면 병합 검증 자리(idGate, 코어당 부하 낮은 차례 —
// 고르면 c.gpick에 적는다). 병합기 기계·이 바퀴에 맡긴(또는 추측이 도는) 기계·격리·검증 중·모름인 기계는 고르지 않는다. 없으면 빈 값
func (m *M) specPick(c *specCtx, busy, skip map[string]bool, avoid string, gate bool) verified.Verifier {
	var cand []verified.Verifier
	for _, v := range c.vers {
		if !busy[v.Machine] && v.Machine != m.mme && !skip[v.Machine] && !cordoned(v.Machine) {
			cand = append(cand, v)
		}
	}
	if len(cand) == 0 {
		return verified.Verifier{}
	}
	m.idleProbeAll(c, busy)
	pick := func(want int) verified.Verifier {
		var same verified.Verifier
		for _, v := range cand {
			switch {
			case c.idle[v.Machine] != want:
			case v.Machine != avoid:
				return v
			default:
				same = v
			}
		}
		return same
	}
	for _, want := range []int{idIdle, idHot} {
		if v := pick(want); v.Machine != "" {
			return v
		}
	}
	if !gate {
		return verified.Verifier{}
	}
	sort.SliceStable(cand, func(a, b int) bool { return c.perCore[cand[a].Machine] < c.perCore[cand[b].Machine] })
	v := pick(idGate)
	if v.Machine != "" {
		if c.gpick == nil {
			c.gpick = map[string]bool{}
		}
		c.gpick[v.Machine] = true
	}
	return v
}

// specFree: 맡길 검증 기계(specPick — 건너뛸 기계 없이), 없으면 병합 검증 자리
func (m *M) specFree(c *specCtx, busy map[string]bool) verified.Verifier {
	return m.specPick(c, busy, nil, "", true)
}

// busySeen: 이 맨 앞 추측에 바쁨을 낸 기계들(<일지 폴더>/specbusy — 「<아이디> <기계>…」, 다른 아이디면 빈 값)
func (m *M) busySeen(id string) []string {
	b, err := os.ReadFile(m.mj + "/specbusy")
	if err != nil {
		return nil
	}
	f := strings.Fields(string(b))
	if len(f) < 2 || f[0] != id {
		return nil
	}
	return f[1:]
}

// specBusyRedo: 맨 앞 추측 r이 「바쁨」 — 바쁨을 낸 기계를 적고, busy_max를 넘지 않았으면 그 기계들을 뺀 한가한 기계로 곧바로 다시 띄운다.
// 다시 띄웠으면 true(m.wre에 「<바쁨 기계>→<새 기계>」)
func (m *M) specBusyRedo(c *specCtx, r *specRow, busy map[string]bool, lanes string, now int64) bool {
	seen := m.busySeen(r.id)
	from := r.machine
	if !strings.Contains(" "+strings.Join(seen, " ")+" ", " "+from+" ") {
		seen = append(seen, from)
		if err := writeVia(m.mj+"/specbusy", r.id+" "+strings.Join(seen, " ")+"\n"); err != nil {
			fmt.Fprintf(os.Stderr, "hc-lane merger: 바쁨 기계를 적지 못했다(다음 바퀴에 그 기계를 다시 고를 수 있다): %v\n", err)
		}
	}
	if len(seen) > m.busyMax() {
		fmt.Printf("hc-lane merger: 맨 앞 %s 검증 기계가 %d번 바쁨(%s) — 손잡이 busy_max %d를 넘어 다시 고르지 않는다\n", lanes, len(seen), strings.Join(seen, "·"), m.busyMax())
		return false
	}
	skip := map[string]bool{}
	for _, s := range seen {
		skip[s] = true
	}
	note := ""
	if first, again := specRecheckOf(r); again {
		note = first // 한 번 더 확인 중이던 추측이면 첫 실패 메모를 이어 준다
	}
	if !m.specRedo(c, r, busy, skip, "", note, lanes, now) {
		fmt.Printf("hc-lane merger: 맨 앞 %s 가 %s 에서 바쁨 — 맡길 한가한 기계 없음: %s\n", lanes, from, m.pickTally(c, busy, skip, "바쁨 냄", nil))
		return false
	}
	fmt.Printf("hc-lane merger: 맨 앞 %s 가 %s 에서 바쁨 — %s 로 다시 고름\n", lanes, from, r.machine)
	m.wre = from + "→" + r.machine
	return true
}

// pickTally: 맡길 기계가 없을 때 후보(검증 기계 목록 — 병합기 기계·keep이 거짓인 기계 뺌)의 갈래별 수 「검증 중 n · 모름 n · 격리 n ·
// <skipWord> n · 검증 0 n」(0인 갈래는 안 적음, 후보가 없으면 「후보 0」). 검증 중 = 잰 값이 검증 중·병합 검증 자리이거나 이 바퀴에 맡긴(추측이
// 도는 — 그래서 재지 않은) 기계, 모름 = 못 잼, 격리 = cordon, skipWord = skip(이 제출에 바쁨을 냄·착지의 죽은 기계), 검증 0 = 잰 값은 검증 0인데
// 고르지 않은 기계. 「모두 검증 중」·「맡길 한가한 기계 없음」 한 낱말이 못 잼·격리·하나만 검증 중을 가렸다(ht-merge-time-words — 조사 S-6)
func (m *M) pickTally(c *specCtx, busy, skip map[string]bool, skipWord string, keep func(string) bool) string {
	words := []string{"검증 중", "모름", "격리", skipWord, "검증 0"}
	n := make([]int, len(words))
	for _, v := range c.vers {
		mach := v.Machine
		if mach == m.mme || keep != nil && !keep(mach) {
			continue
		}
		st, probed := c.idle[mach]
		switch {
		case skip[mach]:
			n[3]++
		case cordoned(mach):
			n[2]++
		case busy[mach] || !probed: // 재는 바퀴는 병합기 기계·맡김·격리만 안 잰다(idleProbeAll)
			n[0]++
		case st == idUnknown:
			n[1]++
		case st == idBusy || st == idGate:
			n[0]++
		default:
			n[4]++
		}
	}
	var o []string
	for i, w := range words {
		if n[i] > 0 {
			o = append(o, fmt.Sprintf("%s %d", w, n[i]))
		}
	}
	if len(o) == 0 {
		return "후보 0"
	}
	return strings.Join(o, " · ")
}

// holdSep: 일꾼 대기 줄의 머리(검증 자리 대기(…))와 잰 값 사이 — 병합기가 머리만 기록 Wait.Hold로 옮긴다(staterec.go)
const holdSep = " — "

// busyHold <잰 값> <ok> <gate>: 일꾼이 검증 전에 기다리는 것 한 마디 — 「검증 자리 대기(레인 검증 n[ · 병합 검증 m])」(병합 검증 자리를 받은
// 일꾼은 다른 병합 검증만 기다린다 — 「(병합 검증 m)」, gates 칸을 모르면 「(검증 n)」, 못 재면 「(못 잼)」). 옛 글 「부하 대기」는 기다리는
// 것이 부하가 아니라 도는 검증 0인데 부하로 읽혔다(ht-merge-time-words — 조사 S-6)
func busyHold(i idleInfo, ok, gate bool) string {
	switch {
	case !ok:
		return "검증 자리 대기(못 잼)"
	case !i.gatesKnown:
		return fmt.Sprintf("검증 자리 대기(검증 %d)", i.verifies)
	case gate:
		return fmt.Sprintf("검증 자리 대기(병합 검증 %d)", i.gates)
	case i.gates > 0:
		return fmt.Sprintf("검증 자리 대기(레인 검증 %d · 병합 검증 %d)", i.verifies-i.gates, i.gates)
	}
	return fmt.Sprintf("검증 자리 대기(레인 검증 %d)", i.verifies)
}

// specBusyWait: 일꾼 — 검증 전에 이 기계에 도는 검증이 0이 되길(병합 검증 자리를 받은 일꾼은 도는 병합 검증이 0이 되길)
// HC_LANE_SPEC_BUSY_WAIT초(병합기 손잡이 busy_wait가 넘긴 값, 기본 30)까지 본다 — 부하로는 물러나지 않는다(고르기 기준 하나 — specPick.
// 11-30 18:02 방금 끈 추측의 남은 1분 부하로 검증 0인 기계가 30초 만에 바쁨). 되면 ""(로그에 기다린 초 한 줄), 끝내 안 되거나 못 재면
// 기다린 것 한 줄(「바쁨」 결과의 본문). 기다리는 동안 waitf에 「<busyHold> — <기계> <잰 값>」 한 줄을 잴 때마다
// 덮어쓰고 끝나면 지운다(ht-merger-state-record — 병합기가 진행을 잴 때 이 줄을 읽어 기록 단계 load-wait로 — staterec.go)
func specBusyWait(lf *os.File, waitf string) string {
	max := intSetting("HC_LANE_SPEC_BUSY_WAIT", os.Getenv("HC_LANE_SPEC_BUSY_WAIT"), 30, 0)
	gate := os.Getenv("HERDR_VERIFY_GATE") == "1" // 병합 검증 자리 — 레인 검증으로는 물러나지 않고 다른 병합 검증만 기다린다
	t0 := time.Now()
	defer os.Remove(waitf)
	for {
		i, ok := idleProbe()
		waited := int(time.Since(t0).Seconds())
		if err := os.WriteFile(waitf, []byte(busyHold(i, ok, gate)+holdSep+machine()+" "+i.String()+"\n"), 0o666); err != nil {
			fmt.Fprintf(lf, "hc-lane merger: 검증 자리 대기 표시를 쓰지 못했다: %v\n", err)
		}
		if ok && (i.free() || gate && i.gateFree()) {
			what := ""
			if gate {
				what = ", 병합 검증 자리"
			}
			fmt.Fprintf(lf, "hc-lane merger: 검증 자리 기다림 %d초(%s%s)\n", waited, i, what)
			return ""
		}
		left := time.Duration(max)*time.Second - time.Since(t0)
		if left <= 0 {
			what := i.String()
			if !ok {
				what = "잴 수 없음"
			}
			s := fmt.Sprintf("waited %s %s %ds (busy_wait %ds)", machine(), what, waited, max)
			fmt.Fprintf(lf, "hc-lane merger: 검증 자리를 %d초 안에 못 얻었다(%s) — 바쁨\n", max, what)
			return s
		}
		time.Sleep(min(5*time.Second, left))
	}
}
