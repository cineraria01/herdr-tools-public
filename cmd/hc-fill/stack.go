package main

// 쌓아 띄움(docs/hc-fill/stack.md, 2026-11-27 사용자 「쌓은 PR 그 방식으로 하자」): 손잡이 stack에 든 프로젝트에서, 대기 줄의 아직 안 든
// 선행이 같은 프로젝트 대기열 줄 하나이고 그 선행이 감사 통과로 병합 줄에 제출됐으면(원격 큐 기록에 verdict=) 착지를 기다리지 않고
// 그 제출 커밋 P 위에서 띄운다(hc-lane에 HC_LANE_STACK=<선행>@<P>, 14칸 stacked, 기록 stack.tsv). 끄면(기본 -) 오늘 길 그대로.

import (
	"fmt"
	"strings"
	"time"
)

var (
	STACK string // 이번 띄움의 쌓임 「<선행>@<P>」(빈 값 = 쌓지 않음)
	STREF string // 선행 큐 이름(<초>-<선행>)
)

// 쌓아 띄움 기록 stack.tsv — 레인마다 한 줄(띄울 때 덮고, 쌓지 않고 다시 띄우면 지운다)
const (
	skLane  = 1 // 레인
	skRID   = 2 // 줄 ID
	skPred  = 3 // 선행
	skP     = 4 // 선행 제출 커밋 P(40자)
	skQueue = 5 // 선행 큐 이름
	skState = 6 // up·parked·restacked·relaunch·rebased-main · 쌓는 때 「완료」: done(바탕이 감사 전 완료 커밋)·restack·restack-main(stackdone.go)
	skAt    = 7 // 바뀐 때(UTC)
	skFrom  = 8 // restack·restack-main: 옮기기 전 바탕(앞 레인 완료 커밋 C). 옛 꼴 7칸 줄은 없음
)

// stackDoneRefs: 앞 레인 완료 커밋 표식 <접두><레인> — hc-lane report가 올리고(cmd/hc-lane/stackdone.go, 같은 값) 정리가 지운다. 승인이 아니다
const stackDoneRefs = "refs/herdr/stack-done/"

// stackAtDone <프로젝트>: 쌓는 때가 「완료」인가(손잡이 stack_at@<프로젝트>, 없으면 stack_at, 기본 submit — stack이 켜진 곳만)
func stackAtDone(p string) bool {
	if !stackOn(p) {
		return false
	}
	v := conf("stack_at@" + p)
	if v == "" {
		v = conf("stack_at")
	}
	return v == "done"
}

func stackFile() string { return DATA + "/stack.tsv" }

// stackOn <프로젝트>: 손잡이·설정 stack 목록에 그 프로젝트가 있나(기본 「-」 = 끔)
func stackOn(p string) bool { return p != "" && inlist(p, strings.ReplaceAll(conf("stack"), " ", "")) }

func stackDepth() int {
	if v := conf("stack_depth"); isDigits(v) && atoi10(v) > 0 {
		return atoi10(v)
	}
	return 2
}

// stackRec <레인>: 그 레인의 쌓임 기록(없으면 nil)
func stackRec(lane string) Row {
	for _, r := range readRows(stackFile()) {
		if r.NF() >= skAt && r.F(skLane) == lane {
			return r
		}
	}
	return nil
}

// stackPut: 그 레인 줄을 바꾼다(r이 nil이면 지움)
func stackPut(lane string, r Row) {
	var o []Row
	for _, x := range readRows(stackFile()) {
		if x.NF() >= skAt && x.F(skLane) != lane {
			o = append(o, x)
		}
	}
	if r != nil {
		o = append(o, r)
	}
	if err := writeAtomic(stackFile(), rowsText(o)); err != nil {
		say("경고: 쌓아 띄움 기록을 못 씀: %v", err)
	}
}

// stackSave <레인> <줄 ID>: 떠 있음으로 표시한 뒤 — 쌓아 띄웠으면 기록, 아니면 옛 기록을 지운다
func stackSave(lane, rid string) {
	if dry {
		return
	}
	if STACK == "" {
		if stackRec(lane) != nil {
			stackPut(lane, nil)
		}
		return
	}
	pred, p, _ := strings.Cut(STACK, "@")
	st, qn := "up", STREF
	if dash(qn) == "-" { // 앞 레인 완료 커밋 위(병합 줄 이름 없음 — stackJudge 완료 길)
		st, qn = "done", "-"
	}
	stackPut(lane, Row{lane, rid, pred, p, qn, st, utcnow()})
	if q := qrow(lane); q != nil && q.F(qRID) == rid { // 겹침으로 쌓은 앞 레인을 선행 자리에(stackAfter)
		if a := stackAfter(q.F(qAfter)); a != q.F(qAfter) {
			stackAfterPut(lane, rid, a)
		}
	}
}

// stackEnvs: hc-lane 띄우기에 줄 환경 — 쌓을 때 HC_LANE_STACK, 이번 줄 프로젝트(proj)의 쌓는 때가 「완료」면 완료 커밋 표식을 올리라는
// HC_LANE_STACK_DONE=1(그 레인이 뒤 레인의 바탕이 될 수 있게 — 손잡이를 끈 프로젝트는 아무것도 안 올린다)
func stackEnvs() []string {
	var e []string
	if STACK != "" {
		e = append(e, "HC_LANE_STACK="+STACK)
	}
	if stackAtDone(proj) {
		e = append(e, "HC_LANE_STACK_DONE=1")
	}
	return e
}

// stackRef <레인> <기준 참조>: 감사 범위의 시작 — 쌓아 띄운 레인이면 P, 아니면 그대로
func stackRef(lane, ref string) string {
	if r := stackRec(lane); r != nil && r.F(skState) != "rebased-main" {
		if q := qrow(lane); q != nil && rowMode(q) == mStacked {
			return r.F(skP)
		}
	}
	return ref
}

// stackRefAt <기계> <작업 트리> <레인> <기준 참조> <감사할 sha>: 감사 범위의 시작 — stackRef의 P가 그 sha의 조상일 때만 P(hc-lane
// stackNow와 같은 물음). 선행 착지 뒤 기본 가지 위로 rebase한 레인은 P가 조상이 아니어서 P부터 세면 그 사이 기본 가지 커밋이 범위에
// 섞인다(감사 atpfyf7-y48edx 낮음 2) — 그때는 기준 참조. 물어보지 못하면(기계 닿지 않음 등) P 그대로
func stackRefAt(m, wt, lane, ref, sha string) string {
	p := stackRef(lane, "")
	if p == "" {
		return ref
	}
	if _, rc := onm(nil, m, `git -C "$d" merge-base --is-ancestor "$1" "$2"`, wt, p, sha); rc == 1 {
		return ref
	}
	return p
}

// stackQueue <저장소> [<더 볼 참조>…]: 원격 큐 표식·기록 「참조 → sha」. ok=false면 모름
func stackQueue(repo string, more ...string) (map[string]string, bool) {
	o, rc := Cmd{Name: "git", Args: append([]string{"-C", repo, "ls-remote", "origin", "refs/merge-queue/*", "refs/merge-queue-meta/*", "refs/heads/lane/*", "refs/merge-parked/*", "refs/merge-parked-meta/*"}, more...), Err: errDrop}.Run()
	if rc != 0 {
		return nil, false
	}
	m := map[string]string{}
	for _, l := range lines(o) {
		if s, r, ok := strings.Cut(l, "\t"); ok && len(s) == 40 {
			m[r] = s
		}
	}
	return m, true
}

// stackQName <원격 참조들> <접두> <레인>: 그 레인의 큐 이름(<10자리 초>-<레인>) 하나. 둘 이상·없음은 빈 값
func stackQName(m map[string]string, pre, lane string) string {
	got := ""
	for r := range m {
		n, ok := strings.CutPrefix(r, pre)
		if ok && len(n) == 11+len(lane) && n[10] == '-' && isDigits(n[:10]) && n[11:] == lane {
			if got != "" {
				return ""
			}
			got = n
		}
	}
	return got
}

// stackMetaKV <저장소> <기록 참조> <참조 이름>: 제출 기록 첫 줄의 key=value. 못 받으면 nil
func stackMetaKV(repo, ref, as string) map[string]string {
	if _, rc := (Cmd{Name: "git", Args: []string{"-C", repo, "fetch", "-q", "origin", "+" + ref + ":refs/hc-fill/stack/" + as}, Err: errDrop}).Run(); rc != 0 {
		return nil
	}
	o, rc := Cmd{Name: "git", Args: []string{"-C", repo, "log", "-1", "--format=%s", "refs/hc-fill/stack/" + as}, Err: errDrop}.Run()
	if rc != 0 {
		return nil
	}
	kv := map[string]string{}
	for _, f := range strings.Fields(o) {
		if k, v, ok := strings.Cut(f, "="); ok {
			kv[k] = v
		}
	}
	return kv
}

// stackRowOK <줄>: 이 줄이 쌓아 띄움 대상인가 — 손잡이 stack에 든 프로젝트이고 --no-stack·읽기 감사가 아님.
// 손잡이 stack_over_no_early=1이면 --no-early는 선행 완료 전 준비(먼저 띄움)만 끄고 쌓아 띄움은 허용한다.
func stackRowOK(r Row) bool {
	// 번들 하위 레인은 병합기를 거치지 않고 번들 브랜치에 착지한다 — 병합 줄 위 쌓음은 그 길과 겹친다(bundle.go)
	if !stackOn(r.F(qProj)) || strings.HasPrefix(dash(r.F(qAudit)), "audit=") || bundleOf(r.F(qName)) != "" {
		return false
	}
	m := rowMode(r)
	if m == mNoStack {
		return false
	}
	if m == mNoEarly && conf("stack_over_no_early") != "1" {
		return false
	}
	return true
}

// stackPick <대기 줄>: 띄울 때의 선행 길(쌓는 때 「완료」면 앞 레인 완료 커밋 위도) — stackPickAt(r, true)
func stackPick(r Row) bool { return stackPickAt(r, true) }

// stackPickAt <대기 줄> <완료 길>: 선행 길 — 아직 안 든 선행을 앞 레인으로 stackJudge에. 판정은 바로 앞 afterOK가 fetch한 저장소(FR)로.
// 완료 길이 거짓이면(감사 통과 넘기기 — stands.go stackKeep) 승인된 제출만 본다(완료 커밋 표식은 승인이 아니다)
func stackPickAt(r Row, done bool) bool {
	STACK, STREF = "", ""
	name, prj := r.F(qName), r.F(qProj)
	if !stackRowOK(r) {
		return false
	}
	var fronts []string
	for _, a := range words(r.F(qAfter)) {
		n, op := afterAt(a, prj)
		if op != prj {
			ok := fetchProj(op) == 0 && landingHit(n) == 0
			fetchProj(prj) // FR·FB를 이 프로젝트로 되돌림
			if ok {
				continue
			}
			say("쌓아 띄움 안 함 %s: 아직 안 든 선행 %s 가 다른 프로젝트", name, a)
			return false
		}
		if landingHit(n) == 0 {
			continue
		}
		fronts = append(fronts, tmap(n))
	}
	why, _ := stackJudge(r, "선행", fronts, done)
	return why == ""
}

// stackLink: 앞 레인 하나에서 병합 줄 기록(stack=)을 따라 올라간 사슬 — 아직 안 든 줄 이름(그 앞 레인부터)·앞 레인의 제출 커밋 P·큐 이름·감사 통과.
// done = 앞 레인이 병합 줄에 없고 완료 커밋 표식 위(p = 완료 커밋 C, qn 빈 값 — 감사 전)
type stackLink struct {
	lanes         []string
	p, qn         string
	audited, done bool
}

// stackChain <원격 참조들> <후보> <선행|앞 레인> <앞 레인> <완료 길>: 사슬과 못 쌓는 까닭(빈 값 = 읽음). 까닭은 ls 비고 한 토막, 화면 줄은 여기서 찍는다.
// 완료 길이면 병합 줄에 없는 줄도 떠 있고(up) 완료 커밋 표식이 있으면 사슬에 든다 — 그 위는 그 줄의 쌓음 기록(stack.tsv) 선행으로 올라간다
func stackChain(m map[string]string, name, kind, f string, done bool) (stackLink, string) {
	var c stackLink
	for at := f; ; {
		n := stackQName(m, "refs/merge-queue/", at)
		if n == "" {
			d, q := m[stackDoneRefs+at], qrow(at)
			if !done || d == "" || q == nil || q.F(qState) != "up" {
				if at == f {
					// 완료 보고는 났는데 표식이 원격에 없다 — 레인 쪽 올리기가 조용히 빠진 것(12-03 ht-stack-done-dead: 레인 환경 누락으로 이틀간 0줄)
					if done && d == "" && q != nil && q.F(qState) == "up" && !EVBAD && doneLong(lastev(f, q.F(qAddr), "")) {
						say("쌓아 띄움 안 함 %s: %s %s 가 완료 보고를 냈는데 원격 %s%s 가 없다(그 레인 hc-lane report 출력의 완료 커밋 표식 경고)", name, kind, f, stackDoneRefs, f)
						return c, kind + " " + f + " 완료 표식 없음(완료 보고 뒤 " + stackDoneRefs + f + " 없음)"
					}
					say("쌓아 띄움 안 함 %s: %s %s 가 병합 줄에 없다(아직 제출 전·반송·지휘가 거둠)", name, kind, f)
					return c, kind + " " + f + " 감사 전(병합 줄에 없음)"
				}
				// 반송·거둠으로 대기열에 대기로 돌아왔거나, 그 반송이 열린 채 다시 띄워진(up) 조상은 들지 않았다(ht-audit-fix-1212 I3·감사 atpxhk7)
				if q != nil && (q.F(qState) == "wait" || q.F(qState) == "up" && stackBounceOpen(q)) {
					say("쌓아 띄움 안 함 %s: %s %s 의 조상 %s 가 병합 줄에 없고 반송·거둠 뒤다(대기 또는 반송 고치는 중 — 착지 아님)", name, kind, f, at)
					return c, kind + " " + f + " 조상 " + at + " 대기(반송·거둠)"
				}
				return c, "" // 그 위 조상은 줄에 없다(들었다) — 사슬 끝
			}
			if len(c.lanes) >= stackDepth() {
				say("쌓아 띄움 안 함 %s: 사슬 깊이 %d 넘음(손잡이 stack_depth)", name, stackDepth())
				return c, fmt.Sprintf("깊이 넘음(stack_depth %d)", stackDepth())
			}
			if at == f {
				c.p, c.done = d, true
			}
			c.lanes = append(c.lanes, at)
			rec := stackRec(at)
			if rec == nil || rec.F(skRID) != q.F(qRID) || rowMode(q) != mStacked || rec.F(skState) == "rebased-main" || rec.F(skState) == "restack-main" {
				return c, "" // 그 아래는 기본 가지
			}
			at = rec.F(skPred)
			continue
		}
		if len(c.lanes) >= stackDepth() {
			say("쌓아 띄움 안 함 %s: 사슬 깊이 %d 넘음(손잡이 stack_depth)", name, stackDepth())
			return c, fmt.Sprintf("깊이 넘음(stack_depth %d)", stackDepth())
		}
		kv := stackMetaKV(FR, "refs/merge-queue-meta/"+n, at)
		if kv == nil || kv["orig"] != m["refs/merge-queue/"+n] {
			say("쌓아 띄움 보류 %s: %s %s 의 제출 기록을 읽지 못함", name, kind, at)
			return c, kind + " " + at + " 제출 기록 못 읽음"
		}
		if at == f {
			c.p, c.qn, c.audited = kv["orig"], n, kv["verdict"] != "" && m["refs/heads/lane/"+f] == kv["orig"]
		}
		c.lanes = append(c.lanes, at)
		up, _, ok := strings.Cut(kv["stack"], "@")
		if !ok {
			return c, ""
		}
		at = up
	}
}

// stackBounceOpen <줄>: 그 줄 접수 뒤 마지막 반송(다시 맞춤 장부)이 아직 열려 있다 — 다시 띄워져 고치는 중(stands.go aOldRun과 같은 읽기)
func stackBounceOpen(q Row) bool {
	s, ok := sinceOf(q)
	b, ok2 := bnLast(bnLedger(readRows(DATA+"/reland.tsv")), q.F(qName), int64(num(s)))
	return ok && ok2 && b.open()
}

// stackJudge <대기 줄> <선행|앞 레인> <막는 앞 레인들>: 「이 줄을 쌓아 띄울 수 있나」의 한 판정 — 선행 길(stackPick)·겹침 길(stackOverlap)이
// 함께 쓴다(docs/hc-fill/stack.md 「언제 쌓나」). 앞 레인이 모두 같은 프로젝트 대기열 줄이고, 그 가운데 하나(맨 뒤)의 병합 줄 사슬이 나머지를
// 다 품고, 그 맨 뒤가 감사 통과 제출(원격 lane/<그 레인> = 승인 커밋 P)이고 사슬 깊이가 stack_depth 안이면 STACK·STREF를 채우고 빈 까닭과
// 그 사슬(맨 뒤부터)을 돌려준다. 못 쌓으면 STACK은 빈 값, 까닭 한 토막(ls 비고). 원격은 바로 앞 fetch의 저장소(FR)
func stackJudge(r Row, kind string, fronts []string, done bool) (string, []string) {
	STACK, STREF = "", ""
	name, prj := r.F(qName), r.F(qProj)
	var more []string
	if done = done && stackAtDone(prj); done { // 쌓는 때 「완료」 — 감사 전 앞 레인의 완료 커밋 표식도 본다
		more = []string{stackDoneRefs + "*"}
	}
	var fs []string
	for _, f := range fronts {
		if !has(fs, f) {
			fs = append(fs, f)
		}
	}
	if len(fs) == 0 {
		say("쌓아 띄움 안 함 %s: 아직 안 든 %s 가 없다", name, kind)
		return kind + " 없음", nil
	}
	for _, f := range fs {
		if q := qrow(f); q == nil || q.F(qProj) != prj {
			say("쌓아 띄움 안 함 %s: %s %s 가 같은 프로젝트 대기열 줄이 아니다", name, kind, f)
			return kind + " " + f + " 대기열 밖", nil
		}
	}
	m, ok := stackQueue(FR, more...)
	if !ok {
		say("쌓아 띄움 보류 %s: 원격 큐를 읽지 못함", name)
		return "원격 병합 줄 못 읽음", nil
	}
	var top stackLink
	topName := ""
	for _, f := range fs {
		c, why := stackChain(m, name, kind, f, done)
		if why != "" {
			return why, nil
		}
		all := true
		for _, g := range fs {
			all = all && has(c.lanes, g)
		}
		if all {
			top, topName = c, f
			break
		}
	}
	if topName == "" {
		say("쌓아 띄움 안 함 %s: %s %s 이 서로 한 줄로 쌓여 있지 않다", name, kind, strings.Join(fs, "·"))
		return kind + " 둘(" + strings.Join(fs, "·") + " — 서로 안 쌓임)", nil
	}
	if top.done {
		STACK = topName + "@" + top.p
		say("쌓아 띄움 %s: %s %s 완료 커밋 %s(감사 전) 위에서 — 쌓는 때 「완료」, 이 줄 감사는 %s 승인 뒤", name, kind, topName, head(top.p, 8), topName)
		return "", top.lanes
	}
	if !top.audited {
		say("쌓아 띄움 안 함 %s: %s %s 제출에 감사 통과 판정이 없다(감사 전·손 제출)", name, kind, topName)
		return kind + " " + topName + " 감사 전(판정 없는 제출)", nil
	}
	STACK, STREF = topName+"@"+top.p, top.qn
	say("쌓아 띄움 %s: %s %s 제출 %s(감사 통과) 위에서 — 착지를 기다리지 않음", name, kind, topName, head(top.p, 8))
	return "", top.lanes
}

// stackOverOn <프로젝트>: 겹침 대기도 쌓나(손잡이 stack_overlap — stack이 켜진 프로젝트에서만 뜻)
func stackOverOn(p string) bool {
	return stackOn(p) && inlist(p, strings.ReplaceAll(conf("stack_overlap"), " ", ""))
}

// stackOverlap <후보> <프로젝트> <겹침(chainCut 뒤)>: 겹침 길 — 막는 겹침(예약·실제)의 앞 레인과 이미 쌓기로 한 선행을 앞 레인으로
// stackJudge에. 쌓으면 그 사슬과의 겹침을 빼고 나머지와 빈 까닭, 못 쌓으면 겹침 그대로와 까닭. 이 길이 아니면(손잡이 끔·대기 줄 띄우기
// 밖 — OVSTACK) 빈 까닭으로 오늘 그대로. 쌓은 앞 레인은 띄운 뒤 대기열 선행 자리에 적힌다(stackAfter·stackSave)
func stackOverlap(c, p string, ov []Row) ([]Row, string) {
	if !OVSTACK || !stackOverOn(p) {
		return ov, ""
	}
	r := qrow(c)
	if r == nil || !stackRowOK(r) {
		return ov, ""
	}
	block := func(x Row) bool { return x.F(ovGrade) == "예약" || x.F(ovGrade) == "실제" }
	var fronts []string
	for _, x := range ov {
		if block(x) {
			fronts = append(fronts, tmap(x.F(ovLane)))
		}
	}
	if len(fronts) == 0 {
		return ov, ""
	}
	s, sr := STACK, STREF
	if pred, _, ok := strings.Cut(STACK, "@"); ok {
		fronts = append(fronts, pred)
	}
	if lcFetch(p, true) != 0 {
		say("쌓아 띄움 보류 %s: 기본 가지를 읽지 못함(%s)", c, FR)
		return ov, "원격 병합 줄 못 읽음"
	}
	why, chain := stackJudge(r, "앞 레인", fronts, true)
	if why != "" {
		STACK, STREF = s, sr
		return ov, why
	}
	bBranch = FB
	top, tp, _ := strings.Cut(STACK, "@")
	var rest []Row
	for _, x := range ov {
		if block(x) && has(chain, tmap(x.F(ovLane))) {
			say("쌓아 띄움 겹침 %s: %s (%s) — 앞 레인 %s @%s 위에 쌓아 띄움, 착지를 기다리지 않음", c, x.F(ovLane), x.F(ovKeys), top, head(tp, 8))
			continue
		}
		rest = append(rest, x)
	}
	return rest, ""
}

// stackNot <overlap.tsv 줄>: 겹침 대기 비고 꼬리 — 겹침 길 쌓아 띄움을 못 한 까닭(「 — 쌓지 않음: 앞 레인 A 감사 전(…)」), 없으면 빈 값
func stackNot(w Row) string {
	if v := dash(w.F(wtStack)); v != "-" {
		return " — 쌓지 않음: " + v
	}
	return ""
}

// stackAfter <선행 칸>: 쌓은 앞 레인이 선행 칸에 없으면 더한 값 — 겹침으로 쌓은 앞 레인도 선행과 같은 자리에 두어 상태 표시·다시 쌓기·
// 완료가 서 있나(auStands)·다음 바퀴 겹침 사슬이 선행 사슬과 똑같이 읽게 한다. 쌓지 않았거나 이미 있으면 그대로
func stackAfter(after string) string {
	pred, _, ok := strings.Cut(STACK, "@")
	if !ok {
		return after
	}
	for _, a := range words(after) {
		if n, _ := afterAt(a, ""); tmap(n) == pred {
			return after
		}
	}
	if dash(after) == "-" {
		return pred
	}
	return after + "," + pred
}

// stackAfterPut <레인> <줄 ID> <선행 칸>: 대기열 그 줄(줄 ID까지 같은 것)의 선행 칸을 바꾼다(잠금 안)
func stackAfterPut(lane, rid, after string) {
	rc := withQ(func() {
		rs := qRowsW()
		for i, x := range rs {
			if x.F(qName) == lane && x.F(qRID) == rid {
				rs[i] = x.Set(qAfter, after)
			}
		}
		if err := writeAtomic(Q, rowsText(rs)); err != nil {
			say("경고: 쌓은 앞 레인을 %s 선행 칸에 못 씀: %v", lane, err)
		}
	})
	if rc != 0 {
		say("경고: 쌓은 앞 레인을 %s 선행 칸에 못 씀(대기열 잠금 %d)", lane, rc)
	}
}

// stackSec <레인> <14칸 출처> <기본 가지 참조>: run 지시문 끝 쌓아 띄움 절(먼저 띄움 절 자리)
func stackSec(lane string, em relMode, base string) string {
	pred, p, _ := strings.Cut(STACK, "@")
	b := strings.TrimPrefix(base, "origin/")
	first := ""
	switch em {
	case mParked:
		first = "0. 이 작업 트리는 주차한 가지(준비 커밋)에서 만들었다. 먼저 `git fetch origin && git rebase " + p + "` — 선행 커밋 위로(origin/" + b + " 로 rebase하지 않는다). 충돌은 양쪽 내용을 살려 푼다.\n"
	case mBounced:
		first = "0. 위 반송·다시 쌓기 절 2의 rebase 기준 `origin/" + b + "` 대신 선행 커밋 `" + p + "`(다시 쌓기 절이면 `git rebase --onto " + p + " <옛 선행 커밋>`). 그 밖은 그 절 그대로.\n"
	}
	if q := qrow(lane); q != nil && stackAfter(q.F(qAfter)) != q.F(qAfter) { // 겹침 길(stackOverlap) — 지휘가 선행으로 적지 않은 앞 레인
		first = "선행 " + pred + "는 지휘가 선행으로 적지 않았지만 이 레인과 같은 파일을 고치는 앞 레인이다 — hc-fill이 대기열 선행 자리에 적었다. 같은 파일의 자기 몫은 고치되 " + pred + "가 바꾼 부분은 그대로 둔다.\n" + first
	}
	why := "선행 " + pred + "가 감사를 통과해 병합 줄에 제출됐다(커밋 " + p + "). hc-fill이 그 착지를 기다리지 않고"
	if dash(STREF) == "-" { // 쌓는 때 「완료」(stackJudge 완료 길) — 앞 레인 승인 전
		why = "선행 " + pred + "가 완료 보고를 냈다(커밋 " + p + "). 앞 레인은 아직 감사 전이다 — 앞 레인 커밋이 바뀌면 다시 쌓는다(hc-fill이 이 레인을 새 바탕으로 이어 띄운다), 앞 레인이 고친 줄은 고치지 않는다. " +
			"완료 보고를 내도 앞 레인이 승인될 때까지 이 레인 감사는 열리지 않는다(「앞 레인 감사 기다림」 — 완료 보고 뒤 그대로 기다린다). hc-fill이 앞 레인 감사·착지를 기다리지 않고"
	} else if r := stackRec(lane); r != nil && r.F(skState) == "restack" && r.NF() >= skFrom && r.F(skP) == p { // 다시 쌓기 이어 띄움(stackdone.go)
		first = stackMoveStep(pred, r.F(skFrom), p, head(p, 12)) + first
	}
	return fmt.Sprintf("\n## 쌓아 띄움 — 기준은 선행 %[1]s %[2]s(아직 %[3]s에 없음) (hc-fill, %[4]s)\n"+
		"%[7]s 그 커밋 위에서 이 레인을 띄웠다(레인 환경 HC_LANE_STACK=%[1]s@%[5]s).\n"+
		"%[6]s"+
		"1. 위 지시문의 본 작업을 끝까지 하고 감사·착지 절차대로 완료 보고 → 판정 → land(제출)까지 한다. 이 레인의 범위는 %[2]s..HEAD다 — 감사·승인도 그 범위만 본다.\n"+
		"2. 선행 %[1]s의 파일·커밋은 고치지 않는다. 선행 쪽을 고쳐야 하면 hc-lane report 막힘 - \"선행 %[1]s 쪽 수정 필요: <까닭>\" 을 부르고 멈춘다.\n"+
		"3. `git rebase origin/%[3]s` 하지 않는다(선행 커밋이 범위에 섞인다). 병합기가 선행 다음 차례로 넣고, 선행이 반송되면 이 제출은 주차돼 hc-fill이 다시 쌓는다.\n",
		pred, head(p, 8), b, time.Now().Format("2006-01-02 15:04"), p, first, why)
}

// stackMoveStep <앞 레인> <옛 바탕 C> <새 바탕(커밋·참조)> <새 바탕 글>: 다시 쌓기 이어 띄움의 첫 단계 — 자기 커밋만(C..HEAD) 새 바탕 위로
func stackMoveStep(pred, from, onto, label string) string {
	return "0. 다시 쌓기: 앞 레인 " + pred + "가 바뀌어(바탕이던 완료 커밋 " + head(from, 8) + " → " + label + ") hc-fill이 이 레인을 같은 작업 트리로 이어 띄웠다. 먼저 `git fetch origin && git rebase --onto " + onto + " " + from + "` — 자기 커밋만 옮긴다. " +
		"충돌은 양쪽 내용을 살려 풀고(앞 레인 쪽 줄은 앞 레인 것을 따른다) 고친 파일을 경로로 git add 한 뒤 git rebase --continue. stash·rebase --skip·--abort 금지. 그 뒤 저장소 검증을 다시 하고 완료 보고(본 작업을 처음부터 다시 하지 않는다).\n"
}

// stackMainSec <레인>: 다시 쌓기가 기본 가지 위로일 때(restack-main — 앞 레인이 빠졌거나 다른 커밋으로 착지) 이어 띄울 run 지시문 끝 절. 쌓인 레인이 아니다(HC_LANE_STACK 없음)
func stackMainSec(r Row, base string) string {
	b := strings.TrimPrefix(strings.TrimPrefix(base, "origin/"), "refs/heads/")
	return "\n## 쌓아 띄움 풀림 — 기본 가지 위로 다시 쌓기 (hc-fill, " + time.Now().Format("2006-01-02 15:04") + ")\n" +
		stackMoveStep(r.F(skPred), r.F(skFrom), "origin/"+b, "origin/"+b) +
		"1. 이제 쌓인 레인이 아니다 — 범위는 기본 가지와의 갈래점부터다. 위 지시문의 감사·착지 절차대로 완료 보고 → 판정 → land.\n"
}

// stackNote <레인>: ls·status 한 마디
func stackNote(lane string) string {
	r := stackRec(lane)
	if r == nil {
		return "쌓아 띄움"
	}
	switch r.F(skState) {
	case "parked":
		return "쌓아 띄움 — 주차(선행 " + r.F(skPred) + " 반송)"
	case "restacked":
		return "다시 쌓음(선행 " + r.F(skPred) + " " + head(r.F(skP), 8) + ")"
	case "rebased-main":
		return "다시 쌓음(선행 빠짐 — 기본 가지 위로)"
	case "done":
		return "쌓아 띄움(앞 레인 " + r.F(skPred) + " @" + head(r.F(skP), 8) + " · 감사 전)"
	case "restack":
		return "다시 쌓는 중(앞 레인 " + r.F(skPred) + " 고침 " + head(r.F(skFrom), 8) + " → " + head(r.F(skP), 8) + " — 완료 보고 뒤 이어 띄움)"
	case "restack-main":
		return "다시 쌓는 중(앞 레인 " + r.F(skPred) + " 빠짐 — 완료 보고 뒤 기본 가지 위로 이어 띄움)"
	}
	if e, ok := rowEnd(qrow(r.F(skPred))); ok && e.Kind == endLanded { // 선행 줄 끝(rowend.go)이 착지 — 착지 커밋(모르면 쌓은 커밋)
		ref := e.Ref
		if ref == "-" {
			ref = head(r.F(skP), 8)
		}
		return "쌓아 띄움(선행 " + r.F(skPred) + " " + ref + " 착지)"
	}
	return "쌓아 띄움(선행 " + r.F(skPred) + " " + head(r.F(skP), 8) + " 제출됨)"
}

// doneLong <마지막 사건>: 마지막 보고가 1분 넘게 전의 완료 — 1분 안이면 레인이 사건을 적은 뒤(prePost) 표식을 올리는(donePost)
// 중일 수 있어 아직 표식 없음으로 치지 않는다(감사 atpfyf7-k84zpm L-2)
func doneLong(le string) bool {
	return evF(le, evState) == "완료" && evF(le, evTime) < time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05Z")
}
