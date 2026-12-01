package main

// 착지를 기다리는 동안에도 바퀴가 돈다(ht-merger-round-live, 2026-11-30 사용자 「둘 다 다시 짜기 (추천)」 — 조사 안 B). 옛 길은 워커에 맡긴
// 착지(landExec → runRemote → landAwait)를 바퀴 안에서 끝날 때까지 기다려, 그동안 풀이 잇기·줄 미리 훑기·뒤 제출 추측·미리 줄이 모두
// 섰다(11-30 18:02~19:00 한 착지 58분 동안 뒤 제출 여섯이 추측을 못 받고 끝난 풀이 둘이 40분 넘게 섬).
//
//   - 착지 중(flight): 워커에 착지를 띄운 바퀴는 결과를 한 번 읽고(곧 끝났으면 지금처럼 판정) 아니면 <일지 폴더>/landrun에 적고 끝난다.
//     일지(cur)·후보 가지·원격 착지 차례(refs/hc-merger/land/<기본>)는 그대로 둔다. 바퀴는 매번 새 일꾼이라 병합기를 다시 띄워도 같은 길
//     (landrun + cur가 있으면 착지 중 — 이어받아 그 실행 하나의 결과만 판정, 두 번 띄우지 않는다).
//   - 원격 착지 차례가 사실, landrun은 그 사본(ht-merger-fly-fence — 형식 검증 분석 MC-1): landrun을 잃었어도(쓰기 실패·띄운 뒤 죽음·
//     깨짐) 일지가 있고 부모가 후보 가지 끝인 차례가 살아 있으면 그 차례 커밋 글로 착지 중을 다시 세운다(flyFind → flyClaim). 끊김
//     판정은 차례를 지운 뒤에 landrun을 지운다(landon.go landLost). 그래서 recover는 그 실행이 더 넣을 수 없을 때만 일지를 버린다.
//   - 착지 중 바퀴(round): 일지 정리(recover)·착지 중 표식 치우기를 건너뛰고(빠진 표식은 다시 올림 — landing.go landRemark), 결과를 한 번
//     읽는다(flyTick — landon.go landStep, 바퀴 안 기다림과 같은 판정). 끝났으면 지금 길 그대로 판정(judge)·끊김(landLost)까지 하고 바퀴 끝.
//     도는 중이면 풀이 잇기·줄 미리 훑기(착지 중 묶음은 안 봄 — prescan.go) 뒤 landBehind: 맨 앞 자리에 그 착지가 넣을 트리(일지의
//     묶음을 일지 기준 위에 얹은 것 — 쌓이지 않은 혼자 맨 앞의 후보 가지는 제출 원본이라 그 끝이 아님, flyRow)를
//     통과처럼 두고 뒤 무리 추측·미리 줄을 지금 규칙대로 짓는다. 착지가 후보를 그대로 넣는 저장소는 착지가 끝난 바퀴의 기준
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

// flight: 워커에 맡긴 착지 하나(landrun 「<차례> <기계> <띄운 초> <못 읽기 시작한 초|0>」 + 클론 · 병합기 착지 로그 · 검증 길 까닭 ·
// 검증 길의 추측 아이디 · 그 기계 — 뒤 둘은 없을 수 있다(옛 판 기록))
type flight struct {
	cm, mach, path string
	t0, miss       int64
	lgf, why       string
	vid, vmach     string // 검증 길(vwhy)의 추측 아이디·기계 — 판정 일지 글이 손잡이 0과 같게(CR-4)
	vat            int64  // 그 추측을 띄운 시각(vwhy.at — 제출 전·뒤 가름, 옛 기록은 0)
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

// flySave: 착지 중 기록을 쓴다(m.fly도). 못 쓰면 다음 바퀴가 원격 착지 차례에서 다시 세운다(flyClaim — 기록은 차례의 사본)
func (m *M) flySave(f *flight) {
	m.fly = f
	if err := writeVia(m.mj+"/"+flyName, f.text()); err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 착지 중 기록을 적지 못했다(다음 바퀴는 착지 차례에서 다시 세운다): %v\n", err)
	}
}

// flyFind: 바퀴 처음 — 착지 중인가. 원격 착지 차례가 사실이고 착지 중 기록(landrun)은 그 사본이다(ht-merger-fly-fence — 형식 검증 분석
// MC-1: 기록을 잃은 바퀴의 recover가 살아 있는 차례를 모른 채 일지를 버려, 그 실행이 넣으면 완료 정리가 영영 빠졌다). 기록이 맞으면 그것,
// 없거나 안 맞으면 차례에서 다시 세운다. 착지 중이 아니면 m.fly는 nil(일지는 recover가 정리). 원격·git을 못 보면 false(쉼 — 일지를 버리지 않는다)
func (m *M) flyFind() bool {
	if !m.flyLoad() {
		return false
	}
	return m.fly != nil || m.flyClaim()
}

// flyLoad: 착지 중 기록과 그 일지(cur)가 맞으면 m.fly·m.b·m.br·m.B를 채운다. 기록이 깨졌거나 일지·후보 가지와 안 맞으면 버린다(그
// 일지는 flyClaim·recover가 본다). 일지의 제출 기록이나 git을 못 읽으면(종료 1 「없음」이 아닌 실패) 기록을 두고 false
func (m *M) flyLoad() bool {
	m.fly = nil
	b, err := os.ReadFile(m.mj + "/" + flyName)
	if err != nil {
		return true
	}
	f, ok := parseFlight(string(b))
	if ok {
		_, jB, has, jok := m.jload()
		if has && !jok {
			return false
		}
		par, rc1 := out("rev-parse", "-q", "--verify", f.cm+"^")
		cand, rc2 := out("rev-parse", "-q", "--verify", "refs/heads/"+m.br)
		if (rc1 != 0 && rc1 != 1) || (rc2 != 0 && rc2 != 1) { // 모름을 「안 맞음」으로 읽지 않는다(recover와 같은 꼴)
			fmt.Fprintf(os.Stderr, "hc-lane merger: 착지 중 기록을 일지와 맞춰 보지 못했다(git 종료 %d·%d) — 기록을 두고 다음 바퀴에\n", rc1, rc2)
			return false
		}
		if has && rc1 == 0 && rc2 == 0 && par == cand && jB != "" {
			m.B, m.fly = jB, f
			return true
		}
	}
	fmt.Fprintf(os.Stderr, "hc-lane merger: 착지 중 기록(%s)이 깨졌거나 일지와 안 맞는다 — 버리고 착지 차례·일지로 본다\n", flyName)
	removeQuiet(m.mj + "/" + flyName)
	return true
}

// flyClaim: 착지 중 기록이 없는데 일지가 있다 — 원격 착지 차례의 부모가 후보 가지 끝이면 그 실행이 아직 넣을 수 있으니 차례 커밋 글
// (machine·at·path — runRemote)로 착지 중을 다시 세운다(기록도 다시 쓴다 — 다음 바퀴는 기록을 읽는다). 차례가 없거나 남의 후보 것이거나
// 글이 옛 꼴·깨짐이면 다시 세우지 않는다(m.fly nil — 지금처럼 recover, 차례는 landPrep이 기다리거나 치운다). 못 보면 false
func (m *M) flyClaim() bool {
	_, jB, has, ok := m.jload()
	if !has {
		return true
	}
	if !ok {
		return false
	}
	h, rc := lsRemote("origin", m.claimRef())
	if rc != 0 {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 착지 차례를 읽지 못했다(git ls-remote) — 일지를 두고 다음 바퀴에")
		return false
	}
	hf := strings.Fields(h)
	if len(hf) == 0 || jB == "" {
		return true
	}
	c, got := m.claimRead(hf[0])
	if !got {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 착지 차례 커밋을 받지 못했다 — 일지를 두고 다음 바퀴에")
		return false
	}
	cand, rc := out("rev-parse", "-q", "--verify", "refs/heads/"+m.br)
	if rc != 0 && rc != 1 {
		return false
	}
	if !c.ok || rc != 0 || c.par != cand {
		return true
	}
	f := &flight{cm: hf[0], mach: c.mach, path: c.path, t0: c.at,
		lgf: fmt.Sprintf("%s/%s-%s-%d.log", m.ml, m.br, time.Now().Format("20060102-150405"), os.Getpid())}
	fmt.Printf("hc-lane merger: 착지 중 기록이 없는데 착지 차례가 살아 있다 — %s(%s, 차례 %s) 착지 중을 다시 세운다(일지를 버리지 않는다)\n", lanesOf(m.b), c.mach, first8(f.cm))
	m.B = jB
	m.flySave(f)
	return true
}

// text: 착지 중 기록의 글 — 머리 줄, 클론, 착지 로그, 검증 길 까닭, 추측 아이디, 그 기계
func (f *flight) text() string {
	return fmt.Sprintf("%s %s %d %d\n%s\n%s\n%s\n%s\n%s\n%d\n", f.cm, f.mach, f.t0, f.miss, f.path, f.lgf, f.why, f.vid, f.vmach, f.vat)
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
	for len(ls) < 7 { // 옛 판 기록(까닭까지 네 줄 · 띄운 시각 줄 없음)
		ls = append(ls, "")
	}
	vat, _ := strconv.ParseInt(ls[6], 10, 64) // 없거나 못 읽으면 0(가름 없음 — 판정은 그대로)
	return &flight{cm: h[0], mach: h[1], t0: t0, miss: miss, path: ls[1], lgf: ls[2], why: ls[3], vid: ls[4], vmach: ls[5], vat: vat}, true
}

// flyTick: 착지 중 — 결과를 한 번 읽는다(landStep). 끝났거나 끊겼으면(못 읽음이 landMiss×landPoll 이어짐·landWait 넘김 포함) 기록을 지우고
// 바퀴 안 기다림과 같은 길(landFinish → landLost 또는 landDone)로 판정한 뒤 true. 도는 중이면 기록을 고쳐 두고 false
func (m *M) flyTick() bool {
	f := m.fly
	m.lgf, m.ls0, m.vw, m.lclaim = f.lgf, f.t0, vwhy{why: f.why, id: f.vid, mach: f.vmach, at: f.vat}, f.cm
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
	fmt.Printf("hc-lane merger: 착지 끝 — %s (%s, 차례 %s)\n", m.mlab, f.mach, first8(f.cm))
	m.mq = m.b[0].q // 일을 했다 — 바로 다음 바퀴(판정·끊김 길이 원격을 못 보면 비운다 — 바퀴 안 착지와 같음)
	if rc, lost = m.landFinish(f.mach, f.cm, f.path, rc, lost); lost != "" {
		m.landLost(f.mach, lost) // 기록은 차례를 지운 뒤에 지운다(못 지우면 다음 바퀴도 이 실행을 읽는다)
		return true
	}
	// 끝난 실행 — 판정이 일지를 두고 쉬어도 다음 바퀴는 일지로(차례가 남았으면 다시 세워 같은 결과를 다시 읽는다)
	removeQuiet(m.mj + "/" + flyName)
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
	m.stLandFly()  // 먼저 — 아래가 원격을 못 읽어 쉬어도 상태 한 장은 착지 중
	m.landRemark() // 표식이 빠졌으면 다시(landing.go — 재제출 안내 계약)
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

// flyRow: 착지 중 바퀴(specDecide)면 맨 앞 자리에 그 착지가 넣을 트리를 통과처럼 둔다(fly — specFront는 specFly, specBusy는 착지 기계).
// 그 트리는 맨 앞 무리를 기준 위에 얹은 것 — 착지 전 바퀴가 지은 같은 아이디의 원격 맨 앞 추측이 있으면 그 커밋·트리, 없으면 같은 명령으로
// 지금 얹는다(specStack). 쌓이지 않은 혼자 맨 앞의 후보 가지는 제출 원본이라(round.go — 기준 위로 다시 얹지 않음) 제출이 옛 기준 위면
// 착지 뒤 트리와 달라, 그대로 쓰면 착지 전에 통과한 뒤 추측을 길 밖으로 치우고 쓰일 수 없는 추측을 지었다(형식 검증 분석 T-1 — 손잡이 0보다
// 퇴행). 얹다 충돌·실패면 후보 가지 끝(착지도 충돌할 것 — 뒤 추측은 착지 뒤 길 밖). 같은 아이디의 원격 추측은 지우지 않는다(길 위 — specStale)
func (m *M) flyRow(c *specCtx) {
	f := m.fly
	if f == nil || f.cand == "" {
		return
	}
	g := newGroup(m.b)
	id := specID(m.btree, g.key)
	cm, tree := f.cand, f.ctree
	if r := findRow(c.rows, id); r != nil && !r.conflict && r.commit != "" && r.tree != "" {
		cm, tree = r.commit, r.tree
	} else if t, ok, built := m.specStack(m.B, g.shas); ok && built {
		if k, ok := commitTree("", t, m.B, "hc-merger-fly "+first8(f.cm)); ok {
			cm, tree = k, t
		}
	}
	c.rows = append(c.rows, specRow{id: id, commit: cm, tree: tree, parent: m.btree, group: g.key, machine: f.mach, state: specPass, fly: true})
}

func findRow(rows []specRow, id string) *specRow {
	for i := range rows {
		if rows[i].id == id && !rows[i].fly {
			return &rows[i]
		}
	}
	return nil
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
