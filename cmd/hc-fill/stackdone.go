package main

// 쌓는 때 「완료」(손잡이 stack_at done — docs/hc-fill/stack.md 「쌓는 때」, 2026-12-01 사용자 「좀더 빠르게 진행 될수 있도록」 → 「가 진행」):
// stackJudge가 앞 레인 A의 완료 커밋 C 위에서 띄운 뒤 레인 B(쌓음 기록 done)는 A가 승인될 때까지 감사를 열지 않는다(aOpen → stackHold).
// 바퀴마다(stackTick 머리) A를 본다 — 승인 커밋 P가 C면 기록을 지금의 쌓아 띄움(up, 범위 P..HEAD)으로 바꿔 감사를 열고, P ≠ C(A가 지적을
// 고침)면 restack, A가 빠졌거나 다른 커밋으로 들어갔으면 restack-main으로 정한 뒤 B가 완료 보고를 내고 쉴 때만(endClose) 그 터미널을 닫고
// 같은 작업 트리로 이어 띄운다(reviveRow — 환경 HC_LANE_STACK=A@P, 지시문 첫 단계 git rebase --onto P C). 승인 관문(hc-lane stackNow·forkOf·
// 병합기)은 그대로 — 뒤 레인의 승인 범위는 늘 환경의 P(승인된 커밋)다

import (
	"strings"
	"time"

	"herdr-tools/internal/tri"
)

// stackHold <레인>: 그 레인 감사를 아직 열지 않는 까닭(쌓는 때 「완료」로 띄워 앞 레인 승인 전·다시 쌓는 중), 아니면 빈 값 — aOpen이 묻는다
func stackHold(n string) string {
	r, q := stackRec(n), qrow(n)
	if r == nil || q == nil || r.F(skRID) != q.F(qRID) || rowMode(q) != mStacked {
		return ""
	}
	switch r.F(skState) {
	case "done":
		return "앞 레인 " + r.F(skPred) + " 감사 기다림(바탕 " + head(r.F(skP), 8) + " 은 감사 전 완료 커밋 — 승인되면 연다)"
	case "restack", "restack-main":
		return "앞 레인 " + r.F(skPred) + " 이 바뀌어 다시 쌓는 중 — 이어 띄운 실행의 새 완료로 감사"
	}
	return ""
}

// stackWaitEnd <레인>: 쌓음 기록이 up이 된 시각(유닉스 초, 없으면 0) — 완료 뒤 멈춤 시계(stallTick)가 앞 레인 승인 기다림(stackHold —
// laneWait의 정상 기다림)이 풀린 때부터 센다. 띄울 때 적은 up은 완료보다 앞이라 시계를 바꾸지 않는다
func stackWaitEnd(n string) int64 {
	r := stackRec(n)
	if r == nil || r.F(skState) != "up" {
		return 0
	}
	t, err := time.Parse("2006-01-02T15:04:05Z", r.F(skAt))
	if err != nil {
		return 0
	}
	return t.Unix()
}

// stackDoneTick: 떠 있는 쌓인 줄 가운데 쌓음 기록이 done·restack·restack-main인 것마다 stackDoneOne
func stackDoneTick() {
	for _, r := range qRows() {
		if r.F(qState) != "up" || rowMode(r) != mStacked {
			continue
		}
		if e, ok := rowEnd(r); ok && e.Done() {
			continue
		}
		if rec := stackRec(r.F(qName)); rec != nil && rec.F(skRID) == r.F(qRID) && has([]string{"done", "restack", "restack-main"}, rec.F(skState)) {
			stackDoneOne(r, rec)
		}
	}
}

// stackDoneOne: 앞 레인의 지금으로 다음 기준을 정하고(stackDoneTarget) 기록을 바꾼 뒤, 다시 쌓을 때는 쉬는 터미널만 닫고 이어 띄운다
func stackDoneOne(r, rec Row) {
	name, rid, pred, owner := r.F(qName), r.F(qRID), rec.F(skPred), dash(r.F(qOwner))
	from := rec.F(skP)
	if rec.F(skState) != "done" {
		from = rec.F(skFrom)
	}
	if lcFetch(r.F(qProj), true) != 0 {
		say("앞 레인 감사 기다림 %s: 기본 가지를 읽지 못함(%s) — 감사를 열지 않고 다음 바퀴에", name, FR)
		return
	}
	onto, qn, why, st := stackDoneTarget(name, pred, from)
	if st != tri.Yes {
		return
	}
	if onto == from { // 그 완료 커밋 그대로 승인(또는 그 커밋으로 들어감) — 지금의 쌓아 띄움으로, 감사는 다음 aOpen이 연다
		if dry {
			say("%s앞 레인 승인 %s: %s — 바탕 %s 그대로, 감사를 열 차례", P, name, why, head(from, 8))
			return
		}
		stackPut(name, Row{name, rid, pred, from, dash(qn), "up", utcnow()})
		say("앞 레인 승인 %s: %s — 바탕 %s 이 승인 커밋, 감사를 연다(범위 %s..HEAD)", name, why, head(from, 8), head(from, 8))
		jot("stack", name, why, "바탕 그대로 승인 — 감사 엶", "-", "-")
		return
	}
	ns, np := "restack", onto
	if qn == "" {
		ns, np = "restack-main", from
	}
	nr := Row{name, rid, pred, np, dash(qn), ns, utcnow(), from}
	if dry {
		say("%s다시 쌓을 %s: %s — 완료 보고 뒤 쉬면 %s 위로 이어 띄움", P, name, why, head(onto, 12))
		return
	}
	if rec.F(skState) != ns || rec.F(skP) != np || rec.F(skQueue) != dash(qn) {
		stackPut(name, nr)
		say("다시 쌓기 정함 %s: %s — 완료 보고 뒤 쉬면 %s 위로 같은 작업 트리에서 이어 띄움", name, why, head(onto, 12))
		jot("stack", name, why, "다시 쌓기 정함 → "+head(onto, 12), "-", "-")
		if strings.HasSuffix(why, "대기열에서 빠짐") {
			hcLaneReport("중간", "쌓아 띄움 "+name+": "+why+" — 완료 보고 뒤 기본 가지 위로 이어 띄움", name, owner, "hf:stack:done-gone:"+name+":"+rid)
		}
	}
	stackRelaunch(r, nr)
}

// stackDoneTarget <뒤 레인> <앞 레인> <바탕 C>: 앞 레인이 정해졌나 — Yes면 (새 기준 커밋 또는 기본 가지 참조, 앞 레인 큐 이름(기본 가지면 빈 값),
// 까닭). No = 앞 레인이 아직 감사 전·고치는 중(기다림), Unknown = 원격을 못 읽음(감사를 열지 않고 기다림 — 화면 줄은 여기서)
func stackDoneTarget(name, pred, from string) (string, string, string, tri.State) {
	m, ok := stackQueue(FR, "refs/merge-done/"+pred)
	if !ok {
		say("앞 레인 감사 기다림 %s: 원격 병합 줄을 읽지 못함 — 감사를 열지 않고 다음 바퀴에", name)
		return "", "", "", tri.Unknown
	}
	if n := stackQName(m, "refs/merge-queue/", pred); n != "" {
		kv := stackMetaKV(FR, "refs/merge-queue-meta/"+n, pred)
		switch {
		case kv == nil:
			say("앞 레인 감사 기다림 %s: 앞 레인 %s 제출 기록을 읽지 못함 — 다음 바퀴에", name, pred)
			return "", "", "", tri.Unknown
		case kv["verdict"] == "" || kv["orig"] != m["refs/merge-queue/"+n] || m["refs/heads/lane/"+pred] != kv["orig"]:
			return "", "", "", tri.No // 감사 통과 제출이 아님(손 제출 등) — 승인이 아니다
		}
		return kv["orig"], n, "앞 레인 " + pred + " 승인 " + head(kv["orig"], 8), tri.Yes
	}
	switch landingHit(pred) {
	case 0:
		if stackLandedAs(m, pred, from) {
			return from, "", "앞 레인 " + pred + " 이 그 완료 커밋으로 들어감", tri.Yes
		}
		return FB, "", "앞 레인 " + pred + " 이 다른 커밋으로 들어감", tri.Yes
	case 2:
		say("앞 레인 감사 기다림 %s: 앞 레인 %s 착지 여부를 모름 — 다음 바퀴에", name, pred)
		return "", "", "", tri.Unknown
	}
	if qrow(pred) == nil {
		return FB, "", "앞 레인 " + pred + " 이 대기열에서 빠짐", tri.Yes
	}
	return "", "", "", tri.No
}

// stackLandedAs: 앞 레인이 바탕 C 그대로 들어갔나 — 병합기 predDone과 같은 물음(refs/merge-done/<앞 레인>의 원본(부모)이 C, 또는 기본 가지가 C를 담음)
func stackLandedAs(m map[string]string, pred, from string) bool {
	g := func(a ...string) (string, int) {
		o, rc := Cmd{Name: "git", Args: append([]string{"-C", FR}, a...), Err: errDrop}.Run()
		return sub(o), rc
	}
	if d := m["refs/merge-done/"+pred]; d != "" {
		ref := "refs/hc-fill/stack/done-" + pred
		_, frc := g("fetch", "-q", "origin", "+refs/merge-done/"+pred+":"+ref)
		p, rc := g("rev-parse", "-q", "--verify", d+"^")
		g("update-ref", "-d", ref) // 확인에만 썼다(감사 atpc9bh 낮음 — 앞 레인마다 쌓였다)
		if frc == 0 && rc == 0 && p == from {
			return true
		}
	}
	_, rc := g("merge-base", "--is-ancestor", from, FB)
	return rc == 0
}

// stackRelaunch <줄> <새 기록>: 그 실행이 완료·기다림 보고를 내고 쉬면(endCloseAny — 마지막 보고 완료·기다림, 쉼·조용함, 일하는 터미널은 닫지 않는다) 터미널을 닫고
// reviveRow로 같은 작업 트리에 이어 띄운다(reviveSecs가 새 기록으로 절·HC_LANE_STACK을 짓는다). 이어 띄우면 기록을 up·rebased-main으로
func stackRelaunch(r, nr Row) {
	name, a := r.F(qName), r.F(qAddr)
	if gone, w := endCloseAny(name, a, r.F(qMach), "완료", "기다림"); !gone {
		say("다시 쌓기 기다림 %s: %s — 완료·기다림 보고 뒤 쉴 때 이어 띄움", name, w)
		return
	}
	var ts []Term // 닫은 터미널은 이번 표에서 뺀다(reviveRow가 살아 있음으로 읽지 않게)
	for _, t := range TERMS {
		if t.Addr != a {
			ts = append(ts, t)
		}
	}
	TERMS = ts
	old := ASEC // 이어 띄울 run 지시문 끝 감사·착지 절(revive 명령과 같이 — run 바퀴는 띄우기 단계 앞에서 다시 채운다)
	defer func() { ASEC = old }()
	ASEC = asecText
	if AFIN != "" {
		afinSec()
	}
	rc, line := reviveRow(name, "스스로")
	say("다시 쌓기 %s", line)
	if rc != rvDone {
		return
	}
	ns := "up"
	if nr.F(skState) == "restack-main" {
		ns = "rebased-main"
	}
	stackPut(name, nr.Set(skState, ns).Set(skAt, utcnow()))
	jot("stack", name, "다시 쌓기 이어 띄움", "기록 "+ns, "-", "-")
}
