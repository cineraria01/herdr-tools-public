// Package findings: 감사 보고서 맨 끝의 기계 읽기 지적 목록(「```hc-findings」 울타리)과 판정 수 — 꼴의 정의는 이 한 곳이다.
// 읽는 쪽 둘이 같은 정의를 쓴다: hc-lane report 판정(감사가 판정을 적을 때 보고서를 검사해 어긋나면 사건을 쓰지 않는다 — 관문)과
// hc-history 결함 장부(착지한 레인의 감사 보고서에서 남은 지적을 읽는다). 감사 지시문 틀이 안내하는 꼴도 이 정의를 따른다:
//
//	```hc-findings
//	중간<TAB>cmd/x/y.go:120<TAB>제목 한 줄
//	낮음<TAB>-<TAB>제목 한 줄
//	```
//
// 줄마다 등급(높음·중간·낮음)<TAB>파일:줄 또는 -<TAB>제목, 지적이 없으면 울타리 안을 비운다. 줄 수는 판정 「높음 n·중간 n·낮음 n」과 같아야 한다.
package findings

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Fence: 여는 울타리 줄(뒤에 줄바꿈). 닫는 울타리는 「```」
const Fence = "```hc-findings"

// LineForm: 목록 한 줄의 꼴(안내 글에 그대로 쓴다)
const LineForm = "등급<TAB>파일:줄 또는 -<TAB>제목"

var (
	lineRe = regexp.MustCompile(`^(높음|중간|낮음)\t([^\t]+)\t(.+)$`)
	// 보고서 글의 판정 줄: 「판정: 감사 완료 — 높음 0 …」·「판정 요약: **높음 0 …**」·「## 판정 요약」 다음 줄도
	reportVerdictRe = regexp.MustCompile(`판정(?:\s*요약)?(?::|[ \t]*\n)[^\n]*?높음\s*(\d+)\s*·\s*중간\s*(\d+)\s*·\s*낮음\s*(\d+)`)
	// report 판정 사건 글의 판정 수 — hc-fill이 받는 꼴(「감사 완료 <ID> 높음 n·중간 n·낮음 n」, cmd/hc-fill/audit2.go)과 같은 띄어쓰기
	msgVerdictRe = regexp.MustCompile(`높음 ([0-9]+)·중간 ([0-9]+)·낮음 ([0-9]+)`)
)

// Finding: 목록 한 줄. Loc는 적힌 그대로(「파일:줄」 또는 「-」)
type Finding struct {
	Sev, Loc, Title string
}

// File: Loc의 파일 경로(「:줄」과 앞 「./」를 뗌, 「-」는 빈 값)
func (f Finding) File() string {
	file, _, _ := strings.Cut(f.Loc, ":")
	if file == "-" {
		return ""
	}
	return strings.TrimPrefix(file, "./")
}

// Counts: 등급별 지적 수
type Counts struct{ High, Mid, Low int }

func (c Counts) String() string {
	return fmt.Sprintf("높음 %d·중간 %d·낮음 %d", c.High, c.Mid, c.Low)
}

// Count: 목록의 등급별 수
func Count(fs []Finding) Counts {
	var c Counts
	for _, f := range fs {
		switch f.Sev {
		case "높음":
			c.High++
		case "중간":
			c.Mid++
		case "낮음":
			c.Low++
		}
	}
	return c
}

// ErrNoBlock: 여는 울타리가 없다. ErrUnclosed: 마지막 여는 울타리 뒤에 닫는 울타리가 없다
var (
	ErrNoBlock  = errors.New("울타리 없음")
	ErrUnclosed = errors.New("울타리가 닫히지 않음")
)

// LineError: 울타리 안 N번째 줄(빈 줄 빼고 1부터)이 꼴이 아니다
type LineError struct {
	N    int
	Line string
}

func (e *LineError) Error() string {
	l := e.Line
	if r := []rune(l); len(r) > 80 {
		l = string(r[:80]) + "…"
	}
	return fmt.Sprintf("%d번째 줄이 탭 3칸 꼴(%s)이 아님: %q", e.N, LineForm, l)
}

// Parse: 보고서 글의 마지막 hc-findings 울타리 → 목록. 울타리 없음·안 닫힘·꼴이 아닌 줄은 오류(ErrNoBlock·ErrUnclosed·*LineError)
func Parse(text string) ([]Finding, error) {
	text = lf(text)
	open := Fence + "\n"
	i := strings.LastIndex(text, open)
	if i < 0 {
		return nil, ErrNoBlock
	}
	body, _, closed := strings.Cut(text[i+len(open):], "```")
	if !closed {
		return nil, ErrUnclosed
	}
	var fs []Finding
	n := 0
	for _, l := range strings.Split(body, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n++
		g := lineRe.FindStringSubmatch(strings.TrimRight(l, "\r"))
		if g == nil {
			return nil, &LineError{N: n, Line: strings.TrimRight(l, "\r")}
		}
		fs = append(fs, Finding{Sev: g[1], Loc: strings.TrimSpace(g[2]), Title: strings.TrimSpace(g[3])})
	}
	return fs, nil
}

// ReportVerdict: 보고서 글의 판정 줄 수(사람 글 — 꼴이 여럿). 없으면 false
func ReportVerdict(text string) (Counts, bool) { return counts(reportVerdictRe, lf(text)) }

// lf: CRLF 보고서(윈도 편집기·CLI가 쓴 것)를 LF로 — 울타리 「```hc-findings\n」·판정 머리 다음 줄을 같은 꼴로 찾는다(감사 atprtzs L15)
func lf(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// MsgVerdict: report 판정 사건 글의 판정 수(hc-fill이 받는 꼴). 없으면 false
func MsgVerdict(msg string) (Counts, bool) { return counts(msgVerdictRe, msg) }

func counts(re *regexp.Regexp, s string) (Counts, bool) {
	g := re.FindStringSubmatch(s)
	if g == nil {
		return Counts{}, false
	}
	h, e1 := strconv.Atoi(g[1])
	m, e2 := strconv.Atoi(g[2])
	l, e3 := strconv.Atoi(g[3])
	if e1 != nil || e2 != nil || e3 != nil {
		return Counts{}, false // 자릿수가 넘친 수
	}
	return Counts{h, m, l}, true
}

// Check: 보고서 글의 목록이 판정 수 want와 맞는지 — 맞지 않으면 「실제 hc-findings: …」에 들어갈 까닭(울타리 없음·줄 꼴·등급별 수)
func Check(text string, want Counts) error {
	fs, err := Parse(text)
	if err != nil {
		return err
	}
	if got := Count(fs); got != want {
		return fmt.Errorf("%s(%d줄)", got, len(fs))
	}
	return nil
}
