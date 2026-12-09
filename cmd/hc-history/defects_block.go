package main

// 감사 보고서의 기계 읽기 지적 목록(parseAudit 앞에서 먼저 본다). 꼴의 정의는 internal/findings 한 곳(hc-lane report 판정 관문과 같은 것)

import "herdr-tools/internal/findings"

// findingsBlock: 감사 틀이 보고서 맨 끝에 두라는 기계 읽기 목록(「```hc-findings」 울타리 — 줄마다 등급<TAB>파일:줄 또는 -<TAB>제목, 지적이
// 없으면 빈 울타리). 마지막 울타리가 닫혀 있고 줄이 모두 그 꼴이면 has — 그때는 이 목록만 믿는다(사람 글의 절 머리는 틀이 정하지 않아
// 「## 판정」 다음 줄·앞 차수 절의 이월 지적처럼 머리로는 못 읽는 보고서가 있었다). 판정 줄이 있으면 줄 수가 그 수와 같아야 ok
func findingsBlock(text string) (fs []finding, ok, has bool) {
	b, err := findings.Parse(text)
	if err != nil {
		return nil, false, false
	}
	for _, f := range b {
		fs = append(fs, finding{sev: f.Sev, title: f.Title, file: f.File()})
	}
	want, have := findings.ReportVerdict(text)
	return fs, !have || findings.Count(b) == want, true
}
