package main

// 끝난 레인(2026-11-26 ht-fill-status-done — status가 848줄이었다: 244시간 전 「되돌려줌」까지 모두 나오고, 하루 넘게 전에 착지한
// 레인 80개가 아직 「감사 통과 — 대기열이 제출함」이었으며 「넣은 뒤」가 끝난 뒤에도 늘었다).
// 2026-12-01 ht-row-end-state부터 끝은 줄의 끝 칸 하나(rowend.go — run 바퀴의 rowEndJudge가 적고 화면은 rowEnd만 읽는다). 여기 함수들은
// 그 판정의 재료다: 착지 표식 refs/hc-landed/<레인>/<초>(stMarks·stEnd — 옛 줄 옮기기), 반송 참조(stFailed)·반송 끝(stBounce — 화면은
// 아직 열린 반송의 글만 쓴다), 되돌려준 시각(stSentAt). 끝난 줄의 「넣은 뒤」는 끝 시각에서 멈추고, 끝난 지 state_done분(상태 한 장이
// 끝난 레인을 숨기는 손잡이 — 같은 값·같은 비교 stOld)이 넘은 줄은 기본 표에서 빠진다(--all은 모두).

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"herdr-tools/internal/tri"
)

// stMark: 레인의 가장 늦은 착지 표식 — 초와 그 표식이 가리키는 커밋
type stMark struct {
	Sec int64
	SHA string
}

// stMarks: ls-remote 출력에서 레인마다 가장 늦은 착지 표식(제출 ID 표식 refs/hc-landed/<ID>는 레인 칸이 없어 빠진다)
func stMarks(out string) map[string]stMark {
	m := map[string]stMark{}
	for _, l := range lines(out) {
		f := fields(l)
		if len(f) != 2 || !landedRe.MatchString(f[1]) {
			continue
		}
		rest := strings.TrimPrefix(f[1], "refs/hc-landed/")
		i := strings.LastIndexByte(rest, '/')
		lane, sec := rest[:i], int64(num(rest[i+1:]))
		if sec >= m[lane].Sec {
			m[lane] = stMark{sec, f[0]}
		}
	}
	return m
}

// stEnd: 떠 있는(up) 줄의 착지 — 병합기 줄에 없고(다시 낸 제출이 줄에 있으면 아직 안 끝남) 이 줄 접수 뒤의 표식이 있으면
// 「<sha 8> <월-일 시:분>」과 그 초. 아니면 빈 값·0
// ponytail: 표식이 기본 브랜치의 조상인지는 안 본다(status는 fetch하지 않는다) — 표식은 기본 브랜치 push와 한 원자 push다
func stEnd(r Row, pos int, mk map[string]stMark) (string, int64) {
	m, ok := mk[r.F(qName)]
	s, sok := sinceOf(r)
	if pos > 0 || !ok || !sok || m.Sec < int64(num(s)) {
		return "", 0
	}
	return head(m.SHA, 8) + " " + time.Unix(m.Sec, 0).Format("01-02 15:04"), m.Sec
}

var mfNameRe = regexp.MustCompile(`^refs/merge-failed/([0-9]{10})-(.+)$`)

// stFailed: ls-remote 출력에서 레인마다 가장 늦은 반송 참조 refs/merge-failed/<초>-<레인>의 초
func stFailed(out string) map[string]int64 {
	m := map[string]int64{}
	for _, l := range lines(out) {
		if f := fields(l); len(f) == 2 {
			if x := mfNameRe.FindStringSubmatch(f[1]); x != nil && int64(num(x[1])) > m[x[2]] {
				m[x[2]] = int64(num(x[1]))
			}
		}
	}
	return m
}

// stBounce: 떠 있는(up) 줄의 반송 뒤 글·끝난 초·끝남, 아니면 빈 값. 병합기 줄에 없음이 확인됐고(pos 0 — 줄에 있음·줄을 못 읽음 = 모름이면
// 빈 값) 이 줄 접수 뒤의 반송이 ① 장부(reland.tsv)의 그 레인 마지막 반송(bnLast — 끝은 bounceEnd 한 곳이 적는다, bounce.go)이 끝 「착지 <이름>」
// (→ 「반송됨 → <이름> 착지」)이나 이미 main(→ 「반송됨 — 이미 main」)이면 끝난 줄(opsstate.Ended가 이 글을 끝으로 읽는다), 닫힘 그만둠(장부
// 상한 포함 — 지휘에 막힘이 갔다)은 「반송됨 — 그만둠(<까닭>)」 끝(살아서 일하는 실행이 있으면 아님), 이어받기 줄이 주인이면 그 줄이 착지하기
// 전까지 「반송됨 — <줄> 가 다시 맞춤 중」(끝 아님 — 겹침 소유와 같은 뜻), 그 밖의 열린 반송(원래 레인·다시 띄운 실행이 고침)은 빈 값 — 반송의
// 상태(bounce_state.go)만 읽는다 ② 장부에 그 레인 줄이 없는 반송(방금 반송돼 처리 전·다시 맞춤 꺼짐·옛 줄 — failed가 nil이면 안 봄): 원격 반송
// 참조가 있고 마지막 사건이 정리됨이고 터미널이 없으면 bounceEnd로 끝을 보고, 아니면 다음 바퀴가 다시 띄울지(stBounceNext) — 끝난 줄로 세지도
// 숨기지도 않는다(모름을 끝남으로 읽지 않는다)
func stBounce(r Row, pos int, led []Row, failed map[string]int64, last Row, live string, see stSee) (string, int64, bool) {
	s, ok := sinceOf(r)
	if pos != 0 || !ok {
		return "", 0, false
	}
	name, since := r.F(qName), int64(num(s))
	if b, ok := bnLast(bnLedger(led), name, since); ok && b.What != "" { // 반송의 상태(bounce_state.go)만 읽는다
		var end int64
		if t, err := time.Parse("2006-01-02T15:04:05Z", b.LastAt); err == nil {
			end = t.Unix()
		}
		switch {
		case b.over() && strings.HasPrefix(b.Why, "착지 "):
			return "반송됨 → " + strings.TrimPrefix(b.Why, "착지 ") + " 착지", end, true
		case b.over():
			return "반송됨 — 이미 main", end, true
		case b.St == bsClosed && b.Close == bcQuit && stLiveIdle(live): // 지휘에 막힘이 갔다 — 살아서 일하는(모름 포함) 실행이 있는 줄은 끝으로 적지 않는다
			return "반송됨 — 그만둠(" + b.Why + ")", end, true
		case b.St == bsFixing && b.OwnerRow: // 이어받기 줄(옛 판 다시 맞춤 줄 포함) — 그 줄이 착지해야 끝(bounceEnd)
			b.Arg = b.Owner
			q := qrow(b.Arg)
			if q != nil && q.F(qState) == "up" && (see.Alive == nil || see.Alive(q.F(qAddr), b.Arg) != "") || q != nil && q.F(qState) == "wait" {
				return "반송됨 — " + b.Arg + " 가 다시 맞춤 중", 0, false
			}
			// 그 줄이 대기열에서 빠졌거나(rm) 실행이 없다(셸만 남음·터미널 없음) — 끝이면 끝, 아니면 고칠 실행이 없다고(지휘 t3yx 조사 ①)
			if t, e, ok := stBounceEnd(b, r.F(qProj), see); ok {
				return t, e, true
			}
			if q == nil {
				return "반송됨 — " + b.Arg + " 빠짐(대기열에서 지움 — 고칠 실행 없음)", 0, false
			}
			return "반송됨 — " + b.Arg + " 실행 없음(고칠 실행 없음)", 0, false
		}
		return "", 0, false
	}
	if fs, ok := failed[name]; ok && fs >= since && last.F(lsState) == "정리됨" && live == "" {
		// 장부에 없는 반송도 끝은 bounceEnd로 — 옛 판 -reland 줄로 착지했거나 같은 내용이 이미 main이면 끝(지휘 t3yx 조사 ②), 모름은 끝 아님
		b := bnRec{N: fmt.Sprintf("%d-%s", fs, name), Lane: name, At: time.Unix(fs, 0).UTC().Format("2006-01-02T15:04:05Z"), Names: []string{name}}
		for l := range see.Marks {
			if l != name && relandSuf.ReplaceAllString(l, "") == name {
				b.Names = append(b.Names, l)
			}
		}
		if t, e, ok := stBounceEnd(b, r.F(qProj), see); ok {
			return t, e, true
		}
		return stBounceNext(rlRead(led), b), 0, false
	}
	return "", 0, false
}

// stLiveIdle <터미널 지금(stLive·tickLive 뜻)>: 살아서 일하는 실행이 없다고 확인됐나 — 없음·쉼·끝남만. 일함·막힘과 모름(「?…」 — 연결 안 됨·
// 목록 못 읽음)은 아니다(감사 atpcen3 중간 1 — 「일함이 아니면」이 모름을 끝으로 읽는 꼴)
func stLiveIdle(live string) bool {
	return live != "working" && live != "blocked" && !strings.HasPrefix(live, "?")
}

// stBounceCap: 다시 맞춤 횟수 상한이라 대기열이 다시 띄우지 않는 반송(relandOne 「상한」 — 주인 지휘에 막힘)
const stBounceCap = "반송됨 — 자동 다시 맞춤 상한 넘음(지휘 판단 기다림)"

// stBounceNext <장부> <반송>: 장부에 아직 없는 반송(바퀴가 처리 전)을 다음 바퀴 relandTick·relandOne이 같은 이름으로 다시 띄울지 — 이 줄은 떠
// 있고 실행이 없다(맡길 원래 실행 없음). 판정은 relandTick과 같은 장부 읽기(rlRead)로: 자동 다시 맞춤이 꺼졌거나(relandOn) 반송이 장부
// #since 앞이면(relandTick이 보지 않는다) 지금 글 그대로, 그 바탕의 센 반송(접은 반송 상태의 Counted — relandTick·relandOne과 같은 셈,
// rlBook.cnt)이 reland_max면 상한, 아니면 「곧 다시 띄움」.
// 반송 커밋이 이미 main인지는 위 stBounceEnd가 봤다(모름이면 다음 바퀴 bounceGate가 미룬다)
// ponytail: #since는 반송 사건 시각과 견주는데 status는 사건을 안 읽어 큐 이름의 제출 초로 견준다 — 제출이 #since 앞이고 반송이 뒤인 반송은
// 지금 글로 남는다(다시 맞춤을 켠 바퀴의 드문 경계)
func stBounceNext(bk rlBook, b bnRec) string {
	if !relandOn() || b.At < bk.since {
		return "반송됨(이어 받은 줄 기록 없음)"
	}
	if bk.cnt().others(bk.base(b.Lane), b.N) >= relandMax() {
		return stBounceCap
	}
	return stSoon("병합기가 돌려보냄 — 다음 바퀴가 같은 이름으로")
}

// stSee: status·상태 한 장이 이미 읽은 것 — 착지 표식(레인마다 가장 늦은 것, status만)과 그 주소·이름 터미널의 지금(stLive, 빈 값 = 실행 없음)
type stSee struct {
	Marks map[string]stMark
	Alive func(addr, name string) string
}

// stBounceEnd <반송> <프로젝트>: 반송 끝을 bounceEnd 한 곳으로 — status는 사건을 읽지 않으니, 같은 착지가 함께 두는 착지 표식(그 반송 이름들의 것)을
// 착지 사건 꼴로 넘긴다. 끝이면 글·끝난 초. 반송 커밋이 main에 있는지는 bounceEnd가 본다(git — 이 갈래에 든 드문 줄만)
func stBounceEnd(b bnRec, p string, see stSee) (string, int64, bool) {
	saved, bad := EV, EVBAD
	defer func() { EV, EVBAD = saved, bad }()
	EV, EVBAD = nil, false
	for _, l := range b.Names {
		if m, ok := see.Marks[l]; ok {
			EV = append(EV, strings.Join([]string{time.Unix(m.Sec, 0).UTC().Format("2006-01-02T15:04:05Z"), "-", "-", l, "착지", head(m.SHA, 8), "착지 표식"}, "\t"))
		}
	}
	res, why := bounceEnd(b, p)
	if res != tri.Yes {
		return "", 0, false
	}
	var end int64
	for _, l := range b.Names {
		if m, ok := see.Marks[l]; ok && "착지 "+l == why {
			end = m.Sec
		}
	}
	if l, ok := strings.CutPrefix(why, "착지 "); ok {
		return "반송됨 → " + l + " 착지", end, true
	}
	return "반송됨 — 이미 main", end, true
}

// stSentAt <대기열 줄> <장부 요청 ID → 바꾼 시각>: 되돌려준 시각(초). 손으로 넣은 줄·장부에 없음은 0(모름)
func stSentAt(r Row, led map[string]string) int64 {
	_, rid, ok := strings.Cut(r.F(qReply), "#")
	if !ok {
		return 0
	}
	t, err := time.ParseInLocation("2006-01-02T15:04", led[rid], time.Local)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// stLedTimes: 장부의 sent 줄 요청 ID → 바꾼 시각
func stLedTimes() map[string]string {
	m := map[string]string{}
	for _, r := range readRows(LED) {
		if r.F(ldState) == "sent" {
			m[r.F(ldRID)] = r.F(ldTime)
		}
	}
	return m
}

// stOld: 끝난 줄이 기본 표에서 빠질 만큼 오래됐나 — 끝난 지 doneMin분 넘음(opsstate.Trim과 같은 비교, 0이면 끝나자마자)
// ponytail: 끝난 시각을 모르면(0 — 장부에 없는 「되돌려줌」) 넣은 때로 본다. 막 되돌려준 옛 줄이 일찍 빠질 수 있다
func stOld(end int64, added string, doneMin int, now time.Time) bool {
	if end == 0 {
		t, err := time.ParseInLocation("2006-01-02T15:04", added, time.Local)
		if err != nil {
			return false
		}
		end = t.Unix()
	}
	return now.Unix()-end > int64(doneMin)*60
}
