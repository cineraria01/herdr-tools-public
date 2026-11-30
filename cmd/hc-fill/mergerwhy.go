package main

// hc-fill merger why [N] (= hc-lane merger --why, 2026-11-30 ht-merger-record-one): 설정 merger 줄마다 그 병합기 기록 한 장을 run 바퀴와
// 같은 길(maReadRec — hc-merger --state, 이 기계면 sh·다른 기계면 hc exec --on)로 읽어 일지 요약 한 줄. 병합기가 어느 기계든 그 기계
// 일지의 그 병합기 줄로 센다 — 옛 --why는 친 기계의 일지를 읽어, 병합기가 다른 기계로 옮긴 뒤 묵은 숫자를 경고 없이 냈다.

import (
	"fmt"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/mergerstate"
)

// mergerClone <프로젝트> <기계> <hc ls --all 목록>: 그 병합기의 클론 — 설정 넷째 칸, 없으면 그 기계 병합기 터미널 폴더(살아 있는 것 먼저,
// 없으면 목록 뒤쪽 — 나중에 띄운 것). 모르면 빈 값
func mergerClone(p, m string, ts []hcjson.Terminal) string {
	for _, l := range confLines {
		if f := fields(l); len(f) >= 4 && f[0] == "merger" && f[1] == p {
			return restAfter(l, 3)
		}
	}
	live, last := "", ""
	for _, t := range ts {
		tm := LOCAL
		if i := strings.IndexByte(t.Address, '/'); i >= 0 {
			tm = t.Address[:i]
		}
		if tm != m || !has(maNames(p), t.Name) || t.CwdText == "" {
			continue
		}
		if t.State == "live" {
			live = t.CwdText
		}
		last = t.CwdText
	}
	if live != "" {
		return live
	}
	return last
}

// whyLine <프로젝트> <기계> <기록 JSON> <못 읽은 까닭> <지금>: 「병합기 <p> <기계>: <요약> · 일지 마지막 줄 <나이> 전」 — 모르면 「모름(…)」
func whyLine(p, m, rec, bad string, now time.Time) (string, bool) {
	head := "병합기 " + p + " " + m + ": "
	if bad != "" {
		return head + bad, false
	}
	r, err := mergerstate.Parse([]byte(rec))
	switch {
	case err != nil:
		return head + "모름(" + err.Error() + ")", false
	case r.Hist == nil:
		return head + "모름(그 기계 hc-merger가 옛 판 — 일지 요약 없음)", false
	case r.Hist.Err != "":
		return head + "모름(" + r.Hist.Err + ")", false
	}
	h := r.Hist
	l := head + h.Why
	if h.Last > 0 {
		l += " · 일지 마지막 줄 " + stDur(now.Unix()-h.Last) + " 전"
	} else {
		l += " · 일지에 이 병합기 줄 없음"
	}
	if h.Old > 0 {
		l += fmt.Sprintf(" · 누구 것인지 모르는 옛 일지 줄 %d개 뺌(후보 커밋 없음·같은 큐·레인 줄 없음)", h.Old)
	}
	return l, true
}

// mergerWhy <N>: 설정 merger 줄마다 한 줄. 줄이 없으면 그 뜻 한 줄. 종료 0 다 읽음 · 1 하나라도 모름
func mergerWhy(n int) int {
	rows := confRows("merger")
	if len(rows) == 0 {
		fmt.Println("병합기 없음 — 설정에 merger 줄이 없다")
		return 0
	}
	var ts []hcjson.Terminal
	tsOK := false
	if raw, rc := (Cmd{Name: "hc", Args: []string{"ls", "--all", "--json"}, Err: errMerge}).Run(); rc == 0 {
		if l, err := hcjson.ParseList([]byte(raw)); err == nil {
			ts, tsOK = l.Terminals, true
		}
	}
	rc := 0
	for _, f := range rows {
		if len(f) < 3 {
			continue
		}
		p, m := f[1], f[2]
		rec, bad := "", ""
		switch clone := mergerClone(p, m, ts); {
		case clone == "" && !tsOK:
			bad = "모름(클론 모름 — 설정 넷째 칸이 없고 hc ls --all을 못 읽음)"
		case clone == "":
			bad = "모름(클론 모름 — 설정 넷째 칸도 그 기계 병합기 터미널도 없음)"
		default: // 기계가 안 닿으면 hc exec 종료 코드로 「모름(… 종료 n)」
			rec, bad = maReadRecN(m, clone, n)
		}
		l, ok := whyLine(p, m, rec, bad, time.Now())
		if !ok {
			rc = 1
		}
		fmt.Println(l)
	}
	return rc
}
