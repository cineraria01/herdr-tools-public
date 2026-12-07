package opsstate

// 오늘 착지(2026-11-30 ht-board-fix — 웹 상황판 흐름의 「오늘 착지」 칸, docs/ops/state.md landed_today).
// 착지 장부(2026-11-30 ht-landed-count): 대기열 바퀴가 읽은 레인 사건(hc-lane events — 병합기 기계 사건 포함)의 착지를 <DATA>/landed.tsv에
// 덧붙이고 state는 그 장부를 읽는다. 마지막 사건(last.tsv)은 착지 뒤 「정리됨」에 덮이고, 병합기 일지는 병합기 기계에만 있어
// 병합기가 다른 기계면 빠졌다(수가 올라갔다 내려감·89개 가운데 29개). 장부 줄은 한 번 적히면 LedgerKeep 동안 남는다

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
)

// Landed: 오늘 착지한 레인 하나 — 프로젝트를 모르면 빈 값
type Landed struct {
	Lane     string    `json:"lane"`
	Project  string    `json:"project"`
	At       time.Time `json:"at"`
	RunModel           // 작업 모델(실행 기록에 있으면 — model.go)
}

// LedgerKeep: 장부 줄을 남기는 동안 — 「오늘」(이 기계 날짜)은 길어야 하루라 이틀이면 넉넉하다. 그보다 오래된 줄은 다시 쓸 때 버린다
// (끊긴 대기열 밖 기계 줄을 하루 남기는 noQueueKeep처럼 나이로만 거른다 — 크기는 이틀치 착지 수로 묶인다)
const LedgerKeep = 48 * time.Hour

// ledgerHead: 장부 머리 줄 「#read <유닉스 초> <못 읽은 까닭|->」 — 마지막으로 다시 쓴 바퀴와 그 바퀴에 착지 사건을 다 읽었나
const ledgerHead = "#read"

// alreadyIn: 「이미 … 에 있음」 정리(새 커밋 없이 끝난 제출) — 착지로 세지 않는다
func alreadyIn(s string) bool {
	return strings.Contains(s, "이미 ") && strings.Contains(s, " 에 있음")
}

// LandedOn: 병합기 일지 줄(hc-merger result.go jrec의 12칸 — 3칸 레인·9칸 끝 시각·10칸 결과, MergeJournal과 같은 셈으로 「이미 … 에 있음」
// 정리는 뺌)과 다른 기록의 착지(more — 착지 장부)에서 day(이 기계 날짜)에 착지한 레인, 레인마다 마지막 것 하나를 이른 차례로.
// proj는 레인 → 프로젝트(more의 프로젝트가 빈 값일 때도)
func LandedOn(lines []string, more []Landed, proj func(string) string, day time.Time) []Landed {
	y, m, d := day.Date()
	at := map[string]Landed{}
	put := func(x Landed) {
		if ty, tm, td := x.At.In(day.Location()).Date(); ty == y && tm == m && td == d && x.Lane != "" && x.At.After(at[x.Lane].At) {
			if x.Project == "" {
				x.Project = at[x.Lane].Project
			}
			at[x.Lane] = x
		}
	}
	for _, l := range lines {
		c := strings.Split(l, "\t")
		if len(c) < 12 || c[9] != "착지" || alreadyIn(c[11]) {
			continue
		}
		if t, err := time.Parse(time.RFC3339, c[8]); err == nil {
			put(Landed{Lane: c[2], Project: proj(c[2]), At: t})
		}
	}
	for _, x := range more {
		if x.Project == "" {
			x.Project = proj(x.Lane)
		}
		put(x)
	}
	o := []Landed{}
	for _, x := range at {
		o = append(o, x)
	}
	sortLanded(o)
	return o
}

func sortLanded(o []Landed) {
	sort.Slice(o, func(i, j int) bool { return o[i].At.Before(o[j].At) || o[i].At.Equal(o[j].At) && o[i].Lane < o[j].Lane })
}

// LandedEvents: hc-lane 사건 줄(hc-lane events 출력 — 여러 기계)에서 착지 — 상태 「착지」인 레인 사건(운영 사건·「모름 <기계>」 줄 빼고),
// 글이 「이미 … 에 있음」 정리가 아닌 것. 병합기 착지(병합기 기계 사건)와 레인 직접 착지(레인 기계 사건)가 같은 꼴이다. 프로젝트는 빈 값
func LandedEvents(lines []string) []Landed {
	var o []Landed
	for _, l := range lines {
		e, ok := events.Parse(l)
		if !ok || e.State != "착지" || e.Lane == "" || e.Lane == "-" || e.KindOf() == events.KindOps || alreadyIn(e.Msg) {
			continue
		}
		if t, err := time.Parse(time.RFC3339, e.Time); err == nil {
			o = append(o, Landed{Lane: e.Lane, At: t})
		}
	}
	return o
}

// LedgerRead: 장부 줄 → 착지(레인·프로젝트·시각), 머리 줄의 다시 쓴 때(없으면 0)와 그 바퀴에 못 읽은 까닭. 꼴이 틀린 줄은 건너뛴다
func LedgerRead(lines []string) (ls []Landed, at time.Time, why string) {
	for _, l := range lines {
		c := strings.Split(l, "\t")
		if c[0] == ledgerHead {
			if len(c) >= 2 {
				if s, err := strconv.ParseInt(c[1], 10, 64); err == nil {
					at = time.Unix(s, 0)
				}
			}
			if len(c) >= 3 && c[2] != "-" {
				why = c[2]
			}
			continue
		}
		if len(c) < 3 || c[0] == "" {
			continue
		}
		s, err := strconv.ParseInt(c[2], 10, 64)
		if err != nil {
			continue
		}
		p := c[1]
		if p == "-" {
			p = ""
		}
		ls = append(ls, Landed{Lane: c[0], Project: p, At: time.Unix(s, 0)})
	}
	return ls, at, why
}

// LedgerText: 옛 장부 줄에 새 착지(add)를 더한 장부 글 — 머리 줄은 이번 바퀴(now·why), 같은 레인·같은 초는 한 줄(프로젝트를 모르던 줄은
// 아는 값으로), now에서 LedgerKeep보다 오래된 줄은 버림, 이른 차례. 한 번 적힌 착지는 뒤 사건(정리됨 등)과 상관없이 남는다
func LedgerText(old []string, add []Landed, why string, now time.Time) string {
	ls, _, _ := LedgerRead(old)
	type key struct {
		lane string
		at   int64
	}
	m := map[key]Landed{}
	for _, x := range append(ls, add...) {
		if x.Lane == "" || now.Sub(x.At) > LedgerKeep {
			continue
		}
		k := key{x.Lane, x.At.Unix()}
		if x.Project == "" {
			x.Project = m[k].Project
		}
		m[k] = Landed{Lane: x.Lane, Project: x.Project, At: time.Unix(k.at, 0)}
	}
	o := make([]Landed, 0, len(m))
	for _, x := range m {
		o = append(o, x)
	}
	sortLanded(o)
	clean := strings.NewReplacer("\t", " ", "\n", " ")
	w := clean.Replace(why)
	if w == "" {
		w = "-"
	}
	var b strings.Builder
	b.WriteString(ledgerHead + "\t" + strconv.FormatInt(now.Unix(), 10) + "\t" + w + "\n")
	for _, x := range o {
		p := x.Project
		if p == "" {
			p = "-"
		}
		b.WriteString(clean.Replace(x.Lane) + "\t" + clean.Replace(p) + "\t" + strconv.FormatInt(x.At.Unix(), 10) + "\n")
	}
	return b.String()
}
