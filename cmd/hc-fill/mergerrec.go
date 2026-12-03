package main

// 병합기 상태 한 장 읽기(ht-merger-state-record, 2026-11-26 사용자 「구조를 다시 짜기」 — docs/hc-lane/merger-state.md). 병합기가 쓴
// 기록(internal/mergerstate)을 run 바퀴가 병합기마다 한 번 받아 merger-alive.tsv 그 줄에 두고(maReadRec), state·advise·status는 그
// 줄만 읽는다. 이 파일은 병합기의 터미널 이름·기록 파일 꼴을 모른다 — 기다리는 대상은 기록의 주소로, 진행은 기록의 진행 시각으로.

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/mergerstate"
	"herdr-tools/internal/opsstate"
)

// maOldMerger: 기록이 없는 병합기(이 판 전에 띄운 병합기) — 짐작하지 않는다
const maOldMerger = "모름(옛 판 병합기 — 다시 띄우면 기록)"

// maReadRec <기계> <병합기 터미널 폴더>: 병합기 기록 한 장(JSON 그대로 — 그 기계 일지 요약 hist 포함)과 못 읽은 까닭. 읽는 길은 하나 —
// hc-merger --state(이 기계면 sh, 다른 기계면 hc exec --on, onm). 종료 3 = 기록 없음(옛 판 병합기), 2 = 그 기계 hc-merger가 --state를 모름(옛 판)
func maReadRec(m, clone string) (rec, why string) { return maReadRecN(m, clone, 0) }

// maReadRecN: maReadRec에 일지 요약의 최근 착지 수(0이면 병합기 기본 — hc-fill merger why [N])
func maReadRecN(m, clone string, n int) (rec, why string) {
	if clone == "" || clone == "-" {
		return "", "모름(병합기 터미널 폴더 모름)"
	}
	env := ""
	if maAlone(m) {
		env += "HC_MERGER_ALONE=1 "
	}
	if n > 0 {
		env += fmt.Sprintf("HC_MERGER_HIST_N=%d ", n)
	}
	out, rc := onm(nil, m, `PATH="$PATH:$HOME/.local/bin"; `+env+`exec hc-merger --state "$d"`, clone)
	switch rc {
	case 0:
		s := strings.TrimSpace(out)
		if _, err := mergerstate.Parse([]byte(s)); err != nil {
			return "", "모름(" + err.Error() + ")"
		}
		return s, ""
	case 3:
		return "", maOldMerger
	case 2:
		return "", "모름(그 기계 hc-merger가 옛 판 — --state 없음)"
	}
	return "", fmt.Sprintf("모름(병합기 기록 못 읽음 — 종료 %d)", rc)
}

// maAlone <기계>: 설정 merger 줄 가운데 그 기계 병합기가 하나뿐인가 — 그러면 그 기계 일지의 클론 칸 없는 옛 줄도 그 병합기 것이다
// (mergerstate.Mine)
func maAlone(m string) bool {
	n := 0
	for _, f := range confRows("merger") {
		if len(f) >= 3 && f[2] == m {
			n++
		}
	}
	return n == 1
}

// maHist <병합기 살아 있음 줄>: 그 병합기 기록의 일지 요약(이력)과 모르는 까닭(「모름(…)」 안 글 — 앞뒤 없이). 기록 없음·옛 판 hc-merger
// (요약 없음)·일지 못 읽음은 까닭만
func maHist(x maRow) (*mergerstate.Hist, string) {
	r, ok := maRecOf(x)
	switch {
	case !ok && x.St == "alive" && x.RecWhy != "":
		return nil, strings.TrimSuffix(strings.TrimPrefix(x.RecWhy, "모름("), ")")
	// 살아 있지 않은 줄은 그 줄의 까닭으로(재감사 병합기 낮음 6 — 기계가 안 닿아도 「안 돌거나 …」였다)
	case !ok && x.St == "unknown":
		return nil, "병합기 상태 모름(" + cmp.Or(x.Why, "까닭 모름") + ")"
	case !ok && x.St == "gone":
		return nil, "병합기가 안 돎(" + cmp.Or(dash0(x.M), "모름") + ")"
	case !ok && x.St == "alive":
		return nil, "병합기 기록 없음 — run 바퀴가 아직 안 읽음"
	case !ok:
		return nil, "병합기 기록 없음 — 병합기가 안 돌거나 run 바퀴가 아직 안 읽음"
	case r.Hist == nil:
		return nil, "병합기 기계(" + cmp.Or(dash0(x.M), "모름") + ") hc-merger가 옛 판 — 일지 요약 없음"
	case r.Hist.Err != "":
		return nil, r.Hist.Err
	}
	return r.Hist, ""
}

// maRecOf: 그 줄의 기록(살아 있고 읽은 것만)
func maRecOf(x maRow) (mergerstate.Rec, bool) {
	if x.St != "alive" || x.Rec == "" {
		return mergerstate.Rec{}, false
	}
	r, err := mergerstate.Parse([]byte(x.Rec))
	return r, err == nil
}

// recAddr <기록의 주소> <병합기 기계>: 이 기계 hc ls의 주소 꼴로 — 기계 없는 주소는 병합기 기계의 것, 이 기계 것은 기계를 뗀다
func recAddr(a, mm string) string {
	if a == "" {
		return ""
	}
	m, t, ok := strings.Cut(a, "/")
	if !ok {
		m, t = mm, a
	}
	if m == LOCAL {
		return t
	}
	return m + "/" + t
}

// stateRec: 병합 줄 칸을 기록에서 — 단계·까닭·나이, 마지막 바퀴 = 마지막 진행, 기다리는 대상(살아 있나는 이번 hc ls의 그 주소),
// 착지 안쪽 단계, 착지 단계면 맨 앞 레인·워커. 기록이 없으면 까닭만(판정은 모름)
func stateRec(g *opsstate.MergeLine, x maRow, terms []hcjson.Terminal, termsOK bool, now time.Time) {
	r, ok := maRecOf(x)
	if !ok {
		switch {
		case x.St != "alive":
		case x.RecWhy != "":
			g.Why = x.RecWhy
		default:
			g.Why = "모름(병합기 기록을 아직 안 읽음 — run 바퀴)"
		}
		return
	}
	n := now.Unix()
	ago := func(t int64) *int {
		if t <= 0 {
			return nil
		}
		return ptrI(int(max(0, n-t)))
	}
	g.Phase, g.PhaseWhy, g.PhaseAgeS, g.RecAgeS, g.LastRoundAgeS, g.Fails = r.Phase, r.Why, ago(r.Since), ago(r.At), ago(r.Progress), r.Fails
	g.Host, g.Members = r.Machine, r.Members // 기계마다 하는 일(statesys.go mergeJobs)
	live := map[string]bool{}
	for _, t := range terms {
		if t.State == "live" {
			live[t.Address] = true
		}
	}
	for _, w := range r.Waits {
		a, lv := recAddr(w.Addr, r.Machine), "?"
		if termsOK && a != "" { // 빈 주소 = 병합기가 아직 못 적음(다시 맡긴 직후) — 없음(gone)이 아니라 모름(ht-merge-time-words — 조사 S-6)
			lv = "gone"
			if live[a] {
				lv = "live"
			}
		}
		g.Waits = append(g.Waits, opsstate.MergeWait{Machine: w.Machine, Addr: a, Role: w.Role, AgeS: ago(w.At), Live: lv, Hold: w.Hold})
	}
	if r.Inner != nil && r.Inner.Line != "" {
		g.Inner, g.InnerAgeS = r.Inner.Line, ago(r.Inner.At)
	}
	if r.Landing() && len(r.Members) > 0 {
		g.Landing, g.LandingAgeS = r.Members[0], ago(r.Since)
		if r.Phase == mergerstate.LandOn && len(r.Waits) > 0 {
			g.LandOn = r.Waits[0].Machine
		}
	}
}

// mqBatch <병합기 살아 있음 줄> <지금>: 병합기가 지금 도는 묶음의 구성원 → 단계 덧말. 추측 검증을 기다리는 묶음은 「묶음 검증 중
// <기계,…> k분째 · 맨 앞 n분째」(k = 그 기계 검증을 띄운 때부터 — 기록 Wait.At, n = 맨 앞이 된 때부터 — 다른 기계에 다시 맡기면 k만 0부터),
// 일꾼이 그 기계의 도는 검증이 끝나길 기다리면 「묶음 검증 자리 대기(레인 검증 n) <기계> k분째 · …」(Wait.Hold — 옛 「— 부하 대기」),
// 맡길 기계를 기다리면(기다리는 일꾼 없음) 「묶음 검증 자리 기다림 · 맨 앞 n분째」. 착지 중인 맨 앞 레인은 「착지 중 n분째[ — <안쪽 단계>
// m분째]」, 병합 쪽 풀이 때문에 착지를 미룬 레인은 기록 holds의 까닭 한 줄(「착지 미룸 — …」 — 멈춤이 아니다). 기록이 MergeRecStaleS 넘게
// 묵었으면 끝에 「 (기록 n분 전)」(지금 시계로 늘린 나이라서). 기록이 없으면 nil(차례만 보인다) — ht-merge-time-words(조사 S-5·S-6)
// ponytail: 착지는 맨 앞 레인만 — 묶음 착지의 뒤 구성원은 차례만 보인다
func mqBatch(x maRow, now time.Time) map[string]string {
	r, ok := maRecOf(x)
	if !ok {
		return nil
	}
	mins := func(t int64) int64 { return max(0, now.Unix()-t) / 60 }
	inner := ""
	if r.Inner != nil && r.Inner.Line != "" {
		inner = fmt.Sprintf(" — %s %d분째", r.Inner.Line, mins(r.Inner.At))
	}
	stale := ""
	if age := now.Unix() - r.At; r.At > 0 && age >= opsstate.MergeRecStaleS {
		stale = fmt.Sprintf(" (기록 %d분 전)", age/60)
	}
	o := map[string]string{}
	switch {
	case r.Phase == mergerstate.SpecWait || r.Phase == mergerstate.LoadWait:
		s := mqVerifyWords(r, mins)
		for _, l := range r.Members {
			o[l] = s + inner + stale
		}
	case r.Landing() && len(r.Members) > 0:
		o[r.Members[0]] = fmt.Sprintf("착지 중 %d분째", mins(r.Since)) + inner + stale
	}
	for l, w := range r.Holds { // 병합 쪽 풀이 중인 제출의 충돌 파일을 고쳐 착지를 미룬 제출 — 까닭 한 줄(ht-merger-resolve-hold)
		if o[l] == "" {
			o[l] = w + stale
		}
	}
	return o
}

// mqVerifyWords: 추측 검증을 기다리는 묶음의 덧말(mqBatch) — 무엇(검증 중·검증 자리 대기(…)·검증 자리 기다림) · 기계 · 그 검증의 나이 ·
// 맨 앞 나이. 검증의 나이는 기다리는 일꾼 가운데 가장 먼저 띄운 것(나눔 몫은 함께 띄운다), 띄운 때를 모르면(옛 기록) 나이 없이
func mqVerifyWords(r mergerstate.Rec, mins func(int64) int64) string {
	front := fmt.Sprintf("맨 앞 %d분째", mins(r.Since))
	if len(r.Waits) == 0 {
		return "묶음 검증 자리 기다림 · " + front
	}
	var ms []string
	var at int64
	hold := ""
	for _, w := range r.Waits {
		if !has(ms, w.Machine) {
			ms = append(ms, w.Machine)
		}
		if w.At > 0 && (at == 0 || w.At < at) {
			at = w.At
		}
		hold = cmp.Or(hold, w.Hold)
	}
	what := "검증 중"
	switch {
	case hold != "":
		what = hold
	case r.Phase == mergerstate.LoadWait:
		what = "검증 자리 대기" // 옛 판 병합기(Hold 없음)
	}
	s := "묶음 " + what + " " + strings.Join(ms, ",")
	if at > 0 {
		s += fmt.Sprintf(" %d분째", mins(at))
	}
	return s + " · " + front
}

// mqHeld: 그 레인이 병합 쪽 풀이 때문에 착지를 미룬 제출인가(기록 holds — mqBatch 덧말이 도는 묶음이 아니다)
func mqHeld(x maRow, lane string) bool {
	r, ok := maRecOf(x)
	_, held := r.Holds[lane]
	return ok && held
}

// maRecLine: status 병합기 줄 끝 — 기록의 단계·마지막 진행·병합기 차례, 착지 실행(지금 워커 착지면 「<기계> <나이>째(<까닭>)」, 아니면
// 「마지막 직접 검증 착지[ <나이> 전]: <결정>[ · 마지막 착지 <나이> 전]」 — 그 결정은 직접 검증 착지만 바꾸므로 미리 검증 그대로 착지가
// 이어지면 수십 시간 전이다, 그래서 일지 요약의 마지막 착지를 함께(ht-merge-time-words — 조사 S-5). 기록이 MergeRecStaleS 넘게 묵었으면 끝에
// 「 (기록 n분 전)」. 기록을 못 읽었으면 그 까닭
func maRecLine(x maRow, now int64) string {
	r, ok := maRecOf(x)
	if !ok {
		if x.St == "alive" && x.RecWhy != "" {
			return " · 기록 " + x.RecWhy
		}
		return ""
	}
	l := " · " + cmp.Or(r.Why, r.Phase) + " " + stDur(now-r.Since) + "째 · 마지막 진행 " + stDur(now-r.Progress) + " 전"
	if len(r.Queue) > 0 {
		l += " · 병합기 차례 " + strings.Join(r.Queue, ",")
	}
	switch {
	case r.Phase == mergerstate.LandOn && len(r.Waits) > 0:
		w := r.Waits[0].Machine
		l += " · 착지 실행: " + w + " " + stDur(now-r.Since) + "째" + strings.TrimPrefix(r.LandOn, w)
	case r.LandOn != "" && r.LandOnAt > 0:
		l += " · 마지막 직접 검증 착지 " + stDur(now-r.LandOnAt) + " 전: " + r.LandOn + maLandAt(r, now)
	case r.LandOn != "": // 옛 판 병합기의 기록 — 결정의 때가 없다
		l += " · 마지막 직접 검증 착지: " + r.LandOn + maLandAt(r, now)
	}
	if r.At > 0 && now-r.At >= opsstate.MergeRecStaleS {
		l += " (기록 " + stDur(now-r.At) + " 전)"
	}
	return l
}

// maLandAt: 일지 요약의 마지막 착지 「 · 마지막 착지 <나이> 전」 — 요약이 없거나(옛 판 hc-merger·못 읽음) 착지가 없으면 빈 값
func maLandAt(r mergerstate.Rec, now int64) string {
	if r.Hist == nil || r.Hist.LandAt <= 0 {
		return ""
	}
	return " · 마지막 착지 " + stDur(now-r.Hist.LandAt) + " 전"
}
