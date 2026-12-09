package main

// state 명령(2026-11-24 ops-state, docs/ops/state.md — 지휘가 전체를 보려고 명령 예닐곱 개를 손으로 맞췄다): 상태 한 장을 사람용·json으로.
// 읽기만 한다(잠금·상태 파일 쓰기 없음). 재료는 run 바퀴가 남긴 기록(load.tsv 기계 부하·자리·까닭, merger-alive.tsv 병합기, last.tsv
// 레인 마지막 사건, tick.tsv 바퀴 시각)을 다시 쓰고, 새로 부르는 것은 hc ls·hc machine ls 한 번씩(레인 살아 있음·기계 연결·감시)과
// 배포 밀림을 셀 git rev-list(기계 판마다 한 번)뿐이다. 묶고 고르는 것은 internal/opsstate.

import (
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/journal"
	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/resident"
)

func init() { register("state", stateCmd) }

// stateCmd: state [--json] [--all] — 기본은 추린 것(opsstate.Trim, 끝난 레인 창 손잡이 state_done), --all은 전체.
// 지문은 늘 추린 것으로(--all도 같은 지문), 눈에 띄는 것은 보이는 것으로
func stateCmd(args []string) {
	js, all := false, false
	for _, a := range args {
		switch {
		case a == "--json" && !js:
			js = true
		case a == "--all" && !all:
			all = true
		default:
			usage()
		}
	}
	s, f := stateCollectF(time.Now())
	th := stateThresholds()
	tr := opsstate.Trim(s, knobInt("state_done"))
	hf := stateHandle(f)
	stateAttn(&tr, f, th, hf)
	tr.Fingerprint = opsstate.Fingerprint(tr)
	if all {
		stateAttn(&s, f, th, hf)
		s.Fingerprint = tr.Fingerprint
	} else {
		s = tr
	}
	var err error
	if js {
		err = opsstate.JSON(os.Stdout, s)
	} else {
		err = opsstate.Human(os.Stdout, s)
	}
	if err != nil {
		die("%v", err)
	}
	exit(0)
}

// stateNotable: 눈에 띄는 것 = 지금 손댈 것(hc-fill advise, docs/ops/advise.md)의 요약 한 줄씩 — 같은 판정을 두 군데 두지 않는다.
// 이 기계 상주 판 점검 결과(hc-sweep이 쓴 한 장 — docs/hc-sweep/resident.md)는 f.Resident로 들어간다
func stateNotable(s opsstate.State, f opsstate.Facts, th opsstate.Thresholds) []string {
	return opsstate.Summaries(opsstate.Advise(s, f, th))
}

// stateAttn: 눈에 띄는 것과 봐야 할 것(attention[] — docs/ops/auto-handle.md)을 손댈 것 한 번으로 — 화면 목록의 손댈 것 몫이 hc-fill advise와 같다
func stateAttn(s *opsstate.State, f opsstate.Facts, th opsstate.Thresholds, hf opsstate.HandleFacts) {
	it := opsstate.Advise(*s, f, th)
	s.Notable = opsstate.Summaries(it)
	s.Attention = opsstate.Attention(*s, it, attnTh(), hf)
}

// attnTh: 기계 문턱 손잡이(화면·hc-sweep·대기열이 같은 값 — 이름은 화면 것 그대로)
func attnTh() opsstate.AttnTh {
	return opsstate.AttnTh{SSDCritPct: knobInt("web_ssd_crit_pct"), SSDCritGB: knobInt("web_ssd_crit_gb"),
		SSDWarnPct: knobInt("web_ssd_warn_pct"), MemWarnPct: knobInt("web_mem_warn_pct")}
}

// stateHandle: 처리 상태 재료 — 일지(f.Acts, 창 advise_claim)·운영 에이전트 상태(도는 실행·사람에게 넘긴 열쇠)·끊김 기록(reach.tsv)·unreach.
// 못 읽은 것은 비워 둔다(그 항목은 none — 추측으로 채우지 않는다)
func stateHandle(f opsstate.Facts) opsstate.HandleFacts {
	h := opsstate.HandleFacts{Acts: f.Acts, Win: time.Duration(knobInt("advise_claim")) * time.Minute, Asked: map[string]bool{},
		DownSince: map[string]time.Time{}, Unreach: time.Duration(knobInt("unreach")) * time.Minute}
	if st, err := oaLoad(); err == nil {
		if st.Run != nil {
			h.AgentID, h.AgentKeys = st.Run.ID, st.Run.Keys
		}
		for k, v := range st.Keys {
			if v != nil && v.Asked {
				h.Asked[k] = true
			}
		}
	}
	for m, x := range reachLoad() {
		if x.St == "down" && x.Since > 0 {
			h.DownSince[m] = time.Unix(x.Since, 0)
		}
	}
	return h
}

func stateThresholds() opsstate.Thresholds {
	return opsstate.Thresholds{StageMin: knobInt("state_stage"),
		IdleMin: knobInt("idle"), WaitMin: knobInt("advise_wait"), SlowMin: knobInt("advise_merge_slow"),
		PinMin: knobInt("advise_pinned"), SpecMiss: knobInt("advise_spec_miss"),
		Age: opsstate.AgeTh{Overlap1: knobInt("age_overlap1"), Overlap2: knobInt("age_overlap2"), Early: knobInt("age_early"),
			Seat: knobInt("age_seat"), Merge1: knobInt("age_merge1"), Merge2: knobInt("age_merge2"),
			Blocked2: knobInt("age_blocked2"), Blocked3: knobInt("age_blocked3"), Done: adviseDoneMin(), BgLeft: knobInt("age_bg_left")}}
}

// stateUpLane: 떠 있는(up) 대기열 줄 하나 → 상태 한 장의 레인(stateCollectF의 한 단계). x는 last.tsv 줄(없으면 nil), live는 stLive,
// ma·maOK는 그 프로젝트 병합기 살아 있음 기록(바퀴가 읽은 큐 — 차례), bat은 도는 묶음 덧말(mqBatch, 아니면 빈 값), led는 다시 맞춤 장부
// (아직 열린 반송의 글 stBounce — 원격 반송 참조는 읽지 않아 장부에 줄이 없는 반송의 글은 status만 보인다). 끝남·단계·Done은 줄의 끝 칸만(rowEnd).
// cwd는 그 터미널 폴더(모르면 빈 값), mv는 Facts.Moving — 막힘 줄이면 막힘 뒤 사실(stAns)을 한 번 읽어 단계 글과 mv에 함께 쓴다
func stateUpLane(r Row, x Row, live, cwd string, ma maRow, maOK bool, bat string, led []Row, see stSee, mv map[string]string, now time.Time) opsstate.Lane {
	name := r.F(qName)
	pos, known, bySub := maPos(ma, maOK, name)
	if !known {
		pos = -1 // stIn.Pos: −1 = 줄을 못 읽음
	}
	rv, bg := restLive(r.F(qAddr), name, live) // 턴 끝의 쉼 판정과 활동의 까닭(lane-bg-left 근거) — 쉼 한 문(restdoor.go)
	in := stIn{State: r.F(qState), Mode: rowMode(r), Lane: name, Last: x, Pos: pos, BySub: bySub, Batch: bat, Live: live, Rest: rv}
	var ar Row // 마지막 감사 차수 줄 — 정상 기다림(laneWait)과 그 기다림이 끝난 때(laneWaitEnd)도 여기서
	if r.F(qAudit) == "auto" {
		in.Aud = anoteRow(name, r)
		ar = alast(name)
	}
	// 대기열이 세워 둔 정상 기다림 — 완료 뒤 멈춤(stallTick)과 같은 한 곳(stall.go laneWait). 실행은 확정한 실행 키(try.tsv)
	wait := laneWait(r, ar, attemptRun(name, r.F(qAddr)), ma, maOK, bat)
	in.End, _ = rowEnd(r) // 끝은 줄의 끝 칸만(rowend.go) — 마지막 사건·터미널로 짐작하지 않는다
	if in.End.Kind == "" {
		if t, _, end := stBounce(r, pos, led, nil, x, live, see); !end {
			in.Bnc = t // 아직 열린 반송의 글 — 반송의 끝은 바퀴가 끝 칸에
		}
		in.Fix = stFix(r, led)
	}
	if stAns(&in, r, cwd, led, now) { // 막힘 뒤 사실 한 번 — 단계 글(막힘에 답함)과 손댈 것 재료(Facts.Moving)가 같은 값
		if why := adviseMoving(live, in.Ans); why != "" {
			mv[name] = why
		}
	}
	// 터미널이 살아 있으면 열림. 끝 칸이 있으면 연결을 모르는 것(「?」)은 열림이 아니다 — 꺼진 기계의 끝난 줄이 「모름」으로 남았다(11-30)
	open := live != "" && !(in.End.Kind != "" && strings.HasPrefix(live, "?"))
	ln := opsstate.Lane{Name: name, Project: r.F(qProj), Machine: r.F(qMach), Stage: stStage(in), Kind: stKind(in), Open: open, Wait: wait, Done: in.End.Done(), BgCmd: bg}
	if pr, u := prOf(name); pr != "" { // PR 거울(pr.go)
		ln.PR = strings.TrimSpace(pr + " " + u)
	}
	if x != nil && x.F(lsState) != "-" {
		ln.LastEvent = strings.Join(strings.Fields(strings.ReplaceAll(x.F(lsState)+" "+x.F(lsSHA)+" "+x.F(lsMsg), " -", "")), " ")
		if a, ok := stateEventAge(x, now); ok {
			// 대기열이 세운 기다림(보류·감사·수거)이었던 구간은 단계 나이에 넣지 않는다 — 완료 뒤 멈춤과 같은 시계(laneWaitEnd,
			// ht-stall-after-hold·ht-advise-stale)
			if e := laneWaitEnd(ar); e > 0 && now.Unix()-e < int64(a) {
				a = int(max(0, now.Unix()-e))
			}
			ln.StageAgeS = ptrI(a)
		}
	}
	if in.Ans.Who != "" && strings.Contains(ln.Stage, in.Ans.text()) { // 막힘에 답한 단계의 나이는 답부터
		ln.StageAgeS = ptrI(int(max(0, now.Unix()-in.Ans.At.Unix())))
	}
	if in.End.Kind != "" && in.End.At > 0 { // 끝난 줄의 단계 나이는 끝난 때부터(status 「넣은 뒤」·숨김과 같은 시계)
		ln.StageAgeS = ptrI(int(max(0, now.Unix()-in.End.At)))
	}
	if ln.Wait == nil { // 같은 단계가 오래인 일하는 레인만 검증 관문 기다림을 본다(조사 J-7)
		ln.Wait = laneWaitVerify(r.F(qAddr), name, live, ln.StageAgeS, now)
	}
	return ln
}

// stateLoadFresh: 기계 부하를 읽은 때가 마지막 바퀴 끝에서 이 초 안이면 그 바퀴 값
const stateLoadFresh = 300

func ptrI(i int) *int         { return &i }
func ptrF(f float64) *float64 { return &f }
func ptrB(b bool) *bool       { return &b }

// stateCollect: 모든 칸을 모은다. 재료마다 sources 한 줄(나이·호출 수·초·못 읽은 까닭)
func stateCollect(now time.Time) opsstate.State {
	s, _ := stateCollectF(now)
	return s
}

// stateCollectF: stateCollect와 손댈 것 재료(대기 줄마다 까닭·레인 주소·멈춘 기계·상주 판 점검) — 같은 읽기에서
func stateCollectF(now time.Time) (opsstate.State, opsstate.Facts) {
	f := opsstate.Facts{Addr: map[string]string{}, Paused: map[string]bool{}, Known: adviseKnown(), Pred: map[string]opsstate.Lane{}, Moving: map[string]string{},
		Resident: resident.Show(resident.DirFor(os.Getenv("XDG_STATE_HOME"), HOME), now), Stalled: stallAges(now), Local: localAheadLoad()}
	s := opsstate.State{Schema: opsstate.Schema, At: now, Queue: opsstate.Queue{Counts: map[string]int{}},
		Machines: []opsstate.Machine{}, Lanes: []opsstate.Lane{}, Merge: []opsstate.MergeLine{}, Deploy: []opsstate.Deploy{},
		Watch: []opsstate.Watch{}, Knobs: []opsstate.Knob{}, Journal: []string{}, Events: []string{},
		Attention: []opsstate.Attn{}, RecentActs: []opsstate.Act{}}

	tick, end := stateTick(now)

	// 이번에 부르는 것: hc ls·hc machine ls
	hc := opsstate.Source{Name: "hc", AgeS: ptrI(0)}
	t0 := time.Now()
	var terms []lsTerm
	termsOK := false
	var hterms []hcjson.Terminal // 같은 표(병합기 기록의 기다리는 대상 주소가 살아 있나 — mergerrec.go stateRec)
	htermsOK := false
	hc.Calls++
	if out, rc := run("hc", "ls", "--json"); rc == 0 && sub(out) != "" {
		terms, termsOK = lsTerms(sub(out))
		if l, err := hcjson.ParseList([]byte(out)); err == nil {
			hterms, htermsOK = l.Terminals, true
		}
	}
	var conn, hcms []string // hcms: 등록된 hc 기계 전부(연결 여부 없이 — 설정 machine 줄 없는 기계도 카드를 낸다)
	connKnown := false
	hc.Calls++
	if raw, rc := run("hc", "machine", "ls", "--json"); rc == 0 {
		conn, connKnown = jsonList(raw, "machines", "name", isConnected)
		hcms, _ = jsonList(raw, "machines", "name", func(any) bool { return true })
	}
	hc.Secs = time.Since(t0).Seconds()
	var bad []string
	if !termsOK {
		bad = append(bad, "hc ls 못 읽음")
	}
	if !connKnown {
		bad = append(bad, "hc machine ls 못 읽음")
	}
	hc.Why = strings.Join(bad, " · ")

	// 대기열·레인
	var rows []Row
	for _, l := range readLines(Q) {
		if f := splitRow(l); !strings.HasPrefix(f.F(qAudit), "audit=") { // 빈 칸을 건너뛰지 않는다(rowEndSet)
			rows = append(rows, f)
		}
	}
	last := map[string]Row{}
	for _, r := range readRows(DATA + "/last.tsv") {
		last[r.F(lsName)] = r
	}
	laneOn, rld := map[string]int{}, readRows(DATA+"/reland.tsv")
	var oldest *opsstate.Waiting
	mr := maLoad()                         // 병합기 살아 있음 기록 — 레인 차례(줄)와 아래 병합 줄
	bats := map[string]map[string]string{} // 프로젝트 → 도는 묶음 구성원 덧말(mqBatch, 프로젝트마다 한 번)
	liveOf := func(a, n string) string { return stLive(terms, termsOK, conn, connKnown, a, n) }
	for _, r := range rows {
		name, st := r.F(qName), r.F(qState)
		if e, ok := rowEnd(r); ok && e.Done() {
			s.Queue.Counts["end"]++ // 끝난 줄(끝 칸)은 up·sent가 아니라 end로 센다 — 떠 있는 레인 10개에 up 1064가 나왔다
		} else {
			s.Queue.Counts[st]++
		}
		if st != "up" {
			if st == "wait" {
				sn := stuckLiveNote(r, liveOf)
				why := stateWaitWhy(r)
				if sn != "" {
					why = sn
				}
				if a, ok := stateAddedAge(r.F(qAdded), now); ok && (oldest == nil || a > oldest.AgeS) {
					oldest = &opsstate.Waiting{Lane: name, AgeS: a, Why: why}
				}
				w := adviseWait(r, now)
				f.Waits, s.Queue.Waits = append(f.Waits, w), waitAge(s.Queue.Waits, r, w) // 대기 줄마다 「이 까닭으로 n분째」(turn.go)
				if sn != "" && len(s.Queue.Waits) > 0 && s.Queue.Waits[len(s.Queue.Waits)-1].Lane == name {
					s.Queue.Waits[len(s.Queue.Waits)-1].Why = sn
				}
			}
			predQueued(f.Pred, predWaitLane(r, now), r.F(qProj), false)
			continue
		}
		f.Addr[name] = r.F(qAddr)
		live := liveOf(r.F(qAddr), name)
		if live != "" && !strings.HasPrefix(live, "?") {
			laneOn[r.F(qMach)]++
		}
		p := r.F(qProj)
		ma, maOK := mr[p]
		if _, ok := bats[p]; !ok {
			bats[p] = mqBatch(ma, now)
		}
		cwd := ""
		for _, t := range hterms {
			if t.Address == r.F(qAddr) && t.Name == name {
				cwd = t.Cwd
			}
		}
		ln := stateUpLane(r, last[name], live, cwd, ma, maOK, bats[p][name], rld, stSee{Alive: func(a, n string) string { // 옛 -reland 줄의 실행(stBounce)
			return stLive(terms, termsOK, conn, connKnown, a, n)
		}}, f.Moving, now)
		s.Lanes = append(s.Lanes, ln)
		predQueued(f.Pred, ln, r.F(qProj), true)
	}
	s.Queue.Oldest = oldest
	f.Nudged = nudgeAges(now, f.Addr) // 지금 run의 깨움만(J-14)
	predLanded(&f, now)               // 겹침 앞 레인 단계 재료(statepred.go)

	// 기계: 설정 machine 차례, 부하·쓴 자리·까닭은 바퀴 기록, 조정은 지금 손잡이
	// 설정 machine 줄이 없는 기계(이 기계 + 등록된 hc 기계 — 루프 기계·리눅스 서버·Windows 등)는 그 뒤에 보이기만(no_queue — 자리·레인 칸 없음,
	// advise·지문 밖, ht-web-board-all). 그 수치·부하는 sysTick이 2분마다 잰 load.tsv 줄(sysm.go)
	recs := loadRecs()
	ms, nq := machines(), map[string]bool{}
	for _, m := range noQueueNames(hcms) {
		ms, nq[m] = append(ms, Machine{Name: m}), true
	}
	for _, mc := range ms {
		if hostOnly(mc.Name) { // 바탕 운영체제만 있는 기계(손잡이 host_only)는 상태 한 장에 없다
			continue
		}
		if !nq[mc.Name] {
			f.Paused[mc.Name] = machPaused(mc.Name)
		}
		var lanes *int
		if termsOK {
			lanes = ptrI(laneOn[mc.Name])
		}
		s.Machines = append(s.Machines, withAccept(stateMachine(mc, nq[mc.Name], recs, conn, connKnown, lanes, end, now), nq[mc.Name], now)) // 받기 상태(machineact.go)
	}
	cds := cordonOnRows() // 격리(cordon.go — 점검 여럿이면 가장 이른 시작·까닭을 「; 」로) — 닿지 않는 기계도 칸은 싣는다
	for i, x := range s.Machines {
		if cs := cds[x.Name]; len(cs) > 0 {
			cd := &opsstate.Cordon{SinceS: max(0, now.Unix()-cs[0].Since), Why: cs[0].Why}
			for _, c := range cs[1:] {
				cd.SinceS, cd.Why = max(cd.SinceS, now.Unix()-c.Since), cd.Why+"; "+c.Why
			}
			s.Machines[i].Cordon = cd
		}
	}

	// 병합 줄: run 바퀴의 병합기 살아 있음 기록과 그 줄에 받아 둔 병합기 기록 한 장(지금 상태와 일지 요약 — mergerrec.go·statemerge.go,
	// 병합기가 어느 기계든 같은 길)
	var ps []string
	for p := range mr {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	mj := stateMergeHist(hterms, htermsOK)
	for _, p := range ps {
		x := mr[p]
		g := opsstate.MergeLine{Project: p, Merger: x.St}
		if n, err := strconv.Atoi(x.K); err == nil {
			g.Length = ptrI(n)
		}
		if x.Oldest > 0 && g.Length != nil && *g.Length > 0 { // 큐 참조 이름의 초 — status의 「가장 오래」와 같은 값
			g.OldestAgeS, g.OldestLane = ptrI(max(0, int(now.Unix()-x.Oldest))), x.OldLane
		}
		mj(&g, x, now)
		if x.Why != "" && x.Why != "-" {
			g.Why = strings.TrimSuffix(x.Why+" · "+g.Why, " · ")
		}
		s.Merge = append(s.Merge, g)
	}

	stateSys(&s, recs, hterms, htermsOK, &hc) // 기계 수치·지금 하는 일(statesys.go — 병합 검증은 위 병합 줄의 기다리는 대상으로)
	s.NAS = stateNAS()
	s.Watch = stateWatch(rows, terms, termsOK, conn, connKnown)

	// 손잡이(살아 있는 것)
	es := knobEntries()
	var kn []string
	for k, e := range es {
		if e.Live(now) {
			kn = append(kn, k)
		}
	}
	sort.Strings(kn)
	for _, k := range kn {
		e := es[k]
		u := ""
		if e.Until != 0 {
			u = stamp(e.Until)
		}
		s.Knobs = append(s.Knobs, opsstate.Knob{Name: k, Value: e.Value, By: e.By, Why: e.Why, Until: u})
	}

	// 최근 사건(마지막 보고 10)
	jr := stateJournal(&s, &f, now)
	s.Events = stateEvents(last)
	var ld opsstate.Source
	s.LandedToday, ld = stateLandedToday(rows, now)
	stateModels(&s, rows)                           // 회사·모델·추론 배지 칸(statemodel.go — 이미 읽은 터미널 인자와 이 기계 실행 기록만)
	stateGroups(&s, f.Addr, last, hterms, htermsOK) // 그룹 안쪽 하위 작업·동료(statepeers.go — 이번 hc ls·쉼 까닭·last.tsv만)
	dep := stateDeploy(&s, now)
	f.DeployHold = deployHoldIf(s.Deploy, now)
	s.DeployHold = f.DeployHold // 웹 「밀림 n대」도 이 값(S-8)
	s.Sources = []opsstate.Source{tick, hc, dep, jr, ld}
	return s, f
}

// stateLandedToday: 오늘 착지한 레인과 재료 landed — 바퀴가 사건에서 적은 착지 장부(landedrec.go — 병합기가 어느 기계든, 한 번 적히면
// 그날 안 빠짐) 하나만 센다. last.tsv는 더하지 않는다(ht-landed-one-source — 마지막 사건이라 바뀌면 빠지고, 병합기의 「이미 … 에 있음」
// 착지 사건까지 착지로 적어 장부에 없는 레인이 셌다가 빠졌다: 119 → 118). 이 기계 병합기 일지도 읽지 않는다(ht-merger-record-one).
// 프로젝트는 대기열 줄로. 장부가 없거나 마지막 바퀴가 착지 사건을 다 못 읽었으면 재료 why에 까닭(수는 아는 만큼 — 화면은 「모름」)
func stateLandedToday(rows []Row, now time.Time) ([]opsstate.Landed, opsstate.Source) {
	proj := map[string]string{}
	for _, r := range rows {
		proj[r.F(qName)] = r.F(qProj)
	}
	src := opsstate.Source{Name: "landed"}
	b, err := os.ReadFile(landedFile())
	more, at, why := opsstate.LedgerRead(lines(string(b)))
	switch {
	case os.IsNotExist(err):
		src.Why = "착지 장부 없음(run 바퀴가 아직 안 씀 — 옛 판 바퀴) — 병합기 착지 모름"
	case err != nil:
		src.Why = "착지 장부 못 읽음: " + err.Error()
	default:
		src.Why = why
		if !at.IsZero() {
			src.AgeS = ptrI(max(0, int(now.Sub(at).Seconds())))
		}
	}
	return opsstate.LandedOn(nil, more, func(l string) string { return proj[l] }, now), src
}

// stateJournal: 최근 조치 — 일지 24시간을 f.Acts(손댈 것의 조치함)에, 꼬리 5줄을 s.Journal에. 못 읽으면 재료 journal의 까닭
func stateJournal(s *opsstate.State, f *opsstate.Facts, now time.Time) opsstate.Source {
	jr := opsstate.Source{Name: "journal", AgeS: ptrI(0)}
	js, _, err := journal.Read(journal.Filter{Since: now.Add(-24 * time.Hour)})
	if err != nil {
		jr.Why = err.Error()
		return jr
	}
	f.Acts = js
	s.RecentActs = opsstate.RecentActs(js, 8)
	for i := max(0, len(js)-5); i < len(js); i++ {
		e := js[i]
		s.Journal = append(s.Journal, e.Time.Local().Format("01-02 15:04")+" "+e.By+" "+e.Tool+" "+e.Action+" "+e.Target+" — "+e.Result)
	}
	return jr
}

// stateWatch: 열린 줄이 있는 주인 지휘마다 그 감시 터미널(hc-lane이 띄우는 이름 lane-watch-<주인>, 원격 주인은 그 기계의 lane-watch-<ID> — watchAt)이 hc ls에 있나.
// Need(손댈 것 「감시 안 돎」만 씀): 열린 줄(watchOwners와 같은 watchOpen — 착지·판정·정리됨·터미널 끝남은 닫힘)이 있고 지휘 터미널이
// hc ls에 있다. 지휘가 사라진 흔적은 그 사건을 다른 살아 있는 지휘의 감시가 받는다(hc-lane watch wfilter, advise-fixes). 지휘 터미널이 있어도
// hc-lane이 「지휘 아님」으로 거절했을 때의 지문 그대로면(watchDead — 에이전트가 끝나 셸만 남음 등) 사라진 흔적과 같다(watch-need-live)
func stateWatch(rows []Row, terms []lsTerm, termsOK bool, conn []string, connKnown bool) []opsstate.Watch {
	ws := []opsstate.Watch{}
	seen, open := map[string]bool{}, map[string]bool{}
	last, dead := watchLast(), watchDead()
	for _, r := range rows {
		o := r.F(qOwner)
		if o == "" || o == "-" || !(r.F(qState) == "up" || r.F(qState) == "wait" && rowMode(r) == mParked) {
			continue
		}
		live := ""
		if r.F(qState) == "up" {
			live = stLive(terms, termsOK, conn, connKnown, r.F(qAddr), r.F(qName))
		}
		if watchOpen(r, last[[2]string{r.F(qName), r.F(qRID)}], live) {
			open[o] = true
		}
		if seen[o] {
			continue
		}
		seen[o] = true
		w := opsstate.Watch{Owner: o}
		if termsOK {
			w.Alive = ptrB(false)
			wn, wm := watchAt(o)
			for _, t := range terms {
				if t.Name == wn && addrMachine(t.Addr) == wm {
					w.Alive = ptrB(true)
				}
			}
		}
		ws = append(ws, w)
	}
	for i, w := range ws {
		for _, t := range terms { // 이 기계 터미널은 주소에 기계가 안 붙는다
			ws[i].Need = ws[i].Need || open[w.Owner] && ownerAddrIs(t.Addr, w.Owner) && !ownerNotAgent(dead, w.Owner, t)
		}
	}
	return ws
}

// watchAt: 주인 지휘의 감시 터미널 이름과 그것이 뜨는 기계("" = 이 기계). 원격 주인(<기계>/<ID>, 기계가 LOCAL 아님)은
// hc-lane이 그 기계의 coord --watch <ID>로 넘겨(coordFwd) 그 기계에 ID로 짓는다. 이 기계 주인은 주소 그대로 이 기계에
func watchAt(o string) (name, mach string) {
	if m, id, ok := strings.Cut(o, "/"); ok && m != "" && id != "" && m != LOCAL {
		return watchName(id), m
	}
	return watchName(o), ""
}

// addrMachine: hc ls 주소의 기계("" = 이 기계 — 이 기계 터미널은 주소에 기계가 안 붙는다)
func addrMachine(a string) string {
	m, _, _ := strings.Cut(a, "/")
	if m == a {
		return ""
	}
	return m
}

// watchName: hc-lane이 지휘 주소로 짓는 감시 터미널 이름(cmd/hc-lane/launchaux.go watchFor·hcx.go ckey와 같은 규칙)
func watchName(co string) string {
	n := strings.ToLower(ckeyOf(co))
	if len(n) > 21 {
		n = n[:21]
	}
	return "lane-watch-" + n
}

// stateAddedAge: 대기열 10칸(이 기계 분 「2006-01-02T15:04」) → 기다린 초
func stateAddedAge(added string, now time.Time) (int, bool) {
	t, err := time.ParseInLocation("2006-01-02T15:04", added, time.Local)
	if err != nil {
		return 0, false
	}
	return int(now.Sub(t).Seconds()), true
}

// stateEventAge: last.tsv 줄의 사건에서 지난 초 — 9칸(유닉스 초)이 있으면 그것, 없는 옛 줄(끊긴 기계의 지난 값)만 4칸 시:분으로.
// 시:분만으로 재면 며칠 전 정리된 레인이 하루 안으로 읽혀 끝난 줄 창(state_done)에 안 걸렸다(ht-board-fix — 지휘 맥 lanes 72줄 중 54줄)
func stateEventAge(x Row, now time.Time) (int, bool) {
	if at := x.F(lsAt); isDigits(at) {
		v, err := strconv.ParseInt(at, 10, 64)
		if err == nil {
			return int(max(0, now.Unix()-v)), true
		}
	}
	return stateClockAge(x.F(lsWhen), now)
}

// stateClockAge: last.tsv 사건 시각(이 기계 「15:04」, 날짜 없음) → 지난 초. 앞날이면 어제로
// ponytail: 날짜가 없어 하루 넘게 머문 단계는 하루 미만으로 읽힌다 — 9칸(lsAt)이 없는 옛 줄에만 쓴다
func stateClockAge(hm string, now time.Time) (int, bool) {
	t, err := time.ParseInLocation("15:04", hm, time.Local)
	if err != nil {
		return 0, false
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
	if at.After(now) {
		at = at.Add(-24 * time.Hour)
	}
	return int(now.Sub(at).Seconds()), true
}

// stateWaitWhy: 기다리는 까닭 — 거절 · 겹침 · 필요 능력 · 선행 · 그 밖은 자리·차례(기계별 안 띄운 까닭은 machines[].skip_why)
func stateWaitWhy(r Row) string {
	name := r.F(qName)
	if w := rejWhy(name, r.F(qRID)); w != "" {
		return "거절 " + w
	}
	if x := lsFirst(DATA+"/overlap.tsv", name); x != nil {
		if x.F(wtQueue) == "줄" { // 앞선 대기 줄 뒤(overlap_fair.go)
			return "겹침 앞선 대기 줄 " + x.F(wtFront)
		}
		return "겹침 " + x.F(wtFront) + stackNot(x)
	}
	if x := lsFirst(DATA+"/need.tsv", name); x != nil {
		return "필요 " + x.F(ndNeed)
	}
	if w, _ := pinOf(name, r.F(qRID)); w != "" {
		return "묶인 기계 " + w
	}
	if a := r.F(qAfter); a != "" && a != "-" {
		return "선행 " + a
	}
	return "자리·차례"
}

// stateEvents: 마지막 보고(last.tsv — run 바퀴가 적음) 가운데 사건 있는 것, 늦은 시각(9칸 lsAt 유닉스 초) 먼저 10개.
// 9칸 없는 옛 줄은 뒤로 — 4칸 시:분 글자로 정렬하면 며칠 전 23:5x 사건이 늘 오늘 사건 위에 섰다
func stateEvents(last map[string]Row) []string {
	type ev struct {
		at int64
		s  string
	}
	var es []ev
	for n, x := range last {
		if x.F(lsState) == "-" || x.F(lsWhen) == "?" {
			continue
		}
		at := int64(-1)
		if v, err := strconv.ParseInt(x.F(lsAt), 10, 64); err == nil {
			at = v
		}
		es = append(es, ev{at, strings.Join(strings.Fields(strings.ReplaceAll(x.F(lsWhen)+" "+n+" "+x.F(lsState)+" "+x.F(lsSHA)+" "+x.F(lsMsg), " -", "")), " ")})
	}
	sort.Slice(es, func(i, j int) bool {
		if es[i].at != es[j].at {
			return es[i].at > es[j].at
		}
		return es[i].s > es[j].s
	})
	var o []string
	for _, e := range es {
		o = append(o, e.s)
	}
	if len(o) > 10 {
		o = o[:10]
	}
	if o == nil {
		o = []string{}
	}
	return o
}
