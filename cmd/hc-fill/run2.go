package main

// run 한 바퀴 뒷부분: 쓰기 소유 맞추기·대기 줄 띄우기·먼저 띄움 — 셸 판 bin/hc-fill 「run: 한 바퀴」

import (
	"fmt"
	"os"
	"strings"
	"time"
)

func launchRows() {
	ov := conf("overlap")
	if ov == "" {
		ov = "block"
	}
	switch ov {
	case "warn", "block", "off":
	default:
		say("알림: 설정 overlap은 warn|block|off다, block으로: %s", ov)
		ov = "block"
	}
	OVM, OWN, OVWAIT, OVQ, WAITOK = ov, nil, nil, nil, map[string]bool{}
	LOADS, MWHY, REPOCK, AUTHCK = map[string]mLoad{}, map[string]string{}, map[string]repoCk{}, map[string]string{} // 부하(loadsteer.go)·읽기·원격 로그인 점검(cordon.go) — actTick이 같은 호출로 읽은 기계부터 채운다
	PROBE = nil                                                                                                     // 점검 항목(cordonprobe.go)
	tickMark("owners")
	syncOwners()
	tickMark("load")
	loadTick()
	tickMark("cordon")
	cordonTick() // 저장소 읽기 점검·격리 — 띄우기 전(cordon.go)
	sysTick()    // 모든 기계의 기계 수치(2분마다, sysm.go — 웹 상황판)
	tickMark("upstream")
	upstreamTick() // 판이 바뀐 기계에 실물 점검 한 대씩(upstream.go — 조각의 probe upstream 줄)
	NDOLD, NDNOW = readLines(DATA+"/need.tsv"), nil
	ELIST, UPNOW, ECAPHIT, ECAPM, PINNOW, TURNNOW = "", "", false, "", nil, nil
	SEENOFF = nil
	for _, r := range readRows(DATA + "/seen.tsv") {
		if r.F(snMach) != "" && r.F(snMach) != LOCAL && !connHas(r.F(snMach)) {
			SEENOFF = append(SEENOFF, Row{r.F(snMach), r.F(snName), r.F(snAddr)})
		}
	}
	if !dry {
		if err := writeAtomic(DATA+"/seen.tsv", seenText()); err != nil {
			fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
		}
	}
	snap := tableSnap() // 띄우기(revive·launch) 전의 표 — 바퀴 끝 watchOwners가 「표에 없음」을 이것으로 본다
	tickMark("rowend")
	rowEndTick() // 줄의 끝 칸(rowend.go) — 사건·회신·반송 끝(syncOwners의 bounceEndTick) 뒤, 띄우기 전(표를 「없음」의 근거로 쓸 수 있는 동안)
	sentCloseTick()
	bundleTick() // 번들 하위 레인이 모두 착지하면 최종 통합 레인 bundle-<이름> 자동 투입(bundle.go)
	tickMark("revive")
	lanePoolTick()   // 풀 소진(429)으로 error에 멈춘 쓰기 레인 — 그 풀 건너뜀, 같은 작업 트리에 다음 프로필로(lanepool.go)
	reviveAutoTick() // 다시 닿은 기계의 꺼져 죽은 줄을 같은 작업 트리에서 이어 띄움(revive.go) — 표를 믿을 수 있는 동안, 빈 자리 띄우기 앞
	tickMark("launch")
	LSSNAP = false // 이제 띄운다 — 새 주소는 표에 없으니 pget이 다시 hc get으로 본다
	for _, r := range ROWS {
		waitRow(r)
	}
	tickMark("early")
	earlyRows()
	if !dry {
		for _, w := range []struct {
			f string
			d string
		}{{"overlap.tsv", rowsText(OVWAIT)}, {"need.tsv", strings.Join(NDNOW, "")}} {
			if err := writeAtomic(DATA+"/"+w.f, w.d); err != nil {
				fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
			}
		}
		pinSave(time.Now())
		turnSave()
	}
	loadEnd(time.Now())
	webKick() // 웹 상황판이 이 기계에 안 떠 있으면 지킴이로(web.go)
	tickMark("ownfinish")
	ownFinish()
	tickMark("watchown")
	if !dry {
		watchOwners(snap)
	}
	tickMark("after")
	afterTick()
	tickMark("idle")
	idleTick()
	deployAutoTick(time.Now())
	tickMark("gc")
	gcTick()
}

// chainFill <대기열 줄>: 기다림 사슬 QEDGES(레인 → 「,선행,」)와 이어 붙인 이름 THENMAP(--then 이름 → 품은 줄). 감사 줄은 뺀다
func chainFill(rows []Row) {
	QEDGES, THENMAP = nil, nil
	for _, r := range rows {
		if r.NF() == 0 || strings.HasPrefix(r.F(qAudit), "audit=") {
			continue
		}
		QEDGES = append(QEDGES, Row{r.F(qName), "," + r.F(qAfter) + ","})
		for _, n := range thenNames(r.F(qBrief)) {
			if strings.TrimSpace(n) != "" {
				THENMAP = append(THENMAP, Row{n, r.F(qName)})
			}
		}
	}
}

// syncOwners: 쓰기 소유 실행 기록(OREC) 채움·지움·입양, 기다림 사슬(QEDGES·THENMAP), 소유 키(OWN)
func syncOwners() {
	bounceEndTick() // 반송의 끝(bounce.go) — 아래 쓰기 소유 풂·띄우기가 같은 바퀴에 그 장부를 읽는다
	rows := qRows()
	rmAt := ownRmTimes()
	notAudit := func(r Row) bool { return !strings.HasPrefix(r.F(qAudit), "audit=") }
	if OSEED { // own.tsv가 없거나 옛 꼴이면 대기열 쓰기 up 줄 주소와 끊긴 기계에 남긴 주소
		for _, r := range rows {
			if (r.F(qState) != "up" && r.F(qState) != "wait") || !notAudit(r) || r.F(qName) == "" {
				continue
			}
			qn, qp, qb, qa, qst, qm, qad, qsk, qad0, qo := r.F(qName), r.F(qProj), r.F(qBrief), r.F(qAfter), r.F(qState), r.F(qMach), r.F(qAddr), r.F(qStuck), r.F(qAdded), dash(r.F(qOverlap))
			if qst == "up" && qad != "-" {
				ownAdd(qn, qp, qm, qad, utcOf(qad0), qb, qa, qo)
			}
			if qsk != "-" {
				for _, e := range words(qsk) {
					m, a, _ := strings.Cut(e, "=")
					if m != LOCAL && !connHas(m) {
						ownAdd(qn, qp, m, a, utcOf(qad0), qb, qa, qo)
					}
				}
			}
		}
	}
	// 지움
	for _, o := range append([]Row(nil), OREC...) {
		rn, rp, rm, ra, rs := o.F(owLane), o.F(owProj), o.F(owMach), o.F(owAddr), o.F(owStart)
		if rn == "" {
			continue
		}
		if rm != LOCAL && !connHas(rm) {
			if OVM != "off" {
				say("겹침: %s @%s 연결 안 됨 — 끝났는지 몰라 쓰기 소유 유지", rn, rm)
			}
			continue
		}
		if ownPending(rn, rm, ra) {
			continue
		}
		if ownBounceOver(rn, rs) { // 그 실행 뒤 반송이 끝남 — 실행이 살아 있어도(bounceEndTick이 알림)
			ownRel(rn, ra)
			continue
		}
		if ownRmGone(rn, rp, rs, rows, rmAt) { // 지휘가 대기열에서 뺌 — 살아 있는 실행에 한 줄(풀면 기록이 없어 한 번)
			say("겹침: %s 대기열에서 빠짐(rm) — 쓰기 소유 풂", rn)
			if lalive(ra, rn) && !dry {
				t, found, gerr := hcGet(ra)
				auSendTo(ra, "hc-fill: "+rn+" 는 대기열에서 빠졌다(hc-fill rm) — 다시 내지 마라(고치던 것은 멈추고, 작업 트리가 남았으면 정리 절차만)", t, found, gerr)
			}
			ownRel(rn, ra)
			continue
		}
		if lalive(ra, rn) {
			if !ownDone(rn, ra, rs) {
				continue
			}
		} else {
			switch mqueued(rp, rn) {
			case 0:
				if OVM != "off" {
					say("겹침: %s 병합기 큐에 제출됨 — 들어가기 전이라 쓰기 소유 유지", rn)
				}
				continue
			case 2:
				if OVM != "off" {
					say("겹침: %s 병합기 큐를 못 읽음 — 들어갔는지 몰라 쓰기 소유 유지", rn)
				}
				continue
			}
		}
		ownRel(rn, ra)
	}
	// 입양: 대기열 쓰기 줄과 같은 이름의 살아 있는 터미널(기록이 없고 그 줄을 넣은 뒤 착지 전인 것)
	for _, r := range rows {
		st := r.F(qState)
		if (st != "up" && st != "wait" && st != "sent") || !notAudit(r) || r.F(qName) == "" {
			continue
		}
		qn, qp, qb, qa, qad0, qo := r.F(qName), r.F(qProj), r.F(qBrief), r.F(qAfter), r.F(qAdded), dash(r.F(qOverlap))
		for _, t := range TERMS {
			if t.Name != qn {
				continue
			}
			if LKIND[t.Addr+"\t"+qn] {
				continue
			}
			rec := false
			for _, o := range OREC {
				if o.F(owLane) == qn && o.F(owAddr) == t.Addr {
					rec = true
				}
			}
			if rec {
				continue
			}
			xs := utcOf(qad0)
			if ownDone(qn, t.Addr, xs) {
				continue
			}
			ownAdd(qn, qp, t.M, t.Addr, xs, qb, qa, qo)
		}
	}
	chainFill(rows) // 바퀴 앞(감사 단계 전)에도 채웠다 — 그 사이 다시 맞춤·PR 단계가 줄을 더했을 수 있어 다시
	okey := false
	if OVM != "off" {
		for _, r := range ROWS {
			if r.F(qState) == "wait" && notAudit(r) && r.F(qOverlap) != "overlap-ok" && r.F(qOverlap) != "solo" {
				okey = true
			}
		}
	}
	ACT, ACTPARK = nil, nil
	if okey {
		actTick(rows) // 실제 변경(키 A) — 못 읽은 레인은 지시문 키만
		for _, o := range append([]Row(nil), OREC...) {
			if o.F(owLane) == "" {
				continue
			}
			for _, k := range append(lkeys(o.F(owProj), o.F(owBrief)), actKeys(o.F(owProj), o.F(owLane))...) {
				OWN = append(OWN, Row{o.F(owProj), o.F(owLane), k.F(kyKind), k.F(kyKey)})
			}
		}
	}
}

// curRid <이름>: 지금 대기열 그 줄의 줄 ID(17칸)
func curRid(n string) string {
	if r := qrow(n); r != nil {
		return r.F(qRID)
	}
	return ""
}

func stuckAlive(sa string) bool {
	out, _ := run("hc", "get", sa, "--json")
	vs, ok := decodeAll(out)
	if !ok || len(vs) == 0 {
		return false
	}
	_, isObj := jget(vs[len(vs)-1], "status").(map[string]any)
	return isObj
}

// waitGate <대기 줄>: 채택·띄우기 앞 선행 가드 — 막혔으면 알리고 그 까닭(빈 값 = 지나감). 지나가는 길에 띄울 능력(NEED)·무게(LIGHT)를 채운다
func waitGate(r Row) string {
	name, brief, reply, em, ak, rid := r.F(qName), r.F(qBrief), r.F(qReply), rowMode(r), r.F(qAudit), r.F(qRID)
	if _, rr, ok := replyOf(dash(reply)); ok && lget(rr).F(ldState) != "open" {
		say("건너뜀 %s: 받은편지 요청 %s 결과가 이미 고정됐다", name, rr)
		return "받은편지 요청 결과 고정"
	}
	for _, a := range readRows(AT) {
		if a.NF() >= atNF && a.F(atLane) == name && !auditTerm[a.F(atState)] {
			say("건너뜀 %s: 감사 %s 넘기기 중 — 끝난 뒤에", name, a.F(atID))
			return "감사 " + a.F(atID) + " 넘기기 중"
		}
	}
	if em == mBounced && bounceHold(r) { // 반송이 끝났거나 다시 낸 제출이 병합기에 있으면 옛 실행을 닫지도 띄우지도 않는다(bounce.go)
		return "반송 정리 중"
	}
	NEED = ""
	LIGHT, LIGHTWHY = false, ""
	if !strings.HasPrefix(dash(ak), "audit=") {
		NEED = needs(brief)
		LIGHT, LIGHTWHY = laneWeight(r) // 감사 줄은 그 레인의 기계에(무게를 안 본다)
	}
	if tryOldBusy(name, rid) {
		hold(name, true)
		say("옛 실행 정리 기다림 %s", name)
		return "옛 실행 정리 기다림"
	}
	return ""
}

// waitRow: 대기열 줄 하나(셸 판 run 고리 본문)
func waitRow(r Row) {
	name, prj, brief, after, only, state := r.F(qName), r.F(qProj), r.F(qBrief), r.F(qAfter), r.F(qOnly), r.F(qState)
	reply, owner, em, ak, ovk, rid := r.F(qReply), r.F(qOwner), rowMode(r), r.F(qAudit), r.F(qOverlap), r.F(qRID)
	RID, proj, stuck = rid, prj, r.F(qStuck)
	defer relaunchClear() // 이 줄에 채운 출처·절·쌓음 환경을 어느 반환 길에서도 다음 줄에 넘기지 않는다(relaunch.go)
	// 상태가 안 잡혀 남긴 터미널이 살아났으면 같은 레인이 둘 돈다: 알리고 그 레인은 더 띄우지 않는다(지휘가 정리). 사라진 남김은 거둔다.
	// 대기 줄의 유일한 남김이 이 레인의 유일한 실행으로 살아났으면(sole) 선행 가드를 지나는 한 떠 있음으로 채택한다(stuck.go)
	dupr, sok := false, true
	var sole *Term
	if stuck != "-" {
		if stuck, dupr, sole, sok = stuckSweep(r); !sok {
			return
		}
	}
	if state != "wait" {
		return
	}
	if sole != nil {
		if why := waitGate(r); why != "" {
			stuckDup(name, sole.Addr, " 채택 못 함 — "+why+".")
			dupr = true
		} else if em == mParked && (EVBAD || has(EV, "모름 "+sole.M) || pget(sole.Addr) != pLive || runlast(name, sole.Addr, PRUN, "주차") != "") {
			// 주차 줄은 방금 --resume으로 띄워 아직 주차를 적지 않은 실행만 채택한다(parkCandidate와 같은 판정)
			stuckDup(name, sole.Addr, " 채택 못 함 — 주차 줄의 이어 띄운 실행인지 확인 못 함.")
			dupr = true
		}
	}
	if dupr {
		rejHeld(name, prj, dash(owner), dash(reply)) // 임대가 풀렸거나 바뀌었으면 묵은 거절 기록도 정리
		say("건너뜀 %s: 중복 위험이라 더 띄우지 않음", name)
		return
	}
	if sole != nil {
		stuckAdopt(r, sole)
		return
	}
	if waitGate(r) != "" {
		return
	}
	var live *Term
	parkbusy := "" // 주차 줄인데 같은 이름 터미널을 못 닫은 까닭 — 띄우지 않는다(hc-lane --resume이 「같은 이름」으로 거절)
	for i := range TERMS {
		t := &TERMS[i]
		if t.Name != name || t.Addr == "" || inlist(t.M+"="+t.Addr, stuck) {
			continue
		}
		if strings.HasPrefix(dash(ak), "audit=") && (t.Status == "done" || t.Status == "idle") {
			continue
		}
		// 감사 줄은 폴더를 안 본다: hc-lane --read가 HEAD의 버리는 사본(<작업 임시 뿌리>/<6글자>/rc)에서 띄워 cwd가 프로젝트 밖이고,
		// 이름 audit-<차수 ID>는 도구가 차수마다 새로 짓는다(docs/hc-lane/read.md)
		if !has(LANEADDR, t.Addr) || !strings.HasPrefix(dash(ak), "audit=") && !inproj(prj, t.M, t.Cwd) {
			say("알림 %s: 같은 이름 터미널 %s 는 hc-lane 레인(%s 폴더)이 아니라 채택하지 않음", name, t.Addr, prj)
			continue
		}
		switch k, why := takeover(name, rid, em, t); k { // 주차·반송 줄은 그 출처의 끝 보고로 끝낸 옛 실행을 닫고 띄운다(relaunch.go)
		case 1:
			continue
		case 2:
			parkbusy = why
			continue
		}
		live = t
		break
	}
	if live != nil {
		adopt(name, rid, dash(reply), live)
		return
	}
	if parkbusy != "" {
		hold(name, true)
		say("주차 정리 기다림 %s: %s", name, parkbusy)
		return
	}
	if tryUnsure(name, rid) {
		return
	}
	if ndBlock(name, only, dash(owner), prj) {
		return
	}
	for _, s := range SEENOFF {
		if s.F(snName) == name {
			say("건너뜀 %s: 끊긴 기계 %s에 지난 바퀴 같은 이름 터미널(%s)이 있었다 — 끝났는지 몰라 띄우지 않음(다시 붙으면 본다)", name, s.F(snMach), s.F(snAddr))
			return
		}
	}
	STACK, STREF = "", ""
	if after != "-" {
		ar := afterOK(name, prj, after)
		if ar == 0 || ar == 1 && stackPick(r) { // 쌓아 띄움이면 이어 띄운다(stack.go)
			TURNNOW = append(TURNNOW, Row{name, rid}) // 띄울 차례 — advise·치우침이 이 판정만 본다(turn.go)
		} else {
			if ar == 1 && em.Src == srcNew && dash(em.Early) == "-" {
				ELIST += "," + name + "=" + bundleBase(name, bBranch) // 번들 하위 레인은 선행이 번들 브랜치에 든다
			}
			hold(name, ar == 1) // 판정 못 함(2)은 기다려도 안 풀릴 수 있다 — 놀고 있음 알림에 남긴다
			return
		}
	}
	if why, b := briefBad(brief); b {
		say("실패 %s: 지시문을 읽지 못함(%s): %s", name, why, brief)
		return
	}
	// 쌓아 띄움도 선행 제출 커밋 위에서 시작한다 — 자기 선행 사슬 겹침은 먼저 띄움과 같이 막지 않는다. 겹침으로 막는 앞 레인도 같은 판정으로
	// 쌓을 수 있으면 그 위에(OVSTACK — stack.go stackOverlap)
	OVONPRED, OVSTACK = STACK != "", true
	ok := snap(name, brief) && ovlCheck(name, prj, SB, after, dash(ak), dash(ovk), only)
	OVONPRED, OVSTACK = false, false
	if !ok {
		return
	}
	after = stackAfter(after) // 겹침으로 쌓은 앞 레인은 선행 자리에(쓰기 소유 기록 PAFT·대기열 4칸 — stackSave)
	if curRid(name) != rid {
		say("건너뜀 %s: 대기열 줄이 바뀌었다(rm·다시 add) — 다음 바퀴에", name)
		return
	}
	RSRC, RSEC = srcNew, ""
	switch em {
	case mParked:
		RSRC, RSEC = srcPark, resumeSec(name, after, bundleBase(name, bBranch))
	case mBounced: // 반송 다시 띄움(bounce.go) — 절이 없으면 띄우지 않는다(반송 커밋을 모르는 채 본 작업을 처음부터 하게 된다)
		if RSEC = bounceSec(name); RSEC == "" {
			say("실패 %s: 반송 절을 읽지 못함: %s", name, bounceFile(name))
			return
		}
		RSRC = srcBounce
	}
	if STACK != "" { // 쌓아 띄움 절이 먼저 띄움 절 자리에 — 주차 이어 가기 절(origin/<기본> rebase)은 대신한다
		ESEC = stackSec(name, em, bBranch)
		if RSRC == srcPark {
			RSEC = ""
		}
	}
	AK, PAFT, PSOLO, PRIO, PADDED = dash(ak), after, dash(ovk), r.F(qPrio), r.F(qAdded)
	place(name, prj, SB, only, dash(reply), dash(owner), "")
	relaunchClear()
	if placed || GOTADDR {
		ovlPlaced(name, prj, SB, after, dash(ak))
	}
	if !placed && !bad {
		hold(name, true) // 빈 자리가 있는데도 못 놓음 = 기계 조건(기계 제한·가벼운 일만·능력·부하) — 기다리면 풀림
		say("자리 없음 %s: 대기", name)
		if ONLYFULL != "" && !GOTADDR {
			PINNOW = append(PINNOW, Row{name, rid, "", ONLYFULL})
		}
	}
}

// adopt: 같은 이름이 살아 있으면(지휘가 손으로 띄웠거나 지난 바퀴의 것) 다시 띄우지 않고 떠 있음으로 표시
func adopt(name, rid, reply string, t *Term) {
	say("이미 떠 있음 %s: %s — 떠 있음으로 표시", name, t.Addr)
	if dry {
		return
	}
	tg, got := tryget(name, rid, t.M)
	te, tu := "", ""
	if got {
		te, tu, _ = strings.Cut(tg, "\t")
		if te == "-" {
			te = ""
		}
		if tu == "-" {
			tu = ""
		}
	} else if _, _, isReq := replyOf(reply); reply != "-" && !isReq {
		if oldReport(t.M, name) != 0 {
			say("건너뜀 %s: %s 의 옛 보고를 비켜 두지 못했다", name, t.M)
			return
		}
	}
	if pget(t.Addr) != pLive {
		PRUN = "-"
	}
	bindRun(name, rid, t.M, t.Addr, PRUN, te, tu)
	if got {
		e, u := te, tu
		if e == "" {
			e = "아님"
		}
		if u == "" {
			u = "아님"
		}
		say("이미 떠 있음 %s: 띄운 뒤 멈춘 이번 시도 — 시도 기록대로(먼저 %s·감사 %s)", name, e, u)
	}
}

// earlyRows: 띄울 수 있는 것을 다 띄우고도 자리가 남으면 선행에만 묶인 레인을 같은 차례로(설정 early·early_wait)
func earlyRows() {
	ECAP = conf("early")
	ew := conf("early_wait")
	if ew == "" {
		ew = "5"
	}
	if isDigits(ew) {
		ew = fmt.Sprint(atoi10(ew))
	}
	if ECAP != "" && !isDigits(ECAP) {
		say("알림: 설정 early는 개수(숫자)다, 먼저 띄움 끔: %s", ECAP)
		ECAP = "0"
	}
	if !isDigits(ew) || ew == "0" {
		say("알림: 설정 early_wait는 1 이상 시간(숫자)이다, 5로: %s", ew)
		ew = "5"
	}
	EWAIT = atoi10(ew)
	var echain []Row // 이번 바퀴에 선행 예약과 겹친 채 먼저 띄운 줄 「레인 줄ID 앞레인 키」(ls 비고)
	defer func() { earlyChainSave(ROWS, echain) }()
	if ELIST == "" || ECAP == "0" {
		return
	}
	elive := 0
	for _, r := range ROWS {
		if r.F(qState) == "up" && rowMode(r) == mEarly && lalive(r.F(qAddr), r.F(qName)) {
			elive++
		}
	}
	for _, r := range ROWS {
		name, prj, brief, after, only := r.F(qName), r.F(qProj), r.F(qBrief), r.F(qAfter), r.F(qOnly)
		reply, owner, ak, ovk, rid := r.F(qReply), r.F(qOwner), r.F(qAudit), r.F(qOverlap), r.F(qRID)
		RID, proj, stuck = rid, prj, r.F(qStuck)
		eb := ""
		for _, e := range strings.Split(ELIST, ",") {
			if v, ok := strings.CutPrefix(e, name+"="); ok {
				eb = v
			}
		}
		if eb == "" {
			continue
		}
		if curRid(name) != rid {
			say("먼저 띄움 건너뜀 %s: 대기열 줄이 바뀌었다(rm·다시 add)", name)
			continue
		}
		wq := ""
		for _, a := range words(after) {
			ra, st := a, ""
			inRows := false
			for _, x := range ROWS {
				if x.F(qName) == a {
					inRows = true
				}
			}
			if !inRows {
				ra = tmap(a)
			}
			if inlist(ra, UPNOW) {
				continue
			}
			for _, x := range ROWS {
				if x.F(qName) == ra {
					st = x.F(qState)
					break
				}
			}
			if st == "wait" {
				if wq != "" {
					wq += ","
				}
				wq += a
			}
		}
		if wq != "" {
			say("먼저 띄움 건너뜀 %s: 선행 %s 가 대기열에서 아직 안 떴다(그 선행이 자리를 먼저)", name, wq)
			continue
		}
		if ECAP != "" && elive >= atoi10(ECAP) {
			if !ECAPHIT {
				say("먼저 띄움 상한 %s개(살아 있는 것 %d) — 나머지는 대기", ECAP, elive)
			}
			ECAPHIT, ECAPM = true, ECAPM+","+only
			continue
		}
		TURNNOW = append(TURNNOW, Row{name, rid, "먼저"}) // 먼저 띄울 차례 — 선행이 아직이어도 이 바퀴가 띄운다(turn.go)
		if why, b := briefBad(brief); b {
			say("실패 %s: 지시문을 읽지 못함(%s): %s", name, why, brief)
			continue
		}
		OVONPRED, OVCHAIN = true, nil
		ok := snap(name, brief) && ovlCheck(name, prj, SB, after, dash(ak), dash(ovk), only)
		OVONPRED = false
		if !ok {
			continue
		}
		ESEC = earlySec(after, eb)
		NEED = ""
		LIGHT, LIGHTWHY = false, ""
		if !strings.HasPrefix(dash(ak), "audit=") {
			NEED = needs(SB)
			LIGHT, LIGHTWHY = laneWeight(r.Set(qBrief, SB))
		}
		AK, PAFT, PSOLO, PRIO, PADDED = dash(ak), after, dash(ovk), r.F(qPrio), r.F(qAdded)
		place(name, prj, SB, only, dash(reply), dash(owner), after)
		relaunchClear()
		if placed || GOTADDR {
			ovlPlaced(name, prj, SB, after, dash(ak))
		}
		if placed {
			elive++
			for _, c := range OVCHAIN {
				echain = append(echain, Row{name, rid, c.F(ovLane), c.F(ovKeys)})
			}
		}
	}
}
