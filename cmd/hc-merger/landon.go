package main

// 착지 실행을 워커에(ht-merger-land-offload, 2026-11-26 사용자 「병합기도 지휘에서만 하지 말고 지휘가 병합을 워커들에게 지시 할수 있도록
// 하느네 맞겠다 지휘 컴퓨터가 너무 지금 부하가 심하니까 진행이 안되는것 같아서」). 모으기·차례·rebase·판정·넣기 결정은 그대로 병합기
// 기계가 하고(11-24 「병합은 지휘에서 모와서」), 맨 앞을 직접 검증으로 넣는 바퀴(추측 통과 없음 — 착지 스크립트 저장소의 맨 앞 실패·모름,
// 맡길 한가한 기계 없음 포함)의 **착지 실행**(준비 훅 → hc-lane land: rebase·검증·push, 또는 착지 스크립트)만 고른 워커의 클론에서
// 돌린다(추측 일꾼처럼 hc run --bg --rm --on <워커> --name land-<차례 8>, 결과 파일 <클론>.land-wt/<차례 12>.rc를 짧은 hc exec로 읽으며
// 기다림 — hc exec는 600초가 상한이라 긴 착지를 그대로 못 기다린다). 병합기는 종료 코드와 로그 끝만 받아 지금과 같은
// 판정(judge)·일지·반송·사건 길로 간다.
//
//   - 손잡이 land_on(공통 merger_land_on, 프로젝트별 merger_land_on@<프로젝트>, 옛 길 <일지 폴더>/land_on, HC_LANE_MERGER_LAND_ON):
//     auto(기본 — 아래 규칙) · local(병합기 기계) · 기계 목록(쉼표 — 사람이 덮어씀, 그 안에서만. 목록의 기계가 검증 기계 목록에 없거나
//     병합기 기계라 후보가 줄면 까닭 칸·status에 알림). 고르기는 추측과 한 곳(verifierpick.go specPick — 같은 잰 값·같은 busy): 후보는
//     검증 기계 목록(refs/herdr/verifiers)의 기계에서 병합기 기계·이 바퀴에 맡긴 기계·이 맨 앞의 죽은 기계를 뺀 것, 차례는 검증 0 →
//     검증 0·부하 높음 → 병합 검증 자리. 맨 앞이 이 바퀴 직접 검증으로 갈 것이 짓기 전에 정해지면 뒤 추측·미리 줄보다 먼저 고른다
//     (landFirst). 모두 검증 중이면 병합기 기계(손잡이 front_local 1 — 사용자 11-30 「4 = 제어 + 직접 검증」), front_local 0이거나
//     병합기 기계에 준비 훅 명령이 없으면 코어당 부하가 가장 낮은 검증 중 워커. 닿는 워커가 하나도 없으면 병합기 기계 + 운영 사건 한 번
//     (맨 앞 제출마다). 검증 기계 목록이 없거나 제출 기록 없는 손 제출이 든 묶음은 지금 그대로 병합기 기계(사건·일지 줄 없음).
//   - 착지 차례(원격 refs/hc-merger/land/<기본>): 맡기기 전에 후보 커밋을 부모로 한 차례 커밋을 없을 때만(lease) 올리고, 착지의 기본
//     브랜치 push에 그 참조 삭제 + 본 값 lease를 함께 싣는다(HERDR_LAND_PUSH_EXTRA — 큐 표식과 같은 원자 push). 병합기가 차례를 지운
//     실행은 기본 브랜치에 넣지 못한다 — 워커가 죽었다고 보고 다른 워커에 다시 맡겨도 두 기계가 함께 넣지 않는다. 바퀴의 착지 전에
//     차례가 남아 있으면(앞 실행) 그 기계의 실행이 살아 있거나 모르는 동안 기다리고(HERDR_TIMEOUT_LAND까지), 끝났으면 지운다.
//   - 워커가 죽음(못 띄움·결과 없이 터미널이 끝남·결과 읽기가 5분 안 닿음·시간 넘김·워커 쪽에서 착지를 시작 못 함 — 경로·hc-lane
//     없음·옛 판·차례 바뀜은 감싸개가 결과 「nostart <종료>」): 차례를 지우고(본 값 lease) 일지로 끊긴 앞 실행처럼
//     판정한 뒤(recover — 그새 넣었으면 완료), 그 맨 앞 제출에서 그 기계를 빼고 다음 바퀴에 다른 워커로. 뺀 기계가 손잡이 busy_max를
//     넘으면 병합기 기계에서 + 운영 사건 한 번. 워커의 착지 실패(검증 실패·충돌 등 종료 코드)는 지금과 같은 반송·묶음 줄이기·일시 실패.
//   - 보이기: 정할 때 일지에 「착지 실행」 줄(까닭 칸 「<기계>(<까닭>)」) — hc-lane merger --why가 세고, hc-fill status 병합기 줄이 마지막 것을.

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/verified"
)

const (
	landClaims   = "refs/hc-merger/land/" // 착지 차례(+ <기본 브랜치>)
	jLandOn      = "착지 실행"                // 일지 결과 칸 — 착지를 돌릴 기계를 정함
	rcLandRunNot = 70                     // --land-run: 착지를 시작하지 못함(받기·차례 바뀜·작업 트리) — 병합기는 워커가 죽은 것과 같게
	rcLost       = -2                     // landExec: 맡긴 워커가 죽어 일지로 판정했다(또는 병합기 기계 명령 없음으로 쉼 — runLocal) — 바퀴는 여기서 끝(round)
	rcFly        = -3                     // landExec: 워커에 맡긴 착지가 도는 중 — 판정은 다음 바퀴들이 결과를 읽어서(landfly.go)
	localTag     = "병합기 기계 · "            // 일지 까닭의 머리 — 병합기 기계에서 돌림(--why가 가른다)
	lostNoCmd    = "준비 훅 명령 없음"           // landParse: 워커의 준비 훅이 127(그 기계에 도구 없음) — 끊김 길 + 사건 한 번
)

// landOff: M에 묻는 착지 실행 상태 — 바퀴마다 specDecide가 비우고 채운다
type landOff struct {
	vers   []verified.Verifier
	lclaim string          // 이번 바퀴에 올린 착지 차례 커밋
	pc     *specCtx        // 이번 바퀴 추측 상태(잰 값) — 착지 고르기도 같은 값으로(landFirst)
	pbusy  map[string]bool // 이번 바퀴에 맡긴 기계(추측·미리 줄·착지)
	lp     landChoice      // 짓기 전에 고른 착지 실행 기계(맨 앞이 먼저)
}

func (m *M) claimRef() string { return landClaims + m.base }

// landMode: 손잡이 land_on — "auto" · "local" · "list"(그 기계들)
func (m *M) landMode() (string, map[string]bool) {
	v := m.knobStr("land_on", "HC_LANE_MERGER_LAND_ON")
	switch v {
	case "", "-", "auto":
		return "auto", nil
	case "local":
		return "local", nil
	}
	in := map[string]bool{}
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); verified.MachineOK(x) {
			in[x] = true
		}
	}
	return "list", in
}

// landDead: 이 맨 앞 제출의 착지 실행이 죽은 기계들(<일지 폴더>/landdead — 「<맨 앞 SHA> <기계>…」, 다른 제출이면 빈 값)
func (m *M) landDead() []string {
	b, err := os.ReadFile(m.mj + "/landdead")
	if err != nil {
		return nil
	}
	f := strings.Fields(string(b))
	if len(f) < 2 || f[0] != m.b[0].s {
		return nil
	}
	return f[1:]
}

func (m *M) landDeadAdd(mach string) {
	d := append(m.landDead(), mach)
	if err := writeVia(m.mj+"/landdead", m.b[0].s+" "+strings.Join(d, " ")+"\n"); err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 죽은 착지 기계를 적지 못했다(다음 바퀴에 그 기계를 다시 고를 수 있다): %v\n", err)
	}
}

// landChoice: 착지 실행 기계를 고른 결과 — 빈 Machine이면 병합기 기계(까닭은 localTag로 시작, 고를 것이 없으면 빈 까닭 — 지금 그대로·
// 일지 줄 없음). ev면 운영 사건 한 번. set = 이 바퀴에 이미 골랐다(landFirst)
type landChoice struct {
	v   verified.Verifier
	why string
	ev  bool
	set bool
}

// landFirst: 짓기 전에(specrun.go specDecide) — 바퀴의 잰 값·busy를 착지 고르기에 넘기고, 맨 앞이 이 바퀴 직접 검증으로 가면(손잡이
// front_dispatch 0 · 맨 앞 추측의 실패·모름이 손잡이 front_local 1·착지 스크립트로) 착지 실행 기계를 뒤 추측·미리 줄보다 먼저 골라 busy에
// 적는다(맨 앞이 먼저). 짓기 뒤에야 직접 검증이 정해지는 바퀴(맨 앞 기다림 상한 등)는 착지 때 이 바퀴에 맡기고 남은 기계에서 고른다
func (m *M) landFirst(c *specCtx, st []specStep, busy map[string]bool, ff frontFail, disp bool) {
	m.pc, m.pbusy, m.lp = c, busy, landChoice{} // 지난 바퀴 선점은 이 바퀴 것이 아니다(landon_lp.go)
	if len(st) == 0 {
		return
	}
	switch d := specFront(st); {
	case d == specLandFast && st[0].row != nil && st[0].row.noSkip:
		// 열쇠 모드 없는(NoKey) 추측 통과 — 착지가 검증을 건너뛰지 못하므로 이번 바퀴 착지 기계를 뒤 추측보다 먼저 고른다
	case d != specLand:
		return // 열쇠 일치 통과(미리 검증한 판 그대로 착지)·도는 중·착지 중
	case !disp:
	case ff.kind != ffUnknown || st[0].row.state == specConflict:
		return // 반송·줄이기·다시 맡김·맨 앞을 짓기 전(짓기가 맨 앞부터 고른다)·충돌(검증 전 rebase에서 멈춤)
	case !m.frontLocal() && m.hasVerifier(c.vers) && m.hb == "":
		return // 손잡이 front_local 0 — 기다림
	}
	m.lp = m.landChoose()
	if m.lp.set = true; m.lp.v.Machine != "" {
		busy[m.lp.v.Machine] = true
		fmt.Printf("hc-lane merger: 맨 앞이 먼저 — 착지 실행 기계 %s 를 뒤 추측·미리 줄보다 먼저 고름(%s)\n", m.lp.v.Machine, m.lp.why)
	}
}

// landChoose: 이번 착지를 돌릴 기계와 까닭 — 고르기 한 곳(verifierpick.go specPick)의 착지 쪽 머리: 손잡이 land_on·죽은 기계·모두 검증 중
func (m *M) landChoose() landChoice {
	mode, in := m.landMode()
	if mode == "local" {
		return landChoice{why: localTag + "손잡이 local"}
	}
	for _, e := range m.b {
		if e.d == "" { // 판정이 후보 가지 끝(로컬)을 본다 — 원격에서 rebase하면 못 본다
			return landChoice{}
		}
	}
	dead := m.landDead()
	if len(dead) > m.busyMax() {
		return landChoice{why: fmt.Sprintf("%s맡긴 워커가 %d번 죽음(%s, 손잡이 busy_max %d)", localTag, len(dead), strings.Join(dead, "·"), m.busyMax()), ev: true}
	}
	c, busy := m.pc, m.pbusy
	if c == nil { // 추측 참조를 못 읽은 바퀴 — 착지 혼자 잰다
		c, busy = &specCtx{vers: m.vers}, map[string]bool{}
	}
	skip, narrow, n := map[string]bool{}, m.landNarrow(mode, in, c.vers), 0
	for _, d := range dead {
		skip[d] = true
	}
	for _, v := range c.vers {
		switch {
		case v.Machine == m.mme:
		case mode == "list" && !in[v.Machine]:
			skip[v.Machine] = true
		default:
			n++
		}
	}
	switch {
	case n == 0 && mode == "auto": // 검증 기계 목록 없음 — 지금 그대로
		return landChoice{}
	case n == 0 && in[m.mme]:
		return landChoice{why: localTag + "손잡이 목록" + narrow}
	case n == 0:
		return landChoice{why: localTag + "손잡이 목록의 기계가 검증 기계 목록에 없음" + narrow, ev: true}
	}
	if v := m.specPick(c, busy, skip, "", true); v.Machine != "" {
		return landChoice{v: v, why: fmt.Sprintf("%s · 코어당 부하 %.2f", pickWord[c.idle[v.Machine]], c.perCore[v.Machine]) + narrow}
	}
	// 고를 기계 없음 — 후보마다 까닭, 검증 중이면 코어당 부하가 가장 낮은 것을 남긴다(front_local 0·병합기 기계 명령 없음)
	var notes []string
	var least verified.Verifier
	verifying := false
	for _, v := range c.vers {
		mach, st := v.Machine, c.idle[v.Machine]
		switch {
		case mach == m.mme || mode == "list" && !in[mach]:
		case skip[mach]:
			notes = append(notes, mach+" 죽음")
		case cordoned(mach):
			notes = append(notes, mach+" 격리")
		case busy[mach]:
			notes, verifying = append(notes, mach+" 이 바퀴 맡김"), true
		default:
			notes = append(notes, mach+" "+pickWord[st])
			if st == idBusy || st == idGate {
				if verifying = true; least.Machine == "" || c.perCore[mach] < c.perCore[least.Machine] {
					least = v
				}
			}
		}
	}
	// 갈래별 수(ht-merge-time-words — 조사 S-6: 하나만 검증 중이고 나머지가 못 잼·격리여도 「모두 검증 중」 한 낱말이었다)
	tally := m.pickTally(c, busy, skip, "죽음", func(mach string) bool { return mode != "list" || in[mach] })
	switch {
	case !verifying && in[m.mme]:
		return landChoice{why: localTag + "손잡이 목록 — 닿는 워커 없음" + narrow}
	case !verifying:
		return landChoice{why: localTag + "닿는 워커 없음(" + strings.Join(notes, " · ") + ")" + narrow, ev: true}
	case least.Machine == "" || m.frontLocal() && m.localNoCmd() == "":
		return landChoice{why: localTag + "모두 검증 중 — " + tally + "(" + strings.Join(notes, " · ") + ")" + narrow}
	}
	return landChoice{v: least, why: fmt.Sprintf("모두 검증 중 — %s — 가장 덜 바쁨 · 코어당 부하 %.2f", tally, c.perCore[least.Machine]) + narrow}
}

// landNarrow: 손잡이 목록(사람이 덮어씀)일 때 까닭 칸 끝에 붙일 알림 — 「 · 손잡이 목록 merger_land_on」, 목록의 기계가 병합기 기계이거나
// 검증 기계 목록에 없어 실제 후보가 줄었으면 그 기계들(11-30 — 낡은 목록이 검증 0인 기계를 막았다). 목록이 아니면 빈 값
func (m *M) landNarrow(mode string, in map[string]bool, vers []verified.Verifier) string {
	if mode != "list" {
		return ""
	}
	has := map[string]bool{}
	for _, v := range vers {
		has[v.Machine] = true
	}
	var ns []string
	for x := range in {
		switch {
		case x == m.mme:
			ns = append(ns, x+" 병합기 기계")
		case !has[x]:
			ns = append(ns, x+" 검증 기계 목록에 없음")
		}
	}
	if len(ns) == 0 {
		return " · 손잡이 목록 merger_land_on"
	}
	sort.Strings(ns)
	fmt.Printf("hc-lane merger: 손잡이 merger_land_on 목록이 착지 후보를 줄인다 — %s (목록을 고치거나 지워 auto로)\n", strings.Join(ns, " · "))
	return " · 손잡이 목록 merger_land_on 후보 줄어듦 — " + strings.Join(ns, " · ")
}

// landPrep: 착지 직전(착지 중 표식 뒤) — 착지 차례가 남아 있으면 기다리거나 치운다. 쉬면 false(후보를 치우고 큐는 그대로)
func (m *M) landPrep() bool {
	sha := refsha(m.qs, m.claimRef())
	if sha == "" {
		return true
	}
	why, wait := m.claimHeld(sha)
	if !wait && m.unclaim(sha) {
		fmt.Printf("hc-lane merger: 남은 착지 차례를 치웠다(%s) — 그 실행은 이제 %s 에 넣지 못한다\n", why, m.base)
		return true
	}
	if m.fin() {
		m.defer_("착지 차례를 앞 실행이 쥐고 있다(" + why + ")")
	}
	return false
}

// claimHeld: 남은 차례 커밋 sha의 앞 실행이 아직 넣을 수 있나 — 살아 있거나 모르면(HERDR_TIMEOUT_LAND 안) wait. 까닭은 바퀴마다 같은 글
func (m *M) claimHeld(sha string) (string, bool) {
	c, got := m.claimRead(sha)
	if !got {
		return "차례를 못 받음", true
	}
	mach, at := c.mach, c.at
	if !c.ok {
		return "차례 꼴 모름", true
	}
	if time.Now().Unix()-at > landWait() {
		return mach + " 실행이 착지 상한을 넘김", false
	}
	switch landLive(mach, sha) { // 실행이 살아 있나 — 그 기계 터미널 land-<차례 8>(--rm: 끝나면 없어진다)
	case idIdle:
		return mach + " 실행 끝남", false
	case idBusy:
		return mach + " 실행 도는 중", true
	}
	return mach + " 실행 살아 있음 모름", true
}

// landWait: 워커 착지 한 번을 기다리는 상한(초) — 준비 훅 + 착지 + 5분. 둘 중 하나라도 상한 없음(0)이면 하루
// ponytail: 상한 없음도 하루로 — 차례가 끝없이 남지 않게
func landWait() int64 {
	if setupMax() <= 0 || landMax() <= 0 {
		return 86400
	}
	return int64((setupMax()+landMax())/time.Second) + 300
}

// landLive: 워커 터미널 land-<차례 8>이 살아 있나 — idBusy 살아 있음 · idIdle 없음(끝남) · idUnknown 못 읽음
func landLive(mach, cm string) int {
	t, found, err := hcGet(mach+"/land-"+cm[:8], "")
	switch {
	case err != nil:
		return idUnknown
	case found && t.State == "live":
		return idBusy
	}
	return idIdle
}

// unclaim: 차례 sha를 본 값 lease로 지운다. 이미 없거나 다른 값이면(그 실행이 넣으며 지웠다) true. 모르면 false
func (m *M) unclaim(sha string) bool {
	h, rc := lsRemote("origin", m.claimRef())
	if rc != 0 {
		return false
	}
	if f := strings.Fields(h); len(f) == 0 || f[0] != sha {
		return true
	}
	return runO("push", "-q", "--force-with-lease="+m.claimRef()+":"+sha, "origin", ":"+m.claimRef()) == 0
}

// landExec: 착지 실행 — 직접 검증이면 기계를 골라(짓기 전에 골랐으면 그것 — landFirst, 아니면 landChoose) 일지에 한 줄, 워커면 그 클론에서
// (runRemote), 아니면 지금처럼(runCandidate)
func (m *M) landExec() int {
	nc, lp := m.localNoCmd(), m.lpTake()           // 가벼운 착지로 가도 이 바퀴 선점은 꺼내 비운다(landon_lp.go)
	if m.vw.id != "" && !m.vw.noSkip && nc == "" { // 맨 앞 추측 통과(열쇠 일치) — 착지가 검증을 건너뛴다(병합기 기계에서 가볍게)
		return m.runLocal("")
	}
	if !lp.set {
		lp = m.landChoose()
	}
	v, why, ev := lp.v, lp.why, lp.ev
	if why == "" {
		return m.runLocal(nc)
	}
	mach := v.Machine
	if mach == "" {
		mach = m.mme
	}
	fmt.Printf("hc-lane merger: 착지 실행 — %s(%s)\n", mach, why)
	m.jround(jLandOn, mach+"("+why+")", "")
	// 상태 한 장의 마지막 직접 검증 착지의 기계 결정(staterec.go — 미리 검증한 판 그대로 착지는 위에서 돌아가 이 칸을 안 바꾼다) — 까닭은 고른
	// 때의 값이라 「<시각> 고를 때」를 붙인다(착지가 수십 분 이어져도 지금 일로 안 읽게)
	m.stLandOn(mach + "(" + time.Now().Format("15:04") + " 고를 때 " + why + ")")
	if ev {
		m.landEvent(why)
	}
	if v.Machine == "" {
		return m.runLocal(nc)
	}
	rc, lost := m.runRemote(v)
	if lost == "" {
		return rc // rcFly면 착지 중 — 다음 바퀴들이 결과를 읽는다(landfly.go)
	}
	return m.landLost(v.Machine, lost)
}

// landLost: 맡긴 워커 mach가 죽음(까닭 lost) — 이 맨 앞의 착지 후보에서 그 기계를 빼고 차례를 치운 뒤 일지로 판정한다(rcLost).
// 바퀴 안에서 기다린 착지(landExec)와 착지 중 바퀴가 읽은 결과(landfly.go flyTick)가 같은 길
func (m *M) landLost(mach, lost string) int {
	m.landDeadAdd(mach)
	if strings.HasPrefix(lost, lostNoCmd) { // 되풀이해도 같은 까닭 — 운영 사건 한 번(그 기계·맨 앞 제출마다 열쇠)
		reportBlockedKey(fmt.Sprintf("병합기 맨 앞 %s 착지 — %s 에서 %s — 그 기계를 이 제출의 착지 후보에서 빼고 다른 워커로(그 기계 셸 환경 ~/.zshrc의 PATH에 그 도구를)",
			m.b[0].l, mach, lost), "hc-merger-land-nocmd:"+mach+":"+m.b[0].s)
	}
	m.ls1 = time.Now().Unix()
	m.jround(jLandOn, fmt.Sprintf("%s 착지 실행 끊김(%s) — 일지로 판정하고 다음 바퀴에 다른 워커로", mach, lost), ", 로그 "+m.lgf)
	if !m.unclaim(m.lclaim) { // 차례를 못 지움 — 그 실행이 아직 넣을 수 있다. 일지·착지 중 기록을 두고 다음 바퀴에(그 바퀴는 착지 중 — 기록이
		// 있으면 그것, 없으면 차례에서 다시 세워 그 실행을 다시 읽는다 — landfly.go flyFind)
		m.mer, m.mq = true, ""
		return rcLost
	}
	// 차례를 지웠다 — 그 실행은 더 넣지 못하니 착지 중도 끝(바퀴 안 기다림에는 기록이 없다)
	removeQuiet(m.mj + "/" + flyName)
	if !m.recover() { // 그새 넣었으면 완료, 아니면 처음부터
		m.mer, m.mq = true, ""
	}
	return rcLost
}

// runLocal: 병합기 기계에서 착지(runCandidate). 준비 훅이 명령 없음(127)이면 워커와 같이 기계 문제 — 일시 실패로 세지 않고 반송하지
// 않는다. 이 맨 앞에서 처음이면(prev 빈 값) 운영 사건 한 번 + <일지 폴더>/landnocmd에 적어 다음 바퀴 다른 착지 실행 기계로(landChoose —
// 병합기 기계는 워커 후보가 아니다). 이미 그랬는데 또 여기면(갈 기계 없음 — 손잡이 local·닿는 워커 없음 등) 막힘 사건 한 번. 둘 다 큐를
// 둔 채 쉬고(후보를 치우고 rcLost), 갈 기계가 없는 동안은 바퀴마다 이 기계에서 다시 해 본다(도구를 깔면 그 바퀴에 착지)
func (m *M) runLocal(prev string) int {
	rc, nc := m.runCandidate()
	if nc == "" {
		return rc
	}
	lost := lostNoCmd + "(" + nc + ")"
	why := "착지 실행 기계 없음 — " + m.mme + " " + lost // 까닭은 바퀴마다 같은 글(deferNote가 센다)
	defer func() {
		if m.fin() {
			m.defer_(why)
		}
	}()
	if prev == "" {
		if err := writeVia(m.mj+"/landnocmd", m.b[0].s+" "+nc+"\n"); err != nil {
			fmt.Fprintf(os.Stderr, "hc-lane merger: 병합기 기계 명령 없음을 적지 못했다(다음 바퀴도 이 기계에서 해 본다): %v\n", err)
		}
		reportBlockedKey(fmt.Sprintf("병합기 맨 앞 %s 착지 — 병합기 기계 %s 에서 %s — 이 제출은 다음 바퀴 다른 착지 실행 기계로(그 기계 셸 환경 ~/.zshrc의 PATH에 그 도구를)",
			m.b[0].l, m.mme, lost), "hc-merger-land-nocmd:"+m.mme+":"+m.b[0].s)
		m.jround(jLandOn, fmt.Sprintf("%s 착지 실행 끊김(%s) — 다음 바퀴에 다른 착지 실행 기계로", m.mme, lost), ", 로그 "+m.lgf)
		why = m.mme + " " + lost + " — 다음 바퀴 다른 착지 실행 기계로"
		return rcLost
	}
	if b, _ := os.ReadFile(m.mj + "/landnocmd"); len(strings.Fields(string(b))) < 3 && // 「sent」가 붙었으면 이미 냈다
		reportBlockedKey(fmt.Sprintf("병합기 맨 앞 %s 착지를 돌릴 기계가 없다 — 병합기 기계 %s 에서 %s, 맡길 워커 없음 — 줄에 둔 채 기다린다(그 기계 ~/.zshrc의 PATH에 그 도구를, 또는 손잡이 merger_land_on)",
			m.b[0].l, m.mme, lost), "hc-merger-land-nowhere:"+m.b[0].s) {
		if err := writeVia(m.mj+"/landnocmd", m.b[0].s+" "+nc+" sent\n"); err != nil {
			fmt.Fprintf(os.Stderr, "hc-lane merger: 갈 기계 없음 사건을 낸 것을 적지 못했다: %v\n", err)
		}
	}
	return rcLost
}

// localNoCmd: 이 맨 앞 제출에서 병합기 기계 준비 훅이 명령 없음이었으면 그 명령(<일지 폴더>/landnocmd 「<맨 앞 SHA> <명령>[ sent]」 —
// sent는 갈 기계 없음 사건을 냄), 아니면 빈 값
func (m *M) localNoCmd() string {
	b, err := os.ReadFile(m.mj + "/landnocmd")
	if err != nil {
		return ""
	}
	if f := strings.Fields(string(b)); len(f) >= 2 && f[0] == m.b[0].s {
		return f[1]
	}
	return ""
}

// landEvent: 병합기 기계에서 돌리는 까닭(닿는 워커 없음 등)을 운영 사건 한 번(맨 앞 제출마다 — 사건 열쇠)
func (m *M) landEvent(why string) {
	msg := fmt.Sprintf("병합기 맨 앞 %s 착지를 워커에 맡기지 못해 병합기 기계(%s)에서 돌린다 — %s (손잡이 merger_land_on, 맨 앞 %s)", m.b[0].l, m.mme, strings.TrimPrefix(why, localTag), m.b[0].s)
	if _, rc, e := boundedRun(reportMax, gSelf, nil, "report", "막힘", "-", msg, "--name", "merger", "--key", "hc-merger-land-local:"+m.b[0].s); rc != 0 {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 착지 실행 사건을 적지 못했다(종료 %d): %s\n", rc, strings.TrimSpace(e))
	}
}

// runRemote: 워커 v의 클론에서 착지(hc-lane merger --land-run). 착지 종료 코드, 또는 lost(워커가 죽음 — 까닭)
func (m *M) runRemote(v verified.Verifier) (int, string) {
	lf, err := os.OpenFile(m.lgf, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o666)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 착지 로그를 열지 못했다: %v\n", err)
		return 75, ""
	}
	defer lf.Close()
	cand, rc1 := out("rev-parse", "--verify", "refs/heads/"+m.br)
	tree, rc2 := out("rev-parse", "--verify", m.br+"^{tree}")
	if rc1 != 0 || rc2 != 0 {
		return rcNotRun, ""
	}
	cm, ok := commitTree("", tree, cand, fmt.Sprintf("hc-merger-land machine=%s at=%d lane=%s path=%s", v.Machine, time.Now().Unix(), m.br, v.Path))
	ref := m.claimRef()
	if !ok || runO("push", "-q", "--force-with-lease="+ref+":", "origin", cm+":"+ref) != 0 {
		fmt.Fprintln(lf, "hc-lane merger: 착지 차례를 올리지 못했다 — 착지하지 않았다")
		return rcNotRun, ""
	}
	m.lclaim = cm
	parts := ""
	if m.sparts != "" { // 통과 조각은 워커가 원격에서 다시 받는다(병합기 파일 경로는 그 기계에 없다)
		parts = "HC_MERGER_LAND_SPEC=" + m.sfid
	}
	env := m.landEnv(lf, m.ex+" :"+ref+" --force-with-lease="+ref+":"+cm, parts)
	// 추측 일꾼과 같은 꼴(hc run --bg --rm — hc exec는 600초가 상한이라 긴 착지를 못 기다린다). 결과는 그 기계 파일 <클론>.land-wt/<차례 12>.rc
	dir := v.Path + ".land-wt"
	res := dir + "/" + cm[:12] + ".rc"
	// HERDR_LAND_PHASE: 착지 안쪽 단계 한 줄(착지 스크립트가 덮어씀 — 병합기가 진행을 잴 때 함께 읽는다, staterec.go)
	args := append([]string{"run", "--bg", "--json", "--no-parent", "--rm", "--on", v.Machine, "--name", "land-" + cm[:8],
		"--label", "hc-merger-land=1", "--cwd", v.Path, "env", "HC_MERGER_LAND_DIR=" + dir, "HC_MERGER_LAND_RESULT=" + res,
		"HERDR_LAND_PHASE=" + dir + "/" + cm[:12] + ".phase"}, append(gateEnv(v.Machine), env...)...)
	args = append(args, "sh", "-c", landWrap, "hc-merger-land", "hc-lane", "merger", "--land-run", m.base, cm) // 작업 임시 폴더는 그 안의 준비 훅·착지마다(shellCmd)
	fmt.Fprintf(lf, "hc-lane merger: 착지를 %s(%s)에서 돌린다 — 차례 %s\n", v.Machine, v.Path, first8(cm))
	if _, rc, e := boundedRun(60*time.Second, "hc", nil, args...); rc != 0 {
		fmt.Fprintf(lf, "hc-lane merger: 워커에 착지를 띄우지 못했다(종료 %d): %s\n", rc, strings.TrimSpace(e))
		return 0, "못 띄움"
	}
	if m.landAsync() { // 결과를 한 번만 읽고(곧 끝났으면 지금처럼 판정), 아니면 착지 중으로 적고 바퀴를 끝낸다(landfly.go)
		if rc, lost, st := landStep(v.Machine, cm, res); st == stepDone {
			return m.landFinish(v.Machine, cm, v.Path, rc, lost)
		}
		m.flySave(&flight{cm: cm, mach: v.Machine, path: v.Path, t0: time.Now().Unix(), lgf: m.lgf, why: m.vw.why, vid: m.vw.id, vmach: m.vw.mach, vat: m.vw.at})
		m.stLandFly()
		return rcFly, ""
	}
	stop := m.stLandRemote(v.Machine, cm) // 옛 길(손잡이 merger_land_async 0) — 바퀴 안에서 기다리며 상태 한 장을 이어 씀(staterec.go)
	rc, lost := landAwait(v.Machine, cm, res)
	stop()
	return m.landFinish(v.Machine, cm, v.Path, rc, lost)
}

// landFinish: 워커 착지가 끝났거나 끊겼다 — 그 로그 끝을 병합기 착지 로그 뒤에 붙이고, 끝났으면(lost 없음) 차례를 치운다(실패로
// 끝난 실행의 차례 — 못 지우면 다음 바퀴 landPrep이 끝남을 보고 치운다)
func (m *M) landFinish(mach, cm, path string, rc int, lost string) (int, string) {
	if lf, err := os.OpenFile(m.lgf, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o666); err == nil {
		landLogTail(lf, mach, path+".land-wt/"+cm[:12]+".log")
		lf.Close()
	}
	if lost == "" {
		m.unclaim(cm)
	}
	return rc, lost
}

// landWrap: 워커 터미널의 감싸개 — land-run이 결과 파일을 못 썼으면(시작 못 함: hc-lane 없음 127·옛 판 「알 수 없는 인자」 1·폴더 못
// 만듦 70 등) 「nostart <종료>」를 적는다. 병합기는 그것을 착지 실패가 아니라 워커가 죽은 것으로 본다(반송하지 않음).
// 터미널이 신호로 끊기면(hc kill — 무리에 HUP·TERM, 약 1초 뒤 KILL: hc 0.1.22 실측) 그 자리에서 결과가 없으면 「killed」를 적는다
// — 덫이 없으면 셸이 먼저 죽어 결과 없이 터미널만 사라졌다(2026-11-26 ht-land-run-killed). 착지는 뒤로 띄워 wait로 기다린다:
// 앞일이면 셸이 착지가 거두고 끝날 때까지 덫을 미뤄 1초 뒤 KILL에 잘렸다(감사 atp2sd0 중간 1). 착지는 같은 무리라 신호를 따로
// 받는다 — 그사이 넣었으면 차례가 이미 지워져 병합기 recover가 완료로, 넣는 중이면 차례 lease가 두 번 넣기를 막는다.
// 처음부터 KILL이면 못 적는다(그때는 병합기가 터미널 없음으로 본다)
const landWrap = `R=$HC_MERGER_LAND_RESULT; mkdir -p "$HC_MERGER_LAND_DIR" || exit 70; rm -f "$R"; ` +
	`trap '[ -s "$R" ] || echo killed >"$R"; exit 129' HUP TERM INT; "$@" & p=$!; wait $p; r=$?; [ -s "$R" ] || echo "nostart $r" >"$R"; exit $r`

// landPoll: 워커 착지 결과를 읽는 간격(시험이 줄인다) · landMiss: 결과 읽기가 이만큼 잇달아 안 닿으면 끊김(기본 20번 ≈ 5분)
var (
	landPoll = 15 * time.Second
	landMiss = 20
)

// landAwait: 워커 착지의 결과를 바퀴 안에서 기다린다(옛 길 — 손잡이 merger_land_async 0). 착지 종료 코드, 또는 lost 까닭(landStep의
// 끝남 까닭 · 못 읽음이 landMiss번 이어짐 · 시간 넘김 — landWait)
func landAwait(mach, cm, res string) (int, string) {
	end := time.Now().Add(time.Duration(landWait()) * time.Second)
	for miss := 0; ; time.Sleep(landPoll) {
		rc, lost, st := landStep(mach, cm, res)
		switch st {
		case stepDone:
			return rc, lost
		case stepMiss:
			if miss++; miss >= landMiss {
				return 0, lost
			}
		default:
			miss = 0
		}
		if time.Now().After(end) {
			return 0, "시간 넘김"
		}
	}
}

// landStep 결과: 끝남(종료 코드 또는 lost 까닭 — 시작 못 함·결과 없이 끝남) · 도는 중 · 못 읽음(까닭 — 이어지면 끊김)
const (
	stepDone = iota
	stepRun
	stepMiss
)

// landStep: 워커 착지 결과 파일을 짧은 hc exec로 한 번 읽는다 — 바퀴 안 기다림(landAwait)과 착지 중 바퀴(landfly.go flyTick)가 같은 판정
func landStep(mach, cm, res string) (int, string, int) {
	r, ok := landResult(mach, res)
	switch {
	case !ok:
		return 0, "닿지 않음", stepMiss
	case r != "":
		rc, lost := landParse(r)
		return rc, lost, stepDone
	}
	switch landLive(mach, cm) {
	case idIdle: // 터미널이 끝났는데 결과가 없다 — 그사이 적었을 수 있어 한 번 더
		if r, ok := landResult(mach, res); ok && r != "" {
			rc, lost := landParse(r)
			return rc, lost, stepDone
		}
		return 0, "결과 없이 끝남", stepDone
	case idUnknown: // 살아 있는지 못 읽음이 이어지면 결과 못 읽음과 같이 끊김(차례 lease가 두 번 넣기를 막는다)
		return 0, "살아 있음 모름", stepMiss
	}
	return 0, "", stepRun
}

// landParse: 결과 파일 — 「<종료>」(착지가 돌았다) 또는 「nostart <종료>」(시작 못 함 → lost)
func landParse(r string) (int, string) {
	if n, err := strconv.Atoi(r); err == nil {
		return n, ""
	}
	if r == "killed" {
		return 0, "워커 착지가 신호로 끊김(hc kill 등)"
	}
	if c, ok := strings.CutPrefix(r, "nostart "); ok {
		return 0, "워커가 착지를 시작 못 함(종료 " + c + ")"
	}
	if c, ok := strings.CutPrefix(r, "nocmd "); ok {
		return 0, lostNoCmd + "(" + c + ")"
	}
	return 0, "결과 꼴 모름: " + bcut(40, flat(r))
}

// landResult: 그 기계 결과 파일(없으면 빈 값). ok=false면 못 읽음(hc 실패·시간 넘김)
func landResult(mach, res string) (string, bool) {
	o, rc, e := boundedRun(40*time.Second, "hc", nil, "exec", "--on", mach, "--json", "--timeout", "30", "--", "sh", "-c", `cat "$1" 2>/dev/null; exit 0`, "_", res)
	x, err := hcjson.ParseExec([]byte(o), []byte(e), rc)
	if err != nil || x.Code != 0 || x.TimedOut {
		return "", false
	}
	return strings.TrimSpace(string(x.Stdout)), true
}

// landLogTail: 워커 착지 로그의 끝(256KB)을 병합기 착지 로그 뒤에 — judge·runTail이 실패 줄을 거기서 읽는다
func landLogTail(lf *os.File, mach, lg string) {
	o, rc, e := boundedRun(70*time.Second, "hc", nil, "exec", "--on", mach, "--json", "--timeout", "60", "--", "sh", "-c", `tail -c 262144 "$1"`, "_", lg)
	if x, err := hcjson.ParseExec([]byte(o), []byte(e), rc); err == nil {
		lf.Write(x.Stdout)
	}
	fmt.Fprintf(lf, "\nhc-lane merger: 워커 착지 로그 %s:%s\n", mach, lg)
}
