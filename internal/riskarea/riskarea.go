// Package riskarea: 스스로 고치지 않고 「결정 필요」로 넘기는 위험 영역 — 자가 점검 루프와 결함 장부(hc-history defect)가 같이 쓰는 한 표.
// 자가 점검 설계(2026-11-23 「(바) 위험 영역」)와 결함 장부 설계(2026-12-03 「위험 영역」)의 목록을 개인 값 없이 여기 한 곳에 둔다 —
// 개인 저장소 docs/ht-selfcheck.md가 이 표를 가리키게 한다(목록을 두 벌 두지 않는다 — 그 문서 고치기는 개인 저장소 몫, 지휘가 한다)
package riskarea

import "strings"

// Area: 영역 하나 — 이름, 왜, 그 영역의 저장소 경로 머리(폴더는 「/」로 끝, 파일은 그 글자로 시작) 또는 도구 이름
type Area struct {
	Name  string
	Why   string
	Paths []string
	Tools []string
}

// Areas: 차례가 곧 판정 차례(먼저 맞는 것). 경로는 저장소 뿌리에서
var Areas = []Area{
	{Name: "착지 관문", Why: "main 보호",
		Paths: []string{"cmd/hc-lane/land", "cmd/hc-lane/guard", "cmd/hc-lane/push", ".claude/herdr-verify.sh"}, Tools: []string{"herdr-land"}},
	{Name: "병합기", Why: "main 보호", Paths: []string{"cmd/hc-merger/"}, Tools: []string{"hc-merger"}},
	{Name: "hc-sweep 닫기·지우기·고아 거두기", Why: "남의 터미널·프로세스를 끄고 폴더를 지운다",
		Paths: []string{"cmd/hc-sweep/"}, Tools: []string{"hc-sweep"}},
	{Name: "herdr-hooks", Why: "편집 가드·질문 창 금지 — 안전장치", Paths: []string{"cmd/herdr-hooks/"}, Tools: []string{"herdr-hooks"}},
	{Name: "herdr-sync", Why: "모든 기계에 쓴다",
		Paths: []string{"cmd/herdr-sync/", "cmd/herdr-settings-merge/"}, Tools: []string{"herdr-sync", "herdr-settings-merge"}},
	{Name: "publish", Why: "공개", Paths: []string{"cmd/herdr-tools-publish/"}, Tools: []string{"herdr-tools-publish"}},
	{Name: "원격 접근 설정", Why: "ssh 키·sshd·launchd", Paths: []string{"cmd/worker-mac-setup/"}, Tools: []string{"worker-mac-setup"}},
	{Name: "launchd", Why: "상주 작업 등록", Paths: []string{"launchd/", "cmd/hc-launchd-guard/"}, Tools: []string{"launchd", "hc-launchd-guard"}},
	{Name: "루프의 눈", Why: "자기 눈을 고치면 증상이 사라진 것처럼 보인다",
		Paths: []string{"cmd/hc-lane/logs", "internal/oplog/"}},
}

// Of: 경로(저장소 뿌리에서, 「./」·앞 「/」 없이) 또는 도구 이름이 위험 영역이면 그 이름, 아니면 빈 값
func Of(pathOrTool string) string {
	p := strings.TrimPrefix(strings.TrimSpace(pathOrTool), "./")
	if p == "" {
		return ""
	}
	for _, a := range Areas {
		for _, t := range a.Tools {
			if p == t {
				return a.Name
			}
		}
		for _, h := range a.Paths {
			if strings.HasPrefix(p, h) {
				return a.Name
			}
		}
	}
	return ""
}
