package main

// 착지를 기다리는 동안에도 바퀴가 돈다(ht-merger-round-live, 2026-11-30 사용자 「둘 다 다시 짜기 (추천)」 — 조사 안 B). 옛 길은 워커에 맡긴
// 착지(landExec → runRemote → landAwait)를 바퀴 안에서 끝날 때까지 기다려, 그동안 풀이 잇기·줄 미리 훑기·뒤 제출 추측·미리 줄이 모두
// 섰다(11-30 18:02~19:00 한 착지 58분 동안 뒤 제출 여섯이 추측을 못 받고 끝난 풀이 둘이 40분 넘게 섬).
//
//   - 착지 중(flight): 워커에 착지를 띄운 바퀴는 결과를 한 번 읽고(곧 끝났으면 지금처럼 판정) 아니면 <일지 폴더>/landrun에 적고 끝난다.
//     일지(cur)·후보 가지·원격 착지 차례(refs/hc-merger/land/<기본>)는 그대로 둔다. 바퀴는 매번 새 일꾼이라 병합기를 다시 띄워도 같은 길
//     (landrun + cur가 있으면 착지 중 — 이어받아 그 실행 하나의 결과만 판정, 두 번 띄우지 않는다).
//   - 착지 중 바퀴(round): 일지 정리(recover)·착지 중 표식 치우기를 건너뛰고, 결과를 한 번 읽는다(flyTick — landon.go landStep, 바퀴 안
//     기다림과 같은 판정). 끝났으면 지금 길 그대로 판정(judge)·끊김(landLost)까지 하고 바퀴 끝. 도는 중이면 풀이 잇기·줄 미리 훑기 뒤
//     landBehind: 맨 앞 자리에 그 착지의 후보(일지의 묶음을 기준 위에 얹은 후보 가지 끝 — 기준이 그대로면 착지 뒤 기본 브랜치 트리)를
//     통과처럼 두고(flyRow) 뒤 무리 추측·미리 줄을 지금 규칙대로 짓는다. 착지가 후보를 그대로 넣는 저장소는 착지가 끝난 바퀴의 기준
//     트리가 그 트리라 뒤 무리의 추측 아이디가 같아 그대로 쓰인다(통과면 묶음·미리 검증한 판 그대로 착지). 착지가 실패·끊기거나 기준이 움직였으면
//     아이디가 달라 길 밖 — 낡음으로 치운다. 착지가 쓰는 기계는 그 바퀴들에 뒤 무리에 주지 않는다(specBusy).
//     착지 스크립트 저장소는 뒤 추측을 짓지 않는다 — 스크립트가 후보 위에 커밋을 더 얹어(문서 자동 커밋 등) 착지 뒤 기준 트리가 후보
//     트리와 달라, 그 추측은 쓰이지 못하고 검증 자리만 쥔다(감사 atpbq7h 중간 1). 풀이 잇기·줄 미리 훑기는 한다.
//   - 손잡이 merger_land_async(HC_LANE_MERGER_LAND_ASYNC, 기본 1): 0이면 옛 동기 길(바퀴 안 landAwait). 새로 띄우는 착지만 가른다 —
//     이미 착지 중이면 손잡이와 상관없이 끝까지 이 길로 읽는다. 옛 길은 2026-12-15에 지운다(손잡이도 함께).
//   - 병합기 기계에서 도는 착지(runLocal)는 그대로 바퀴 안에서 기다린다(그 일꾼의 자식이라 — 이 길의 밖).

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/mergerstate"
)

const flyName = "landrun" // <일지 폴더>/landrun — 착지 중 기록

// flight: 워커에 맡긴 착지 하나(landrun 「<차례> <기계> <띄운 초> <못 읽기 시작한 초|0>」 + 클론 · 병합기 착지 로그 · 검증 길 까닭)
type flight struct {
	cm, mach, path string
	t0, miss       int64
	lgf, why       string
	cand, ctree    string // 후보 가지 끝·그 트리(landBehind가 채움 — flyRow)
}

// landAsync: 손잡이 land_async — 워커 착지를 바퀴 밖에서 기다림(기본 1, 0이면 옛 동기 길)
func (m *M) landAsync() bool { return m.knob("land_async", "HC_LANE_MERGER_LAND_ASYNC") }

// landGo: 바퀴의 착지 — 착지 중 표식·차례를 정리하고 착지를 부른 뒤 판정. 워커 착지가 도는 중이면(rcFly) 판정은 다음 바퀴들이
func (m *M) landGo() {
	more := ""
	if len(m.b) > 1 {
		more = fmt.Sprintf(", 묶음 %d", len(m.b))
	}
	m.mlab = lanesOf(m.b)
	m.landMark()
	fmt.Printf("hc-lane merger: 착지 시작 — %s (기준 %s%s)\n", m.mlab, first8(m.B), more)
	m.mbn, m.ls0 = fmt.Sprint(len(m.b)), time.Now().Unix()
	// 상주 부모가 끝났으면 새 착지를 시작하지 않는다. 이미 시작한 착지의 결과는 다음 병합기가 일지로 수거한다
	if !m.parentAlive() || !m.landPrep() {
		return
	}
	lrc := m.landExec() // 병합기 기계 또는 고른 워커(landon.go)
	if lrc == rcLost || lrc == rcFly || !m.parentAlive() {
		return
	}
	if lrc == rcNotRun { // 명령은 안 돌았다 — 후보만 치우고 큐는 그대로 쉰다(이어지면 deferNote가 막힘 사건)
		if m.fin() {
			// 까닭은 바퀴마다 같은 글(로그 경로처럼 바뀌는 값을 넣지 않는다 — deferNote가 같은 까닭으로 센다)
			m.defer_("준비 훅·착지를 띄우지 못했다(모름 — 명령은 안 돎: 고아 기록·시작 시각을 확정 못 함 또는 실행 파일 없음, 자세한 것은 착지 로그)")
		}
		return
	}
	m.landDone(lrc)
}

// landDone: 착지가 끝났다(종료 lrc) — 판정(judge.go)
func (m *M) landDone(lrc int) {
	m.lr = fmt.Sprint(lrc)
	m.ls1 = time.Now().Unix()
	tail5(m.lgf)
	m.judge()
}

func lanesOf(b []entry) string {
	labs := make([]string, len(b))
	for i, e := range b {
		labs[i] = e.l
	}
	return strings.Join(labs, "+")
}

// flySave: 착지 중 기록을 쓴다(m.fly도). 못 쓰면 다음 바퀴는 일지로 판정한다(recover — 착지 차례가 두 번 넣기를 막고, landPrep이 그
// 실행을 기다린다)
func (m *M) flySave(f *flight) {
	m.fly = f
	s := fmt.Sprintf("%s %s %d %d\n%s\n%s\n%s\n", f.cm, f.mach, f.t0, f.miss, f.path, f.lgf, f.why)
	if err := writeVia(m.mj+"/"+flyName, s); err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 착지 중 기록을 적지 못했다(다음 바퀴는 일지로 판정): %v\n", err)
	}
}

// flyLoad: 바퀴 처음 — 착지 중 기록과 그 일지(cur)가 맞으면 m.fly·m.b·m.br·m.B를 채운다. 기록이 깨졌거나 일지·후보 가지와 안 맞으면
// 버린다(그 일지는 recover가 정리). 일지의 제출 기록을 못 읽으면 m.fly는 nil인 채 기록을 둔다(recover도 같은 까닭으로 쉰다)
func (m *M) flyLoad() {
	m.fly = nil
	b, err := os.ReadFile(m.mj + "/" + flyName)
	if err != nil {
		return
	}
	f, ok := parseFlight(string(b))
	if ok {
		_, jB, has, jok := m.jload()
		if has && !jok {
			return
		}
		par, rc1 := out("rev-parse", "-q", "--verify", f.cm+"^")
		cand, rc2 := out("rev-parse", "-q", "--verify", "refs/heads/"+m.br)
		if has && rc1 == 0 && rc2 == 0 && par == cand && jB != "" {
			m.B, m.fly = jB, f
			return
		}
	}
	fmt.Fprintf(os.Stderr, "hc-lane merger: 착지 중 기록(%s)이 깨졌거나 일지와 안 맞는다 — 버리고 일지로 정리한다\n", flyName)
	removeQuiet(m.mj + "/" + flyName)
}

func parseFlight(s string) (*flight, bool) {
	ls := strings.Split(s, "\n")
	if len(ls) < 4 {
		return nil, false
	}
	h := strings.Fields(ls[0])
	if len(h) != 4 || len(h[0]) < 12 || !addrOK(h[1]) || ls[1] == "" {
		return nil, false
	}
	t0, e1 := strconv.ParseInt(h[2], 10, 64)
	miss, e2 := strconv.ParseInt(h[3], 10, 64)
	if e1 != nil || e2 != nil {
		return nil, false
	}
	return &flight{cm: h[0], mach: h[1], t0: t0, miss: miss, path: ls[1], lgf: ls[2], why: ls[3]}, true
}

// flyTick: 착지 중 — 결과를 한 번 읽는다(landStep). 끝났거나 끊겼으면(못 읽음이 landMiss×landPoll 이어짐·landWait 넘김 포함) 기록을 지우고
// 바퀴 안 기다림과 같은 길(landFinish → landLost 또는 landDone)로 판정한 뒤 true. 도는 중이면 기록을 고쳐 두고 false
func (m *M) flyTick() bool {
	f := m.fly
	m.lgf, m.ls0, m.vw, m.lclaim = f.lgf, f.t0, vwhy{why: f.why}, f.cm
	m.mlab, m.mbn = lanesOf(m.b), fmt.Sprint(len(m.b))
	rc, lost, st := landStep(f.mach, f.cm, f.path+".land-wt/"+f.cm[:12]+".rc")
	now := time.Now().Unix()
	switch {
	case st == stepRun:
		f.miss = 0
	case st == stepMiss && f.miss == 0:
		f.miss = now
	case st == stepMiss && time.Duration(now-f.miss)*time.Second >= time.Duration(landMiss)*landPoll:
		st = stepDone // 못 읽음이 이어짐 — 끊김(lost는 그 까닭)
	}
	if st != stepDone && now-f.t0 > landWait() {
		st, lost = stepDone, "시간 넘김"
	}
	if st != stepDone {
		m.flySave(f)
		return false
	}
	m.fly = nil
	removeQuiet(m.mj + "/" + flyName) // 판정이 일지를 두고 쉬면 다음 바퀴는 일지로(recover — 넣었으면 완료, 아니면 처음부터)
	fmt.Printf("hc-lane merger: 착지 끝 — %s (%s, 차례 %s)\n", m.mlab, f.mach, first8(f.cm))
	m.mq = m.b[0].q // 일을 했다 — 바로 다음 바퀴(판정·끊김 길이 원격을 못 보면 비운다 — 바퀴 안 착지와 같음)
	if rc, lost = m.landFinish(f.mach, f.cm, f.path, rc, lost); lost != "" {
		m.landLost(f.mach, lost)
		return true
	}
	m.landDone(rc)
	return true
}

// landBehind: 착지 중 바퀴 — 맨 앞(일지의 묶음)은 건드리지 않고, 그 후보를 부모로 뒤 무리 추측·미리 줄을 지금 규칙대로(spec — flyRow)
func (m *M) landBehind() {
	f := m.fly
	m.mlab = lanesOf(m.b)
	if q, ok := m.queue(); ok {
		m.stQueue(q) // 상태 한 장의 줄 차례(묶음을 고르지 않는 바퀴라 여기서)
	}
	m.stLandFly() // 먼저 — 아래가 원격을 못 읽어 쉬어도 상태 한 장은 착지 중
	var rc int
	if m.hb, rc = out("ls-tree", "--name-only", m.B, "--", ".claude/herdr-land.sh"); rc != 0 {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 착지 스크립트 조회 실패 — 다음 바퀴에")
		m.mer = true
		return
	}
	if m.hb != "" { // 착지 스크립트가 후보 위에 커밋을 더 얹는다(문서 자동 커밋 등) — 착지 뒤 기준 트리 ≠ 후보 트리라 그 위 추측은 쓰이지 않고 검증 자리만 쥔다
		fmt.Printf("hc-lane merger: 착지 중 — %s (%s, 차례 %s) 착지 스크립트 저장소라 뒤 무리 추측은 착지 뒤에(풀이 잇기·줄 미리 훑기만)\n", m.mlab, f.mach, first8(f.cm))
		return
	}
	fmt.Printf("hc-lane merger: 착지 중 — %s (%s, 차례 %s) 결과를 기다리는 동안 뒤 무리 추측·미리 줄을 챙긴다\n", m.mlab, f.mach, first8(f.cm))
	if fetchr(false, "-q", "origin", "+refs/heads/"+m.base+":refs/remotes/origin/"+m.base, "+refs/merge-queue/*:refs/hc-merger/q/*") != 0 {
		fmt.Fprintln(os.Stderr, "hc-lane merger: git fetch 실패 — 다음 바퀴에")
		m.mer = true
		return
	}
	var r [3]int
	m.btree, r[0] = out("rev-parse", "--verify", m.B+"^{tree}")
	f.cand, r[1] = out("rev-parse", "--verify", "refs/heads/"+m.br)
	f.ctree, r[2] = out("rev-parse", "--verify", m.br+"^{tree}")
	if r != [3]int{} {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 착지 중 후보·기준을 읽지 못했다 — 다음 바퀴에")
		m.mer = true
		return
	}
	m.lgf = fmt.Sprintf("%s/%s-%s-%d.log", m.ml, m.b[0].l, time.Now().Format("20060102-150405"), os.Getpid()) // 이 바퀴 추측 짓기 로그(착지 로그와 따로)
	m.spec()
	if st, err := os.Stat(m.lgf); err == nil && st.Size() == 0 {
		os.Remove(m.lgf)
	}
}

// flyRow: 착지 중 바퀴(specDecide)면 맨 앞 자리에 그 착지의 후보를 통과처럼 둔다(fly — specFront는 specFly, specBusy는 착지 기계). 같은
// 아이디의 원격 추측이 있어도 지우지 않는다(길 위 — specStale)
func (m *M) flyRow(c *specCtx) {
	if f := m.fly; f != nil && f.cand != "" {
		g := newGroup(m.b)
		c.rows = append(c.rows, specRow{id: specID(m.btree, g.key), commit: f.cand, tree: f.ctree, parent: m.btree, group: g.key, machine: f.mach, state: specPass, fly: true})
	}
}

// stLandFly: 착지 중 상태 한 장 — 단계 land-on, 기다리는 착지 실행 하나. probeEvery마다 그 워커의 착지 터미널·로그 갱신(probeAt land)과
// 안쪽 단계 줄을 잰다(바퀴 안 기다림의 stLandRemote 맥박과 같은 값)
func (m *M) stLandFly() {
	f := m.fly
	m.rs.mu.Lock()
	m.stLoad()
	p := m.rs.prev
	m.rs.mu.Unlock()
	cont := p.Phase == mergerstate.LandOn && len(m.b) > 0 && p.Front == m.b[0].s
	ws := []mergerstate.Wait{{Machine: f.mach, Role: "착지 실행", At: f.t0}}
	adv := !cont
	var probed *string
	if !cont || time.Now().Unix()-p.Probe >= m.rs.probeIv() {
		pr := m.probeAt("land", f.mach, "land-"+f.cm[:8], f.cm[:12])
		ws[0].Addr, adv, probed = pr.addr, adv || pr.fresh, &pr.inner
	}
	m.stPhase(mergerstate.LandOn, "워커 착지 실행 — "+m.mlab+"("+f.mach+")", ws, adv, probed)
}
