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
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/verified"
	"herdr-tools/internal/workermac"
)

// idleInfo: 한 기계의 한가함 재기
type idleInfo struct {
	load       float64
	cpus       int
	verifies   int  // 도는 저장소 검증 나무 수(verifyCount) — 병합 검증 포함
	gates      int  // 그 가운데 병합 검증(추측 일꾼·착지 실행 — ht-merger-gate-slot)
	gatesKnown bool // gates 칸이 있었다(옛 판 워커의 3칸 꼴은 모름 — 병합 검증 자리로 고르지 않는다)
}

func (i idleInfo) String() string {
	s := fmt.Sprintf("load=%.2f cpus=%d verifies=%d", i.load, i.cpus, i.verifies)
	if i.gatesKnown {
		s += fmt.Sprintf(" gates=%d", i.gates)
	}
	return s
}

// free: 도는 검증 0 — 고르기의 기준 하나(부하는 차례에만 — pickState)
func (i idleInfo) free() bool { return i.verifies == 0 }

// pickState: 잰 값 하나 → 고르기 상태(결정표 — docs/hc-lane/merger.md 「검증 기계 고르기」). ok=false(못 잼)면 모름.
// pct = 손잡이 idle_load(코어당 부하 상한 %), gate = 그 기계가 병합 검증 자리를 받음(merger_gate@<기계> 1)
func pickState(i idleInfo, ok bool, pct int, gate bool) int {
	switch {
	case !ok:
		return idUnknown
	case i.free() && workermac.Below(i.load, i.cpus, pct):
		return idIdle
	case i.free():
		return idHot
	case gate && i.gateFree():
		return idGate
	}
	return idBusy
}

// gateFree: 병합 검증 자리가 빔 — 도는 병합 검증 0(gates 칸을 모르면 false)
func (i idleInfo) gateFree() bool { return i.gatesKnown && i.gates == 0 }

// parseIdle: --spec-idle의 출력 한 줄(「load= cpus= verifies=」, 새 판은 「 gates=」를 더). 꼴이 다르면 ok=false(모름).
// 옛 판 병합기는 4칸 꼴을 모름으로 읽는다 — 섞여 돌 때 고르지 않을 뿐 틀리게 고르지 않는다
func parseIdle(s string) (idleInfo, bool) {
	var i idleInfo
	f := strings.Fields(s)
	if len(f) != 3 && len(f) != 4 {
		return i, false
	}
	seen := map[string]bool{}
	for _, kv := range f {
		k, v, _ := strings.Cut(kv, "=")
		var err error
		switch k {
		case "load":
			i.load, err = strconv.ParseFloat(v, 64)
		case "cpus":
			i.cpus, err = strconv.Atoi(v)
		case "verifies":
			i.verifies, err = strconv.Atoi(v)
		case "gates":
			i.gates, err = strconv.Atoi(v)
			i.gatesKnown = true
		default:
			return i, false
		}
		if err != nil || seen[k] {
			return i, false
		}
		seen[k] = true
	}
	return i, seen["load"] && seen["cpus"] && seen["verifies"] && i.cpus > 0 && i.load >= 0 && i.verifies >= 0 &&
		i.gates >= 0 && i.gates <= i.verifies
}

// idleProbe: 이 기계를 잰다(시험이 바꾼다)
var idleProbe = localIdle

// localIdle: 1분 부하·코어 수·도는 저장소 검증 수(ps — verifyCount). 못 재면 ok=false
func localIdle() (idleInfo, bool) {
	l, ok := workermac.Load1()
	if !ok {
		return idleInfo{}, false
	}
	o, err := exec.Command("ps", "-A", "-o", "pid=,ppid=,args=").Output()
	if err != nil {
		return idleInfo{}, false
	}
	n, g := verifyCount(string(o), os.Getpid())
	return idleInfo{load: l, cpus: runtime.NumCPU(), verifies: n, gates: g, gatesKnown: true}, true
}

// gateMark: 병합 검증 나무의 뿌리 — 병합기가 띄운 추측 일꾼(--spec-verify)·착지 실행(--land-run)
func gateMark(args string) bool {
	f := strings.Fields(args)
	return slices.Contains(f, "--spec-verify") || slices.Contains(f, "--land-run")
}

// verifyMark: 검증 나무의 뿌리 표식 — 명령 줄에 검증 스크립트가 든 것, 또는 검증하는 동안 살아 있는 부모(추측 일꾼 --spec-verify,
// 착지 일꾼 --land-run, hc-lane land). 스크립트가 exec로 다른 실행 파일(저장소의 Go 검증 바이너리 등)로 바뀌면 스크립트 경로가 명령 줄에서 사라져
// 부모로만 잡힌다(감사 atp3g05 중간 1). ponytail: hc-lane land는 rebase·push 동안도 센다 — 짧아서 그대로, 검증 등록부가 생기면 그것으로
func verifyMark(args string) bool {
	f := strings.Fields(args)
	if strings.Contains(args, verified.Script) || gateMark(args) {
		return true
	}
	return len(f) > 1 && filepath.Base(f[0]) == "hc-lane" && f[1] == "land"
}

// verifyCount: 「pid ppid args」 표에서 도는 검증 나무 수 — 표식 프로세스 가운데 조상에 표식이 없는 것만(껍데기와 그 자식은 하나).
// 재는 프로세스 self와 그 조상은 빼고 본다(바쁨 기다림 중인 추측 일꾼이 자신을 세지 않게). gates = 그 가운데 뿌리가 병합 검증(gateMark)인 것
func verifyCount(ps string, self int) (n, gates int) {
	type pr struct {
		pp         int
		mark, gate bool
	}
	t := map[int]pr{}
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		pp, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil {
			continue
		}
		args := strings.Join(f[2:], " ")
		t[pid] = pr{pp, verifyMark(args), gateMark(args)}
	}
	mine := map[int]bool{}
	for p, n := self, 0; p > 1 && n < 256 && !mine[p]; p, n = t[p].pp, n+1 {
		mine[p] = true
	}
	for pid, x := range t {
		if !x.mark || mine[pid] {
			continue
		}
		root := true
		for p, k := x.pp, 0; p > 1 && k < 256; p, k = t[p].pp, k+1 {
			if t[p].mark && !mine[p] {
				root = false
				break
			}
		}
		if root {
			n++
			if x.gate {
				gates++
			}
		}
	}
	return n, gates
}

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
			if ok {
				txt = i.String()
			}
			mu.Lock()
			defer mu.Unlock()
			c.idle[mach], why[mach] = pickState(i, ok, pct, gateOn(mach)), txt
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
		fmt.Printf("hc-lane merger: 검증 기계 고르기 — %s (차례: 검증 0 → 검증 0·부하 높음(idle_load %d%%) → 병합 검증 자리, 같은 칸은 목록 차례)\n",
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
		fmt.Printf("hc-lane merger: 맨 앞 %s 가 %s 에서 바쁨 — 맡길 한가한 기계 없음\n", lanes, from)
		return false
	}
	fmt.Printf("hc-lane merger: 맨 앞 %s 가 %s 에서 바쁨 — %s 로 다시 고름\n", lanes, from, r.machine)
	m.wre = from + "→" + r.machine
	return true
}

// specBusyWait: 일꾼 — 검증 전에 이 기계에 도는 검증이 0이 되길(병합 검증 자리를 받은 일꾼은 도는 병합 검증이 0이 되길)
// HC_LANE_SPEC_BUSY_WAIT초(병합기 손잡이 busy_wait가 넘긴 값, 기본 30)까지 본다 — 부하로는 물러나지 않는다(고르기 기준 하나 — specPick.
// 11-30 18:02 방금 끈 추측의 남은 1분 부하로 검증 0인 기계가 30초 만에 바쁨). 되면 ""(로그에 기다린 초 한 줄), 끝내 안 되거나 못 재면
// 기다린 것 한 줄(「바쁨」 결과의 본문). 기다리는 동안 waitf에 「부하 대기 — <기계> <잰 값> · 도는 검증 0을 기다림」 한 줄을 잴 때마다
// 덮어쓰고 끝나면 지운다(ht-merger-state-record — 병합기가 진행을 잴 때 이 줄을 읽어 기록 단계 load-wait로 — staterec.go)
func specBusyWait(lf *os.File, waitf string) string {
	max := intSetting("HC_LANE_SPEC_BUSY_WAIT", os.Getenv("HC_LANE_SPEC_BUSY_WAIT"), 30, 0)
	gate := os.Getenv("HERDR_VERIFY_GATE") == "1" // 병합 검증 자리 — 레인 검증으로는 물러나지 않고 다른 병합 검증만 기다린다
	t0 := time.Now()
	defer os.Remove(waitf)
	for {
		i, ok := idleProbe()
		waited := int(time.Since(t0).Seconds())
		if err := os.WriteFile(waitf, []byte(fmt.Sprintf("부하 대기 — %s %s · 도는 검증 0을 기다림\n", machine(), i)), 0o666); err != nil {
			fmt.Fprintf(lf, "hc-lane merger: 부하 대기 표시를 쓰지 못했다: %v\n", err)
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
