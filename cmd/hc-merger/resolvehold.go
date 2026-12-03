package main

// 풀이 중 미룸(ht-merger-resolve-hold, 2026-12-01 — 한 병합기 일지에서 충돌 제출을 병합 쪽에서 푸는 동안 줄 뒤의 제출 셋이 같은 파일로 먼저
// 착지해, 풀이를 원래 차례에 다시 넣을 때마다 또 충돌해 같은 제출을 네 번 풀었다 — 제출 → 착지 169분, 풀이·풀이 감사를 그때마다 새로 띄움):
// 바퀴마다(풀이 잇기·미리 훑기 뒤, 묶음·뒤 추측 전) 푸는 중인 제출보다 줄 뒤에 서고 그 충돌 파일을 고치는 제출을 이 바퀴 줄 목록(m.qs)에서
// 뺀다. 그 밖의 뒤 제출은 지금처럼 착지한다(줄 전체를 세우지 않는다). 앞에 선 제출은 같은 파일이어도 차례대로 착지한다.
//   - 충돌 파일: 풀이를 시작한 기준(r.B)과 제출의 3자 합침 충돌 파일. 3자 합침이 깨끗한데 rebase 중간 커밋만 부딪혔으면 그 제출이 고친 파일 전부
//   - 뒤 제출이 고친 파일: 지금 기준과의 갈래점 → 그 제출(git diff --name-only 기준...제출). 객체가 없으면 큐를 한 번 받고, 그래도 못 보면
//     미룬다(모름 — 다음 바퀴에 다시 본다)
//   - 상한: 풀이 상태가 없어지면(다시 넣음·반송·시간 넘김 resolve_max·못 풂) 바로 풀린다. 풀이 에이전트가 손잡이 resolve_stuck분 blocked·error면
//     (멈춤 사건과 같은 문턱) 풀이는 그대로 두고 미룸만 푼다 — 죽은 풀이에 뒤 제출이 끝없이 서지 않게. 터미널이 사라졌거나 event 길이면
//     resolve_max가 상한(그 뒤 반송)
//   - 미룬 제출 위에 쌓인 제출도 함께 미룬다(holdRiders — 아니면 쌓임 차례가 주차한다)
// 미룬 제출은 장부 <일지 폴더>/resolve-hold(「큐 이름\t레인\t제출 SHA\t미루게 한 풀이의 큐 이름\t까닭」)에 적고, 상태 한 장의 holds(레인 → 까닭)로
// hc-fill status 그 레인 줄의 덧말이 된다. 미룸이 서고 풀릴 때 병합기 출력에 한 줄씩.

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/gitx"
)

const holdFile = "resolve-hold"

// holdRow: 미룸 하나 — 큐 이름, 레인, 제출 SHA, 미루게 한 풀이의 큐 이름, 까닭
type holdRow struct{ n, lane, s, by, why string }

// resolveHold: 이 바퀴의 미룸을 정해 줄 목록에서 빼고 장부를 맞춘다. 차례를 못 읽은 바퀴는 직전 장부 그대로(묶음 고르기도 같은 까닭으로
// 쉰다 — 장부를 비우고 「풂」을 찍었다가 다음 바퀴에 다시 서며 깜빡이지 않게, 감사 atpbwo1-a0yrwm 낮음 3)
func (m *M) resolveHold() {
	held, ok := map[string]holdRow{}, true
	if rs := m.rlive(); len(rs) > 0 {
		held, ok = m.holdPick(rs)
	}
	if !ok {
		held = m.holdRows()
	}
	for n := range held {
		m.qs = dropRefs(m.qs, "refs/merge-queue/"+n, "refs/merge-queue-meta/"+n)
	}
	if ok {
		m.holdNote(held)
	}
}

// holding: 제출 s가 이 바퀴 착지 미룸인가(장부 — resolveHold가 묶음 고르기 전에 맞춘다). 범인 표식이 미룬 제출을 「큐에 없음」으로
// 지우지 않게(culprit.go suspect, 감사 atpbwo1-a0yrwm 낮음 1)
func (m *M) holding(s string) bool {
	for _, h := range m.holdRows() {
		if h.s == s {
			return true
		}
	}
	return false
}

// rlive: 미룸을 거는 풀이 — 상태가 맞고, 반송을 다시 하는 중이 아니고, 에이전트가 멈추지 않은 것
func (m *M) rlive() []*rstate {
	des, _ := os.ReadDir(m.mj + "/resolve")
	var rs []*rstate
	for _, d := range des {
		r, ok := loadR(m.mj + "/resolve/" + d.Name())
		if !ok || fileExists(m.mj+"/fail/"+r.name()) || m.rstuck(r) {
			continue
		}
		rs = append(rs, r)
	}
	return rs
}

// rstuck: 풀이 터미널이 resolve_stuck분 넘게 blocked·error(resolvewatch.go가 센 <상태 폴더>/stuck — 멈춤 사건과 같은 문턱)
func (m *M) rstuck(r *rstate) bool {
	f := strings.Fields(readS(r.dir + "/stuck"))
	lim := m.resolveStuck()
	if lim == 0 || len(f) != 3 || f[0] != r.addr {
		return false
	}
	since, err := strconv.ParseInt(f[1], 10, 64)
	return err == nil && time.Now().Unix()-since >= int64(lim)*60
}

// holdPick: 풀이 제출을 줄에 다시 넣은 차례(queueRank — 우선 → 제출 시각. 쌓임 차례는 반송·주차를 하므로 부르지 않는다: 풀이 제출을
// 주차·반송하면 안 된다)로 각 풀이 뒤의 같은 파일 제출을 고른다. 큐 이름 → 미룸, 차례를 못 읽으면 ok=false
func (m *M) holdPick(rs []*rstate) (map[string]holdRow, bool) {
	held := map[string]holdRow{}
	qs0 := m.qs
	isR := map[string]bool{}
	for _, r := range rs {
		isR[r.q] = true
		m.qs += "\n" + r.s + " " + r.q
		if rec := strings.TrimPrefix(r.rec, "-"); sha40.MatchString(rec) {
			m.qs += "\n" + rec + " refs/merge-queue-meta/" + r.name()
		}
	}
	q, ok := m.queueRank()
	m.qs = qs0
	if !ok {
		return nil, false // 차례를 모름 — 묶음 고르기도 이 바퀴를 쉰다(같은 정렬)
	}
	fetched := false
	B := m.holdBase(&fetched)
	for i, e := range q {
		if !isR[e[0]] {
			continue
		}
		var r *rstate
		for _, x := range rs {
			if x.q == e[0] {
				r = x
			}
		}
		cf := m.rfiles(r)
		if len(cf) == 0 {
			continue // 충돌 파일을 모름 — 지금처럼(미루지 않음)
		}
		for _, b := range q[i+1:] {
			n := strings.TrimPrefix(b[0], "refs/merge-queue/")
			if _, done := held[n]; done || isR[b[0]] || fileExists(m.mj+"/fail/"+n) {
				continue
			}
			hit := "고친 파일 모름 — 다음 바퀴에 다시 봄"
			if fs, ok := m.subFiles(B, b[1], &fetched); ok {
				var in []string
				for _, f := range fs {
					if slices.Contains(cf, f) {
						in = append(in, f)
					}
				}
				if len(in) == 0 {
					continue
				}
				hit = strings.Join(in, " ")
			}
			held[n] = holdRow{n: n, lane: qLane(n), s: b[1], by: r.name(), why: fmt.Sprintf("착지 미룸 — 병합 쪽 풀이 중인 %s의 충돌 파일(%s)을 고친다 · 그 풀이가 끝나면 차례대로", r.ln, bcut(160, flat(hit)))}
		}
	}
	m.holdRiders(q, qs0, isR, held)
	return held, true
}

// holdRiders: 미룬 제출 위에 쌓인 제출(제출 기록 stack=<미룬 레인>@<그 SHA>)도 함께 미룬다 — 선행만 줄에서 빼면 쌓임 차례(stackOrder)가
// 「선행 빠짐」으로 그 제출을 주차(refs/merge-parked)한다(감사 atpbwo1-a0yrwm 중간 1 — 쌓인 제출이 우선이 높아 정렬상 풀이 앞이어도).
// 쌓임이 이어지면 끝까지. 풀이 제출 자신 위에 쌓인 것은 쌓임 차례의 predBusy가 이미 기다리게 한다
func (m *M) holdRiders(q [][2]string, qs string, isR map[string]bool, held map[string]holdRow) {
	for grew := true; grew; {
		grew = false
		for _, b := range q {
			n := strings.TrimPrefix(b[0], "refs/merge-queue/")
			if _, done := held[n]; done || isR[b[0]] {
				continue
			}
			mt, ok := readMeta(refsha(qs, "refs/merge-queue-meta/"+n), b[1])
			if !ok || mt.pred == "" {
				continue
			}
			for _, h := range held {
				if h.lane == mt.pred && h.s == mt.pp {
					held[n] = holdRow{n: n, lane: qLane(n), s: b[1], by: h.by, why: "착지 미룸 — 선행 " + h.lane + "와 함께(" + strings.TrimPrefix(h.why, "착지 미룸 — ") + ")"}
					grew = true
					break
				}
			}
		}
	}
}

// holdBase: 뒤 제출의 갈래점을 잡을 지금 기준(이 바퀴 원격 목록) — 객체가 없으면 기준·큐를 한 번 받는다. 못 받으면 빈 값(풀이 기준으로)
func (m *M) holdBase(fetched *bool) string {
	B := refsha(m.qs, "refs/heads/"+m.base)
	if B == "" || m.haveCommit(B, fetched) {
		return B
	}
	return ""
}

// haveCommit: 커밋 객체가 클론에 있나 — 없으면 한 바퀴에 한 번 기준·큐를 받아 본다(미리 훑기·바퀴 본체와 같은 fetch)
func (m *M) haveCommit(s string, fetched *bool) bool {
	if runQ("cat-file", "-e", s+"^{commit}") == 0 {
		return true
	}
	if !*fetched {
		*fetched = true
		fetchr(true, "-q", "origin", "+refs/heads/"+m.base+":refs/remotes/origin/"+m.base, "+refs/merge-queue/*:refs/hc-merger/q/*")
	}
	return runQ("cat-file", "-e", s+"^{commit}") == 0
}

// rfiles: 풀이의 미룸 대상 파일 — 손잡이 merger_resolve_hold가 all(기본)이면 그 제출이 고친 파일 전부(못 보면 3자 합침 충돌 파일),
// conflict면 3자 합침 충돌 파일(없거나 못 보면 그 제출이 고친 파일 전부). 못 보면 nil
func (m *M) rfiles(r *rstate) []string {
	if m.resolveHoldMode() == "all" {
		if fs, ok := diffNames(r.B, r.s); ok && len(fs) > 0 {
			return fs
		}
		if fs, rc := gitx.MergeConflicts("", r.B, r.s); rc == 1 && len(fs) > 0 {
			return fs
		}
		return nil
	}
	if fs, rc := gitx.MergeConflicts("", r.B, r.s); rc == 1 && len(fs) > 0 {
		return fs
	}
	fs, _ := diffNames(r.B, r.s)
	return fs
}

// subFiles: 뒤 제출이 고친 파일(지금 기준 B — 빈 값이면 모름 — 과의 갈래점부터). ok=false면 모름
func (m *M) subFiles(B, s string, fetched *bool) ([]string, bool) {
	if B == "" || !m.haveCommit(s, fetched) {
		return nil, false
	}
	return diffNames(B, s)
}

// diffNames: 갈래점(a, b) → b가 고친 파일(-z — 이름 그대로)
func diffNames(a, b string) ([]string, bool) {
	o, rc := gitx.Out("", nil, "diff", "--name-only", "-z", "--no-renames", a+"..."+b)
	if rc != 0 {
		return nil, false
	}
	return gitx.SplitZ(o)
}

// holdNote: 장부를 이 바퀴 미룸으로 바꾸고, 새로 선 미룸·풀린 미룸을 한 줄씩 알린다(같으면 쓰지 않는다)
func (m *M) holdNote(held map[string]holdRow) {
	prev := m.holdRows()
	var sb strings.Builder
	var ns []string
	for n := range held {
		ns = append(ns, n)
	}
	slices.Sort(ns)
	for _, n := range ns {
		h := held[n]
		fmt.Fprintf(&sb, "%s\t%s\t%s\t%s\t%s\n", h.n, h.lane, h.s, h.by, flat(h.why))
		if p, ok := prev[n]; !ok || p.why != flat(h.why) {
			fmt.Printf("hc-lane merger: %s %s\n", h.lane, h.why)
		}
	}
	for n, p := range prev {
		if _, ok := held[n]; !ok {
			fmt.Printf("hc-lane merger: %s 착지 미룸 풂 — %s\n", p.lane, m.holdOff(p))
		}
	}
	if readS(m.mj+"/"+holdFile) == sb.String() {
		return
	}
	if sb.Len() == 0 {
		removeQuiet(m.mj + "/" + holdFile)
		return
	}
	if err := writeVia(m.mj+"/"+holdFile, sb.String()); err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 착지 미룸 장부를 쓰지 못했다(상태 한 장에 안 보일 뿐 — 미룸은 그대로): %v\n", err)
	}
}

// holdOff: 풀린 까닭
func (m *M) holdOff(p holdRow) string {
	r, ok := loadR(m.mj + "/resolve/" + p.by)
	switch {
	case !ok:
		return "그 풀이가 끝남"
	case m.rstuck(r):
		return fmt.Sprintf("풀이 에이전트가 %d분 넘게 멈춤(손잡이 resolve_stuck) — 풀이는 그대로", m.resolveStuck())
	case fileExists(m.mj + "/fail/" + r.name()):
		return "그 풀이가 반송 중"
	}
	return "줄에 없거나 충돌 파일과 겹치지 않음"
}

// holdRows: 장부(큐 이름 → 줄)
func (m *M) holdRows() map[string]holdRow {
	o := map[string]holdRow{}
	for _, l := range strings.Split(readS(m.mj+"/"+holdFile), "\n") {
		if f := strings.Split(l, "\t"); len(f) == 5 {
			o[f[0]] = holdRow{n: f[0], lane: f[1], s: f[2], by: f[3], why: f[4]}
		}
	}
	return o
}

// stHolds: 상태 한 장의 holds(레인 → 까닭) — 장부에서, 미루게 한 풀이가 아직 있는 줄만(바퀴가 일찍 끝나 장부가 한 바퀴 낡아도 끝난 풀이의
// 미룸은 보이지 않게). 없으면 nil
func (m *M) stHolds() map[string]string {
	var o map[string]string
	for _, h := range m.holdRows() {
		if _, ok := loadR(m.mj + "/resolve/" + h.by); !ok {
			continue
		}
		if o == nil {
			o = map[string]string{}
		}
		o[h.lane] = h.why
	}
	return o
}
