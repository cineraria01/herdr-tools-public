// gatesend.go: watch가 한 문(gate.go judge)을 부르는 자리 — 이 바퀴 재료(gworld)를 짓고, 보낼 줄을 고르고(gateSend), 밀어 넣지 않을·묵은
// 사건은 커서에만 적는다. 옛 wfilter·prevseen·alertSend·repoSend·resolved·repSaw(남의 커서와 이 watch의 유예 표로 정하던 갈래)를 접었다
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/tri"
)

// world: 이 바퀴 판정 재료 — 사건 창(e.win)·손잡이·지휘 확인(바퀴 캐시). 커서는 넣지 않는다.
// lines가 있으면 창에서 그 줄들의 레인(맨 앞 못 맡김은 그 맨 앞 레인도)의 사건만 푼다 — 판정은 같은 레인 사건만 보니(풀림·물려받기)
func (e *ev) world(lines []string) *gworld {
	if e.gfirst == nil {
		e.gfirst = map[string]time.Time{}
	}
	now := time.Now()
	for k, t := range e.gfirst {
		if now.Sub(t) > staleAge+time.Hour {
			delete(e.gfirst, k)
		}
	}
	w := &gworld{now: now, repo: e.lrepo, recv: e.recvOK, reps: e.repList, here: e.repHere, term: e.termRepo, laneOwner: e.laneOwner,
		knob: func(n string) string { v, _ := e.knob(n); return v },
		first: func(k string) time.Time {
			if t, ok := e.gfirst[k]; ok {
				return t
			}
			e.gfirst[k] = now
			return now
		}}
	var need map[string]bool
	if lines != nil {
		need = map[string]bool{}
		for _, l := range lines {
			x := events.Cols(l)
			need[x.Lane] = true
			if m := reFront.FindStringSubmatch(x.Msg); m != nil {
				need[m[1]] = true
			}
		}
	}
	for _, l := range e.win {
		if need != nil && !need[laneField(l)] {
			continue
		}
		if x := events.Cols(l); x.N >= 7 {
			w.hist = append(w.hist, x)
		}
	}
	return w
}

// gate: 이 watch(--to)가 이 바퀴에 보낼 줄 — 판정은 e.vd, 받는 쪽 한 구절은 e.rtag, 묵은 사건의 시각 머리는 e.rpre.
// 밀어 넣지 않음·묵음(보내지 않는 것)은 커서에 적고, 이 지휘가 받는 쪽이던 묵은 사건은 watch.log에 한 줄
func (e *ev) gate(lines []string) []string {
	getMemo, repoMemo = map[string]getRes{}, map[string]repoAt{}
	defer func() { getMemo, repoMemo = nil, nil }()
	e.occ, e.rcv, e.reps, e.lown = map[string]tri.State{}, map[string]tri.State{}, map[string][]string{}, map[string]string{}
	e.vd, e.rtag, e.rpre = map[string]gverdict{}, map[string]string{}, map[string]string{}
	w := e.world(lines)
	me := lastSeg(e.wto)
	var out, cur, old, lost []string
	var lostSeen map[string]bool // 이 바퀴 처음 쓸 때 보냄 기록에서(다른 지휘 watch도 같은 파일에 적는다)
	var notes heldNotes          // 남긴 판단 필요가 alert_escalate_min 넘게 안 간 것 — 이 watch가 전역 대표면 내용 없이 수만(gateheld.go)
	defer func() { e.noteSend(notes) }()
	for _, l := range lines {
		if l == "" {
			continue
		}
		x := events.Cols(l)
		if x.Lane == "hc-lane-wait" { // watch 스스로의 알림(hc ls 실패 등)
			out = append(out, l)
			continue
		}
		k := lineKey(l)
		v := w.judge(x)
		e.vd[k] = v
		if v.held && v.to != me {
			if !v.stale || staleKeep(v, w.now) { // 묵은 남김 사건으로는 그 지휘 watch를 다시 띄우지 않는다(감사 2차 B4 — 돌아와 한가로 끝난 뒤 약 65분마다 되풀이)
				e.heldWake(v.to)
			}
			notes.add(v, me, k, x.Lane, w.now)
		}
		if ok, tag := gateSend(v, me, w.now); ok {
			e.rtag[k] = tag
			if v.stale {
				e.rpre[k] = "[" + clock(v.at) + "] "
			}
			out = append(out, l)
			continue
		}
		// 커서에 적는 것은 밀어 넣지 않음과, 이 지휘가 받는 쪽(또는 모두)이던 묵은 사건만 — 받는 쪽이 없거나 남의 몫인 묵은 사건은 이 커서에
		// 적지 않는다: 뒤에 이 지휘가 받는 쪽이 되면(그 프로젝트 폴더로 옴 등) 「못 보낸 소식」으로 세게(ht-audit-fix-1212 — 받는 쪽이 없던
		// 프로젝트 소식을 모든 watch가 커서에 적어 조용히 잃었다). 사건 원문은 events.tsv에 그대로다
		// 받는 쪽이 빈 프로젝트 소식(v.note — 그 프로젝트 지휘가 없음)은 전역 대표가 묵음 때 내용 없이 「못 보낸 소식」 셈에 넣는다(감사 1차 M-1)
		// 남긴 소식(v.held — 그 지휘가 끝내 안 돌아옴)도 같은 길(감사 2차 B3). 돌아온 그 지휘 watch가 먼저 세면 #lost 열쇠로 한 번만
		nobody := (v.to == "" || v.held && v.to != me) && v.note == me && v.br != brNow
		if v.br == brMute || v.stale && !staleKeep(v, w.now) && (v.to == me || v.all || nobody) {
			cur = append(cur, k)
			if v.stale && v.br != brMute && (v.to == me || nobody) {
				over := ""
				if v.br == brNow && v.open {
					over = ", 상한 " + mins(staleMax) + " 넘음"
				}
				what := digestCut(wpart(l), 160)
				if nobody { // 다른 프로젝트 지휘(전역 대표)의 화면·기록에 원문을 싣지 않는다 — 저장소·상태·시각만
					what = "받는 쪽 없는 " + lastSeg(v.repo) + " " + x.State + " " + events.UTC(v.at)
				}
				old = append(old, "안 보냄(묵음 "+mins(w.now.Sub(v.at))+over+"): "+what+" — "+v.kind)
				if lostSeen == nil {
					lostSeen = lostKeys(e.wsf)
				}
				if id := lostID(k); !lostSeen[id] && e.bornBefore(v.at) {
					lostSeen[id] = true
					ln := []string{lostMark, me, x.State, events.UTC(v.at), id}
					if nobody {
						ln = append(ln, v.repo) // 여섯째 칸: 받는 쪽이 없던 저장소(lostText가 「받는 쪽 없던 저장소」로)
					}
					lost = append(lost, strings.Join(ln, tab))
					e.lost.add(x.State, v.at)
					if nobody {
						e.lost.addRepo(v.repo)
					}
				}
			}
		}
	}
	if len(lost) > 0 && e.wsf != "" && appendLines(e.wsf, lost...) != nil { // 커서보다 먼저 — 새 판으로 넘어가도 셈이 남게(lostTold)
		fmt.Fprintf(os.Stderr, "hc-lane watch: 보냄 표시를 쓰지 못했다: %s\n", e.wsf)
	}
	if len(cur) > 0 {
		e.appendCur(cur...)
	}
	// 묵은 것 기록: 바퀴에 셋까지 한 줄씩, 넘으면 한 줄로(옛 커서로 처음 도는 watch가 수천 줄을 남기지 않게)
	if len(old) > 3 {
		old = []string{strconv.Itoa(len(old)) + "건 " + old[0] + " 외"}
	}
	for _, l := range old {
		e.wlog(l)
	}
	return out
}

// lostN: 이 지휘가 받는 쪽이었는데 묵어(staleAge) 버린 사건 수 — 버리기는 그대로 두고 수만 알린다(2026-12-03 ht-watch-words J-10:
// 12-02 지휘 질문 창 보류 사이 「안 보냄(묵음 120분)」 33줄, 착지 일곱이 지휘에게 안 갔는데 지휘는 몰랐다)
type lostN struct {
	n, land, block int
	since          time.Time // 버린 것 가운데 가장 이른 사건 시각
	repos          []string  // 그 가운데 받는 쪽이 없던 프로젝트 소식의 저장소(전역 대표가 대신 센 것 — 감사 1차 M-1)
}

// addRepo: 받는 쪽이 없던 저장소 하나(겹치면 한 번)
func (l *lostN) addRepo(r string) {
	if r != "" && !has(l.repos, r) {
		l.repos = append(l.repos, r)
	}
}

func (l *lostN) add(st string, at time.Time) {
	l.n++
	switch st {
	case "착지":
		l.land++
	case "막힘":
		l.block++
	}
	if l.since.IsZero() || at.Before(l.since) {
		l.since = at
	}
}

// lostText: 지휘에게 보내는 한 줄(버린 것이 없으면 "")
func (l lostN) lostText() string {
	if l.n == 0 {
		return ""
	}
	rs := ""
	if len(l.repos) > 0 {
		var ps []string
		for _, r := range l.repos {
			ps = append(ps, lastSeg(r))
		}
		rs = " · 받는 쪽 지휘가 없던 프로젝트 " + strings.Join(ps, "·")
	}
	return fmt.Sprintf("hc-lane watch: 못 보낸 소식 %d건(착지 %d · 막힘 %d%s) — 보내지 못한 채 %s 넘게 묵어 버렸다. 목록은 hc-lane events --since %s",
		l.n, l.land, l.block, rs, mins(staleAge), events.UTC(l.since))
}

// lostMark·lostSentMark: 보냄 기록(공용 sent)의 「<표식><탭><지휘 ID>…」 — 버린 사건 한 줄마다 「#lost 지휘 상태 시각 <사건 열쇠>」, 그 지휘에게
// 수를 보냈으면 「#lostsent 지휘」. 지휘 칸이 있어 같은 기계의 다른 지휘 watch 몫과 섞이지 않고, 열쇠가 있어 같은 사건을 두 번 세지 않는다
const lostMark, lostSentMark = "#lost", "#lostsent"

// lostID <사건 열쇠>: #lost 줄의 열쇠 칸 — 열쇠 원문(탭이 든 사건 줄)이 아니라 해시라 공용 기록의 다른 읽는 쪽이 사건으로 볼 일이 없다
func lostID(k string) string {
	s := sha256.Sum256([]byte(k))
	return hex.EncodeToString(s[:8])
}

// lostKeys <보냄 기록>: 어느 지휘 몫이든 이미 #lost로 센 사건(lostID) — 사건마다 한 번만 센다(감사 atpfniy-c1zuco 중간 1: 앞 대표가 알린 사건을
// 새 커서로 뜬 다음 대표의 첫 바퀴가 다시 셌다)
func lostKeys(sent string) map[string]bool {
	ks := map[string]bool{}
	if sent == "" {
		return ks
	}
	ls, _ := readLines(sent)
	for _, s := range ls {
		if f := strings.SplitN(s, tab, 5); len(f) == 5 && f[0] == lostMark {
			id, _, _ := strings.Cut(f[4], tab) // 여섯째 칸(받는 쪽 없던 저장소)은 열쇠가 아니다
			ks[id] = true
		}
	}
	return ks
}

// bornBefore <사건 시각>: 이 watch의 지휘가 그 사건 전에 생겼나 — 생기기 전 사건은 그 지휘가 「못 받은」 것이 아니다(감사 atpfniy-c1zuco 중간 1).
// 생긴 시각(created_ms)은 pid 동안 그대로라 한 번만 묻는다. 모르면(지휘 조회 실패) 센다 — 위 열쇠가 두 번 세기는 막는다
func (e *ev) bornBefore(at time.Time) bool {
	if e.wborn == 0 {
		e.wborn = -1
		if b, ok := liveRun(e.wto); ok {
			if n, err := strconv.ParseInt(b, 10, 64); err == nil {
				e.wborn = n
			}
		}
	}
	return e.wborn < 0 || e.wborn <= at.UnixMilli()
}

// lostTold <보냄 기록> <지휘 ID>: 그 지휘에게 아직 수를 안 보낸 버린 사건(마지막 #lostsent 뒤의 #lost) — watch가 새 판으로 넘어가도 이어 센다
func lostTold(sent, me string) lostN {
	var l lostN
	if sent == "" {
		return l
	}
	ls, _ := readLines(sent)
	for _, s := range ls {
		f := strings.SplitN(s, tab, 5)
		switch {
		case len(f) < 2 || f[1] != me:
		case f[0] == lostSentMark:
			l = lostN{}
		case f[0] == lostMark && len(f) == 5:
			at, err := time.Parse(time.RFC3339, f[3])
			if err != nil {
				at = time.Now()
			}
			l.add(f[2], at)
			if _, r, ok := strings.Cut(f[4], tab); ok {
				l.addRepo(r)
			}
		}
	}
	return l
}

// lostSend: 버린 것이 있으면 한 줄 — 보낼 수 있는 첫 바퀴에(질문 창 보류·보내기 실패면 다음 바퀴에 다시, 셈은 이어 쌓인다)
func (e *ev) lostSend() {
	m := e.lost.lostText()
	if m == "" || !e.wsend(m) {
		return
	}
	e.wlog(strings.TrimPrefix(m, "hc-lane watch: "))
	e.lost = lostN{}
	if e.wsf != "" && appendLines(e.wsf, lostSentMark+tab+lastSeg(e.wto)) != nil {
		fmt.Fprintf(os.Stderr, "hc-lane watch: 보냄 표시를 쓰지 못했다: %s\n", e.wsf)
	}
}

// waitSent: 지휘가 wait로 받은 사건 가운데 한 문이 그 지휘를 받는 쪽으로 정한 것은 공용 보냄 기록에도 적는다 — 「누가 받았나」는 sent
// 한 곳이라, 그 지휘가 끝난 뒤 다음 받는 쪽 watch가 다시 보내지 않는다(옛 prevseen이 옛 주인 커서로 하던 일). 남의 사건을 본 wait는 안 적는다
func (e *ev) waitSent(lines []string) {
	me := os.Getenv("HC_TERMINAL_ID")
	if me == "" || len(lines) == 0 {
		return
	}
	getMemo, repoMemo = map[string]getRes{}, map[string]repoAt{}
	defer func() { getMemo, repoMemo = nil, nil }()
	e.wto, e.occ, e.rcv, e.reps, e.lown = me, map[string]tri.State{}, map[string]tri.State{}, map[string][]string{}, map[string]string{}
	defer func() { e.wto = "" }()
	w := e.world(lines)
	var sk []string
	for _, l := range lines {
		if x := events.Cols(l); x.N >= 7 && x.Lane != "hc-lane-wait" {
			// 자기가 주인으로, 또는 주인 후보가 아예 없는 사건을 대표로 받은 것만 — 주인 watch가 잠깐 안 돌아 대표로 정해진 남의 사건은
			// 그 주인 watch 몫으로 남긴다
			if v := w.judge(x); !v.all && v.to == lastSeg(me) && (v.owner == v.to || !v.hadOwner) && v.br != brMute && v.br != brHold {
				sk = append(sk, lineKey(l))
			}
		}
	}
	if err := appendLines(e.ed+"/sent", sk...); err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane wait: 보냄 표시를 쓰지 못했다: %s/sent\n", e.ed)
	}
}

// gateSend: 이 watch(me)가 그 판정의 사건을 지금 보내나와 글 끝 한 구절 — 순수.
// 받는 쪽이 나 · 받는 쪽 확인 못 한 판단 필요(모두) · 놓침 막기(받는 쪽이 nextAt까지 안 받았고 다음 사람이 나)만. 묵은 것은 staleKeep만
func gateSend(v gverdict, me string, now time.Time) (bool, string) {
	switch {
	case v.br == brMute || v.br == brHold:
		return false, ""
	case v.stale && !staleKeep(v, now):
		return false, ""
	case v.all, v.to == me:
		return true, v.tag
	case v.next == me && !v.stale && !now.Before(v.nextAt): // 묵은 것은 받는 쪽 한 명에게만(시각 붙여)
		return true, " → 놓침 막기(" + v.to + " " + mins(now.Sub(v.at)) + " 안 받음)"
	}
	return false, ""
}

// staleKeep: 묵은 사건의 예외 — 안 풀린 판단 필요이고 staleMax 안(origin 규칙에 나이 상한 하나 — 지휘 결정: 이미 판정한 사건은 커서에
// 있어 다시 문에 안 들어오니, 예외가 먹는 것은 늦게 들어온 사건(끊겼던 기계 — 가야 함)과 새 커서(상한이 막음)뿐이다)
func staleKeep(v gverdict, now time.Time) bool {
	return v.br == brNow && v.open && now.Sub(v.at) <= staleMax
}

// recvOK: 그 지휘가 지금 받을 수 있나 — 지휘 확인(coordCheck)·실행(run이 있으면 created_ms)·그 지휘의 watch가 돎(이 watch 자신은 늘).
// watch가 없는 지휘에게 정하면 아무도 안 밀어 넣으니 그 지휘는 건너뛴다(다음 사람 — 늦을 뿐 놓치지 않음). 바퀴마다 한 번(e.rcv)
func (e *ev) recvOK(addr, run string) tri.State {
	a := lastSeg(addr)
	k := a + "@" + run
	if r, ok := e.rcv[k]; ok {
		return r
	}
	r := tri.Yes // 이 watch 자신은 바퀴 앞 지휘 확인(wcheck)을 지났다
	if a != lastSeg(e.wto) {
		r = e.coordOK(a)
	}
	if r == tri.Yes && run != "" {
		if c, ok := liveRun(a); !ok {
			r = tri.Unknown
		} else if c != run {
			r = tri.No
		}
	}
	if r == tri.Yes && a != lastSeg(e.wto) && !watchUp(e.ed, a) {
		r = tri.No
	}
	if e.rcv == nil {
		e.rcv = map[string]tri.State{}
	}
	e.rcv[k] = r
	return r
}

// liveRun: 살아 있는 터미널의 지금 실행(created_ms) — hcGet(바퀴 안에서는 getMemo로 지휘 확인과 한 번), 모르면 false
func liveRun(a string) (string, bool) {
	t, found, err := hcGet(10, a)
	if err != nil || !found || t.State != "live" || t.Created <= 0 {
		return "", false
	}
	return strconv.FormatInt(t.Created, 10), true
}

// watchUp: 그 지휘의 watch가 이 기계에서 도나(잠금 폴더 watch.<주소>의 pid가 hc-lane watch) — 시험이 바꿔 끼운다
// shortcut: 한 번 hc-lane watch로 확인한 잠금 pid는 살아 있는 동안(kill 0) ps 없이 그대로 친다 — 그 pid가 끝나고 다른 프로세스에 다시
// 쓰이면 한 바퀴 틀릴 수 있다(잠금 pid가 바뀌거나 그 pid가 끝나면 다시 ps), 잦아지면 pid 시작 시각까지 견준다
var watchUp = func(ed, a string) bool {
	lk := ed + "/watch." + ckey(a)
	if b, err := os.ReadFile(lk + "/pid"); err == nil {
		if p := strings.TrimSpace(string(b)); p != "" && wupPid[lk] == p && digits(p) && proc.Alive(int(atoi(p))) {
			return true
		}
	}
	op, ok := watchAlive(lk)
	if ok {
		wupPid[lk] = op
	} else {
		delete(wupPid, lk)
	}
	return ok
}

var wupPid = map[string]string{} // 잠금 폴더 → 확인한 hc-lane watch pid(watchUp)

// coordOK: 이 바퀴 지휘 확인(coordCheck) — e.occ
func (e *ev) coordOK(a string) tri.State {
	if e.occ == nil {
		e.occ = map[string]tri.State{}
	}
	if r, ok := e.occ[lastSeg(a)]; ok {
		return r
	}
	_, _, r := coordCheck(a)
	e.occ[lastSeg(a)] = r
	return r
}

// repList: 저장소 r(빈 값 = 전역)의 대표 후보 차례 — 손잡이 alert_coord@<r 마지막 마디>(없으면 alert_coord)의 차례, 그다음 지휘들을
// 터미널이 먼저 뜬 차례(created_ms, 같으면 주소, 모르면 뒤로). 전역이면 모든 지휘. 저장소면 지금 그 저장소 폴더에 선 지휘(coordNowRepo)가 먼저,
// 그 저장소를 맡는다고 적힌(coordrepo — 레인을 띄운 저장소) 지휘는 그 뒤이되 지금 그 폴더에 선 지휘가 살아 있으면(받을 수 없어도 — 셸만 남음·
// watch 없음) 넣지 않는다(ht-audit-fix-1212 B: 다른 프로젝트로 옮긴 오래된 지휘가 과거 등록과 먼저 뜬 차례로 그 프로젝트 소식을 받았다).
// 받을 수 없음(recvOK 없음)은 빼고 모름은 넣는다
func (e *ev) repList(r string) []string {
	if l, ok := e.reps[r]; ok { // 바퀴마다 저장소 하나에 한 번(지휘마다 hc get — 사건마다 부르면 바퀴가 초 단위가 된다)
		return l
	}
	if e.reps == nil {
		e.reps = map[string][]string{}
	}
	l, h := e.repListNow(r)
	e.reps[r], e.reps[hereKey+r] = l, h
	return l
}

// hereKey: e.reps에서 「저장소 r의 받을 수 없는 지금 폴더 지휘」 칸의 머리(repList가 차례와 함께 채운다 — 저장소 식별자에는 없는 글자)
const hereKey = "\x00here\x00"

// repHere: 저장소 r(빈 값이면 "")의 지금 그 폴더에 선 살아 있는 지휘 가운데 먼저 뜬 것 — 받을 수 없을 때(셸만 남음·watch 없음)만.
// 그 프로젝트 소식은 이 지휘 몫으로 남는다(돌아오면 보내고, 2시간 넘으면 그 지휘 watch의 「못 보낸 소식」 셈 — 다른 지휘에게 새지 않게)
func (e *ev) repHere(r string) string {
	if r == "" {
		return ""
	}
	e.repList(r)
	if h := e.reps[hereKey+r]; len(h) > 0 {
		return h[0]
	}
	return ""
}

func (e *ev) repListNow(r string) (list, here []string) {
	var out []string
	kn := "alert_coord"
	if r != "" {
		kn += "@" + lastSeg(r)
	}
	if v, err := e.knob(kn); err == nil && v != "-" {
		for _, a := range strings.Split(v, ",") {
			if a = strings.TrimSpace(a); a != "" && e.recvOK(a, "") != tri.No && !has(out, lastSeg(a)) {
				out = append(out, lastSeg(a))
			}
		}
	}
	type born struct {
		addr     string
		ms       int64
		cur, rcv bool // 지금 그 저장소 폴더에 섬 · 받을 수 있음(모름 포함)
		tier     int  // 0 지금 그 폴더 · 1 그 저장소에 레인을 띄운 지휘(지금 저장소 밖에 섬) · 3 빼기(다른 저장소·모름)
	}
	var cs []born
	liveCur := false // 지금 그 저장소 폴더에 선 살아 있는 지휘(받을 수 있든 없든)가 있다
	cfs, _ := filepath.Glob(e.ed + "/coord.*")
	for _, cf := range cfs {
		if strings.Contains(strings.TrimPrefix(filepath.Base(cf), "coord."), ".") {
			continue // 쓰는 중인 coord.<주소>.<pid>
		}
		c, ok := readCoord(cf)
		if !ok {
			continue
		}
		cur, tier := false, 0
		if r != "" {
			nr, nk := e.nowRepoOf(c[0])
			rs, known := coordRepos(c[0])
			switch cur = nr == r && nk; {
			case cur:
			case !known || !rs[r]: // 그 저장소에 레인을 띄운 적 없음 — 저장소 밖(홈 등)에 서 있어도 담당이 아니다(사용자 판단 2026-12-12 — 감사 1차 M-1 가 안 함)
				continue
			case !nk || nr != "": // 지금 다른 저장소에 섬, 또는 지금 폴더 판정을 모름(hc get·git 실패) — 보호(감사 1차 L-4, 사용자 판단)
				tier = 3
			default: // 그 저장소에 레인을 띄운 지휘가 지금 저장소 밖에 섬(1883516e 동작 — 저장소 밖에서 레인을 넣는 꼴)
				tier = 1
			}
		}
		rcv := e.recvOK(c[0], "") != tri.No
		if cur {
			_, _, st, shell := coordWho(c[0]) // 바퀴 안에서는 hc get 한 번(getMemo) — recvOK의 지휘 확인과 같은 응답
			if st == tri.No && !shell {
				cur = false // 재사용 주소·끝난 터미널 — 그 지휘가 아니다
			}
		}
		if !rcv && !cur {
			continue
		}
		liveCur = liveCur || cur
		n, ok := e.born[c[0]+tab+c[1]] // 뜬 시각은 같은 pid 동안 그대로 — 바퀴를 넘어 기억(지휘마다 hc get 한 번 덜)
		if !ok {
			n = int64(1 << 62)
			if b, live := liveRun(c[0]); live {
				n, _ = strconv.ParseInt(b, 10, 64)
				if e.born == nil {
					e.born = map[string]int64{}
				}
				e.born[c[0]+tab+c[1]] = n
			}
		}
		cs = append(cs, born{lastSeg(c[0]), n, cur, rcv, tier})
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].tier != cs[j].tier {
			return cs[i].tier < cs[j].tier
		}
		return cs[i].ms < cs[j].ms || cs[i].ms == cs[j].ms && cs[i].addr < cs[j].addr
	})
	for _, c := range cs {
		switch {
		case !c.rcv:
			if c.cur && !has(here, c.addr) {
				here = append(here, c.addr)
			}
		case r != "" && !c.cur && (liveCur || c.tier == 3): // 지금 그 폴더 지휘가 살아 있거나, 자기가 다른 저장소에 서 있거나 모르면 대표가 아니다
		case !has(out, c.addr):
			out = append(out, c.addr)
		}
	}
	return out, here
}

// laneOwner: 11칸이 없는 사건의 주인 — 레인 기록에 그 터미널 주인이 둘 넘게 적혔으면 모름(-), 아니면 owner(레인 기록·hc parent 사슬)
func (e *ev) laneOwner(term string) string {
	if o, ok := e.lown[term]; ok { // 바퀴마다 터미널 하나에 한 번(레인 기록 파일을 사건마다 읽지 않게)
		return o
	}
	if e.lown == nil {
		e.lown = map[string]string{}
	}
	o := e.laneOwnerNow(term)
	e.lown[term] = o
	return o
}

func (e *ev) laneOwnerNow(term string) string {
	own := map[string]bool{}
	for _, r := range e.laneRecs() {
		g := strings.Split(r, tab)
		if g[0] == term && at(g, 2) != "-" && at(g, 2) != "" {
			own[g[2]] = true
		}
	}
	if len(own) > 1 {
		return "-"
	}
	return e.owner(term)
}

// laneRepos: 사건들에서 레인 이름 → 13칸 저장소(둘 이상이면 "" — 모름). 진짜 레인 사건만 — 운영 사건은 이름이 도구 이름(손댈 것은 모두
// hc-fill-advise)이라 한 사건의 저장소를 칸 없는 다른 운영 사건이 물려받아 엉뚱한 대표에게 갔다(ht-age-alert-route 1-다). 운영 사건은 자기 13칸만
func laneRepos(ls []string) map[string]string {
	m := map[string]string{}
	for _, l := range ls {
		x := events.Cols(l)
		ln, r := x.Lane, x.Repo
		if ln == "" || ln == "-" || !repoIDok(r) || x.KindOf() == events.KindOps {
			continue
		}
		if p, ok := m[ln]; ok && p != r {
			r = ""
		}
		m[ln] = r
	}
	return m
}
