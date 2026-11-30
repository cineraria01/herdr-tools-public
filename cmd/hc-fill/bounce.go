package main

// 반송 다시 띄우기(2026-11-26 ht-bounce-relaunch — 한 프로젝트의 레인 둘이 병합기 검증 실패로 반송됐는데 레인 터미널은
// 이미 끝나 있었고, 대기열 줄은 「감사 통과 — 대기열이 제출함」으로 남아 지휘가 「-r2」 레인을 손으로 넣어 cherry-pick했다).
// 자동 다시 맞춤(reland.go)의 같은 바퀴·장부·횟수·원래 실행에 맡김 길과 한 길이다: 원래 실행이 없으면 반송(rebase 충돌이든 검증 실패 등
// 그 밖이든 — 「병합기: 착지 실패(종료 …」, refs/merge-failed/<n> 로 옮김)은 그 레인의 대기열 줄을 같은 이름·같은 줄 ID로 「반송됨」 대기
// (14칸 bounced)로 되돌리고, 다음 띄우기가 run 지시문 끝에 반송 절(bounceSec — 반송 커밋으로 옮기기·충돌 파일이나 병합기 로그의 실패 줄·
// 지휘 메모 coord-notes)을 붙인다(ht-bounce-one-owner C, 2026-11-30 — 충돌은 <레인>-reland 새 줄이던 것을 이 길에 합쳤다). 줄이 없으면
// (대기열 밖 레인·지휘가 rm) 안 띄움, 반송 커밋이 이미 기본 가지에 있으면(git cherry — 다른 이름으로 cherry-pick해 들어간 것도) 안 띄움,
// 상한(reland_max)이면 주인 지휘에 막힘.
// ponytail: 반송 커밋의 시작은 hc-lane --resume(주차 가지 전용, 반송 가지는 R-15로 거절) 대신 절의 fetch·reset --keep — 다시 맞춤 지시문과 같은 길

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"herdr-tools/internal/tri"
)

// relandFailRe: 병합기의 반송 사건 — 충돌(relandRe)이 아닌 착지 실패도. 까닭은 「 — 원본 」 앞까지(추측 검증 까닭은 괄호 안에 「 — 」가 있다),
// 그 꼴이 아니면 첫 「 — 」 앞까지
var (
	relandFailRe  = regexp.MustCompile(`^병합기: (착지 실패\(종료 .*?) — `)
	relandFailWhy = regexp.MustCompile(`^병합기: (착지 실패\(종료 .*?) — 원본 `)
)

// bounceWhy <사건 글>: 반송 까닭 한 마디(지휘가 거둔 것은 「지휘가 거둠: <까닭>」 — withdraw.go)
func bounceWhy(msg string) string {
	if m := wdEvRe.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	if m := relandFailWhy.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	if m := relandFailRe.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	return "착지 실패"
}

// bounceFile <레인>: 다음 띄우기에 붙일 반송 절
func bounceFile(lane string) string { return DATA + "/bounce/" + lane + ".md" }

// bounceSec <레인>: run 지시문 끝 반송 절(끝 줄바꿈 없음). 못 읽으면 빈 값
func bounceSec(lane string) string {
	b, ok := readFile(bounceFile(lane))
	if !ok {
		return ""
	}
	return "\n" + strings.TrimRight(b, "\n")
}

// bounceInMain <프로젝트> <큐 이름>: 반송 커밋이 모두 기본 가지에 있나(git cherry — patch-id가 같으면 cherry-pick·다시 맞춤으로 든 것도)
func bounceInMain(p, n string) tri.State {
	repo := repoOf(p, LOCAL)
	if repo == "" {
		return tri.Unknown
	}
	ref, ok := projectRef(repo)
	if !ok {
		return tri.Unknown
	}
	fr := "refs/merge-failed/" + n
	args := []string{"-C", repo, "fetch", "-q", "--no-tags", "--no-write-fetch-head", "origin", fr}
	if b, isRemote := strings.CutPrefix(ref, "origin/"); isRemote {
		args = append(args, "+refs/heads/"+b+":refs/remotes/"+ref)
	}
	o, rc := run("git", "-C", repo, "ls-remote", "origin", fr)
	if rc != 0 || !relandLsHas(o, fr) {
		return tri.Unknown
	}
	sha, _, _ := strings.Cut(o, "\t")
	if _, rc := run("git", args...); rc != 0 {
		return tri.Unknown
	}
	c, rc := run("git", "-C", repo, "cherry", ref, sha)
	if rc != 0 {
		return tri.Unknown
	}
	for _, l := range lines(c) {
		if strings.HasPrefix(l, "+") {
			return tri.No
		}
	}
	return tri.Yes
}

// bounceGate: 반송의 주인을 정할 수 있나 — 그 레인의 떠 있는(up) 대기열 줄이 있고 반송 커밋이 아직 기본 가지에 없다.
// 거짓이면 장부에 적었거나(줄 없음·이미 main·줄 바뀜) 다음 바퀴에(모름). 줄이 없으면 대기열 밖에서 띄운 레인이거나 지휘가 rm한 줄이다 —
// 어느 쪽이든 hc-fill은 맡기지도 띄우지도 않는다(병합기 반송 글대로 주인 지휘가 정한다. 11-27 rm --force 직후의 반송에 -reland가 들어가 지휘가
// 닫은 레인이 되살아났다). 이미 이 반송으로 반송됨으로 돌린 줄(적기 전에 끊긴 바퀴)은 기록만 잇고, 다른 반송으로 반송됨인 줄(아직 안 뜸)은
// 이 반송으로 절을 다시 쓴다
func bounceGate(n, lane, p string, rec func(string, string), recTell func(string, string, string)) bool {
	r := qrow(lane)
	bounced := r != nil && r.F(qState) == "wait" && rowMode(r) == mBounced
	switch {
	case r == nil || r.F(qProj) != p:
		say("반송 다시 맞춤 안 함 %s: 대기열에 그 레인 줄이 없다(대기열 밖 레인·지휘가 뺌 — 주인 지휘가 정한다, refs/merge-failed/%s)", lane, n)
		rec("줄 없음", "-")
		return false
	case bounced && strings.Contains(bounceSec(lane), "refs/merge-failed/"+n+" "):
		recTell("다시 띄움", lane, bounceMsg(lane, n))
		return false
	case !bounced && r.F(qState) != "up":
		say("반송 다시 띄움 안 함 %s: 대기열 줄이 떠 있지 않다(상태 %s — 지휘가 바꿈)", lane, r.F(qState))
		rec("줄 바뀜", "-")
		return false
	}
	switch bounceInMain(p, n) {
	case tri.Yes:
		say("반송 다시 띄움 안 함 %s: 반송 커밋이 이미 기본 가지에 있다(refs/merge-failed/%s)", lane, n)
		rec("이미 main", "-")
		return false
	case tri.No:
		return true
	default:
		say("반송 다시 띄움 보류 %s: 반송 커밋이 기본 가지에 있는지 모름 — 다음 바퀴에", lane)
		return false
	}
}

func bounceMsg(lane, n string) string {
	return fmt.Sprintf("반송 다시 띄움 %s — 병합기가 제출을 돌려보냄(refs/merge-failed/%s), 같은 이름으로 그것만 고치러 다시 띄운다(이 반송을 고치는 실행은 그것 하나)", lane, n)
}

// bounceRelaunch: 그 줄을 반송됨 대기로 — 절 파일을 먼저 쓰고(끊겨도 다음 바퀴 bounceGate가 잇는다) 줄을 바꾼 뒤 장부·알림.
// 같은 이름 옛 실행이 아직 있으면(맡긴 뒤 쉼) 띄우기의 takeover가 그 실행을 받는다 — 여기서는 보지 않는다. files: 충돌 파일(충돌 아닌 반송은 빈 값)
func bounceRelaunch(n, lane, base, why, files, rule string, r Row, recTell func(string, string, string)) {
	q := qrow(lane)
	lg := "모름(사건 글이 잘림)"
	if m := relandLog.FindStringSubmatch(r.F(evMsg)); m != nil {
		lg = m[1]
	}
	s := bnSec{Lane: lane, N: n, Mach: r.F(evMach), Why: why, Log: lg, Ev: r.F(evMsg), Files: files, Rule: rule, Notes: bounceNotes(q.F(qMach), lane)}
	if files == "" {
		s.Fails = bounceFails(r.F(evMach), lg)
	}
	sec := bounceSecText(s)
	if err := os.MkdirAll(DATA+"/bounce", 0o755); err != nil {
		say("반송 다시 띄움 보류 %s: %v", lane, err)
		return
	}
	if err := writeAtomic(bounceFile(lane), sec); err != nil {
		say("반송 다시 띄움 보류 %s: 절을 못 씀: %v", lane, err)
		return
	}
	if qset(true, q.F(qRID), lane, "wait", "-", "-", q.F(qStuck), mBounced.val(), "") != 0 {
		say("반송 다시 띄움 보류 %s: 대기열 줄을 못 바꿈 — 다음 바퀴에", lane)
		return
	}
	recTell("다시 띄움", lane, bounceMsg(lane, n))
}

// bounceFails <병합기 기계> <로그>: 로그의 「실패 줄」 묶음(없으면 끝 20줄), 140줄 안 — 착지가 묶음마다 모은 실패 줄 상한(120, cmd/hc-lane
// landlog.go failCap)과 그 뒤 검증 로그 폴더·전체 로그 줄까지(ht-land-fail-logs — 옛 30줄은 뒤 묶음의 실패를 잘랐다). 못 읽으면 빈 값
func bounceFails(m, lg string) string {
	if !strings.HasPrefix(lg, "/") {
		return ""
	}
	o, rc := onm(nil, m, `[ -r "$d" ] || exit 1; s=$(sed -n '/실패 줄(로그에서/,$p' "$d"); [ -n "$s" ] || s=$(tail -n 20 "$d"); printf '%s\n' "$s" | head -n 140`, lg)
	if rc != 0 {
		return ""
	}
	return strings.TrimSpace(o)
}

// bounceNotes <레인 기계> <레인>: 지휘 메모(hc-fill note가 레인 기계에 남긴 coord-notes.md — 레인이 끝난 뒤 남긴 것도), 끝 60줄
func bounceNotes(m, lane string) string {
	if m == "" || m == "-" {
		return ""
	}
	o, rc := onm(nil, m, `[ ! -f "$d" ] || tail -n 60 "$d"`, coordNotes(lane))
	if rc != 0 {
		return ""
	}
	return strings.TrimSpace(o)
}

// bnSec: 반송 절의 재료 — Files가 있으면 rebase 충돌 반송(실패 줄 대신 충돌 파일), Rule은 저장소 문서 규칙(relandDocsRule)
type bnSec struct {
	Lane, N, Mach, Why, Log, Ev string
	Files, Fails, Notes, Rule   string
}

// bounceSecText: 반송 절 — 끝 줄바꿈 하나. 충돌·충돌 아님은 3·4번 줄과 끝 묶음만 다르다(ht-bounce-one-owner C — 옛 -reland 지시문의
// 좁은 확인·감사 없이 다시 냄을 충돌 절로 옮겼다: 같은 커밋이 이미 감사를 거쳤고, rebase하면 승인 커밋이 바뀐다)
func bounceSecText(s bnSec) string {
	switch {
	case s.Files != "":
	case s.Fails == "" && wdEvRe.MatchString(s.Ev):
		s.Fails = "(병합기 로그 없음 — 지휘가 거뒀다. 위 사건 글의 까닭을 고친다)"
	case s.Fails == "":
		s.Fails = "(로그를 못 읽음 — 위 로그 경로를 hc file read --on " + s.Mach + " 로 본다)"
	}
	if s.Notes == "" {
		s.Notes = "(없음)"
	}
	steps := fmt.Sprintf(`3. 아래 실패 줄의 원인을 고쳐 커밋한다(제목 머리 %[1]s:). 실패가 이 레인 탓이 아니면(기준 쪽 시험·병합기 환경) 고치지 말고 hc-lane report 막힘 - "<까닭>" 을 부르고 멈춘다.
4. 고친 둘레의 빌드·시험과 저장소 검증 뒤, 위 감사·착지 절차대로 다시 낸다(hc-lane report 완료 → 감사 판정 → land). 다시 주차하지 않는다.
### 실패 줄(병합기 로그)
%[2]s
`, s.Lane, s.Fails)
	if s.Files != "" {
		steps = fmt.Sprintf(`3. 커밋 제목은 원래 그대로 둔다(머리 %[1]s: — 이 이름을 --after로 기다리는 레인이 풀리게). 충돌을 푼 파일 둘레의 빌드·시험만 돌린다(그 파일이 든 묶음·꾸러미의 빌드와 그 파일을 다루는 시험) — 전체 검증은 병합기가 착지 때 돈다. 충돌을 풀며 기능 코드의 뜻(동작)을 바꿔야 했으면 착지하지 말고 hc-lane report 막힘 - "<까닭>" 을 부르고 멈춘다.
4. 이 절이 위 감사·착지 절보다 앞선다: 충돌만 풀었으면 감사를 다시 받지 않고 hc-lane land main(--verdict 없이 — rebase로 승인 커밋이 바뀌었다)으로 다시 낸 뒤 정리 절차대로. 다시 주차하지 않는다.
### 충돌 파일(병합기가 3자 합침으로 본 것)
%[2]s
`, s.Lane, s.Files)
	}
	rule := ""
	if s.Rule != "" {
		rule = "### 이 저장소의 문서 규칙\n" + s.Rule + "\n"
	}
	return fmt.Sprintf(`## 반송 — 병합기가 이 레인의 제출을 돌려보냈다 (hc-fill, %[7]s)
위 본 작업은 끝나 제출됐는데, 병합기(기계 %[3]s)가 %[4]s로 refs/merge-failed/%[2]s 에 돌려보냈다. hc-fill이 같은 이름으로 다시 띄웠다(이 반송을 고치는 실행은 이것 하나) — 그것만 고쳐 다시 낸다.
- 병합기 로그: %[5]s (기계 %[3]s의 경로 — 이 기계가 아니면 hc file read --on %[3]s <경로>)
- 병합기 사건: %[6]s
1. 이 작업 트리를 반송된 제출로 옮긴다: git fetch origin refs/merge-failed/%[2]s 뒤 git reset --keep FETCH_HEAD
2. 병합기 사건에 「다시 맞추기: git rebase --onto …」가 있으면 그 줄대로(쌓인 제출 — 자기 커밋만 옮긴다), 없으면 git rebase origin/main — 충돌은 양쪽 내용을 살려 풀고 고친 파일을 경로로 git add 한 뒤 git rebase --continue. stash·rebase --skip·--abort 금지.
%[8]s### 지휘 메모(coord-notes)
%[9]s
%[10]s`, s.Lane, s.N, s.Mach, s.Why, s.Log, s.Ev, time.Now().Format("2006-01-02 15:04"), steps, s.Notes, rule)
}

// ── 반송의 끝(ht-bounce-one-owner B, 2026-11-30 — 다른 이름(-reland)이 착지했는데 원래 줄의 쓰기 소유가 rm 뒤까지 24분 남아 뒤 레인 둘을 막았고,
// 반송됨 대기 줄은 같은 커밋이 이미 착지했는데도 겹침이 풀리면 또 띄울 뻔했다. 「끝」을 status·advise·겹침·띄우기가 따로 정했다).
// 반송 한 건(장부 reland.tsv의 큐 이름 n)이 끝났는지는 bounceEnd 하나가 정한다: 그 반송 뒤 그 줄 이름(또는 옛 판이 넣은 -reland 줄 이름)의
// 착지 사건, 아니면 반송 커밋이 모두 기본 가지에 있음(bounceInMain). bounceEndTick(바퀴의 syncOwners 머리)이 끝을 장부에 「끝」으로 적고,
// 반송됨 대기 줄을 끝난 줄(떠 있음·주소 -)로 돌리고, 아직 살아 있는 그 줄 실행에 「끝 — 다시 내지 마라」를 한 번 보낸다. 나머지는 장부만 읽는다:
// 겹침(ownDone·syncOwners — 쓰기 소유 풂), 띄우기(waitRow — bounceHold), status·advise(stBounce — bnLast).

// bnClosed: 반송의 마지막 결과가 이것이면 다시 보지 않는다 — 끝·이미 main은 끝남, 나머지는 hc-fill이 손대지 않기로 한 것(줄 없음·줄 바뀜·참조 없음)
var bnClosed = map[string]bool{"끝": true, "이미 main": true, "없음": true, "줄 없음": true, "줄 바뀜": true}

// bnRec: 장부의 반송 하나(알림 줄을 뺀 마지막 결과)
type bnRec struct {
	N, Lane, Base string
	Sec           int64    // 큐 이름 앞 초 — 반송된 제출을 낸 때(줄 접수·실행 시작과 견준다)
	At            string   // 그 반송의 첫 장부 줄 시각(UTC) — 반송 사건이 이 바퀴 사건에 없을 때 반송 시각 대신
	What, Arg     string   // 마지막 결과·그 칸
	LastAt        string   // 마지막 결과 줄 시각(UTC)
	Names         []string // 착지를 볼 이름: 레인 + 옛 판이 넣은 다시 맞춤 줄(넣음)
	Relaunched    bool     // 이 반송으로 줄을 반송됨 대기로 돌림(다시 띄움) — 다시 쌓기(restack.go)가 돌린 반송됨 대기와 가른다
	Sent          []string // 맡긴 실행 주소(보냄) — 시간이 넘어 다시 띄우면 띄우기가 그 실행을 받는다(bounceAssigned)
}

// over: 끝남(끝·이미 main)
func (b bnRec) over() bool { return b.What == "끝" || b.What == "이미 main" }

// bnLedger <장부 줄>: 반송마다 bnRec(장부 차례)
func bnLedger(rows []Row) []bnRec {
	var out []bnRec
	at := map[string]int{}
	for _, r := range rows {
		n := r.F(rlFailed)
		sec, _, _ := strings.Cut(n, "-")
		if n == "" || n == "#since" || !isDigits(sec) {
			continue
		}
		i, ok := at[n]
		if !ok {
			i, at[n] = len(out), len(out)
			out = append(out, bnRec{N: n, Lane: r.F(rlLane), Base: r.F(rlBase), Sec: int64(num(sec)), At: r.F(rlAt), Names: []string{r.F(rlLane)}})
		}
		if r.F(rlWhat) == "알림" {
			continue
		}
		out[i].What, out[i].Arg, out[i].LastAt = r.F(rlWhat), r.F(rlArg), r.F(rlAt)
		if r.F(rlWhat) == "넣음" && r.F(rlArg) != "" && r.F(rlArg) != "-" {
			out[i].Names = append(out[i].Names, r.F(rlArg))
		}
		out[i].Relaunched = out[i].Relaunched || r.F(rlWhat) == "다시 띄움"
		if r.F(rlWhat) == "보냄" && !has(out[i].Sent, r.F(rlArg)) {
			out[i].Sent = append(out[i].Sent, r.F(rlArg))
		}
	}
	return out
}

// bounceAssigned <레인> <주소>: 그 주소 실행이 hc-fill이 맡겼다가 시간이 넘어 거둔 반송의 실행인가 — 그 레인의 마지막 반송이 다시 띄움이고 그
// 반송을 그 주소에 맡겼었다(이 바퀴 장부 BNS). 띄우기의 takeover가 그 옛 실행을 마지막 보고(제출·막힘·중간 …)를 가리지 않고 닫는다(감사 atpb9hq
// 중간 2 — 「제출」이 아니면 닫지 못해 반송됨 대기 줄이 알림 없이 멈췄다)
func bounceAssigned(lane, addr string) bool {
	var l bnRec
	ok := false
	for _, b := range BNS {
		if b.Lane == lane && (!ok || b.Sec >= l.Sec) {
			l, ok = b, true
		}
	}
	return ok && l.What == "다시 띄움" && has(l.Sent, addr)
}

// bnLast <반송들> <레인> <초>: 그 레인의 그 초(줄 접수·실행 시작) 뒤 가장 늦은 반송(큐 이름 초) — 없으면 거짓
func bnLast(bs []bnRec, lane string, since int64) (bnRec, bool) {
	var l bnRec
	ok := false
	for _, b := range bs {
		if b.Lane == lane && b.Sec >= since && (!ok || b.Sec >= l.Sec) {
			l, ok = b, true
		}
	}
	return l, ok
}

// BNS: 이 바퀴의 장부 반송들(bounceEndTick이 읽고 끝을 더한 것 — 겹침·띄우기가 읽는다). nil이면 읽지 않은 바퀴(아무것도 끝나지 않음)
var BNS []bnRec

// bounceOver <레인> <초>: 그 레인의 그 초 뒤 마지막 반송이 끝났나(이 바퀴 장부)
func bounceOver(lane string, since int64) bool {
	b, ok := bnLast(BNS, lane, since)
	return ok && b.over()
}

// bnBouncedOver <레인> <초>: 그 레인 줄을 반송됨 대기로 돌린 마지막 반송이 끝났나 — 반송됨 대기 줄을 끝난 줄로 돌리고 띄우지 않는 판정(다시 쌓기가
// 돌린 반송됨 대기는 그 레인의 지난 반송이 끝났어도 그대로 띄운다)
func bnBouncedOver(lane string, since int64) bool {
	b, ok := bnLast(BNS, lane, since)
	return ok && b.over() && b.Relaunched
}

// bnBounceAt <반송>: 반송 시각 — 이 바퀴 사건의 그 반송 막힘 사건, 없으면 첫 장부 줄
func bnBounceAt(b bnRec) string {
	for _, e := range EV {
		if x := splitRow(e); x.F(evState) == "막힘" && strings.Contains(x.F(evMsg), "refs/merge-failed/"+b.N+" ") {
			return x.F(evTime)
		}
	}
	return b.At
}

// bounceEnd <반송> <프로젝트>: 그 반송이 끝났나와 그 까닭(장부 「끝」 칸 — 「착지 <이름>」·「이미 main」). 사건을 못 읽었거나 기본 가지를
// 모르면 모름(끝으로 읽지 않는다). C(주인 하나)도 이 함수를 그대로 쓴다
func bounceEnd(b bnRec, p string) (tri.State, string) {
	if EVBAD {
		return tri.Unknown, ""
	}
	bt := bnBounceAt(b)
	for _, e := range EV {
		x := splitRow(e)
		if x.F(evState) == "착지" && x.F(evTime) > bt && inlist(x.F(evLane), strings.Join(b.Names, ",")) {
			return tri.Yes, "착지 " + x.F(evLane)
		}
	}
	switch bounceInMain(p, b.N) {
	case tri.Yes:
		return tri.Yes, "이미 main"
	case tri.No:
		return tri.No, ""
	default:
		return tri.Unknown, ""
	}
}

// bounceEndTick: 바퀴마다 장부의 열린 반송(그 레인 줄이 떠 있음이거나 반송됨 대기이고 줄 접수 뒤의 것)을 bounceEnd로 보고, 끝이면 장부 「끝」 →
// 반송됨 대기 줄을 끝난 줄로 → 살아 있는 그 줄 실행에 한 번 알림. 장부에 끝이 적혔는데 줄이 아직 반송됨 대기(끊긴 바퀴)면 줄만 잇는다
// ponytail: 열린 반송마다 바퀴에 git 세 번(bounceInMain) — 끝나면 다시 안 본다. 상한·넘김 뒤 다른 이름으로 풀어 넣은(patch-id가 바뀐) 반송은
// 그 줄을 rm하기 전까지 바퀴마다 본다, 쌓이면 bounceInMain 결과를 기본 가지 sha로 기억한다
func bounceEndTick() {
	BNS = nil
	rf := DATA + "/reland.tsv"
	if !isFile(rf) {
		return
	}
	BNS = bnLedger(readRows(rf))
	for i, b := range BNS {
		if bnClosed[b.What] {
			continue
		}
		q := qrow(b.Lane)
		s, ok := sinceOf(q)
		if q == nil || !ok || b.Sec < int64(num(s)) || !bnLive(q) {
			continue
		}
		res, why := bounceEnd(b, q.F(qProj))
		if res != tri.Yes {
			continue
		}
		say("%s반송 끝 %s: %s (refs/merge-failed/%s)", P, b.Lane, why, b.N)
		if !dry {
			if err := appendLine(rf, strings.Join([]string{b.N, b.Lane, b.Base, "끝", why, utcnow()}, "\t")); err != nil {
				say("반송 끝 보류 %s: 장부에 못 씀(%v) — 다음 바퀴에", b.Lane, err)
				continue
			}
		}
		BNS[i].What, BNS[i].Arg, BNS[i].LastAt = "끝", why, utcnow()
		bnTellEnd(BNS[i], q, why)
	}
	for _, q := range qRows() {
		s, ok := sinceOf(q)
		if !ok || q.F(qState) != "wait" || rowMode(q) != mBounced || !bnBouncedOver(q.F(qName), int64(num(s))) {
			continue
		}
		if dry {
			say("%s반송됨 대기 %s 를 끝난 줄로", P, q.F(qName))
		} else if qset(true, q.F(qRID), q.F(qName), "up", bnEndMach(q), "-", q.F(qStuck), "-", "") != 0 {
			say("반송 끝 %s: 대기열 줄을 못 바꿈 — 다음 바퀴에", q.F(qName))
		}
	}
}

// bnEndMach <반송됨 대기 줄>: 끝난 줄에 적을 기계 — 그 줄(같은 줄 ID)의 마지막 실행을 띄운 기계(시도 기록 try.tsv), 없으면 이 기계.
// 떠 있음 줄의 기계 칸은 늘 실제 기계다 — 「-」를 두면 닿지 않음 판정(unreach.go)이 기계 「-」를 끊긴 기계로 읽어 지휘에 막힘을 냈다(감사
// atpb2z8 중간 1). 주소는 「-」(그 실행은 끝났다 — 꺼져 죽음·이어 띄우기 후보가 아니다)
func bnEndMach(q Row) string {
	for _, r := range readRows(DATA + "/try.tsv") {
		if m := r.F(trMach); r.F(trName) == q.F(qName) && r.F(trRID) == q.F(qRID) && m != "" && m != "-" {
			return m
		}
	}
	return LOCAL
}

// bnLive: 반송을 볼 줄 — 떠 있음이거나 반송됨 대기
func bnLive(q Row) bool {
	return q.F(qState) == "up" || q.F(qState) == "wait" && rowMode(q) == mBounced
}

// bnTellEnd: 아직 살아 있는 그 줄 실행(쓰기 소유 기록·줄 주소)에 「끝 — 다시 내지 마라」 한 번. 반송 뒤 스스로 다시 낸 실행(그 결과가 이 끝)은 뺀다.
// 장부 「끝」을 먼저 적었으니 보내기가 실패해도 다시 보내지 않는다(한 번)
func bnTellEnd(b bnRec, q Row, why string) {
	bt, names := bnBounceAt(b), strings.Join(b.Names, ",")
	addrs := []string{}
	if a := q.F(qAddr); a != "" && a != "-" && lalive(a, b.Lane) {
		addrs = append(addrs, a)
	}
	for _, o := range OREC {
		if o.F(owLane) == b.Lane && lalive(o.F(owAddr), b.Lane) && !has(addrs, o.F(owAddr)) {
			addrs = append(addrs, o.F(owAddr))
		}
	}
	what := "같은 내용이 이미 기본 가지에 있다"
	if l, ok := strings.CutPrefix(why, "착지 "); ok {
		what = l + " 가 착지했다"
	}
	msg := fmt.Sprintf("hc-fill: %s 반송(refs/merge-failed/%s)은 끝났다 — %s. 다시 내지 마라(고치던 것은 멈추고, 작업 트리가 남았으면 정리 절차만)", b.Lane, b.N, what)
	for _, a := range addrs {
		resub := false
		for _, e := range EV {
			x := splitRow(e)
			resub = resub || x.F(evState) == "제출" && x.F(evTerm) == a && x.F(evTime) > bt && inlist(x.F(evLane), names)
		}
		if resub {
			continue
		}
		if dry {
			say("%s반송 끝 알림 %s: %s", P, a, msg)
			continue
		}
		t, found, gerr := hcGet(a)
		if !auSendTo(a, msg, t, found, gerr) {
			say("반송 끝 %s: %s 에 알리지 못함(한 번만 — 장부에 끝)", b.Lane, a)
		}
	}
}

// bounceHold <대기 줄>: 반송됨 대기 줄을 이 바퀴에 띄우지 않을까 — 그 반송이 끝남(bounceEndTick이 줄을 바꾸기 전에 읽은 줄), 그 레인의 다시
// 낸 제출이 병합기에 있음(착지 중·큐 — 결과가 끝이거나 새 반송이다), 병합기 큐를 못 읽음
func bounceHold(r Row) bool {
	name, p := r.F(qName), r.F(qProj)
	if s, ok := sinceOf(r); ok && bnBouncedOver(name, int64(num(s))) {
		say("건너뜀 %s: 반송이 끝났다(장부 끝) — 띄우지 않음", name)
		return true
	}
	switch lr, qr := mqlanding(p, name), mqueued(p, name); {
	case lr == 2 || qr == 2:
		say("반송 다시 띄움 보류 %s: 병합기 큐를 못 읽음 — 다음 바퀴에", name)
	case lr == 0 || qr == 0:
		say("반송 다시 띄움 기다림 %s: 다시 낸 제출이 병합기에 있다 — 결과를 본 뒤에", name)
	default:
		return false
	}
	hold(name, true)
	return true
}
