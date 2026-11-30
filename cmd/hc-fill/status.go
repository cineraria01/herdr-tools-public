package main

// status 명령(2026-11-22 go-lane-status — 사용자가 「어디까지 됐어?」를 열 번 넘게 물었고 지휘가 매번 ls·병합기 줄·사건을 따로 뒤졌다):
// 레인마다 한 줄 — 단계·기계·지난 시간·예상(근거와 함께). 읽기만 한다(잠금·상태 파일 쓰기 없음).
// 원격 조회는 프로젝트마다 git ls-remote 한 번(병합기 줄 refs/merge-queue/*와 착지 표식 refs/hc-landed/*를 함께), hc ls·hc machine ls 한 번씩.

import (
	"cmp"
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// stIn: 한 줄의 단계를 정하는 재료
type stIn struct {
	State  string  // 대기열 6칸(wait|up|sent)
	Mode   relMode // 14칸(rowMode)
	Lane   string  // 레인 이름(쌓아 띄움 덧말 — stack.go)
	Live   string  // 살아 있는 터미널 상태(없으면 빈 값), 기계가 연결 안 됨이면 "?"
	Last   Row     // last.tsv 줄(레인 상태 sha8 시각 한줄 …) — 없으면 nil
	Aud    string  // 자동 감사 비고(anote), 감사 대상이 아니면 빈 값
	Pos    int     // 병합기 줄 차례(1부터 — mqOrder) · 0 줄에 없음 · -1 줄을 못 읽음
	BySub  bool    // 그 차례가 병합기 기록 없이 제출 순(「· 제출 순」을 붙인다)
	Batch  string  // 병합기가 지금 도는 묶음의 구성원이면 그 덧말(mqBatch — 「묶음 검증 중 <기계> n분째」), 아니면 빈 값
	Pin    string  // 대기 줄: 묶인 기계(--only)가 모두 상한·멈춤이라 못 뜬 까닭(pinned.go), 아니면 빈 값
	Ovl    string  // 대기 줄: 겹침 비고(ovWaitNote — 「겹침 대기(…)」·「다음 차례(…)」), 아니면 빈 값
	Bg     bool    // 살아 있는 배경 셸을 기다림(hangBgWait)
	Land   string  // 착지(stEnd — 「<sha 8> <월-일 시:분>」, status_done.go), 아니면 빈 값
	Bnc    string  // 반송 뒤 글(stBounce — 「반송됨 → <줄>」 등, status_done.go), 아니면 빈 값
	BncEnd bool    // 그 반송이 끝난 줄(stBounce 셋째 값)
	Rev    string  // 꺼져 죽음·이어 띄움 덧말(rvNote, revive.go), 아니면 빈 값
	VWait  string  // 검증 부하 관문 기다림 덧말(stVWait — 「검증 대기(부하 x/코어 — n분째)」), 아니면 빈 값
}

// stStage0: 단계 한 마디(stStage가 「대기열이 제출함」을 덧붙인다 — autosubmit.go)
func stStage0(in stIn) string { t, _ := stStep(in); return t }

// stKind: 단계 종류(상태 한 장 lanes[].kind — 웹 상황판 흐름 칸이 글의 낱말로 가르지 않게 단계 글과 같은 자리 stStep에서 정한다)
func stKind(in stIn) string { _, k := stStep(in); return k }

// 단계 종류(docs/ops/state.md): 대기 · 작업 · 감사(완료 보고 뒤 판정까지) · 병합(제출 뒤) · 막힘 · 끝남(착지·반송 끝·끝남) · 모름(끊긴 기계)
const (
	kWait    = "wait"
	kWork    = "work"
	kAudit   = "audit"
	kMerge   = "merge"
	kBlocked = "blocked"
	kDone    = "done"
	kUnknown = "unknown"
)

// stStep: 단계 한 마디와 그 종류
func stStep(in stIn) (string, string) {
	switch in.State {
	case "wait":
		if in.Pin != "" { // 선행은 들어갔다 — 「선행 기다림」이 아니라 진짜 까닭(ht-advise-only-stuck)
			return "대기(묶인 기계 " + in.Pin + ")", kWait
		}
		if in.Mode == mBounced { // bounce.go
			return "반송됨 — 다시 띄움 대기", kWait
		}
		if in.Mode == mParked {
			return "대기(주차 — 선행 기다림)", kWait
		}
		if in.Ovl != "" {
			return "대기(" + in.Ovl + ")", kWait
		}
		return "대기", kWait
	case "sent":
		return "되돌려줌", kWait
	}
	ls, sha, msg := in.Last.F(lsState), in.Last.F(lsSHA), in.Last.F(lsMsg)
	bat := ""
	if in.BySub {
		bat = " · 제출 순"
	}
	if in.Batch != "" {
		bat += " · " + in.Batch
	}
	switch {
	case in.Pos == 1: // 우선·병합기 쉼은 안 보니 「지금 넣는 중」이라 하지 않는다(감사 낮음 1)
		return "제출됨(병합기 줄 맨 앞" + bat + ")", kMerge
	case in.Pos > 1:
		return fmt.Sprintf("제출됨(병합기 줄 %d번째%s)", in.Pos, bat), kMerge
	case in.Land != "": // 착지 표식이 사건보다 앞선다 — 대기열이 제출한 레인엔 착지 사건이 오지 않는다
		return "착지 " + in.Land, kDone
	case in.Bnc != "" && in.BncEnd:
		return in.Bnc, kDone
	case in.Bnc != "":
		return in.Bnc, kWait
	case ls == "착지":
		return "착지 " + sha, kDone
	case strings.HasPrefix(in.Rev, "꺼져 죽음"): // 터미널이 없어졌는데 끝 보고가 없다 — 「끝남」·마지막 보고로 묻히지 않게(revive.go)
		return in.Rev, kBlocked
	case ls == "막힘":
		return "막힘: " + dash(msg), kBlocked
	case ls == "제출" && in.Pos < 0:
		return "제출됨(병합기 줄 모름" + bat + ")", kMerge
	case ls == "제출":
		return "제출됨(줄에서 빠짐 — 결과 기다림)", kMerge
	case ls == "주차":
		return "주차", kWait
	case in.Aud != "" && in.Aud != "자동 감사(완료 기다림)" && in.Aud != "옛 감사 기록":
		return in.Aud, kAudit
	case ls == "완료":
		return "완료 " + sha, kAudit
	case strings.HasPrefix(in.Live, "?"):
		return "모름(" + in.Live[1:] + ")", kUnknown
	case in.Live != "" && in.Bg:
		return "배경 일 기다림(" + in.Live + ")", kWork
	case in.Live != "":
		return "작업 중(" + in.Live + ")", kWork
	}
	return "끝남", kDone
}

var mqNameRe = regexp.MustCompile(`^refs/merge-queue/([0-9]{10})-(.+)$`)
var landedRe = regexp.MustCompile(`^refs/hc-landed/[^/]+/([0-9]+)$`)

// stRemote: ls-remote 출력에서 병합기 줄(레인 이름, 제출 시각 순)과 그 제출 시각(초, 같은 차례)
// 병합기 차례(우선 반영)는 부르는 쪽이 mqOrder로 다시 세운다 — 이 순서는 기록이 없을 때만 쓴다
func stRemote(out string) (queue []string, sub []int64) {
	type q struct {
		name, lane string
		sub        int64
	}
	var qs []q
	for _, l := range lines(out) {
		f := fields(l)
		if len(f) != 2 {
			continue
		}
		if m := mqNameRe.FindStringSubmatch(f[1]); m != nil {
			s, _ := strconv.ParseInt(m[1], 10, 64) // 정규식이 숫자 10자리만 받는다
			qs = append(qs, q{f[1], m[2], s})
		}
	}
	sort.Slice(qs, func(i, j int) bool { return qs[i].name < qs[j].name })
	for _, x := range qs {
		queue, sub = append(queue, x.lane), append(sub, x.sub)
	}
	return queue, sub
}

// stLand: 병합기 일지의 착지 한 번 — 걸린 초(병합기가 그 일을 맡은 때 → 착지 끝), 묶음 크기
type stLand struct{ sec, n int64 }

// stRuns <일지 줄(hc-merger result.go jrec 12칸)> <keep(레인)>: 착지마다(후보 SHA로 묶음, 「이미 … 에 있음」 정리는 뺌 —
// opsstate.MergeJournal과 같은 셈) 걸린 시간과, 마지막 착지·돌려보냄의 끝(초). 맡은 때 = max(제출, 앞 착지·돌려보냄 끝) — 줄이 빈
// 시간과 앞 레인을 기다린 시간은 세지 않는다(2026-11-30 ht-alert-smalls — 착지 사이 간격으로 재서 「~2h20m」였는데 실제로는 15분 만에 착지)
func stRuns(ls []string, keep func(string) bool) (runs []stLand, last int64) {
	ts := func(s string) int64 {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return 0
		}
		return t.Unix()
	}
	seen := map[string]bool{}
	for _, l := range ls {
		c := strings.Split(l, "\t")
		if len(c) < 12 || !keep(c[2]) || (c[9] != "착지" && c[9] != "돌려보냄") {
			continue
		}
		end := ts(c[8])
		if end == 0 {
			continue
		}
		if c[9] == "착지" && !seen[c[10]] && !(strings.Contains(c[11], "이미 ") && strings.Contains(c[11], " 에 있음")) {
			seen[c[10]] = true
			st := ts(c[5]) // 묶음의 첫 줄 = 맨 앞 구성원(가장 이른 제출)
			if st == 0 {
				st = ts(c[7])
			}
			n, err := strconv.ParseInt(c[6], 10, 64)
			if err != nil || n < 1 {
				n = 1
			}
			runs = append(runs, stLand{max(0, end-max(st, last)), n})
		}
		last = max(last, end)
	}
	return runs, last
}

// stEstimate <줄 차례> <최근 착지(stRuns)> <맨 앞이 도는 중이면 지난 초, 아니면 0> <모르는 까닭>: (줄 차례 ÷ 한 번에 넣은 최대 개수,
// 올림) × 최근 착지 6번의 걸린 시간 중앙값(가끔 긴 착지에 덜 흔들리게) − 맨 앞 지난 시간(0 아래로 안 감). 일지를 못 읽었거나 착지가
// 3번이 안 되면 「모름(…)」
// ponytail: 묶음 크기는 최근 6번에서 본 최대 — 병합기 설정(HC_LANE_MERGER_BATCH)은 그 기계에 있어 읽지 않는다
func stEstimate(pos int, runs []stLand, ran int64, why string) string {
	switch {
	case pos < 1:
		return ""
	case why != "":
		return "모름(" + why + ")"
	case len(runs) < 3:
		return fmt.Sprintf("모름(병합기 일지의 착지 %d번 — 3번부터 셈)", len(runs))
	}
	if len(runs) > 6 {
		runs = runs[len(runs)-6:]
	}
	var secs []int64
	batch := int64(1)
	for _, r := range runs {
		secs, batch = append(secs, r.sec), max(batch, r.n)
	}
	sort.Slice(secs, func(i, j int) bool { return secs[i] < secs[j] })
	med := secs[len(secs)/2]
	rounds := (int64(pos) + batch - 1) / batch
	ago := ""
	if ran > 0 {
		ago = " − 맨 앞 지난 " + stDur(ran)
	}
	return fmt.Sprintf("~%s (줄 %d번째 → 착지 %d번 × 최근 착지 걸린 시간 중앙값 %s%s, 최근 착지 %d번·한 번에 최대 %d개)",
		stDur(max(0, rounds*med-ran)), pos, rounds, stDur(med), ago, len(runs), batch)
}

// stJournal: 이 기계 병합기 일지 줄(이 기계에 병합기 프로젝트가 없으면 읽지 않음), 프로젝트 → 그 프로젝트 레인만 고르는 함수(이 기계
// 병합기 프로젝트가 둘 이상일 때만 대기열 줄의 레인 → 프로젝트로 가름 — stateMergeJournal과 같은 셈), 못 읽은 까닭
func stJournal(mr map[string]maRow, rows []Row) (ls []string, keep func(p string) func(string) bool, bad string) {
	local := 0
	for _, x := range mr {
		if x.M == LOCAL {
			local++
		}
	}
	proj := map[string]string{}
	for _, r := range rows {
		proj[r.F(qName)] = r.F(qProj)
	}
	keep = func(p string) func(string) bool {
		if local < 2 {
			return func(string) bool { return true }
		}
		return func(l string) bool { return proj[l] == p }
	}
	if local == 0 {
		return nil, keep, ""
	}
	b, err := os.ReadFile(stateDir() + "/hc-lane/merger-journal.tsv")
	switch {
	case os.IsNotExist(err):
		return nil, keep, "이 기계 병합기 일지 없음"
	case err != nil:
		return nil, keep, "이 기계 병합기 일지 못 읽음"
	}
	return lines(string(b)), keep, ""
}

// stDur: 초 → 「1h05m」·「12m」
func stDur(s int64) string {
	if s < 0 {
		s = 0
	}
	m := (s + 30) / 60
	if m >= 60 {
		return fmt.Sprintf("%dh%02dm", m/60, m%60)
	}
	return fmt.Sprintf("%dm", m)
}

// stAge <대기열 10칸(이 기계 분)>: 넣은 뒤 지난 시간. 못 읽으면 -
func stAge(added string, now time.Time) string {
	t, err := time.ParseInLocation("2006-01-02T15:04", added, time.Local)
	if err != nil {
		return "-"
	}
	return stDur(int64(now.Sub(t).Seconds()))
}

// stLive: 떠 있는 레인의 터미널 상태(주소·이름이 함께 맞을 때만). 빈 값 = 목록에 없음(끝남), 「?까닭」 = 모름 —
// hc ls를 못 읽음(ls는 여기서 멈춘다), 그 기계가 연결 안 됨, 연결을 모르는데 원격 레인이 목록에 없음(ls와 같은 글)
func stLive(terms []lsTerm, termsOK bool, conn []string, connKnown bool, addr, name string) string {
	m := LOCAL
	if i := strings.IndexByte(addr, '/'); i >= 0 {
		m = addr[:i]
	}
	switch {
	case !termsOK:
		return "?hc ls 못 읽음"
	case connKnown && m != LOCAL && !has(conn, m):
		return "?연결 안 됨"
	}
	for _, t := range terms {
		if t.Addr == addr && t.Name == name {
			return t.Status
		}
	}
	if !connKnown && m != LOCAL {
		return "?연결 확인 못 함"
	}
	return ""
}

// vwFresh: 꼬리표 verify_wait의 잰 때가 이만큼 안일 때만 보인다 — 관문은 15초마다 고쳐 달고 끝나면 떼니, 죽어 남은 꼬리표·두 기계 시계
// 틀림(몇십 초)을 넘는 묵은 값은 지금 일이 아니다
const vwFresh = 180

// vwText: 꼬리표 verify_wait 「<기다림 시작>:<잰 때>:<1분 부하>:<코어>」(유닉스 초 — hc-lane verify-gate, docs/hc-lane/verify-load-gate.md)
// → 「검증 대기(부하 x/코어 — n분째)」. 없음·꼴 틀림·묵음이면 빈 값
func vwText(v string, now time.Time) string {
	f := strings.Split(v, ":")
	if len(f) != 4 {
		return ""
	}
	t0, e1 := strconv.ParseInt(f[0], 10, 64)
	at, e2 := strconv.ParseInt(f[1], 10, 64)
	l, e3 := strconv.ParseFloat(f[2], 64)
	c, e4 := strconv.Atoi(f[3])
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || c <= 0 || l < 0 || now.Unix()-at > vwFresh {
		return ""
	}
	return fmt.Sprintf("검증 대기(부하 %.1f/%d코어 — %d분째)", l, c, max(0, now.Unix()-t0)/60)
}

// stVWait: 떠 있는 레인 터미널(주소·이름이 함께 맞을 때)이 검증 부하 관문에서 기다리면 그 글(vwText), 아니면 빈 값. 꼬리표는 hc get으로 읽는다 —
// hc ls는 원격 터미널의 꼬리표를 싣지 않는다(한 번에 십수 ms). 관문은 레인 터미널($HC_TERMINAL_ID)에 다니 대기열이 대신 돌린 착지도 같다
func stVWait(addr, name, live string, now time.Time) string {
	if live == "" || strings.HasPrefix(live, "?") {
		return ""
	}
	g, found, err := hcGet(addr)
	if err != nil || !found || g.Name != name {
		return ""
	}
	return vwText(g.Labels["verify_wait"], now)
}

// stPad: 화면 폭으로 채움(ls의 padB는 셸 printf처럼 바이트라 한글 칸이 어긋난다 — status는 Go 판만이라 맞출 셸 출력이 없다)
// ponytail: U+1100 이상은 두 칸으로 셈(한글·한자 기준). 「—」 같은 좁은 기호도 두 칸으로 쳐 한 칸 남을 수 있다
func stPad(s string, n int) string {
	w := 0
	for _, r := range s {
		if w++; r >= 0x1100 {
			w++
		}
	}
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

func stLine(c ...string) string {
	return strings.TrimRight(stPad(c[0], 24)+" "+stPad(c[1], 12)+" "+stPad(c[2], 8)+" "+stPad(c[3], 36)+" "+c[4], " ")
}

func init() { register("status", statusCmd) }

// status [--owner <주인>|--mine] [--all] — 기본은 끝난 지 state_done분 넘은 줄(착지·되돌려줌)을 빼고 개수 한 줄(status_done.go)
func statusCmd(args []string) {
	owner, all := "", false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--all" && !all:
			all = true
		case a == "--owner" && owner == "" && i+1 < len(args) && args[i+1] != "":
			i++
			owner = args[i]
		case a == "--mine" && owner == "":
			if owner = os.Getenv("HC_TERMINAL_ID"); owner == "" {
				die("--mine: 이 터미널 주소($HC_TERMINAL_ID)가 없다 — --owner <주소>로")
			}
		default:
			usage()
		}
	}
	var rows []Row
	for _, l := range readLines(Q) {
		f := Row(lsSplit(l, qNF))
		if strings.HasPrefix(f.F(qAudit), "audit=") || (owner != "" && f.F(qOwner) != owner) {
			continue // 감사 줄은 그 레인 줄의 단계로 보인다
		}
		rows = append(rows, f)
	}
	fmt.Println(stLine("레인", "기계", "넣은 뒤", "단계", "예상·근거"))
	if len(rows) == 0 { // 병합기 한 줄(maPrint, mergeralive.go)·바퀴 계측 줄(statusTick)은 표 끝에 — 줄이 없어도
		maPrint()
		statusTick()
		exit(0)
	}
	// 터미널·연결은 한 번씩. 못 읽으면 살아 있음을 모르는 채로(끝남이 아니라 모름)
	var terms []lsTerm
	termsOK := false
	if out, rc := run("hc", "ls", "--json"); rc == 0 && sub(out) != "" { // 빈 응답은 빈 목록이 아니다(ls와 같음)
		terms, termsOK = lsTerms(sub(out))
	}
	var conn []string
	connKnown := false
	if raw, rc := run("hc", "machine", "ls", "--json"); rc == 0 {
		conn, connKnown = jsonList(raw, "machines", "name", isConnected)
	}
	// 병합기 줄·착지 표식: 떠 있는 줄이 있는 프로젝트마다 ls-remote 한 번
	type rem struct {
		ok     bool
		queue  []string          // 줄 차례(mqOrder)
		bySub  bool              // 병합기 기록이 없어 차례가 제출 순
		subs   []int64           // queue마다 제출 초
		marks  map[string]stMark // 레인마다 가장 늦은 착지 표식(stMarks — 끝난 줄 가리기)
		failed map[string]int64  // 레인마다 가장 늦은 반송 참조의 초(stFailed — 반송 뒤 끝남)
		bat    map[string]string // 도는 묶음의 구성원 → 덧말(이 기계 병합기 기록 — mqBatch)
		runs   []stLand          // 이 기계 병합기 일지의 착지(stRuns — 예상), estWhy가 있으면 모름
		ran    int64             // 맨 앞이 도는 묶음이면 맡은 뒤 지난 초
		estWhy string
	}
	rems := map[string]*rem{}
	mr := maLoad()
	jl, jkeep, jbad := stJournal(mr, rows)
	for _, r := range rows {
		p := r.F(qProj)
		if r.F(qState) != "up" || rems[p] != nil {
			continue
		}
		x := &rem{bat: mqBatch(mr[p], time.Now())}
		rems[p] = x
		if repo := repoOf(p, LOCAL); repo != "" {
			if out, rc := run("git", "-C", repo, "ls-remote", "origin", "refs/merge-queue/*", "refs/hc-landed/*", "refs/merge-failed/*"); rc == 0 {
				x.ok = true
				q, subs := stRemote(out)
				x.queue, x.bySub = mqOrder(q, mr[p]) // 차례는 병합기 기록(state와 한 곳) — 제출 초는 레인으로 다시 맞춘다
				for _, l := range x.queue {
					x.subs = append(x.subs, subs[slices.Index(q, l)])
				}
				x.marks, x.failed = stMarks(out), stFailed(out)
			}
		}
		var last int64
		switch m := mr[p].M; {
		case m != LOCAL:
			x.estWhy = "병합기 일지가 " + cmp.Or(dash0(m), "모르는 기계") + "에 있음"
		case jbad != "":
			x.estWhy = jbad
		default:
			x.runs, last = stRuns(jl, jkeep(p))
		}
		if len(x.queue) > 0 && x.bat[x.queue[0]] != "" {
			x.ran = max(0, time.Now().Unix()-max(x.subs[0], last))
		}
	}
	now := time.Now()
	led := stLedTimes()
	doneMin, hidden := knobInt("state_done"), 0
	// show: 끝난 줄(end 초 — 0은 모름)은 넣은 뒤를 끝난 때까지, 오래 끝났으면 기본 표에서 뺀다(살아 있거나 모르는 터미널은 안 뺌 —
	// opsstate.Finished와 같다)
	show := func(r Row, done bool, end int64, live, stage, est string) {
		if done && !all && live == "" && stOld(end, r.F(qAdded), doneMin, now) {
			hidden++
			return
		}
		t := now
		if end > 0 {
			t = time.Unix(end, 0)
		}
		fmt.Println(stLine(r.F(qName), dash(r.F(qMach)), stAge(r.F(qAdded), t), stage, est))
	}
	ovs, rvl, rld := readRows(DATA+"/overlap.tsv"), readRows(rvFile()), readRows(DATA+"/reland.tsv")
	for _, r := range rows {
		name, addr := r.F(qName), r.F(qAddr)
		in := stIn{State: r.F(qState), Mode: rowMode(r), Lane: name, Last: lsFirst(DATA+"/last.tsv", name)}
		if in.State == "wait" {
			in.Pin, _ = pinOf(name, r.F(qRID))
			in.Ovl = ovWaitNote(name, ovs)
		}
		if in.State == "up" {
			in.Live = stLive(terms, termsOK, conn, connKnown, addr, name)
			in.Bg, in.VWait = hangBgWait(name, addr), stVWait(addr, name, in.Live, now)
			if r.F(qAudit) == "auto" {
				in.Aud = anote(name)
			}
			x := rems[r.F(qProj)]
			in.Batch = x.bat[name]
			if !x.ok {
				in.Pos = -1
			}
			for i, l := range x.queue {
				if l == name {
					in.Pos, in.BySub = i+1, x.bySub
					break
				}
			}
			var end int64
			done := false
			if in.Land, end = stEnd(r, in.Pos, x.marks); in.Land != "" {
				done = true
			} else {
				in.Bnc, end, done = stBounce(r, in.Pos, rld, x.failed, in.Last, in.Live, stSee{Marks: x.marks, Alive: func(a, n string) string {
					return stLive(terms, termsOK, conn, connKnown, a, n)
				}})
				in.BncEnd = done
			}
			in.Rev = rvNote(rvl, r, in.Live)
			stage := stStage(in)
			if strings.HasPrefix(in.Rev, "이어 띄움") {
				stage += " · " + in.Rev
			}
			if pr, _ := prOf(name); pr != "" { // PR 거울(pr.go) — PR이 없으면 줄이 전과 같다
				stage += " · " + pr
			}
			if h := prHumanNote(name); h != "" { // 사람 리뷰(prhuman.go) — 꺼져 있으면 줄이 전과 같다
				stage += " · " + h
			}
			show(r, done, end, in.Live, stage, stEstimate(in.Pos, x.runs, x.ran, x.estWhy))
			continue
		}
		stage := stStage(in)
		if w := rejWhy(name, r.F(qRID)); in.State == "wait" && w != "" {
			stage = "띄우기 거절 — " + w
		}
		if l, why := laneWeight(r); in.State == "wait" && (l || r.F(qWeight) == "normal") { // 무게(weight.go) — 추정 보통은 지금 줄 그대로
			stage += " · " + why
		}
		var end int64
		if in.State == "sent" {
			end = stSentAt(r, led)
		}
		show(r, in.State == "sent", end, "", stage, "")
	}
	if hidden > 0 {
		fmt.Printf("끝난 레인 %d개 숨김(--all로 모두)\n", hidden)
	}
	maPrint()
	statusTick()
	exit(0)
}

// statusTick: 표 끝에 바퀴 계측 한 줄(tick.go — 지휘가 바퀴가 느려진 것을 바로 본다). 기록이 없으면 찍지 않는다
// 그 앞에 기계마다 한 줄(fill-load-steer — 부하·자리·실행 중 조정·안 띄운 까닭, 바퀴 기록 load.tsv가 있을 때)
func statusTick() {
	for _, l := range machineLines(false) {
		fmt.Println("기계 " + l)
	}
	if s := tickStatus(); s != "" {
		fmt.Println(s)
	}
	msgs, _, _ := onlandSyntax() // 착지 뒤 명령 구문 오류(onland_syntax.go)
	for _, m := range msgs {
		fmt.Println(m)
	}
}
