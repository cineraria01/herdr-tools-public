// gateheld.go: 한 문(gate.go)의 「그 프로젝트 지휘 몫으로 남김」 길(ht-audit-fix-1212) — 사건의 저장소 찾기(repoOf), 남긴 지휘의 watch 띄우기
// (heldWake), 받는 쪽이 비거나 남긴 판단 필요를 처음 보는 바퀴에 전역 대표 차례의 한 watch가 운영 기록에만 적기(heldNotes·heldLog — 다른 프로젝트
// 지휘 세션에는 아무것도 안 보냄, ht-isolate-1213)
package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/tri"
)

// repoOf: 판정에 쓸 사건의 저장소 — 13칸(물려받은 것 포함), 없으면 창에서 같은 레인 이름 사건의 13칸(laneRepos — 둘 이상이면 모름 그대로),
// 같은 이름 사건이 아예 없으면 감사 레인(audit-<레인>)은 원 레인의 것, 그래도 없으면 그 사건 터미널이 선 폴더의 저장소(이 기계 터미널만).
// 운영 사건은 이름이 도구 이름이라 자기 13칸만(ht-age-alert-route). 감사 1차 현장 사례: 감사 레인의 지어낸 멈춤·병합기 착지처럼 저장소 칸이
// 빈 사건이 「저장소 모름」으로 전역 대표(다른 프로젝트 지휘)에게 갔다
func (w *gworld) repoOf(x events.Event) string {
	if repoIDok(x.Repo) {
		return x.Repo
	}
	if x.KindOf() == events.KindOps {
		return ""
	}
	if r, seen := w.repo[x.Lane]; seen {
		return r
	}
	if b, ok := strings.CutPrefix(x.Lane, "audit-"); ok {
		if r, seen := w.repo[b]; seen {
			return r
		}
	}
	if w.term != nil && x.Term != "" && x.Term != "-" {
		return w.term(x)
	}
	return ""
}

// termRepo: 사건 터미널이 선 폴더의 저장소(hc get — 바퀴 안에서는 한 번, 끝난 터미널도 칸이 있으면). 모름은 "" —
// 다른 기계 터미널(<기계>/tN)은 hc get도 부르지 않는다(감사 2차 B2 — 결과를 늘 버리는 원격 호출이었다). 같은 주소를 지금 다른 실행이 쓰면 그 실행의
// 폴더가 아니다(감사 2차 B1): 사건 10칸 실행(<터미널>@<created_ms>)이 지금 터미널의 created_ms와 다르거나, 실행 칸이 없는데 사건 시각이 지금
// 터미널이 뜬 때보다 앞서면 정하지 않는다
func (e *ev) termRepo(x events.Event) string {
	if strings.Contains(x.Term, "/") {
		return ""
	}
	t, found, err := hcGet(10, x.Term)
	if err != nil || !found || t.Created <= 0 {
		return ""
	}
	if _, run, ok := strings.Cut(x.Run, "@"); ok && run != "" {
		if run != strconv.FormatInt(t.Created, 10) {
			return ""
		}
	} else if at := evTime(x); at.IsZero() || at.UnixMilli() < t.Created {
		return ""
	}
	r, _ := coordNowRepo(x.Term, t) // 모름은 ""(저장소 모름 — 사건 쪽은 모름 계약 그대로)
	return r
}

// nowRepoOf: 지휘 a의 터미널이 지금 선 폴더의 저장소(coordNowRepo — 바퀴 안에서는 hc get·git이 한 번). 둘째 값 거짓 = 모름(hc get 실패·없음·끝남,
// git 판정 실패) — 「저장소 밖」이 아니다
func (e *ev) nowRepoOf(a string) (string, bool) {
	t, found, err := hcGet(10, a)
	if err != nil || !found || t.State != "live" {
		return "", false
	}
	return coordNowRepo(a, t)
}

// heldWake: 소식을 남겨 둔 그 프로젝트 폴더 지휘(a)의 watch가 없고 지휘 확인을 지나면(에이전트가 돌아옴) 이 기계에 그 지휘의 watch를 띄운다 —
// 레인 띄우기·hc-fill 열린 줄과 같은 길(watchForP — parent는 그 지휘). 그 지휘가 주인인 열린 레인이 없으면 다시 띄울 곳이 없어, 남겨 둔 소식이 그
// 지휘에게 닿지 않고 묵었다(ht-audit-fix-1212 리드 보완 2). 지휘마다 5분에 한 번(띄우기 실패가 바퀴마다 되풀이되지 않게)
func (e *ev) heldWake(a string) {
	if watchUp(e.ed, a) || e.coordOK(a) != tri.Yes {
		return
	}
	n := time.Now()
	if t, ok := heldWoke[a]; ok && n.Sub(t) < 5*time.Minute {
		return
	}
	heldWoke[a] = n
	rc := heldWatch(a)
	w := "띄움"
	if rc != 0 {
		w = "못 띄움"
	}
	e.wlog(fmt.Sprintf("그 프로젝트 소식을 남겨 둔 지휘 %s 의 watch가 없어 %s(종료 %d — 0 돈다·띄움, 1 지휘 없음, 2 모름, 3 띄우기 실패)", a, w, rc))
}

// heldWoke: 지휘 → heldWake가 마지막으로 띄워 본 때(watch 프로세스 동안) · heldWatch: 그 지휘의 watch 띄우기(시험이 바꿔 끼운다)
var (
	heldWoke  = map[string]time.Time{}
	heldWatch = func(a string) int { return watchForP(a, a) } // parent = 그 지휘(부른 쪽 watch 터미널에 묶이지 않게 — 감사 1차 H-1)
)

// heldNoteMark: 공용 보냄 기록의 「#heldnote<탭><사건 열쇠 해시>」 — 받는 쪽이 비거나 남긴 판단 필요를 운영 기록에 이미 적었다(사건 자체는
// 「보냄」이 아니라 그 프로젝트 지휘가 돌아오면 원문을 받는다)
const heldNoteMark = "#heldnote"

// addUniq: 빈 값·이미 있는 값은 빼고 덧붙인다
func addUniq(l []string, s string) []string {
	if s == "" || has(l, s) {
		return l
	}
	return append(l, s)
}

// gateNote: 기록 몫(이 watch)이 운영 기록에 적을 판단 필요 하나(to는 남긴 지휘, 받는 쪽이 비면 "") · heldNotes: 이 바퀴의 것
type gateNote struct {
	id, to, repo, lane string
	at                 time.Time
}

type heldNotes []gateNote

// add: 이 watch가 그 판정의 기록 몫(v.note)이고 때(noteAt — 사건 시각·보류 끝)가 왔으면 모은다
func (h *heldNotes) add(v gverdict, me, k, lane string, now time.Time) {
	if v.note != me || v.br != brNow || v.noteAt.IsZero() || now.Before(v.noteAt) {
		return
	}
	*h = append(*h, gateNote{lostID(k), v.to, lastSeg(v.repo), lane, v.at})
}

// noteLog: 받는 쪽이 비거나 남긴 프로젝트 사건의 운영 기록 몫(v.note — 전역 대표 차례의 한 watch)과 판단 필요의 기록 때(noteAt — 사건 시각·
// 보류 끝). 그 watch의 지휘(다른 프로젝트)에게는 보내지 않는다(heldLog·gatesend.go gate — ht-isolate-1213)
func (w *gworld) noteLog(v *gverdict) {
	g := w.reps("")
	if len(g) == 0 {
		return
	}
	v.note = w.noteRep(g)
	if v.br == brNow {
		v.noteAt = v.at
		if !v.until.IsZero() {
			v.noteAt = v.until
		}
	}
}

// heldLog: 받는 쪽이 비거나 남긴 판단 필요를 운영 기록(watch.log)에만 한 줄로 — 수·프로젝트·레인 이름·받을 지휘, 원문 없음. 어느 지휘 세션에도
// 보내지 않는다(ht-isolate-1213 사용자 확정: 다른 프로젝트 지휘에게는 판단 필요 즉시 알림도 금지 — 옛 noteSend는 전역 대표 세션에 보냈다).
// 원문은 그 프로젝트 지휘가 돌아오면(안 풀리고 하루 안) 받는다. 사건 열쇠마다 한 번(#heldnote)
func (e *ev) heldLog(h heldNotes) {
	if len(h) == 0 || e.wsf == "" {
		return
	}
	done := map[string]bool{}
	ls, _ := readLines(e.wsf)
	for _, l := range ls {
		if m, id, ok := strings.Cut(l, tab); ok && m == heldNoteMark {
			done[id] = true
		}
	}
	var ids, to, repos, lanes []string
	var since time.Time
	for _, n := range h {
		if done[n.id] || has(ids, n.id) {
			continue
		}
		ids = append(ids, n.id)
		to, repos, lanes = addUniq(to, n.to), addUniq(repos, n.repo), addUniq(lanes, n.lane)
		if since.IsZero() || n.at.Before(since) {
			since = n.at
		}
	}
	if len(ids) == 0 {
		return
	}
	who := "없음"
	if len(to) > 0 {
		who = strings.Join(to, "·") + "(지금 받을 수 없음 — watch 없음·셸만 남음)"
	}
	e.wlog(fmt.Sprintf("기록만(다른 프로젝트 지휘에게 안 보냄): 판단 필요 %d건 — 프로젝트 %s 받을 지휘 %s, 원문은 그 프로젝트 지휘가 돌아오면 받음. 레인 %s · 사건 %s부터",
		len(ids), strings.Join(repos, "·"), who, strings.Join(lanes, "·"), events.UTC(since)))
	var mk []string
	for _, id := range ids {
		mk = append(mk, heldNoteMark+tab+id)
	}
	if appendLines(e.wsf, mk...) != nil {
		e.wlog("보냄 표시(#heldnote)를 쓰지 못했다: " + e.wsf)
	}
}
