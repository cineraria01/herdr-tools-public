package main

// 감사 보고서 글 → 남은 지적(결함 장부 출처 (b)). 맨 끝 기계 읽기 목록(hc-findings — defects_block.go)이 있으면 그것만 믿고,
// 없는 옛 보고서는 사람 글의 절 머리·번호 목록을 읽는다. defects_src.go가 600줄에 닿아 나눴다

import (
	"regexp"
	"strings"

	"herdr-tools/internal/findings"
)

// 감사 지적 절 머리 꼴(실제 reports/audit-*.md에서 본 것): 「낮음 1 — 제목」·「낮음 1 · 제목」·「[낮음] 1. 제목」·「[낮음 1] 제목」·
// 「[낮음] L2 제목」·「[중간 M-1] 제목」·「L2(낮음) 제목」·「L-1 [낮음] 제목」·「M1 — 제목」·「1. [낮음] 제목」. 심각도 낱말이 머리 맨 앞에 있어야 한다
// (「앞 차수에서 남은 낮음」 같은 묶음 머리는 지적이 아니다). 머리 말고 「## 지적」 절의 번호 목록 「1. **낮음** · `파일:줄` · 글」도 지적이다(listItem)
var (
	sevHead = []*regexp.Regexp{
		regexp.MustCompile(`^\d+\.\s*\[?(높음|중간|낮음)\]?`),
		regexp.MustCompile(`^\[(높음|중간|낮음)(?:\s*(?:[HML]-?)?\d+)?(?:\s*[,→][^\]]*)?\]\s*(?:[HML]-?\d+\s|\d+\.?)?`), // 「[낮음, 그대로 남음]」·「[중간 → 고쳐짐]」도
		regexp.MustCompile(`^(?:[HML])-?\d+\.?\s*[\[(](높음|중간|낮음)[\])]`),
		regexp.MustCompile(`^([HML])-?\d+\.?(?:\s|$|—|·|:)`),
		regexp.MustCompile(`^(높음|중간|낮음)\s*\d*`),
	}
	sevWord    = regexp.MustCompile(`^(?:높음|중간|낮음)(?:\s|$)`) // 「M1 중간 — 제목」의 코드 뒤 낱말
	sevLetter  = map[string]string{"H": "높음", "M": "중간", "L": "낮음"}
	listItem   = regexp.MustCompile(`^\d+\.\s*\*\*\[?(높음|중간|낮음)\]?(?:\s*[HML]?-?\d+)?(.*)$`) // 뒤 「**」는 listOf가 뗀다
	tickRe     = regexp.MustCompile("`([^`]+)`")
	pathRe     = regexp.MustCompile(`^\.?[A-Za-z0-9_@-][A-Za-z0-9_.@/-]*\.[A-Za-z0-9]+(?::[0-9,\-–~]+)?$`)
	parenHead  = regexp.MustCompile(`^\([^)]*\)\s*`)
	fixedWords = []string{"고쳐짐", "이미 됨", "고침 확인", "에서 고침"}
	quoted     = regexp.MustCompile("「[^」]*」|`[^`]*`") // 제목이 인용한 글(「이미 됨」은 …) — 고침 표시가 아니다
	// 묶음 머리 「L-1·L-2·L-3 [낮음] 앞 차수 그대로」 — 코드마다 지적 하나. 밑의 글머리 「- L-1: 글」이 그 코드의 제목
	groupHead = regexp.MustCompile(`^([HML]-?\d+(?:\s*[·,]\s*[HML]-?\d+)+)\s*[\[(](높음|중간|낮음)[\])]\s*(.*)$`)
	codeRe    = regexp.MustCompile(`[HML]-?\d+`)
	codeItem  = regexp.MustCompile(`^[-*]\s+\**([HML]-?\d+)\**\s*[:：]\s*(.+)$`)
	// 「## 낮음 (앞 차수 이월)」 절의 글머리 「- 낮음 1 글(`파일`), 낮음 2 글, …」 — 심각도+번호마다 지적 하나
	sevBullet = regexp.MustCompile(`^[-*]\s+\**(?:높음|중간|낮음)\s+\d+\s`)
	sevNum    = regexp.MustCompile(`(높음|중간|낮음)\s+\d+\s`)
	prevWord  = regexp.MustCompile(`(?:앞|이전)\s*(?:차수|지적|감사)`) // 앞 차수 절 머리말(prevSec) — 「앞으로」는 아니다
)

func isFixed(s string) bool {
	s = quoted.ReplaceAllString(s, "")
	for _, w := range fixedWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// pathOf: 백틱 글 가운데 처음 파일 경로처럼 생긴 것(뒤 「:줄」 뺌)
func pathOf(s string) string {
	for _, g := range tickRe.FindAllStringSubmatch(s, -1) {
		if p := strings.TrimSpace(g[1]); pathRe.MatchString(p) {
			p, _, _ = strings.Cut(p, ":")
			return strings.TrimPrefix(p, "./")
		}
	}
	return ""
}

// headOf: 「###」 머리 줄의 지적(심각도·제목·머리의 파일) — 지적 머리가 아니면 false
func headOf(h string) (sev, title, file string, ok bool) {
	for _, re := range sevHead {
		g := re.FindStringSubmatch(h)
		if g == nil {
			continue
		}
		sev = g[1]
		if s, ok := sevLetter[sev]; ok {
			sev = s
		}
		rest := strings.TrimSpace(h[len(g[0]):])
		for {
			r := strings.TrimLeft(rest, " —–:·.-")
			r = sevWord.ReplaceAllString(parenHead.ReplaceAllString(r, ""), "")
			if r == rest {
				break
			}
			rest = r
		}
		parts := strings.Split(rest, " — ")
		for len(parts) > 1 {
			last := strings.TrimSpace(parts[len(parts)-1])
			if p := pathOf(last); p != "" && strings.Trim(last, "`") == strings.Trim(tickRe.FindString(last), "`") {
				file = p
			} else if !isFixed(last) {
				break
			}
			parts = parts[:len(parts)-1]
		}
		title = strings.TrimSpace(strings.Join(parts, " — "))
		return sev, title, file, title != "" // 제목 없는 「## 높음」은 묶음 머리
	}
	return "", "", "", false
}

// prevSec: 앞 차수 지적을 되짚는 절(「앞 지적의 고침」·「앞 차수 지적 — 고쳐졌나」·「앞 감사 지적 — 모두 고쳐짐」·「앞 차수(…) 지적 처리」·
// 「앞 차수 지적 확인」) — 그 안의 지적은 「그대로」가 아니면 고쳐진 것(수용·보강도). 앞 차수를 되짚는 머리말(prevWord)이 있어야 한다 —
// 「앞」만 보면 「## 앞으로 확인할 것」 같은 미래형 절도 앞 차수 절로 읽어 그 안의 지적을 빼먹었다(2차 감사 7035ebbd92fa)
func prevSec(h string) bool {
	if !prevWord.MatchString(h) {
		return false
	}
	for _, w := range []string{"고침", "고쳐", "처리", "확인", "반영"} {
		if strings.Contains(h, w) {
			return true
		}
	}
	return false
}

// codeKey: 「L-1」·「L1」을 같은 코드로
func codeKey(c string) string { return strings.ReplaceAll(c, "-", "") }

// groupOf: 묶음 머리 → 코드마다 지적(제목은 「<코드> <머리 나머지>」 — 밑의 글머리가 바꾼다). 묶음 머리가 아니면 nil
func groupOf(h string, fixed bool) (fs []finding, codes []string) {
	g := groupHead.FindStringSubmatch(h)
	if g == nil {
		return nil, nil
	}
	rest := strings.TrimSpace(g[3])
	for _, c := range codeRe.FindAllString(g[1], -1) {
		fs = append(fs, finding{sev: g[2], title: strings.TrimSpace(c + " " + rest), file: pathOf(rest), fixed: fixed})
		codes = append(codes, codeKey(c))
	}
	return fs, codes
}

// sevItems: 심각도 절 글머리 한 줄의 「낮음 1 글, 낮음 2 글」 → 번호마다 지적(제목은 그 조각, 파일은 조각의 첫 백틱 경로)
func sevItems(t string, fixed func(string) bool) []finding {
	var fs []finding
	ix := sevNum.FindAllStringSubmatchIndex(t, -1)
	for i, m := range ix {
		end := len(t)
		if i+1 < len(ix) {
			end = ix[i+1][0]
		}
		seg := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(t[m[1]:end]), ",·"))
		fs = append(fs, finding{sev: t[m[2]:m[3]], title: strings.ReplaceAll(seg, "**", ""), file: pathOf(seg), fixed: fixed(seg)})
	}
	return fs
}

// listOf: 번호 목록 지적 줄의 나머지 「** · `파일:줄` · 글」·「 · `파일:줄`** — 글」 → 제목·파일(맨 앞이 백틱 경로면 그것, 아니면 글의 첫 백틱 경로)
func listOf(rest string) (title, file string) {
	const sep = " —–:·-"
	t := strings.TrimLeft(strings.ReplaceAll(rest, "**", ""), sep)
	if g := tickRe.FindStringIndex(t); g != nil && g[0] == 0 && pathOf(t[:g[1]]) != "" {
		return strings.TrimSpace(strings.TrimLeft(t[g[1]:], sep)), pathOf(t[:g[1]])
	}
	return strings.TrimSpace(t), pathOf(t)
}

// fenceMark: 코드 울타리 줄의 머리(``` 또는 ~~~ 세 글자 이상), 아니면 ""
func fenceMark(t string) string {
	for _, c := range []string{"`", "~"} {
		if n := len(t) - len(strings.TrimLeft(t, c)); n >= 3 {
			return t[:n]
		}
	}
	return ""
}

// parseAudit: 보고서 글 → 지적. 절 머리(##~#### 꼴)와 「지적」 절(##)의 번호 목록만 믿는다 — 지적은 심각도로 시작하는 머리·목록 줄, 아니면 「##」는 새 절.
// 지적이 하나도 없는데 판정 줄이 0·0·0이 아니거나 판정 줄도 없으면 못 읽음. 번호 목록을 하나라도 읽었으면 앞 차수 절 밖 지적 수가 판정 줄의
// 「높음 n · 중간 n · 낮음 n」과 같아야 읽음 — 목록은 절 머리보다 느슨해 일부만 읽힐 수 있다(절 머리 꼴은 묶음 머리 「L-1·L-2·L-3 [낮음]」로
// 실물 130개 가운데 6개가 수가 달라 견주지 않는다 — 견주면 읽은 지적까지 버린다)
func parseAudit(text string) ([]finding, bool) {
	if fs, ok, has := findingsBlock(text); has {
		return fs, ok
	}
	var fs []finding
	prev, sec, sevSec, listed := false, false, false, false
	cur := -1
	group := map[string]int{} // 묶음 머리의 코드 → 지적 자리(다음 머리까지)
	n := map[string]int{}     // 앞 차수 절 밖 지적 수(심각도마다)
	add := func(f finding) {
		fs = append(fs, f)
		if !prev {
			n[f.sev]++
		}
	}
	fixedIn := func(s string) bool { return isFixed(s) || prev && !strings.Contains(s, "그대로") }
	fence := "" // 코드 울타리 안 줄(셸 주석 「# …」 등)은 절 머리·지적이 아니다(ht-audit-fix-1212 작업 중 발견)
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case fence == "" && fenceMark(t) != "": // 여는 울타리
			fence = fenceMark(t)
			continue
		case fence != "" && strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "": // 닫는 울타리 — 같은 글자로 그 길이 이상, 뒤 글 없음
			fence = ""
			continue
		case fence != "":
			continue
		}
		if strings.HasPrefix(t, "#") {
			lv := len(t) - len(strings.TrimLeft(t, "#"))
			cur, group = -1, map[string]int{}
			h := strings.TrimSpace(t[lv:])
			grouped := groupHead.MatchString(h)
			sev, title, file, ok := headOf(h)
			if lv == 2 && (grouped || ok) { // 「## 지적 머리」는 새 절
				prev, sec, sevSec = false, false, false
			}
			if gfs, codes := groupOf(h, fixedIn(t)); lv >= 2 && grouped {
				for i, f := range gfs {
					add(f)
					group[codes[i]] = len(fs) - 1
				}
				continue
			}
			switch {
			case lv >= 2 && ok:
				add(finding{sev: sev, title: title, file: file, fixed: fixedIn(t)})
				cur = len(fs) - 1
			case lv <= 2:
				prev = lv == 2 && prevSec(t)
				sevSec = lv == 2 && sevWord.MatchString(h)
				sec = lv == 2 && (strings.Contains(t, "지적") || sevSec) // 「## 낮음」 절의 목록도
			}
			continue
		}
		if g := codeItem.FindStringSubmatch(t); g != nil {
			if i, ok := group[codeKey(g[1])]; ok {
				fs[i].title, fs[i].file = strings.TrimSpace(strings.ReplaceAll(g[2], "**", "")), pathOf(g[2])
				continue
			}
		}
		if sevSec && sevBullet.MatchString(t) {
			for _, f := range sevItems(t, fixedIn) {
				add(f)
			}
			cur = -1
			continue
		}
		if g := listItem.FindStringSubmatch(t); g != nil && sec {
			title, file := listOf(g[2])
			add(finding{sev: g[1], title: title, file: file, fixed: isFixed(t) || prev && !strings.Contains(t, "그대로")})
			listed, cur = listed || !prev, -1
			continue
		}
		if cur >= 0 && fs[cur].file == "" {
			fs[cur].file = pathOf(t)
		}
	}
	v, have := findings.ReportVerdict(text)
	if listed {
		return fs, have && v == findings.Counts{High: n["높음"], Mid: n["중간"], Low: n["낮음"]}
	}
	if len(fs) > 0 {
		return fs, true
	}
	return nil, have && v == findings.Counts{}
}
