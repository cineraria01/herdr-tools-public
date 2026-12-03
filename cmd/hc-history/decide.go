package main

// hc-history defect decide — 사람·지휘가 정한 것을 장부에 적는다(ht-defect-decide, 2026-12-03: 첫 dispatch가 「결정 필요」로 보낸 결함을 지휘가
// 판정했는데 장부에 적을 길이 없어 그 줄이 영영 「결정 필요」로 남았다). 문서 docs/hc-history/defects.md 「사람이 정함」.
// 결정 기록은 나누기 기록 표 defect_acts의 dec:<유닉스 나노초> 줄(kind = 결정, name = 누가, state = 옮긴 상태, note = 까닭)이다 —
// 상태 옮김과 한 묶음(flush)이라 기록 없이 상태만 바뀌는 일이 없다

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/journal"
)

// decideTo: 결정 → 장부 상태. 둠(keep)은 다시 보여도 그대로이고 크게 늘 때만 다시 열린다(reopenNoise — 잡음과 같은 noiseSurge 기준).
// 잡음(noise)은 분류가 가른 잡음과 같은 길(7일 지나 다시 보이거나 크게 늘면 다시 분류 — 기준 때는 결정 때), 닫힘(fixed)은 그 sha로 닫고
// 그 뒤 다시 보이면 장부 scan이 구조 필요로, 열림(reopen)은 다음 dispatch가 다시 나눈다
var decideTo = map[string]string{"keep": "둠", "noise": "잡음", "fixed": "닫힘", "reopen": "열림"}

const decideUsage = "defect decide: <열쇠 앞 8자+> keep|noise|fixed <sha>|reopen --why <까닭>"

func defectDecide(a []string, out, errw io.Writer) int {
	if len(a) < 2 || !defectArgRe.MatchString(a[0]) {
		return argErr(errw, decideUsage)
	}
	key, what, rest := a[0], a[1], a[2:]
	to, ok := decideTo[what]
	if !ok {
		return argErr(errw, decideUsage)
	}
	sha := ""
	if what == "fixed" {
		if len(rest) == 0 || !hexRe.MatchString(strings.ToLower(rest[0])) {
			return argErr(errw, "defect decide fixed: 고친 커밋 sha(16진 7~40자)를 준다")
		}
		sha, rest = strings.ToLower(rest[0]), rest[1:]
	}
	f, err := flags(rest, "why")
	if err != nil {
		return argErr(errw, "defect decide: %v", err)
	}
	why := strings.TrimSpace(f["why"])
	if why == "" {
		return argErr(errw, "defect decide: --why <까닭>을 준다(장부에 남는다)")
	}
	db, err := needDB()
	if err != nil {
		fmt.Fprintf(errw, "%s defect decide: %v\n", me, err)
		return 1
	}
	rows, err := defectRead(db, "SELECT k, status FROM defects WHERE k LIKE '"+key+"%' ORDER BY k;")
	if err != nil && !noDefects(err) {
		fmt.Fprintf(errw, "%s defect decide: %v\n", me, err)
		return 1
	}
	if len(rows) != 1 {
		fmt.Fprintf(errw, "%s defect decide: 열쇠 %s에 맞는 결함 %d개 — 하나여야 한다(defect ls 첫 칸, 더 길게)\n", me, key, len(rows))
		return 1
	}
	k, from := cell0(rows[0], "k"), cell0(rows[0], "status")
	now := time.Now()
	s := &stage{}
	s.act(k, "dec:"+strconv.FormatInt(now.UnixNano(), 10), journal.Who(), to, what, why, now.Unix())
	if sha != "" {
		s.moveSha(k, from, to, sha, now.Unix())
	} else {
		s.move(k, from, to, "", "")
	}
	if err := (&disp{db: db, now: now}).flush(s); err != nil {
		fmt.Fprintf(errw, "%s defect decide: %v\n", me, err)
		return 1
	}
	if st, err := defectRead(db, "SELECT status FROM defects WHERE k = '"+k+"';"); err != nil || len(st) != 1 || cell0(st[0], "status") != to {
		fmt.Fprintf(errw, "%s defect decide: 그사이 상태가 바뀌어 옮기지 못함(결정 기록은 남음) — defect show %s로 보고 다시\n", me, k[:12])
		return 1
	}
	fmt.Fprintf(out, "결정 %s %s: %s → %s — %s\n", k[:12], what, from, to, why)
	return 0
}

// showDecisions: show 아래 결정 기록 줄(때·결정 → 상태·누가·까닭). 나누기 기록 표가 아직 없으면 없음
func showDecisions(db, k string, out io.Writer) error {
	rs, err := defectRead(db, "SELECT at, name, state, kind, note FROM defect_acts WHERE k = '"+k+"' AND act LIKE 'dec:%' ORDER BY at, act;")
	if err != nil && !noDefects(err) {
		return err
	}
	for _, r := range rs {
		fmt.Fprintf(out, "  결정        %s  %s → %s · %s · %s\n", when(r, "at"), cell0(r, "kind"), cell0(r, "state"), cell0(r, "name"), cell0(r, "note"))
	}
	return nil
}

// baseAct: 잡음·둠을 다시 열지 볼 기준 — 그 열쇠의 가장 늦은 분류(tri:) 또는 사람 결정(dec:) 기록
func (d *disp) baseAct(k string) (act, bool) {
	var last act
	ok := false
	for _, a := range d.acts {
		if a.k == k && (strings.HasPrefix(a.act, "tri:") || strings.HasPrefix(a.act, "dec:")) && (!ok || a.at >= last.at) {
			last, ok = a, true
		}
	}
	return last, ok
}
