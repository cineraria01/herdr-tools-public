package main

// 자동 다시 맞춤(Go 판에서 더함, 2026-11-22 go-auto-reland — 11/21 병합기 rebase 충돌 반송이 하루 열 번 넘었고, 그때마다 지휘가
// 「lane 가지를 가져와 rebase·검증·다시 제출」 지시문을 손으로 써 띄웠다). 병합기 기계가 적은 반송(막힘 사건의 refs/merge-failed/<n>)을
// 반송 ID n마다 한 번 받아 그 반송을 고칠 실행(주인)을 하나만 정한다(ht-bounce-one-owner C, 2026-11-30 — 같은 충돌을 원래 레인과 -reland
// 레인이 함께 풀었고, 한 반송에 주인이 넷이었다. 사용자 결정 「주인 하나」, docs/hc-fill/bounce.md):
//   - 그 레인의 대기열 줄(떠 있음)이 있어야 한다. 없으면 「줄 없음」 — 대기열 밖 레인·지휘가 rm한 줄은 병합기 반송 글대로 주인 지휘가 정한다.
//   - 원래 실행이 살아 있으면(relandLive — 실행으로 본다, 작업 트리는 안 본다) 그 터미널에 맡김 한 줄(장부 「보냄」, 다시맞춤 칸은 그 주소).
//     설정 reland_wait분(기본 30) 안에 그 레인이 다시 내면 「다시 냄」. 지나면 그 실행이 일하는 중이면 더 기다리고 주인 지휘에 한 줄
//     (「기다림」, 한 번), 쉬거나 닫혔거나 모르면 아래 다시 띄움(옛 실행은 띄우기의 takeover가 받는다).
//   - 아니면 충돌이든 아니든 같은 이름·같은 줄 ID의 반송됨 대기(bounceRelaunch). <레인>-reland 줄은 더 만들지 않는다 — 옛 판이 넣은
//     -reland 줄·장부 「넣음」은 읽기만 하고, 그 줄이 또 반송되면 그 줄 이름으로 같은 길.
//   - 같은 레인(장부의 바탕)은 설정 reland_max번(기본 2, 0이면 끔)까지 — 맡김(보냄)·다시 띄움·옛 넣음을 반송 하나에 한 번씩 센다. 넘으면
//     주인 지휘에 막힘.
//   - 「끝」(그 줄 이름의 반송 뒤 착지·반송 커밋이 이미 main)은 bounceEnd(bounce.go) 하나가 정한다.
// 처리한 반송은 reland.tsv(줄 꼴은 relandTick), 첫 줄 「#since <UTC>」 — 켠 뒤 첫 정상 바퀴의 시각이고, 그 앞의 반송(지휘가 이미 손으로
// 다시 띄운 것)은 보지 않는다. 낸 터미널은 반송된 제출 기록의 host=·term=으로 먼저 본다(2026-11-22 clean-renamed-submit — HC_LANE=<원래>로
// 낸 고침 레인이 살아 있는데 원래 이름 터미널만 봐서 중복 레인을 띄웠다).

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"herdr-tools/internal/hcjson"
)

var (
	relandRe  = regexp.MustCompile(`^병합기: 착지 실패\(종료 3, 충돌 (.*?)\) — `)
	relandQRe = regexp.MustCompile(`refs/merge-failed/([0-9]+-[a-z0-9_-]+) `)
	relandLog = regexp.MustCompile(`, 로그 (\S+)`)
	relandSuf = regexp.MustCompile(`-reland[0-9]*$`) // 옛 판이 넣은 다시 맞춤 줄 이름 — 바탕을 찾을 때만
)

// relandMax: 설정 reland_max(빼면 2, 0이면 끔)
func relandMax() int {
	v := conf("reland_max")
	if v == "" {
		return 2
	}
	if !isDigits(v) {
		say("알림: 설정 reland_max는 횟수(숫자)다, 2로: %s", v)
		return 2
	}
	return atoi10(v)
}

// relandWait: 설정 reland_wait(빼면 30분)
func relandWait() int {
	v := conf("reland_wait")
	if v == "" {
		return 30
	}
	if !isDigits(v) {
		say("알림: 설정 reland_wait는 분(숫자)이다, 30으로: %s", v)
		return 30
	}
	return atoi10(v)
}

// relandOn: 자동 다시 맞춤이 켜졌나 — 설정 merger 줄(프로젝트·기계)이 있고 reland_max가 0이 아님(사건 읽기·빈 대기열 바퀴도 이것으로)
func relandOn() bool {
	if v := conf("reland_max"); isDigits(v) && atoi10(v) == 0 {
		return false
	}
	for _, f := range confRows("merger") {
		if len(f) >= 3 {
			return true
		}
	}
	return false
}

// relandEvOK: 이번 바퀴에 병합기 사건을 다 읽었나 — 병합기 큐(켬 표식)를 못 읽은 프로젝트, 연결 안 됨·사건 모름인 병합기 기계가
// 있으면 아니다(그 바퀴에 #since를 적으면 그 사이 반송을 앞 이력으로 버린다)
func relandEvOK() bool {
	for _, f := range confRows("merger") {
		if len(f) >= 3 && inlist(f[1], MQBAD) {
			return false
		}
	}
	unk := evUnk()
	for _, m := range fields(MGM) {
		if m != LOCAL && (!connHas(m) || has(unk, m)) {
			return false
		}
	}
	return true
}

// rlCount: 바탕마다 센 반송(맡김·다시 띄움·옛 넣음 — 반송 하나에 한 번)
type rlCount map[string]map[string]bool

func (c rlCount) add(base, n string) {
	if c[base] == nil {
		c[base] = map[string]bool{}
	}
	c[base][n] = true
}

// rlBook: 장부(reland.tsv)를 읽은 것 — relandTick과 status·ls(stBounceNext)가 같은 since·센 반송·바탕으로 다시 띄움·상한을 정한다
// (ht-status-one-stage 감사 중간 1 — 따로 짠 판정이 #since 앞 반송을 「곧 다시 띄움」이라 했다)
type rlBook struct {
	since  string            // #since(UTC) — 그 앞 반송은 보지 않는다, 머리 줄이 없으면 「~」
	seen   map[string]bool   // 결과가 적힌 반송
	cnt    rlCount           // 바탕마다 센 반송
	pend   map[string]Row    // 원래 실행에 맡기고 다시 냄을 기다리는 반송(보냄)
	waited map[string]bool   // 주인 지휘에 기다림을 알린 반송
	bases  map[string]string // 넣음·다시 띄움 줄 이름 → 바탕
	told   map[string]bool   // 「반송\t결과」 알림이 간 것
	tell   []Row             // 알림글이 있는 결과 줄
}

// rlRead <장부 줄>: 장부 읽기
func rlRead(rows []Row) rlBook {
	b := rlBook{since: "~", seen: map[string]bool{}, cnt: rlCount{}, pend: map[string]Row{}, waited: map[string]bool{}, bases: map[string]string{}, told: map[string]bool{}}
	for _, r := range rows {
		switch n := r.F(rlFailed); {
		case n == "#since":
			b.since = r.F(rlSinceAt)
		case r.F(rlWhat) == "알림":
			b.told[n+"\t"+r.F(rlArg)] = true
		case r.F(rlWhat) == "보냄" || r.F(rlWhat) == "기다림": // 원래 실행에 맡기고 다시 냄을 기다리는 반송 — 뒤 줄(다시 냄·다시 띄움 등)이 있으면 끝난 것
			if !b.seen[n] {
				if r.F(rlWhat) == "보냄" {
					b.pend[n] = r
					b.cnt.add(r.F(rlBase), n)
				} else {
					b.waited[n] = true
				}
			}
			if r.F(rlMsg) != "" {
				b.tell = append(b.tell, r)
			}
		case n != "":
			b.seen[n] = true
			delete(b.pend, n)
			if r.F(rlWhat) == "넣음" || r.F(rlWhat) == "다시 띄움" { // 넣음: 옛 판 -reland 줄
				b.cnt.add(r.F(rlBase), n)
				b.bases[r.F(rlArg)] = r.F(rlBase)
				if r.F(rlMsg) != "" {
					b.tell = append(b.tell, r)
				}
			}
		}
	}
	return b
}

// base <레인>: 그 레인 반송의 바탕 — 옛 판 다시 맞춤 줄은 넣은 줄의 바탕을 잇는다(잘린 이름에서 새 바탕을 만들면 횟수가 다시 시작됐다, R-18)
func (b rlBook) base(lane string) string {
	if x := b.bases[lane]; x != "" {
		return x
	}
	return relandSuf.ReplaceAllString(lane, "")
}

// others <바탕> <반송>: 그 바탕에서 이 반송을 뺀 센 수 — 맡긴 반송이 시간이 넘어 다시 띄움이 되어도 두 번 세지 않는다
func (c rlCount) others(base, n string) int {
	k := len(c[base])
	if c[base][n] {
		k--
	}
	return k
}

// relandTick: run 바퀴가 사건(EV)을 읽은 뒤 부른다. dry-run·사건 못 읽음은 건너뜀.
// 장부 reland.tsv 줄: 「큐 이름 레인 바탕 결과 다시맞춤 시각 [주인 알림글 열쇠]」 — 보냄·다시 띄움·기다림(옛 판은 넣음)은 주인·알림글을
// 함께 적고, 알림이 되면 「큐 이름 레인 바탕 알림 <결과> 시각」을 따로 적는다(알림 줄이 없으면 다음 바퀴가 다시 보낸다). 바탕은 원래
// 레인 이름 — 옛 판 다시 맞춤 줄의 반송은 그 이름을 넣은 줄의 바탕을 잇는다(잘린 이름에서 새 바탕을 만들면 횟수가 다시 시작됐다, R-18).
// 보냄·기다림은 반송을 닫지 않는다(그 뒤 다시 냄·다시 띄움·끝 등이 닫는다)
func relandTick() {
	if !relandOn() || dry || EVBAD {
		return
	}
	mx := relandMax()
	rf := DATA + "/reland.tsv"
	if !isFile(rf) {
		// 켠 첫 정상 바퀴(사건 0개여도)에 기준 시각 — 그 앞 반송만 뺀다(R-17). 병합기 사건을 다 못 읽었으면 다음 바퀴에
		if !relandEvOK() {
			say("다시 맞춤 기준 보류: 병합기 사건을 다 읽지 못함 — 다음 바퀴에")
			return
		}
		if err := writeAtomic(rf, "#since\t"+utcnow()+"\n"); err != nil {
			fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
		}
		return
	}
	text, ok := readFile(rf)
	if !ok {
		say("다시 맞춤 보류: %s 를 못 읽음", rf)
		return
	}
	var rows []Row
	for _, l := range lines(text) {
		rows = append(rows, splitRow(l))
	}
	bk := rlRead(rows)
	since, seen, cnt, pend, waited, told, tell := bk.since, bk.seen, bk.cnt, bk.pend, bk.waited, bk.told, bk.tell
	for _, r := range tell { // 등록·보냄은 됐는데 주인 알림이 안 간 것 — 같은 키로 다시
		if !told[r.F(rlFailed)+"\t"+r.F(rlWhat)] {
			ow := r.F(rlOwner)
			if ow == "-" {
				ow = ""
			}
			relandTell(rf, r.F(rlFailed), r.F(rlLane), r.F(rlBase), r.F(rlWhat), ow, r.F(rlMsg), r.F(rlKey))
		}
	}
	mg := mgSet() // 이름 바꾼 기계의 옛 이름도(rename.go)
	for _, e := range EV {
		r := splitRow(e)
		if r.F(evState) != "막힘" || !bounceFrom(mg, r.F(evMach), r.F(evMsg)) || r.F(evTime) < since {
			continue
		}
		mm, qm := relandRe.FindStringSubmatch(r.F(evMsg)), relandQRe.FindStringSubmatch(r.F(evMsg))
		if mm == nil && (relandFailRe.MatchString(r.F(evMsg)) || wdEvRe.MatchString(r.F(evMsg))) { // 지휘가 거둠(withdraw.go)도
			mm = []string{"", ""} // 충돌 아닌 반송 — 충돌 파일 칸이 빈 값(bounce.go)
		}
		if mm == nil || qm == nil || seen[qm[1]] {
			continue
		}
		seen[qm[1]] = true
		base := bk.base(r.F(evLane))
		if pr, ok := pend[qm[1]]; ok {
			relandPend(rf, qm[1], mm[1], base, r, mx, cnt, pr, waited[qm[1]], mg)
			continue
		}
		relandOne(rf, qm[1], mm[1], base, r, mx, cnt, false)
	}
}

// relandPend·relandRun·relandLastSince(맡긴 반송의 시간 넘김)은 reland_wait.go

// relandSubmitter <프로젝트> <큐 이름>: 반송된 제출 기록(원격 refs/merge-failed-meta/<n>)의 host=·term=으로 낸 터미널 주소 —
// 고침 레인이 HC_LANE=<원래>로 내면 사건의 레인 이름은 <원래>라, 낸 터미널은 이것으로만 안다. 못 읽으면 ""
func relandSubmitter(p, n string) string {
	r := repoOf(p, LOCAL)
	if r == "" {
		return ""
	}
	ref := "refs/merge-failed-meta/" + n
	o, rc := run("git", "-C", r, "ls-remote", "origin", ref)
	if rc != 0 || !relandLsHas(o, ref) {
		return ""
	}
	sha, _, _ := strings.Cut(o, "\t")
	if _, rc := run("git", "-C", r, "cat-file", "-e", sha+"^{commit}"); rc != 0 {
		if _, rc := run("git", "-C", r, "fetch", "-q", "--no-tags", "--no-write-fetch-head", "origin", ref); rc != 0 {
			return ""
		}
	}
	s, rc := run("git", "-C", r, "log", "-1", "--format=%s", sha)
	if rc != 0 {
		return ""
	}
	host, term := "", ""
	for _, kv := range strings.Fields(s) {
		if v, ok := strings.CutPrefix(kv, "host="); ok {
			host = v
		} else if v, ok := strings.CutPrefix(kv, "term="); ok {
			term = v
		}
	}
	switch {
	case term == "" || term == "-":
		return ""
	case strings.Contains(term, "/") || host == "" || host == "-" || host == LOCAL:
		return term
	}
	return host + "/" + term
}

// relandLive <레인> <프로젝트> <큐 이름>: 원래 실행의 터미널 주소와 상태 — 살아 있음(연결된 기계에 그 주소·이름 터미널)·닫힘·모름(기계 연결
// 안 됨). 실행으로만 본다 — 작업 트리는 보지 않는다(2026-11-30 사건 1: 자동 제출 뒤 clean이 작업 트리를 지운 몇 초 사이에 판정이 「닫힘」으로
// 흔들려 살아 있는 원래 실행 옆에 -reland가 떴다. 맡김 글이 「작업 트리가 없으면 반송 참조에서 다시 만든다」를 말한다).
// 먼저 반송된 제출 기록의 낸 터미널(이름이 달라도), 다음 실행 기록(OREC), 기록이 없으면 터미널 표에서 같은 이름
func relandLive(lane, p, n string) (string, string) {
	var cs [][3]string
	if sa := relandSubmitter(p, n); sa != "" {
		for _, t := range TERMS {
			if t.Addr == sa && t.Name != "-" {
				cs = append(cs, [3]string{t.M, t.Addr, t.Name})
			}
		}
	}
	sn := len(cs)
	for _, o := range OREC {
		if o.F(owLane) == lane && !strings.HasPrefix(o.F(owAddr), "pending:") {
			cs = append(cs, [3]string{o.F(owMach), o.F(owAddr), lane})
		}
	}
	if len(cs) == sn {
		for _, t := range TERMS {
			if t.Name == lane {
				cs = append(cs, [3]string{t.M, t.Addr, lane})
			}
		}
	}
	unk := false
	for _, c := range cs {
		m, a, ln := c[0], c[1], c[2]
		if m != LOCAL && !connHas(m) {
			unk = true
			continue
		}
		if lalive(a, ln) {
			return a, "살아 있음"
		}
	}
	if unk {
		return "", "모름"
	}
	return "", "닫힘"
}

// relandOne: 반송 하나(큐 이름 n) — 프로젝트를 찾고(원격에 refs/merge-failed/<n>이 아직 있어야), 그 레인의 새 제출이 병합기에 없고 그 줄이
// 떠 있고(bounceGate) 상한 안이면 원래 실행에 맡기거나(살아 있음) 같은 이름으로 다시 띄운다. 원격·큐를 못 읽으면 적지 않고 다음 바퀴에.
// sent: 맡긴 뒤 시간이 넘은 반송(relandPend) — 원래 실행을 다시 보지 않고 다시 띄움, 반송 막힘 풀림 열쇠(:up)는 맡김이 이미 썼다
func relandOne(rf, n, files, base string, r Row, mx int, cnt rlCount, sent bool) {
	lane, owner := r.F(evLane), r.F(evTo)
	if owner == "-" {
		owner = ""
	}
	rec := func(res, name string) {
		if err := appendLine(rf, strings.Join([]string{n, lane, base, res, name, utcnow()}, "\t")); err != nil {
			fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
		}
	}
	// recTell: 결과 줄에 주인·알림글을 함께 적고(등록), 알림은 따로(relandTell — 안 되면 다음 바퀴가 다시).
	// 이 반송의 첫 결정(맡김·다시 띄움)이면 반송 열쇠 + :up을 장부에도(알림을 다음 바퀴가 다시 보낼 때 같은 열쇠)
	recTell := func(res, name, msg string) {
		up := ""
		if !sent {
			up = relandUp(r)
		}
		if err := appendLine(rf, strings.Join([]string{n, lane, base, res, name, utcnow(), dash(owner), msg, dash(up)}, "\t")); err != nil {
			fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
		}
		relandTell(rf, n, lane, base, res, owner, msg, up)
	}
	p, st := relandFind(n)
	switch st {
	case "모름":
		say("다시 맞춤 보류 %s: 원격 refs/merge-failed/%s 를 못 읽음 — 다음 바퀴에", lane, n)
		return
	case "없음":
		say("다시 맞춤 안 함 %s: refs/merge-failed/%s 가 원격에 없다(이미 치움)", lane, n)
		rec("없음", "-")
		return
	}
	// 그 레인의 새 제출이 병합기에 있으면(지금 착지 중·큐에 섬 — 반송은 큐 참조를 같은 원자 push로 지운다) 아무것도 하지 않는다
	switch lr, qr := mqlanding(p, lane), mqueued(p, lane); {
	case lr == 2 || qr == 2:
		say("다시 맞춤 보류 %s: 병합기 큐를 못 읽음 — 다음 바퀴에", lane)
		return
	case lr == 0:
		say("다시 맞춤 안 함 %s: 병합기가 그 레인의 새 제출을 지금 착지 중(refs/merge-failed/%s)", lane, n)
		rec("착지 중", "-")
		return
	case qr == 0:
		say("다시 맞춤 안 함 %s: 그 레인의 새 제출이 병합기 큐에 있다(refs/merge-failed/%s)", lane, n)
		rec("다시 냄", "-")
		return
	}
	if !bounceGate(n, lane, p, rec, recTell) {
		return
	}
	why := "rebase 충돌"
	if files == "" {
		why = bounceWhy(r.F(evMsg))
	}
	if k := cnt.others(base, n); k >= mx {
		msg := fmt.Sprintf("%s 병합기 "+why+"로 또 반송 — 자동 다시 맞춤 %d번 넘음, 지휘 판단 (refs/merge-failed/%s, 충돌 %s)", lane, mx, n, files)
		if aesc(lane, dash(owner), msg, "hf:reland:"+n) == 0 {
			rec("상한", "-")
		}
		return
	}
	rule := relandDocsRule(p)
	cnt.add(base, n) // 같은 바퀴의 같은 바탕 다음 반송이 이것을 센다(맡김이든 다시 띄움이든 반송 하나에 한 번)
	if !sent && relandSend(rf, n, files, base, lane, p, r, rule, recTell) {
		return
	}
	bounceRelaunch(n, lane, base, why, files, rule, r, recTell)
}

// relandSend: 원래 실행이 살아 있으면 그 터미널에 맡김 한 줄 — 참이면 끝(보냈거나 결과 모름이라 기다림, 적지 못해 다음 바퀴에), 거짓이면
// 다시 띄움으로(닫힘·모름·받는 쪽이 셸만 남음)
func relandSend(rf, n, files, base, lane, p string, r Row, rule string, recTell func(string, string, string)) bool {
	a, st := relandLive(lane, p, n)
	switch st {
	case "모름":
		say("다시 맞춤 %s: 원래 레인이 살아 있는지 모름 — 같은 이름 다시 띄움으로(띄우기가 같은 이름 옛 실행을 본다)", lane)
		return false
	case "닫힘":
		return false
	}
	msg := relandSendMsg(files, n)
	if m := wdEvRe.FindStringSubmatch(r.F(evMsg)); m != nil { // 지휘가 거둠 — 병합기 로그가 아니라 그 까닭을
		msg = fmt.Sprintf("%s(refs/merge-failed/%s) — origin/main으로 rebase하고 그 까닭을 고쳐 커밋한 뒤 hc-lane land main 다시", m[1], n)
	}
	if rule != "" { // hc send 글은 한 줄 — 규칙 줄마다 「 / 」
		var ls []string
		for _, l := range lines(rule) {
			if l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- ")); l != "" {
				ls = append(ls, l)
			}
		}
		msg += " — 이 저장소의 문서 규칙: " + strings.Join(ls, " / ")
	}
	// 받는 쪽이 셸만 남음·서비스 터미널이면(확인된 안 보냄) 기다릴 것 없이 다시 띄움으로 — 「보냄」을 적지 않는다
	t, found, gerr := hcGet(a)
	if b := hcjson.SendBlocked(t, found, gerr); b != "" {
		say("다시 맞춤 %s: 원래 레인(%s) 받는 쪽 %s — 보내지 않고 같은 이름 다시 띄움으로", lane, a, b)
		return false
	}
	// 보내기 전에 시도를 반송 ID(n)로 「보냄」에 적는다 — hc send가 받은 뒤 응답을 잃으면(255) 받았는지 모르는데 같은 바퀴에
	// 다시 띄움까지 해 두 실행이 같은 일을 했다(재감사2 fill/R-215). 적은 뒤에는 다음 바퀴들이 relandPend로 원래 실행의
	// 다시 냄을 대조한다(보내지는 않음). 적지 못하면 보내지도 띄우지도 않고 다음 바퀴에
	if err := appendLine(rf, strings.Join([]string{n, lane, base, "보냄", a, utcnow()}, "\t")); err != nil {
		say("다시 맞춤 보류 %s: 보냄 기록을 못 씀(%v) — 다음 바퀴에", lane, err)
		return true
	}
	if !auSendTo(a, msg, t, found, gerr) {
		say("다시 맞춤 %s: 원래 레인(%s)에 hc send 결과 모름(실패·응답 잃음) — 받았을 수 있어 %d분 동안 그 레인의 다시 냄을 본다", lane, a, relandWait())
		return true
	}
	kind := "병합기 rebase 충돌 반송(refs/merge-failed/" + n + ", 충돌 " + files + ")"
	if files == "" {
		kind = "병합기 반송(refs/merge-failed/" + n + ", " + bounceWhy(r.F(evMsg)) + ")"
	}
	recTell("보냄", a, fmt.Sprintf("원래 레인에 보냄 %s(%s) — %s, %d분 안에 다시 안 내면 그 실행을 보고 같은 이름으로 다시 띄움", lane, a, kind, relandWait()))
	return true
}

// relandFind <큐 이름>: 병합기 설정 프로젝트 가운데 원격에 refs/merge-failed/<n>이 있는 것. 있음·없음·모름(원격을 못 읽은 프로젝트가 있음)
func relandFind(n string) (string, string) {
	var ps []string
	for _, f := range confRows("merger") {
		if len(f) >= 2 {
			ps = append(ps, f[1])
		}
	}
	unk := false
	for _, p := range uniq(ps) {
		r := repoOf(p, LOCAL)
		if r == "" {
			unk = true
			continue
		}
		ref := "refs/merge-failed/" + n
		o, rc := run("git", "-C", r, "ls-remote", "--exit-code", "origin", ref)
		if rc == 2 && o == "" { // --exit-code: 맞는 참조가 없다고 확정
			continue
		}
		if rc == 0 && relandLsHas(o, ref) {
			return p, "있음"
		}
		unk = true // 종료 0이 아님·빈·잘린·꼴 틀린 출력·요청한 이름 없음 — 모름(R-15)
	}
	if unk {
		return "", "모름"
	}
	return "", "없음"
}

var relandLsLine = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?\t(\S+)$`)

// relandLsHas: ls-remote 출력이 온전한 줄(「<40/64자 16진>\t<참조>」, 끝 줄바꿈)로만 되어 있고 그 가운데 요청한 참조가 정확히 있나
func relandLsHas(o, ref string) bool {
	if !strings.HasSuffix(o, "\n") {
		return false
	}
	hit := false
	for _, l := range strings.Split(strings.TrimSuffix(o, "\n"), "\n") {
		m := relandLsLine.FindStringSubmatch(l)
		if m == nil {
			return false
		}
		hit = hit || m[2] == ref
	}
	return hit
}

// relandDocsRuleFile: 저장소마다 둘 수 있는 문서 규칙(범용 — 글은 그 저장소가 정한다)
const relandDocsRuleFile = ".claude/herdr-docs-rule.md"

// relandDocsRule <프로젝트>: 대상 저장소 기본 가지의 문서 규칙 글(2026-11-22 docs-rule-guard — docs-split 뒤 README에서 부딪힌
// 다시 맞춤 레인이 저장소 문서 규칙을 몰라 README에 글을 되돌려 넣을 수 있었다). 없으면(빈 파일도) ""; 저장소·기본 가지·파일을
// 못 읽으면 경고 한 줄 뒤 "" — 규칙 없이 지금처럼 맡기거나 띄운다
func relandDocsRule(p string) string {
	repo := repoOf(p, LOCAL)
	ref, ok := "", repo != ""
	if ok {
		ref, ok = projectRef(repo)
	}
	if ok {
		o, rc := run("git", "-C", repo, "ls-tree", "--name-only", ref, "--", relandDocsRuleFile)
		switch {
		case rc == 0 && sub(o) == "":
			return ""
		case rc == 0 && sub(o) == relandDocsRuleFile:
			if b, rc := run("git", "-C", repo, "show", ref+":"+relandDocsRuleFile); rc == 0 {
				return strings.TrimSpace(b)
			}
		}
	}
	say("알림: 다시 맞춤에 문서 규칙을 못 붙임 — 프로젝트 %s 기본 가지의 %s 를 못 읽음", p, relandDocsRuleFile)
	return ""
}

// relandSendMsg: 살아 있는 원래 실행에 보내는 맡김 한 줄. 작업 트리가 없으면(자동 제출·착지 절차의 clean이 지웠다) 반송 참조에서 다시
// 만든다. 전체 검증은 넣지 않는다(conflict-fast C, 2026-11-23 — 레인 쪽 전체 검증 뒤 병합기가 같은 전체 검증을 또 돌았다. 기본 브랜치
// 관문은 병합기 검증 그대로)
func relandSendMsg(files, n string) string {
	wt := "hc-fill: 이 반송은 네가 고친다(다른 실행은 띄우지 않는다). 작업 트리가 없으면 git worktree add 로 refs/merge-failed/" + n + " 에서 다시 만든다 — "
	if files == "" {
		return wt + fmt.Sprintf("병합기 반송(충돌 아닌 착지 실패, refs/merge-failed/%s — 병합기 사건의 로그를 본다) — origin/main으로 rebase하고 그 실패만 고쳐 커밋한 뒤 hc-lane land main 다시", n)
	}
	return wt + fmt.Sprintf("병합기 반송(rebase 충돌 %s, refs/merge-failed/%s) — origin/main으로 rebase해(병합기 사건에 「다시 맞추기: git rebase --onto …」가 있으면 그 줄대로) 양쪽 살려 풀고 푼 파일 둘레의 빌드·시험만 돌린 뒤 hc-lane land main 다시(전체 검증은 병합기가 돈다)", files, n)
}
