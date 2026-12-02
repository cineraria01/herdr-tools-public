package main

import (
	"fmt"
	"strconv"
	"strings"

	"herdr-tools/internal/busy"
)

// ---- 상태 파일 <DATA>/load.tsv: 기계 · 1분 부하 · 코어 · 읽은 때 · 쓴 자리 · 상한 · 안 띄운 까닭 · 바쁨 시작 · 치우침 보낸 때 · 도는 검증 수 ·
// 빈 자리(machRoom) · 그 가운데 병합기 검증 수 · 쉬는 대기열 터미널 수 · 대기열 밖 에이전트 수(옛 판은 끝 칸들 없음 — 모름). 쓰기는 loadEnd ----

type loadRec struct {
	m              string
	l              mLoad
	used, cp       int
	why            string
	hotSince, sent int64
	free           int  // 그 바퀴 띄우기가 판정한 보통 레인 빈 자리(machRoom)
	freeOK         bool // 거짓 = 칸 없음(옛 판) — 모름
	rest, out      int  // 자리에 안 드는 쉬는 대기열 터미널·대기열 밖 에이전트 수(countSeats) — 칸 없음(옛 판)이면 -1
}

// ptrN: 0 이상이면 그 값, 음수(모름)면 nil — JSON null
func ptrN(v int) *int {
	if v < 0 {
		return nil
	}
	return &v
}

// whoNote: 기계 줄에 붙이는 자리 밖 수 「 · 쉼 n · 대기열 밖 m」(0·모름은 안 적음) — 자리에는 안 들지만 그 기계에 떠 있는 것
func (x loadRec) whoNote() string {
	s := ""
	if x.rest > 0 {
		s += fmt.Sprintf(" · 쉼 %d", x.rest)
	}
	if x.out > 0 {
		s += fmt.Sprintf(" · 대기열 밖 %d", x.out)
	}
	return s
}

// freeN: 빈 자리, 모르면 -1
func (x loadRec) freeN() int {
	if !x.freeOK {
		return -1
	}
	return x.free
}

// sheetOf: 그 기계의 「지금 하는 일 한 장」(busy.Sheet — ht-busy-one-sheet). 재료는 이번 바퀴에 잰 것(부하 조각 l, sysTick 수치·바탕 PC),
// 없으면 마지막 기록(load.tsv·host.tsv — 잰 때와 함께, 묵음은 busy.Busy가 모름으로). 자리 셈(레인·대기열 밖)은 이번 바퀴 것
func sheetOf(m string, l mLoad, recs map[string]loadRec, hosts map[string]hostM, now int64) busy.Sheet {
	loadMu.Lock()
	s, sok := SYSONLY[m]
	loadMu.Unlock()
	if sok && s.Got {
		s.At = now
	} else {
		s = recs[m].l.Sys
	}
	if l.OK {
		l.At = now
	} else {
		l = recs[m].l
	}
	o := busy.Sheet{Lanes: lanesOn(m), Out: cnt(SOUT, m), L1: l.L1, Cores: l.Cores, LoadOK: l.OK, LoadAt: l.At, CPU: -1, MemF: -1, HostCPU: -1, HostDiskF: -1}
	if l.OK && l.VerOK {
		if g := l.gatesPtr(); g != nil {
			o.VerMerge = *g
		}
		o.VerLane, o.VerOK = l.Ver-o.VerMerge, true
	}
	if s.Got {
		o.CPU, o.MemF, o.SysAt = s.CPU, s.MemF, s.At
	}
	if h, ok := hosts[m]; ok && h.Got {
		o.Host, o.HostDiskF = true, h.DiskF
		if now-h.At <= flexStale { // 묵은 바탕 CPU는 모름 — 이 기계 수치보다 늦게 못 잰 채 남은 값으로 막지 않게
			o.HostCPU = h.CPU
		}
	}
	return o
}

// busyLv: 그 기계의 바쁨 단계와 까닭(busy.Busy 하나) — 배치의 등급 건너뜀·같은 등급 안 차례·모두 바쁨 관문·부하 여유·빈 자리 글이 이것만 본다.
// 부하 여유를 켠 기계는 CPU·바탕 PC CPU(seat_flex_load를 켜면 코어당 부하도) 넘침이 seat_flex_hold분 이어져야 바쁨(순간 표본이라), 안 켠 기계는
// 코어당 1분 부하 > thr(load_busy·tier_busy — 0이면 그 재료 끔). 검증이 돌면 「검증 중」, 못 재면 「모름」(한가함이 아니다)
func busyLv(m string, l mLoad, thr float64) (busy.Level, string) {
	now := flexNow()
	s := sheetOf(m, l, loadRecs(), hostRecs(), now)
	t := busy.Th{Load: thr, Stale: flexStale, Now: now}
	if flexOn(m) {
		t = flexTh(now)
		s.HotSince = flexStep(flexLoad()[m], flexSmpOf(s, now)).hot
	}
	return busy.Busy(s, t)
}

// roomShown: 바퀴 기록·상태 한 장·advise·기계 줄의 빈 자리 — machRoom 가운데 새 보통 레인을 안 띄울 기계(지목만·메모리 낮음·바쁨 — 모두 바쁨 관문의
// load_busy)는 0으로 세고 까닭 글 「바쁨(코어당 4.27) — 빈 1 셈에서 뺌」(S-3 — 03:12 코어당 4.27인데 「빈 1」이었다). 띄우기 판정은 그대로 machRoom
func roomShown(mc Machine, recs map[string]loadRec, now int64) (int, string) {
	n, _ := machRoom(mc, false)
	if n <= 0 {
		return n, ""
	}
	why := ""
	if machPinned(mc.Name) {
		why = "지목만"
	} else if w := memLowWhy(mc.Name, recs, now); w != "" {
		why = w
	} else if lv, w := busyLv(mc.Name, LOADS[mc.Name], float64(knobInt("load_busy"))/100); lv == busy.Hot {
		why = "바쁨(" + w + ")"
	}
	if why == "" {
		return n, ""
	}
	return 0, fmt.Sprintf("%s — 빈 %d 셈에서 뺌", why, n)
}

func loadRecs() map[string]loadRec {
	o := map[string]loadRec{}
	for _, r := range readRows(DATA + "/load.tsv") {
		if r.NF() < loNF {
			continue
		}
		x := loadRec{m: r.F(loMach), why: strings.TrimPrefix(r.F(loWhy), "-")}
		x.l = loadParse("load " + r.F(loL1) + " " + r.F(loCores))
		x.l.At, _ = strconv.ParseInt(r.F(loAt), 10, 64)
		x.used, _ = strconv.Atoi(r.F(loUsed))
		x.cp, _ = strconv.Atoi(r.F(loCap))
		x.hotSince, _ = strconv.ParseInt(r.F(loHot), 10, 64)
		x.sent, _ = strconv.ParseInt(r.F(loSent), 10, 64)
		if v, err := strconv.Atoi(r.F(loVer)); err == nil && v >= 0 && x.l.OK { // 칸 없음(옛 판)·「-」은 모름
			x.l.Ver, x.l.VerOK = v, true
			if g, err := strconv.Atoi(r.F(loGates)); err == nil && g >= 0 && g <= v {
				x.l.Gates, x.l.GatesOK = g, true
			}
		}
		if v, err := strconv.Atoi(r.F(loFree)); err == nil && v >= 0 {
			x.free, x.freeOK = v, true
		}
		x.rest, x.out = -1, -1
		if v, err := strconv.Atoi(r.F(loRest)); err == nil && v >= 0 {
			x.rest = v
		}
		if v, err := strconv.Atoi(r.F(loOut)); err == nil && v >= 0 {
			x.out = v
		}
		x.l.Sys = sysRow(r) // 기계 수치(sysm.go) — 부하를 못 읽은 줄에도 지난 수치가 남는다
		o[x.m] = x
	}
	return o
}
