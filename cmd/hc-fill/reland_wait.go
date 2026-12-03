package main

// 반송의 사실 모으기(ht-bounce-state — 읽기만): 바퀴가 열린 반송마다 사실을 모아 사건 하나를 고른다(bnSee). 전이·조치는 bounce_state.go 표와
// bounce.go bnApply. 사건 차례(앞이 이긴다): 다시 반송 → 착지(사건) → 줄 지움 → 다시 냄 → 착지(이미 main) → 상태마다 주인 묶임·줄 고침·주인 실행의
// 지금. 무엇이든 못 읽으면 「못 읽음」(전이하지 않고 다음 바퀴) — 모름을 닫힘·쉼으로 읽지 않는다.

import (
	"strings"

	"herdr-tools/internal/rest"
	"herdr-tools/internal/tri"
)

// bnAccepts <병합기 막힘 글>: hc-fill이 받는 반송인가(주인을 정할 꼴) — rebase 충돌(충돌 파일), 그 밖의 「착지 실패(종료 …」, 지휘가 거둠. 반송 참조가
// 있어도 다른 꼴(쌓인 제출 승인 변경 다름·착지 스크립트 들임·큐 이름 꼴 등)은 받지 않는다 — 주인 지휘가 정한다. 받는 쪽(bnReceive)과 받은편지 회신
// (inbMerge)이 이 한 함수로 가른다(감사 atpc9ga 중간 2 — 두 거름이 달라 회신이 영영 미뤄졌다)
func bnAccepts(msg string) (string, bool) {
	if m := relandRe.FindStringSubmatch(msg); m != nil {
		return m[1], true
	}
	return "", relandFailRe.MatchString(msg) || wdEvRe.MatchString(msg)
}

// bnLater <반송> <장부의 반송들>: 이 반송 뒤에 낸 그 레인(이어받기 줄 이름도)의 다른 제출이 반송됐나 — 장부의 더 늦은 반송(받는 꼴은 받는 쪽이 먼저
// 장부에 적는다), 또는 이 바퀴 병합기 막힘 사건 가운데 hc-fill이 받지 않는 꼴의 더 늦은 반송 참조(감사 atpc9ga 중간 3). 그 큐 이름과, 받는 꼴인지.
// 같은 사건을 받은 다른 이름(참조 모름 이름 <사건 초>-<레인>)은 뒤 반송이 아니다
func bnLater(b bnRec, bs []bnRec) (string, bool) {
	for _, x := range bs {
		if has(b.Names, x.Lane) && x.Sec > b.Sec && !(x.Msg != "" && x.At == b.At && x.Lane == b.Lane) {
			return x.N, true
		}
	}
	mg := mgSet()
	for _, e := range EV {
		r := splitRow(e)
		qm := relandQRe.FindStringSubmatch(r.F(evMsg))
		if r.F(evState) != "막힘" || qm == nil || !has(b.Names, r.F(evLane)) || !bounceFrom(mg, r.F(evMach), r.F(evMsg)) {
			continue
		}
		if _, ok := bnAccepts(r.F(evMsg)); ok {
			continue // 받는 꼴은 장부로(위)
		}
		if sec, _, _ := strings.Cut(qm[1], "-"); int64(num(sec)) > b.Sec {
			return qm[1], false
		}
	}
	return "", false
}

// bnSee <반송> <장부의 반송들> <옛 꼴 장부 반송의 사건>: 사실을 모아 사건 하나와 그 까닭. 빈 사건 = 이 바퀴엔 일이 없음
func bnSee(b bnRec, bs []bnRec, arr []bnArr) (bnEvent, string) {
	if n2, ok := bnLater(b, bs); n2 != "" {
		if !ok {
			return bvSuperOther, n2 // 뒤 반송을 hc-fill이 안 받는다 — 맡을 이가 없으니 이 반송의 반송됨 대기 줄을 끝낸다(표 칸)
		}
		return bvSuper, n2
	}
	if b.St == bsCame { // 받아 적은 반송 — 참조를 정하고 주인 고르기(장부의 사건 글로, 줄·큐·main은 주인 고르기가 본다)
		return bnCameEv(b, bs)
	}
	bt := bnBounceAt(b)
	for _, e := range EV {
		if x := splitRow(e); x.F(evState) == "착지" && x.F(evTime) > bt && has(b.Names, x.F(evLane)) {
			return bvLanded, "착지 " + x.F(evLane)
		}
	}
	q := qrow(b.Lane)
	if gone, why := bnRowGone(b, q); gone {
		switch bnOwnerLets(b, "") {
		case tri.No: // 살아서 일하는 주인 — 다시 냄·착지·끝남으로 닫힌다(I3)
			return "", ""
		case tri.Unknown:
			return bvUnknown, "주인 " + b.Owner + " 모름 — " + why
		case tri.Yes:
		}
		return bvRowGone, why
	}
	p := q.F(qProj)
	if b.OwnerRow {
		if tq := qrow(b.Owner); tq != nil {
			p = tq.F(qProj)
		}
	}
	if b.St != bsResub {
		for _, e := range EV {
			if x := splitRow(e); x.F(evState) == "제출" && x.F(evTime) > bt && has(b.Names, x.F(evLane)) {
				return bvResub, x.F(evTerm) // 장부 「다시 냄 <낸 실행 주소>」(기계 이름 바꾸기가 고치는 주소 칸)
			}
		}
		switch bnOtherSub(p, b.Lane, b.N) {
		case 0:
			return bvResub, "-" // 병합기에 그 레인의 다른 제출(낸 실행 모름)
		case 2:
			return bvUnknown, "병합기 큐를 못 읽음"
		}
	}
	switch bounceInMain(p, b.N) {
	case tri.Yes:
		return bvLanded, "이미 main"
	case tri.Unknown:
		// 반송 참조가 원격에서 사라짐: 그 레인의 다른 제출이 병합기에 없을 때만 지움(감사 atpc9ga 낮음 1). requeue도 참조를 지우고 새 큐 이름으로
		// 다시 넣는다 — 다시 냄(이미 다른 제출이 있다고 본 반송)은 병합기 결과(착지·다시 반송)로만 닫고(감사 atpcc5w 중간 1), 주인이 살아서
		// 일하거나 주인을 모르면 닫지 않는다(I3 · 모름은 전이하지 않는다 — 감사 atpcen3 중간 1)
		if _, st := relandFind(b.N); st == "없음" && b.St != bsResub && bnOtherSub(p, b.Lane, b.N) == 1 {
			switch bnOwnerLets(b, p) {
			case tri.Yes:
				return bvRowGone, "반송 참조가 원격에 없음"
			case tri.Unknown:
				return bvUnknown, "반송 참조가 원격에 없는데 주인 " + b.Owner + " 모름"
			case tri.No:
			}
		}
		return bvUnknown, "반송 커밋이 기본 가지에 있는지 모름"
	case tri.No: // 아래 상태마다의 사실로
	}
	switch b.St {
	case bsAwait:
		if t := bnTaker(b.Lane, b.N); t != "" {
			return bvBound, "줄 " + t // 이어받기 줄(bnApply가 「넣음 <줄>」로)
		}
		if q.F(qState) == "up" && q.F(qAddr) != "-" && lalive(q.F(qAddr), b.Lane) { // 옛 판이 띄운 실행(주인 줄 없음)·묶음 기록을 못 쓴 바퀴
			return bvBound, q.F(qAddr)
		}
		if q.F(qState) == "wait" && rowMode(q).Src == srcNew { // edit --early·--no-early가 14칸을 덮음(주차 등 다른 출처는 아님)
			return bvRowEdit, "14칸 " + dash(rowMode(q).val())
		}
	case bsAssigned:
		if !bnWaitOver(b) {
			return "", ""
		}
		if b.Msg == "" && !bnInArr(arr, b.N) { // 옛 꼴 장부(사건 글을 받아 적지 않음)이고 그 사건이 창 밖 — 다시 띄움 절을 지을 글이 없어 판정하지 않는다
			return bvUnknown, "반송 사건을 이 바퀴에 못 읽음"
		}
		return bnOwnerEv(b, p)
	case bsFixing:
		if !b.OwnerRow {
			return bnOwnerEv(b, p)
		}
	}
	return "", ""
}

// bnInArr: 이 바퀴 사건에 그 반송이 있나
func bnInArr(arr []bnArr, n string) bool {
	for _, a := range arr {
		if a.N == n {
			return true
		}
	}
	return false
}

// bnRowGone <반송> <그 레인 줄>: 그 반송을 hc-fill이 더 다루지 않을 줄인가 — 줄이 없음·접수 앞 반송(지휘가 rm 뒤 다시 add)·떠 있음도 반송됨 대기도
// 아님. 이어받기 줄이 주인이면 그 줄이 빠졌을 때
func bnRowGone(b bnRec, q Row) (bool, string) {
	if b.OwnerRow {
		if qrow(b.Owner) == nil {
			return true, "이어받은 줄 " + b.Owner + " 를 뺌"
		}
		return false, ""
	}
	switch {
	case q == nil:
		return true, "줄 없음"
	case b.Sec < rowSince(q):
		return true, "접수 앞 반송(줄을 다시 넣음)"
	case q.F(qState) != "up" && !(q.F(qState) == "wait" && (rowMode(q) == mBounced || b.St == bsAwait)):
		return true, "줄 바뀜(상태 " + q.F(qState) + ")"
	}
	return false, ""
}

// bnOwnerRun <반송> <프로젝트>: 주인 실행의 지금 — 일함·쉼·닫힘·모름(relandRun과 같은 기준, 그 기계 사건 모름도 모름). 주인이 없으면 ""
func bnOwnerRun(b bnRec, p string) (string, string) {
	o := b.Owner
	if o == "" || b.OwnerRow || (b.St != bsAssigned && b.St != bsFixing) {
		return "", ""
	}
	m := LOCAL
	if i := strings.IndexByte(o, '/'); i > 0 {
		m = o[:i]
	}
	if m != LOCAL && (!connHas(m) || has(evUnk(), m)) {
		return "모름", ""
	}
	return relandRun(o, b.Lane, p, b.N)
}

// bnOwnerLets <반송> <프로젝트>: 주인 아닌 사실(줄 지움·반송 참조 사라짐)로 그 반송을 닫아도 되나 — 예(주인 실행 없음·쉼·닫힘)·아니오(일함 —
// 다시 냄·착지·끝남으로 닫힌다, I3)·모름(주인 기계 연결 안 됨·그 기계 사건 모름 — 전이하지 않는다). 주인 실행의 지금은 bnOwnerRun 한 곳
// (감사 atpcen3 중간 1 — 「일함이 아니면 닫음」이 모름을 닫음으로 읽었다)
func bnOwnerLets(b bnRec, p string) tri.State {
	switch st, _ := bnOwnerRun(b, p); st {
	case "일함":
		return tri.No
	case "모름":
		return tri.Unknown
	}
	return tri.Yes
}

// bnOwnerEv <반송> <프로젝트>: 주인 실행의 지금을 사건으로 — 일함(working·blocked, 또는 쉬는데 반송 뒤 마지막 보고가 완료 — 감사 기다림)·막힘(쉬는데
// 마지막 보고가 막힘)·쉼(그 밖)·닫힘(터미널 없음, 꺼져 죽음 기록이 있으면 이어 띄우기 몫이라 모름)·못 읽음
func bnOwnerEv(b bnRec, p string) (bnEvent, string) {
	st, _ := bnOwnerRun(b, p)
	switch st {
	case "일함":
		return bvWork, b.Owner + " 일함"
	case "쉼":
		since := bnBounceAt(b) // 반송 뒤 그 주인 실행의 보고(맡김은 보낸 뒤 — 그 앞 보고는 반송된 제출의 것)
		if b.St == bsAssigned && b.AssignAt != "" {
			since = b.AssignAt
		}
		switch l := relandLastSince(b.Owner, since); l {
		case "완료":
			return bvWork, b.Owner + " 쉼 — 마지막 보고 완료(감사 기다림)"
		case "막힘":
			return bvBlock, "주인 실행(" + b.Owner + ")이 다시 내지 않고 막힘을 보고하고 쉼"
		default:
			return bvIdle, b.Owner + " 쉼(마지막 보고 " + dash(l) + ")"
		}
	case "닫힘":
		rid := ""
		if q := qrow(b.Lane); q != nil {
			rid = q.F(qRID)
		}
		if rvHas(readRows(rvFile()), b.Lane, rid, b.Owner, "죽음") {
			return bvUnknown, b.Owner + " 꺼져 죽음 — 이어 띄우기 몫"
		}
		return bvGone, "주인 실행(" + b.Owner + ")이 다시 내지 않고 끝남(마지막 보고 " + dash(relandLastSince(b.Owner, bnBounceAt(b))) + ")"
	}
	return bvUnknown, "주인 " + dash(b.Owner) + " 모름"
}

// bnOtherSub <프로젝트> <레인> <큐 이름>: 그 레인의 이 반송 아닌 제출이 병합기에 있나 — 0 있음·1 없음·2 못 읽음. 착지 중(표식)도 큐 참조가 같은 SHA로
// 있을 때만이라(internal/landing) 큐 참조로 본다. 반송된 그 제출 자신의 흔적(같은 큐 이름 — 병합기가 다음 바퀴에 지운다)은 새 제출이 아니다
// (운영 12-01 04:02 — 실패한 그 제출의 착지 중 표식을 「새 제출 착지 중」으로 읽어 반송을 아무도 안 맡은 채 닫았다)
func bnOtherSub(p, lane, n string) int {
	mqload(p)
	if inlist(p, MQBAD) {
		return 2
	}
	for _, r := range MQS {
		ref := r.F(mqRef)
		if loc := mgQueueRe.FindStringIndex(ref); r.F(mqProj) == p && loc != nil && ref[loc[1]:] == lane && ref != "refs/merge-queue/"+n {
			return 0
		}
	}
	return 1
}

// bnTaker <레인> <큐 이름>: 그 반송을 이어받게 넣은 다른 줄(지시문이 refs/merge-failed/<n> 을 가리킴 — 지휘가 손으로 넣은 이어받기 줄, 재감사 M8:
// 11-30 23:47 같은 반송에 두 실행이 75분 겹침). 없으면 ""
func bnTaker(lane, n string) string {
	re := "refs/merge-failed/" + n
	for _, r := range qRows() {
		if r.F(qName) == lane || strings.HasPrefix(r.F(qAudit), "audit=") || (r.F(qState) != "up" && r.F(qState) != "wait") {
			continue
		}
		b, ok := readFile(r.F(qBrief))
		if !ok {
			continue
		}
		for i := strings.Index(b, re); i >= 0; {
			j := i + len(re)
			if j == len(b) || !strings.ContainsRune("0123456789abcdefghijklmnopqrstuvwxyz_-", rune(b[j])) {
				return r.F(qName)
			}
			k := strings.Index(b[j:], re)
			if k < 0 {
				break
			}
			i = j + k
		}
	}
	return ""
}

// relandRun <주소> <레인> <프로젝트> <큐 이름>: 그 주소 실행의 지금 — 일함(working·blocked, 턴 끝인데 안에서 일이 돎)·쉼(턴 끝이고 쉼 한 문이
// 쉼)·닫힘(그 주소에 그 실행 터미널이 목록에 없음)·모름(그 기계 연결 안 됨, 턴 끝인데 쉼 모름)과 그 터미널 이름. 그 주소의 같은 이름 터미널, 또는 반송된 제출 기록이 가리키는 낸 터미널(이름이 달라도 —
// 감사 atpb9hq 중간 1: 이름 바꿔 낸 실행이 일하는데 「닫힘」으로 읽어 같은 이름을 또 띄웠다)
func relandRun(a, lane, p, n string) (string, string) {
	m := LOCAL
	if i := strings.IndexByte(a, '/'); i > 0 {
		m = a[:i]
	}
	for _, t := range TERMS {
		if t.Addr == a && (t.Name == lane || t.Name != "-" && relandSubmitter(p, n) == a) {
			if t.Status == "working" || t.Status == "blocked" {
				return "일함", t.Name
			}
			if turnEnd(t.Status) { // 턴 끝은 쉼 한 문으로(restdoor.go) — 안에서 일이 돌면 일함, 모르면 모름(「손 놓음」으로 거두지 않음)
				switch restOf(a).State {
				case rest.Busy:
					return "일함", t.Name
				case rest.Unknown:
					return "모름", t.Name
				}
			}
			return "쉼", t.Name
		}
	}
	if m != LOCAL && !connHas(m) {
		return "모름", ""
	}
	return "닫힘", ""
}

// relandLastSince <주소> <시각>: 그 주소 실행이 그 시각 뒤 적은 마지막 보고 상태(정리됨 빼고, 없으면 "")
func relandLastSince(a, at string) string {
	st, tm := "", at
	for _, e := range EV {
		if x := splitRow(e); x.F(evTerm) == a && x.F(evTime) > tm && x.F(evState) != "정리됨" {
			st, tm = x.F(evState), x.F(evTime)
		}
	}
	return st
}
