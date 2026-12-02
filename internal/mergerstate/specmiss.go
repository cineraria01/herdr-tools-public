package mergerstate

// 「미리 검증만 계속 짐」 재료(ht-spec-miss-alert, 2026-12-02 — 한 저장소의 추측 검증 46건이 모두 같은 시험에서 졌는데 병합기가 착지마다
// 직접 검증으로 통과시켜 9시간 넘게 아무 데도 안 나왔다): 병합기 일지에서 맨 끝 착지부터 거슬러 이어진 「추측 실패 → 직접 통과」 착지
// 수와 그 첫 실패 시험. 추측이 계속 지는데 착지 검증은 통과하면 두 검증이 다른 것을 재고 있다는 표시다(진짜 결함이면 직접 검증도 진다).
// 일지 요약(Hist.SpecMiss)에 실려 hc-fill advise(merge-spec-miss)가 읽는다 — docs/ops/advise.md

import "strings"

// SpecMissTag: 일지 결과 칸(10칸) — 병합기가 맨 앞 추측 실패로 직접 검증하기로 한 바퀴(착지 스크립트 길의 옆으로 뺌 포함)에 그 추측의
// 실패 기록에서 읽은 첫 실패 시험을 맨 앞 구성원마다 한 줄(추측 아이디마다 한 번). 까닭 칸 「추측 <아이디 8>(<기계>) 실패, 첫 실패
// 「<시험 줄>」 — 구성원 …」, 모르면 「첫 실패 모름(기록 못 읽음)」·「첫 실패 모름(시험 줄 꼴 아님)」(옛 판은 까닭 없이 「첫 실패 모름」)
const SpecMissTag = "추측 실패 기록"

// specMissTest: 까닭 칸의 첫 실패 시험 머리
const specMissTest = "첫 실패 「"

// SpecMissKeep: Lanes·Tests에 싣는 최근 착지 수
const SpecMissKeep = 5

// SpecMiss: 맨 끝 착지부터 거슬러 이어진 「추측 실패 → 직접 통과」 착지. 미리 검증한 판 그대로 착지(추측 통과)나 직접 검증 실패(반송)를
// 만나면 끊는다. 추측이 없던 착지(추측 없음·묶음·맡길 기계 없음 등)는 어느 쪽도 아니라 건너뛴다. 「추측 실패」 착지인데 그 구성원의
// SpecMissTag 줄이 없으면(그 줄을 안 쓰던 옛 판 병합기의 일지) 거기서 끊는다 — 모름을 실패로 세지 않는다
type SpecMiss struct {
	Run   int      `json:"run"`             // 이어진 착지 수
	Lanes []string `json:"lanes,omitempty"` // 그 가운데 최근 SpecMissKeep번의 레인(묶음은 「a+b」, 이른 차례)
	Tests []string `json:"tests,omitempty"` // 같은 차례의 첫 실패 시험 줄(모르면 빈 값)
	// Unread·NotTest: Tests의 모름 가운데 추측 실패 기록을 못 읽은 수 · 읽었는데 시험 줄 꼴이 아닌 수(나머지 모름은 까닭 없는 옛 판 줄)
	Unread  int `json:"unread,omitempty"`
	NotTest int `json:"not_test,omitempty"`
}

// SpecMissWhy: 착지·반송 줄 까닭 칸의 직접 검증 까닭이 추측 실패인가(내장 착지 길 「추측 실패」, 착지 스크립트 길 「옆으로 뺌」).
// 결함 장부의 흔들리는 시험(cmd/hc-history defects_src.go)도 이것으로 가른다
func SpecMissWhy(why string) bool {
	return strings.Contains(why, ", 직접 검증(추측 실패)") || strings.Contains(why, ", 직접 검증(옆으로 뺌)")
}

// specPassWhy: 맨 앞 추측이 통과한 착지 — 미리 검증한 판 그대로, 또는 통과했는데 착지가 검증을 다시 돈 것(「추측 통과 — 검증 스크립트가
// 건너뛰지 않음」·「추측 통과 뒤 바뀐 파일 n개」). 기준 움직임·모름은 추측 결과를 못 쓴 것이라 어느 쪽도 아니다
func specPassWhy(why string) bool {
	return PreVerified(why) || strings.Contains(why, ", 직접 검증(추측 통과")
}

// SpecMissTestOf:SpecMissTag 줄 까닭 칸의 첫 실패 시험 줄(「첫 실패 모름」·꼴이 다르면 빈 값). 일지 까닭 칸은 300바이트에서 잘리니
// 닫는 「」」가 없으면 끝까지
func SpecMissTestOf(why string) string {
	_, r, ok := strings.Cut(why, specMissTest)
	if !ok {
		return ""
	}
	if i := strings.LastIndex(r, "」"); i >= 0 {
		r = r[:i]
	}
	return strings.TrimSpace(r)
}

// 첫 실패 모름의 까닭 둘(ht-smalls-1203): 추측 실패 기록을 못 읽음 · 읽었는데 시험 줄 꼴이 아님(검사 스크립트 실패 등)
const (
	specMissUnread  = "첫 실패 모름(기록 못 읽음)"
	specMissNotTest = "첫 실패 모름(시험 줄 꼴 아님)"
)

// SpecMissLine: SpecMissTag 줄 까닭(구성원 꼬리 앞) — id8·기계·첫 실패 시험 줄(빈 값 = 모름). read: 추측 실패 기록을 읽었나(모름의 까닭)
func SpecMissLine(id8, mach, test string, read bool) string {
	switch {
	case !read:
		return "추측 " + id8 + "(" + mach + ") 실패, " + specMissUnread
	case test == "":
		return "추측 " + id8 + "(" + mach + ") 실패, " + specMissNotTest
	}
	return "추측 " + id8 + "(" + mach + ") 실패, " + specMissTest + test + "」"
}

// SpecMissOf <그 병합기 일지 줄>: 맨 끝 착지부터 이어진 「추측 실패 → 직접 통과」(일지 줄 꼴은 Runs와 같은 12칸 이상)
func SpecMissOf(lines []string) *SpecMiss {
	type land struct {
		sha         string
		miss, stop  bool // 추측 실패 → 직접 통과 · 끊음(추측 통과·직접 검증 실패)
		known       bool // 추측 실패인데 구성원의 SpecMissTag 줄이 있다
		lanes, test string
		why         string // 모름의 까닭 — 그 줄의 specMissUnread·specMissNotTest(옛 판 줄은 빈 값)
	}
	var ls []land
	test, seen := map[string]string{}, map[string]bool{} // 큐 이름 → 첫 실패 시험(줄이 있으면 키가 있다)
	why := map[string]string{}
	for _, l := range lines {
		c := strings.Split(l, "\t")
		if len(c) < 12 {
			continue
		}
		switch {
		case c[9] == SpecMissTag:
			test[c[1]], why[c[1]] = SpecMissTestOf(c[11]), ""
			for _, w := range []string{specMissUnread, specMissNotTest} {
				if strings.Contains(c[11], w) {
					why[c[1]] = w
				}
			}
		case c[9] == "돌려보냄" && strings.Contains(c[11], ", 직접 검증("):
			ls = append(ls, land{stop: true})
		case c[9] != "착지" || strings.Contains(c[11], "이미 ") && strings.Contains(c[11], " 에 있음"):
		case seen[c[10]]: // 묶음의 다음 구성원
			x := &ls[len(ls)-1]
			if x.sha == c[10] {
				x.lanes += "+" + c[2]
				if t, ok := test[c[1]]; ok && x.miss && !x.known {
					x.known, x.test, x.why = true, t, why[c[1]]
				}
			}
		default:
			seen[c[10]] = true
			x := land{sha: c[10], lanes: c[2], stop: specPassWhy(c[11]), miss: SpecMissWhy(c[11])}
			if t, ok := test[c[1]]; ok && x.miss {
				x.known, x.test, x.why = true, t, why[c[1]]
			}
			ls = append(ls, x)
		}
	}
	o := &SpecMiss{}
	for i := len(ls) - 1; i >= 0; i-- {
		x := ls[i]
		if x.stop || x.miss && !x.known {
			break
		}
		if !x.miss {
			continue
		}
		o.Run++
		if len(o.Lanes) < SpecMissKeep {
			o.Lanes, o.Tests = append([]string{x.lanes}, o.Lanes...), append([]string{x.test}, o.Tests...)
			switch x.why {
			case specMissUnread:
				o.Unread++
			case specMissNotTest:
				o.NotTest++
			}
		}
	}
	return o
}
