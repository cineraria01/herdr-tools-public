// Package trustq: Claude 폴더 신뢰 질문 화면 판정 — 한 곳(2026-11-24 knob-test-leak). hc-lane 띄운 직후 확인(cmd/hc-lane/start.go)과
// 병합기가 띄운 풀이·풀이 감사 터미널 감시(cmd/hc-merger/resolvewatch.go)가 함께 쓴다. 화면 글자는 Claude 2.1 실측
// (「Is this a project you created or one you trust?」 아래 「❯ No, exit」·「  Yes, I trust this folder」). 넘기는지는 부르는 쪽이
// 설정 lane.auto_trust로 정한다.
//
// 저장소 전체 믿음(ht-trust-dialog, Claude Code 2.1.335 실측 2026-12-03): 다른 저장소의 작업 트리(worktree)에서 띄우면 같은 질문 아래
// 「This folder is part of the repository at:」·다음 줄 <저장소 경로>·「Saying yes trusts that whole repository …」·「Yes, I trust this
// folder and its repository」가 나온다(저장소 뿌리·git 아닌 폴더는 옛 꼴 그대로). 「예」는 그 저장소 아래 전부를 앞으로 믿게 하니 도구가
// 고르지 않는다 — Repo로 갈라, 부르는 쪽이 키 없이 「사람 할 일」을 한 번 알린다(Human·Key). 실물 점검(cmd/hc-sweep upstreamprobe)도 이것으로 본다.
package trustq

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	trustQ    = regexp.MustCompile(`(?m)^ *([❯>] | +)No, exit *$`)
	trustY    = regexp.MustCompile(`(?m)^ *([❯>] | +)Yes, I trust this folder *$`)
	repoY     = regexp.MustCompile(`(?m)^ *([❯>] | +)` + regexp.QuoteMeta(repoYes) + ` *$`)
	trustCurN = regexp.MustCompile(`(?m)^ *[❯>] No, exit *$`)
	trustCurY = regexp.MustCompile(`(?m)^ *[❯>] Yes, I trust this folder *$`)
	codexY    = regexp.MustCompile(`(?m)^ *([›❯>] | +)(?:[0-9]+\. )?Trust and continue *$`)
	codexN    = regexp.MustCompile(`(?m)^ *([›❯>] | +)(?:[0-9]+\. )?Quit *$`)
	codexCurY = regexp.MustCompile(`(?m)^ *[›❯>] (?:[0-9]+\. )?Trust and continue *$`)
	codexCurN = regexp.MustCompile(`(?m)^ *[›❯>] (?:[0-9]+\. )?Quit *$`)
	grokY     = regexp.MustCompile(`(?m)^ *Yes, proceed(?: +y)? *$`)
	grokN     = regexp.MustCompile(`(?m)^ *No, quit(?: +n)? *$`)
	grokPath  = regexp.MustCompile(`(?m)^[ \t]+(/[^\t\n ]+)\s*$`)
)

// 저장소 전체 믿음 창 글자(2.1.335 실측)
const (
	repoAt  = "This folder is part of the repository at"
	repoYes = "Yes, I trust this folder and its repository"
)

// 판정
const (
	None     = iota // 신뢰 질문 화면이 아니다
	Keys            // 질문이다 — 보낼 키(Down·Enter 또는 Enter)
	NoCursor        // 질문 글자는 맞는데 커서(❯)가 어느 줄에도 안 보인다 — 건드리지 않는다
	Odd             // 신뢰 질문 같은데 글자가 다르다 — 건드리지 않는다
	Repo            // 저장소 전체 믿음 질문 — 사람이 고른다(키 없음, Human으로 한 번 알림)
)

// Seen: 신뢰 질문으로 보이는 화면인가(글자가 정확한지는 Look)
func Seen(scr string) bool {
	return strings.Contains(scr, "Accessing workspace") || strings.Contains(scr, "trust this folder") ||
		strings.Contains(scr, "Trust this folder?") ||
		strings.Contains(scr, "Do you trust") || strings.Contains(scr, "one you trust?")
}

// Look: 화면 판정과 보낼 키(hc keys 이름 — down·up·enter, grok은 y).
// allow는 그 레인의 작업 트리·읽기 사본. grok 폴더 질문(「Do you trust the contents of this directory?」
// ·「Yes, proceed」·「No, quit」)은 경로 줄이 그 중 하나와 같을 때만 y. 다른 폴더·`..`·경로를 모르면 Odd.
// allow를 안 주면 Claude·agy·codex 판정은 그대로다.
func Look(scr string, allow ...string) (int, []string) {
	if !Seen(scr) {
		return None, nil
	}
	// 선택지 줄(커서·들여쓰기만 앞에)일 때만 — 작업 화면에 창 글 조각이 줄 가운데 찍힌 것은 창이 아니다(ht-full-audit-fix)
	if repoY.MatchString(scr) && trustQ.MatchString(scr) {
		return Repo, nil
	}
	if strings.Contains(scr, "Trust this folder?") && codexY.MatchString(scr) && codexN.MatchString(scr) {
		switch {
		case codexCurY.MatchString(scr):
			return Keys, []string{"enter"}
		case codexCurN.MatchString(scr):
			locY := codexY.FindStringIndex(scr)
			locN := codexN.FindStringIndex(scr)
			if locY != nil && locN != nil && locY[0] < locN[0] {
				return Keys, []string{"up", "enter"}
			}
			return Keys, []string{"down", "enter"}
		}
		return NoCursor, nil
	}
	if strings.Contains(scr, "Do you trust the contents of this directory?") {
		if grokY.MatchString(scr) && grokN.MatchString(scr) {
			if p, ok := grokShownPath(scr); ok && dirAllowed(p, allow) {
				return Keys, []string{"y"}
			}
		}
		return Odd, nil
	}
	isClaudeQ := strings.Contains(scr, "Is this a project you created or one you trust?")
	isAgyQ := strings.Contains(scr, "Do you trust the contents of this project?")
	if (!isClaudeQ && !isAgyQ) || !trustQ.MatchString(scr) || !trustY.MatchString(scr) {
		return Odd, nil
	}
	switch {
	case trustCurN.MatchString(scr):
		locY := trustY.FindStringIndex(scr)
		locN := trustQ.FindStringIndex(scr)
		if locY != nil && locN != nil && locY[0] < locN[0] {
			return Keys, []string{"up", "enter"}
		}
		return Keys, []string{"down", "enter"}
	case trustCurY.MatchString(scr):
		return Keys, []string{"enter"}
	}
	return NoCursor, nil
}

func grokShownPath(scr string) (string, bool) {
	ms := grokPath.FindAllStringSubmatch(scr, -1)
	if len(ms) != 1 {
		return "", false
	}
	return ms[0][1], true
}

// dirAllowed: 화면 경로가 allow(작업 트리·읽기 사본) 중 하나와 같다. `..`·`./`·생략(…)은 외부 가져오기 질문과 같이 거절한다.
func dirAllowed(shown string, allow []string) bool {
	if !plainAbs(shown) {
		return false
	}
	s := filepath.Clean(shown)
	for _, a := range allow {
		if plainAbs(a) && filepath.Clean(a) == s {
			return true
		}
	}
	return false
}

func plainAbs(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" || !strings.HasPrefix(p, "/") {
		return false
	}
	return !strings.Contains(p, "…") && !strings.Contains(p, "/../") && !strings.HasSuffix(p, "/..") && !strings.Contains(p, "/./")
}

// RepoPath: 저장소 전체 믿음 창의 저장소 경로(「… repository at:」 같은 줄 뒤, 비었으면 다음 줄). 경로 꼴이 아니면 빈 값
func RepoPath(scr string) string {
	ls := strings.Split(scr, "\n")
	for i, l := range ls {
		_, rest, ok := strings.Cut(l, repoAt)
		if !ok {
			continue
		}
		rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ":"))
		if rest == "" && i+1 < len(ls) {
			rest = strings.TrimSpace(ls[i+1])
		}
		if strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, "~") {
			return strings.TrimSuffix(rest, ".")
		}
		return ""
	}
	return ""
}

// Human: 「사람 할 일」 알림 글. addr은 그 터미널 주소(<기계>/<ID>면 그 기계), local은 주소에 기계가 없을 때의 이 기계 이름,
// repo는 RepoPath(빈 값이면 dir — 그 터미널 작업 폴더)
func Human(addr, local, repo, dir string) string {
	m := local
	if i := strings.LastIndex(addr, "/"); i > 0 {
		m = addr[:i]
	}
	if m == "" {
		m = "-"
	}
	where := repo
	if where == "" {
		where = dir + "(이 폴더가 든 저장소)"
	}
	return "사람 할 일: 폴더 믿음 확인 — " + m + " " + where + " — 그 터미널(" + addr + ")이 Claude 「저장소 전체를 믿겠냐」 창에서 멈춰 있다" +
		"(「" + repoYes + "」를 고르면 그 저장소 아래는 다시 안 묻는다 · 믿지 않으면 「No, exit」). 도구는 고르지 않는다 — hc read " + addr
}

// Key: 그 터미널의 「사람 할 일 · 폴더 믿음」 사건 열쇠(같은 터미널에 한 번)
func Key(addr string) string { return "hc-trust-repo:" + addr }
