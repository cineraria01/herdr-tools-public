package opsstate

// 봐야 할 것 한 목록(2026-11-30 ht-auto-handle, docs/ops/auto-handle.md — 사용자 「실제 상황판에 정리되는 내용대로 처리해야 하는것들 처리좀
// 자동으로 되도록도 진행」 → 「셋 다 하기 (추천)」). 상태 한 장이 attention[]을 낸다: 손댈 것(Advise — hc-fill advise·운영 에이전트가 보는
// 그 목록 그대로) + 기계 항목(SSD 낮음·메모리 낮음·대기열 밖 기계 닿지 않음·수치 모름). 화면은 따로 계산하지 않고 이 목록을 그린다.
// 기계 문턱 판정은 SSDLevel·MemLow 하나 — hc-sweep(SSD 정리)·대기열(메모리 낮은 기계에 안 띄움)도 같은 함수를 부른다.
// 처리 상태(Handling)는 기록에서만 채운다 — 운영 에이전트 상태·일지·hc-sweep 기록·끊김 기록·안 띄운 까닭. 기록에 없으면 none

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/journal"
)

// 등급
const (
	LvCrit    = "crit"
	LvWarn    = "warn"
	LvUnknown = "unknown"
)

// 처리 상태
const (
	HAuto  = "auto"  // 누가 무엇을 하는 중
	HDone  = "done"  // 무엇을 했나·언제
	HHuman = "human" // 사람이 정한다 — 까닭
	HNone  = "none"  // 기록 없음
)

// AttnTh: 기계 문턱(손잡이 web_ssd_crit_pct·web_ssd_crit_gb·web_ssd_warn_pct·web_mem_warn_pct — 이름은 화면 것이지만 값의 정본은 이 하나). 0은 그 문턱 끔
type AttnTh struct{ SSDCritPct, SSDCritGB, SSDWarnPct, MemWarnPct int }

// SSDLevel <남은 바이트> <전체 바이트>: 위험(남은 % < crit_pct 또는 남은 GB(10⁹) < crit_gb) · 주의(남은 % < warn_pct) · 빈 값.
// 모름(전체 0 이하·남음 음수)은 빈 값 — 모름을 낮음으로 치지 않는다
func SSDLevel(free, total int64, th AttnTh) string {
	if total <= 0 || free < 0 {
		return ""
	}
	p := float64(free) / float64(total) * 100
	switch {
	case p < float64(th.SSDCritPct) || float64(free) < float64(th.SSDCritGB)*1e9:
		return LvCrit
	case p < float64(th.SSDWarnPct):
		return LvWarn
	}
	return ""
}

// MemLow <남은 바이트> <전체 바이트> <문턱 %>: 남은 것이 문턱 % 아래. 모름·문턱 0은 거짓
func MemLow(free, total int64, pct int) bool {
	return total > 0 && free >= 0 && float64(free)/float64(total)*100 < float64(pct)
}

// Handling: 처리 상태 — 누가(By)·무엇을(What)·언제(At, 모르면 null)
type Handling struct {
	State string     `json:"state"`
	By    string     `json:"by"`
	What  string     `json:"what"`
	At    *time.Time `json:"at"`
}

// Attn: 봐야 할 것 한 줄. Key는 손댈 것이면 그 열쇠 그대로(ssd:·mem:·down:·sys:<기계>는 기계 항목). TargetKind machine·lane·project·빈 값
type Attn struct {
	Key        string     `json:"key"`
	Kind       string     `json:"kind"`
	Level      string     `json:"level"`
	Target     string     `json:"target"`
	TargetKind string     `json:"target_kind"`
	Text       string     `json:"text"`
	At         *time.Time `json:"at"` // 근거 시각 — 기계 항목은 잰 때, 손댈 것은 상태 한 장의 때
	Handling   Handling   `json:"handling"`
	Up         bool       `json:"up,omitempty"` // 오래 선 것의 올린 단계(Item.Up) — 위험 등급이고 목록 맨 위
}

// HandleFacts: 처리 상태 재료(hc-fill이 채움). Acts는 일지(시각 순), Win은 그 안의 조치만 「처리됨」(손잡이 advise_claim)
type HandleFacts struct {
	Acts      []journal.Entry
	Win       time.Duration
	AgentID   string          // 도는 운영 에이전트 실행 ID(없으면 빈 값)
	AgentKeys []string        // 그 실행이 맡은 항목 열쇠
	Asked     map[string]bool // 운영 에이전트가 「사람이 정한다」로 넘긴 열쇠
	DownSince map[string]time.Time
	Unreach   time.Duration // 손잡이 unreach(0이면 끊김을 사람에게 넘기지 않음)
}

// critKinds: 위험 등급인 손댈 것 — 그대로 두면 착지·레인이 선다
var critKinds = map[string]bool{"lane-escalated": true, "lane-error": true, "lane-blocked": true, "merger": true, "cordon": true, "tick-stale": true}

func itemLevel(it Item) string {
	switch {
	case it.Hold != "": // 운영 에이전트가 끝까지 보고 그대로 둠(stage.go)
		return LvWait
	case it.Kind == "unknown" || it.Kind == "machine":
		return LvUnknown
	case critKinds[it.Kind] || it.Up:
		return LvCrit
	}
	return LvWarn
}

// itemTarget: 항목 대상 — 레인 항목은 레인, 기계·격리·배포는 기계, 병합기는 프로젝트
func itemTarget(it Item) (string, string) {
	if l := it.Lane(); l != "" {
		return l, "lane"
	}
	_, n, _ := strings.Cut(it.Key, ":")
	switch it.Kind {
	case "machine", "cordon", "deploy":
		return n, "machine"
	case "merger", "merge-slow", "merge-stall", "merge-spec-miss":
		return n, "project"
	}
	if it.Kind == "unknown" {
		if m, ok := strings.CutPrefix(n, "machine:"); ok {
			return m, "machine"
		}
	}
	return "", ""
}

// Attention: 봐야 할 것 — items(같은 s로 낸 Advise 결과) + 기계 항목, 위험·주의·모름 차례(같은 등급 안은 낸 차례)
func Attention(s State, items []Item, th AttnTh, h HandleFacts) []Attn {
	o := []Attn{}
	at := s.At
	mach := map[string]string{}
	for _, l := range s.Lanes {
		mach[l.Name] = l.Machine
	}
	for _, it := range items {
		t, tk := itemTarget(it)
		o = append(o, Attn{Key: it.Key, Kind: it.Kind, Level: itemLevel(it), Target: t, TargetKind: tk, Text: holdText(it), At: &at,
			Handling: itemHandling(it, s.At, mach, h), Up: it.Up})
	}
	for _, m := range s.Machines {
		o = append(o, machineAttn(m, th, h)...)
	}
	rk := map[string]int{LvCrit: 1, LvWarn: 2, LvUnknown: 3, LvWait: 4}
	r := func(a Attn) int {
		if a.Up {
			return 0
		}
		return rk[a.Level]
	}
	sort.SliceStable(o, func(i, j int) bool { return r(o[i]) < r(o[j]) })
	return o
}

// itemHandling: 운영 에이전트가 맡음 → auto · 사람에게 넘김 → human · 창 안의 조치(일지) → done · 끊긴 기계 → 대기열 auto(unreach분 넘으면 human)
// · 다음 명령이 없는 항목 → human · 그 밖 none
func itemHandling(it Item, now time.Time, mach map[string]string, h HandleFacts) Handling {
	switch {
	case h.AgentID != "" && has(h.AgentKeys, it.Key):
		return Handling{State: HAuto, By: "운영 에이전트 " + h.AgentID, What: "보는 중"}
	case h.Asked[it.Key]:
		return Handling{State: HHuman, By: "운영 에이전트", What: "운영 에이전트가 사람에게 넘김"}
	case it.QueueAct():
		return Handling{State: HAuto, By: "hc-fill 대기열", What: "nudge로 한 번 깨움 — 그 뒤에도 그대로면 주인 지휘에게(손잡이 age_done)"}
	}
	if e, ok := lastAct(it, now, mach, h); ok {
		t := e.Time
		return Handling{State: HDone, By: e.By, What: strings.TrimSpace(e.Action + " " + e.Target), At: &t}
	}
	if it.Kind == "machine" {
		_, m, _ := strings.Cut(it.Key, ":")
		if since, ok := h.DownSince[m]; ok && h.Unreach > 0 && now.Sub(since) >= h.Unreach {
			t := since
			return Handling{State: HHuman, By: "hc-fill", What: fmt.Sprintf("끊긴 지 %d분 — 손잡이 unreach %d분 넘음", int(now.Sub(since).Minutes()), int(h.Unreach.Minutes())), At: &t}
		}
		return Handling{State: HAuto, By: "hc-fill 대기열", What: "레인은 기다림 · 다시 닿으면 이어 띄움"}
	}
	if it.Sure == SureHuman {
		return Handling{State: HHuman, What: "칠 명령이 없다 — " + SureHuman}
	}
	return Handling{State: HNone}
}

// lastAct: 항목 대상에 창 안의 가장 최근 조치(조치함과 같은 대상 맞추기 — 누가 했든, 대기열 스스로 한 것도). 실패·거절·안 함은 뺀다
func lastAct(it Item, now time.Time, mach map[string]string, h HandleFacts) (journal.Entry, bool) {
	sub := itemSubjects(it, mach)
	if h.Win <= 0 || sub == nil {
		return journal.Entry{}, false
	}
	since := now.Add(-h.Win)
	for j := len(h.Acts) - 1; j >= 0; j-- {
		e := h.Acts[j]
		if e.Time.Before(since) || !claimActs[e.Action] || failed(e.Result) {
			continue
		}
		for _, a := range actSubjects(e) {
			if has(sub, a) {
				return e, true
			}
		}
	}
	return journal.Entry{}, false
}

func failed(r string) bool {
	for _, p := range []string{"실패", "거절", "안 "} {
		if strings.HasPrefix(r, p) {
			return true
		}
	}
	return false
}

// machineAttn: 기계 한 대의 항목 — 닿은 기계는 SSD·메모리·수치 모름, 대기열 밖 기계가 닿지 않으면 그 한 줄(대기열 기계의 끊김은 손댈 것 machine이 낸다)
func machineAttn(m Machine, th AttnTh, h HandleFacts) []Attn {
	a := func(kind, lv, text string, hd Handling) Attn {
		return Attn{Key: kind + ":" + m.Name, Kind: kind, Level: lv, Target: m.Name, TargetKind: "machine", Text: text, At: m.MeasuredAt, Handling: hd}
	}
	if m.Reach != "ok" {
		if !m.NoQueue {
			return nil
		}
		return []Attn{a("down", LvUnknown, or(m.Why, "닿지 않음"), Handling{State: HNone})}
	}
	if m.MeasuredAt == nil {
		return []Attn{a("sys", LvUnknown, "수치 모름 — "+or(m.SysWhy, "까닭 모름"), Handling{State: HNone})}
	}
	var o []Attn
	if m.DiskFree != nil && m.DiskTotal != nil {
		if lv := SSDLevel(*m.DiskFree, *m.DiskTotal, th); lv != "" {
			p := float64(*m.DiskFree) / float64(*m.DiskTotal) * 100
			o = append(o, a("ssd", lv, fmt.Sprintf("SSD 남음 %s (%.0f%%)", gb(m.DiskFree), p), SweepAct(m.SweepAct)))
		}
	}
	if m.MemFree != nil && m.MemTotal != nil && MemLow(*m.MemFree, *m.MemTotal, th.MemWarnPct) {
		hd := Handling{State: HNone}
		if strings.Contains(m.SkipWhy, MemLowWord) { // 이번 바퀴 띄우기가 이 기계를 메모리 낮음으로 건너뛰었다(대기열 기록)
			hd = Handling{State: HAuto, By: "hc-fill 대기열", What: "새 레인·감사 안 띄움 — " + m.SkipWhy}
		}
		o = append(o, a("mem", LvWarn, "메모리 남음 "+gib(m.MemFree), hd))
	}
	return o
}

// MemLowWord: 대기열이 메모리 낮은 기계를 건너뛴 까닭 글 머리(skip_why 「메모리 낮음 1.2GB」)
const MemLowWord = "메모리 낮음"

// SweepAct: hc-sweep이 남긴 SSD 처리 한 줄(「<유닉스 초> <auto|done|human> <글>」 — 그 기계 <상태>/hc-sweep/disk-act, 기계 수치와 함께 읽음) →
// 처리 상태. 없거나 꼴이 틀리면 none
func SweepAct(line string) Handling {
	f := strings.SplitN(strings.TrimSpace(line), " ", 3)
	if len(f) < 2 {
		return Handling{State: HNone}
	}
	sec, err := strconv.ParseInt(f[0], 10, 64)
	if err != nil || sec <= 0 || (f[1] != HAuto && f[1] != HDone && f[1] != HHuman) {
		return Handling{State: HNone}
	}
	t := time.Unix(sec, 0)
	what := ""
	if len(f) == 3 {
		what = f[2]
	}
	return Handling{State: f[1], By: "hc-sweep", What: what, At: &t}
}

// Act: 일지 한 줄(웹 상황판 「최근 자동 조치」 — 누르면 왜·되돌리는 명령)
type Act struct {
	At     time.Time `json:"at"`
	By     string    `json:"by"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Why    string    `json:"why"`
	Result string    `json:"result"`
	Undo   string    `json:"undo"`
}

// RecentActs: 일지의 마지막 n줄(늦은 것 먼저)
func RecentActs(es []journal.Entry, n int) []Act {
	o := []Act{}
	for i := len(es) - 1; i >= 0 && len(o) < n; i-- {
		e := es[i]
		o = append(o, Act{At: e.Time, By: e.By, Action: e.Action, Target: e.Target, Why: e.Why, Result: e.Result, Undo: e.Undo})
	}
	return o
}
