package main

// 줄의 끝(2026-12-01 ht-row-end-state — 같은 「끝남」 판정을 다섯 번 넘게 따로 고쳤다: status는 착지 표식, state·웹은 last.tsv 마지막
// 사건, ls는 터미널 목록, advise는 단계 글로 끝을 짐작해 같은 레인이 화면마다 달랐다). 대기열 바퀴가 끝을 알게 된 자리(rowEndTick —
// 레인 사건의 착지·반송 장부의 끝·받은편지 되돌려줌·꺼져 죽음 기록)에서 줄의 19~21칸(끝·끝 시각·끝 참조)에 한 번 적고, status·state·웹·
// ls·advise·넘기기(liveOn)는 그 칸만 읽는다(rowEnd). 끝을 정하는 함수는 rowEndJudge 하나. 상태 칸(6칸 up·sent·wait)은 그대로라 상태
// 칸으로 도는 다른 일(받은편지 회신·반송·이어 띄우기 등)은 전과 같다. 다시 띄우면(qset — 상태 칸을 쓰는 유일한 곳) 끝 칸을 지운다

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/tri"
)

// 끝 종류(19칸). 죽음만 「더 할 일 없음」이 아니다 — 실행이 끝났을 뿐 줄은 지휘의 hc-fill revive를 기다린다
const (
	endLanded  = "착지"   // 이 줄 접수 뒤 그 레인의 착지(레인 사건, 옛 줄은 착지 표식) — 참조는 sha 8(모르면 -)
	endBounce  = "반송끝"  // 반송이 끝남(반송 장부의 끝·이어 받은 줄 착지·이미 main) — 참조는 단계 글
	endSent    = "되돌려줌" // 받은편지 결과를 되돌려줌(상태 sent)
	endCleaned = "끝남"   // 정리됨(워크트리·브랜치 지움) 뒤 병합기 줄에도 없고 열린 반송도 없음 — 착지 기록은 없다
	endDead    = "죽음"   // 꺼져 죽음 확정(revive.tsv 죽음 + 터미널 없음)
)

var endKinds = map[string]bool{endLanded: true, endBounce: true, endSent: true, endCleaned: true, endDead: true}

// rowEndV: 줄의 끝 — 종류·끝 시각(유닉스 초)·참조(-는 없음)
type rowEndV struct {
	Kind string
	At   int64
	Ref  string
}

// Done: 더 할 일 없음(죽음은 아님)
func (e rowEndV) Done() bool { return e.Kind != "" && e.Kind != endDead }

// stage: 화면 단계 글과 종류(status·state·웹이 같은 글)
func (e rowEndV) stage(name string) (string, string) {
	switch e.Kind {
	case endLanded:
		t := "착지 "
		if e.Ref != "-" {
			t += e.Ref + " "
		}
		return t + time.Unix(e.At, 0).Format("01-02 15:04"), kDone
	case endBounce:
		if e.Ref == "-" {
			return "반송됨 — 끝", kDone
		}
		return e.Ref, kDone
	case endSent:
		return "되돌려줌", kDone
	case endDead:
		return "꺼져 죽음 — hc-fill revive " + name, kBlocked
	}
	return "끝남", kDone
}

// rowEnd <대기열 줄>: 그 줄의 끝 칸(화면이 「끝」을 아는 유일한 곳). 되돌려줌은 sent 줄에만, 그 밖은 up 줄에만 읽는다 — 끝 칸을 모르는
// 옛 판 hc-fill이 줄을 다시 띄우며(대기 → 떠 있음) 칸을 그대로 둔 줄을 끝으로 읽지 않게. 꼴이 틀리면 끝 아님
func rowEnd(r Row) (rowEndV, bool) {
	k := r.F(qEnd)
	if !endKinds[k] || (k == endSent) != (r.F(qState) == "sent") || k != endSent && r.F(qState) != "up" {
		return rowEndV{}, false
	}
	at, err := strconv.ParseInt(r.F(qEndAt), 10, 64)
	if err != nil {
		return rowEndV{}, false
	}
	return rowEndV{k, at, dash(r.F(qEndRef))}, true
}

// rowEndSet: 끝 칸을 적은 줄. 모자란 칸은 qset과 같이 -(우선순위는 normal)로 채우되 줄 ID(17칸)는 빈 값 그대로 — 16칸까지의 옛 줄은 줄 ID가
// 빈 값이라 그 값으로 줄을 찾는 곳(qset 등)이 그대로 찾게. 대기열을 읽는 화면은 빈 칸을 건너뛰지 않는다(splitRow)
func rowEndSet(r Row, e rowEndV) Row {
	for i := r.NF() + 1; i < qEnd; i++ {
		v := "-"
		switch i {
		case qPrio:
			v = "normal"
		case qRID:
			v = ""
		}
		r = r.Set(i, v)
	}
	return r.Set(qEnd, e.Kind).Set(qEndAt, strconv.FormatInt(e.At, 10)).Set(qEndRef, dash(strings.ReplaceAll(e.Ref, "\t", " ")))
}

// rowEndClear: 끝 칸을 지운 줄(다시 띄움·대기로 — qset). 끝 칸이 없는 줄은 그대로(칸을 늘리지 않는다)
func rowEndClear(r Row) Row {
	if r.NF() < qEnd {
		return r
	}
	return r.Set(qEnd, "-").Set(qEndAt, "-").Set(qEndRef, "-")
}

// endLand: 레인의 가장 늦은 착지 사건
type endLand struct {
	At  int64
	SHA string
}

// endFacts: 끝 판정 재료 — run 바퀴가 한 번 읽어 모든 줄에 쓴다
type endFacts struct {
	Land   map[string]endLand             // 레인 → 가장 늦은 착지 사건(EV). 사건을 못 읽었으면 nil(모름)
	Led    map[string]string              // 받은편지 장부 sent 줄 요청 ID → 바꾼 시각(stLedTimes)
	Last   map[string]Row                 // last.tsv
	Rld    []Row                          // 반송 장부 reland.tsv
	BnL    []bnRec                        // 그 장부의 반송마다(bnLedger)
	Rev    []Row                          // 꺼져 죽음 기록 revive.tsv
	Pos    func(r Row) int                // 병합기 줄 차례: 1부터 · 0 줄에 없음 · -1 모름
	Live   func(addr, name string) string // 터미널 지금(stLive 뜻: 빈 값 없음 · 「?」 모름)
	Marks  map[string]map[string]stMark   // 프로젝트 → 착지 표식(원격을 읽은 프로젝트만)
	Failed map[string]map[string]int64    // 프로젝트 → 반송 참조(원격을 읽은 프로젝트만)
	Bnc    func(r Row) bool               // git을 부를 수 있는 반송 판정(bnGit)을 이 바퀴에 해도 되나 — 아니면 그 줄은 모름(nil = 모두 함)
	InMain func(p, sha string) tri.State  // 완료 sha가 기본 가지에 들었나(doneInMain, nil = 모름) — 완료로 멈춘 줄(doneEnd)
	Quiet  func(r Row) bool               // 터미널 끝남 확정·임대 없음(doneQuiet, nil = 아님) — 커밋 없는 완료 줄(doneEnd)
	Born   func(p, sha string) int64      // 완료 커밋을 만든 때(doneBorn — 커밋 시각 유닉스 초, 0 = 모름, nil = 모름) — 바탕 커밋의 완료(doneEnd)
}

// rowEndJudge <줄> <재료>: 줄이 끝났나 — 끝을 정하는 유일한 함수. 모르면 끝 아님(적지 않는다). 대기 줄은 늘 끝 아님
func rowEndJudge(r Row, f endFacts) (rowEndV, bool) {
	since := sinceSec(r)
	if r.F(qState) == "sent" {
		at := stSentAt(r, f.Led)
		if at == 0 { // 장부에 없음(손으로 되돌린 줄·지운 장부) — 접수 때로(그 전에는 안 끝났다)
			at = since
		}
		return rowEndV{endSent, at, "-"}, at > 0
	}
	if r.F(qState) != "up" || since == 0 {
		return rowEndV{}, false
	}
	name, p := r.F(qName), r.F(qProj)
	pos := f.Pos(r)
	if pos > 0 { // 병합기 줄에 있음(다시 낸 제출) — 아직
		return rowEndV{}, false
	}
	if x, ok := f.Land[name]; ok && x.At >= since {
		return rowEndV{endLanded, x.At, head(x.SHA, 8)}, true
	}
	last := f.Last[name]
	// 이 줄의 마지막 사건(last.tsv — 바퀴가 사건에서 적는다. 사건 파일을 갈아 사건에 없는 옛 착지도 여기 남는다): 같은 줄 ID거나 접수 뒤 시각
	mine := last != nil && (r.F(qRID) != "" && last.F(lsRID) == r.F(qRID) || int64(num(last.F(lsAt))) >= since)
	if mine && last.F(lsState) == "착지" {
		at := int64(num(last.F(lsAt)))
		if at == 0 {
			at = time.Now().Unix()
		}
		return rowEndV{endLanded, at, head(dash(last.F(lsSHA)), 8)}, true
	}
	if mk := f.Marks[p]; mk != nil {
		if t, at := stEnd(r, pos, mk); t != "" {
			return rowEndV{endLanded, at, head(mk[name].SHA, 8)}, true
		}
	}
	live := f.Live(r.F(qAddr), name)
	if bnGit(r, f) && f.Bnc != nil && !f.Bnc(r) { // 반송 판정(git)을 이번 바퀴에 미룬 줄 — 모름
		return rowEndV{}, false
	}
	if t, at, end := stBounce(r, pos, f.Rld, f.Failed[p], last, live, stSee{Marks: f.Marks[p], Alive: f.Live}); end {
		if at == 0 {
			at = time.Now().Unix()
		}
		return rowEndV{endBounce, at, t}, true
	} else if t != "" { // 반송이 아직 열림(다시 맞춤 중·이어 받은 줄 기록 없음)
		return rowEndV{}, false
	}
	if b, ok := bnLast(f.BnL, name, since); ok && b.open() { // 장부의 반송이 아직 열림(맡김·띄움 대기·고치는 중·다시 냄 — bounce_state.go)
		return rowEndV{}, false
	}
	// 「완료」로 멈춘 줄 — 완료 sha가 이미 기본 가지에 듦·커밋 없는 완료 뒤 터미널·임대 없음(donestale.go). 끝 칸이 이미 있는 줄은 git을
	// 부르지 않는다(rowEndTick — 사건으로만 착지로 고친다)
	if _, had := rowEnd(r); mine && !had {
		if e, ok := doneEnd(r, last, live, f); ok {
			return e, true
		}
	}
	// 정리됨 사건이 없던 옛 꼴(11-18 13칸 줄): 레인이 손으로 지우고 마지막 보고를 「정리 끝 — 워크트리·브랜치 지움」으로 남겼다 — 같은 끝
	if pos == 0 && mine && (last.F(lsState) == "정리됨" || strings.HasPrefix(last.F(lsMsg), "정리 끝")) {
		at := int64(num(last.F(lsAt)))
		if at == 0 {
			at = time.Now().Unix()
		}
		return rowEndV{endCleaned, at, "-"}, true
	}
	if live == "" || live == "-" {
		rid, a := dash(r.F(qRID)), r.F(qAddr)
		for _, x := range f.Rev {
			if x.F(rvLane) == name && x.F(rvRID) == rid && x.F(rvOld) == a && strings.HasPrefix(x.F(rvWhat), "죽음") {
				return rowEndV{endDead, int64(num(x.F(rvAt))), "-"}, true
			}
		}
	}
	return rowEndV{}, false
}

// bnGit: 그 줄의 반송 판정(stBounce)이 git을 부를 수 있나 — 장부 마지막이 옛 판 다시 맞춤 줄(넣음)이거나, 장부에 없는데 이 줄 접수 뒤의
// 원격 반송 참조가 있다(bounceEnd → bounceInMain). 장부가 끝·보냄 등이면 장부만 읽는다
func bnGit(r Row, f endFacts) bool {
	since := sinceSec(r)
	if b, ok := bnLast(f.BnL, r.F(qName), since); ok {
		return b.What == "넣음"
	}
	fs, ok := f.Failed[r.F(qProj)][r.F(qName)]
	return ok && fs >= since
}

// sinceSec: 줄 접수 초(모르면 0)
func sinceSec(r Row) int64 {
	s, _ := sinceOf(r)
	return int64(num(s))
}

// endLands: 레인 사건(EV)의 착지 → 레인마다 가장 늦은 것. 운영 사건은 뺀다. 사건을 못 읽었으면 nil. 착지 장부(opsstate.LandedEvents —
// 「오늘 착지」 수)와 달리 「이미 … 에 있음」(새 커밋 없이 끝난 제출)도 끝이다: 그 레인 내용은 기본 가지에 있어 줄에 할 일이 없다 — 수에
// 안 드는 것은 새 커밋이 아니어서다(ht-row-end-state 감사 낮음 2). 장부는 sha가 없어 사건을 직접 읽는다(같은 파서 events.Parse)
func endLands(ev []string, bad bool) map[string]endLand {
	if bad {
		return nil
	}
	m := map[string]endLand{}
	for _, l := range ev {
		e, ok := events.Parse(l)
		if !ok || e.State != "착지" || e.Lane == "" || e.Lane == "-" || e.KindOf() == events.KindOps {
			continue
		}
		t, err := time.Parse(time.RFC3339, e.Time)
		if err != nil {
			continue
		}
		if t.Unix() >= m[e.Lane].At {
			m[e.Lane] = endLand{t.Unix(), dash(e.SHA)}
		}
	}
	return m
}

// rowEndRemoteEvery: 착지 표식·반송 참조를 원격에서 읽는 사이(프로젝트마다, 초) — 사건으로 끝을 모르는 조용한 줄이 있을 때만. 바퀴마다 부르지 않게
const rowEndRemoteEvery = 600

// rowEndBncMax: 한 바퀴에 git을 부를 수 있는 반송 판정(bnGit) 줄 수 상한 — 나머지는 다음 바퀴에(시작 자리를 분마다 돌린다)
const rowEndBncMax = 10

// rowEndRemoteFile: 프로젝트마다 마지막으로 원격을 읽은 초 「프로젝트 초」
func rowEndRemoteFile() string { return DATA + "/rowend-remote.tsv" }

// rowEndTick: run 바퀴 — 끝 칸이 없는 떠 있음·되돌려줌 줄(감사 줄 포함)을 rowEndJudge로 보고 끝이면 적는다. 「끝남」·「반송끝」·「죽음」으로
// 적힌 줄에 그 뒤 착지가 보이면 착지로 고친다(사건으로만 — git·원격 안 부름). 「죽음」 줄의 터미널이 살아 있는 에이전트로 보이면 끝 칸을
// 지운다(원격이 늦게 답한 바퀴의 거짓 죽음 — ht-fill-false-dead-fix). 사건으로 끝을 모르는 조용한 줄(터미널 없음·모름)이 있는 프로젝트는 rowEndRemoteEvery마다 ls-remote 한 번으로
// 착지 표식·반송 참조·병합기 줄을 함께 본다. 쓰기는 대기열 잠금 안에서 한 번(그 사이 바뀐 줄 — 상태가 다르거나 이미 끝 칸 — 은 건너뜀)
func rowEndTick() {
	var cand []Row
	for _, r := range qRows() {
		if st := r.F(qState); st != "up" && st != "sent" || r.F(qName) == "" {
			continue
		}
		if e, ok := rowEnd(r); ok && e.Kind != endCleaned && e.Kind != endBounce && e.Kind != endDead {
			continue
		}
		cand = append(cand, r)
	}
	if len(cand) == 0 {
		return
	}
	snap := tableSnap()
	f := endFacts{Land: endLands(EV, EVBAD), Led: stLedTimes(), Last: map[string]Row{}, Rld: readRows(DATA + "/reland.tsv"), Rev: readRows(rvFile()),
		Live: func(a, n string) string { return tickLive(snap, a, n) }, Marks: map[string]map[string]stMark{}, Failed: map[string]map[string]int64{}}
	for _, x := range readRows(DATA + "/last.tsv") {
		f.Last[x.F(lsName)] = x
	}
	f.BnL = bnLedger(f.Rld)
	mr, mg := maLoad(), map[string]bool{}
	for _, c := range confRows("merger") {
		if len(c) >= 3 {
			mg[c[1]] = true
		}
	}
	rq := map[string][]string{} // 원격을 읽은 프로젝트의 병합기 줄
	f.Pos = func(r Row) int {
		p, n := r.F(qProj), r.F(qName)
		if q, ok := rq[p]; ok {
			for i, l := range q {
				if l == n {
					return i + 1
				}
			}
			return 0
		}
		if !mg[p] {
			return 0
		}
		ma, ok := mr[p]
		pos, known, _ := maPos(ma, ok, n)
		if !known {
			return -1
		}
		return pos
	}
	now := time.Now().Unix()
	rowEndRemote(cand, &f, rq, now)
	// git을 부를 수 있는 반송 판정은 한 바퀴에 rowEndBncMax 줄까지 — 시작 자리를 분마다 돌려 같은 줄만 보지 않게
	var gits []Row
	for _, r := range cand {
		if _, had := rowEnd(r); !had && r.F(qState) == "up" && bnGit(r, f) { // 끝 칸이 있는 줄은 사건으로만 착지로 고친다 — git 안 부름
			gits = append(gits, r)
		}
	}
	bnc := map[string]bool{}
	for i := range min(len(gits), rowEndBncMax) {
		r := gits[(int(now/60)+i)%len(gits)]
		bnc[r.F(qName)+"\x00"+r.F(qRID)] = true
	}
	f.Bnc = func(r Row) bool { return bnc[r.F(qName)+"\x00"+r.F(qRID)] }
	f.InMain, f.Quiet, f.Born = doneInMain, doneQuiet, doneBorn

	type judged struct {
		e    rowEndV
		addr string // 판정 때의 주소 — 잠금 밖 판정과 쓰기 사이에 다시 띄운(같은 줄 ID·새 주소) 줄에 옛 판정을 적지 않게
	}
	got := map[string]judged{}
	clr := map[string]string{} // 거짓 「죽음」을 지울 줄 → 판정 때의 주소
	for _, r := range cand {
		if e, ok := rowEndJudge(r, f); ok && rowEndNew(r, e) {
			got[r.F(qName)+"\x00"+r.F(qRID)] = judged{e, r.F(qAddr)}
			continue
		}
		// 터미널이 살아 있는 에이전트로 보인다(빈 셸 「-」·모름 「?」 아님) — 원격이 늦게 답한 바퀴의 거짓 죽음
		if v := f.Live(r.F(qAddr), r.F(qName)); v == "" || v == "-" || strings.HasPrefix(v, "?") {
			continue
		}
		if o, had := rowEnd(r); had && o.Kind == endDead {
			clr[r.F(qName)+"\x00"+r.F(qRID)] = r.F(qAddr) // 끝 칸을 지워 진행 단계가 다시 보이게(ht-fill-false-dead-fix)
		} else if r.F(qState) == "up" && rvOpen(f.Rev, r.F(qName), r.F(qRID), r.F(qAddr)) {
			rvRecover(r.F(qName), r.F(qRID), r.F(qAddr)) // 끝 칸은 없거나 다른 값 — 죽음 일화 기록만 정리(결함 b9439a367a9a)
		}
	}
	if len(got) == 0 && len(clr) == 0 {
		return
	}
	if dry {
		say("%s줄 끝 %d줄 적음 · %d줄 지움", P, len(got), len(clr))
		return
	}
	n := 0
	var out []Row    // 바깥 길 착지로 닫은 줄(쓴 뒤 사건 한 줄씩 — donestale.go doneOutReport)
	var healed []Row // 거짓 죽음 끝 칸을 지운 줄 — 쓴 뒤 revive.tsv의 그 죽음 일화 기록도 지운다(revive_recover.go, 결함 aba3fa3e)
	if rc := withQ(func() {
		rs := qRowsW()
		for i, r := range rs {
			if a, ok := clr[r.F(qName)+"\x00"+r.F(qRID)]; ok {
				if o, had := rowEnd(r); had && o.Kind == endDead && r.F(qAddr) == a {
					rs[i] = rowEndClear(r)
					healed = append(healed, r)
					n++
				}
				continue
			}
			j, ok := got[r.F(qName)+"\x00"+r.F(qRID)]
			e := j.e
			if !ok || r.F(qAddr) != j.addr || (e.Kind == endSent) != (r.F(qState) == "sent") || e.Kind != endSent && r.F(qState) != "up" || !rowEndNew(r, e) {
				continue
			}
			rs[i] = rowEndSet(r, e)
			n++
			if outLanded(e) {
				out = append(out, rs[i])
			}
		}
		if n > 0 {
			if err := writeAtomic(Q, rowsText(rs)); err != nil {
				fmt.Fprintf(os.Stderr, "hc-fill: 줄 끝: %v\n", err)
				n, out, healed = 0, nil, nil
			}
		}
	}); rc != 0 {
		say("줄 끝 보류: 대기열 잠금(종료 %d) — 다음 바퀴에", rc)
		return
	}
	if n > 0 {
		say("줄 끝 %d줄 적음", n)
	}
	for _, r := range healed {
		rvRecover(r.F(qName), r.F(qRID), r.F(qAddr))
	}
	for _, r := range out {
		e, _ := rowEnd(r)
		doneOutReport(r, e)
	}
}

// rowEndNew: 그 줄에 이 끝을 적을까 — 끝 칸이 없거나, 「끝남」·「반송끝」·「죽음」을 착지로 고칠 때만(한 번 적은 끝은 그대로). 반송끝: 반송을
// 그만둔 뒤 hc-fill requeue로 다시 내 착지한 줄(12-02 lf-e2e10). 죽음: 늦게 답한 원격을 죽음으로 잘못 본 뒤 그 레인이 착지한 줄
func rowEndNew(r Row, e rowEndV) bool {
	o, had := rowEnd(r)
	return !had || (o.Kind == endCleaned || o.Kind == endBounce || o.Kind == endDead) && e.Kind == endLanded
}

// rowEndRemote: 사건으로 착지를 모르는 조용한 떠 있음 줄(터미널 없음·모름)이 있는 프로젝트마다, 마지막으로 읽은 지 rowEndRemoteEvery 넘었으면
// ls-remote 한 번 — 병합기 줄(rq)·착지 표식·반송 참조를 f에. 읽은 시각은 rowEndRemoteFile에(dry-run은 안 씀)
func rowEndRemote(cand []Row, f *endFacts, rq map[string][]string, now int64) {
	stamp := map[string]int64{}
	for _, x := range readRows(rowEndRemoteFile()) {
		stamp[x.F(kvKey)] = int64(num(x.F(kvVal)))
	}
	want := map[string]bool{}
	for _, r := range cand {
		if _, had := rowEnd(r); had || r.F(qState) != "up" || now-stamp[r.F(qProj)] < rowEndRemoteEvery {
			continue // 「끝남」 줄은 사건으로만 착지로 고친다 — 착지 없이 버린 레인 때문에 원격을 10분마다 영영 부르지 않게(감사 낮음 3)
		}
		if x, ok := f.Land[r.F(qName)]; ok && x.At >= sinceSec(r) {
			continue
		}
		if v := f.Live(r.F(qAddr), r.F(qName)); v == "" || v == "-" || strings.HasPrefix(v, "?") {
			want[r.F(qProj)] = true
		}
	}
	if len(want) == 0 {
		return
	}
	for p := range want {
		repo := repoOf(p, LOCAL)
		if repo == "" {
			continue
		}
		stamp[p] = now
		out, rc := run("git", "-C", repo, "ls-remote", "origin", "refs/merge-queue/*", "refs/hc-landed/*", "refs/merge-failed/*")
		if rc != 0 {
			say("%s줄 끝: %s 원격을 못 읽음 — 그 프로젝트 옛 줄 착지 표식은 다음에", P, p)
			continue
		}
		q, _ := stRemote(out)
		rq[p] = q
		f.Marks[p], f.Failed[p] = stMarks(out), stFailed(out)
	}
	if dry {
		return
	}
	var b strings.Builder
	for p, s := range stamp {
		fmt.Fprintf(&b, "%s\t%d\n", p, s)
	}
	if err := writeAtomic(rowEndRemoteFile(), b.String()); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: 줄 끝 원격 시각: %v\n", err)
	}
}
