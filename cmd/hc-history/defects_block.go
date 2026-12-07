package main

// 감사 보고서의 기계 읽기 지적 목록(parseAudit 앞에서 먼저 본다). defects_src.go가 600줄을 넘어 나눴다

import (
	"regexp"
	"strconv"
	"strings"
)

var blockLine = regexp.MustCompile(`^(높음|중간|낮음)\t([^\t]+)\t(.+)$`) // 목록 한 줄

// findingsBlock: 감사 틀이 보고서 맨 끝에 두라는 기계 읽기 목록(「```hc-findings」 울타리 — 줄마다 등급<TAB>파일:줄 또는 -<TAB>제목, 지적이
// 없으면 빈 울타리). 마지막 울타리가 닫혀 있고 줄이 모두 그 꼴이면 has — 그때는 이 목록만 믿는다(사람 글의 절 머리는 틀이 정하지 않아
// 「## 판정」 다음 줄·앞 차수 절의 이월 지적처럼 머리로는 못 읽는 보고서가 있었다). 판정 줄이 있으면 줄 수가 그 수와 같아야 ok
func findingsBlock(text string) (fs []finding, ok, has bool) {
	const open = "```hc-findings\n"
	i := strings.LastIndex(text, open)
	if i < 0 {
		return nil, false, false
	}
	body, _, closed := strings.Cut(text[i+len(open):], "```")
	if !closed {
		return nil, false, false
	}
	n := map[string]int{}
	for _, l := range strings.Split(body, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		g := blockLine.FindStringSubmatch(strings.TrimRight(l, "\r"))
		if g == nil {
			return nil, false, false
		}
		file, _, _ := strings.Cut(strings.TrimSpace(g[2]), ":")
		if file == "-" {
			file = ""
		}
		fs = append(fs, finding{sev: g[1], title: strings.TrimSpace(g[3]), file: strings.TrimPrefix(file, "./")})
		n[g[1]]++
	}
	g := verdictRe.FindStringSubmatch(text)
	ok = g == nil || strconv.Itoa(n["높음"]) == g[1] && strconv.Itoa(n["중간"]) == g[2] && strconv.Itoa(n["낮음"]) == g[3]
	return fs, ok, true
}
