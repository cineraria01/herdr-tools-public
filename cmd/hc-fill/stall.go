package main

// 완료 뒤 멈춤 알림(Go 판에서 더함) — run 바퀴가 audit_tick 다음에 stallTick을 부른다

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/atomic"
	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/tri"
)

// stallDone <대기열 줄> <완료 사건> <완료 sha>: 멈춤이 아니라 끝난 레인인가 — (끝남, 모름)(2026-11-21 헛알림 — flaky-land 1420분·
// land-turn-short 3999분 등 넷 다 터미널이 닫혔거나 착지할 것이 없었다). ① ls의 「끝남」(그 주소에 그 이름 터미널 없음) ② 커밋 없는 완료
// (사건 글 「커밋 0」) ③ 완료 sha가 이 기계 클론의 기본 브랜치에 들어 있음(조사만 한 레인은 sha가 띄울 때 기준이라 여기 걸린다)
// ④ 병합기가 맡음(stallMerger). ③을 모르면(fetch·merge-base 실패) 지금처럼 알리지 않는다. ④를 모르면(병합기 참조를 못 읽음) 알리되
// 글에 「(착지 판정 못 함)」(2026-11-22 stall-false-alarm). 그 sha가 이 클론에 없으면(남의 기계에만 있는 커밋) 기본 브랜치에도 없다
func stallDone(q Row, ev, sha string) (bool, bool) {
	if !lalive(q.F(qAddr), q.F(qName)) || strings.Contains(evF(ev, evMsg), "커밋 0") {
		return true, false
	}
	if doneInMain(q.F(qProj), sha) != tri.No { // 들었거나 모름(알리지 않는다) — 줄 끝(doneEnd)과 같은 판정(donestale.go)
		return true, false
	}
	return stallMerger(q, ev, sha)
}

// stallMerger <대기열 줄> <완료 사건> <완료 sha>: 병합기가 그 레인을 맡았나 — (맡음, 모름)(2026-11-22 헛알림 둘 — d1-inbox-claim은
// 병합기 묶음 착지로 들어갔고(rebase해 완료 sha가 기본 브랜치의 조상이 아님), sv-shell-remove-reland 완료 sha는 반송된 뒤 자동 다시
// 맞춤이 이어받았다). (a) 착지: 레인 표식 refs/hc-landed/<레인>/<초>가 그 줄 접수(없으면 완료) 뒤이고 기본 브랜치에 듦 — 병합기는
// 묶음이어도 구성원마다 refs/merge-done/<레인>과 이 표식을 한 원자 push로 둔다(result.go done) (b) 줄에 있음: 큐 refs/merge-queue/
// *-<레인>이나 그 sha의 큐 항목(착지 중 표식 refs/herdr/landing은 큐 항목이 있을 때만 착지 중 — internal/landing) (c) 반송 뒤
// 이어받음: refs/merge-failed/<이름>이 그 sha이고 reland.tsv에 그 이름의 「보냄」(원래 실행에 맡겨 다시 내기를 기다림 — 안 내면 같은
// 이름 다시 띄움)이나 옛 판 「넣음」(다시 맞춤 레인). 다시 띄움은 줄이 반송됨 대기라 여기 오지 않는다. 반송 큐 이름의 레인 칸은 가지
// 이름일 수 있어 sha로 맞춘다.
// 원격 없는 저장소(기본이 refs/heads/)에는 병합기가 없다. lcFetch가 FR·FB를 채운 뒤 부른다.
// (a)는 onlandHit — 표식에 더해 기본 브랜치의 접수 뒤 커밋 제목 머리 「<이름>:」도 착지로 본다(2026-11-22 지휘 — clean-renamed-submit 등
// 착지한 레인에 경보). 이름은 레인 이름과 그 레인이 낸 이름(stallNames). refs/merge-done/<레인>은 hc-landed 표식과 한 push라 따로 보지
// 않는다(시각이 없어 같은 이름 옛 기록을 이번 착지로 볼 수 있다)
func stallMerger(q Row, ev, sha string) (bool, bool) {
	if !strings.HasPrefix(FB, "origin/") {
		return false, false
	}
	p, n := q.F(qProj), q.F(qName)
	st, ok := since(n)
	if !ok {
		t, err := time.Parse("2006-01-02T15:04:05Z", evF(ev, evTime))
		if err != nil {
			return false, true
		}
		st = fmt.Sprint(t.Unix())
	}
	lns, unk := stallNames(q)
	for _, ln := range lns {
		lms, lmf := LMS, LMFROM // lmark(onlandHit 안)는 선행 판정용 전역을 쓴다 — 이 바퀴의 다른 판정을 흐리지 않게 되돌린다
		_, hit := onlandHit(ln, int64(num(st)))
		LMS, LMFROM = lms, lmf
		switch hit {
		case tri.Yes:
			return true, false
		case tri.Unknown:
			unk = true
		case tri.No:
		}
	}
	same := func(full string) bool { return len(sha) >= 7 && strings.HasPrefix(full, sha) }
	switch mqueued(p, n) {
	case 0:
		return true, false
	case 2:
		unk = true
	default:
		for _, r := range MQS {
			if r.F(mqProj) == p && strings.HasPrefix(r.F(mqRef), "refs/merge-queue/") && same(r.F(mqSHA)) {
				return true, false
			}
		}
	}
	o, rc2 := run("git", "-C", FR, "ls-remote", "origin", "refs/merge-failed/*")
	if rc2 != 0 {
		return false, true
	}
	var names []string
	for _, l := range lines(o) {
		if f := fields(l); len(f) == 2 && same(f[0]) {
			names = append(names, strings.TrimPrefix(f[1], "refs/merge-failed/"))
		}
	}
	if len(names) > 0 {
		for _, b := range bnNow() { // 그 반송이 열려 있다(누가 고치는 중 — bounce_state.go). 닫힌 반송의 옛 「보냄」은 이어받음이 아니다(병합 재감사 낮음 10)
			if has(names, b.N) && b.open() {
				return true, false
			}
		}
	}
	return false, unk
}

// stallNames <대기열 줄>: 그 레인이 착지에 쓸 수 있는 이름들 — 레인 이름, 다시 맞춤 레인이면 reland.tsv의 원래 레인·바탕(HC_LANE=<원래>로
// 낸다), 이 클론의 가지 설정 branch.<레인>.hcLane(hc-lane이 이름 바꿔 낸 제출에 남김 — 이 기계 레인만 보인다). 설정 조회가 「없음」(종료 1)
// 말고 실패하면 모름
func stallNames(q Row) ([]string, bool) {
	n := q.F(qName)
	names := []string{n}
	b, _, err := atomic.Read(DATA + "/reland.tsv")
	for _, l := range lines(string(b)) {
		if r := splitRow(l); r.F(rlArg) == n && r.F(rlWhat) == "넣음" {
			names = append(names, r.F(rlLane), r.F(rlBase))
		}
	}
	o, rc := run("git", "-C", FR, "config", "--get", "branch."+n+".hcLane")
	switch v := strings.TrimSpace(o); {
	case rc == 0 && okname(v):
		names = append(names, v)
	case rc != 1:
		return uniqOK(names), true
	}
	return uniqOK(names), err != nil
}

// uniqOK: 겹침·빈 값·이름 꼴이 아닌 것을 뺀다
func uniqOK(a []string) []string {
	var out []string
	for _, s := range uniq(a) {
		if okname(s) {
			out = append(out, s)
		}
	}
	return out
}

// laneWait <대기열 줄> <마지막 감사 차수 줄|nil> <그 레인 실행> <병합기 살아 있음 기록> <기록 있나> <도는 묶음 덧말>: 대기열이 스스로 세워
// 둔 정상 기다림 한 칸(opsstate.Lane.Wait, nil = 아님) — 상태 한 장(lane-long·status)과 완료 뒤 멈춤(stallTick)이 이 한 곳에서 읽는다.
// 새 정상 기다림은 여기 한 갈래로 더한다(멈춤 판정마다 빼는 목록을 따로 두지 않는다 — ht-stall-one-wait). 병합 줄이 먼저(제출한 레인은
// 보류가 풀린 뒤다). 감사 차수는 자동 감사 줄만
func laneWait(q, ar Row, run string, ma maRow, maOK bool, bat string) *opsstate.WaitOn {
	if pos, _, _ := maPos(ma, maOK, q.F(qName)); ma.St == "alive" && (pos > 0 || bat != "") {
		return &opsstate.WaitOn{Kind: opsstate.WaitMerge}
	}
	// 쌓는 때 「완료」 — 그 실행이 완료·기다림 보고를 낸 뒤 앞 레인 승인·다시 쌓기를 기다려 감사 차수를 일부러 열지 않음(stackdone.go aOpen 관문).
	// 완료 전 일하는 동안은 기다림이 아니다(「같은 단계 오래」가 봐야 한다 — 감사 atpcbp0 중간)
	if n := q.F(qName); q.F(qAudit) == "auto" && run != "" && stackHold(n) != "" {
		if st := evF(runlast(n, q.F(qAddr), run, ""), evState); st == "완료" || st == "기다림" {
			return &opsstate.WaitOn{Kind: opsstate.WaitPred, On: stackRec(n).F(skPred)}
		}
	}
	if q.F(qAudit) != "auto" || ar.NF() < atNF {
		return nil
	}
	if k, p := aWaitOf(ar); k == hwPred {
		return &opsstate.WaitOn{Kind: opsstate.WaitPred, On: p}
	}
	// 가져간 fix 판정을 고치는 중 — 「수거 뒤」 확인(takenfix.go aFixIdle)이 맡은 차수: 수거됨·판정 fix·tk= 있음·fixgo 아님(손 뗀 줄은
	// 아님)·그 레인 실행의 차수(다른 실행의 옛 줄은 아님 — 감사 atpa2bf). 그 확인이 고치지 않는 쉼을 다시 깨우고 한 번 알린다(fixidle 뒤도
	// 그 한 문 — 한 일에 알림 한 문, ht-stall-taken-fix)
	fl := dash(ar.F(atFlags))
	if ar.F(atState) == "taken" && ar.F(atVerdict) == "fix" && flagVal(fl, "tk") != "" && !inlist("fixgo", fl) && run != "" && ar.F(atRun) == run {
		return &opsstate.WaitOn{Kind: opsstate.WaitFix, On: ar.F(atID)}
	}
	return nil
}

// laneWaitVerify <주소> <이름> <hc 상태> <단계 나이> <지금>: 정상 기다림의 검증 갈래(laneWait와 같은 한 곳 — 레인 터미널을 hc get 한 번 읽어야 해서
// 따로 부른다): 같은 단계가 state_stage분 넘은 일하는 레인이 검증 부하 관문(꼬리표 verify_wait)이나 검증 잠금(verify_lock)에서 기다리면
// (status와 같은 글 stVWait) 그 기다림, 아니면 nil
func laneWaitVerify(addr, name, live string, age *int, now time.Time) *opsstate.WaitOn {
	if th := knobInt("state_stage"); live != "working" || th <= 0 || age == nil || *age < th*60 {
		return nil
	}
	if w := stVWait(addr, name, live, now); w != "" {
		return &opsstate.WaitOn{Kind: opsstate.WaitVerify, On: w}
	}
	return nil
}

// vlText: 꼬리표 verify_lock 「<기다림 시작>:<잰 때>」(유닉스 초 — 검증 본문이 같은 기계의 다른 검증이 쥔 잠금을 기다리는 동안 15초마다,
// tests/repo/verify verifyLock) → 「검증 잠금 대기(n분째)」. 없음·꼴 틀림·묵음(vwFresh)이면 빈 값 — stVWait가 부하 관문 다음으로 읽어
// 이 문(laneWaitVerify)과 단계 글이 같이 쓴다(감사 atpg2s5 낮음 1, 조사 J-7)
func vlText(v string, now time.Time) string {
	f := strings.Split(v, ":")
	if len(f) != 2 {
		return ""
	}
	t0, e1 := strconv.ParseInt(f[0], 10, 64)
	at, e2 := strconv.ParseInt(f[1], 10, 64)
	if e1 != nil || e2 != nil || now.Unix()-at > vwFresh {
		return ""
	}
	return fmt.Sprintf("검증 잠금 대기(%d분째)", max(0, now.Unix()-t0)/60)
}

// laneWaitEnd <감사 차수 줄>: 그 차수에서 대기열이 세운 기다림이 끝난 늦은 시각(유닉스 초, 없으면 0) — 보류가 풀린 때(16칸 hwe=,
// ht-stall-after-hold), 끝 상태 차수면 마지막 수거 확인·깨운 시각(13·14칸 — 감사가 오래 걸려 수거 직후 착지 중인 레인), 「수거 뒤」가
// 맡던 fix 차수면 수거 시각(tk= — fixgo 뒤는 그 뒤 보고가 있어 사건이 늦다). 완료 뒤 멈춤 시계와 상태 한 장 단계 나이가 사건 시각과 이것
// 가운데 늦은 것부터 센다(열린 차수의 13칸은 바퀴마다 새로 적혀 시계에 넣지 않는다)
func laneWaitEnd(r Row) int64 {
	if r.NF() < atNF {
		return 0
	}
	fl := dash(r.F(atFlags))
	cs := []string{aWaitEnd(r)}
	if aterm(r.F(atState)) {
		cs = append(cs, r.F(atChecked), r.F(atWoke))
		if r.F(atState) == "taken" && r.F(atVerdict) == "fix" && !inlist("fixgo", fl) {
			cs = append(cs, flagVal(fl, "tk"))
		}
	}
	var e int64
	for _, c := range cs {
		if isDigits(c) {
			e = max(e, int64(atoi10(c)))
		}
	}
	return e
}

// stallTick(Go 판에서 더함 — 받은편지 레인이 「완료 — 감사 기다림」으로 9시간 멈춘 일 뒤): up 줄(감사 줄 빼고)의 그 실행 마지막
// 사건이 「완료 <sha>」(sha 없음·「-」은 뺀다)이고 그 시각 뒤로 감사·착지·제출 없이 설정 done_stall분(기본 60, 0이면 끔) 지났으면 그 레인 주인 지휘에
// 한 번(키 hf:<레인>:stall:<완료 sha> — hc-lane이 한 번만 보낸다). 그 줄과 알림 시각을 stall.tsv에 적어(donestale.go) 그대로면 advise가
// 단계를 올린다(done-stall@2·@3). 끝 칸이 적힌 줄(rowend.go)은 안 본다. 정상 기다림(laneWait — 상태 한 장 Lane.Wait와 같은 값)이면 알리지 않는다.
// 그 sha 차수가 끝 상태가 아니면(감사 중) 알리지 않는다. 끝난 레인·병합기가 맡은 레인(stallDone)도 알리지 않는다. 시계는 완료와
// laneWaitEnd 가운데 늦은 것부터(상태 한 장 단계 나이와 같은 시계).
// dry-run·사건 못 읽음·끊긴 기계는 건너뜀. run 바퀴가 audit_tick 다음에 부른다
func stallTick() {
	// 병합기 살아 있음(mergeralive.go)을 먼저 — stallMerger가 「큐에 있음 = 병합기가 맡음」으로 보는 것은 병합기가 살아 있을 때만 맞다
	mergerAliveTick()
	unreachTick()   // 레인 있는 기계가 오래 닿지 않음(unreach.go)
	thenCheckTick() // 착지한 줄의 이어 붙인 단계가 착지에 없음(thencheck.go)
	deadTick()      // 떠 있음 줄의 터미널이 없어졌는데 끝 보고가 없음 — 꺼져 죽음(revive.go)
	// 배경 일 기다림(턴 끝인데 안에서 일이 돎)은 바퀴 앞 restTick이 이미 물었다(restdoor.go) — 아래 손댈 것이 그 값을 읽는다
	hangTick(time.Now())     // 「생각 중」에 멈춤·배경 셸이 소리 없이 죽음(hang.go)
	adviseTick(time.Now())   // 지금 손댈 것에 새 항목이면 사건 한 번(advise.go)
	opsAgentTick(time.Now()) // 켜져 있고 새 손댈 것이 있으면 운영 에이전트 한 바퀴, 도는 것은 끝을 본다(opsagent.go)
	lim := auMinutes("done_stall", 60)
	if lim == 0 || dry || EVBAD || !nonEmpty(Q) {
		return
	}
	unk := evUnk()
	at := readRows(AT)
	now := time.Now()
	mr, bats := maLoad(), map[string]map[string]string{} // 정상 기다림의 병합 줄 — 상태 한 장과 같은 기록(mergerAliveTick이 이 바퀴에 적음)
	// 지금 멈춘 줄(stallFile — donestale.go). 바퀴마다 다시 써 풀린 줄은 빠진다
	var stalled []Row
	defer func() {
		if err := writeAtomic(stallFile(), rowsText(stalled)); err != nil {
			fmt.Fprintf(os.Stderr, "hc-fill: 완료 뒤 멈춤 기록: %v\n", err)
		}
	}()
	for _, q := range qRows() {
		n, m, a := q.F(qName), q.F(qMach), q.F(qAddr)
		if q.F(qState) != "up" || strings.HasPrefix(q.F(qAudit), "audit=") || n == "" {
			continue
		}
		if _, ended := rowEnd(q); ended { // 끝 칸이 적힌 줄(rowend.go — 완료 sha가 기본 가지에 든 줄 등)은 멈춤이 아니다
			continue
		}
		if m != LOCAL && (!connHas(m) || has(unk, m)) {
			continue
		}
		l := joblast(n, a, "")
		if evF(l, evState) != "완료" {
			continue
		}
		t0, err := time.Parse("2006-01-02T15:04:05Z", evF(l, evTime))
		if err != nil {
			continue
		}
		s, open, rep := evF(l, evSHA), false, t0.Unix()
		if s == "" || s == "-" { // 커밋 없는 완료(감사·조사 레인의 「완료 -」) — 감사할 것도 착지할 것도 없다(2026-11-23 stall-no-sha)
			continue
		}
		p := q.F(qProj)
		ma, maOK := mr[p]
		if _, ok := bats[p]; !ok {
			bats[p] = mqBatch(ma, now)
		}
		if laneWait(q, alast(n), evF(l, evRun), ma, maOK, bats[p][n]) != nil {
			continue // 정상 기다림 — 기다리는 대상(병합 줄·선행·수거 뒤 확인)의 항목이 본다
		}
		for _, r := range at {
			if r.NF() < atNF || r.F(atLane) != n || !auSameRound(r, s) {
				continue
			}
			if !aterm(r.F(atState)) { // 감사 중
				open = true
				break
			}
			if e := laneWaitEnd(r); e > t0.Unix() {
				t0 = time.Unix(e, 0)
			}
		}
		if e := stackWaitEnd(n); e > t0.Unix() { // 앞 레인 승인으로 감사 관문이 풀린 때부터(stackdone.go)
			t0 = time.Unix(e, 0)
		}
		mins := int(now.Sub(t0) / time.Minute)
		if open || mins < lim {
			continue
		}
		done, unk := stallDone(q, l, s)
		if done {
			continue
		}
		tail := ""
		if unk {
			tail = " (착지 판정 못 함)"
		}
		// 움직이는 레인(working, 또는 턴 끝인데 안에서 일이 돎 — 쉼 한 문 restdoor.go moving)은 멈춘 것이 아니다: 완료 뒤 검증·감사를
		// 돌리는 중(조사 J-8 — 12-02 「완료 뒤 멈춤 60분째」인데 레인은 검증 중이었다). 턴 끝인데 쉼 모름이면 이 바퀴는 미룸
		mvg, unkg, _ := moving(a)
		if mvg || unkg {
			continue
		}
		own := dash(q.F(qOwner))
		if _, _, inbox := replyOf(q.F(qReply)); inbox {
			own = "-"
		}
		// 완료 뒤 답(지휘 지시·자동 다시 맞춤·대기열 제출 넘김)을 받았으면 멈춤이 아니라 그 답 뒤 움직임을 본다 — 상태 한 장 단계 글과 같은
		// 판정(movedAfter, ht-lane-moved: 지휘 note 뒤 새 커밋 둘·배경 검증 중인 레인에 「완료 뒤 멈춤 — 60분째」). 답 뒤 working이거나
		// 커밋이 있으면 다음 완료를 기다리고, 답 뒤 같은 단계 오래(state_stage)분 아무것도 없으면 멈춤과 다른 키로 한 번
		if mv := movedAfter(q, rep, laneCwd(a, q.F(qProj), m, n), readRows(DATA+"/reland.tsv")); mv.Who != "" {
			am, th := int(now.Sub(mv.At)/time.Minute), knobInt("state_stage")
			if th == 0 { // 같은 단계 오래를 껐으면 완료 뒤 멈춤 문턱으로(0이 「바로」가 되지 않게 — 감사 atpclnw 낮음 4)
				th = lim
			}
			if mv.moving(alive(a)) || am < th {
				continue
			}
			by := "답 뒤 안 움직임 — " + mv.Who
			if mv.Who == lmCoord {
				by = "지휘 답 뒤 안 움직임 — 지휘 지시"
			}
			aesc(n, own, fmt.Sprintf("%s %s %s 뒤 %d분째 새 커밋 없고 쉼 (%s, 완료 %s)%s", n, by, mv.At.Local().Format("15:04"), am, a, head(s, 8), tail),
				fmt.Sprintf("hf:%s:stall-ans:%s:%d", n, s, mv.At.Unix()))
			continue
		}
		what := "감사·착지" // 자동 감사 줄(감사 칸 auto)만 감사를 기다린다 — 그 밖(no-audit·감사 꺼짐·받은편지)은 착지만
		if q.F(qAudit) != "auto" {
			what = "착지"
		}
		aesc(n, own, fmt.Sprintf("%s 완료 뒤 멈춤 — %d분째 %s 없음 (%s, 완료 %s)%s", n, mins, what, a, head(s, 8), tail), "hf:"+n+":stall:"+s)
		// 올린 단계는 advise 길이(opsstate stallItem — 2단계 주인, 3단계 프로젝트 대표·상황판 맨 위). 시계는 1단계 알림 때(문턱을 넘은 때)부터
		stalled = append(stalled, Row{n, s, strconv.FormatInt(t0.Unix()+int64(lim)*60, 10)})
	}
}
