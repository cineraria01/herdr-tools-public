package main

// 병합기 일지의 검증 길(merger-journal-why, 2026-11-24): 착지·반송 줄의 까닭 칸 끝에 「, 미리 검증한 판 그대로 착지(검증 통과 <아이디 8> ·
// <기계>)」(mergerstate.PreVerifiedTag — 2026-12-01 ht-land-fail-logs 전 글은 「, 검증 건너뜀(추측 …)」, 읽는 쪽은 둘 다 센다) 또는
// 「, 직접 검증(<까닭>)」을 붙인다(칸 수는 그대로). 까닭은 spec()이 맨 앞 무리를 보고 정하고(추측 없음 · 맡길 한가한 기계 없음 · 묶음 · 기준
// 움직임 · 추측 실패 · 맨 앞 기다림 상한 · 모름 — 묶음·기준 움직임은 맨 앞을 맡기지 않을 때만), 맨 앞을 맡겨 기다린 바퀴는 「추측 기다림」 줄에 「검증 맡김(<기계>) <초>초」·「바쁨으로 다시 고름(<기계>→<기계>)」
// (jround.go specWaitLine), 맨 앞 추측이 통과했으면 착지 로그로 마저 가른다(검증 스크립트의 「건너뜀 검증」 줄 → 건너뜀, 착지의 「rebase한
// 트리가 다르다」 → 기준 움직임, 그 밖 → 모름). 요약은 hc-lane merger --why [N].

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/mergerstate"
	"herdr-tools/internal/opsstate"
)

// vwhy: 이번 착지의 검증 길. why가 비면 모름(일지에 붙이지 않는다). id가 있으면 맨 앞 추측이 통과(착지 로그로 마저 가른다),
// at은 그 추측을 띄운 시각(0 = 모름 — 제출 전·뒤를 가르지 않는다, preWhen)
type vwhy struct {
	why, id, mach string
	at            int64
	noSkip        bool // 열쇠 모드 없는(NoKey) 추측 통과 — 착지가 검증을 건너뛰지 못해 병합기 로컬 대신 워커로 분산
}

// preWhen: 통과한 맨 앞 추측을 띄운 때가 착지 무리의 마지막 제출보다 앞이면 mergerstate.PreBefore(미리 줄 — 완료 보고 뒤 감사 동안 띄운
// 미리 검증의 적중), 같거나 뒤면 PreAfter(제출 뒤 추측 검증), 띄운 시각·제출 시각을 모르면 ""(가름 없음 — ht-smalls-1201 5).
// 제출 시각은 제출 기록 커밋(refs/merge-queue-meta — 레인 제출 때 지음, requeue는 그 커밋을 그대로 옮긴다)의 커밋 시각이다. 큐 이름의 초는
// 다시 지은 이름(requeue·restack·prhold)이면 다시 넣은 때라 제출 뒤 추측을 「제출 전」으로 셌다(2026-12-03 감사 atpcpv1 낮음 2) — 기록 없는
// 손 제출만 이름으로 본다
func (m *M) preWhen() string {
	var last int64
	for _, e := range m.b {
		s, ok := subAt(e)
		if !ok {
			return ""
		}
		last = max(last, s)
	}
	switch {
	case m.vw.at <= 0 || last == 0:
		return ""
	case m.vw.at < last:
		return mergerstate.PreBefore
	}
	return mergerstate.PreAfter
}

// subAt: 제출 하나의 제출 시각(UTC 초) — 제출 기록 커밋의 커밋 시각, 기록이 없으면(손 제출) 큐 이름 <UTC초>-<레인>. 못 읽으면 ok=false
func subAt(e entry) (int64, bool) {
	if e.m != "" && e.m != "-" {
		ct, rc := outQ("show", "-s", "--format=%ct", e.m)
		s, err := strconv.ParseInt(ct, 10, 64)
		return s, rc == 0 && err == nil && s > 0
	}
	n := strings.TrimPrefix(e.q, "refs/merge-queue/")
	if qLane(n) == "" {
		return 0, false
	}
	s, err := strconv.ParseInt(n[:10], 10, 64)
	return s, err == nil
}

// whyNoIdle: 직접 검증 까닭 「맡길 한가한 기계 없음」. 일지에는 「<이것>: <갈래별 수>」로 적고(frontWhyTally) 요약은 「: 」 앞으로 묶는다
const whyNoIdle = "맡길 한가한 기계 없음"

// frontWhyTally <frontWhy의 까닭>: 맡길 한가한 기계가 없었으면 이 바퀴 후보의 갈래별 수를 붙인다(verifierpick.go pickTally — 이 바퀴
// 맥락은 landFirst가 남긴 m.pc·m.pbusy). 한 낱말이 못 잼·격리·하나만 검증 중을 가렸다(ht-merge-time-words — 조사 S-6). 까닭 글에는 괄호를
// 넣지 않는다(whySummary가 첫 「)」에서 자른다)
func (m *M) frontWhyTally(why string) string {
	if why != whyNoIdle || m.pc == nil {
		return why
	}
	return why + ": " + m.pickTally(m.pc, m.pbusy, nil, "", nil)
}

// frontWhy: 맨 앞 무리를 병합기가 직접 검증하는(손잡이 front_local 0이면 기다리는) 까닭. rows = 이번 바퀴에 읽은 추측 전부(옛 기준의 같은
// 무리를 찾는다), over = 맨 앞 기다림 상한을 넘김, disp = 맨 앞도 검증 기계에 맡김(merger-verify-dispatch — 그러면 줄이 없다는 것은 빈
// 검증 기계가 없었다는 뜻이다)
func frontWhy(st []specStep, rows []specRow, over, disp bool) string {
	if over {
		return "맨 앞 기다림 상한"
	}
	if len(st) == 0 {
		return "모름"
	}
	f := st[0]
	if f.row == nil && disp || f.row != nil && f.row.state == specBusyX {
		return whyNoIdle // 한가한 검증 기계가 없었거나, 맡긴 기계들이 바빠 다시 고를 기계가 없음(verifierpick.go)
	}
	// 「모름」을 까닭별로(ht-spec-overrun — 한 저장소의 직접 검증 15번 가운데 7번이 까닭 모름이었다). 까닭 글에 괄호를 넣지 않는다(whySummary가
	// 첫 「)」에서 자른다)
	if r := f.row; r != nil && r.machine != "-" { // 검증 기계에 띄운 추측
		if r.state == specFail {
			return "추측 실패"
		}
		return lostWhy(r) // 시간 넘김·안 뜸(통과·도는 중은 여기 안 온다)
	}
	if r := f.row; r != nil && r.state == specConflict {
		return "추측 충돌" // 부모 위에 못 얹음·병합 커밋
	}
	if r := f.row; r != nil && disp {
		return lostWhy(r) // 맡겼는데 못 띄움·준비 실패(state=lost, 기계 -)
	}
	if len(f.g.shas) > 1 {
		return "묶음"
	}
	for _, r := range rows {
		if r.group == f.g.key && r.parent != f.parent && r.machine != "-" {
			return "기준 움직임"
		}
	}
	return "추측 없음"
}

// missNote: 검증 길 까닭이 맨 앞 추측 실패(내장 착지 길 「추측 실패」·착지 스크립트 길 「옆으로 뺌」 — 두 길 모두 여기서 정한다)면 그
// 추측의 실패 기록(spec-fail 참조)에서 첫 실패 시험을 읽어 일지 「추측 실패 기록」 줄로 맨 앞 구성원마다 한 번(추측 아이디마다 —
// <일지 폴더>/missnote). 일지 요약의 SpecMiss가 착지 줄과 큐 이름으로 잇는다(mergerstate.SpecMissOf — advise merge-spec-miss)
func (m *M) missNote(c *specCtx, st []specStep) {
	if m.sided {
		m.vw.why = "옆으로 뺌"
	}
	if m.vw.why != "추측 실패" && m.vw.why != "옆으로 뺌" || len(st) == 0 || len(m.b) == 0 {
		return
	}
	r := st[0].row
	if r == nil || r.commit == "" || r.state != specFail {
		return
	}
	p := m.mj + "/missnote"
	if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) == r.id {
		return
	}
	mach, test := r.machine, ""
	kv, t, read := m.specFailRec(c, r.id) // 못 읽으면 「첫 실패 모름(기록 못 읽음)」 — 그래도 적는다(이 착지가 추측 실패였다는 것은 안다)
	if read {
		mach, test = cmp.Or(kv["machine"], mach), flat(t)
		if test != "" && kv["test"] != "1" { // 시험 줄이 아닌 본문(검사 스크립트 AssertionError — specverify note)
			test = "검사 스크립트 " + test
		}
	}
	now := time.Now().Unix()
	m.jmembers(m.b, mergerstate.SpecMissTag, mergerstate.SpecMissLine(first8(r.id), mach, test, read), "", now, now)
	if err := writeVia(p, r.id+"\n"); err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 추측 실패 기록 표식을 적지 못했다(다음 바퀴에 일지 줄이 또 나온다): %v\n", err)
	}
}

// lostWhy: 모름인 추측의 까닭 「추측 <시간 넘김|안 뜸|못 띄움|준비 실패>」, 모르면 「모름」
func lostWhy(r *specRow) string {
	if r.lost == "" {
		return "모름"
	}
	return "추측 " + r.lost
}

// narrowRe: 착지 스크립트의 가장 좁은 검증 줄(착지 스크립트 저장소의 꼴 「  기준: 추측 통과 트리 <12자> 이후 <N>개」 — 병합기가 넘긴 통과 트리 이후 바뀐 파일만)
var narrowRe = regexp.MustCompile(`^\s*기준: 추측 통과 트리 [0-9a-f]+ 이후 ([0-9]+)개`)

// vtag: 일지 까닭 칸에 붙일 글(앞 「, 」 포함). 검증 길을 모르면 빈 값
func (m *M) vtag() string {
	switch {
	case m.vw.why == "":
		return ""
	case m.vw.id == "" || m.vw.noSkip:
		return ", 직접 검증(" + m.vw.why + ")"
	}
	b, err := os.ReadFile(m.lgf)
	if err != nil {
		return ", 직접 검증(모름)"
	}
	why := "모름" // 건너뜀 줄이 끝내 없을 때 — 착지가 기록을 넘겼는데 안 건너뜀 · 기록 없음(ht-merger-pick-one — 11-30 「모름」 7번은 모두 앞 것)
	for _, l := range strings.Split(string(b), "\n") {
		switch {
		// 검증 스크립트가 건너뛴 표시 줄 — 계약 꼴 「건너뜀 검증」과 Go 검증 판의 「▸ 건너뜀 — 검증 기록」(docs/hc-lane/merger-spec-verify.md)
		case strings.HasPrefix(l, "건너뜀 검증"), strings.HasPrefix(l, "▸ 건너뜀 — 검증 기록"):
			return fmt.Sprintf("%s%s검증 통과 %s · %s)", mergerstate.PreVerifiedTag, m.preWhen(), m.vw.id, m.vw.mach)
		case strings.HasPrefix(l, "hc-lane land: 추측 트리(") && strings.Contains(l, "rebase한 트리가 다르다"):
			return ", 직접 검증(기준 움직임)"
		case strings.HasPrefix(l, "hc-lane land: 이 트리는 이미 검증 통과(") && strings.Contains(l, "HERDR_VERIFIED_TREE"):
			why = "추측 통과 — 검증 스크립트가 건너뛰지 않음"
		case strings.HasPrefix(l, "hc-lane land: 추측 트리 ") && strings.Contains(l, "의 검증 기록이 없다"):
			why = "추측 기록 없음"
		}
		// 착지 스크립트 저장소의 빠른 길 — 통과 트리 이후 0개면 건너뜀, 아니면 그만큼 좁힌 검증(ht-spec-overrun — 늘 「모름」이었다)
		if g := narrowRe.FindStringSubmatch(l); g != nil {
			if g[1] == "0" {
				return fmt.Sprintf("%s%s검증 통과 %s · %s · 착지 스크립트 0개)", mergerstate.PreVerifiedTag, m.preWhen(), m.vw.id, m.vw.mach)
			}
			return ", 직접 검증(추측 통과 뒤 바뀐 파일 " + g[1] + "개)" // 파일 수 — 묶음은 그 파일로 가린 만큼만 돈다
		}
	}
	return ", 직접 검증(" + why + ")"
}

// whyN: 일지 요약의 최근 착지 수(기본 20 — hc-fill state 병합 줄과 같은 수). hc-fill merger why [N]이 환경 HC_MERGER_HIST_N으로 준다
const whyN = 20

// whyMain: hc-lane merger --why [N] — 설정의 병합기마다 그 병합기 기록 한 장의 일지 요약(hc-fill merger why — 병합기가 어느 기계든
// hc-merger --state 한 길, ht-merger-record-one). 옛 판은 이 기계 일지를 읽어, 병합기가 다른 기계면 묵은 숫자를 경고 없이 냈다
func whyMain(a []string) int {
	if len(a) > 1 {
		fmt.Fprintln(os.Stderr, "사용법: hc-lane merger --why [<최근 착지 수>]")
		return 2
	}
	if len(a) == 1 {
		if v, err := strconv.Atoi(a[0]); err != nil || v < 1 {
			fmt.Fprintf(os.Stderr, "hc-lane merger: --why 의 수가 이상하다: %s\n", a[0])
			return 2
		}
	}
	execFill("merger --why", append([]string{"merger", "why"}, a...))
	return 1
}

// histOf <이 병합기 일지 줄> <N>: 병합기 기록의 일지 요약 — --why 한 줄(whySummary·landOnSum), 최근 N번 착지·건너뜀·맡김 수와 마지막
// 착지 시간(opsstate.MergeJournal — hc-fill state 병합 줄과 같은 셈), 최근 착지 걸린 시간(mergerstate.Runs), 마지막 줄 시각
func histOf(ls []string, n int) *mergerstate.Hist {
	f := opsstate.MergeJournal(ls, n, func(string) bool { return true })
	runs, end := mergerstate.Runs(ls)
	if len(runs) > mergerstate.RunsKeep {
		runs = runs[len(runs)-mergerstate.RunsKeep:]
	}
	h := &mergerstate.Hist{N: n, Why: whySummary(ls, n) + landOnSum(ls, n), Lands: f.Lands, Skipped: f.Skipped, Delegated: f.Delegated,
		VerifyS: f.VerifyS, Runs: runs, RunEnd: end, LandAt: landAt(ls), SpecMiss: mergerstate.SpecMissOf(ls)}
	if len(ls) > 0 {
		h.Last = mergerstate.LineAt(ls[len(ls)-1])
	}
	return h
}

// landAt <일지 줄>: 마지막 착지의 끝(유닉스 초, 없으면 0) — 돌려보냄·「이미 … 에 있음」 정리는 뺀다(mergerstate.Runs와 같은 셈). hc-fill
// status 병합기 줄이 「마지막 직접 검증 착지」 옆에 함께 보인다(ht-merge-time-words — 조사 S-5: 미리 검증 그대로 착지가 20번 이어져도 그 칸만
// 보여 마지막 착지가 40시간 전으로 읽혔다)
func landAt(ls []string) int64 {
	var last int64
	for _, l := range ls {
		c := strings.Split(l, "\t")
		if len(c) < 12 || c[9] != "착지" || strings.Contains(c[11], "이미 ") && strings.Contains(c[11], " 에 있음") {
			continue
		}
		if t, err := time.Parse(time.RFC3339, c[8]); err == nil {
			last = max(last, t.Unix())
		}
	}
	return last
}

// histFor <기록 폴더(실제 경로)> <클론> <N> <alone>: 이 기계 일지에서 그 병합기가 적은 줄(mergerstate.Mine — 클론 칸 없는 옛 줄은 후보
// SHA가 그 클론에 있는지로)로 일지 요약. 일지가 없으면 빈 요약(착지 0번), 못 읽으면 Err
func histFor(dir, clone string, n int, alone bool) *mergerstate.Hist {
	b, err := os.ReadFile(gEvdir + "/merger-journal.tsv")
	if err != nil && !os.IsNotExist(err) {
		return &mergerstate.Hist{N: n, Err: "병합기 일지 못 읽음: " + err.Error()}
	}
	var ls []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" {
			ls = append(ls, l)
		}
	}
	ls, old := mergerstate.Mine(ls, dir, alone, func(xs []string) map[string]bool { return inClone(clone, xs) })
	h := histOf(ls, n)
	h.Old = old
	return h
}

// inClone <클론> <SHA…>: 그 클론에 있는 커밋인가 — git cat-file --batch-check 한 번. 못 부르면 nil(모름)
func inClone(clone string, xs []string) map[string]bool {
	c := exec.Command("git", "-C", clone, "cat-file", "--batch-check=%(objectname) %(objecttype)")
	c.Stdin = strings.NewReader(strings.Join(xs, "\n") + "\n")
	out, err := c.Output()
	if err != nil {
		return nil
	}
	o := map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		if s, t, ok := strings.Cut(l, " "); ok && t == "commit" {
			o[s] = true
		}
	}
	return o
}

// histArgs: --state가 일지 요약에 쓰는 환경 — HC_MERGER_HIST_N(최근 착지 수, 기본 whyN), HC_MERGER_ALONE=1(이 기계 병합기가 이것
// 하나 — hc-fill이 설정 merger 줄로 정한다). 환경으로 받는 까닭: 옛 판 hc-merger --state는 인자가 하나가 아니면 실패한다(새 hc-fill ·
// 옛 hc-merger가 섞여도 기록은 읽히고 요약만 빠진다)
func histArgs() (n int, alone bool) {
	n = whyN
	if v, err := strconv.Atoi(os.Getenv("HC_MERGER_HIST_N")); err == nil && v > 0 {
		n = v
	}
	return n, os.Getenv("HC_MERGER_ALONE") == "1"
}

// landOnSum: 최근 N번의 착지 실행 기계(일지 「착지 실행」 줄 — landon.go) 「 · 착지 실행 워커 n번(<기계> k …) · 병합기 기계 j번 · 끊김 x번
// · 마지막 <기계>(<까닭>)」. 줄이 없으면 빈 값. 한 번의 결정 = 구성원마다 같은 줄(시작·까닭으로 하나)
func landOnSum(lines []string, n int) string {
	type dec struct{ t0, what string }
	var ds []dec
	seen := map[dec]bool{}
	for _, l := range lines {
		f := strings.Split(l, "\t")
		if len(f) < 12 || f[9] != jLandOn {
			continue
		}
		what, _, _ := strings.Cut(f[11], " — 구성원 ")
		if d := (dec{f[7], what}); !seen[d] {
			seen[d] = true
			ds = append(ds, d)
		}
	}
	if len(ds) == 0 {
		return ""
	}
	if len(ds) > n {
		ds = ds[len(ds)-n:]
	}
	per, order := map[string]int{}, []string{}
	local, lost, last := 0, 0, ""
	for _, d := range ds {
		mach, _, _ := strings.Cut(d.what, "(")
		switch {
		case strings.Contains(d.what, " 착지 실행 끊김("):
			lost++
			continue
		case strings.Contains(d.what, "("+localTag):
			local++
		default:
			if per[mach] == 0 {
				order = append(order, mach)
			}
			per[mach]++
		}
		last = d.what
	}
	var ps []string
	w := 0
	for _, m := range order {
		ps = append(ps, fmt.Sprintf("%s %d", m, per[m]))
		w += per[m]
	}
	o := fmt.Sprintf(" · 착지 실행 워커 %d번", w)
	if len(ps) > 0 {
		o += "(" + strings.Join(ps, " · ") + ")"
	}
	o += fmt.Sprintf(" · 병합기 기계 %d번", local)
	if lost > 0 {
		o += fmt.Sprintf(" · 끊김 %d번", lost)
	}
	if last != "" {
		o += " · 마지막 " + last
	}
	return o
}

// whySummary: 일지 줄 → 「최근 착지 N번: 미리 검증 그대로 k · 직접 검증 j(까닭별) · 까닭 없음 x · 착지 시간 중앙 — 미리 검증 그대로 · 직접」.
// 착지 한 번 = 「착지」 줄을 후보 SHA로 묶은 것(hc-lane stats와 같음, 「이미 … 에 있음」 정리는 뺌). 착지 시간 = 착지 시작 → 끝(검증 포함)
func whySummary(lines []string, n int) string {
	type land struct {
		why string
		sec int64
	}
	var ls []land
	seen := map[string]bool{}
	type wait struct{ t0, why string }
	var waits []wait // 검증 맡김이 적힌 추측 기다림(한 번의 기다림 = 구성원마다 같은 줄 — 시작·까닭으로 하나)
	wseen := map[wait]bool{}
	steady := map[string]int{} // 얼림·옆으로 뺌·미리 줄 끝냄(frontsteady.go) — 한 번 = 구성원마다 같은 줄, 시작·까닭으로 하나
	// 맡김·얼림은 최근 N번 착지 동안만
	from := opsstate.LandFrom(lines, n, func(string) bool { return true })
	for i, l := range lines {
		f := strings.Split(l, "\t")
		if i <= from && len(f) >= 12 && f[9] != "착지" {
			continue
		}
		if len(f) >= 12 && (f[9] == jFreeze || f[9] == jSide || f[9] == jPreKill) {
			if w := (wait{f[7], f[11]}); !wseen[w] {
				wseen[w] = true
				steady[f[9]]++
			}
			continue
		}
		if len(f) >= 12 && f[9] == jSpecWait && strings.Contains(f[11], ", 검증 맡김(") {
			if w := (wait{f[7], f[11]}); !wseen[w] {
				wseen[w] = true
				waits = append(waits, w)
			}
			continue
		}
		if len(f) < 12 || f[9] != "착지" || seen[f[10]] || strings.Contains(f[11], "이미 ") && strings.Contains(f[11], " 에 있음") {
			continue
		}
		seen[f[10]] = true
		sec := int64(-1)
		t0, e0 := time.Parse(time.RFC3339, f[7])
		t1, e1 := time.Parse(time.RFC3339, f[8])
		if e0 == nil && e1 == nil {
			sec = int64(t1.Sub(t0).Seconds())
		}
		ls = append(ls, land{f[11], sec})
	}
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	out := fmt.Sprintf("최근 착지 %d번", len(ls))
	if len(ls) == 0 {
		return out
	}
	skip, none := 0, 0
	direct, order := map[string]int{}, []string{}
	var ts, td []int64
	for _, x := range ls {
		if mergerstate.PreVerified(x.why) {
			skip++
			if x.sec >= 0 {
				ts = append(ts, x.sec)
			}
			continue
		}
		_, r, ok := strings.Cut(x.why, ", 직접 검증(")
		if !ok {
			none++
			continue
		}
		r, _, _ = strings.Cut(r, ")")
		r, _, _ = strings.Cut(r, ": ") // 까닭 뒤 덧말(맡길 한가한 기계 없음의 갈래별 수 — frontWhyTally)은 묶음 열쇠가 아니다
		if direct[r] == 0 {
			order = append(order, r)
		}
		direct[r]++
		if x.sec >= 0 {
			td = append(td, x.sec)
		}
	}
	var parts []string
	for _, r := range order {
		parts = append(parts, fmt.Sprintf("%s %d", r, direct[r]))
	}
	out += fmt.Sprintf(": 미리 검증 그대로 %d · 직접 검증 %d", skip, len(ls)-skip-none)
	if len(parts) > 0 {
		out += "(" + strings.Join(parts, " · ") + ")"
	}
	out += fmt.Sprintf(" · 까닭 없음 %d · 착지 시간 중앙 — 미리 검증 그대로 %s · 직접 %s", none, med(ts), med(td))
	// 검증 맡김·바쁨으로 다시 고름(merger-verifier-pick) — 최근 N번 착지 동안의 맡긴 기다림, 있을 때만 붙인다
	rn, gn, sn := 0, 0, 0
	for _, w := range waits {
		if strings.Contains(w.why, ", 바쁨으로 다시 고름(") {
			rn++
		}
		if strings.Contains(w.why, ", 병합 검증 자리(") {
			gn++
		}
		if strings.Contains(w.why, ", 나눔 ") {
			sn++
		}
	}
	if len(waits) > 0 {
		out += fmt.Sprintf(" · 검증 맡김 %d번(바쁨으로 다시 고름 %d", len(waits), rn)
		if gn > 0 { // 한가한 기계가 아니라 병합 검증 자리로 맡긴 것(ht-merger-gate-slot) — 있을 때만
			out += fmt.Sprintf(" · 병합 검증 자리 %d", gn)
		}
		if sn > 0 { // 맨 앞을 여러 기계에 나눠 돈 것(ht-merger-shards) — 있을 때만
			out += fmt.Sprintf(" · 나눔 %d", sn)
		}
		out += ")"
	}
	for _, k := range []string{jFreeze, jSide, jPreKill} { // 있을 때만(ht-merger-front-steady)
		if steady[k] > 0 {
			out += fmt.Sprintf(" · %s %d", k, steady[k])
		}
	}
	return out
}

// med: 아래 중앙값(짝수면 가운데 둘 중 작은 쪽), 없으면 -
func med(v []int64) string {
	if len(v) == 0 {
		return "-"
	}
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	return (time.Duration(v[(len(v)-1)/2]) * time.Second).String()
}
