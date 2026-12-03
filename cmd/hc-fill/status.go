package main

// status 명령(2026-11-22 go-lane-status — 사용자가 「어디까지 됐어?」를 열 번 넘게 물었고 지휘가 매번 ls·병합기 줄·사건을 따로 뒤졌다):
// 레인마다 한 줄 — 단계·기계·지난 시간·예상(근거와 함께). 읽기만 한다(잠금·상태 파일 쓰기 없음).
// 원격 조회는 프로젝트마다 git ls-remote 한 번(병합기 줄 refs/merge-queue/*와 착지 표식 refs/hc-landed/*를 함께), hc ls·hc machine ls 한 번씩.

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/mergerstate"
	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/rest"
)

// stIn: 한 줄의 단계를 정하는 재료
type stIn struct {
	State string   // 대기열 6칸(wait|up|sent)
	Mode  relMode  // 14칸(rowMode)
	Lane  string   // 레인 이름(쌓아 띄움 덧말 — stack.go)
	Live  string   // 살아 있는 터미널 상태(없으면 빈 값), 기계가 연결 안 됨이면 "?"
	Last  Row      // last.tsv 줄(레인 상태 sha8 시각 한줄 …) — 없으면 nil
	Aud   string   // 자동 감사 비고(anote), 감사 대상이 아니면 빈 값
	Pos   int      // 병합기 줄 차례(1부터 — mqOrder) · 0 줄에 없음 · -1 줄을 못 읽음
	BySub bool     // 그 차례가 병합기 기록 없이 제출 순(「· 제출 순」을 붙인다)
	Batch string   // 병합기가 지금 도는 묶음의 구성원이면 그 덧말(mqBatch — 「묶음 검증 중 <기계> k분째 · 맨 앞 n분째」 등), 아니면 빈 값
	Pin   string   // 대기 줄: 묶인 기계(--only)가 모두 상한·멈춤이라 못 뜬 까닭(pinned.go), 아니면 빈 값
	Ovl   string   // 대기 줄: 겹침 비고(ovWaitNote — 「겹침 대기(…)」·「다음 차례(…)」), 아니면 빈 값
	Rest  restV    // 턴 끝(Live done·idle) 터미널의 쉼 판정(restLast — 쉼 한 문, restdoor.go), 턴 중이면 0값
	End   rowEndV  // 줄의 끝 칸(rowEnd — rowend.go, 화면이 끝을 아는 유일한 곳), 없으면 빈 값
	Bnc   string   // 아직 열린 반송의 글(stBounce가 끝 아님으로 낸 글 — 「반송됨 — <줄> 가 다시 맞춤 중」 등, status_done.go), 아니면 빈 값
	Rev   string   // 꺼져 죽음·이어 띄움 덧말(rvNote, revive.go), 아니면 빈 값
	VWait string   // 검증 부하 관문 기다림 덧말(stVWait — 「검증 대기(부하 x/코어 — n분째)」), 아니면 빈 값
	BWhy  string   // 반송됨 대기 줄의 까닭(stBounceWhy — 「곧 다시 띄움(<까닭>)」), 모르면 빈 값
	Fix   string   // 지금 실행이 이 줄의 반송을 고치는 중이면 그 덧말(stFix — 「반송 고치는 중(…)」), 아니면 빈 값
	Ans   laneMove // 막힘·완료 단계 줄의 마지막 보고 뒤 사실(stAns — 손댈 것 adviseMoving·완료 뒤 멈춤과 같은 읽기 movedAfter), 안 읽었으면 빈 값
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
		if in.Mode == mBounced { // bounce.go — 대기열이 같은 이름으로 다시 띄울 차례(「끝남」·「이어 받은 줄 기록 없음」으로 읽혀 지휘가 이어받기 레인을 더 넣었다, 11-30)
			return stSoon(in.BWhy), kWait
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
	case in.End.Kind != "": // 줄의 끝 칸이 마지막 사건·터미널·연결보다 앞선다(rowend.go)
		return in.End.stage(in.Lane)
	case in.Bnc != "":
		return in.Bnc, kWait
	case ls == "착지": // 끝 칸이 아직 없다 — 바퀴가 이 줄 것인지(같은 이름 앞 줄의 착지일 수 있다) 판정하기 전이라 끝이 아니다
		return "착지 보고 " + sha + "(끝 확인 전)", kUnknown
	case strings.HasPrefix(in.Rev, "꺼져 죽음"): // 터미널이 없어졌는데 끝 보고가 없다 — 「끝남」·마지막 보고로 묻히지 않게(revive.go)
		return in.Rev, kBlocked
	case ls == "막힘" && in.Ans.Who != "" && in.Live == "working": // 막힘에 답이 갔다(ht-blocked-answered — 빨간 막힘이 몇 시간 남았다)
		return "작업 중 · " + in.Ans.text(), kWork
	case ls == "막힘" && in.Ans.Who != "" && (in.Live == "idle" || in.Live == "done"): // 레인이 아직 안 받음 — 사람이 볼 것이 남아 막힘 쪽
		return "턴 끝 · " + in.Ans.text() + " — 레인이 아직 안 움직임", kBlocked
	case ls == "완료" && in.Ans.moving(in.Live): // 완료 뒤 지휘 지시·깨움을 받고 다시 고침(ht-lane-moved — 상황판 흐름 칸 「작업 0」)
		return "작업 중 · " + in.Ans.text(), kWork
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
	case turnEnd(in.Live): // 턴 끝 — 쉼인지는 쉼 한 문(restdoor.go). 「작업 중(done)」이라 부르지 않는다(조사 S-1·S-7)
		switch in.Rest.State {
		case rest.Busy:
			return "배경 일 기다림(" + in.Live + " · " + in.Rest.Sig + ")", kWork
		case rest.Quiet: // 안 풀리는·오래 이어진 모름은 쉼으로 친다(restSettle) — 그 까닭을 덧붙인다
			return strings.TrimSuffix("턴 끝("+in.Live+") — 보고 없음 · "+in.Rest.Sig, " · "), kWork
		}
		return "턴 끝(" + in.Live + ") — " + rest.Why(in.Rest), kWork
	case in.Live != "":
		return "작업 중(" + in.Live + ")", kWork
	}
	// 터미널이 없는데 끝 칸이 없다 — 「끝남」은 끝 칸(rowend.go)만 말한다. 모름은 끝이 아니다(바퀴가 끝을 알면 끝 칸이 적혀 위 갈래로)
	return stNoTerm, kUnknown
}

// text: 답한 단계 글 — 막힘 「막힘에 <답한 쪽>(HH:MM)」, 완료 「지휘 답 뒤 다시 고침(HH:MM)」·「제출 충돌 풀이(HH:MM)」 등. 답 시각은 이
// 기계 시계(last.tsv 시각과 같은 꼴). 상태 한 장은 단계 글에 이것이 있으면 단계 나이를 답부터 센다
func (b laneMove) text() string {
	w := "막힘에 " + b.Who
	if b.Of == "완료" {
		switch b.Who {
		case lmCoord:
			w = "지휘 답 뒤 다시 고침"
		case lmAsub:
			w = "제출 충돌 풀이"
		default:
			w = b.Who + " 뒤 다시 고침"
		}
	}
	return w + "(" + b.At.Local().Format("15:04") + ")"
}

// stAns <재료> <줄> <cwd> <다시 맞춤 장부> <지금>: 막힘 단계 줄이나 완료 뒤 감사·착지를 기다리는 줄(터미널 있음)이면 마지막 보고 뒤 사실
// (movedAfter — 기준은 stRepAt)을 한 번 읽어 in.Ans에 — status·ls(stViews)와 상태 한 장(stateUpLane)이 같은 길.
// 막힘 줄을 읽었으면 참(손댈 것 Facts.Moving은 막힘 줄만)
func stAns(in *stIn, r Row, cwd string, led []Row, now time.Time) bool {
	t, k := stStep(*in)
	ls := in.Last.F(lsState)
	blk := strings.HasPrefix(t, "막힘: ")
	if !blk && (ls != "완료" || k != kAudit || in.Live == "" || strings.HasPrefix(in.Live, "?")) {
		return false
	}
	from, ok := stRepAt(in.Last, now)
	if !ok {
		return false
	}
	in.Ans = movedAfter(r, from, cwd, led)
	in.Ans.Of = ls
	return blk
}

// stRepAt <last.tsv 줄> <지금>: 마지막 보고 뒤를 세는 기준 초 — 9칸 사건 초(완료 뒤 멈춤의 완료 사건 초와 같은 기준 — 반송 막힘과 같은
// 분에 적힌 다시 맞춤 장부 줄도 답이다, 감사 atpclnw 중간 1). 그 칸 없는 옛 줄은 4칸 분의 다음 분부터(같은 분의 답은 놓쳐 지금처럼 낸다)
func stRepAt(x Row, now time.Time) (int64, bool) {
	if at := x.F(lsAt); isDigits(at) {
		return int64(atoi10(at)), true
	}
	a, ok := stateClockAge(x.F(lsWhen), now)
	return now.Unix() - int64(a) + 60, ok
}

// stNoTerm: 떠 있음 줄의 터미널이 없고 끝 칸도 없을 때의 글(status·state·ls가 같은 글)
const stNoTerm = "터미널 없음(끝 모름)"

// stSoonHead: 대기열이 같은 이름으로 다시 띄울 반송 줄의 글 머리(add --pr-of 알림이 이 글로 안다)
const stSoonHead = "반송됨 — 곧 다시 띄움"

// stSoon <까닭>: 「반송됨 — 곧 다시 띄움(<까닭>)」, 까닭을 모르면 괄호 없이
func stSoon(why string) string {
	if why == "" {
		return stSoonHead
	}
	return stSoonHead + "(" + why + ")"
}

var bnEvLine = regexp.MustCompile(`(?m)^- 병합기 사건: (.+)$`)

// stBounceWhy <레인>: 반송됨 대기 줄의 까닭 — 다음 띄우기에 붙일 절(bounceFile)의 병합기 사건 한 마디(bounceWhy), 다시 쌓기 절이면
// 「다시 쌓기」(restack.go), 절을 못 읽으면 빈 값
func stBounceWhy(lane string) string {
	s := bounceSec(lane)
	if m := bnEvLine.FindStringSubmatch(s); m != nil {
		return bounceWhy(m[1])
	}
	if strings.Contains(s, "## 다시 쌓기") {
		return "다시 쌓기 — 선행이 바뀜"
	}
	return ""
}

// stFix <줄> <다시 맞춤 장부>: 이 줄 접수 뒤 마지막 반송을 지금 실행이 고치는 중이면 「반송 고치는 중(refs/merge-failed/<n>)」 — 장부가
// 다시 띄움(같은 이름 새 실행)·보냄·기다림(원래 실행에 맡김)이고 끝나지 않았다(bnLast — 끝은 bounceEnd가 장부에 적는다). 아니면 빈 값
func stFix(r Row, led []Row) string {
	s, ok := sinceOf(r)
	if !ok {
		return ""
	}
	if b, ok := bnLast(bnLedger(led), r.F(qName), int64(num(s))); ok && (b.What == "다시 띄움" || b.What == "보냄" || b.What == "기다림") {
		return "반송 고치는 중(refs/merge-failed/" + b.N + ")"
	}
	return ""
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

// stEstimate <줄 차례> <최근 착지(병합기 기록의 일지 요약 runs — mergerstate.Runs)> <맨 앞이 도는 중이면 지난 초, 아니면 0> <모르는
// 까닭>: (줄 차례 ÷ 한 번에 넣은 최대 개수, 올림) × 최근 착지 6번의 걸린 시간 중앙값(가끔 긴 착지에 덜 흔들리게) − 맨 앞 지난 시간(0
// 아래로 안 감). 요약이 없거나 착지가 3번이 안 되면 「모름(…)」
// ponytail: 묶음 크기는 최근 6번에서 본 최대 — 병합기 설정(HC_LANE_MERGER_BATCH)은 그 기계에 있어 읽지 않는다
func stEstimate(pos int, runs []mergerstate.Run, ran int64, why string) string {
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
		secs, batch = append(secs, r.Sec), max(batch, r.N)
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
		f := splitRow(l) // 빈 칸을 건너뛰지 않는다(rowEndSet)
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
	now := time.Now()
	doneMin, hidden := knobInt("state_done"), 0
	for i, v := range stViews(rows, stReadSrc(), now) {
		r := rows[i]
		// 끝 칸이 적힌 줄(rowEnd — 끝난 줄은 넣은 뒤를 끝난 때까지)이 끝난 지 state_done분 넘었으면 기본 표에서 뺀다. 터미널이 살아 있으면
		// (정리 중) 안 빼고, 연결을 모르는 것은 끝 칸이 이기니 뺀다(opsstate.Finished와 같다)
		if v.End.Done() && !all && (v.Live == "" || strings.HasPrefix(v.Live, "?")) && stOld(v.End.At, r.F(qAdded), doneMin, now) {
			hidden++
			continue
		}
		t := now
		if v.End.Done() && v.End.At > 0 {
			t = time.Unix(v.End.At, 0)
		}
		fmt.Println(stLine(r.F(qName), dash(r.F(qMach)), stAge(r.F(qAdded), t), v.Stage, v.Est))
	}
	if hidden > 0 {
		fmt.Printf("끝난 레인 %d개 숨김(--all로 모두)\n", hidden)
	}
	maPrint()
	statusTick()
	exit(0)
}

// stSrc: 한 번 읽은 터미널 목록·연결 — status·ls·add --pr-of 알림이 같은 재료로 같은 단계를 낸다(ht-status-one-stage)
type stSrc struct {
	Terms     []lsTerm
	TermsOK   bool // 못 읽으면 살아 있음을 모르는 채로(끝남이 아니라 모름)
	Conn      []string
	ConnKnown bool
}

// stReadSrc: hc ls·hc machine ls 한 번씩(빈 응답은 빈 목록이 아니다 — ls와 같음)
func stReadSrc() stSrc {
	var s stSrc
	if out, rc := run("hc", "ls", "--json"); rc == 0 && sub(out) != "" {
		s.Terms, s.TermsOK = lsTerms(sub(out))
	}
	if raw, rc := run("hc", "machine", "ls", "--json"); rc == 0 {
		s.Conn, s.ConnKnown = jsonList(raw, "machines", "name", isConnected)
	}
	return s
}

// stV: 한 줄의 단계 — status 단계 칸과 ls 상태 칸이 같은 글(같은 순간 두 명령이 다른 말을 하지 않게 — 11-30 ls 「대기 … 선행」·status 「작업 중」)
type stV struct {
	Stage, Est string
	Live       string  // stLive(떠 있음 줄만)
	End        rowEndV // 줄의 끝 칸(rowEnd)
}

// stViews <줄들>: 줄마다 단계(stStage)·예상. 원격 조회는 떠 있는 줄이 있는 프로젝트마다 ls-remote 한 번(병합기 줄·착지 표식·반송 참조)
func stViews(rows []Row, src stSrc, now time.Time) []stV {
	alive := func(a, n string) string { return stLive(src.Terms, src.TermsOK, src.Conn, src.ConnKnown, a, n) }
	type rem struct {
		ok     bool
		queue  []string          // 줄 차례(mqOrder)
		bySub  bool              // 병합기 기록이 없어 차례가 제출 순
		subs   []int64           // queue마다 제출 초
		marks  map[string]stMark // 레인마다 가장 늦은 착지 표식(stMarks — 끝난 줄 가리기)
		failed map[string]int64  // 레인마다 가장 늦은 반송 참조의 초(stFailed — 반송 뒤 끝남)
		bat    map[string]string // 도는 묶음의 구성원 → 덧말(이 기계 병합기 기록 — mqBatch)
		runs   []mergerstate.Run // 병합기 기록의 일지 요약 runs(예상), estWhy가 있으면 모름
		ran    int64             // 맨 앞이 도는 묶음이면 맡은 뒤 지난 초
		estWhy string
	}
	rems := map[string]*rem{}
	mr := maLoad()
	for _, r := range rows {
		p := r.F(qProj)
		if r.F(qState) != "up" || rems[p] != nil {
			continue
		}
		x := &rem{bat: mqBatch(mr[p], now)}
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
		if h, why := maHist(mr[p]); h != nil { // 병합기 기록의 일지 요약(병합기가 어느 기계든 같은 길 — ht-merger-record-one)
			x.runs, last = h.Runs, h.RunEnd
		} else {
			x.estWhy = why
		}
		if len(x.queue) > 0 && x.bat[x.queue[0]] != "" && !mqHeld(mr[p], x.queue[0]) {
			x.ran = max(0, now.Unix()-max(x.subs[0], last))
		}
	}
	ovs, rvl, rld := readRows(DATA+"/overlap.tsv"), readRows(rvFile()), readRows(DATA+"/reland.tsv")
	out := make([]stV, len(rows))
	for i, r := range rows {
		name, addr := r.F(qName), r.F(qAddr)
		in := stIn{State: r.F(qState), Mode: rowMode(r), Lane: name, Last: lsFirst(DATA+"/last.tsv", name)}
		in.End, _ = rowEnd(r)
		if in.State == "wait" {
			in.Pin, _ = pinOf(name, r.F(qRID))
			in.Ovl = ovWaitNote(name, ovs)
			if in.Mode == mBounced {
				in.BWhy = stBounceWhy(name)
			}
		}
		if in.State == "up" {
			in.Live = alive(addr, name)
			in.VWait = stVWait(addr, name, in.Live, now)
			in.Rest, _ = restLive(addr, name, in.Live)
			if r.F(qAudit) == "auto" {
				in.Aud = anoteRow(name, r)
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
			if in.End.Kind == "" { // 아직 열린 반송의 글만 — 반송의 끝은 바퀴가 끝 칸에 적는다(rowEndJudge)
				if t, _, end := stBounce(r, in.Pos, rld, x.failed, in.Last, in.Live, stSee{Marks: x.marks, Alive: alive}); !end {
					in.Bnc = t
				}
				in.Fix = stFix(r, rld)
			}
			in.Rev = rvNote(rvl, r, in.Live)
			stAns(&in, r, "", rld, now) // cwd를 모르면 저장소 옆 작업 트리(movedAfter) — 단계 글은 답만 본다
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
			out[i] = stV{Stage: stage, Est: stEstimate(in.Pos, x.runs, x.ran, x.estWhy), Live: in.Live, End: in.End}
			continue
		}
		stage := stStage(in)
		if w := rejWhy(name, r.F(qRID)); in.State == "wait" && w != "" {
			stage = "띄우기 거절 — " + w
		}
		if l, why := laneWeight(r); in.State == "wait" && (l || r.F(qWeight) == "normal") { // 무게(weight.go) — 추정 보통은 지금 줄 그대로
			stage += " · " + why
		}
		out[i] = stV{Stage: stage, End: in.End}
	}
	return out
}

// statusTick: 표 끝에 바퀴 계측 한 줄(tick.go — 지휘가 바퀴가 느려진 것을 바로 본다). 기록이 없으면 찍지 않는다
// 그 앞에 기계마다 한 줄(fill-load-steer — 부하·자리·실행 중 조정·안 띄운 까닭, 바퀴 기록 load.tsv가 있을 때)
func statusTick() {
	now := time.Now()
	recs := loadRecs()
	for _, l := range machineLines(false) {
		fmt.Println("기계 " + l + statusSheet(l, recs, now))
	}
	if s := tickStatus(); s != "" {
		fmt.Println(s)
	}
	tick, _ := stateTick(now)
	if w := opsstate.TickStaleWhat(opsstate.State{Sources: []opsstate.Source{tick}}); w != "" {
		fmt.Println("위험 " + w + " — 위 기계 줄·자리·병합기 줄은 그 바퀴 값")
	}
	msgs, _, _ := onlandSyntax() // 착지 뒤 명령 구문 오류(onland_syntax.go)
	for _, m := range msgs {
		fmt.Println(m)
	}
}
