package main

// 그 완료가 아직 서 있는가(ht-submit-still-stands, 2026-11-28 — 레인이 완료 뒤 막힘을 보고하고 지휘가 선행을 바꾸고 레인이 주차했는데,
// 앞서 돌던 감사가 통과하자 대기열이 그 커밋을 제출했다): 통과 판정을 제출로 보내는 두 길(대기열이 제출 · 「착지하라」 깨우기)이 판정
// 파일을 두기 전 aDeliver에서 이 한 물음을 본다. 서 있지 않으면 판정은 deliver 그대로 두고(다시 서면 다음 바퀴에 이어 간다) 주인 지휘에 한 번.
// 마지막 막음은 hc-lane land(cmd/hc-lane/stands.go — 그 기계의 지금 사건·refs/park)

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"herdr-tools/internal/tri"
)

// standStates: 「그 완료」를 거두거나 세우는 레인 보고. 중간·정리됨·판정(감사 줄)·제출·착지(aLanded가 먼저 닫음)와 hc-fill이 그 레인
// 이름으로 남긴 막힘(다른 터미널 — runlast가 주소로 거른다)은 세지 않는다
var standStates = []string{"완료", "막힘", "주차", "기다림"}

// auStands: 이 차수(auLn·auPa·auPrun·auSha)의 완료가 아직 서 있나 — Yes · No(까닭) · Unknown(까닭).
// (가) 그 실행의 마지막 완료·막힘·주차가 이 sha의 완료 (나) 그 줄이 주차로 되돌아가지 않음 (다) 그 줄의 지금 선행이 그 줄 모드의 지금
// 규칙으로 다 풀림(쌓아 띄운 줄은 선행이 감사 통과로 병합 줄에 서 있으면 풀림 — stackPick) (라) 처리 안 된 사람 리뷰 막음 없음(phJudge).
// No면 셋째 값이 보류가 기다리는 것(hw — 아래 표, aWaitOf가 읽는다).
//
// 보류 까닭 → hw(차수 16칸, 바퀴마다 지금 값으로 — aGate). 대기열이 세워 둔 정상 기다림은 hwPred 하나뿐이다(상태 한 장 Lane.Wait —
// 「같은 단계 오래」를 올리지 않음). 지휘 알림(aHold — 막힘, 키 hf:<ID>:held)은 다른 쪽이 이미 보는 기다림(hwQuiet — pred·lane)에는 내지
// 않는다. 나머지는 사람 판단을 기다려 지금 그것을 보는 항목이 그대로 본다
//
//	까닭                              hw      정상 기다림  지휘 알림  보는 항목
//	선행 미착지, 선행 줄이 대기열에 있음  pred    예           안 함      선행 레인의 항목(대기열이 선행 착지 뒤 저절로 낸다)
//	선행 미착지, 선행 줄이 대기열에 없음  gone    아니오       한 번      lane-long(이 레인)
//	완료 뒤 막힘·주차 보고, 줄이 주차·대기  judge   아니오       한 번      단계 글이 막힘·주차(lane-escalated 등)·떠 있지 않은 줄
//	처리 안 된 사람 리뷰                 review  아니오       한 번      lane-long(이 레인)
//	완료 뒤 레인이 기다림 보고            lane    아니오       안 함      단계 글 「기다림: …」(lane-long) — 레인이 낸 기다림 사건
//	(보류 풀림 — held 깃발이 남은 줄)     none    아니오       —          지금처럼 「수거 기다림」
//
// held 깃발(16칸) = 보류를 누가 보고 있음 — 지휘에 알렸거나(그 바퀴 hw가 알림 한 번) 알림 안 함 기다림이었다. 알림 안 함에서 알림 한 번
// 까닭으로 바뀐 바퀴는 아직 안 알렸으니 그때 한 번 낸다(aGate가 바꾸기 전 hw로 가린다)
const (
	hwPred, hwGone, hwJudge, hwReview, hwLane, hwNone = "pred", "gone", "judge", "review", "lane", "none"
)

// hwQuiet <hw>: 지휘에 알리지 않는 보류인가 — 위 표 「지휘 알림」이 「안 함」인 줄(다른 쪽이 이미 본다). aHold가 이것만 본다
func hwQuiet(hw string) bool { return hw == hwPred || hw == hwLane }

func auStands() (tri.State, string, string) {
	l := auLast(standStates)
	if st := evF(l, evState); st == "기다림" { // 레인이 선행·차례를 기다린다고 말함 — 사람·지휘 판단이 아니라 기다림(ht-stage-who-acts)
		if !auWaitMet(evF(l, evMsg)) {
			return tri.No, "레인이 기다림을 보고했다(" + evF(l, evMsg) + ")", hwLane
		}
		l = auLast(standStates[:3]) // 기다린 선행이 다 들어갔다 — 그 기다림 앞 보고(완료·막힘·주차)로 본다(보류가 스스로 풀리게)
	}
	if st := evF(l, evState); st != "완료" || !auSameSha(auSha, evF(l, evSHA)) {
		return tri.No, "레인이 그 뒤 「" + st + " " + evF(l, evSHA) + "」를 보고했다", hwJudge
	}
	q := qrow(auLn)
	if q == nil {
		return tri.Yes, "", ""
	}
	if q.F(qState) == "wait" { // 떠 있는 줄의 14칸 parked는 주차 뒤 채택한 실행일 수 있다 — 주차 자체는 (가)의 사건으로 본다
		return tri.No, "줄이 주차·대기로 돌아갔다", hwJudge
	}
	if a := dash(q.F(qAfter)); a != "-" {
		switch ar := afterOK(auLn, q.F(qProj), a); {
		case ar == 2:
			return tri.Unknown, "선행 " + a + " 판정 못 함", ""
		case ar == 1 && rowMode(q) == mStacked && !stackRead():
			return tri.Unknown, "쌓아 띄운 선행 " + a + " 의 병합 줄을 읽지 못함", ""
		case ar == 1 && !(rowMode(q) == mStacked && stackKeep(q)):
			return tri.No, "선행 " + a + " 가 아직 안 들어갔다", predAlive(q.F(qProj), a)
		}
	}
	if h := phHeld(auLn); h != "" {
		return tri.No, h, hwReview
	}
	return tri.Yes, "", ""
}

// auLast <보고들>: 이 차수 실행(auLn·auPa·auPrun)의 마지막 보고 가운데 states에 든 것
func auLast(states []string) string {
	saved := EV
	EV = nil
	for _, e := range saved {
		if has(states, splitRow(e).F(evState)) {
			EV = append(EV, e)
		}
	}
	l := runlast(auLn, auPa, auPrun, "")
	EV = saved
	return l
}

// auWaitPredRe: 레인 기다림 글의 선행(감사·착지 절 3 「선행 <레인> 착지 — <누구 결정>」)
var auWaitPredRe = regexp.MustCompile(`선행 ([a-z0-9][a-z0-9_-]*(@[a-z0-9_-]+)?)`)

// auWaitMet <기다림 글>: 레인이 기다린다던 선행 — 줄의 --after와 글의 「선행 <레인>」 — 이 다 들어갔나(afterOK 0). 선행을 모르거나
// 판정 못 하면 거짓(지금처럼 보류)
func auWaitMet(msg string) bool {
	q := qrow(auLn)
	if q == nil {
		return false
	}
	var ps []string
	if a := dash(q.F(qAfter)); a != "-" {
		ps = words(a)
	}
	for _, m := range auWaitPredRe.FindAllStringSubmatch(msg, -1) {
		ps = append(ps, m[1])
	}
	return len(ps) > 0 && afterOK(auLn, q.F(qProj), strings.Join(uniq(ps), ",")) == 0
}

// predAlive <프로젝트> <선행 목록>: 선행 줄 가운데 하나라도 대기열에 있으면 hwPred(그 줄의 항목이 본다), 다 없으면 hwGone
// shortcut: 선행이 여럿이면 안 들어간 것을 가리지 않고 「하나라도 줄에 있음」 — 들어간 선행 줄이 남고 안 들어간 선행이 사라지면 가린다, 잦으면 선행마다 landingHit로
func predAlive(p, list string) string {
	for _, a := range words(list) {
		if n, _ := afterAt(a, p); qrow(n) != nil {
			return hwPred
		}
	}
	return hwGone
}

// stackRead: 바로 앞 afterOK가 fetch한 저장소(FR)의 병합 줄을 읽을 수 있나 — stackPick은 못 읽음도 거짓이라 모름을 먼저 가른다
// shortcut: 제출 기록(merge-queue-meta) 읽기 실패는 아직 「서 있지 않다」로 친다(다음 바퀴에 읽히면 냄), 잦으면 stackPick이 tri를 돌려주게
func stackRead() bool { _, ok := stackQueue(FR); return ok }

// stackKeep: stackPick 판정만(이번 띄움 전역 STACK·STREF는 그대로). 승인된 제출만 — 앞 레인 완료 커밋 표식(쌓는 때 「완료」)은 승인이 아니다
func stackKeep(q Row) bool {
	s, r := STACK, STREF
	defer func() { STACK, STREF = s, r }()
	return stackPickAt(q, false)
}

// phHeld <레인>: 그 레인 PR에 처리 안 된 사람 리뷰 막음이 있으면 그 이름(「사람 리뷰 반영 중」 등), 없거나 거울이 꺼졌으면 빈 값 — humanHold와 같은 판정
func phHeld(lane string) string {
	if !prHumanOn() {
		return ""
	}
	r := &prRun{}
	r.ents, _ = prLoad()
	e := r.entOf(lane)
	if e == nil || e.State != "open" {
		return ""
	}
	P := e.Repo + "#" + e.Num
	rows := readRows(phFile())
	T, _ := phOpen(rows, P)
	if T == "" {
		return ""
	}
	_, _, label := phJudge(rows, P, T, r.phFamily(e))
	return label
}

// aGate: aDeliver가 판정 파일을 두기 전 — 통과일 때만 묻는다(지적은 제출 길이 아니다). stop = 서 있지 않아 보류함, unk = 모름(파일은 두되
// 이 바퀴는 제출·깨우기 없이 다음 바퀴에 — 수거 기한 ack_max는 지금처럼 세어 끝없이 미루지 않는다)
func aGate() (unk, stop bool) {
	if auAv != "pass" {
		return false, false
	}
	switch s, why, kind := auStands(); s {
	case tri.No:
		said := inlist("held", dash(auAfl)) && !hwQuiet(flagVal(auAfl, "hw")) // 옛 꼴 held만(hw 없음)은 그때 알렸다
		aHwPut(kind)
		aHold(why, said)
		return false, true
	case tri.Unknown: // hw는 지난 바퀴 값 그대로 — 모름은 올리지도 가리지도 않는다
		fmt.Println("판정 보류 " + auAn + " → " + auLn + ": 완료가 아직 서 있는지 모른다(" + why + ") — 이 바퀴는 제출·깨우기 없이, 다음 바퀴에")
		return true, false
	case tri.Yes:
		if inlist("held", dash(auAfl)) || flagVal(auAfl, "hw") != "" { // 보류가 풀렸다 — held는 「보류를 누가 봤음」이라 남고 hw만 바꾼다
			aHwPut(hwNone)
		}
	}
	return false, false
}

// aHwPut <hw>: 이 차수 16칸 hw=를 지금 값으로(같으면 쓰지 않음 — 두 번째 실행에 줄을 다시 쓰지 않는다). 정상 기다림(pred — 옛 꼴 held만이면
// aWaitOf가 읽는 대로)에서 다른 값으로 바뀌는 바퀴는 그 시각을 hwe=<초>로 — 정상 기다림이 끝난 때(aWaitEnd, ht-stall-after-hold)
func aHwPut(v string) {
	old := flagVal(auAfl, "hw")
	if dry || old == v {
		return
	}
	if old == "" {
		old, _ = aWaitOf(arow(auAid))
	}
	auAfl = flagPut(auAfl, "hw", v)
	if old == hwPred && v != hwPred {
		auAfl = flagPut(auAfl, "hwe", strconv.FormatInt(nowUnix(), 10))
	}
	aupd(auAid, cv{atFlags, auAfl})
}

// aWaitEnd <차수 줄>: 그 차수의 정상 기다림이 끝난 시각(16칸 hwe=, 유닉스 초 글) — 없으면 빈 값. 완료 뒤 멈춤 시계(stallTick)는 정상
// 기다림이었던 구간을 세지 않고 이때부터 센다(보류한 동안은 차수가 열려 있어 건너뛰고, 풀린 뒤 완료 시각부터 세면 보류 구간이 통째로 든다)
func aWaitEnd(r Row) string { return flagVal(dash(r.F(atFlags)), "hwe") }

// aWaitOf <차수 줄>: 그 차수가 감사 통과를 보류해 기다리는 것(hw)과 지금 선행(그 줄 4칸 — 지휘가 edit --after로 바꾸면 바퀴를 기다리지
// 않고 새 값). deliver·pass가 아니거나 보류가 아니면(hw 없음·none) 빈 값. 이 판 전에 보류한 옛 꼴(held만, hw 없음)은 첫 바퀴가 hw를 적을
// 때까지 지금 선행이 있으면 pred, 없으면 judge. 선행이 없어졌으면(지휘가 뺌) pred가 아니다 — 다음 바퀴가 다시 본다
func aWaitOf(x Row) (kind, pred string) {
	if x.NF() < atNF || x.F(atState) != "deliver" || x.F(atVerdict) != "pass" {
		return "", ""
	}
	fl := dash(x.F(atFlags))
	switch kind = flagVal(fl, "hw"); {
	case kind == hwNone, kind == "" && !inlist("held", fl):
		return "", ""
	}
	pred = "-"
	if q := qrow(x.F(atLane)); q != nil {
		pred = dash(q.F(qAfter))
	}
	if kind == "" {
		kind = hwPred
	}
	if (kind == hwPred || kind == hwGone) && pred == "-" {
		kind = hwJudge
	}
	return kind, pred
}

// alast <레인>: 그 레인의 마지막 감사 차수 줄(칸 수가 모자란 옛 꼴이면 NF < atNF), 없으면 nil — anote·상태 한 장이 읽는다
func alast(n string) Row {
	var last Row
	for _, x := range readRows(DATA + "/audit.tsv") {
		if x.NF() >= atNF && x.F(atLane) == n || x.NF() >= atoState && x.NF() < atNF && x.F(atoLane) == n {
			last = x
		}
	}
	return last
}

// anote <레인>: ls 비고의 자동 감사 상태(그 레인의 마지막 감사 차수)
func anote(n string) string { return anoteRow(n, qrow(n)) }

// anoteRow <레인> <대기열 줄>: anote — 이미 읽은 줄로(ls·status·state가 줄마다 대기열을 다시 읽지 않게). 마지막 차수가 지금 실행 것이
// 아니면(aOldRun) 차수가 없는 것과 같다
func anoteRow(n string, q Row) string {
	fin := conf("audit_final")
	if _, ok := readFile(DATA + "/audit.tsv"); !ok {
		return "" // 셸 판: awk가 파일을 못 열면 빈 글
	}
	var id, r, s, f, v, fl string
	x := alast(n)
	if aOldRun(q, x) {
		x = nil
	}
	g := x != nil
	if g && x.NF() >= atNF {
		id, r, s, f, v, fl = x.F(atID), x.F(atRound), x.F(atState), x.F(atFixes), x.F(atVerdict), x.F(atFlags)
	} else if g {
		r, f, s = x.F(atoRound), x.F(atoFixes), "old"
	}
	switch {
	case !g:
		return "자동 감사(완료 기다림)"
	case s == "opening" || s == "queued":
		if q := qrow("audit-" + id); q != nil && q.F(qState) == "wait" { // 감사 줄이 아직 안 떴다
			if m := aseatMin("audit-" + id); m >= 0 {
				return "감사 대기(자리 없음 " + strconv.FormatInt(m, 10) + "분)"
			}
			return "감사 대기(" + r + "번째)"
		}
		return "감사 중(" + r + "번째)"
	case s == "deliver":
		if v == "pass" {
			return "감사 통과 — " + aWaitNote(aWaitOf(x)) // 대기열이 보류한 통과는 무엇을 기다리는지
		}
		return "감사 지적 " + f + "번째 — 수거 기다림"
	case s == "taken":
		if v == "pass" && inlist("asubok", fl) {
			return asubAud
		}
		if v == "pass" {
			if fin != "" {
				return "감사 통과 받음(최종 대기)"
			}
			return "감사 통과 받음"
		}
		return "감사 지적 " + f + "번째"
	case s == "superseded":
		return "새 완료 — 다음 감사 기다림"
	case s == "nosha" || s == "escalate:nosha":
		return "지휘로 넘김(완료 sha 없음)"
	case s == "coord" || strings.HasPrefix(s, "escalate:"):
		return "지휘로 넘김"
	}
	return "옛 감사 기록"
}

// aOldRun <대기열 줄> <마지막 차수>: 그 차수가 지금 줄의 실행 것이 아닌가 — 반송 뒤 같은 이름으로 다시 띄운 새 실행이 일하는 동안 옛 실행의
// 「감사 통과 — 대기열이 제출함」이 단계로 남았다(11-30 ht-status-one-stage). 반송됨 대기 줄(새 실행이 아직 안 뜸)은 옛 실행 것, 떠 있는 줄은
// 확정한 실행 키(try.tsv)가 차수의 부모 실행과 다를 때. 실행 키가 아직 확정 전이면 줄 접수 뒤 마지막 반송을 같은 이름으로 다시 띄웠을 때만
// (그 실행은 새 실행이다 — 감사 낮음 1), 실행 칸 없는 옛 차수는 그대로
func aOldRun(q, x Row) bool {
	switch {
	case q == nil || x == nil || x.NF() < atNF:
		return false
	case q.F(qState) == "wait":
		return rowMode(q) == mBounced
	case q.F(qState) != "up" || !auRunKeyRe.MatchString(x.F(atRun)):
		return false
	}
	if run := attemptRun(q.F(qName), q.F(qAddr)); run != "" {
		return x.F(atRun) != run
	}
	s, ok := sinceOf(q)
	b, ok2 := bnLast(bnLedger(readRows(DATA+"/reland.tsv")), q.F(qName), int64(num(s)))
	return ok && ok2 && b.What == "다시 띄움"
}

// aWaitNote: 보류한 통과의 단계 글 꼬리(「감사 통과 — 」 뒤)
func aWaitNote(kind, pred string) string {
	switch kind {
	case hwPred:
		return "선행 " + pred + " 착지 기다림"
	case hwGone:
		return "선행 " + pred + " 착지 기다림(선행이 대기열에 없음)"
	case hwReview:
		return "사람 리뷰 처리 기다림"
	case hwJudge:
		return "보류(지휘 판단 기다림)"
	case hwLane:
		return "레인 기다림"
	}
	return "수거 기다림"
}

// aHeldEnd: 보류(held)한 차수의 부모 실행이 끝났다(주차한 레인을 닫음 등) — 보류할 때 지휘에 알렸거나 알림 안 함 기다림(hwQuiet — 다른
// 쪽이 봄)이었으니 알리지 않고 superseded
func aHeldEnd() bool {
	if !inlist("held", dash(auAfl)) {
		return false
	}
	aupd(auAid, cv{atState, "superseded"})
	fmt.Println("판정 취소 " + auAn + ": 보류한 통과의 부모 실행(" + auPrun + ")이 끝났다 — 보류 때 지휘에 알림, 새 실행의 완료로 새 차수")
	return true
}

// aHold <까닭> <이미 알렸나>: 서 있지 않은 통과 — 판정 파일을 두지 않고(제출·깨우기 없음) 차수 16칸 held. 지휘 알림(키 hf:<ID>:held)은
// 지금 hw가 알림 안 함(hwQuiet)이 아니고 아직 안 알렸을 때 한 번 — 실패하면 held를 내려 다음 바퀴에 다시. 끝난 감사 터미널은 지금처럼
// 닫는다(주차한 레인의 hc-lane clean이 그 터미널에 막히지 않게)
func aHold(why string, said bool) {
	held := inlist("held", dash(auAfl))
	if !held || dry { // 보류 중 바퀴마다 같은 줄을 쌓지 않는다
		fmt.Println("판정 보류 " + auAn + " → " + auLn + ": 완료(" + head(auSha, 8) + ")가 서 있지 않다 — " + why + ". 제출·착지 깨우기 안 함")
	}
	if dry {
		return
	}
	ok := said || hwQuiet(flagVal(auAfl, "hw")) || aesc(auLn, qown(auLn), fmt.Sprintf("%s 감사 %s번째 통과(%s, %s)를 제출하지 않았다 — %s. 판정은 그 줄에 남는다: 같은 커밋 완료를 다시 보고하거나 선행이 들어가거나 사람 리뷰가 처리되면 다음 바퀴에 이어 낸다",
		auLn, auRnd, auAn, head(auSha, 8), strings.TrimSuffix(why, ".")), "hf:"+auAid+":held") == 0
	if ok != held {
		if ok {
			auAfl = addFlag(auAfl, "held")
		} else {
			auAfl = dash(strings.Join(slices.DeleteFunc(words(auAfl), func(x string) bool { return x == "held" }), ","))
		}
		aupd(auAid, cv{atFlags, auAfl})
	}
	aCloseDelivered()
}
