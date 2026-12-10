package main

// 상태 안 잡힘 남김(줄 9칸 「<기계>=<주소>,…」 — 띄운 뒤 hc get status가 안 잡혀 남겨 둔 터미널, launch2.go). 남김이 있는 기계는 그 레인
// 후보에서 빠진다(placeCands). ht-backlog-fill-1203 ③(2026-11-30 09:1x): 남긴 터미널이 사라진 뒤(hc kill → hc rm)에도 남김이 그대로라
// 「상태 안 잡힘 남김 <기계>=<주소>」로 영영 기다렸고, 후보 기계가 하나(--only)면 갈 곳이 없었다 — 이제 대기 줄에서 그 터미널이 없어졌으면
// 거둔다. 「없어짐」은 이번 바퀴 목록(TERMS)으로 정한다: 목록 앞뒤 두 번 연결된 기계(CONN — run.go)와 이 기계만. 연결 안 된 기계의 남김은
// 모름이라 그대로. 그 주소에 그 레인 보고가 있으면(바퀴가 읽은 사건 EV — 늦게 살아나 일을 끝내고 정리돼 닫힌 실행일 수 있다) 거두지 않는다 —
// 거두면 끝난 일을 처음부터 다시 띄운다(감사 atpfq4p 중간 1). 그 기계 사건을 못 읽었으면 모름이라 그대로.
// ht-stuck-adopt(2026-12-11): 대기 줄의 남김이 하나뿐이고 그것이 이 레인의 유일한 hc-lane 실행으로 살아났으면(engine-v2 — 신뢰 창에서
// 60초를 넘겨 남겼다가 곧 일을 시작) 같은 레인이 둘 도는 게 아니다 — 중복 위험으로 대기에 가두면 떠 있는 줄이 영영 「대기」라 자동 감사·병합
// 제출이 안 돈다. 그 하나는 떠 있음으로 채택한다(stuckSole·stuckAdopt). 둘 이상·모름이 섞임·같은 이름 다른 실행은 그대로 중복 위험

import (
	"os"
	"strings"
)

// stuckSweep <대기열 줄>: 남김 가운데 이번 바퀴 목록에 있는 것은 두고(살아났으면 같은 레인이 둘 돈다 — 알림, dup 참), 연결된 기계에서
// 사라진 것은 대기 줄에서 거둔다(줄 9칸을 고친다 — dry-run은 이 바퀴 판정만). 돌려줌: 남은 남김(-는 없음) · 살아남(중복 위험) · 채택할
// 남김 터미널(대기 줄의 유일한 남김이 이 레인의 유일한 실행으로 살아남 — 이때 dup 거짓, 알리지 않음) · 줄을 고쳤거나 고칠 것이 없음(거짓 =
// 줄이 바뀌어 못 고침 — 이 줄은 다음 바퀴에)
func stuckSweep(r Row) (string, bool, *Term, bool) {
	name, state, st := r.F(qName), r.F(qState), r.F(qStuck)
	var keep, gone, live []string
	for _, e := range words(st) {
		if e == "-" {
			continue
		}
		m, sa, _ := strings.Cut(e, "=")
		found := false
		for _, t := range TERMS {
			if t.Addr == sa {
				found = true
			}
		}
		if !found && state == "wait" && (m == LOCAL || connHas(m)) {
			switch {
			case EVBAD || has(evUnk(), m): // 그 기계 사건을 못 읽음 — 보고를 남겼는지 모른다
			case lastev(name, sa, "") != "":
				// 늦게 살아나 일하고(완료·제출·착지) 정리돼 닫힌 실행일 수 있다 — 거두면 끝난 일을 처음부터 다시 띄운다(감사 atpfq4p 중간 1)
				say("남김 그대로 %s %s: 터미널은 사라졌지만 그 주소의 보고(%s)가 있다 — 끝난 실행일 수 있어 다시 띄우지 않음(지휘가 줄을 정리)",
					name, e, evF(lastev(name, sa, ""), evState))
			default: // 보고 없이 사라짐(띄운 채 일 없이 죽음 — hc kill → hc rm)
				gone = append(gone, e)
				continue
			}
		}
		keep = append(keep, e)
		if found && stuckAlive(sa) {
			live = append(live, e)
		}
	}
	var sole *Term
	if state == "wait" && len(keep) == 1 && len(live) == 1 { // 사라진 무보고 남김을 거둔 뒤 남은 것이 살아난 그 하나뿐
		sole = stuckSole(r, live[0])
	}
	dup := false
	for _, e := range live {
		if sole != nil {
			break
		}
		_, sa, _ := strings.Cut(e, "=")
		w := ""
		if state != "wait" {
			w = " 지금 떠 있는 " + r.F(qAddr) + " 와 같은 레인이 둘 돈다."
		}
		stuckDup(name, sa, w)
		dup = true
	}
	left := strings.Join(keep, ",")
	if left == "" {
		left = "-"
	}
	if len(gone) == 0 {
		return left, dup, sole, true
	}
	if !dry && qset(true, r.F(qRID), name, "wait", "-", "-", left, "", "") != 0 {
		say("줄 바뀜 %s: 사라진 남김 %s 을 거두지 못함 — 다음 바퀴에", name, strings.Join(gone, ","))
		return st, dup, nil, false
	}
	say("남김 거둠 %s: %s — 그 터미널이 없어졌다(그 기계를 다시 후보로)", name, strings.Join(gone, ","))
	return left, dup, sole, true
}

// stackLeft <레인>: 줄을 대기에 둔 채 터미널이 남았을 수 있는 시도(상태 안 잡힘 남김·미확정 — place) — 쌓아 띄운 실행이면 쌓음 기록을 남긴다.
// 그 터미널이 살아나 채택되면(stuckAdopt·adopt) 시도 기록의 stacked와 함께 감사 범위(stackRef)·앞 레인 승인 관문(stackHold)이 이 기록을
// 본다(감사 atpub23-a2suo7 중간 1). 쌓지 않은 시도는 옛 기록을 지우지 않는다 — 다른 남김이 쌓아 띄운 실행일 수 있다(떠 있음으로 묶을 때
// stackSave가 정리). 대기 줄의 기록은 떠 있는 stacked 줄만 보는 쪽(stackTick·stackHold·stackRef)에 닿지 않는다
func stackLeft(lane string) {
	if STACK != "" {
		stackSave(lane, RID)
	}
}

// stuckDup <레인> <살아난 남김 주소> <덧붙일 글>: 중복 위험 알림(한 곳의 글)
func stuckDup(name, sa, w string) {
	say("중복 위험 %s %s: 상태가 안 잡혀 남긴 터미널이 살아났다.%s 지휘가 하나를 정리한다", name, sa, w)
}

// stuckSole <대기 줄> <살아난 유일한 남김 「기계=주소」>: 그 터미널이 이 레인의 유일한 hc-lane 실행이면 그 터미널(채택), 아니면 nil(중복 위험).
// 유일함: 그 주소가 이번 바퀴 목록에 같은 이름·같은 기계의 hc-lane 레인(감사 줄이 아니면 그 프로젝트 폴더 — waitRow 채택과 같은 판정)이고,
// 목록의 다른 주소에 같은 이름 hc-lane 레인이 없고, 끊긴 기계에 지난 바퀴 같은 이름 터미널도 없음(끝났는지 모른다)
func stuckSole(r Row, e string) *Term {
	name, prj, aud := r.F(qName), r.F(qProj), strings.HasPrefix(dash(r.F(qAudit)), "audit=")
	m, sa, _ := strings.Cut(e, "=")
	lane := func(t *Term) bool { return has(LANEADDR, t.Addr) && (aud || inproj(prj, t.M, t.Cwd)) }
	var sole *Term
	for i := range TERMS {
		t := &TERMS[i]
		switch {
		case t.Addr == sa:
			if t.Name != name || t.M != m || !lane(t) {
				return nil
			}
			sole = t
		case t.Name == name && t.Addr != "" && lane(t):
			return nil
		}
	}
	for _, s := range SEENOFF {
		if s.F(snName) == name {
			return nil
		}
	}
	if sole != nil {
		if _, _, why := stuckMode(r, sole); why != "" {
			say("남김 그대로 %s %s: %s", name, sa, why)
			return nil
		}
	}
	return sole
}

// stuckMode <대기 줄> <채택할 남김 터미널>: 채택 때 적을 14칸·감사 칸(""은 그대로)과 채택하면 안 되는 까닭. 14칸은 그 기계 시도 기록, 다음
// 기계 시도로 덮였으면 같은 줄의 시도 기록(같은 place가 같은 launchedMode로 적는다), 그것도 정하지 않음(-)이면 그 줄의 쌓음 기록(stack.tsv —
// 남길 때 stackSave)이 있으면 stacked. 그래도 정하지 않음이면 줄 출처대로(반송은 표식을 풀고 주차는 이어 띄움 — launchedMode와 같음).
// 쌓아 띄운 실행인데 그 줄의 쌓음 기록이 없으면 채택하지 않는다 — 감사 범위(stackRef)·앞 레인 승인 관문(stackHold)을 잃고 감사·제출된다
// (감사 atpub23-a2suo7 중간 1). 감사 칸은 그 기계 시도 기록, 덮였으면 띄울 때와 같은 판정(autoAudit)
func stuckMode(r Row, t *Term) (string, string, string) {
	name, rid, em := r.F(qName), r.F(qRID), rowMode(r)
	tg, exact := tryget(name, rid, t.M)
	if !exact {
		tg, _ = tryget(name, rid, "")
	}
	te, tu, _ := strings.Cut(tg, "\t")
	if te == "-" { // 시도 기록의 -는 「그대로 둠」(adopt와 같음)
		te = ""
	}
	if tu == "-" {
		tu = ""
	}
	rec := stackRec(name)
	same := rec != nil && rec.F(skRID) == rid
	if !exact {
		if te == "" && same {
			te = mStacked.val()
		}
		tu = ""
		raw, _ := os.ReadFile(r.F(qBrief)) // 못 읽으면 본문 조건만 빠진다(되돌릴곳·설정 조건은 그대로)
		if autoAudit(r.F(qAudit), r.F(qReply), raw) {
			tu = "auto"
		}
	}
	if te == "" {
		switch em {
		case mBounced:
			te = "-" // 반송 표식을 푼다(다시 띄운 실행 — launchedMode와 같음)
		case mParked:
			te = mResumed.val()
		}
	}
	if (modeOf(te) == mStacked || te == "" && em == mStacked) && !same { // 적을 14칸, 그대로 둠이면 줄의 14칸
		return "", "", "쌓아 띄운 실행인데 이 줄의 쌓음 기록(stack.tsv)이 없다 — 앞 레인 승인 관문 없이 감사·제출될 수 있어 채택하지 않음"
	}
	return te, tu, ""
}

// stuckAdopt <대기 줄> <채택할 남김 터미널>: 유일하게 살아난 남김을 떠 있음으로 — 줄을 up·그 기계·주소·남김 -로(bindRun), 이 줄의 띄우기 거절·
// 연속 실패 기록을 거둔다(알린 거절이면 풀림 한 번). adopt와 달리 옛 보고를 비키지 않는다: 이 줄을 hc-fill이 방금 띄운 실행이라 launch가 이미
// 비켰고, 살아나며 쓴 보고가 있을 수 있다. 14칸·감사 칸은 stuckMode(채택하면 안 되는 남김은 stuckSole이 이미 걸렀다 — 여기서 걸리면 그대로)
func stuckAdopt(r Row, t *Term) {
	name, rid := r.F(qName), r.F(qRID)
	te, tu, why := stuckMode(r, t)
	if why != "" {
		stuckDup(name, t.Addr, " 채택 못 함 — "+why+".")
		return
	}
	say("남김 채택 %s: %s — 상태 안 잡힘 남김 터미널이 살아나 떠 있음으로 표시", name, t.Addr)
	if dry {
		return
	}
	if pget(t.Addr) != pLive {
		PRUN = "-"
	}
	was := stuck
	stuck = "-"
	if bindRun(name, rid, t.M, t.Addr, PRUN, te, tu) != 0 {
		stuck = was
		say("줄 바뀜 %s: 남김 %s 을 떠 있음으로 적지 못함 — 다음 바퀴에", name, t.Addr)
		return
	}
	UPNOW += "," + name
	how := "남긴 터미널이 살아나 떠 있음으로 채택(" + t.Addr + ")"
	if rejDrop(name, how) < 0 {
		say("경고 %s: 띄우기 거절 기록을 거두지 못함", name)
	}
	if lfRow(name, rid) != nil {
		lfDrop(name, how)
	}
}

// stuckLiveNote <대기 줄> <live 조회>: 상태 안 잡힘 남김(qStuck) 가운데 실제로 살아나 status가 잡힌 터미널이 있으면
// 그 주소·상태를 돌려준다(거절 기록보다 앞세워 실제 실행 중·완료 상태를 바로 보이게).
func stuckLiveNote(r Row, live func(a, n string) string) string {
	name, st := r.F(qName), r.F(qStuck)
	if r.F(qState) != "wait" || st == "" || st == "-" {
		return ""
	}
	var got []string
	for _, e := range words(st) {
		if e == "-" {
			continue
		}
		_, sa, ok := strings.Cut(e, "=")
		if !ok || sa == "" {
			continue
		}
		s := live(sa, name)
		if s == "" || s == "-" || strings.HasPrefix(s, "?") {
			continue
		}
		got = append(got, sa+"("+s+")")
	}
	if len(got) == 0 {
		return ""
	}
	return "남김 살아남 " + strings.Join(got, ", ") + " — 지휘가 정리"
}
