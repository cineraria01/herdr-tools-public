package main

// 병합기 상태 한 장 쓰기(ht-merger-state-record, 2026-11-26 사용자 「구조를 다시 짜기」 — docs/hc-lane/merger-state.md). hc-fill은 이
// 기록만 읽는다(hc-merger --state). 바퀴 끝에 한 번(stEnd), 단계가 바뀔 때(stPhase), 착지 중에는 beatEvery마다(stBeat — 바퀴 일꾼이
// 착지를 기다리며 막혀 있어도). 쓰기 실패는 경고만 — 차례·검증·착지 동작은 바꾸지 않는다(적는 것만 더한다).
//
// 「진행」(progress_at을 지금으로): 단계·맨 앞이 바뀜, 바퀴가 일을 함(종료 76), 기다리는 일꾼이 진행 중(probeAt — spec_fresh분 안 갱신,
// 나눔이면 몫 하나라도), 병합기 기계 착지 자식이 살아 있음, 착지 안쪽 단계 줄이 바뀜. 같은 단계로 바퀴만 돈 것·기록만 다시 쓴 것은 아니다.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"herdr-tools/internal/mergerstate"
)

const landPhaseLocal = "land-phase" // 병합기 기계 착지의 안쪽 단계 파일(<기록 폴더>/…) — HERDR_LAND_PHASE

// recM: M에 묻는 것 — 이 바퀴가 기다리는 맨 앞 추측(specDecide가 채움 — 기다리는 대상), 기록 상태
type recM struct {
	wrow specRow
	wpre []specRow // 범인 가르기로 기다리는 앞 무리 추측들(prefixWait)
	rs   recState
}

// recState: 기록 상태
type recState struct {
	mu     sync.Mutex
	prev   mergerstate.Rec // 마지막으로 쓴 것(앞 바퀴·앞 병합기 — stLoad)
	cur    mergerstate.Rec
	set    bool           // 이 바퀴에 단계를 정함
	queue  []string       // 이 바퀴의 줄 차례(pickBatch — 우선 반영), nil이면 앞 기록 것
	fails  map[string]int // 이 바퀴 줄에 선 제출마다 그 제출이 든 묶음 실패 수(jFails)
	beat   int            // 도는 stBeat의 번호 — 멈추면 늘려 멈춘 뒤의 쓰기를 버린다
	warned bool
	loaded bool           // 앞 기록을 읽음(stLoad)
	beats  sync.WaitGroup // 도는 stBeat 고루틴 — 병합기는 기다리지 않고 시험만 끝나기 전에 기다린다(임시 폴더·가짜 hc를 다음 시험까지 끌지 않게)
	// 간격은 이 M의 칸이다(ht-staterec-test-race — 패키지 변수면 시험이 되돌리는 순간 멈춘 뒤 한 번 더 도는 맥박과 겹쳤다). 0이면 기본
	// seen: 이번 바퀴에 풀이 감시(rwatch)가 본 풀이 터미널 — 풀이 상태 폴더 → 본 것(seen* 또는 에이전트 status). 바퀴 고루틴만 쓴다
	seen       map[string]string
	beatEvery  time.Duration // 착지 중 기록 다시 쓰기 간격(기본 30초)
	probeEvery int64         // 기다리는 일꾼의 진행을 재는 간격(초, 기본 60 — 바퀴(약 10초)마다 원격을 재지 않게). 음수면 매번 잰다
}

func (r *recState) beatIv() time.Duration {
	if r.beatEvery > 0 {
		return r.beatEvery
	}
	return 30 * time.Second
}

func (r *recState) probeIv() int64 {
	if r.probeEvery == 0 {
		return 60
	}
	return r.probeEvery
}

// stLoad: 앞 기록(앞 바퀴·다시 띄우기 전 병합기)을 처음 한 번 읽어 둔다 — 같은 단계·같은 맨 앞이면 이어 쓴다(잠금을 쥔 채로 부른다)
func (m *M) stLoad() {
	if m.rs.loaded {
		return
	}
	m.rs.loaded = true
	if r, err := mergerstate.Read(m.mj); err == nil {
		m.rs.prev = r
	}
}

// stQueue: 이 바퀴의 줄 차례(queue()가 돌려준 차례 — 레인 이름)
func (m *M) stQueue(q [][2]string) {
	m.rs.mu.Lock()
	defer m.rs.mu.Unlock()
	m.rs.queue = []string{}
	for _, e := range q {
		n := strings.TrimPrefix(e[0], "refs/merge-queue/")
		if len(n) > 11 && n[10] == '-' {
			n = n[11:]
		}
		m.rs.queue = append(m.rs.queue, n)
	}
	m.rs.fails = jFails(q)
}

// jFails: 줄에 선 제출(큐 이름)마다 병합기 일지의 「묶음 실패」 줄 수 — 레인 → 수(1 이상만, 없으면 nil). 바퀴 일지는 구성원마다 한 줄이라
// 그 제출이 든 묶음이 실패한 바퀴 수다(같은 레인의 다시 낸 제출은 새 큐 이름이라 따로 센다). 못 읽으면 nil(알림을 안 낼 뿐)
// ponytail: 바퀴마다 일지 전체를 훑는다(jonce와 같음) — 일지가 커서 무거우면 끝에서 거꾸로 줄에 선 가장 오래된 제출 시각까지만
func jFails(q [][2]string) map[string]int {
	lane := map[string]string{}
	for _, e := range q {
		if n := strings.TrimPrefix(e[0], "refs/merge-queue/"); len(n) > 11 && n[10] == '-' {
			lane[n] = n[11:]
		}
	}
	f, err := os.Open(gEvdir + "/merger-journal.tsv")
	if err != nil || len(lane) == 0 {
		return nil
	}
	defer f.Close()
	var o map[string]int
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if c := strings.Split(sc.Text(), "\t"); len(c) >= 10 && c[9] == jBatchFail && lane[c[1]] != "" {
			if o == nil {
				o = map[string]int{}
			}
			o[lane[c[1]]]++
		}
	}
	if sc.Err() != nil {
		return nil
	}
	return o
}

// stLandOn: 착지 실행 결정(「<기계>(<까닭>)」) — 이력으로 다음 기록들에 이어 싣는다
func (m *M) stLandOn(s string) {
	m.rs.mu.Lock()
	m.stLoad()
	m.rs.prev.LandOn, m.rs.prev.LandOnAt = s, time.Now().Unix()
	m.rs.mu.Unlock()
}

// stPhase: 단계를 정하고 쓴다. 같은 단계·같은 맨 앞이면 단계 시작·마지막 진행·안쪽 단계·기다리는 대상의 주소와 띄운 때를 앞 기록에서
// 잇는다(다시 띄운 병합기도). adv = 이번에 나아감, probed = 이번에 일꾼을 잰 안쪽 단계 줄(nil이면 이번에 안 잼 — 앞 것을 잇는다)
func (m *M) stPhase(phase, why string, waits []mergerstate.Wait, adv bool, probed *string) {
	m.stPhaseAt(phase, why, waits, adv, probed, 0)
}

// stPhaseAt: stPhase에 단계 시작을 정해 준다(since > 0 — 단계 resolve: 그 풀이 걸음을 띄운 때. 0이면 stPhase처럼 지금·앞 기록에서 잇기)
func (m *M) stPhaseAt(phase, why string, waits []mergerstate.Wait, adv bool, probed *string, since int64) {
	m.rs.mu.Lock()
	defer m.rs.mu.Unlock()
	m.stLoad()
	now := time.Now().Unix()
	p := m.rs.prev
	r := mergerstate.Rec{Phase: phase, Why: why, Queue: m.rs.queue, Waits: waits, LandOn: p.LandOn, LandOnAt: p.LandOnAt, Since: now, Progress: now, Probe: p.Probe, Fails: m.rs.fails}
	if r.Queue == nil {
		r.Queue, r.Fails = p.Queue, p.Fails
	}
	for _, e := range m.b {
		r.Members = append(r.Members, e.l)
	}
	if len(m.b) > 0 {
		r.Front = m.b[0].s
	}
	if p.Phase == phase && p.Front == r.Front {
		r.Since, r.Inner = p.Since, p.Inner
		if !adv && p.Progress > 0 {
			r.Progress = p.Progress
		}
		for i := range r.Waits {
			for _, w := range p.Waits {
				if w.Machine == r.Waits[i].Machine && w.Role == r.Waits[i].Role && w.Name == r.Waits[i].Name { // Name은 resolve만(그 밖은 빈 값끼리)
					r.Waits[i].Addr = cmpOr(r.Waits[i].Addr, w.Addr)
					if r.Waits[i].At == 0 {
						r.Waits[i].At = w.At
					}
					if probed == nil { // 이번에 안 잼 — 앞에 잰 검증 자리 대기를 잇는다(잰 바퀴는 그 값 — 빈 값이면 대기 끝)
						r.Waits[i].Hold = w.Hold
					}
				}
			}
		}
	}
	if since > 0 {
		r.Since = since
	}
	if probed != nil {
		r.Probe = now
		if stInner(&r, *probed) && r.Progress != now {
			r.Progress = now // 안쪽 단계 줄이 바뀜 = 진행
		}
	}
	m.rs.cur, m.rs.set = r, true
	m.stWrite()
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// stAgents: 지금 푸는 중인 풀이가 띄운 에이전트(단계 resolve는 풀이 merge-<레인>, audit는 풀이 감사 audit-merge-<레인> — resolve.go가
// 띄울 때 준 이름과 받은 주소). hc-fill 자리 셈이 주소+이름으로 센다(docs/hc-fill/slots.md). 상태가 깨졌거나 주소가 없으면 뺀다
func (m *M) stAgents() []mergerstate.Wait {
	des, err := os.ReadDir(m.mj + "/resolve")
	if err != nil {
		return nil
	}
	var ws []mergerstate.Wait
	for _, d := range des {
		r, ok := loadR(m.mj + "/resolve/" + d.Name())
		if !ok || r.addr == "" || r.addr[0] == '-' {
			continue
		}
		ws = append(ws, mergerstate.Wait{Machine: m.mme, Addr: r.addr, Name: r.term(), Role: "풀이 " + r.phase, At: r.t0})
	}
	return ws
}

// stWrite: 지금 기록을 쓴다(잠금을 쥔 채로 부른다)
func (m *M) stWrite() {
	r := m.rs.cur
	r.At, r.Machine, r.Term, r.Base = time.Now().Unix(), m.mme, os.Getenv("HC_TERMINAL_ID"), m.base
	r.Agents = m.stAgents()
	r.Holds = m.stHolds() // 풀이 중 착지 미룸(resolvehold.go)
	if err := mergerstate.Write(m.mj, r); err != nil {
		if !m.rs.warned {
			fmt.Fprintf(os.Stderr, "hc-lane merger: 상태 기록을 쓰지 못했다(hc-fill이 모름으로 본다 — 병합 동작은 그대로): %v\n", err)
			m.rs.warned = true
		}
		return
	}
	m.rs.prev = r
}

// stEnd: 바퀴 끝(roundMain) — 이 바퀴가 기다림 단계를 정했으면 그대로 두고, 아니면(착지가 끝났거나 일찍 끝난 바퀴) 줄·결과로
func (m *M) stEnd(rc int) {
	m.rs.mu.Lock()
	set, ph, q := m.rs.set, m.rs.cur.Phase, m.rs.queue
	m.rs.mu.Unlock()
	landed := (ph == mergerstate.Land || ph == mergerstate.LandOn) && m.fly == nil // 착지 중(landfly.go)이면 land-on 그대로
	if set && !landed {
		return
	}
	adv := rc == 76 || landed // 착지가 끝남 = 나아감
	if m.stResolve(adv) {
		return
	}
	switch {
	case q != nil && len(q) == 0:
		m.stPhase(mergerstate.Idle, "줄 빔", nil, adv, nil)
	case m.deferred != "":
		m.stPhase(mergerstate.Round, "쉼 — "+m.deferred, nil, adv, nil)
	case rc == 76:
		m.stPhase(mergerstate.Round, "일을 함 — 바로 다음 바퀴", nil, adv, nil)
	case m.mer:
		m.stPhase(mergerstate.Round, "쉼 — 원격을 못 읽었거나 꺼짐·남은 일(다음 바퀴에)", nil, adv, nil)
	default:
		m.stPhase(mergerstate.Round, "바퀴 — 할 일 없음", nil, adv, nil)
	}
}

// 풀이 감시가 본 것(rsee) — 에이전트 status(working·blocked·idle·done…) 밖의 값
const (
	seenUnknown = "?"    // 살폈으나 모름(주소 없음·hc get 실패)
	seenGone    = "gone" // 터미널 없음·끝남
	seenLive    = "live" // 살아 있고 에이전트 status가 아직 없음(막 띄움)
)

// rsee: 이번 바퀴에 풀이 감시가 그 풀이 터미널을 본 것을 적는다
func (m *M) rsee(dir, st string) {
	if m.rs.seen == nil {
		m.rs.seen = map[string]string{}
	}
	m.rs.seen[dir] = st
}

// seenWord: 진행이 아닌 본 것을 사람 글로
func seenWord(st string) string {
	switch st {
	case seenGone:
		return "터미널 없음"
	case seenUnknown:
		return "상태 모름(hc get 못 함)"
	case "blocked":
		return "blocked(멈춤 감시 끔 — resolve_stuck 0)"
	}
	return st
}

// stResolve: 이 바퀴가 다른 단계를 정하지 않았는데 병합 쪽 풀이가 돌면 단계 resolve — 참(ht-merge-stall-words, 2026-12-03: 풀이 중인
// 제출은 바퀴 줄에서 빠져(resolveTick) 「줄 빔」·진행 없음으로 적혀 hc-fill이 「병합 줄이 안 움직임」을 알렸다). 까닭은 걸음마다 지금 하는
// 일 「충돌 풀이 중(<레인>)」·「풀이 감사 중(<레인>)」, 단계 시작은 가장 오래된 걸음을 띄운 때, 기다리는 대상은 그 에이전트.
// 진행은 이 바퀴가 그 풀이를 실제로 살핀 결과(rwatch → seen)로만 — 걸음이 상한(resolve_max — 넘으면 rstep이 반송한다) 안이고
// 에이전트가 working, 막 띄움(status 없음·이 바퀴에 처음 띄워 아직 안 봄), 또는 멈춤 문턱 전의 blocked(손잡이 resolve_stuck이 0이면
// blocked는 진행이 아니다 — 멈춤 사건도 없다). idle·done·터미널 없음·모름은 진행이 아니고 까닭 끝에 「— 에이전트 <본 것>」.
// 바퀴가 풀이를 살피기 전에 끝났으면(원격 못 읽음·켬 표식 없음 등 m.mer·쉼 — 감사 atpg6zs M-1) 거짓 — 기존 「쉼 — …」 갈래가 적는다.
// 멈춘 에이전트(rstuck)는 hold HoldHuman이고 진행이 아니다 — 멈춤 사건(resolvewatch)이 사람 할 일로 간다. 반송을 다시 하는 중(fail)인
// 풀이는 뺀다(rlive와 같다)
func (m *M) stResolve(adv bool) bool {
	if len(m.rs.seen) == 0 && (m.mer || m.deferred != "") {
		return false
	}
	des, err := os.ReadDir(m.mj + "/resolve")
	if err != nil {
		return false
	}
	var rs []*rstate
	for _, d := range des {
		if r, ok := loadR(m.mj + "/resolve/" + d.Name()); ok && !fileExists(m.mj+"/fail/"+r.name()) {
			rs = append(rs, r)
		}
	}
	if len(rs) == 0 {
		return false
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].t0 < rs[j].t0 })
	now := time.Now().Unix()
	whys := make([]string, 0, len(rs))
	ws := make([]mergerstate.Wait, 0, len(rs))
	for _, r := range rs {
		w := mergerstate.Wait{Machine: m.mme, Name: r.term(), Role: "풀이", At: r.t0} // Name — 같은 역할의 풀이 둘의 주소를 섞지 않게(L-3)
		if r.phase == "resubmit" {
			w.Role = "풀이 재제출"
			if now-r.t0 <= m.resolveMax() {
				adv = true
			}
			whys, ws = append(whys, "풀이 재제출 중("+r.ln+")"), append(ws, w)
			continue
		}
		what := "충돌 풀이 중"
		if r.phase == "audit" {
			w.Role, what = "풀이 감사", "풀이 감사 중"
		}
		if r.addr != "" && r.addr[0] != '-' {
			w.Addr = r.addr
		}
		st, seen := m.rs.seen[r.dir]
		work := !seen || st == "working" || st == seenLive || st == "blocked" && m.resolveStuck() > 0
		what += "(" + r.ln + ")"
		switch {
		case m.rstuck(r):
			w.Hold, what = mergerstate.HoldHuman, w.Role+" 에이전트 멈춤 — "+mergerstate.HoldHuman+"("+r.ln+")"
		case !work:
			what += " — 에이전트 " + seenWord(st)
		case now-r.t0 <= m.resolveMax():
			adv = true
		}
		whys, ws = append(whys, what), append(ws, w)
	}
	measured := "" // 이번 바퀴에 멈춤을 쟀다 — 앞 기록의 hold를 잇지 않는다(안쪽 단계는 없음)
	m.stPhaseAt(mergerstate.Resolve, strings.Join(whys, " · "), ws, adv, &measured, rs[0].t0)
	return true
}

// stSpecWait: 맨 앞 추측 검증을 기다리는 바퀴(round — specWaitNote 다음). 기다리는 일꾼(추측·몫 i/K·마무리)과, probeEvery마다 그
// 일꾼들을 재어 주소·진행·검증 자리 대기를 적는다. 일꾼이 그 기계의 도는 검증이 끝나길 기다리면 단계 load-wait(정상 대기 — 까닭에 일꾼이
// 쓴 줄, 그 일꾼 Wait.Hold에 머리 「검증 자리 대기(레인 검증 n)」 — verifierpick.go busyHold)
func (m *M) stSpecWait() {
	r := m.wrow
	labs := make([]string, len(m.b))
	for i, e := range m.b {
		labs[i] = e.l
	}
	lanes := strings.Join(labs, "+")
	why := "추측 검증 기다림 — " + lanes
	type at struct{ mach, term, key string }
	var ws []mergerstate.Wait
	var ps []at
	s, sh := m.shardRead()
	switch {
	case len(m.wpre) > 0: // 묶음 실패 뒤 범인 가르기 — 앞 무리 추측들
		why = "범인 가르기 — 앞 무리 추측 기다림 — " + lanes
		for _, p := range m.wpre {
			if len(p.id) >= 8 {
				ws = append(ws, mergerstate.Wait{Machine: p.machine, Role: "앞 무리 추측", At: p.at})
				ps = append(ps, at{p.machine, "spec-" + p.id[:8], p.id[:8]})
			}
		}
	case r.machine == "" || r.machine == "-" || len(r.id) < 8:
		why += " · 맡길 기계를 기다림"
	case sh && s.id == r.id && s.fin == "":
		why += fmt.Sprintf(" · 나눔 %d", s.k)
		for _, p := range s.parts {
			ws = append(ws, mergerstate.Wait{Machine: p[1], Role: "몫 " + p[0] + "/" + strconv.Itoa(s.k), At: s.t0})
			ps = append(ps, at{p[1], "spec-" + r.id[:8] + "-" + p[0], r.id[:8] + "-s" + p[0]})
		}
	default:
		role := "추측"
		if sh && s.id == r.id {
			role = "마무리"
		}
		ws = append(ws, mergerstate.Wait{Machine: r.machine, Role: role, At: r.at})
		ps = append(ps, at{r.machine, "spec-" + r.id[:8], r.id[:8]})
	}
	front := ""
	if len(m.b) > 0 {
		front = m.b[0].s
	}
	m.rs.mu.Lock()
	m.stLoad()
	p := m.rs.prev
	m.rs.mu.Unlock()
	cont := (p.Phase == mergerstate.SpecWait || p.Phase == mergerstate.LoadWait) && p.Front == front
	phase, adv := mergerstate.SpecWait, false
	var probed *string
	if len(ps) > 0 && m.specFreshMin() > 0 && (!cont || time.Now().Unix()-p.Probe >= m.rs.probeIv()) {
		inner := ""
		for i, x := range ps {
			pr := m.probeAt("spec", x.mach, x.term, x.key)
			ws[i].Addr = pr.addr
			adv = adv || pr.fresh
			if pr.wait != "" { // 일꾼이 검증 자리를 기다림 — 머리(busyHold)는 그 일꾼의 Hold로(hc-fill 레인 줄 덧말)
				phase, why = mergerstate.LoadWait, "추측 일꾼 "+pr.wait+" — "+lanes
				ws[i].Hold, _, _ = strings.Cut(pr.wait, holdSep)
			}
			inner = cmpOr(inner, pr.inner) // 검증 스크립트가 알린 안쪽 단계(HERDR_LAND_PHASE — 첫 몫의 것)
		}
		probed = &inner
	} else if cont && p.Phase == mergerstate.LoadWait {
		phase, why = p.Phase, p.Why // 재지 않은 바퀴 — 앞에 잰 부하 대기를 잇는다
	}
	if cont && phase != p.Phase { // 추측 기다림 ↔ 부하 대기는 같은 기다림 — 단계 시작은 잇는다
		m.rs.mu.Lock()
		m.rs.prev.Phase = phase
		m.rs.mu.Unlock()
		adv = true
	}
	m.stPhase(phase, why, ws, adv, probed)
}

// stInner: 착지 안쪽 단계 줄(첫 줄)을 기록에 — 바뀌었으면 참(진행)
func stInner(r *mergerstate.Rec, line string) bool {
	line, _, _ = strings.Cut(strings.TrimSpace(line), "\n")
	switch {
	case line == "" && r.Inner == nil:
		return false
	case line == "":
		r.Inner = nil
		return true
	case r.Inner != nil && r.Inner.Line == line:
		return false
	}
	r.Inner = &mergerstate.Inner{Line: line, At: time.Now().Unix()}
	return true
}

// stBeat: 착지를 기다리는 동안 beatEvery마다 기록을 다시 쓴다 — step(기록 사본)이 참이면 진행. 돌려준 함수로 멈춘다(멈춘 뒤의 쓰기는
// 버린다 — 기다리지 않는다)
func (m *M) stBeat(step func(r *mergerstate.Rec) bool) func() {
	m.rs.mu.Lock()
	m.rs.beat++
	id := m.rs.beat
	m.rs.mu.Unlock()
	done := make(chan struct{})
	every := m.rs.beatIv() // 띄울 때 한 번
	m.rs.beats.Add(1)
	go func() {
		defer m.rs.beats.Done()
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
			}
			m.rs.mu.Lock()
			r := m.rs.cur
			r.Waits = append([]mergerstate.Wait(nil), r.Waits...)
			m.rs.mu.Unlock()
			adv := step(&r)
			m.rs.mu.Lock()
			if m.rs.beat == id {
				if adv {
					r.Progress = time.Now().Unix()
				}
				m.rs.cur = r
				m.stWrite()
			}
			m.rs.mu.Unlock()
		}
	}()
	return func() {
		m.rs.mu.Lock()
		m.rs.beat++
		m.rs.mu.Unlock()
		close(done)
	}
}

// stLandLocal: 병합기 기계에서 착지(runCandidate) — 단계 land, 착지 자식이 살아 있는 동안 진행, 안쪽 단계 파일을 읽는다. 돌려준 함수로 멈춘다
func (m *M) stLandLocal() (phaseFile string, stop func()) {
	pf := filepath.Join(m.mj, landPhaseLocal)
	os.Remove(pf)
	m.stPhase(mergerstate.Land, "착지 — "+m.mlab+"(병합기 기계)", nil, true, nil)
	return pf, m.stBeat(func(r *mergerstate.Rec) bool {
		b, _ := os.ReadFile(pf) // 없으면 안쪽 단계 모름
		stInner(r, string(b))
		return true // 이 맥박은 착지 자식을 기다리는 동안만 돈다 — 살아 있음 = 진행
	})
}

// stLandRemote: 워커에서 착지(runRemote) — 단계 land-on, probeEvery마다 그 워커의 착지 터미널·로그 갱신(probeAt land)과 안쪽 단계
// 파일(<클론>.land-wt/<차례 12>.phase)을 읽는다
func (m *M) stLandRemote(mach, cm string) func() {
	m.stPhase(mergerstate.LandOn, "워커 착지 실행 — "+m.mlab+"("+mach+")",
		[]mergerstate.Wait{{Machine: mach, Role: "착지 실행", At: time.Now().Unix()}}, true, nil)
	every := m.rs.probeIv() // 띄울 때 한 번
	return m.stBeat(func(r *mergerstate.Rec) bool {
		now := time.Now().Unix()
		if now-r.Probe < every {
			return false
		}
		r.Probe = now
		pr := m.probeAt("land", mach, "land-"+cm[:8], cm[:12]) // 안쪽 단계 줄도 같은 한 번에(<클론>.land-wt/<차례 12>.phase)
		if pr.addr != "" && len(r.Waits) > 0 {
			r.Waits[0].Addr = pr.addr
		}
		return stInner(r, pr.inner) || pr.fresh
	})
}

// stateMain: hc-merger --state <클론> — 그 클론 병합기의 기록 한 장을 그대로 찍는다(종료 0). 기록 없음(옛 판 병합기) 3, 못 읽음 1.
// hc-fill이 이 기계·다른 기계 모두 이 한 명령으로 읽는다(hc exec --on)
func stateMain(a []string) int {
	if len(a) != 1 {
		fmt.Fprintln(os.Stderr, "hc-lane merger --state <클론>")
		return 1
	}
	gp, err := exec.Command("git", "-C", a[0], "rev-parse", "--git-path", "hc-merger").Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger --state: 클론 %s 의 기록 폴더를 모른다: %v\n", a[0], err)
		return 1
	}
	d := strings.TrimSpace(string(gp))
	if !filepath.IsAbs(d) {
		d = filepath.Join(a[0], d)
	}
	b, err := os.ReadFile(filepath.Join(d, mergerstate.File))
	switch {
	case os.IsNotExist(err):
		return 3
	case err != nil:
		fmt.Fprintf(os.Stderr, "hc-lane merger --state: %v\n", err)
		return 1
	}
	r, err := mergerstate.Parse(b)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger --state: %v\n", err)
		return 1
	}
	// 일지 요약(이력)은 내보낼 때 이 기계 일지에서 그 병합기 줄로 붙인다(ht-merger-record-one — 읽는 쪽이 어느 기계든 이 한 길). 병합기는
	// 기록 폴더의 실제 경로를 일지 13칸에 적는다
	if p, err := physical(d); err == nil {
		d = p
	}
	n, alone := histArgs()
	r.Hist = histFor(d, a[0], n, alone)
	if b, err = json.Marshal(r); err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger --state: %v\n", err)
		return 1
	}
	os.Stdout.Write(append(b, '\n'))
	return 0
}
