package opsstate

// 지금 손댈 것(2026-11-24 ops-advise, docs/ops/advise.md) — 사용자 「워커들 놀지 말고 다 쉬는것 없이 다 돌려서 그 시간이야 ?」:
// 놀고 있는 자리·풀 수 있는 대기(겹침)·멈춘 레인·굶는 감사·병합기·밀린 배포·옛 판 상주처럼 도구가 이미 아는 사실의 조합을
// 항목마다 「무엇 · 근거 · 놓치면 · 다음 명령 · 확신」으로 묶는다. 읽기만 한다 — 조치는 사람이나 지휘 에이전트가 다음 명령을 쳐서 한다.
// 문턱은 손잡이(Thresholds), 모름은 「판정 못 함」 항목(없음으로 내지 않는다). 상태 한 장의 「눈에 띄는 것」은 이 목록의 요약이다(Notable).

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/journal"
)

// AdviseSchema: advise json 꼴 판
const AdviseSchema = 1

// 확신
const (
	SureYes   = "확실"
	SureJudge = "판단 필요"
	SureHuman = "사람이 정한다" // 그대로 칠 명령이 없거나, 되돌릴 수 없는·남의 프로세스를 끄는 명령이라 내지 않음
)

// Item: 손댈 것 하나. Key는 숫자 없는 열쇠(사건을 같은 항목에 되풀이하지 않게)
type Item struct {
	Key      string   `json:"key"`
	Kind     string   `json:"kind"`
	What     string   `json:"what"`
	Evidence string   `json:"evidence"`
	Cost     string   `json:"cost"`
	Next     []string `json:"next"`
	Sure     string   `json:"sure"`
	// Claim: 이 항목 대상에 최근 다른 지휘가 한 조치(일지에서 hc-fill이 채움) — 「<지휘> n분 전 — <명령>(<까닭>)」, 없으면 빈 값.
	// 막지 않는다 — 같은 알림을 두 지휘가 따로 손대지 않게 보이기만(ht-advise-claim). 요약(Summary)·지문에는 넣지 않는다
	Claim string `json:"claim"`
	// Stage: 오래 선 것의 단계(0 = 단계 없음 — ht-wait-age-escalate). 단계가 있으면 열쇠는 「<종류>@<단계>:<이름>」이라 단계가 바뀔 때만
	// 새 항목이다. Up: 올린 단계 — 주인에 더해 그 프로젝트 대표(alert_coord@<프로젝트>)에게도, 상황판 attention 맨 위(위험).
	// Project: 그 항목의 프로젝트(hc-fill이 사건 13칸 저장소로 실어 대표를 고르게 한다 — json에는 안 낸다)
	Stage   int    `json:"stage,omitempty"`
	Up      bool   `json:"up,omitempty"`
	Project string `json:"-"`
	// Sig: 글(What)에 없는 사정 — 내림이 그대로 서 있나 보는 재료(free-wait는 앞 레인 단계 종류). Hold: 운영 에이전트가 끝까지 보고
	// 그대로 두기로 한 항목의 「운영 판단 HH:MM: <까닭>」(stage.go Holds) — 있으면 알림·눈에 띄는 것에서 빠지고 상황판에 기다림으로
	Sig  string `json:"-"`
	Hold string `json:"hold,omitempty"`
}

// laneKinds: 열쇠 이름이 레인인 항목 종류(그 레인 주인 지휘에게 보낸다)
var laneKinds = map[string]bool{"rejected": true, "light-only": true, "free-wait": true, "pinned": true, "audit-starve": true,
	"lane-error": true, "lane-blocked": true, "lane-done": true, "lane-escalated": true, "lane-long": true, "withdraw": true,
	"early-wait": true, "seat-wait": true, "merge-wait": true, "lane-bg-left": true, "done-stall": true}

// Lane: 레인 항목이면 그 레인 이름, 아니면 빈 값
func (i Item) Lane() string {
	if !laneKinds[i.Kind] {
		return ""
	}
	_, n, _ := strings.Cut(i.Key, ":")
	return n
}

// Summary: 한 줄(상태 한 장의 눈에 띄는 것·사건 글)
func (i Item) Summary() string {
	if i.Evidence == "" {
		return i.What
	}
	return i.What + " — " + i.Evidence
}

// Advice: hc-fill advise 한 장
type Advice struct {
	Schema      int       `json:"schema"`
	At          time.Time `json:"at"`
	Fingerprint string    `json:"fingerprint"`
	Items       []Item    `json:"items"`
}

// Facts: State에 없는 advise 재료(모으는 쪽 hc-fill이 같은 바퀴 기록에서 채운다)
type Facts struct {
	Waits    []Wait
	Addr     map[string]string // 떠 있는 레인 → 터미널 주소
	Paused   map[string]bool   // 새 레인을 안 띄우는 기계(pause@)
	Resident []string          // 이 기계 상주 판 점검 결과 줄(resident.Show)
	// DeployHold: 배포 밀림을 아직 따지지 않을 까닭(배포 도는 중·착지 뒤 명령 차례 남음·마지막 착지 뒤 deploy_grace분 안), 없으면 빈 값.
	// 착지 직후 착지 뒤 배포가 도는 1~2분에 밀림 사건이 거짓으로 나갔다(2026-11-24 지휘)
	DeployHold string
	// Known: 이미 알린 항목 열쇠(advise 사건 기록·운영 에이전트 기록). 보류는 새 열쇠의 첫 알림만 미룬다 — 이미 알린 밀림을 보류 동안
	// 빼면 열쇠를 잊어 보류가 풀릴 때마다 같은 사건이 다시 나갔다(감사 atozuyd 중간)
	Known map[string]bool
	// Acts: 최근 일지(상태 한 장이 읽은 24시간 — 항목의 「조치함」, Claims)
	Acts []journal.Entry
	// Pred: 겹침 앞 레인 단계 — 대기열 전체(주인·상태 상관없이, Trim이 숨긴 끝난 줄도), 대기열에 없으면 그 프로젝트 기본 가지의
	// 착지(Stage 「착지 <sha8>」, 나이 = 커밋 뒤 초). 착지도 없으면 넣지 않는다(= 대기열에 없음). nil = 재료 없음(단계 모름).
	// 열쇠는 「이름@프로젝트」(PredKey) — 같은 이름의 다른 프로젝트 줄과 섞지 않는다.
	// 추린 떠 있는 레인에서만 찾아 착지한 앞 레인·대기 줄·나이 모름이 「단계 모름」으로 보였다(ht-advise-stage-lookup)
	Pred map[string]Lane
	// Moving: 막힘 단계 레인이 막힘 뒤 움직이는 까닭(레인 → 글 — 막힘 뒤 지휘 지시·터미널 working·막힘 뒤 커밋·자동 다시 맞춤이 받음, hc-fill이 채움).
	// 있으면 lane-escalated를 내지 않는다(ht-advise-stale — 지휘가 답해 고치는 중인 막힘에 알림이 또 갔다). 아님·모름은 넣지 않는다(지금처럼 낸다)
	Moving map[string]string
	// Nudged: 떠 있는 레인에 마지막으로 nudge한 뒤 초(nudge.tsv — 대기열·지휘 누가 했든, 없으면 칸 없음). 끝났는데 보고 없음의 단계(AgeTh.Done)
	Nudged map[string]int
	// Stalled: 완료 뒤 멈춤 1단계 알림(hc-fill stallTick — 주인에게 바로) 뒤 초(stall.tsv, 지금 멈춘 줄만). 그대로면 올린 단계(stallItem)
	Stalled map[string]int
	Local   []LocalAhead // 제어 기계 메인 폴더의 로컬 미출고 커밋 경보(localsync.go — hc-fill localsync.tsv)
}

// Wait: 대기 줄 하나와 기다리는 까닭
type Wait struct {
	Lane, Project string
	AgeS          *int     // 넣은 뒤 초(모르면 nil — 문턱을 적용하지 않는다)
	After         []string // 선행(「이름」 또는 「이름@프로젝트」)
	PredHold      bool     // 선행 때문에 띄울 차례가 아님 — 띄우기 바퀴의 선행 판정이 띄울 차례로 보지 않았다(아직·판정 못 함·기록 없음)
	Early         bool     // 먼저 띄울 차례 — 선행이 아직인데 이 바퀴가 먼저 띄우려 했다(turn.tsv 3칸 「먼저」). 막히면 선행을 기다리는 줄이다
	Front         string   // 겹침 앞 레인
	Behind        bool     // Front는 떠 있는 레인이 아니라 줄 차례가 앞선 겹침 대기 줄(overlap.tsv 6칸 「줄」)
	Keys          []string // 겹치는 파일·폴더(overlap.tsv — 두 개까지만 적힌다)
	Solo          bool     // 단독 대기
	Reject        string   // 띄우기 거절 까닭
	Can           []string // 띄울 수 있는 기계(저장소 있음·기계 제한). nil = 모름(모든 기계로 본다)
	Wider         []string // 기계 제한 밖이지만 저장소가 있는 기계(--only로 넓힐 수 있는 곳)
	LightOnly     []string // 보통 레인이라 뺀 가벼운 일만 받는 기계(light_only@ — 기계 제한 안). Can이 비고 여기만 있으면 「가벼운 기계만 남음」
	Pin           string   // 묶인 기계가 모두 상한·멈춤이라 못 뜬 까닭(바퀴가 pinned.tsv에 적음), 아니면 빈 값
	PinS          *int     // 그렇게 된 지 초
	Hold          string   // 바퀴가 일부러 세운 줄 — 「반송」(반송됨 대기: 원래 실행에 맡김·다시 낸 제출이 병합 줄에)·「주차」(주차 줄), 아니면 빈 값
	// WhyS: 지금 까닭 종류(AgeKind)가 이어진 초 — 바퀴가 그 종류를 처음 본 때부터(whysince.tsv). 앞 레인이 바뀌어도 종류가 같으면 이어
	// 센다(사슬 전체 나이). nil = 기록 없음(단계를 매기지 않는다 — 다음 바퀴가 적는다)
	WhyS *int
}

// Why: 띄우기 바퀴가 이 줄을 안 띄운 까닭 하나 — 대기 줄 권고(Advise)와 치우침(SkewMovable)은 이것만 본다(ht-advise-one-why: 거름 조건을
// 갈래마다 덧대다 선행이 도는 줄에 「겹침 풀기」가 나갔다). 바퀴 차례대로: 거절 · 선행(선행 판정이 세움, 또는 먼저 띄우려다 겹침·단독에 걸림 —
// 겹침을 풀어도 선행을 기다린다) · 줄(앞선 겹침 대기 줄 뒤) · 가벼움(띄울 곳이 가벼운 일만 받는 기계뿐) · 단독 · 겹침. 빈 값 = 기록된 까닭 없음
func (w Wait) Why() string {
	switch {
	case w.Reject != "":
		return "거절"
	case w.PredHold, w.Early && (w.Front != "" || w.Solo):
		return "선행"
	case w.Behind:
		return "줄"
	case len(w.Can) == 0 && len(w.LightOnly) > 0:
		return "가벼움"
	case w.Solo:
		return "단독"
	case w.Front != "":
		return "겹침"
	}
	return ""
}

func shq(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-./@:,=") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func afterName(a string) string { n, _, _ := strings.Cut(a, "@"); return n }

// light: 문서·시험 파일(겹쳐도 rebase에서 그 파일만 맞추면 되는 것)
func light(k string) bool {
	return strings.HasSuffix(k, ".md") || strings.HasSuffix(k, ".txt") || strings.HasSuffix(k, "_test.go") ||
		strings.HasPrefix(k, "docs/") || strings.HasPrefix(k, "tests/") || strings.Contains(k, "/testdata/")
}

var auditWaitRe = regexp.MustCompile(`^감사 대기\(자리 없음 ([0-9]+)분\)`)

// Advise: 지금 손댈 것. s는 추린 상태(끝난 레인은 Finished로 건너뛴다), f는 그 밖 재료
func Advise(s State, f Facts, th Thresholds) []Item {
	var o []Item
	add := func(it Item) { o = append(o, it) }

	// 빈 자리(닿은 기계, 멈춤 아님): 마지막 바퀴의 띄우기가 판정한 값(Machine.Free) 그대로 — 따로 세지 않는다.
	// 자리·레인 칸으로 다시 세면 띄우기의 「레인상한 참」과 어긋나 거짓 「풀 수 있는 대기」가 났다(ht-advise-slot-cap). 모름(nil)은 세지 않는다
	free := map[string]int{}
	cores := map[string]int{}
	for _, m := range s.Machines {
		if m.Reach != "ok" || f.Paused[m.Name] || m.Free == nil || *m.Free <= 0 {
			continue
		}
		free[m.Name] = *m.Free
		if m.Cores != nil {
			cores[m.Name] = *m.Cores
		}
	}
	freeFor := func(can []string) (int, int, string) {
		n, c := 0, 0
		var t []string
		for _, m := range s.Machines {
			if free[m.Name] == 0 || can != nil && !has(can, m.Name) {
				continue
			}
			n += free[m.Name]
			c += cores[m.Name]
			t = append(t, fmt.Sprintf("%s %d", m.Name, free[m.Name]))
		}
		return n, c, strings.Join(t, "·")
	}
	// 손잡이 idle 0이면 끔(문서 「0이면 끔」 — 나이 ≥ 0이 늘 참이라 모든 대기 줄이 항목이 됐다, advise-fixes)
	old := func(w Wait) bool { return th.IdleMin > 0 && (w.AgeS == nil || *w.AgeS >= th.IdleMin*60) }
	// 대기 줄마다 바퀴가 안 띄운 까닭 하나(Wait.Why)로: 거절 · 가벼움 · 겹침·단독. 선행(--after)으로 기다리는 줄은 내지 않는다 — 선행은 지휘가
	// 일부러 거는 것이라 도구는 풀어도 되는지 모른다(2026-11-30 사용자 결정 「선행·사슬 권고를 없애기」, ht-advise-drop-after). 먼저 띄우려다
	// 겹침에 걸린 줄도 선행이 까닭이다(ht-advise-one-why). 앞선 대기 줄 뒤에 선 줄(줄)은 그 앞 줄 항목이 맡는다(풀면 줄 차례가 깨진다)
	for _, w := range f.Waits {
		why := w.Why()
		if why == "거절" {
			add(Item{Key: "rejected:" + w.Lane, Kind: "rejected", What: "띄우기 거절로 멈춘 줄: " + w.Lane,
				Evidence: "까닭 " + w.Reject + " · 기다린 지 " + age(w.AgeS),
				Cost:     "까닭을 고칠 때까지 이 줄은 다른 기계에도 안 뜬다",
				Next:     []string{"hc-fill retry " + w.Lane + " --why '거절 까닭 고침(hc-fill advise)'"}, Sure: SureJudge, Project: w.Project})
			continue
		}
		if it, ok := waitAgeItem(w, th.Age); ok { // 먼저 띄움 막힘·자리 없음이 오래(advise_age.go)
			add(it)
			continue
		}
		st, byAge := overlapStage(w, th.Age) // 겹침·단독은 단계 문턱이 켜졌으면 idle 대신 까닭 나이로(advise_age.go)
		if byAge && st == 0 || !byAge && !old(w) {
			continue
		}
		if why == "가벼움" { // 띄울 곳이 가벼운 일만 받는 기계뿐 — 무게를 고치거나 손잡이를 풀 때까지 안 뜬다
			add(Item{Key: "light-only:" + w.Lane, Kind: "light-only",
				What:     "가벼운 기계만 남음: " + w.Lane,
				Evidence: fmt.Sprintf("보통 레인 · 띄울 수 있는 기계 %s는 가벼운 일만(light_only@) · 기다린 지 %s", strings.Join(w.LightOnly, ","), age(w.AgeS)),
				Cost:     "안 고치면: 이 줄은 안 뜬다 · --light로 고치면: 느린 기계에서 돌아 오래 걸릴 수 있다(지시문을 보고 정한다)",
				Next:     []string{"hc-fill edit " + w.Lane + " --light --why '가벼운 레인(hc-fill advise)'"}, Sure: SureJudge, Project: w.Project})
			continue
		}
		if why != "겹침" && why != "단독" {
			continue
		}
		n, _, ft := freeFor(w.Can)
		if n == 0 && st == 0 { // 단계에 든 줄은 빈 자리가 없어도 낸다 — 오래 선 것 자체를 알린다
			continue
		}
		sure, gain := SureJudge, ""
		switch {
		case w.Solo:
			gain = "단독 레인(파일을 가로지르는 변경)이 떠 있거나 이 줄이 단독이라 함께 돌면 부딪힌다 — 단독을 풀지는 사람이 정한다"
		case len(w.Keys) == 0:
			gain = "겹치는 파일 모름"
		case strings.HasSuffix(w.Keys[0], "/") || len(w.Keys) > 1 && strings.HasSuffix(w.Keys[1], "/"):
			gain = "꾸러미 " + strings.Join(w.Keys, ",") + " 함께 고침 — 착지 때 rebase 충돌 풀이가 클 수 있다"
		case len(w.Keys) == 1 && light(w.Keys[0]):
			sure, gain = SureYes, "문서·시험 한 파일("+w.Keys[0]+") — 착지 때 rebase에서 그 파일만 맞추면 된다"
		default:
			gain = "파일 " + strings.Join(w.Keys, ",") + " 함께 고침(두 개까지만 적힘) — 착지 때 rebase 충돌 풀이"
		}
		// edit는 줄 ID·주차 표식·다른 칸을 그대로 두고 겹침칸만 바꾼다 — rm && add는 add가 실패하면 줄이 사라지고 옵션이 안 돌아왔다(advise-fixes)
		next := []string{"hc-fill edit " + w.Lane + " --overlap-ok --why '겹침 풀기(hc-fill advise)'"}
		if w.Solo {
			next, sure = nil, SureHuman
		}
		room, idle := fmt.Sprintf("빈 자리 %d(%s)", n, ft), "자리가 논다"
		if n == 0 { // 단계에 든 줄만 여기 온다(오래 섬 — 감사 atpbniy 낮음 3)
			room, idle = "빈 자리 없음", "이 줄이 선다"
		}
		add(staged(Item{Key: "free-wait:" + w.Lane, Kind: "free-wait",
			What:     fmt.Sprintf("풀 수 있는 대기: %s(%s %s)", w.Lane, why, w.Front),
			Evidence: fmt.Sprintf("%s · %s 기다린 지 %s · %s %s — 앞 레인 %s %s", room, w.Lane, age(w.AgeS), why, strings.Join(w.Keys, ","), w.Front, predStage(s, f, w.Front, w.Project)),
			Cost:     "안 풀면: 앞 레인 착지까지 기다림(남은 예상 모름) 동안 " + idle + " · 풀면: " + gain,
			Next:     next, Sure: sure, Project: w.Project, Sig: "앞 레인 " + predKind(s, f, w.Front, w.Project)}, w.Lane, st, 2, w.WhyS))
	}

	o = append(o, pinnedItems(s, f, th, free, freeFor)...) // 묶인 기계(advise_pinned.go)

	// 끊긴(닿지 않는) 기계의 레인은 단계가 「모름」이라 레인마다 「같은 단계에 오래」로 내지 않고 그 기계 항목 하나에 살아 있는 레인 이름으로
	// 묶는다(ht-advise-noise — 전원으로 몇 분 끊긴 워커의 끝난 옛 줄 175건이 lane-long으로 나왔다). 기계가 돌아오면 레인별 판정이 다시 선다
	down := map[string]bool{}
	for _, m := range s.Machines {
		down[m.Name] = m.Reach != "ok"
	}
	downLive := map[string][]string{}

	// 레인: 터미널 error·blocked·done(보고 없음) · 막힘 · 감사 자리 없음 · 같은 단계에 오래 — 레인마다 하나
	for _, l := range s.Lanes {
		if Finished(l) {
			continue
		}
		if down[l.Machine] && !Ended(l) {
			downLive[l.Machine] = append(downLive[l.Machine], l.Name)
		}
		addr := ""
		if f.Addr != nil {
			addr = f.Addr[l.Name]
		}
		look := func(kind, what, cost string, extra ...string) {
			it := Item{Key: kind + ":" + l.Name, Kind: kind, What: what + ": " + l.Name,
				Evidence: fmt.Sprintf("%s · %s째 · 마지막 %s · 기계 %s", l.Stage, age(l.StageAgeS), or(l.LastEvent, "없음"), or(l.Machine, "-")),
				Cost:     cost, Sure: SureJudge, Project: l.Project}
			if addr == "" {
				it.Sure = SureHuman
				it.Evidence += " · 터미널 주소 모름"
			} else {
				it.Next = append([]string{"hc read " + addr}, extra...)
			}
			add(it)
		}
		if it, ok := laneAgeItem(l, addr, f, th.Age); ok { // 끝난 줄 터미널이 배경 실행으로 떠 있음·완료 뒤 멈춤 알림 뒤에도 그대로(advise_age.go)
			add(it)
			continue
		}
		switch {
		case strings.HasPrefix(l.Stage, "작업 중(error"):
			// 맨 hc send가 아니라 nudge — 주소의 터미널 이름 대조·이미 보고한 실행 거절·nudge_every 되풀이 막기를 거친다(advise-fixes)
			look("lane-error", "멈춘 레인(터미널 error)", "그대로 두면 이 레인은 더 나아가지 않고 자리를 잡는다",
				"hc-fill nudge "+shq(l.Name)+" --why '멈춘 레인(hc-fill advise)'")
		case strings.HasPrefix(l.Stage, "작업 중(blocked"):
			look("lane-blocked", "멈춘 레인(터미널이 답을 기다림)", "물음·권한 창에 답할 때까지 자리를 잡는다")
		case strings.HasPrefix(l.Stage, "턴 끝(done) — 보고 없음"): // 턴 끝이고 쉼 한 문이 쉼 — 배경 일 기다림·쉼 모름·바퀴 확인 전은 아님(hc-fill stStep)
			st, nd := doneStage(l, f.Nudged, th.Age.Done) // 1 대기열이 먼저 깨움 · 2 깨운 뒤에도 그대로(advise_age.go)
			if st < 0 {
				continue
			}
			look("lane-done", "끝났는데 보고 없음", "완료 보고가 없으면 감사·착지가 시작되지 않는다")
			o[len(o)-1] = staged(o[len(o)-1], l.Name, st, 0, nd)
		case strings.HasPrefix(l.Stage, "막힘"):
			if f.Moving[l.Name] != "" && l.Kind != KindHuman { // 사람 할 일은 레인이 움직여도(물음을 띄움) 지휘가 사용자에게 전한다
				continue
			}
			look("lane-escalated", escWhat(l), "지휘가 정할 때까지 그 레인과 그 뒤 선행 사슬이 선다")
			// 받고도 안 풀린 막힘: 2단계 주인에게 다시 · 3단계 프로젝트 대표에게도(1단계는 지금 열쇠 그대로 — 바로 한 번)
			o[len(o)-1] = staged(o[len(o)-1], l.Name, ageStage(l.StageAgeS, 0, th.Age.Blocked2, th.Age.Blocked3), 3, l.StageAgeS)
		default:
			if m := auditWaitRe.FindStringSubmatch(l.Stage); m != nil && th.WaitMin > 0 {
				if k, _ := strconv.Atoi(m[1]); k >= th.WaitMin {
					it := Item{Key: "audit-starve:" + l.Name, Kind: "audit-starve", What: "굶는 감사: " + l.Name,
						Evidence: fmt.Sprintf("%s · 기계 %s", l.Stage, or(l.Machine, "-")),
						Cost:     "감사가 뜰 때까지 완료한 레인이 착지하지 못한다", Sure: SureJudge, Project: l.Project}
					for _, x := range s.Machines {
						if x.Name == l.Machine && x.Seats != nil {
							it.Evidence += fmt.Sprintf(" · 자리 %s/%d", ival(x.Live), *x.Seats)
							it.Next = []string{fmt.Sprintf("hc-fill machine %s --seats %d --for 60 --why '감사 자리 없음 %s(hc-fill advise)'", x.Name, *x.Seats+1, l.Name)}
						}
					}
					if it.Next == nil {
						it.Sure = SureHuman
					}
					add(it)
					continue
				}
			}
			// 대기열에 살아 있는 줄만(끝남·착지·정리됨은 터미널이 열려 있어도 아님 — Ended), 끊긴 기계 줄은 기계 항목이 맡는다
			if l.Open && l.Wait == nil && !Ended(l) && !down[l.Machine] && th.StageMin > 0 && l.StageAgeS != nil && *l.StageAgeS >= th.StageMin*60 {
				look("lane-long", "", "멈췄으면 자리를 잡은 채 시간이 간다")
				o[len(o)-1].What = fmt.Sprintf("레인 %s: 같은 단계에 %d분", l.Name, *l.StageAgeS/60) // 단계 글은 근거 첫 칸에 — 두 번 찍지 않는다
			}
		}
	}

	// 병합 줄
	busy := false
	for _, m := range s.Merge {
		busy = busy || m.Length == nil || *m.Length > 0
		from := len(o)
		switch {
		case m.Merger == "unknown":
			add(unknown("merger:"+m.Project, fmt.Sprintf("병합기 %s 살아 있는지(줄 %s)", m.Project, ival(m.Length)), or(m.Why, "병합기 살아 있음 기록 모름")))
		case m.Merger != "alive":
			it := Item{Key: "merger:" + m.Project, Kind: "merger", What: fmt.Sprintf("병합기 %s: %s(줄 %s)", m.Project, m.Merger, ival(m.Length)),
				Evidence: or(m.Why, "병합기 터미널 없음"), Cost: "병합기가 없으면 그 저장소의 모든 착지가 선다",
				Next: []string{"hc-fill merger restart " + m.Project + " --why '병합기 없음(hc-fill advise)'"}, Sure: SureYes}
			if m.Length != nil && *m.Length == 0 {
				it.Sure, it.Cost = SureJudge, "줄이 비어 지금 막힌 착지는 없다 — 다음 제출부터 선다"
			}
			add(it)
		case m.Length != nil && *m.Length > 0:
			for _, it := range mergeLineItems(m, th) {
				add(it)
			}
			if it, ok := mergeAgeItem(m, th.Age); ok { // 제출 뒤 착지 못 함이 오래(advise_age.go)
				add(it)
			}
		}
		if it, ok := specMissItem(m, th); ok { // 미리 검증만 계속 짐 — 줄이 비어도(specmiss.go)
			add(it)
		}
		for i := from; i < len(o); i++ { // 병합 줄 항목은 그 프로젝트 대표에게 가게(hc-fill이 사건 저장소 칸으로)
			o[i].Project = m.Project
		}
	}

	// 배포: 착지했는데 기계에 안 깔림
	var depAge *int
	for _, x := range s.Sources {
		if x.Name == "deploy" {
			depAge = x.AgeS
		}
	}
	for _, d := range s.Deploy {
		switch {
		case d.Why == DeployNotTarget:
		case d.Version == "" || d.Behind == nil:
			add(unknown("deploy:"+d.Machine, "배포 "+d.Machine, or(d.Why, "까닭 모름")))
		case *d.Behind > 0 && (f.DeployHold == "" || f.Known["deploy:"+d.Machine]): // 보류는 기계 구분 없이 새 밀림의 첫 알림만
			it := Item{Key: "deploy:" + d.Machine, Kind: "deploy", What: fmt.Sprintf("배포 %s: %d커밋 밀림(%s)", d.Machine, *d.Behind, d.Version),
				Evidence: fmt.Sprintf("기록상 판이 origin/main에서 %d커밋 뒤 · 마지막 배포 기록 %s 전 — 그 뒤 착지한 고침이 이 기계에 없다", *d.Behind, age(depAge)),
				Cost:     "고친 도구가 안 깔려 같은 문제가 이어진다",
				Next:     []string{"herdr-sync --status " + d.Machine, "herdr-sync " + d.Machine}, Sure: SureYes}
			if busy {
				it.Sure, it.Cost = SureJudge, it.Cost+" · 병합 줄이 차 있어 곧 또 밀린다(비었을 때 한 번에 깔 수도)"
			}
			add(it)
		}
	}

	// 감시 — Trim이 숨긴 안 도는 감시까지(숨긴 뒤에 보면 이 갈래에 닿지 않았다, advise-fixes). 지휘가 사라진 흔적(Need 거짓)은 빼고
	for _, w := range append(append([]Watch(nil), s.Watch...), s.goneWatch...) {
		switch {
		case w.Alive == nil:
			add(unknown("watch:"+w.Owner, "지휘 "+w.Owner+" 감시", "hc ls 못 읽음"))
		case !*w.Alive && w.Need:
			add(Item{Key: "watch:" + w.Owner, Kind: "watch", What: "지휘 " + w.Owner + " 감시 안 돎(열린 레인 있음)",
				Evidence: "지휘 터미널은 있는데 감시 터미널이 hc ls에 없음", Cost: "그 지휘가 레인 사건을 받지 못한다",
				Next: []string{"hc-lane coord --watch " + w.Owner}, Sure: SureYes})
		}
	}

	// 옛 판 상주(hc-sweep 결과 줄). 다시 띄우는 명령은 모두 프로세스를 끈다(kill <pid>·hc kill <터미널>·launchctl kickstart -k) —
	// 결과 줄의 pid는 확인한 때의 것이라 그새 재사용됐을 수 있다. 다음 명령으로 내지 않고 근거에만 남긴다(사람이 정한다, 감사 atozr8z 중간 1)
	for _, r := range f.Resident {
		if !strings.HasPrefix(r, "옛 판으로 도는 상주: ") {
			add(unknown("resident", "상주 판", r))
			continue
		}
		who, _, _ := strings.Cut(strings.TrimPrefix(r, "옛 판으로 도는 상주: "), "(")
		add(Item{Key: "resident:" + who, Kind: "resident", What: "옛 판 상주: " + who, Evidence: r,
			Cost: "그 상주가 하던 일(사건 감시·화면 맞춤)이 옛 판 동작으로 돈다 · 다시 띄우는 명령은 프로세스를 끄니 pid가 지금도 그 상주인지 보고 친다",
			Sure: SureHuman})
	}
	o = append(o, localItems(f.Local)...) // 로컬 미출고 커밋(localsync.go)
	o = append(o, machineItems(s, f, free, th, downLive)...)

	o = append(o, tickStaleItem(s)...) // 바퀴 기록이 묵음 — 아래 판정이 모두 그 바퀴 값이다(sheet.go)
	// 재료를 못 읽음 — 위 판정이 비었어도 「없음」이 아니다
	for _, x := range s.Sources {
		if x.Why != "" {
			add(unknown("source:"+x.Name, "재료 "+x.Name+" 못 읽음", x.Why))
		}
	}
	return Holds(o, f) // 운영 에이전트가 끝까지 본 항목은 같은 사정이면 기다림으로 내린다(stage.go)
}

// machineItems: 기계 끊김·치우침(Advise의 한 단계). free는 Advise가 센 빈 자리, live는 닿지 않는 기계마다 살아 있는 레인(Advise가 묶음)
func machineItems(s State, f Facts, free map[string]int, th Thresholds, live map[string][]string) []Item {
	var o []Item
	var hot, cool []string
	hotSet := map[string]bool{}
	for _, m := range s.Machines {
		if m.NoQueue { // 대기열 밖 기계(웹 상황판용) — 끊김·치우침은 손댈 것이 아니다
			continue
		}
		if m.Cordon != nil {
			o = append(o, cordonItem(m))
		}
		if m.Reach != "ok" {
			o = append(o, downItem(m, live[m.Name]))
			continue
		}
		switch skewSide(m) { // 바쁨·한가는 기계 한 장의 판정 하나(busy.Busy — 대기열 배치와 같다). 코어당 부하 잣대를 따로 두지 않는다
		case LvHot:
			hot = append(hot, fmt.Sprintf("%s %s(도는 레인 %s%s)", m.Name, m.Sheet.Why, ival(m.Lanes), VerNote(m.Verifies, m.MergeVerifies)))
			hotSet[m.Name] = true
		case LvIdle: // 한가 = load_busy 밑 전부라 코어당 값을 붙여 사람이 가늠한다(감사 atpfw8e 낮음 1)
			c := m.Name
			if m.LoadPerCore != nil {
				c += fmt.Sprintf(" 코어당 %.2f", *m.LoadPerCore)
			}
			cool = append(cool, c)
		}
	}
	// 옮길 일이 있을 때만 — 도는 레인은 옮길 수 없고, 새 줄은 이미 부하를 보고 한가한 기계로 간다(2026-11-24 fill-polish-1124)
	if mv := SkewMovable(f.Waits, free, hotSet); len(hot) > 0 && len(cool) > 0 && len(mv) > 0 {
		o = append(o, Item{Key: "skew", Kind: "skew", What: "코어당 부하 치우침",
			Evidence: "바쁨 " + strings.Join(hot, ", ") + " · 한가 " + strings.Join(cool, ", ") +
				fmt.Sprintf(" · 대기 줄 %d 가운데 바쁜 기계로만 갈 줄 %d(%s)", len(f.Waits), len(mv), strings.Join(mv, ",")),
			Cost: "바쁜 기계의 레인·검증이 느려진다", Next: []string{"hc-fill machine"}, Sure: SureJudge})
	}
	return o
}

// VerNote: 도는 저장소 검증이 있으면 「 · 검증 n」 — 레인 0인 바쁜 기계의 까닭(병합기 추측 검증 등, ht-skew-verify-cause).
// 그 가운데 병합기 검증(g)이 있으면 「 · 검증 n(병합 g)」 — 병합 검증은 자리·레인상한에 안 든다(ht-fill-gate-seat).
// 모름(nil)·0은 빈 글: 모름을 0으로 적지 않고, 0이면 지금 글 그대로
func VerNote(v, g *int) string {
	if v == nil || *v <= 0 {
		return ""
	}
	if g != nil && *g > 0 {
		return fmt.Sprintf(" · 검증 %d(병합 %d)", *v, *g)
	}
	return fmt.Sprintf(" · 검증 %d", *v)
}

// SkewMovable: 치우침을 옮길 수 있는 대기 줄 — 바퀴가 안 띄운 까닭이 없는 줄(Wait.Why 빈 값 — 먼저 띄울 차례 줄도) 가운데 자리가 남는 후보
// (Can ∩ free, Can nil이면 모든 기계)가 있고 그 후보가 모두 hot인 줄. 한가하거나 부하 모르는 후보가 하나라도 있으면 배정이
// 코어당 부하 낮은 차례로 그쪽에 보내니 옮길 것이 없다. 자리 남는 후보가 없는 줄은 어디로 갈지 아직 모른다(항목 없음).
// ponytail: 부하 모르는 후보를 한가함 쪽으로 본다 — 배정(loadOrder)은 모르는 기계를 설정 차례 자리에 두니 그 차례가 hot 앞이 아니면 hot에 갈 수 있다
func SkewMovable(waits []Wait, free map[string]int, hot map[string]bool) []string {
	var o []string
next:
	for _, w := range waits {
		if w.Why() != "" {
			continue
		}
		n := 0
		for m, k := range free {
			if k <= 0 || w.Can != nil && !has(w.Can, m) {
				continue
			}
			if !hot[m] {
				continue next
			}
			n++
		}
		if n > 0 {
			o = append(o, w.Lane)
		}
	}
	return o
}

func unknown(key, what, why string) Item {
	return Item{Key: "unknown:" + key, Kind: "unknown", What: "판정 못 함: " + what, Evidence: why,
		Cost: "그 재료로 찾는 손댈 것을 놓칠 수 있다", Sure: SureHuman}
}

func has(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// Notable: 상태 한 장의 「눈에 띄는 것」 — 손댈 것의 요약(advise 재료 없이 상태로만 잴 수 있는 것)
func Notable(s State, th Thresholds) []string { return Summaries(Advise(s, Facts{}, th)) }

func Summaries(it []Item) []string {
	var o []string
	for _, x := range it {
		if x.Hold != "" { // 내린 항목은 눈에 띄는 것이 아니다(stage.go)
			continue
		}
		o = append(o, x.Summary())
	}
	return o
}

// AdviseJSON: 압축 json 한 줄(칸 이름은 docs/ops/advise.md 「json 칸」). 빈 목록은 []
func AdviseJSON(w io.Writer, a Advice) error {
	if a.Items == nil {
		a.Items = []Item{}
	}
	for i := range a.Items {
		if a.Items[i].Next == nil {
			a.Items[i].Next = []string{}
		}
	}
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(a)
}

// AdviseHuman: 사람용 — 항목마다 무엇·근거·놓치면·다음 명령
func AdviseHuman(w io.Writer, a Advice) error {
	var b strings.Builder
	p := func(f string, x ...any) { fmt.Fprintf(&b, f+"\n", x...) }
	p("지금 손댈 것 %s · 상태 지문 %s", a.At.Local().Format("2006-01-02 15:04:05"), or(a.Fingerprint, "-"))
	if len(a.Items) == 0 {
		p("손댈 것 없음")
	}
	for i, x := range a.Items {
		p("\n%d. [%s] %s", i+1, x.Sure, x.What)
		p("   근거: %s", or(x.Evidence, "-"))
		p("   놓치면: %s", or(x.Cost, "-"))
		if x.Claim != "" {
			p("   조치함: %s", x.Claim)
		}
		if len(x.Next) == 0 {
			p("   다음: 없음(%s)", SureHuman)
		}
		for _, n := range x.Next {
			p("   $ %s", n)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
