package main

// 운영 에이전트 「끝」 사건의 받는 쪽(2026-12-01 ht-age-alert-route, 지휘 범위 추가 — 재감사 실물 M-2): 전에는 에이전트가 쓴 요약 글에서
// 레인 이름을 찾아 주인이 하나일 때만 실었다(alertOwner). 여러 지휘의 레인에 손댔거나 남의 레인 이름을 한 번 말하면 빈 값이 되어 전역 대표
// 한 명에게만 갔다(12-01 00:20 — 세 레인(주인 셋)의 겹침을 풀었는데 소식은 대표에게만). 이제 그 실행이 맡은 항목(oaRun.Keys)의 주인마다
// 한 건 — 손댈 것과 같은 받는 쪽 규칙(adviseRoute). 글에서 이름을 찾지 않는다

import (
	"strings"

	"herdr-tools/internal/opsstate"
)

// oaEndKeyPre: 「끝」 사건 키 머리(뒤에 「<실행 ID>:<받는 쪽>」) — 같은 글을 주인마다 같은 초에 적으니, 키가 없으면 watch의 뜻 열쇠
// (semKey — 키·실행이 없으면 이름·상태·터미널·초·sha·글)가 같아 둘째부터 문에 안 들었다
const oaEndKeyPre = "hf:agent:end:"

// oaEndReport <실행> <글>: 그 실행이 맡은 항목의 주인마다 「끝」 사건 한 건(--to). 주인 없는 항목·사라진 주인의 항목이 있거나 맡은 항목이
// 없으면 --to 없이 한 건 더 — 그 항목들의 프로젝트가 하나면 13칸 저장소를 실어 watch가 그 프로젝트 대표(alert_coord@<프로젝트>)를, 모르거나
// 여럿이면 전역 대표를 고른다(손댈 것 대표 사건 adviseToReps와 같은 길 — ht-backlog-fill-1203 ②: 저장소 칸이 없어 늘 전역 대표에게 갔다).
// 하나라도 못 보냈으면 거짓
func oaEndReport(r *oaRun, msg string) bool {
	var its []opsstate.Item
	for _, k := range r.Keys {
		kind, _, _ := strings.Cut(k, ":")
		kind, _, _ = strings.Cut(kind, "@") // 오래 선 것 단계 「<종류>@<단계>:<이름>」
		its = append(its, opsstate.Item{Key: k, Kind: kind})
	}
	owners, _, rest := adviseRoute(its)
	ok := true
	for _, o := range owners {
		if hcLaneReport("중간", msg, "hc-fill-agent", o, oaEndKeyPre+keyTail(r.ID)+":"+keyTail(o)) != 0 {
			ok = false
		}
	}
	if len(rest) > 0 || len(owners) == 0 {
		if _, rc := hcLaneReportRepo("중간", msg, "hc-fill-agent", "", oaEndKeyPre+keyTail(r.ID)+":-", projRepoID(oaOneProject(rest))); rc != 0 {
			ok = false
		}
	}
	return ok
}

// oaOneProject <항목>: 항목들의 프로젝트(oaProject)가 모두 같은 하나면 그것, 모르는 항목이 섞였거나 여럿·없으면 빈 값
func oaOneProject(its []opsstate.Item) string {
	p := ""
	for _, it := range its {
		q := oaProject(it)
		if q == "" || p != "" && q != p {
			return ""
		}
		p = q
	}
	return p
}
