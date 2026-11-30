package main

// 맡긴 반송의 시간 넘김(ht-bounce-one-owner C, 2026-11-30 — reland.go에서 나눔: 원래 실행에 맡긴 반송의 다시 냄 대조와 reland_wait분 뒤 판정).
// 어느 때든 한 반송을 고치는 실행은 하나다 — 일하는 중이면 기다리고, 쉬면 맡김 뒤 마지막 보고로 가르고, 다시 띄울 때만 새 실행.

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// relandPend: 원래 실행에 맡긴 반송 — 보낸 뒤 그 레인이 다시 냈으면 「다시 냄」. reland_wait분이 지나도 안 냈으면 그 실행을 본다:
// 일하는 중이거나 쉬는데 맡김 뒤 마지막 보고가 완료(감사 기다림)면 더 기다리고 주인 지휘에 한 번 「기다림」(손잡이 reland_wait 그대로 —
// 영원히 묻지 않는다), 쉬는데 마지막 보고가 막힘이면 「넘김」(지휘에 막힘 한 번 — 같은 일을 새 실행으로 또 하지 않는다), 그 밖의 쉼·닫힘·모름이면
// 같은 이름 다시 띄움(쉬는 옛 실행에는 거둠 한 줄, 같은 이름이면 띄우기의 takeover가 보고를 가리지 않고 닫는다 — bounceAssigned. 모르는 기계는
// 띄우기가 같은 이름 옛 실행을 보고 미룬다). 어느 때든 고치는 실행은 하나
func relandPend(rf, n, files, base string, r Row, mx int, cnt rlCount, pr Row, waited bool, mg map[string]bool) {
	lane, at, a := r.F(evLane), pr.F(rlAt), pr.F(rlArg)
	for _, e := range EV {
		x := splitRow(e)
		if strings.Contains(x.F(evMsg), "refs/merge-failed/"+n+" ") {
			continue // 이 반송 사건 자체
		}
		if x.F(evLane) == lane && x.F(evTime) > at && (x.F(evState) == "제출" || x.F(evState) == "착지" || (mg[x.F(evMach)] && x.F(evState) == "막힘")) {
			if err := appendLine(rf, strings.Join([]string{n, lane, base, "다시 냄", a, utcnow()}, "\t")); err != nil {
				fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
			}
			say("다시 맞춤 안 함 %s: 원래 레인이 다시 냈다(refs/merge-failed/%s)", lane, n)
			return
		}
	}
	t, err := time.Parse("2006-01-02T15:04:05Z", at)
	if err == nil && time.Since(t) < time.Duration(relandWait())*time.Minute {
		return
	}
	owner := r.F(evTo)
	if owner == "-" {
		owner = ""
	}
	wait := func(msg string) { // 새 실행 없이 더 기다림 — 주인 지휘에 한 번
		if waited {
			return
		}
		if err := appendLine(rf, strings.Join([]string{n, lane, base, "기다림", a, utcnow(), dash(owner), msg, "-"}, "\t")); err != nil {
			say("다시 맞춤 기다림 %s: 장부에 못 씀(%v) — 다음 바퀴에", lane, err)
			return
		}
		relandTell(rf, n, lane, base, "기다림", owner, msg, "")
	}
	p := ""
	if q := qrow(lane); q != nil {
		p = q.F(qProj)
	}
	st, tn := relandRun(a, lane, p, n)
	last := ""
	if st == "쉼" {
		last = relandLastSince(a, at)
	}
	switch {
	case st == "일함":
		wait(fmt.Sprintf("원래 레인 %s(%s)에 맡긴 반송(refs/merge-failed/%s)을 %d분 넘게 고치는 중 — 새 실행 없이 더 기다린다(오래 걸리면 지휘 판단)", lane, a, n, relandWait()))
	case last == "완료": // 고친 뒤 감사 판정을 기다림 — 감사 흐름(대기열 자동 제출)이 이어서 낸다
		wait(fmt.Sprintf("원래 레인 %s(%s)이 맡긴 반송(refs/merge-failed/%s)을 고치고 감사를 기다린다 — 새 실행 없이 더 기다린다", lane, a, n))
	case last == "막힘": // 그 실행이 지휘에 막힘을 냈다 — 같은 일을 새 실행으로 또 하지 않고 지휘가 정한다(사건 3의 주인 넷)
		msg := fmt.Sprintf("%s 반송(refs/merge-failed/%s)을 맡긴 실행(%s)이 막힘을 보고하고 쉰다 — 새 실행 없이 지휘 판단", lane, n, a)
		if aesc(lane, dash(owner), msg, "hf:reland:"+n) == 0 {
			if err := appendLine(rf, strings.Join([]string{n, lane, base, "넘김", a, utcnow()}, "\t")); err != nil {
				fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
			}
		}
	default:
		say("다시 맞춤 %s: 원래 레인(%s)에 맡긴 뒤 %d분 — 그 실행 %s, 같은 이름으로 다시 띄움", lane, a, relandWait(), st)
		relandOne(rf, n, files, base, r, mx, cnt, true)
		// 맡김을 거둔다 — 다시 띄움이 이 반송으로 적힌 뒤에만(병합기 큐·원격을 못 읽어 다음 바퀴로 미룬 바퀴엔 안 보낸다 — 감사 atpbccb 중간 1),
		// 이름이 다른 실행에만(같은 이름 옛 실행은 띄우기의 takeover가 닫는다 — 글로 깨우면 그동안 띄우기가 미뤄진다, 낮음 1)
		if q := qrow(lane); st == "쉼" && tn != lane && q != nil && q.F(qState) == "wait" && rowMode(q) == mBounced &&
			strings.Contains(bounceSec(lane), "refs/merge-failed/"+n+" ") {
			t, found, gerr := hcGet(a)
			if !auSendTo(a, fmt.Sprintf("hc-fill: %s 반송(refs/merge-failed/%s) 맡김을 거둔다 — 같은 이름 새 실행이 이어 고친다. 다시 내지 마라", lane, n), t, found, gerr) {
				say("다시 맞춤 %s: 맡긴 실행(%s)에 거둠을 알리지 못함", lane, a)
			}
		}
	}
}

// relandRun <주소> <레인> <프로젝트> <큐 이름>: 맡긴 실행의 지금 — 일함(working·blocked)·쉼(idle·done)·닫힘(그 주소에 맡긴 실행 터미널이
// 목록에 없음)·모름(그 기계 연결 안 됨)과 그 터미널 이름. 맡긴 실행은 relandLive와 같은 기준 — 그 주소의 같은 이름 터미널, 또는 반송된 제출 기록이
// 가리키는 낸 터미널(이름이 달라도 — 감사 atpb9hq 중간 1: 이름 바꿔 낸 실행이 일하는데 「닫힘」으로 읽어 같은 이름을 또 띄웠다)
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
