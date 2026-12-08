package workermac

// 기계 점검 판정 가운데 여러 도구가 같은 것을 재는 것(ht-probe-cordon — 두 곳에서 따로 재지 않는다): worker-mac-check(손으로)·hc-sweep
// 건강 점검(바퀴마다 그 기계에서)·hc-lane merger --spec-idle(hc-fill 격리 점검 조각, docs/hc-fill/cordon.md)

import (
	"encoding/json"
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

type poolStatusJSON struct {
	OK          *bool  `json:"ok"`
	Running     *bool  `json:"running"`
	Pool        string `json:"pool"`
	UsableCount *int   `json:"usableCount"`
	TotalCount  *int   `json:"totalCount"`
	// Remote: Rust판은 bool, Node판은 URL 문자열 — 타입이 갈려도 파싱이 깨지지 않게 날것으로 받는다
	Remote   json.RawMessage `json:"remote"`
	Accounts []struct {
		Usable *bool `json:"usable"`
	} `json:"accounts"`
}

// poolRemoteOn: remote 칸이 원격 풀을 가리키는가(없음·null·false·""은 아님, true·빈 아닌 문자열 등은 맞음)
func poolRemoteOn(raw json.RawMessage) bool {
	switch strings.TrimSpace(string(raw)) {
	case "", "null", "false", `""`:
		return false
	}
	return true
}

func poolUsableJSON(out string) (n int, ok, isJSON bool) {
	try := func(s string) (int, bool, bool) {
		s = strings.TrimSpace(s)
		if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
			return 0, false, false
		}
		var st poolStatusJSON
		if json.Unmarshal([]byte(s), &st) != nil {
			return 0, false, false
		}
		if st.OK != nil && !*st.OK {
			return 0, false, true
		}
		if st.Running != nil && !*st.Running {
			// 미구성 로컬 풀(원격 아님·계정이 명시적으로 0)은 멈춤이 아니라 쓸 계정 0
			if !poolRemoteOn(st.Remote) &&
				((st.TotalCount != nil && *st.TotalCount == 0 && len(st.Accounts) == 0) ||
					(st.TotalCount == nil && st.Accounts != nil && len(st.Accounts) == 0 && ((st.OK != nil && *st.OK) || st.Pool != ""))) {
				return 0, true, true
			}
			return 0, false, true
		}
		if st.UsableCount != nil && *st.UsableCount >= 0 {
			return *st.UsableCount, true, true
		}
		if st.Accounts != nil {
			if len(st.Accounts) == 0 {
				if (st.OK != nil && *st.OK) || st.Pool != "" {
					return 0, true, true
				}
				return 0, false, true
			}
			cnt, seen := 0, false
			for _, a := range st.Accounts {
				if a.Usable != nil {
					seen = true
					if *a.Usable {
						cnt++
					}
				}
			}
			if seen {
				return cnt, true, true
			}
		}
		return 0, false, true
	}
	if n, ok, isJSON = try(out); isJSON {
		return n, ok, true
	}
	for _, line := range strings.Split(out, "\n") {
		if n, ok, isJSON = try(line); isJSON {
			return n, ok, true
		}
	}
	return 0, false, false
}

// PoolUsable: 풀 프록시 `<명령> status [--json]` 출력의 지금 쓸 수 있는 계정 수.
// JSON(로컬 usableCount · 원격 accounts[].usable)을 먼저 보고, 아니면 평문 「Usable now: <n>」을 본다.
// 프록시 멈춤(running:false)·원격 오류(ok:false)·판독 불가는 ok 거짓(모름) — 계정 이름은 읽지 않는다.
// 다만 미구성 풀(running:false·원격 아님·계정 0 — totalCount 0 또는 accounts [])은 0, ok 참(zero)
func PoolUsable(out string) (n int, ok bool) {
	if n, ok, isJSON := poolUsableJSON(out); isJSON {
		return n, ok
	}
	m := poolUsableRe.FindStringSubmatch(out)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// splitTopDot: 괄호 깊이 0인 자리의 「·」로만 나눈다(모름(…) 안에 ·가 들어도 잘리지 않게)
func splitTopDot(s string) []string {
	var parts []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '·':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + len("·")
			}
		}
	}
	return append(parts, s[start:])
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
	for _, part := range splitTopDot(msg[l+1 : r]) {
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

// AgentNorm: 에이전트 이름(hc ls의 agent 칸·status.app·종류 다른 이름 — claude-code·antigravity·teambuild·cursor-agent 등)을
// 종류(claude · codex · agy · grok · cursor)로. 이름이 아니면 실행 낱말로 보고 AgentKind, 모르면 빈 값
func AgentNorm(s string) string {
	switch s = strings.ToLower(strings.TrimSpace(s)); s {
	case "claude", "claude-code":
		return "claude"
	case "codex":
		return "codex"
	case "agy", "antigravity":
		return "agy"
	case "grok":
		return "grok"
	case "cursor", "cursor-agent", "teambuild":
		return "cursor"
	case "", "-":
		return ""
	}
	return AgentKind([]string{s})
}

// AgentKind: 실행 인자에서 에이전트 CLI 종류(claude · codex · agy · grok · cursor)를 추정한다. 모르면 빈 값
func AgentKind(args []string) string {
	// jobtmp 감싸개(internal/jobtmp Wrap: sh -c <글> jobtmp <뿌리> <레인 이름> <꼴> 명령…)는 건너뛴다 — 레인 이름(fix-codex 등)에 오매칭됐다
	for i := 0; i+7 <= len(args); i++ {
		if args[i] == "sh" && args[i+1] == "-c" && args[i+3] == "jobtmp" {
			args = args[i+7:]
			break
		}
	}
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
