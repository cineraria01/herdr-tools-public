package main

// 쉼 한 문(ht-rest-one-door, docs/hc-sweep/busy-idle.md 「턴 끝과 쉼」): hc 상태 done·idle은 「턴 끝」일 뿐이다 — 「쉼」은 그 기계의 쉼 판정
// (internal/rest — 세션·하위 에이전트·배경 작업·열린 파일)이 「안에서 도는 일 없음」이라 답했을 때만이다. 대기열이 턴 끝 터미널을 두고
// 하는 판정(자리 셈·감사 「판정 없음」·끝났는데 보고 없음·반송 주인 손 놓음·판정 미수거·완료 뒤 멈춤)은 모두 이 파일의 값만 읽는다:
// 활동이면 일함(그 판정을 하지 않음), 곧 풀리는 모름이면 미룸, 쉼이면 지금 동작 그대로. 안 풀리는 모름(옛 판·점검에서 틀린 판 등)과
// restUnknownMax 넘게 이어진 모름은 판정에서 옛 동작(턴 끝 = 쉼)으로 친다(restSettle — 감사 atpg0ux 중간 1: 기한 없는 미룸이 자리를 영구히
// 쥐고 멈춤 알림을 껐다). 바퀴마다 기계당 hc exec 한 번(restTick — rest.AskMany), 같은 바퀴에 같은 터미널은 한 번만 묻는다.
// 닫기·제출 직전의 묻기(rest.Ask — gate_test)는 그 자리에서 따로 한다(조치 직전의 새 값)

import (
	"os"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/rest"
)

// restV: 쉼 판정 한 개(rest.Verdict — 상태 줄 재료 stIn.Rest)
type restV = rest.Verdict

// RESTSEEN: 이번 실행에 물은 쉼 판정(주소 → 그 기계가 답한 그대로). nil = 아직 안 물음. RESTSINCE: 모름이 이어진 첫 때(주소 → 유닉스 초,
// 지난 바퀴 rest.tsv에서 이음). RESTROUND: run 바퀴 안(restTick이 돎) — 끊긴 기계의 터미널은 묻지 않는다
var (
	RESTSEEN  map[string]rest.Verdict
	RESTSINCE map[string]int64
	RESTROUND bool
)

// restUnknownMax: 곧 풀리는 모름도 이보다 오래 이어지면 판정은 옛 동작(턴 끝 = 쉼)으로 — 끝없이 미루지 않게(hc-sweep R3 상한과 같은 뜻)
const restUnknownMax = 60 * time.Minute

// restPassing <판정>: 곧 풀리는 모름인가 — 쉼 판정이 정한 갈래(rest.Verdict.Passing — 판 실물 점검 전·묻기·hc get·ps·읽기 실패, 까닭 글은
// 그 꾸러미 한 곳, 감사 atpg2s5 낮음 2), 그리고 이 파일이 지은 모름(바퀴 확인 전·연결 안 됨·쉼 판정 기록 묵음 — 다음 바퀴에 풀림)
func restPassing(v restV) bool {
	return v.Passing() || v.State == rest.Unknown && (v.Sig == restWhyPending || strings.HasPrefix(v.Sig, restWhyConn) || v.Sig == restWhyStale)
}

// 이 파일이 짓는 모름의 까닭(restPassing이 같은 값으로 가른다)
const (
	restWhyConn  = "연결 안 됨"                              // 바퀴 안에서 끊긴 기계의 터미널은 묻지 않음(restOffline)
	restWhyStale = "쉼 판정 기록이 없거나 묵음(rest.tsv — 바퀴가 안 돎)" // 바퀴 밖 읽기(restLast)
)

// restSettle <판정> <모름이 시작된 때(초, 0 = 모름)> <지금(초)>: 판정이 쓰는 값 — 안 풀리는 모름, 또는 restUnknownMax 넘게 이어진 모름은
// 쉼(Sig 「쉼 모름(<까닭>) — 턴 끝을 쉼으로 침」 — 화면에는 모름을 그대로 보인다). 활동·쉼·곧 풀리는 모름은 그대로
func restSettle(v restV, since, now int64) restV {
	if v.State != rest.Unknown || restPassing(v) && (since <= 0 || now-since < int64(restUnknownMax/time.Second)) {
		return v
	}
	return restV{State: rest.Quiet, Sid: v.Sid, Sig: "쉼 모름(" + v.Sig + ") — 턴 끝을 쉼으로 침"}
}

// turnEnd <hc 상태>: 턴 끝(done·idle) — 쉼이 아니다(쉼인지는 restOf)
func turnEnd(st string) bool { return st == "done" || st == "idle" }

// restFresh: rest.tsv가 이보다 오래면(바퀴가 안 돎) 바퀴 밖 읽기는 모름
const restFresh = 10 * time.Minute

// restWhyPending: 지난 바퀴가 그 턴 끝을 아직 묻지 않음(턴이 바퀴 뒤에 끝남 — 조사 S-1: 완료를 보고하고 턴을 끝낸 직후 한 바퀴의 거짓
// 「끝났는데 보고 없음」)
const restWhyPending = "바퀴 확인 전"

// restTick: 바퀴 앞(사건 뒤·감사 앞)에 한 번 — 대기열 줄의 주소 가운데 지금 턴 끝인 터미널을 연결된 기계는 기계마다 hc exec 한 번에 묻고,
// 끊긴 기계는 묻지 않고 「연결 안 됨」 모름(restOffline)으로 — 둘 다 rest.tsv에 적는다(모름 시작이 끊긴 바퀴에도 이어짐, dry-run은 묻기만).
// 같은 바퀴의 판정은 restOf로, 바퀴 밖(상태 한 장·status)은 restLast로 이 값을 읽는다
func restTick() {
	RESTSEEN, RESTSINCE, RESTROUND = map[string]rest.Verdict{}, map[string]int64{}, true
	nowS := time.Now().Unix()
	prev := map[string]int64{} // 지난 바퀴에 모름이던 주소·이름 → 모름이 시작된 때
	for _, r := range readRows(DATA + "/rest.tsv") {
		if r.F(rsSt) == "unknown" && isDigits(r.F(rsSince)) {
			prev[r.F(rsAddr)+"\t"+r.F(rsName)] = int64(atoi10(r.F(rsSince)))
		}
	}
	want := map[string]bool{}
	for _, r := range qRows() {
		if a := r.F(qAddr); dash(a) != "-" {
			want[a] = true
		}
	}
	var ask []string
	var turn []Term // 판정을 정한 턴 끝 모두(물은 것 + 끊겨 묻지 않은 것) — 모름 시작(60분 상한의 시계)을 이 모두에 잇는다(감사 atpg2s5 낮음 3)
	for _, t := range TERMS {
		if !want[t.Addr] || !turnEnd(t.Status) {
			continue
		}
		turn = append(turn, t)
		if v, off := restOffline(t.Addr); off {
			RESTSEEN[t.Addr] = v
		} else {
			ask = append(ask, t.Addr)
		}
	}
	if len(ask) > 0 {
		for a, v := range rest.AskMany(restRun, ask, LOCAL) {
			RESTSEEN[a] = v
		}
	}
	for _, t := range turn {
		if RESTSEEN[t.Addr].State == rest.Unknown {
			s, ok := prev[t.Addr+"\t"+dash(t.Name)]
			if !ok {
				s = nowS
			}
			RESTSINCE[t.Addr] = s
		}
	}
	if dry {
		return
	}
	now := strconv.FormatInt(nowS, 10)
	var b strings.Builder
	for _, t := range turn {
		v, since := RESTSEEN[t.Addr], "-"
		if s, ok := RESTSINCE[t.Addr]; ok {
			since = strconv.FormatInt(s, 10)
		}
		b.WriteString(Row{t.Addr, dash(t.Name), t.Status, v.State.String(), dash(flat1(v.Sig)), now, since}.Line() + "\n")
	}
	if err := writeAtomic(DATA+"/rest.tsv", b.String()); err != nil {
		say("알림: 쉼 판정 기록을 못 썼다(%v) — 상태 한 장은 턴 끝을 「쉼 모름」으로 본다", err)
	}
}

// restOf <주소>: 이번 실행의 쉼 판정(판정이 쓰는 값 — restSettle) — 바퀴가 물은 값, 없으면 그 터미널 하나만 묻고 담는다(한 실행에 한 터미널
// 한 번). 바퀴 안에서 연결 안 된 기계의 터미널은 묻지 않고 모름(감사 atpg0ux 낮음 2 — 판정마다 hc exec를 하나씩 기다렸다)
func restOf(addr string) rest.Verdict {
	v, ok := RESTSEEN[addr]
	if !ok {
		if RESTSEEN == nil {
			RESTSEEN = map[string]rest.Verdict{}
		}
		if v, ok = restOffline(addr); !ok || !RESTROUND {
			v = rest.Ask(restRun, addr, LOCAL)
		}
		RESTSEEN[addr] = v
	}
	return restSettle(v, RESTSINCE[addr], time.Now().Unix())
}

// restOffline <주소>: 그 터미널의 기계가 이 바퀴에 연결 밖이면 묻지 않고 곧 풀리는 모름(「연결 안 됨」) — 바퀴(restTick)와 판정(restOf)이 같은
// 값을 쓴다. 이 기계·기계 없는 주소는 아니다(기계는 주소 첫 「/」 앞 — parseTerms의 Term.M과 같은 자름)
func restOffline(addr string) (rest.Verdict, bool) {
	m := ""
	if i := strings.IndexByte(addr, '/'); i >= 0 {
		m = addr[:i]
	}
	if m == "" || m == LOCAL || connHas(m) {
		return rest.Verdict{}, false
	}
	return rest.Verdict{Sig: restWhyConn + "(" + m + ") — 묻지 않음"}, true
}

// restLast <주소> <이름>: 바퀴 밖(상태 한 장·status)의 쉼 판정 — 이 실행이 물은 값(바퀴 안의 손댈 것), 없으면 지난 바퀴의 rest.tsv 줄.
// 그 주소·이름 줄이 없으면 「바퀴 확인 전」, 기록이 묵었거나 없으면 모름. 묻지 않는다(바퀴 밖은 hc exec 없이)
func restLast(addr, name string) rest.Verdict {
	now := time.Now().Unix()
	if v, ok := RESTSEEN[addr]; ok {
		return restSettle(v, RESTSINCE[addr], now)
	}
	if RESTSEEN != nil { // 이 바퀴가 묻지 않은 턴 끝 — 바퀴의 목록 뒤에 턴이 끝남
		return rest.Verdict{Sig: restWhyPending}
	}
	p := DATA + "/rest.tsv"
	if fi, err := os.Stat(p); err != nil || time.Since(fi.ModTime()) > restFresh {
		return rest.Verdict{Sig: restWhyStale}
	}
	for _, r := range readRows(p) {
		if r.F(rsAddr) != addr || r.F(rsName) != dash(name) {
			continue
		}
		v := rest.Verdict{Sig: undash(r.F(rsSig))}
		switch r.F(rsSt) {
		case "quiet":
			v.State = rest.Quiet
		case "busy":
			v.State = rest.Busy
		}
		var since int64
		if isDigits(r.F(rsSince)) {
			since = int64(atoi10(r.F(rsSince)))
		}
		return restSettle(v, since, now)
	}
	return rest.Verdict{Sig: restWhyPending}
}

// restLive <주소> <이름> <hc 상태>: 상태 한 장·status 줄의 쉼 재료 — 턴 끝이면 restLast와 활동의 까닭(아니면 빈 값), 턴 중이면 0값
func restLive(addr, name, live string) (restV, string) {
	if !turnEnd(live) {
		return restV{}, ""
	}
	v := restLast(addr, name)
	if v.State == rest.Busy {
		return v, v.Sig
	}
	return v, ""
}

func undash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

// moving <주소>: 레인이 움직이는 중인가(「멈춤」 판정의 한 곳 — 완료 뒤 멈춤·판정 미수거, 조사 J-8) — working, 또는 턴 끝인데 안에서 일이 돎.
// 턴 끝인데 쉼 모름이면 unk(그 판정을 미룸). blocked·error·터미널 없음은 움직임이 아니다(답·손을 기다림)
func moving(addr string) (mv, unk bool, v rest.Verdict) {
	st := alive(addr)
	switch {
	case st == "working":
		return true, false, rest.Verdict{State: rest.Busy, Sig: st}
	case !turnEnd(st):
		return false, false, rest.Verdict{}
	}
	v = restOf(addr)
	return v.State == rest.Busy, v.State == rest.Unknown, v
}

// lull <주소>: 그 터미널이 이 바퀴 판정에서 어떤가 — 「일함」(working·blocked 등 턴 중, 또는 턴 끝인데 활동), 「쉼」(턴 끝이고 쉼 판정이 쉼),
// 「모름」(턴 끝인데 쉼 모름), 「없음」(터미널 없음). 판정마다 hc 상태를 따로 읽지 않고 이것 하나로 가른다. v는 턴 끝일 때의 쉼 판정
func lull(addr string) (string, rest.Verdict) {
	st := alive(addr)
	switch {
	case st == "gone":
		return "없음", rest.Verdict{}
	case !turnEnd(st):
		return "일함", rest.Verdict{State: rest.Busy, Sig: st}
	}
	v := restOf(addr)
	switch v.State {
	case rest.Quiet:
		return "쉼", v
	case rest.Busy:
		return "일함", v
	}
	return "모름", v
}
