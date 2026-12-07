package main

// advise 명령(2026-11-24 ops-advise, docs/ops/advise.md — 사용자 「워커들 놀지 말고 다 쉬는것 없이 다 돌려서 그 시간이야 ?」):
// 지금 손댈 것의 목록. 읽기만 한다 — 재료는 상태 한 장(stateCollectF)과 같고, 판정은 internal/opsstate.Advise.
// adviseTick: run 바퀴가 advise_every분마다 목록을 다시 보고 새 항목이 생기면 운영 사건 hc-fill-advise 한 번(항목 열쇠로 되풀이 없음)

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/gitx"
	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/journal"
	"herdr-tools/internal/opsstate"
)

// adviseAgentTakes: 운영 에이전트가 조치 방식이고 띄울 준비(명령·틀)가 되었고 새 항목이 모두 그 범위 안인가 — 그러면 그 항목은
// 운영 에이전트가 맡는다(opsagent.go). 판단만·끔·범위 밖이 하나라도 있으면 거짓(지휘에 지금처럼 바로)
func adviseAgentTakes(fresh []opsstate.Item) bool {
	if oaMode() != "조치" || confRaw(oaLaunchK) == "" && len(oaProfiles()) == 0 { // 띄울 준비: 명령 줄 또는 프로필(oaStart와 같은 판정)
		return false
	}
	if _, ok := readFile(oaTmplPath()); !ok {
		return false
	}
	return len(oaScoped(fresh)) == len(fresh)
}

func init() { register("advise", adviseCmd) }

// adviseCmd: advise [--json]
func adviseCmd(args []string) {
	js := false
	for _, a := range args {
		if a != "--json" || js {
			usage()
		}
		js = true
	}
	a := adviseNow(time.Now())
	var err error
	if js {
		err = opsstate.AdviseJSON(os.Stdout, a)
	} else {
		err = opsstate.AdviseHuman(os.Stdout, a)
	}
	if err != nil {
		die("%v", err)
	}
	exit(0)
}

// adviseNow: 상태 한 장 기본(추린 것)과 같은 상태로 손댈 것 — 지문도 state 기본과 같다
func adviseNow(now time.Time) opsstate.Advice {
	s, f := stateCollectF(now)
	tr := opsstate.Trim(s, knobInt("state_done"))
	it := opsstate.Advise(tr, f, stateThresholds())
	tr.Notable = opsstate.Summaries(it)
	opsstate.Claims(it, s, f.Acts, journal.Who(), now, time.Duration(knobInt("advise_claim"))*time.Minute) // 지문·요약 뒤 — 조치함은 거기 안 든다
	return opsstate.Advice{Schema: opsstate.AdviseSchema, At: now, Fingerprint: opsstate.Fingerprint(tr), Items: it}
}

// adviseWait <대기 줄>: 그 줄이 무엇을 기다리나 — 거절·겹침(overlap.tsv, run 바퀴가 적음)·선행, 띄울 수 있는 기계
func adviseWait(r Row, now time.Time) opsstate.Wait {
	name, p := r.F(qName), r.F(qProj)
	w := opsstate.Wait{Lane: name, Project: p, Reject: rejWhy(name, r.F(qRID)), Can: []string{}}
	if a, ok := stateAddedAge(r.F(qAdded), now); ok {
		w.AgeS = ptrI(a)
	}
	if a := dash(r.F(qAfter)); a != "-" {
		in, early := inTurn(name, r.F(qRID)) // 띄울 차례는 띄우기 바퀴의 선행 판정 그대로(turn.go)
		w.After, w.PredHold, w.Early = words(a), !in, early
	}
	if x := lsFirst(DATA+"/overlap.tsv", name); x != nil {
		w.Front, w.Behind = x.F(wtFront), x.F(wtQueue) == "줄"
		switch k := x.F(wtKey); {
		case k == "단독":
			w.Solo = true
		case k != "" && k != "-":
			w.Keys = strings.Split(k, ",")
		}
	}
	only, nd := dash(r.F(qOnly)), needs(r.F(qBrief)) // 지시문 「필요:」 능력 없는 기계엔 안 뜬다(placeCands와 같게 — 감사 atp22es 낮음 1)
	light, _ := laneWeight(r)
	for _, mc := range machines() {
		switch {
		case repoOf(p, mc.Name) == "" || !mhas(mc.Name, nd):
		case !light && machLight(mc.Name): // 보통 레인은 가벼운 일만 받는 기계에 안 뜬다(placeCands와 같게, weight.go)
			if only == "-" || inlist(mc.Name, only) {
				w.LightOnly = append(w.LightOnly, mc.Name)
			}
		case !strings.HasPrefix(r.F(qAudit), "audit=") && pinOut(mc.Name, p, only, nd, light): // 지목만 받는 기계 — 지목하지 않은 줄은 안 뜬다(placeCands와 같게, pinonly.go)
		case only == "-" || inlist(mc.Name, only):
			w.Can = append(w.Can, mc.Name)
		default:
			w.Wider = append(w.Wider, mc.Name)
		}
	}
	if why, since := pinOf(name, r.F(qRID)); why != "" && since > 0 {
		w.Pin, w.PinS = why, ptrI(int(max(0, now.Unix()-since)))
	}
	switch rowMode(r) { // 바퀴가 일부러 세운 줄(bounce.go bounceHold·주차) — 까닭 나이 종류 「반송」·「주차」라 자리 대기로 안 센다
	case mBounced:
		w.Hold = "반송"
	case mParked:
		w.Hold = "주차"
	}
	w.WhyS = whyAge(name, r.F(qRID), w.AgeKind(), now) // 까닭 나이(turn.go whysince.tsv) — 지금 종류와 같은 기록만
	return w
}

// nudgeAges <지금> <레인 → 지금 run 주소>: 레인마다 지금 실행에 보낸 마지막 nudge 뒤 초(nudge.tsv — 대기열·지휘 누가 했든) —
// opsstate.Facts.Nudged(끝났는데 보고 없음의 단계). 주소가 같고, 줄과 try.tsv 둘 다 실행 열쇠가 있으면 그것도 같은 줄만 — 레인 이름으로만
// 맞추면 같은 이름으로 다시 뜬 실행이 앞 실행의 깨움을 「깨운 뒤 기다림」으로 읽었다(J-14)
func nudgeAges(now time.Time, addr map[string]string) map[string]int {
	o, run := map[string]int{}, map[string]string{}
	for _, r := range readRows(DATA + "/nudge.tsv") {
		n, a := r.F(nuLane), addr[r.F(nuLane)]
		if a == "" || r.F(nuAddr) != a {
			continue
		}
		if _, ok := run[n]; !ok {
			run[n] = attemptRun(n, a)
		}
		if run[n] != "" && auRunKeyRe.MatchString(r.F(nuRun)) && r.F(nuRun) != run[n] {
			continue
		}
		if v, err := strconv.ParseInt(r.F(nuAt), 10, 64); err == nil && now.Unix() >= v {
			if a, ok := o[r.F(nuLane)]; !ok || int(now.Unix()-v) < a {
				o[r.F(nuLane)] = int(now.Unix() - v)
			}
		}
	}
	return o
}

// adviseMoving <터미널 상태> <막힘 뒤 사실>: 막힘 단계 레인이 막힘 뒤 움직이는 까닭 — opsstate.Facts.Moving(ht-advise-stale: 지휘가
// note로 답해 고치는 중인 막힘·레인이나 자동 다시 맞춤이 받은 병합기 반송에 lane-escalated가 또 갔다). takenfix.go 「고치는 중」의
// (가) 터미널 working (나) 작업 트리 HEAD가 바뀜(여기선 막힘 뒤 커밋 — 막힘 때 HEAD 기록이 없다)에 막힘 뒤 답(movedAfter)을 더한다.
// 빈 값 = 아님·모름(지금처럼 낸다). 단계 글(stStep)은 같은 사실 가운데 답만 본다 — 답 없는 working은 빨간 막힘 그대로
func adviseMoving(live string, b laneMove) string {
	switch {
	case live == "working":
		return "터미널 working"
	case b.Who == lmCoord:
		return "막힘 뒤 지휘 지시 " + b.At.UTC().Format("2006-01-02T15:04:05Z")
	case b.Who != "":
		return b.Who
	case b.Commit:
		return "막힘 뒤 커밋"
	}
	return ""
}

// laneMove: 레인이 마지막 보고(막힘이든 완료든) 뒤 움직였나 — 한 번 읽기(movedAfter). 손댈 것(adviseMoving)·단계 글(stStep)·완료 뒤
// 멈춤(stallTick)이 같은 값을 쓴다(ht-lane-moved, 같은 꼴 두 번째: 막힘에 답했는데 빨간 막힘 → 완료 뒤 지휘가 답해 레인이 다시
// 고치는데 「완료 뒤 멈춤」)
type laneMove struct {
	Who    string    // 보고 뒤 답한 쪽 — lmCoord·「자동 다시 맞춤 <장부 낱말>」·lmAsub, 빈 값 = 답 없음·모름
	At     time.Time // 그 답의 시각(여럿이면 늦은 것)
	Commit bool      // 기준 뒤 작업 트리 커밋(답은 아님)
	Head   int64     // 작업 트리 마지막 커밋 초(0 = 모름·없음) — 답 뒤 커밋은 Head ≥ At
	Of     string    // 기준 보고(「막힘」·「완료」 — stAns가 채움)
	Human  bool      // 그 답이 지휘 지시이고 글이 사람 표지(events.HumanMark)로 시작 — 지휘가 사용자에게 넘김(stWho 「사람 할 일」)
}

const (
	lmCoord = "지휘 답함"     // coord-notes.md 지휘 머리 줄
	lmAsub  = "대기열 제출 넘김" // 대기열이 대신 낸 제출이 끝나지 못해 레인에 넘기고 깨움(autosubmit.go — 감사 차수 asub 깃발, 끝낸 asubok 아님, 마지막 깨움)
)

// moving <터미널 상태>: 답이 있고 그 뒤 레인이 움직임 — 터미널 working이거나 답 뒤 커밋
func (b laneMove) moving(live string) bool {
	return b.Who != "" && (live == "working" || b.Head >= b.At.Unix())
}

// movedAfter <대기열 줄> <기준 초> <터미널 cwd> <다시 맞춤 장부>: 그 레인 마지막 보고 뒤(기준 초부터) 답 — 지휘 지시(coord-notes.md 시각
// 머리 줄 — 레인 기계에서 읽음)·자동 다시 맞춤이 맡음(장부를 반송 상태에 접어 — bnTook)·대기열 제출 넘김 깨움(감사 차수), 그리고 작업 트리
// 커밋. 원격을 못 읽으면 지휘 지시·커밋은 모름(빈 값 — 모름은 알리는 쪽). 막힘은 last.tsv의 분이라 부르는 쪽이 그 다음 분을 기준으로 준다
func movedAfter(r Row, from int64, cwd string, led []Row) laneMove {
	var m laneMove
	ans := func(who string, t time.Time) {
		if t.Unix() >= from && (m.Who == "" || t.After(m.At)) {
			m.Who, m.At = who, t
		}
	}
	if w, t, ok := bnTook(led, r.F(qName), from); ok {
		ans("자동 다시 맞춤 "+w, t)
	}
	if x := alast(r.F(qName)); x.NF() >= atNF && inlist("asub", dash(x.F(atFlags))) && !inlist("asubok", dash(x.F(atFlags))) && isDigits(x.F(atWoke)) {
		ans(lmAsub, time.Unix(int64(atoi10(x.F(atWoke))), 0))
	}
	if cwd == "" {
		if rp := repoOf(r.F(qProj), r.F(qMach)); rp != "" {
			cwd = strings.TrimSuffix(rp, "/") + ".wt/" + r.F(qName)
		}
	}
	o, rc := onm(nil, r.F(qMach), `n=$(grep '^## [0-9T:Z-]* 지휘$' "$d" 2>/dev/null | tail -n 1 | cut -d ' ' -f 2)
u=$(awk '/^## [0-9T:Z-]* 지휘$/ { getline l; u = index(l, "`+events.HumanMark+`") == 1 } END { print u + 0 }' "$d" 2>/dev/null)
h=; [ -z "$1" ] || h=$(git -C "$1" log -1 --format=%ct 2>/dev/null); echo "${n:--} ${h:--} ${u:-0}"`, coordNotes(r.F(qName)), cwd)
	f := strings.Fields(sub(o))
	if rc != 0 || len(f) != 3 {
		return m
	}
	if t, err := time.Parse("2006-01-02T15:04:05Z", f[0]); err == nil {
		ans(lmCoord, t)
		m.Human = m.Who == lmCoord && f[2] == "1" // 마지막 지휘 지시 첫 줄이 사람 표지(지휘가 사용자에게 넘김)
	}
	if isDigits(f[1]) {
		m.Head = int64(atoi10(f[1]))
		m.Commit = m.Head >= from
	}
	return m
}

// bnTook <다시 맞춤 장부> <레인> <기준 초>: 기준 뒤 자동 다시 맞춤이 그 레인 반송을 맡은 늦은 장부 줄의 낱말·시각 — 줄마다 반송 상태에
// 접어(bnFold, bounce_state.go) 주인 쪽 상태(맡김·띄움 대기·고치는 중·다시 냄)로 옮기거나 주인을 바꾼 줄. 「옴」(받아 적기만)·기다림·
// 알림·닫힘은 아니다(장부 줄을 낱말로 따로 거르지 않는다 — 낱말의 뜻은 bnFold 한 곳)
func bnTook(led []Row, lane string, from int64) (string, time.Time, bool) {
	recs := map[string]*bnRec{}
	var w string
	var at time.Time
	for _, l := range led {
		n := l.F(rlFailed)
		sec, _, _ := strings.Cut(n, "-")
		if n == "" || !isDigits(sec) {
			continue
		}
		b := recs[n]
		if b == nil {
			b = &bnRec{N: n, Lane: l.F(rlLane), St: bsNone}
			recs[n] = b
		}
		st, own := b.St, b.Owner
		bnFold(b, l)
		t, err := time.Parse("2006-01-02T15:04:05Z", l.F(rlAt))
		took := b.St == bsAssigned || b.St == bsAwait || b.St == bsFixing || b.St == bsResub
		if b.Lane == lane && err == nil && t.Unix() >= from && took && (b.St != st || b.Owner != own) && !t.Before(at) {
			w, at = l.F(rlWhat), t
		}
	}
	return w, at, w != ""
}

// adviseKnown: 이미 사건으로 알렸고 지금도 떠 있는 열쇠(<DATA>/advise.tsv의 사라진 때 없는 줄) — opsstate.Facts.Known.
// 사라졌다고 기억만 하는 열쇠는 안 든다(상태 한 장·hc-fill advise 출력은 그대로)
func adviseKnown() map[string]bool {
	k := map[string]bool{}
	for _, e := range adviseRead(readLines(DATA + "/advise.tsv")) {
		if e.gone == 0 {
			k[e.key] = true
		}
	}
	return k
}

// adviseEnt: advise.tsv 열쇠 줄 — 「열쇠」는 알렸고 떠 있는 것, 「열쇠<탭>초」는 알린 뒤 그 초에 사라진 것(advise_flap분 안에 다시
// 생기면 새 항목이 아니다 — ht-advise-flap: 바쁜 기계 자리가 찼다 비었다 해 같은 치우침이 70분에 세 번 갔다)
type adviseEnt struct {
	key  string
	gone int64
}

// adviseRead <파일 줄>: 첫 줄(본 초) 뒤 열쇠 줄. 빈 열쇠·초가 깨지거나 칸이 남는 줄은 그 줄만 버린다. 옛 꼴(열쇠만)은 모두 떠 있는 것
func adviseRead(ls []string) []adviseEnt {
	var o []adviseEnt
	for _, l := range ls[min(1, len(ls)):] {
		k, g, tab := strings.Cut(l, "\t")
		var gone int64
		if tab {
			n, err := strconv.ParseInt(g, 10, 64)
			if err != nil || n <= 0 {
				continue
			}
			gone = n
		}
		if k != "" {
			o = append(o, adviseEnt{k, gone})
		}
	}
	return o
}

// adviseFlap <사라진 초> <지금>: 사라진 열쇠를 아직 기억하나 — advise_flap분(0이면 끔) 안이고 사라진 때가 미래가 아닐 때(시계가
// 뒤로 가면 잊는다 — 영영 조용히 하지 않게). 운영 에이전트의 항목 기록도 같은 기준(opsagent.go)
func adviseFlap(gone, now int64) bool {
	return gone > 0 && now-gone < int64(knobInt("advise_flap"))*60 && now >= gone
}

// adviseHeld <손댈 것>: 지난 열쇠 가운데 이번에 판정 못 한 재료로 찾는 것(읽었고 항목이 없을 때만 지운다). 병합기 모름은 그 프로젝트의
// merger·merge-stall·merge-slow, 배포 모름은 그 기계(재료 deploy 모름이면 모든 deploy), 감시 모름은 그 지휘, 상주 판 모름은 resident.
// hc·바퀴 기록·기계 연결 모름은 자리·레인 판정 모두가 기대므로 전부, 모르는 꼴도 전부(모름은 모름). 일지(journal)는 손댈 것의 재료가 아니다
func adviseHeld(items []opsstate.Item) func(string) bool {
	all := false
	var exact, pre, mp []string // mp: 병합기 모름 프로젝트 — 그 프로젝트의 병합 줄 항목(mergeOf)을 붙든다
	for _, it := range items {
		if it.Kind != "unknown" {
			continue
		}
		k := strings.TrimPrefix(it.Key, "unknown:")
		kind, name, _ := strings.Cut(k, ":")
		switch {
		case k == "source:journal" || k == "source:landed": // 오늘 착지 장부도 손댈 것의 재료가 아니다(보이기만)
		case k == "source:deploy":
			pre = append(pre, "deploy:")
		case k == "resident":
			pre = append(pre, "resident:")
		case kind == "deploy" || kind == "watch":
			exact = append(exact, k)
		case kind == "merger":
			mp = append(mp, name)
		default:
			all = true
		}
	}
	return func(key string) bool {
		if all || has(exact, key) {
			return true
		}
		for _, p := range mp {
			if mergeOf(key, p) {
				return true
			}
		}
		for _, p := range pre {
			if strings.HasPrefix(key, p) {
				return true
			}
		}
		return false
	}
}

// mergeOf <열쇠> <프로젝트>: 병합기 기록으로 찾는 그 프로젝트의 항목인가 — 종류가 merge로 시작하고(merger·merge-stall·merge-slow·
// merge-wait@n) 이름이 그 프로젝트이거나 그 프로젝트의 대기열 레인(oaProject — merge-wait는 이름이 레인이다, ht-age-alert-route 1-바).
// adviseHeld·oaHidden이 함께 쓴다
func mergeOf(key, p string) bool {
	kind, name, _ := strings.Cut(key, ":")
	return strings.HasPrefix(kind, "merge") && (name == p || oaProject(opsstate.Item{Key: key}) == p)
}

// adviseMsg <새 항목>: 사건 글 「손댈 것: <첫 요약> · 조치함: <…> 외 N」 — 첫 항목 말고 조치함이 있으면 그 수. 사건 줄은 탭 구분이라 탭·줄바꿈을 없앤다
func adviseMsg(its []opsstate.Item) string {
	msg := "손댈 것: " + its[0].Summary()
	if c := its[0].Claim; c != "" {
		msg += " · 조치함: " + c
	}
	if len(its) > 1 {
		msg += fmt.Sprintf(" 외 %d", len(its)-1)
		k := 0
		for _, it := range its[1:] {
			if it.Claim != "" {
				k++
			}
		}
		if k > 0 {
			msg += fmt.Sprintf("(그 가운데 조치함 %d — hc-fill advise)", k)
		}
	}
	return strings.Join(strings.Fields(msg), " ")
}

// adviseRoute <새 항목>: 레인 항목(굶는 감사·끝났는데 보고 없음·묶인 기계 등)은 그 줄의 주인 지휘에게만 손댈 것 — 주인마다 한 사건
// (ht-advise-only-stuck·ht-advise-claim: 같은 알림을 지휘 둘이 각자 받아 따로 손댔다). 주인이 없거나, 주인 터미널이 확인된 없음·끝남·셸만
// 남음이면(사라진 주인의 watch로만 가면 아무 지휘도 못 받는다 — 감사 atp2vpf 중간 1) rest(모두에게). 주인 조회 모름은 주인에게
func adviseRoute(fresh []opsstate.Item) (owners []string, byOwner map[string][]opsstate.Item, rest []opsstate.Item) {
	byOwner = map[string][]opsstate.Item{}
	gone := map[string]bool{}
	for _, it := range fresh {
		owner := "-"
		if l := it.Lane(); l != "" {
			owner = qown(l)
		}
		if g, seen := gone[owner]; owner != "-" && !seen {
			t, found, err := hcGet(owner)
			g = err == nil && (!found || t.State != "live" || hcjson.SendBlocked(t, found, err) != "") // hc-lane getState와 같은 기준 + 셸만 남음
			gone[owner] = g
		}
		if owner == "-" || gone[owner] {
			rest = append(rest, it)
			continue
		}
		if byOwner[owner] == nil {
			owners = append(owners, owner)
		}
		byOwner[owner] = append(byOwner[owner], it)
	}
	return owners, byOwner, rest
}

// adviseKey <한 사건의 항목>: 조치 방식 운영 에이전트가 다 맡을 항목이면 키(지휘에는 묶음 — coord-digest, 지휘 watch의 digest.go가
// 이 키 머리로 가른다), 아니면 빈 값. 사건마다 따로 본다(주인 사건·모두에게 사건 — 감사 atp2vpf 낮음 1). 키 끝에 받는 쪽(주인 주소·
// 「rep-<프로젝트>」)을 붙인다 — hc-lane report는 같은 키를 「이미 있음」으로 버리고 종료 0이라, 한 바퀴의 주인 둘·주인과 대표가 같은 초
// 키를 달면 둘째부터 사라졌다(감사 atpbniy 중간 1). 대표 사건은 바퀴에 프로젝트마다 한 번(adviseTick). watch는 머리만 본다
func adviseKey(its []opsstate.Item, now time.Time, to string) string {
	if !adviseAgentTakes(its) {
		return ""
	}
	return events.AdviseAgentKey + strconv.FormatInt(now.Unix(), 10) + ":" + keyTail(to)
}

// adviseRepKey <항목> <지금> <프로젝트>: 대표 사건의 키 — 운영 에이전트 몫이면 adviseKey(묶음), 아니어도 늘 AdviseRepKey 머리의 키.
// 주인 사건과 늘 다른 키라 watch의 뜻 열쇠(semKey)가 같은 초·같은 글의 둘을 한 사건으로 보지 않는다(ht-age-alert-route 1-가)
func adviseRepKey(its []opsstate.Item, now time.Time, p string) string {
	if k := adviseKey(its, now, "rep-"+p); k != "" {
		return k
	}
	return events.AdviseRepKey + strconv.FormatInt(now.Unix(), 10) + ":" + keyTail(dash(p))
}

// keyTail: hc-lane report --key가 받는 글자(A-Za-z0-9_.:/-) 밖은 _ — 넘기는 한 곳(hcLaneReportRepo)도 이것으로
// (사람 리뷰 키 「<저장소>#<번호>」의 #이 거절됐다, 재감사 M2)
func keyTail(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_.:/-", r)) {
			return r
		}
		return '_'
	}, s)
}

// adviseSend <글> <받는 주인> <키> <13칸 저장소>: 손댈 것 사건 하나 — 적혔으면 참. 실패와 같은 키가 이미 있어 버려진 것(hc-lane report
// 「이미 있음」·종료 0)은 거짓 — 그 항목 열쇠를 보낸 것으로 남기지 않아 다음 바퀴에 다시(ht-age-alert-route 1-나)
func adviseSend(msg, to, key, repo string) bool {
	// 이름은 events.OpsAdvise — 이름 표 시험(internal/events ops_test)이 글자로 찾는다
	out, rc := hcLaneReportRepo("중간", msg, "hc-fill-advise", to, key, repo)
	return rc == 0 && (key == "" || !reportHad(out, key))
}

// adviseDoneMin: 끝났는데 보고 없음의 단계 문턱(손잡이 age_done) — 대기열이 깨우는 자리(adviseNudge)가 사건 틱 안이라 advise_every 0
// (틱 끔)이면 0: 대기열 몫(1단계, Item.QueueAct)이 없고 단계 없는 항목으로 운영 에이전트·상황판이 본다(ht-age-alert-route 1-마: 1단계를
// 대기열도·운영 에이전트도·지휘도 안 봤다). 문턱을 정하는 한 곳(stateThresholds)에서 — 목록·운영 에이전트·상황판 처리 칸이 같은 판정
func adviseDoneMin() int {
	if knobInt("advise_every") == 0 {
		return 0
	}
	return knobInt("age_done")
}

// nudgeDoneMsg: 끝났는데 보고 없는 레인을 대기열이 깨울 때의 글 — 오류가 아니라 보고를 안 한 레인이다(nudge 기본 글은 일시 오류용)
const nudgeDoneMsg = "완료 보고가 없다 — 일이 끝났으면 지시문대로 hc-lane report로 보고하고, 아직이면 남은 단계부터 이어서"

// adviseNudge <새 항목> <남길 열쇠>: 대기열 몫(끝났는데 보고 없음 1단계, Item.QueueAct)은 지휘에 안 보내고 hc-fill nudge 한 번 —
// 보냈으면 열쇠만 남기고(age_done분 뒤에도 그대로면 2단계가 주인에게), 못 보냈으면(받는 쪽 막힘·간격·모름) 지금처럼 주인에게
func adviseNudge(fresh []opsstate.Item, keep []string) ([]opsstate.Item, []string) {
	var o []opsstate.Item
	for _, it := range fresh {
		if it.QueueAct() {
			if _, rc := (Cmd{Name: SELF, Args: []string{"nudge", it.Lane(), nudgeDoneMsg, "--why", "끝났는데 보고 없음 — 대기열이 먼저 깨움(hc-fill advise)"}}).Run(); rc == 0 {
				keep = append(keep, it.Key)
				continue
			}
			say("손댈 것: %s nudge 못 함 — 주인 지휘에게", it.Lane())
		}
		o = append(o, it)
	}
	return o, keep
}

// adviseToReps <항목> <지금>: 프로젝트마다 한 사건, 받는 쪽은 watch가 고른다(13칸 저장소 → alert_coord@<프로젝트>, 저장소 모름이면 전역 대표).
// 보낸 항목의 열쇠를 돌려준다(실패·이미 있음으로 버려진 묶음은 다음에 다시). 한 바퀴에 한 번만 부른다 — 키가 「초:프로젝트」라 두 번 부르면
// 같은 프로젝트 둘째 사건이 같은 키로 버려진다(adviseTick이 주인들의 올린 단계와 주인 없는 항목을 모아 한 번)
func adviseToReps(its []opsstate.Item, now time.Time) []string {
	var ps []string
	by := map[string][]opsstate.Item{}
	for _, it := range its {
		if by[it.Project] == nil {
			ps = append(ps, it.Project)
		}
		by[it.Project] = append(by[it.Project], it)
	}
	var keep []string
	for _, p := range ps {
		g := by[p]
		if !adviseSend(adviseMsg(g), "", adviseRepKey(g, now, p), projRepoID(p)) {
			say("손댈 것 알림 실패(hc-lane report, 프로젝트 %s) — 다음에 다시", dash(p))
			continue
		}
		for _, it := range g {
			keep = append(keep, it.Key)
		}
	}
	return keep
}

// projRepoID <프로젝트>: 이 기계 그 프로젝트 저장소(repo 줄)의 origin 식별자(gitx.RepoID — hc-lane 사건 13칸과 같은 값), 모르면 빈 값.
// shortcut: 이 기계(대기열 기계) 클론만 본다 — 병합 줄 항목의 병합기가 이 기계에 있어 보통 있다, 없으면 전역 대표(지금과 같음)
func projRepoID(p string) string {
	d := repoOf(p, LOCAL)
	if p == "" || d == "" {
		return ""
	}
	out, rc := Cmd{Name: "git", Args: []string{"-C", d, "config", "--get", "remote.origin.url"}}.Run()
	if rc != 0 {
		return ""
	}
	return gitx.RepoID(out)
}

func adviseLine(e adviseEnt) string {
	if e.gone == 0 {
		return e.key
	}
	return e.key + "\t" + strconv.FormatInt(e.gone, 10)
}

// adviseTick <지금>: advise_every분(손잡이, 0이면 끔)마다 손댈 것을 다시 보고, 지난번 목록(<DATA>/advise.tsv — 첫 줄 본 초, 그다음
// 줄마다 열쇠, 사라진 열쇠는 「열쇠<탭>초」로 advise_flap분 기억)에 없던 항목이 생기면 운영 사건 한 번. 판정 못 함은 사건으로 내지 않는다.
// 보내기를 실패하면 그 열쇠를 안 적어 다음에 다시
func adviseTick(now time.Time) {
	every := knobInt("advise_every")
	if every == 0 || dry {
		return
	}
	p := DATA + "/advise.tsv"
	ls := readLines(p)
	if len(ls) > 0 {
		if t, err := strconv.ParseInt(ls[0], 10, 64); err == nil && now.Unix()-t < int64(every)*60 && now.Unix() >= t {
			return
		}
	}
	// 알린 열쇠: 떠 있는 것 + 사라졌지만 advise_flap분 안이라 기억하는 것(다시 생겨도 새 항목이 아니다). 기억이 지난 줄은 여기서 잊는다
	prev := map[string]bool{}
	var order []adviseEnt
	for _, e := range adviseRead(ls) {
		if prev[e.key] || e.gone > 0 && !adviseFlap(e.gone, now.Unix()) {
			continue
		}
		prev[e.key] = true
		order = append(order, e)
	}
	var keep []string
	var fresh []opsstate.Item
	items := adviseNow(now).Items
	// 재료를 못 읽은 바퀴: 그 재료로 찾는 지난 열쇠는 그대로 두고(지우면 회복한 바퀴에 같은 사건이 다시 나갔다), 그 재료에 딸린 새 항목도
	// 보내지 않고 미룬다(hc ls 한 번 못 읽을 때마다 단계 「모름」 레인이 lane-long으로 새로 나갔다) — 다음에 읽힌 바퀴에도 있으면 그때 한 번(advise-fixes)
	held := adviseHeld(items)
	now1 := map[string]bool{}
	for _, it := range items {
		now1[it.Key] = true
		switch {
		case it.Kind == "unknown":
		case it.Hold != "": // 운영 에이전트가 그대로 둠 — 보내지 않고 열쇠도 잊는다(사정이 바뀌어 다시 오르면 새로 알린다, opsstate stage.go)
		case prev[it.Key]:
			keep = append(keep, it.Key)
		case held(it.Key):
		default:
			fresh = append(fresh, it)
		}
	}
	for _, e := range order {
		switch {
		case now1[e.key]:
		case held(e.key) || e.gone > 0: // 모름은 줄 그대로(사라진 때도), 기억 중인 것도 그대로 — 두 번째 바퀴에 사라진 때를 새로 덮지 않는다
			keep = append(keep, adviseLine(e))
		case knobInt("advise_flap") > 0: // 읽었고 없음 — 사라진 때를 적어 둔다(advise_flap 0이면 바로 잊는다)
			keep = append(keep, adviseLine(adviseEnt{e.key, now.Unix()}))
		}
	}
	fresh, keep = adviseNudge(fresh, keep)
	owners, byOwner, rest := adviseRoute(fresh)
	// 다른 지휘에게 가던 참고 사본(hf:advise:ref:)은 적지 않는다 — 문이 밀어 넣지 않는데 사건 파일·판정 창만 먹었다(ht-alert-sources,
	// 7일 137건). 전체를 보려면 hc-fill advise
	var up []opsstate.Item // 주인에게 간 올린 단계 — 그 프로젝트 대표에게도(받는 쪽은 watch가 13칸 저장소로 고른다 — 주인과 같으면 그 지휘가 두 번 본다)
	for _, o := range owners {
		its := byOwner[o]
		if !adviseSend(adviseMsg(its), o, adviseKey(its, now, o), "") {
			say("손댈 것 알림 실패(hc-lane report --to %s) — 다음에 다시", o)
			continue
		}
		for _, it := range its {
			if it.Up {
				up = append(up, it)
			} else {
				keep = append(keep, it.Key)
			}
		}
	}
	// 프로젝트 대표 몫은 여기 한 곳에서 프로젝트마다 한 사건 — 주인들의 올린 단계 + 주인 없는 항목(병합 줄이 느림 등, 레인 없는 프로젝트
	// 항목이 전역 대표로 갔다). 주인마다 부르면 같은 프로젝트 둘째 사건이 같은 키로 버려졌다(ht-age-alert-route 1-나). 대표 사건이 실패한
	// 올린 단계는 열쇠를 안 남긴다 — 다음 바퀴에 주인·대표 둘 다 다시(감사 atpbniy 낮음 5)
	keep = append(keep, adviseToReps(append(up, rest...), now)...)
	if err := writeAtomic(p, strings.Join(append([]string{strconv.FormatInt(now.Unix(), 10)}, keep...), "\n")+"\n"); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
	}
}
