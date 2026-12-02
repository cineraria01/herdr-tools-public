package main

// 기계 한 장을 보이는 곳(2026-12-03 ht-busy-sheet-users — 조사 S-4·J-9): 상태 한 장 machines[].sheet와 status 기계 줄 끝이 같은 함수(stateSheet)·
// 같은 글(opsstate.SheetNote)이다. 상황판(web/index.html)은 그 json 칸을 그린다. 판정은 배치와 같은 한 장(sheetOf)·같은 바쁨 판정(busyLv)

import (
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/opsstate"
)

// stateTick: 재료 tick — 바퀴 기록의 나이(tick.tsv 마지막 줄의 끝 초)와 한도(바퀴 간격의 몇 배 — 넘게 묵으면 「판정 못 함」, opsstate.TickStaleWhat
// 한 곳). 상태 한 장과 status가 이 하나를 쓴다. end = 마지막 바퀴 끝(없으면 0)
func stateTick(now time.Time) (opsstate.Source, int64) {
	tick := opsstate.Source{Name: "tick"}
	ends := stateTickEnds()
	if len(ends) == 0 {
		tick.Why = "바퀴 기록 없음(tick.tsv) — run이 아직 안 돌았거나 다른 기계"
		return tick, 0
	}
	end := ends[len(ends)-1]
	tick.AgeS = ptrI(int(now.Unix() - end))
	if l := opsstate.TickLimit(ends); l > 0 {
		tick.LimitS = ptrI(l)
	}
	return tick, end
}

// stateTickEnds: tick.tsv 바퀴 끝 초들(오래된 것 먼저)
func stateTickEnds() []int64 {
	var o []int64
	for _, l := range readLines(DATA + "/tick.tsv") {
		if _, _, _, _, ok := tickParse(l); ok {
			if e, err := strconv.ParseInt(strings.SplitN(l, "\t", 2)[0], 10, 64); err == nil {
				o = append(o, e)
			}
		}
	}
	return o
}

// stateSheet: 그 기계의 한 장과 바쁨 판정 — 배치가 보는 것과 같은 한 장(sheetOf — 바퀴 기록 load.tsv·host.tsv)과 같은 판정(busyLv, 모두 바쁨 관문
// load_busy — 빈 자리 글 roomShown과 같은 문턱). 상황판·status·advise 치우침이 이 칸만 읽는다
func stateSheet(m string, now int64) *opsstate.Sheet {
	s := sheetOf(m, mLoad{}, loadRecs(), hostRecs(), now)
	lv, why := busyLv(m, mLoad{}, float64(knobInt("load_busy"))/100)
	o := &opsstate.Sheet{Level: lv.String(), Why: why}
	if s.VerOK {
		o.VerLane, o.VerMerge = ptrI(s.VerLane), ptrI(s.VerMerge)
	}
	if s.LoadOK && s.LoadAt > 0 {
		t := time.Unix(s.LoadAt, 0)
		o.LoadAt = &t
	}
	if s.Host && s.HostCPU >= 0 {
		o.HostCPU = ptrF(s.HostCPU)
	}
	return o
}

// statusSheet <기계 줄> <바퀴 기록> <지금>: status 기계 줄 끝 「 · 판정 …(까닭) · CPU n% <나이> 전」 — 상태 한 장과 같은 칸(stateSheet)·같은 글
// (opsstate.SheetNote). 부하·검증 수는 줄 앞쪽(loadLine)이 그 잰 때 나이와 함께 이미 적어 여기서는 빼고, CPU는 수치를 잰 때의 나이로 따로 붙인다
// (한 줄에 다른 때 값을 한 나이로 섞지 않는다). 줄의 기계 이름은 맨 앞 낱말
func statusSheet(line string, recs map[string]loadRec, now time.Time) string {
	name, _, _ := strings.Cut(line, " ")
	if name == "" {
		return ""
	}
	m := opsstate.Machine{Name: name, Sheet: stateSheet(name, now.Unix())}
	if r, ok := recs[name]; ok && r.l.Sys.Got && r.l.Sys.CPU >= 0 && r.l.Sys.At > 0 {
		at := time.Unix(r.l.Sys.At, 0)
		m.CPUPct, m.MeasuredAt = ptrF(r.l.Sys.CPU), &at
	}
	if t := opsstate.SheetNote(m, now); t != "" {
		return " · " + t
	}
	return ""
}
