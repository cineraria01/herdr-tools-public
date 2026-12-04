package workermac

// 기계 점검 판정 가운데 여러 도구가 같은 것을 재는 것(ht-probe-cordon — 두 곳에서 따로 재지 않는다): worker-mac-check(손으로)·hc-sweep
// 건강 점검(바퀴마다 그 기계에서)·hc-lane merger --spec-idle(hc-fill 격리 점검 조각, docs/hc-fill/cordon.md)

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// KeychainLocked: security show-keychain-info의 「User interaction is not allowed」 종료 코드(코어가 SSH 문맥으로 떠 키체인이 막힘).
// 0은 열림, 그 밖은 모름
const KeychainLocked = 36

// KeychainArgs: 로그인 키체인이 열려 있는지만 묻는 명령(암호·항목은 안 다룬다)
func KeychainArgs(home string) []string {
	return []string{"/usr/bin/security", "show-keychain-info", filepath.Join(home, "Library/Keychains/login.keychain-db")}
}

var poolUsableRe = regexp.MustCompile(`(?i)usable now:[ \t]*([0-9]+)`)

// PoolUsable: 풀 프록시 `<명령> status` 출력의 「Usable now: <n>」(지금 쓸 수 있는 계정 수). 줄이 없으면 ok 거짓(모름) — 계정 이름은 읽지 않는다
func PoolUsable(out string) (n int, ok bool) {
	m := poolUsableRe.FindStringSubmatch(out)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// PoolItem: 멀티 풀 점검 출력의 풀 하나 상태(ok · zero · missing · unknown)
type PoolItem struct {
	Name   string
	State  string
	Usable int
	Note   string
}

// ParsePoolSummary: 멀티 풀 probe 줄의 괄호 안 요약(「pxa 1·pxb 0·pxc 없음·pxd 모름(…)」)을 풀별 상태로 푼다.
// 괄호가 없거나 항목이 없으면 nil
func ParsePoolSummary(msg string) map[string]PoolItem {
	l, r := strings.IndexByte(msg, '('), strings.LastIndexByte(msg, ')')
	if l < 0 || r <= l+1 {
		return nil
	}
	out := map[string]PoolItem{}
	for _, part := range strings.Split(msg[l+1:r], "·") {
		part = strings.TrimSpace(part)
		name, rest, ok := strings.Cut(part, " ")
		if !ok || name == "" || rest == "" {
			continue
		}
		rest = strings.TrimSpace(rest)
		if n, err := strconv.Atoi(rest); err == nil && n >= 0 {
			st := "zero"
			if n > 0 {
				st = "ok"
			}
			out[name] = PoolItem{Name: name, State: st, Usable: n}
		} else if strings.HasPrefix(rest, "없음") {
			out[name] = PoolItem{Name: name, State: "missing", Note: rest}
		} else if strings.HasPrefix(rest, "모름") {
			out[name] = PoolItem{Name: name, State: "unknown", Note: rest}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func splitCmdToks(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', '\'', '"', ';', '|', '&', '(', ')':
			return true
		}
		return false
	})
}

// ProxyFromTemplate: 실행 명령 틀에서 proxies(worker.proxy 목록) 가운데 일치하는 첫 풀 명령 이름을 찾는다.
// 없으면 빈 값
func ProxyFromTemplate(tmpl string, proxies []string) string {
	if len(proxies) == 0 || strings.TrimSpace(tmpl) == "" {
		return ""
	}
	want := map[string]bool{}
	for _, p := range proxies {
		if p = strings.TrimSpace(p); p != "" {
			want[p] = true
		}
	}
	for _, tok := range splitCmdToks(tmpl) {
		if tok == "" || strings.HasPrefix(tok, "-") {
			continue
		}
		if want[tok] {
			return tok
		}
		if base := filepath.Base(tok); want[base] {
			return base
		}
	}
	return ""
}

// AgentKind: 실행 인자에서 에이전트 CLI 종류(claude · codex · agy · grok · cursor)를 추정한다. 모르면 빈 값
func AgentKind(args []string) string {
	for _, a := range args {
		for _, tok := range splitCmdToks(a) {
			if tok == "" || strings.HasPrefix(tok, "-") || strings.Contains(tok, "=") {
				continue
			}
			base := strings.ToLower(filepath.Base(tok))
			if strings.Contains(base, ".") {
				continue
			}
			switch {
			case base == "claude" || strings.HasSuffix(base, "claude"):
				return "claude"
			case base == "codex" || strings.HasSuffix(base, "codex"):
				return "codex"
			case base == "agy" || base == "antigravity" || strings.HasSuffix(base, "agy"):
				return "agy"
			case base == "grok" || strings.HasSuffix(base, "grok"):
				return "grok"
			case base == "cursor-agent" || base == "cursor" || strings.HasSuffix(base, "cursor") || base == "teambuild":
				return "cursor"
			}
		}
	}
	return ""
}
