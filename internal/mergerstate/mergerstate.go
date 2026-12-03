// Package mergerstate: 병합기 상태 한 장(docs/hc-lane/merger-state.md — ht-merger-state-record, 2026-11-26 사용자 「구조를 다시 짜기」).
// 병합기(hc-merger)가 클론의 <git-path hc-merger>/state.json에 쓰고, 읽는 쪽(hc-fill)은 hc-merger --state로 받은 이 꼴만 읽는다.
// 읽는 쪽은 병합기의 터미널 이름·기록 파일 꼴을 모른다 — 기다리는 대상은 주소로, 진행은 progress_at으로.
package mergerstate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Version: 기록 판. 읽는 쪽이 모르는 판이면 Parse가 오류(모름)
const Version = 1

// File: 기록 파일 이름(병합기 기록 폴더 안)
const File = "state.json"

// PreVerifiedTag: 병합기 일지 착지 줄 까닭 칸(과 착지 사건 글)의 검증 길 — 미리 돌린 검증(추측 검증·미리 줄)이 같은 부모·같은 내용으로
// 통과해 착지가 검증을 다시 돌리지 않음. 꼴 「, 미리 검증한 판 그대로 착지([PreBefore|PreAfter]검증 통과 <추측 아이디 8> · <검증한 기계>[ · 착지 스크립트 0개])」
// (ht-land-fail-logs, 2026-12-01 — 옛 글 「, 검증 건너뜀(추측 …)」을 읽는 쪽이 「검증 없이 들어갔다」로 읽었다)
const PreVerifiedTag = ", 미리 검증한 판 그대로 착지("

// PreBefore·PreAfter: PreVerifiedTag 괄호 안 머리 — 그 검증을 띄운 때가 착지 무리의 마지막 제출보다 앞(미리 줄 — 완료 보고 뒤 감사 동안
// 띄운 미리 검증의 적중)인가 뒤(제출 뒤 병합기가 띄운 추측 검증)인가. 꼴 「…착지(제출 전 미리 검증 통과 <아이디> · <기계>…)」. 둘 다 없는
// 「…착지(검증 통과 …)」는 가름 없음(띄운 시각·제출 시각을 모름, 또는 12-01 ht-smalls-1201 전 글 — 미리 검증의 효과를 셀 수 없었다)
const (
	PreBefore = "제출 전 미리 "
	PreAfter  = "제출 뒤 추측 "
)

// PreVerifiedWhen: 일지 까닭 칸 why가 미리 검증 그대로 착지면 PreBefore·PreAfter, 가름 없음·미리 검증 아님은 ""
func PreVerifiedWhen(why string) string {
	_, r, ok := strings.Cut(why, PreVerifiedTag)
	switch {
	case !ok:
		return ""
	case strings.HasPrefix(r, PreBefore):
		return PreBefore
	case strings.HasPrefix(r, PreAfter):
		return PreAfter
	}
	return ""
}

// preVerifiedOld: 옛 판 병합기가 쓴 같은 뜻의 글(일지에 남은 줄 — 판이 섞이는 동안 읽기만)
const preVerifiedOld = ", 검증 건너뜀("

// PreVerified: 일지 까닭 칸 why가 「미리 검증한 판 그대로 착지」(옛 글 「검증 건너뜀」 포함)인가 — 통계·상황판이 모두 이것으로 센다
func PreVerified(why string) bool {
	return strings.Contains(why, PreVerifiedTag) || strings.Contains(why, preVerifiedOld)
}

// 단계
const (
	Idle     = "idle"      // 줄 빔·할 일 없음
	Round    = "round"     // 그 밖 바퀴 일(큐 읽기·풀이·미리 훑기·일시 실패로 쉼 — Why에 까닭)
	SpecWait = "spec-wait" // 맨 앞 추측 검증 기다림
	LoadWait = "load-wait" // 맨 앞 추측 일꾼이 그 기계 부하가 기준 아래로 내려가길 기다림(정상 대기 — Why에 기계·부하·기준)
	Land     = "land"      // 병합기 기계에서 착지
	LandOn   = "land-on"   // 워커에서 착지 실행
	PrevLand = "prev-land" // 앞 병합기 실행이 남긴 착지 자식이 아직 돎
	Resolve  = "resolve"   // 병합 쪽 충돌 풀이·풀이 감사(바퀴가 다른 단계를 정하지 않았을 때 — Why에 「충돌 풀이 중(<레인>)」·「풀이 감사 중(<레인>)」)
)

// HoldHuman: Wait.Hold — 풀이 에이전트가 손잡이 resolve_stuck분 넘게 blocked·error(사람 확인 창 등). 병합기가 멈춤 사건을 이미 보냈다 —
// 사람 할 일이라 「병합 줄이 안 움직임」을 겹쳐 내지 않는다(ht-merge-stall-words)
const HoldHuman = "사람 확인 기다림"

// Wait: 기다리는 대상 하나 — 기계, 터미널 주소(못 찾았으면 빈 값), 역할(사람이 읽는 글), 띄운 시각.
// Name: 띄울 때 준 터미널 이름(Rec.Agents만 — 읽는 쪽이 주소와 함께 맞춘다, 이름 꼴은 몰라도 된다).
// Hold: 그 일꾼이 검증을 시작하기 전에 기다리는 것 한 마디(「검증 자리 대기(레인 검증 n)」 — 일꾼이 쓴 대기 줄의 머리, 단계 load-wait),
// 단계 resolve에서는 멈춘 풀이 에이전트의 HoldHuman.
// 빈 값이면 검증 중이거나 모름(옛 판 병합기 — ht-merge-time-words, 2026-12-03)
type Wait struct {
	Machine string `json:"machine"`
	Addr    string `json:"addr"`
	Name    string `json:"name,omitempty"`
	Role    string `json:"role"`
	At      int64  `json:"at"`
	Hold    string `json:"hold,omitempty"`
}

// Inner: 착지 안쪽 단계 — 착지 스크립트가 HERDR_LAND_PHASE 파일에 쓴 한 줄, 병합기가 그 줄을 처음 본 때
type Inner struct {
	Line string `json:"line"`
	At   int64  `json:"at"`
}

// Rec: 기록 한 장
type Rec struct {
	V        int      `json:"v"`
	At       int64    `json:"at"`          // 기록 시각
	Progress int64    `json:"progress_at"` // 마지막 진행 시각
	Probe    int64    `json:"probe_at"`    // 기다리는 일꾼의 진행을 마지막으로 잰 때(병합기 안)
	Machine  string   `json:"machine"`
	Term     string   `json:"term"`
	Base     string   `json:"base"`
	Phase    string   `json:"phase"`
	Since    int64    `json:"phase_since"`
	Why      string   `json:"why"`
	Front    string   `json:"front"`
	Members  []string `json:"members"`
	Queue    []string `json:"queue"`
	Waits    []Wait   `json:"waits"`
	Inner    *Inner   `json:"inner,omitempty"`
	LandOn   string   `json:"land_on"`              // 마지막 직접 검증 착지의 기계 결정 「<기계>(<까닭>)」(이력 — 미리 검증한 판 그대로 착지는 안 바꾼다)
	LandOnAt int64    `json:"land_on_at,omitempty"` // 그 결정을 한 때(옛 기록엔 없다 — 0)
	// Agents: 병합기가 띄워 지금 맡긴 에이전트(충돌 풀이·풀이 감사 — 주소·이름) — hc-fill 자리 셈이 대기열 쪽 도구가 띄운 것으로 센다
	// (ht-seat-working-only). 옛 기록에는 없다(빈 목록)
	Agents []Wait `json:"agents,omitempty"`
	// Fails: 레인 → 지금 줄에 선 그 제출이 든 묶음이 실패한 바퀴 수(병합기 일지 「묶음 실패」, 1 이상만). 거둘 수 있음 알림의 재료(ht-merger-withdraw)
	Fails map[string]int `json:"fails,omitempty"`
	// Holds: 레인 → 착지 미룸 까닭 한 줄(병합 쪽 풀이 중인 제출의 충돌 파일을 고치는 뒤 제출 — ht-merger-resolve-hold). 옛 기록에는 없다
	Holds map[string]string `json:"holds,omitempty"`
	// Hist: 이 병합기의 일지 요약(이력) — 파일에는 없고 hc-merger --state가 내보낼 때 그 기계 일지에서 붙인다(ht-merger-record-one). 옛 판
	// hc-merger의 출력에는 없다(nil — 읽는 쪽은 모름)
	Hist *Hist `json:"hist,omitempty"`
}

// Hist: 병합기 일지 요약 — 이 병합기(클론) 줄만(Mine). 최근 N번 착지의 검증 길 한 줄(Why — hc-lane merger --why), 착지·건너뜀·맡김 수와
// 마지막 착지 시간(hc-fill state 병합 줄), 최근 착지 걸린 시간(hc-fill status 착지 예상), 이 병합기 일지 마지막 줄 시각.
// Err가 있으면 일지를 못 읽음(나머지는 빈 값 — 모름)
type Hist struct {
	N         int      `json:"n"`
	Why       string   `json:"why"`
	Lands     int      `json:"lands"`
	Skipped   int      `json:"skipped"`
	Delegated int      `json:"delegated"`
	VerifyS   *float64 `json:"verify_s,omitempty"`
	Runs      []Run    `json:"runs,omitempty"`
	RunEnd    int64    `json:"run_end,omitempty"`
	LandAt    int64    `json:"land_at,omitempty"` // 마지막 착지(돌려보냄·「이미 … 에 있음」 정리 뺌)의 끝 — 0은 착지 없음·옛 판(ht-merge-time-words)
	Last      int64    `json:"last,omitempty"`
	Old       int      `json:"old,omitempty"` // 클론 칸이 없는 옛 줄 가운데 누구 것인지 몰라 뺀 수(Mine)
	Err       string   `json:"err,omitempty"`
	// SpecMiss: 맨 끝 착지부터 이어진 「추측 실패 → 직접 통과」(specmiss.go). 옛 판 hc-merger의 요약에는 없다(nil — 읽는 쪽은 모름)
	SpecMiss *SpecMiss `json:"spec_miss,omitempty"`
}

// Run: 착지 한 번의 걸린 시간(초)과 묶음 크기
type Run struct {
	Sec int64 `json:"sec"`
	N   int64 `json:"n"`
}

// RunsKeep: Hist.Runs에 싣는 최근 착지 수(hc-fill status 착지 예상이 최근 6번의 중앙값을 쓴다)
const RunsKeep = 6

// CloneCol: 병합기 일지(hc-merger result.go jline) 13칸 — 그 줄을 적은 병합기의 기록 폴더(실제 경로). 한 기계의 병합기들이 일지 파일
// 하나를 함께 쓰므로 이 칸으로 가른다. 이 칸이 없는 줄(옛 판 12칸)은 누가 적었는지 모른다
const CloneCol = 12

// Mine <일지 줄> <기록 폴더> <alone> <in>: 그 병합기가 적은 줄 — 13칸이 dir인 줄과, 13칸 없는 옛 줄 가운데 후보 SHA(11칸)가 그 병합기
// 클론에 있는 것(in: SHA들 → 클론에 있나, nil이면 못 봄), SHA 없는 옛 줄(돌려보냄 등)은 같은 큐 이름·레인의 내 줄이 있으면. 클론의 SHA를
// 못 보면 옛 판정 — alone(이 기계 병합기가 이것 하나)이면 옛 줄 모두, 아니면 뺌. old = 누구 것인지 모르는 채 뺀 옛 줄 수(재감사 병합기
// 낮음 1·2 — 여럿이면 옛 줄을 모두 빼 「최근 착지 0번」, 하나면 남의 저장소 줄까지 셌다)
func Mine(lines []string, dir string, alone bool, in func([]string) map[string]bool) (o []string, old int) {
	var shas []string
	for _, l := range lines {
		if c := strings.Split(l, "\t"); len(c) == 12 && len(c[10]) == 40 {
			shas = append(shas, c[10])
		}
	}
	var got map[string]bool
	if in != nil {
		if got = map[string]bool{}; len(shas) > 0 {
			got = in(shas)
		}
	}
	if got == nil { // 클론을 못 봄 — 옛 판정
		for _, l := range lines {
			switch c := strings.Split(l, "\t"); {
			case len(c) < 12:
			case len(c) > CloneCol:
				if c[CloneCol] == dir {
					o = append(o, l)
				}
			case alone:
				o = append(o, l)
			default:
				old++
			}
		}
		return o, old
	}
	q, ln, oq, oln := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{} // 내 줄·남의 줄의 큐 이름·레인
	mine := func(c []string) bool {
		if len(c) > CloneCol {
			return c[CloneCol] == dir
		}
		return got[c[10]]
	}
	others := func(c []string) bool { return len(c) > CloneCol || len(c[10]) == 40 } // (mine이 아니면) 남의 병합기 줄 · 클론에 없는 SHA
	for _, l := range lines {
		switch c := strings.Split(l, "\t"); {
		case len(c) < 12:
		case mine(c):
			q[c[1]], ln[c[2]] = true, true
		case others(c):
			oq[c[1]], oln[c[2]] = true, true
		}
	}
	for _, l := range lines {
		c := strings.Split(l, "\t")
		switch {
		case len(c) < 12:
		case mine(c):
			o = append(o, l)
		case others(c):
			if alone && len(c) <= CloneCol { // 병합기가 하나뿐이면 클론에 없는 SHA는 남의 것이 아니라 gc된 내 것일 수도 — 모름으로 센다
				old++
			}
		case q[c[1]] || ln[c[2]]:
			o = append(o, l)
		case oq[c[1]] || oln[c[2]]: // SHA 없는 줄인데 같은 큐·레인이 남의 것
		default:
			old++
		}
	}
	return o, old
}

// Runs: 일지 줄 → 착지마다 걸린 시간과 묶음 크기, 마지막 착지·돌려보냄의 끝(초). 걸린 시간 = 착지 끝 − 병합기가 그 묶음을 맡은 때(맨 앞
// 구성원의 제출 시각과 그 앞 착지·돌려보냄이 끝난 때 중 늦은 것 — 줄에서 앞 레인을 기다린 시간은 빼고, 착지 시작 칸은 일지 쓰는 때라
// 쓰지 않는다). 후보 SHA로 한 번, 「이미 … 에 있음」 정리는 뺀다(hc-fill status가 쓰던 stRuns — 2026-11-30 ht-alert-smalls)
func Runs(lines []string) (runs []Run, last int64) {
	ts := func(s string) int64 {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return 0
		}
		return t.Unix()
	}
	seen := map[string]bool{}
	for _, l := range lines {
		c := strings.Split(l, "\t")
		if len(c) < 12 || (c[9] != "착지" && c[9] != "돌려보냄") {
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
			runs = append(runs, Run{max(0, end-max(st, last)), n})
		}
		last = max(last, end)
	}
	return runs, last
}

// LineAt: 일지 줄의 적은 시각(1칸, 초). 못 읽으면 0
func LineAt(l string) int64 {
	h, _, _ := strings.Cut(l, "\t")
	t, err := time.Parse(time.RFC3339, h)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// Landing: 착지 단계인가(병합기 기계·워커)
func (r Rec) Landing() bool { return r.Phase == Land || r.Phase == LandOn }

// Parse: 기록 한 장. 꼴이 틀리거나 모르는 판이면 오류
func Parse(b []byte) (Rec, error) {
	var r Rec
	if err := json.Unmarshal(b, &r); err != nil {
		return Rec{}, fmt.Errorf("병합기 기록 꼴이 틀림: %w", err)
	}
	if r.V != Version {
		return Rec{}, fmt.Errorf("모르는 병합기 기록 판 %d", r.V)
	}
	return r, nil
}

// Read <기록 폴더>: 없으면 os.IsNotExist 오류
func Read(dir string) (Rec, error) {
	b, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return Rec{}, err
	}
	return Parse(b)
}

// Write <기록 폴더>: 같은 폴더 임시 파일 → rename(반쯤 쓴 판 없음). V는 늘 Version
func Write(dir string, r Rec) error {
	r.V = Version
	b, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("병합기 기록 만들기: %w", err)
	}
	f, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return fmt.Errorf("병합기 기록 임시 파일: %w", err)
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		os.Remove(f.Name())
		return fmt.Errorf("병합기 기록 쓰기: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return fmt.Errorf("병합기 기록 닫기: %w", err)
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, File)); err != nil {
		os.Remove(f.Name())
		return fmt.Errorf("병합기 기록 바꿔 넣기: %w", err)
	}
	return nil
}
