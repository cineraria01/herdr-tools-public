package main

// 결과 정리(bash mdone·mfail·mfretry·mjrec·mjonce): 원격 참조 정리 → 병합기 일지 → 보낼 함(out/) → 사건·레인 알림(notify.go).

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/gitx"
	"herdr-tools/internal/mergerstate"
)

// 사건 줄과 같은 다듬기(internal/events)
var (
	utc  = events.UTC
	flat = events.Flat
	bcut = events.Bcut
)

// awkNum: awk의 「문자열+0」 — 앞의 숫자만, 없으면 0
func awkNum(s string) float64 {
	s = strings.TrimLeft(s, " \t")
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	n, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0
	}
	return n
}

func dashIf(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// jrec: 병합기 일지 …/hc-lane/merger-journal.tsv에 제출마다 한 줄(13칸): 적은 시각 · 큐 이름 · 레인 · 제출 ID · 작업 ID · 제출 시각 ·
// 묶음 크기 · 착지 시작 · 착지 끝 · 결과(착지|돌려보냄, 그 밖의 바퀴는 jround.go의 값) · 후보 SHA(돌려보냄은 -) · 까닭 · 기록 폴더. 한 번 O_APPEND(1000바이트 안)
func (m *M) jrec(mt meta, n, ln, result, cand, why string) bool {
	return m.jline(mt, n, ln, result, cand, why, m.ls0, m.ls1, m.mbn)
}

// jline: jrec의 한 줄 — 시작·끝(유닉스 초, 0 = 모름)과 묶음 크기를 받는다
func (m *M) jline(mt meta, n, ln, result, cand, why string, s0, s1 int64, bn string) bool {
	t0, t1, sub := "-", "-", ""
	if s0 != 0 {
		t0 = utc(time.Unix(s0, 0))
	}
	if s1 != 0 {
		t1 = utc(time.Unix(s1, 0))
	}
	head, _, _ := strings.Cut(n, "-")
	if sec, err := strconv.ParseInt(head, 10, 64); err == nil {
		sub = utc(time.Unix(sec, 0))
	}
	// 13칸 = 이 병합기의 기록 폴더(mergerstate.CloneCol — 한 기계의 병합기들이 일지를 함께 쓴다, ht-merger-record-one)
	line := strings.Join([]string{utc(time.Now()), n, ln, dashIf(mt.id), dashIf(mt.job), sub, dashIf(bn), t0, t1, result, cand, bcut(300, flat(why)), dashIf(flat(m.mj))}, "\t") + "\n"
	f, err := os.OpenFile(gEvdir+"/merger-journal.tsv", os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o666)
	if err == nil {
		_, err = f.WriteString(line)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 병합기 일지를 쓰지 못했다")
		return false
	}
	return true
}

// jonce: 같은 큐 이름·제출 ID·결과의 일지 줄이 없을 때만 적는다(끊긴 실행을 다음 바퀴가 다시 정리해도 한 줄). 읽기 실패면 false
func (m *M) jonce(mt meta, n, ln, result, cand, why string) bool {
	path := gEvdir + "/merger-journal.tsv"
	if _, err := os.Stat(path); err == nil {
		f, err := os.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			c := strings.Split(sc.Text(), "\t")
			if len(c) >= 10 && c[1] == n && c[3] == dashIf(mt.id) && c[9] == result {
				return true
			}
		}
		if sc.Err() != nil {
			return false
		}
	}
	return m.jrec(mt, n, ln, result, cand, why)
}

// done <큐> <제출 SHA> <레인> <기록 SHA|-> <들어간 후보 C> <까닭> [claim]: 기본 브랜치가 C를 담은 뒤의 정리 — 한 번의 원자 push로,
// 원격에 지금 남은 것만: 기록을 refs/merge-done/<레인>으로, 큐 표식·lane 가지·기록은 그 제출 값일 때만 lease로 지우고, 제출 ID·작업
// 표식이 없으면 C로, 레인 표식 refs/hc-landed/<레인>/<초>. 정리가 확인된 뒤에만 결과 사건을 보낼 함에. 0 끝 · 1 망 오류·거절(일지를
// 두고 다음 바퀴) · 2 claim인데 큐가 이 제출 것이 아님
func (m *M) done(q, s, ln, rec, C, why string, claim bool) int {
	n := strings.TrimPrefix(q, "refs/merge-queue/")
	rec = strings.TrimPrefix(rec, "-")
	mt, ok := readMeta(rec, s)
	if !ok {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 제출 기록(%s)을 읽지 못했다 — 다음 바퀴에\n", n)
		return 1
	}
	if strings.HasPrefix(mt.verdict, "mr-") { // 병합 쪽 풀이(resolve.go)가 감사받아 다시 넣은 제출
		why += ", 풀이 착지(병합 쪽 풀이 판정 " + mt.verdict + ")"
	}
	dn := rec
	if dn == "" {
		dn = C
	}
	sidref, lanep := "", "refs/hc-landed/"+ln+"/"
	if mt.id != "" {
		sidref = "refs/hc-landed/" + mt.id
	}
	hl := prLane(m.qs, ln) // PR 머리 레인(원래 PR을 이어 쓰는 레인이면 원래 — prhead.go)
	qa := []string{"origin", q, "refs/heads/lane/" + ln, "refs/merge-queue-meta/" + n, "refs/merge-done/" + ln, lanep + "*", prRef(hl)}
	if sidref != "" {
		qa = append(qa, sidref)
	}
	if mt.jobref != "" {
		qa = append(qa, mt.jobref)
	}
	rr, rc := lsRemote(qa...)
	if rc != 0 {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 정리할 참조를 보지 못했다(git ls-remote) — 다음 바퀴에 일지로 판정")
		return 1
	}
	tip := refsha(rr, q)
	ownmeta := refsha(rr, "refs/merge-queue-meta/"+n) == rec
	if claim && !(tip == s && ownmeta) {
		return 2
	}
	olddone := refsha(rr, "refs/merge-done/"+ln)
	current := ownmeta && (rec != "" || tip == s)
	var p []string
	if olddone != dn && (olddone == "" || current) {
		p = append(p, dn+":refs/merge-done/"+ln, "--force-with-lease=refs/merge-done/"+ln+":"+olddone)
	}
	if ownmeta {
		if tip == s {
			p = append(p, ":"+q, "--force-with-lease="+q+":"+s)
		}
		if refsha(rr, "refs/heads/lane/"+ln) == s {
			p = append(p, ":refs/heads/lane/"+ln, "--force-with-lease=refs/heads/lane/"+ln+":"+s)
		}
		if rec != "" {
			p = append(p, ":refs/merge-queue-meta/"+n, "--force-with-lease=refs/merge-queue-meta/"+n+":"+rec)
		}
	}
	if sidref != "" && refsha(rr, sidref) == "" {
		p = append(p, C+":"+sidref)
	}
	if mt.jobref != "" && mt.jobref != sidref && refsha(rr, mt.jobref) == "" {
		p = append(p, C+":"+mt.jobref)
	}
	// 레인 표식: 이 제출 뒤(큐 이름의 초 이후)에 C로 둔 것이 이미 있으면 다시 두지 않는다
	head, _, _ := strings.Cut(n, "-")
	have := false
	for _, line := range strings.Split(rr, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == C && strings.HasPrefix(f[1], lanep) && awkNum(f[1][len(lanep):]) >= awkNum(head) {
			have = true
		}
	}
	if !have {
		p = append(p, fmt.Sprintf("%s:%s%d", C, lanep, time.Now().Unix()))
	}
	if len(p) > 0 && runQ(append([]string{"push", "-q", "--atomic", "--porcelain", "origin"}, p...)...) != 0 {
		fmt.Fprintf(os.Stderr, "hc-lane merger: %s 의 큐·lane·기록 참조를 정리하지 못했다(git push) — 다음 바퀴에 일지로 판정\n", ln)
		return 1
	}
	removeQuiet(m.mj + "/" + ln + ".tr")
	if !m.jonce(mt, n, ln, "착지", C, why) {
		return 1
	}
	msg := fmt.Sprintf("%s — 제출 %s, %s%s", why, first8(s), mt.key(n), mt.infoTail()) + prNote(rr, m.qs, hl, s, C)
	if !m.outbox(mt, n, "착지", C, msg, ln) {
		return 1
	}
	m.send(n)
	fmt.Printf("hc-lane merger: %s 착지 %s (%s)\n", ln, first8(C), why)
	return 0
}

// 반송 까닭 분류(ht-requeue-env, 2026-11-30 — 도구·환경 탓 반송을 hc-fill requeue가 「검증 실패 반송이 아니다」로 거절해 지휘가 레인에게
// 다시 내라고 하거나 rm·add 했다). 병합기가 반송 글을 쓸 때 여기 한 곳(bounceCause)에서만 가르고, 제출 탓이 아닌 반송에는 반송 참조 뒤에
// 다시 넣기 표시(mergerstate.RequeueMark)를 붙인다 — hc-fill requeue는 그 표시만 본다(까닭 글을 다시 읽어 가르지 않는다)
type cause int

const (
	causeSubmit cause = iota // 제출 탓(충돌·풀이가 못 풂·이름 꼴·착지 스크립트 들임) — 고쳐 다시 제출(충돌은 hc-fill 다시 맞춤)
	causeVerify              // 검증 실패 — 진짜일 수도, 부하·흔들림의 거짓일 수도
	causeEnv                 // 도구·환경 탓 — 제출과 무관, 그 기계를 고친 뒤 같은 커밋 그대로
)

var verifyFail = regexp.MustCompile(`^착지 실패\(종료 1[,)]`)

// envTrans·envResolve: 도구·환경 탓 반송 까닭의 조각 — 일시 실패 상한(judge.go: 「착지 실패(종료 <코드><envTrans>)」 — 종료 75 기다림
// 상한·준비 훅 실패, 4 push 거절 횟수, 124 시간 넘김, 원격 받기 실패 로그)과, 충돌 반송 가운데 병합 쪽 풀이를 병합기 쪽 사정으로 못 한 것
// (resolve.go conflictTake·giveUp — 에이전트가 못 풂·시간 넘김·감사 지적은 제출 탓 그대로). TestBounceCauseSources가 이 글자들이 병합기
// 코드에 있는지 본다
var (
	envTrans   = ", 일시 실패가 3번 넘음"
	envResolve = map[string][]string{
		" — 병합 쪽 풀이 안 함: ": {"풀이 폴더를 만들지 못함", "풀이 작업 트리를 만들지 못함", "풀이 상태를 쓰지 못함"},
		" — 병합 쪽 풀이 못 함: ": {"풀이 준비 글을 쓰지 못했다", "푸는 에이전트를 못 띄움", "풀이 감사를 못 띄움", "풀이 상태를 쓰지 못했다", "모르는 풀이 단계"},
	}
)

// bounceCause: 반송 까닭 글 why의 분류. 풀이 까닭은 마지막 풀이 머리 뒤만 본다(충돌 파일 이름이 흉내 내도)
func bounceCause(why string) cause {
	head, _, _ := strings.Cut(why, ")")
	if strings.HasPrefix(head, "착지 실패(종료 ") && strings.HasSuffix(head, envTrans) {
		return causeEnv
	}
	for pre, rs := range envResolve {
		i := strings.LastIndex(why, pre)
		if i < 0 {
			continue
		}
		for _, r := range rs {
			if strings.HasPrefix(why[i+len(pre):], r) {
				return causeEnv
			}
		}
	}
	if verifyFail.MatchString(why) {
		return causeVerify
	}
	return causeSubmit
}

// requeueHint: 반송 글에 붙일 다시 넣기 길(제출 탓이면 빈 값)
func requeueHint(ln, why string) string {
	switch bounceCause(why) {
	case causeVerify:
		return " — 거짓 실패(부하·흔들림)면 " + mergerstate.RequeueMark(ln) + ", 진짜 실패면 고쳐 다시 제출"
	case causeEnv:
		return " — 도구·환경 탓(제출 탓 아님): 그 기계를 고친 뒤 " + mergerstate.RequeueMark(ln) + "(같은 커밋 그대로 줄 끝에)"
	}
	return ""
}

// failKey: 반송(막힘) 사건의 결과 열쇠(12칸) — 자동 다시 맞춤이 받으면 이 열쇠 + :up(notify.go outbox)
func failKey(n string) string { return "hc-merger-fail:" + n }

// failRoom: 반송 사건(send → hc-lane report)의 한 줄 칸(7칸)에 남는 바이트 — 사건 쓰기 상한(events.Record·MaxLine)에서 함께 적힐
// 다른 칸을 뺀 값. 병합기가 아는 칸(기계·이 터미널·레인·받는 지휘·키, report의 발행 실행 <터미널>@<created_ms>)은 그 값으로, 적는 쪽이
// 정하는 숫자(turn·created_ms)는 밀리초 시각 자리만큼 넉넉히 본다
func (m *M) failRoom(mt meta, n, ln string) int {
	now := time.Now()
	ms := strconv.FormatInt(now.UnixMilli(), 10)
	tid := os.Getenv("HC_TERMINAL_ID")
	run := os.Getenv("HC_LANE_JOB")
	if run == "" {
		run = tid + "@" + ms
	}
	owner := mt.owner
	if owner == "" {
		owner = "*"
	}
	if mt.ownerRun != "" {
		owner += "@" + mt.ownerRun
	}
	e := events.Event{Time: utc(now), Machine: m.mme, Term: tid, Lane: ln, State: "막힘", SHA: "-", Turn: ms, To: mt.owner,
		Run: run, Owner: owner, Key: failKey(n), Repo: os.Getenv("HC_LANE_REPO_ID")}
	return events.MaxLine - (len(e.Record()) - len("-")) // 빈 한 줄 칸은 「-」로 적힌다
}

// fitWhy: 까닭을 room 바이트 안으로 — 넘치면 앞을 남기고 「 …」로 줄였다고 적는다(머리 「착지 실패(종료 3, 충돌 …) — 」는 앞에 있어 남는다)
func fitWhy(why string, room int) string {
	if len(why) <= room {
		return why
	}
	return bcut(room-len(" …"), why) + " …"
}

// fail <큐> <제출 SHA> <레인> <기록 SHA|-> <로그|-> <까닭>: 큐 표식을 refs/merge-failed/<이름>, 기록을 refs/merge-failed-meta/<이름>으로
// 한 번의 원자 push로 옮기고(lane 가지는 둠) 막힘 사건. 옮기기 전에 할 일을 fail/<이름>에 적어 원격을 못 보면 다음 바퀴에 다시 —
// 그동안 그 제출만 건너뛴다. false = 아직 못 옮김
func (m *M) fail(q, s, ln, rec, lg, why string) bool {
	n := strings.TrimPrefix(q, "refs/merge-queue/")
	fr := "refs/merge-failed/" + n
	rec, lg = strings.TrimPrefix(rec, "-"), strings.TrimPrefix(lg, "-")
	mt, ok := readMeta(rec, s)
	if !ok {
		// 이름 꼴이 틀린 항목은 기록이 맞지 않아도 반송한다(그 큐만 막히지 않게)
		if !strings.HasPrefix(why, "큐 이름 꼴이 아니다") {
			fmt.Fprintf(os.Stderr, "hc-lane merger: 제출 기록(%s)을 읽지 못했다 — 다음 바퀴에\n", n)
			return false
		}
		mt = meta{}
	}
	_, perr := os.Stat(m.mj + "/fail/" + n)
	retry := perr == nil // 앞서 이 반송을 시도함(fretry·같은 바퀴 다시) — 그 시도가 이미 옮겼을 수 있다
	pending := strings.Join([]string{q, s, ln, dashIf(rec), dashIf(lg), flat(why)}, "\n") + "\n"
	if err := writeVia(m.mj+"/fail/"+n, pending); err != nil {
		die("merger: 돌려보낼 일을 적지 못했다")
	}
	logTail := ""
	if lg != "" {
		logTail = ", 로그 " + lg
	}
	// 꼬리(원본·기준·제출 ID·반송 참조, 제출 탓이 아닌 반송의 다시 넣는 길 — bounceCause, 로그 경로)는 늘 사건 한 줄 칸에 남는다: 넘치면
	// 앞의 까닭만 줄인다(까닭이 어디서 왔든 — hc-fill 다시 맞춤·requeue가 꼬리를 읽는다, ht-bounce-msg-tail)
	tail := fmt.Sprintf(" — 원본 %s, 기준 %s, %s%s, %s 로 옮김(lane/%s 는 그대로)%s%s", first8(s), first8(dashIf(m.B)), mt.key(n), mt.infoTail(), fr, ln,
		requeueHint(ln, why), logTail)
	room := m.failRoom(mt, n, ln)
	ob := "병합기: " + fitWhy(why, room-len("병합기: ")-len(tail)) + tail
	// 착지의 실패 줄 요약(landlog.go)은 로그 경로 뒤에 빈칸으로 — 경로를 읽는 쪽(hc-fill 「, 로그 (\S+)」)이 그대로 읽고, 사건 한 줄에서
	// 잘리면 요약부터 잘린다
	if lg != "" {
		ob += failNote(lg, max(160, room-len(ob)))
	}
	// 옮길 제출 객체가 이 클론에 아직 없으면(큐를 받기 전에 반송 — 이름 꼴) 그 큐 참조를 받는다
	if runQ("cat-file", "-e", s+"^{commit}") != 0 && fetchr(true, "-q", "origin", "+"+q+":refs/hc-merger/q/"+n) != 0 {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 실패한 제출 %s 를 받지 못했다(git fetch) — 다음 바퀴에 다시\n", q)
		return false
	}
	p := []string{s + ":" + fr, ":" + q, "--force-with-lease=" + fr + ":", "--force-with-lease=" + q + ":" + s}
	qm, fm := "refs/merge-queue-meta/"+n, "refs/merge-failed-meta/"+n
	if rec != "" {
		p = append(p, rec+":"+fm, ":"+qm, "--force-with-lease="+fm+":", "--force-with-lease="+qm+":"+rec)
	}
	var po bytes.Buffer
	if gitx.Run("", &po, nil, append([]string{"push", "-q", "--atomic", "--porcelain", "origin"}, p...)...) != 0 {
		rb, rc := lsRemote("origin", q, qm, fr, fm)
		if rc != 0 {
			fmt.Fprintf(os.Stderr, "hc-lane merger: 실패한 제출을 옮겼는지 확인하지 못했다(%s) — 다음 바퀴에 다시\n", q)
			return false
		}
		// 처음 시도인데 서버가 거절했으면(--porcelain 「!」 줄) 응답 끊김이 아니다 — 같은 이름으로 옮겨진 것은 지휘가 거둔 것(hc-fill withdraw).
		// 다시 하는 시도면 앞 시도가 옮긴 것이다(그때는 거절이 당연하다)
		rejected := strings.HasPrefix(po.String(), "!") || strings.Contains(po.String(), "\n!")
		switch {
		case refsha(rb, fr) == s && refsha(rb, fm) == rec && (!rejected || retry): // 응답만 끊김·앞 시도가 옮김
		case refsha(rb, q) == s && refsha(rb, qm) == rec:
			fmt.Fprintf(os.Stderr, "hc-lane merger: 실패한 제출 %s 를 %s 로 옮기지 못했다 — 다음 바퀴에 다시\n", q, fr)
			return false
		default: // 철회·다른 병합기의 착지 — 반송 사건을 쓰지 않는다
			if err := os.Remove(m.mj + "/fail/" + n); err != nil && !errors.Is(err, os.ErrNotExist) {
				return false
			}
			return true
		}
	}
	if !m.jonce(mt, n, ln, "돌려보냄", "-", why) || !m.outbox(mt, n, "막힘", "-", ob, ln) {
		return false
	}
	removeQuiet(m.mj + "/fail/" + n)
	removeQuiet(m.mj + "/" + ln + ".tr")
	m.send(n)
	fmt.Fprintf(os.Stderr, "hc-lane merger: %s 실패 — %s → %s\n", ln, why, fr)
	return true
}

// fretry: 옮기다 멈춘 돌려보내기를 다시(못 하면 그 제출만 계속 건너뜀). 깨진 기록은 버린다 — 그 제출은 큐에 그대로라 다시 판정된다
func (m *M) fretry() {
	des, err := os.ReadDir(m.mj + "/fail")
	if err != nil {
		m.listFail("돌려보낼 일", err)
		return
	}
	for _, d := range des {
		name := d.Name()
		if !d.Type().IsRegular() || strings.HasSuffix(name, ".tmp") {
			continue
		}
		f := m.mj + "/fail/" + name
		v, err := readLinesE(f, 6)
		if err != nil {
			// 읽기 실패는 깨진 기록이 아니다 — 원격 반송이 끝났어도 막힘 사건이 아직일 수 있으니 지우지 않고 다음 바퀴에(E07)
			fmt.Fprintf(os.Stderr, "hc-lane merger: 돌려보낼 기록 %s 를 읽지 못했다 — 두고 다음 바퀴에: %v\n", name, err)
			m.mer = true
			continue
		}
		q, s, ln, rec, lg, why := v[0], v[1], v[2], v[3], v[4], v[5]
		if !strings.HasPrefix(q, "refs/merge-queue/") || len(q) == len("refs/merge-queue/") ||
			strings.TrimPrefix(q, "refs/merge-queue/") != name || !sha40.MatchString(s) || ln == "" || why == "" {
			fmt.Fprintf(os.Stderr, "hc-lane merger: 돌려보낼 기록 %s 이 깨졌다 — 버리고 큐에서 다시 판정\n", name)
			removeQuiet(f)
			continue
		}
		if !m.fail(q, s, ln, rec, lg, why) {
			m.mer = true
		}
	}
}

// listFail: fail/·out/ 목록을 못 읽음(R-C07) — 폴더가 없으면 남은 일도 없다. 그 밖의 오류는 못 본 것이 있음(--once 75, 다음 바퀴에 다시)
func (m *M) listFail(what string, err error) {
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	fmt.Fprintf(os.Stderr, "hc-lane merger: %s 목록을 읽지 못했다 — 두고 다음 바퀴에: %v\n", what, err)
	m.mer = true
}

// readLines: 파일 앞 n줄(read -r처럼 앞뒤 빈칸·탭을 뺌). 모자라거나 못 읽으면 빈 값
func readLines(path string, n int) []string {
	v, _ := readLinesE(path, n)
	return v
}

// readLinesE: readLines에 읽기 오류(파일이 없음·권한 등 — 「깨진 기록」과 가른다)
func readLinesE(path string, n int) ([]string, error) {
	v := make([]string, n)
	b, err := os.ReadFile(path)
	if err != nil {
		return v, err
	}
	lines := strings.Split(string(b), "\n")
	for i := 0; i < n && i < len(lines); i++ {
		if i == len(lines)-1 && lines[i] == "" {
			break
		}
		v[i] = strings.Trim(lines[i], " \t")
	}
	return v, nil
}
