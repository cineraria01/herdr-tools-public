package main

// 「완료」로 멈춘 줄의 끝(2026-12-03 ht-stale-done-rows — 한 프로젝트 줄 둘이 355시간째 「완료」로 남았다: land-turn-short는 완료 sha가
// 이미 origin/main에 있었고(다른 길로 들어감), travel-ux-review는 커밋 없는 「완료 -」 뒤 터미널이 사라졌다. 대기열은 완료 뒤 멈춤을
// 한 번 보내고 12일 동안 아무것도 안 했다). 끝 판정은 rowEndJudge 한 곳 — 그 안에서 doneEnd를 부른다(docs/hc-fill/queue.md 「완료 줄이
// 끝나는 때」). 완료 뒤 멈춤의 올린 단계는 advise 길(opsstate stallItem)이 맡고, 여기는 그 재료 기록(stall.tsv)만 쓰고 읽는다

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/tri"
)

// doneEnd <줄> <그 줄의 마지막 보고(last.tsv, 이 줄 것만 — 아니면 nil)> <터미널 지금(tickLive)> <재료>: 마지막 보고가 「완료」인 줄이
// 끝났나. 터미널이 표에 없을 때만(살아 있거나 모르면 레인이 아직 이어 갈 수 있다 — 지금처럼 기다림).
// ① 완료 sha가 기본 가지에 듦 → 착지(바깥 길). 참조 「<sha8>(바깥 길)」. on-land는 안 돌린다(onlandTick은 착지 표식·커밋 제목만 본다 —
// 이 레인 이름으로 들어간 것이 없다). 「오늘 착지」 수에도 안 든다(새 커밋이 아니다). 그 sha가 줄 접수 전 커밋(doneBase — 바탕)이면 ②로
// ② 커밋 없는 완료(「-」·바탕 커밋) + 터미널 끝남 확정(hc get) + 임대 없음(f.Quiet) → 끝남(참조 「커밋 없는 완료」)
// 끝 시각은 그 완료 시각(모르면 지금)
func doneEnd(r, last Row, live string, f endFacts) (rowEndV, bool) {
	if last == nil || last.F(lsState) != "완료" || live != "" {
		return rowEndV{}, false
	}
	at := int64(num(last.F(lsAt)))
	if at == 0 {
		at = time.Now().Unix()
	}
	if sha := dash(last.F(lsSHA)); sha != "-" {
		if f.InMain == nil || f.InMain(r.F(qProj), sha) != tri.Yes {
			return rowEndV{}, false
		}
		if !doneBase(r, sha, f.Born) {
			return rowEndV{endLanded, at, head(sha, 8) + outTag}, true
		}
		// 바탕 커밋의 완료 — 아래 커밋 없는 완료와 같은 끝
	}
	if f.Quiet != nil && f.Quiet(r) {
		return rowEndV{endCleaned, at, "커밋 없는 완료"}, true
	}
	return rowEndV{}, false
}

// doneBase <줄> <완료 sha> <커밋 시각 읽기>: 완료 sha가 그 줄 접수 전에 만든 커밋인가 — 레인이 만든 것이 아니라 띄울 때의 바탕(보고만 한
// 레인의 「완료 HEAD」, 감사 atpg8f2 L-1: 「착지(바깥 길)」로 닫고 착지 사건 글까지 냈다). 모르면 아님(지금처럼 착지(바깥 길)).
// 커밋 시각이 접수 앞이어도 이 레인이 만든 표(doneLaneMade — 재접수·기계 시계 차)가 있으면 바탕이 아니다.
// shortcut: 접수 뒤·띄우기 전에 기본 가지에 든 바탕은 못 가른다 — 띄운 때를 줄에 적게 되면 그 시각과 견준다
func doneBase(r Row, sha string, born func(p, sha string) int64) bool {
	st, ok := sinceOf(r)
	if born == nil || !ok {
		return false
	}
	b := born(r.F(qProj), sha)
	return b > 0 && b < int64(num(st)) && !doneLaneMade(r.F(qProj), r.F(qName), sha)
}

// doneLaneMade <프로젝트> <레인> <sha>: 그 커밋을 이 레인이 만들었다는 표 — 제목 머리가 그 레인(laneSubjRe — 커밋 규칙)이거나 레인 착지
// 표식 refs/hc-landed/<레인>/*이 바로 그 커밋. 옛 줄에서 만든 커밋을 다시 넣은 줄이 완료로 낸 때·레인 기계 시계가 늦어 커밋 시각이 접수
// 앞인 때도 레인 것. 모르면(fetch·조회 실패) 거짓 — 지금처럼 시각만 본다
func doneLaneMade(p, lane, sha string) bool {
	if lcFetch(p, true) != 0 {
		return false
	}
	o, rc := run("git", "-C", FR, "log", "-1", "--format=%H %s", sha)
	if rc != 0 {
		return false
	}
	full, subj, _ := strings.Cut(strings.TrimSpace(o), " ")
	if laneSubjRe(lane).MatchString(subj) {
		return true
	}
	refs, ok := pcLanded(FR)
	if !ok {
		return false
	}
	for _, l := range lines(refs) {
		if f := fields(l); len(f) >= 2 && f[0] == full && strings.HasPrefix(f[1], "refs/hc-landed/"+lane+"/") {
			return true
		}
	}
	return false
}

// doneBorn <프로젝트> <sha>: 그 커밋의 커밋 시각(유닉스 초, 모르면 0) — doneInMain이 그 sha를 기본 가지에서 찾은 뒤라 같은 클론(FR)에 있다.
// 커밋 시각은 rebase·cherry-pick으로 새로 적히니 레인이 만든 커밋은 접수 뒤가 된다
func doneBorn(p, sha string) int64 {
	if lcFetch(p, true) != 0 {
		return 0
	}
	o, rc := run("git", "-C", FR, "log", "-1", "--format=%ct", sha)
	if rc != 0 || !isDigits(strings.TrimSpace(o)) {
		return 0
	}
	return int64(atoi10(strings.TrimSpace(o)))
}

// doneInMain <프로젝트> <sha>: 그 커밋이 이 기계 클론의 기본 가지에 들었나 — 이 클론에 없는 sha(남의 기계에만 있는 커밋)는 없음.
// fetch·merge-base 실패·시간 넘김은 모름. 완료 뒤 멈춤(stallDone)과 줄 끝(doneEnd)이 같이 쓴다. FR·FB를 채운다(lcFetch)
func doneInMain(p, sha string) tri.State {
	if lcFetch(p, true) != 0 {
		return tri.Unknown
	}
	// 「이 클론에 없음」은 rev-parse 종료 1에 출력이 없을 때만 — 그 밖의 실패·시간 넘김은 모름(gofix-fill F12·L5)
	if o, rc := (Cmd{Name: "git", Args: []string{"-C", FR, "rev-parse", "--verify", "--quiet", sha + "^{commit}"}, Err: errMerge}).Run(); rc != 0 {
		if rc != 1 || strings.TrimSpace(o) != "" {
			return tri.Unknown
		}
		return tri.No
	}
	switch _, rc := run("git", "-C", FR, "merge-base", "--is-ancestor", sha, FB); rc {
	case 0:
		return tri.Yes
	case 1:
		return tri.No
	}
	return tri.Unknown
}

// doneQuiet <줄>: 그 줄 터미널이 끝남 확정(hc get 없음·finished)이고 그 레인 임대(refs/hc-lanes/<레인>)가 없다. 하나라도 모르면 거짓.
// shortcut: 임대가 남은 줄은 바퀴마다 hc get·lease show를 한 번씩 다시 부른다 — 그런 줄이 쌓이면 rowEndRemoteEvery처럼 사이를 둔다
func doneQuiet(r Row) bool {
	repo := repoOf(r.F(qProj), r.F(qMach))
	if repo == "" || pget(r.F(qAddr)) != pDone {
		return false
	}
	sha, _, ok := rejLeaseNow(r.F(qName), r.F(qMach), repo)
	return ok && sha == "-"
}

// outTag: 착지(바깥 길) 끝 참조의 꼬리 — doneEnd가 붙이고 rowEndTick이 사건을 낼 줄을 이것으로 고른다(한 곳)
const outTag = "(바깥 길)"

// outLanded: 바깥 길 착지 끝인가
func outLanded(e rowEndV) bool { return e.Kind == endLanded && strings.HasSuffix(e.Ref, outTag) }

// doneOutReport <닫은 줄> <끝>: 바깥 길로 닫은 줄마다 운영 사건 한 줄(이름 hc-fill — events.OpsFill, 운영 종류라 착지 장부·끝 판정
// endLands·on-land가 착지로 세지 않는다), 그 줄 주인 지휘에게(받은편지 줄은 모든 지휘 — stallTick과 같음). 키는 레인·줄 ID·sha라 한 번.
// 보내기를 실패하면 바퀴 로그에만(줄은 이미 닫혀 다시 판정하지 않는다)
func doneOutReport(r Row, e rowEndV) {
	n, own := r.F(qName), dash(r.F(qOwner))
	if _, _, inbox := replyOf(r.F(qReply)); inbox || own == "-" {
		own = ""
	}
	sha := strings.TrimSuffix(e.Ref, outTag)
	msg := fmt.Sprintf("%s 착지(바깥 길) %s — 완료 커밋이 이미 기본 가지에 있어 줄을 닫음(감사·착지·on-land 없이, %s)", n, sha, dash(r.F(qAddr)))
	if hcLaneReport("중간", msg, events.OpsFill, own, "hf:"+n+":outland:"+dash(r.F(qRID))+":"+sha) != 0 {
		say("경고 %s: 바깥 길 착지 사건을 못 적음(줄 끝 칸은 적힘)", n)
	}
}

// stallFile: 완료 뒤 멈춤 기록 「레인 완료 sha 1단계 알림 시각(유닉스 초)」 — stallTick이 바퀴마다 지금 멈춘 줄로 다시 쓰고, 상태 한 장·
// advise가 읽어 올린 단계(done-stall@2·@3 — 막힘 받고도 안 풀림과 같은 문턱·같은 보내기 길, opsstate stallItem)를 낸다
func stallFile() string { return DATA + "/stall.tsv" }

// stallAges <지금>: 레인 → 1단계 알림 뒤 초(opsstate.Facts.Stalled). 기록이 pinStale초 넘게 안 쓰였으면(바퀴가 멈춤) 없음
func stallAges(now time.Time) map[string]int {
	o := map[string]int{}
	if fi, err := os.Stat(stallFile()); err != nil || time.Since(fi.ModTime()) > pinStale*time.Second {
		return o
	}
	for _, r := range readRows(stallFile()) {
		if t, err := strconv.ParseInt(r.F(slAt), 10, 64); err == nil && now.Unix() >= t {
			o[r.F(slLane)] = int(now.Unix() - t)
		}
	}
	return o
}
