package main

// 상태 안 잡힘 남김(줄 9칸 「<기계>=<주소>,…」 — 띄운 뒤 hc get status가 안 잡혀 남겨 둔 터미널, launch2.go). 남김이 있는 기계는 그 레인
// 후보에서 빠진다(placeCands). ht-backlog-fill-1203 ③(2026-11-30 09:1x): 남긴 터미널이 사라진 뒤(hc kill → hc rm)에도 남김이 그대로라
// 「상태 안 잡힘 남김 <기계>=<주소>」로 영영 기다렸고, 후보 기계가 하나(--only)면 갈 곳이 없었다 — 이제 대기 줄에서 그 터미널이 없어졌으면
// 거둔다. 「없어짐」은 이번 바퀴 목록(TERMS)으로 정한다: 목록 앞뒤 두 번 연결된 기계(CONN — run.go)와 이 기계만. 연결 안 된 기계의 남김은
// 모름이라 그대로. 그 주소에 그 레인 보고가 있으면(바퀴가 읽은 사건 EV — 늦게 살아나 일을 끝내고 정리돼 닫힌 실행일 수 있다) 거두지 않는다 —
// 거두면 끝난 일을 처음부터 다시 띄운다(감사 atpfq4p 중간 1). 그 기계 사건을 못 읽었으면 모름이라 그대로

import "strings"

// stuckSweep <대기열 줄>: 남김 가운데 이번 바퀴 목록에 있는 것은 두고(살아났으면 같은 레인이 둘 돈다 — 알림, dup 참), 연결된 기계에서
// 사라진 것은 대기 줄에서 거둔다(줄 9칸을 고친다 — dry-run은 이 바퀴 판정만). 돌려줌: 남은 남김(-는 없음) · 살아남 · 줄을 고쳤거나 고칠
// 것이 없음(거짓 = 줄이 바뀌어 못 고침 — 이 줄은 다음 바퀴에)
func stuckSweep(r Row) (string, bool, bool) {
	name, state, st := r.F(qName), r.F(qState), r.F(qStuck)
	var keep, gone []string
	dup := false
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
		if !found || !stuckAlive(sa) {
			continue
		}
		w := ""
		if state != "wait" {
			w = " 지금 떠 있는 " + r.F(qAddr) + " 와 같은 레인이 둘 돈다."
		}
		say("중복 위험 %s %s: 상태가 안 잡혀 남긴 터미널이 살아났다.%s 지휘가 하나를 정리한다", name, sa, w)
		dup = true
	}
	left := strings.Join(keep, ",")
	if left == "" {
		left = "-"
	}
	if len(gone) == 0 {
		return left, dup, true
	}
	if !dry && qset(true, r.F(qRID), name, "wait", "-", "-", left, "", "") != 0 {
		say("줄 바뀜 %s: 사라진 남김 %s 을 거두지 못함 — 다음 바퀴에", name, strings.Join(gone, ","))
		return st, dup, false
	}
	say("남김 거둠 %s: %s — 그 터미널이 없어졌다(그 기계를 다시 후보로)", name, strings.Join(gone, ","))
	return left, dup, true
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
