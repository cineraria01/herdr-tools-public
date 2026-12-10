package main

// billable-guard: 돈이 나가는 명령(Cloudflare 도메인 등록·이전·자동 갱신 켜기, 구독 생성·변경)을 Bash로 돌리려 하면
// 사용자 확인 창(permissionDecision "ask")을 띄운다(2026-12-11 사용자 「아니야 추가해도 돼」 — 지휘가 「도메인 10개 등록할까요?」의
// 답을 진행 신호로 잘못 읽어 cf registrar registrations create … -f로 10개를 환불 불가로 등록한 뒤).
// 확인 창에는 무엇이 얼마로 나가는지 한 줄로 — 도메인 등록·자동 갱신은 cf registrar registrations check(읽기 전용)의 가격을 붙인다.
//
// 대상(cf 1.0 dist/_meta/commands.json 설명의 과금 표시가 근거 — 표 billablePaths, docs/herdr-hooks/billable-guard.md):
//   - registrar registrations create      「Register a domain. Billable and non-refundable」
//   - registrar registrations transfer-in 「This is typically a billable operation … non-refundable」
//   - registrar registrations update      자동 갱신(auto_renew)만 바꾼다 — 켜면 「authorizing Cloudflare to charge … to renew」
//   - accounts·zones·user subscriptions create·update·cancel-delayed-downgrade (요금제 구독 생성·변경)
//   - 같은 API를 바로 부르는 길(curl·wget 등으로 api.cloudflare.com/client/v4의 그 경로에 POST·PUT·PATCH)
// 통과: --dry-run·--help, registrar-sandbox, check·list·get·search·transfer-check·schema 같은 읽기, auto_renew를 끄는 update.
// bypassPermissions(--dangerously-skip-permissions)에서도 훅의 ask는 확인 창을 띄운다(Claude Code 2.1.341 실측).
// 판정 못 하는 꼴(빈 입력·Bash 아님)은 통과(0) — 편의 막과 같은 쪽. 낱말 가르기는 billable_sh.go.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type billKind int

const (
	billReg       billKind = iota + 1 // 도메인 등록
	billTransfer                      // 도메인 이전
	billAutoRenew                     // 자동 갱신 켜기
	billSub                           // 구독 생성·변경
	billAPI                           // API 바로 부르기
)

// billablePaths: cf <셋째 낱말까지> → 종류
var billablePaths = map[string]billKind{
	"registrar registrations create":                  billReg,
	"registrar registrations transfer-in":             billTransfer,
	"registrar registrations update":                  billAutoRenew,
	"accounts subscriptions create":                   billSub,
	"accounts subscriptions update":                   billSub,
	"accounts subscriptions cancel-delayed-downgrade": billSub,
	"zones subscriptions create":                      billSub,
	"zones subscriptions update":                      billSub,
	"user subscriptions update":                       billSub,
}

// cfValueFlags: 값을 받는 cf 플래그(전역 -z·--zone·--profile·-m·--mode·--persist-to와 대상 명령의 문자열 옵션) — 그 값을 위치 인자로 읽지 않게
var cfValueFlags = map[string]bool{
	"-z": true, "--zone": true, "--profile": true, "-m": true, "--mode": true, "--persist-to": true,
	"--extension": true, "--prefer": true, "--contacts": true, "--body": true, "--auth-code": true,
	"--privacy-mode": true, "--contact-extensions": true, "--app-install-id": true, "--component-values": true,
	"--frequency": true, "--rate-plan-currency": true, "--rate-plan-id": true, "--rate-plan-public-name": true,
	"--rate-plan-scope": true, "--rate-plan-sets": true,
}

// billHit: 걸린 명령 하나
type billHit struct {
	kind    billKind
	path    string   // cf 경로(셋째 낱말까지) 또는 「POST /accounts/… (무엇)」
	domains []string // 등록·이전·자동 갱신 도메인
	plan    string   // 구독 요금제(--rate-plan-id)
}

func billableGuard(in []byte, stdout, _ io.Writer) int {
	cmd, ok := jqCommand(in)
	if !ok || !strings.Contains(cmd, "registr") && !strings.Contains(cmd, "subscription") {
		return 0
	}
	hits := billScan(cmd, 0)
	if len(hits) == 0 {
		return 0
	}
	hookBudget(8 * time.Second)
	out := map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "ask",
		"permissionDecisionReason": billReason(hits, billPrices(hits)),
	}}
	b, err := json.Marshal(out)
	if err != nil {
		return 0
	}
	fmt.Fprintln(stdout, string(b))
	return 0
}

// ---------- 판정 ----------

var shellNames = map[string]bool{"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true}

// billScan: 명령 줄 s에서 걸린 것들. 셸 -c·eval·ssh·hc의 글과 셸·ssh에 넣는 heredoc·here-string은 다시 가른다(깊이 4까지)
func billScan(s string, depth int) []billHit {
	if depth > 4 {
		return nil
	}
	cmds, nested := shSplit(s)
	var hits []billHit
	for _, n := range nested {
		hits = append(hits, billScan(n, depth+1)...)
	}
	for _, c := range cmds {
		hits = append(hits, billWords(c.words)...)
		if runsInterp(c.words) {
			// python·node 등에 넣는 heredoc·here-string 본문은 셸이 아니다 — 과금 API 부르기만 본다(방법 낱말 꼴)
			for _, d := range c.docs {
				if h, ok := apiBillable([]string{d}); ok {
					hits = append(hits, h)
				}
			}
		}
		for _, sub := range execScripts(c) {
			hits = append(hits, billScan(sub, depth+1)...)
		}
	}
	return hits
}

var interpNames = regexp.MustCompile(`^(?:python[0-9.]*|pypy[0-9.]*|node|nodejs|deno|bun|ruby|perl|php)$`)

// runsInterp: 낱말 가운데 스크립트 인터프리터가 있는가(셸 이름처럼 어디에 와도 — sudo·env·timeout 뒤)
func runsInterp(w []string) bool {
	for _, x := range w {
		if interpNames.MatchString(filepath.Base(x)) {
			return true
		}
	}
	return false
}

// execScripts: 이 명령이 다른 셸에 넘겨 돌리는 글 — bash -c '…', eval …, ssh·su·watch·hc exec|run의 여러 낱말 인자, 셸·ssh에 넣는 표준 입력 글
// (hc send의 글은 받는 에이전트가 제 훅으로 판정한다 — 여기서 다시 가르지 않는다)
func execScripts(c shCmd) []string {
	var out []string
	w := c.words
	runsStdin := false
	for i, x := range w {
		b := filepath.Base(x)
		switch {
		case shellNames[b]:
			runsStdin = true
			for j := i + 1; j < len(w); j++ {
				o := w[j]
				if !strings.HasPrefix(o, "-") || o == "-" || o == "--" {
					break
				}
				if !strings.HasPrefix(o, "--") && strings.Contains(o, "c") && j+1 < len(w) {
					out = append(out, w[j+1])
					break
				}
			}
		case b == "eval":
			out = append(out, strings.Join(w[i+1:], " "))
		case b == "ssh" || b == "su" || b == "watch" || b == "hc" && i+1 < len(w) && (w[i+1] == "exec" || w[i+1] == "run"):
			runsStdin = runsStdin || b == "ssh"
			for _, y := range w[i+1:] {
				if strings.ContainsAny(y, " \t\n;|&") {
					out = append(out, y)
				}
			}
		}
	}
	if runsStdin {
		out = append(out, c.docs...)
	}
	return out
}

// billWords: 단순 명령 하나의 낱말에서 cf 과금 명령·과금 API 부르기
func billWords(w []string) []billHit {
	var hits []billHit
	for i, x := range w {
		if b := filepath.Base(x); b == "cf" || strings.HasPrefix(b, "cf@") {
			if h, ok := cfBillable(w[i+1:]); ok {
				hits = append(hits, h)
			}
		}
	}
	if h, ok := apiBillable(w); ok {
		hits = append(hits, h)
	}
	return hits
}

var domainLike = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+$`)

// 미리 보기 판정은 허용 목록이다 — 꼴별 예외를 덧대지 않는다(같은 구멍이 세 번 나온 뒤, 2026-12-11 지휘 결정).
// cfGuardFamily: 과금 명령을 돌리지 않게 할 수 있는 플래그 무리 — 이름을 소문자로 바꾸고 -·_를 지운 꼴로 센다.
// cf(yargs)는 --DRY-RUN·--dryRun·--no-dry-run도 같은 플래그로 읽으니(2026-12-11 실측) 그런 꼴도 「한 번 더 나옴」으로 센다
var cfGuardFamily = map[string]string{"dryrun": "dry-run", "nodryrun": "dry-run", "help": "help", "nohelp": "help", "h": "help", "noh": "help"}

// cfGuardTrue: 무리 안에서 홀로 쓰였을 때 cf가 참으로 읽는다고 실측한 꼴(2026-12-11 읽기 전용 check로) — 이 밖은 모두 실행으로 본다.
// 띄어 쓴 값은 바로 다음 낱말이 소문자 true|false일 때만 값으로 먹힌다(그 밖 낱말은 위치 인자라 맨 꼴이 된다)
var cfGuardTrue = map[string]bool{
	"--dry-run": true, "--dry-run=true": true, "--dry-run true": true,
	"--help": true, "--help=true": true, "--help true": true,
	"-h": true, "-h=true": true, "-h true": true,
}

// cfPreviewOnly: 미리 보기·도움말로만 끝나는가 — 판정 낱말이 하나 이상이고, 무리마다 한 번뿐이며, 모두 cfGuardTrue 꼴일 때만
func cfPreviewOnly(guards map[string][]string) bool {
	if len(guards) == 0 {
		return false
	}
	for _, forms := range guards {
		if len(forms) != 1 || !cfGuardTrue[forms[0]] {
			return false
		}
	}
	return true
}

// cfBillable: cf 뒤 낱말들(args)이 과금 명령인가
func cfBillable(args []string) (billHit, bool) {
	var pos []string
	flags := map[string]string{}    // 이름 → 값("" = 값 없음)
	var autoRenew []string          // --auto-renew 꼴들(이름=값)
	guards := map[string][]string{} // 무리 → 쓰인 꼴들(cfGuardFamily)
	for j := 0; j < len(args); j++ {
		a := args[j]
		if a == "--" {
			pos = append(pos, args[j+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		name, val, hasEq := strings.Cut(a, "=")
		switch fam := cfGuardFamily[strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(name))]; {
		case fam != "":
			form := a
			if !hasEq && j+1 < len(args) && (args[j+1] == "true" || args[j+1] == "false") {
				form += " " + args[j+1]
				j++
			}
			guards[fam] = append(guards[fam], form)
		case name == "--auto-renew" || name == "--no-auto-renew":
			if !hasEq && name == "--auto-renew" && j+1 < len(args) && (args[j+1] == "true" || args[j+1] == "false") {
				val = args[j+1]
				j++
			}
			autoRenew = append(autoRenew, name+"="+val)
		case cfValueFlags[name] && !hasEq:
			if j+1 < len(args) {
				val = args[j+1]
				j++
			}
		}
		flags[name] = val
	}
	if len(pos) < 3 {
		return billHit{}, false
	}
	path := strings.Join(pos[:3], " ")
	kind := billablePaths[path]
	if kind == 0 {
		return billHit{}, false
	}
	if cfPreviewOnly(guards) {
		return billHit{}, false
	}
	body := flags["--body"]
	if kind == billAutoRenew && !autoRenewOn(autoRenew, body) {
		return billHit{}, false
	}
	hit := billHit{kind: kind, path: path, plan: flags["--rate-plan-id"]}
	for _, p := range pos[3:] {
		if domainLike.MatchString(p) {
			hit.domains = append(hit.domains, strings.ToLower(p))
		}
	}
	hit.domains = append(hit.domains, bodyDomains(body)...)
	return hit, true
}

var (
	bodyAutoTrue  = regexp.MustCompile(`"auto_renew"\s*:\s*true`)
	bodyAutoFalse = regexp.MustCompile(`"auto_renew"\s*:\s*false`)
	bodyDomain    = regexp.MustCompile(`"domain_name"\s*:\s*"([^"]+)"`)
)

// autoRenewOn: update가 자동 갱신을 켤 수 있는가 — 분명히 끄는 꼴(--auto-renew=false·--no-auto-renew·본문 false)이거나
// 아무것도 바꾸지 않으면 아니다. 본문을 읽지 못하는 꼴(@파일 등)은 켤 수 있다고 본다
func autoRenewOn(flags []string, body string) bool {
	for _, f := range flags {
		if f == "--auto-renew=" || f == "--auto-renew=true" {
			return true
		}
	}
	if body != "" {
		return bodyAutoTrue.MatchString(body) || !bodyAutoFalse.MatchString(body)
	}
	return false
}

func bodyDomains(body string) []string {
	var out []string
	for _, m := range bodyDomain.FindAllStringSubmatch(body, -1) {
		out = append(out, strings.ToLower(m[1]))
	}
	return out
}

// billAPIs: 과금 API 경로(api.cloudflare.com/client/v4 뒤)와 돈이 나가는 방법 — 서로 겹치지 않는다
var billAPIs = []struct {
	re      *regexp.Regexp
	methods string
	what    string
}{
	{regexp.MustCompile(`^/accounts/[^/]+/registrar/registrations/?$`), "POST", "도메인 등록"},
	{regexp.MustCompile(`^/accounts/[^/]+/registrar/registrations/[^/]+/transfer-in/?$`), "POST", "도메인 이전"},
	{regexp.MustCompile(`^/accounts/[^/]+/registrar/registrations/[^/]+/?$`), "PATCH", "자동 갱신 바꾸기 — 켜면 매년 청구"},
	{regexp.MustCompile(`^/(?:accounts|zones)/[^/]+/subscriptions/?$`), "POST", "구독 생성"},
	{regexp.MustCompile(`^/accounts/[^/]+/subscriptions/cancel-downgrade/?$`), "POST", "구독 다운그레이드 취소"},
	{regexp.MustCompile(`^/accounts/[^/]+/subscriptions/[^/]+/?$`), "PUT", "구독 변경"},
	{regexp.MustCompile(`^/zones/[^/]+/subscription/?$`), "POST PUT", "존 구독 생성·변경"},
	{regexp.MustCompile(`^/user/subscriptions/[^/]+/?$`), "PUT", "사용자 구독 변경"},
}

var (
	cfAPIURL   = regexp.MustCompile(`api\.cloudflare\.com/client/v4(/[^\s"'?#]*)`)
	methodWord = regexp.MustCompile(`(?i)(?:^|[^A-Za-z])(POST|PUT|PATCH)(?:[^A-Za-z]|$)`)
)

// apiBillable: 낱말들에 과금 API 주소가 있고 그 방법으로 부르는가. curl·wget은 플래그로 방법을 가리고(-X·--request·
// 본문 플래그면 POST, 없으면 GET), 그 밖(http·xh·python -c 등)은 같은 명령에 POST·PUT·PATCH 낱말이 있으면 그 방법으로 본다
func apiBillable(w []string) (billHit, bool) {
	var paths []string
	for _, x := range w {
		for _, m := range cfAPIURL.FindAllStringSubmatch(x, -1) {
			paths = append(paths, m[1])
		}
	}
	if len(paths) == 0 {
		return billHit{}, false
	}
	methods := map[string]bool{}
	tool := ""
	for _, x := range w {
		if b := filepath.Base(x); b == "curl" || b == "wget" {
			tool = b
			break
		}
	}
	switch tool {
	case "curl":
		methods[curlMethod(w)] = true
	case "wget":
		methods[wgetMethod(w)] = true
	default:
		for _, x := range w {
			for _, m := range methodWord.FindAllStringSubmatch(x, -1) {
				methods[strings.ToUpper(m[1])] = true
			}
		}
	}
	for _, p := range paths {
		for _, a := range billAPIs {
			if !a.re.MatchString(p) {
				continue
			}
			for _, m := range strings.Fields(a.methods) {
				if methods[m] {
					return billHit{kind: billAPI, path: m + " " + p + " (" + a.what + ")"}, true
				}
			}
		}
	}
	return billHit{}, false
}

// curlMethod: curl 낱말들의 요청 방법 — -X·--request, 짧은 플래그 뭉치(-sX POST·-sXPOST), 본문 플래그면 POST, -G면 GET
func curlMethod(w []string) string {
	m := ""
	data := false
	for j := 0; j < len(w); j++ {
		x := w[j]
		switch {
		case x == "--request" && j+1 < len(w):
			m = strings.ToUpper(w[j+1])
			j++
		case strings.HasPrefix(x, "--request="):
			m = strings.ToUpper(x[len("--request="):])
		case x == "-G" || x == "--get":
			return "GET"
		case strings.HasPrefix(x, "--data") || x == "--json" || strings.HasPrefix(x, "--form") || x == "--upload-file":
			data = true
		case len(x) > 1 && x[0] == '-' && x[1] != '-':
			// 짧은 플래그 뭉치: 값 받는 X·d·F·T가 나오면 그 뒤 글(없으면 다음 낱말)이 값
			for k := 1; k < len(x); k++ {
				switch x[k] {
				case 'X':
					if k+1 < len(x) {
						m = strings.ToUpper(x[k+1:])
					} else if j+1 < len(w) {
						m = strings.ToUpper(w[j+1])
						j++
					}
					k = len(x)
				case 'd', 'F', 'T':
					data = true
					k = len(x)
				case 'G':
					return "GET"
				}
			}
		}
	}
	switch {
	case m != "":
		return m
	case data:
		return "POST"
	}
	return "GET"
}

func wgetMethod(w []string) string {
	for j, x := range w {
		switch {
		case strings.HasPrefix(x, "--method="):
			return strings.ToUpper(x[len("--method="):])
		case x == "--method" && j+1 < len(w):
			return strings.ToUpper(w[j+1])
		case strings.HasPrefix(x, "--post-data") || strings.HasPrefix(x, "--post-file") ||
			strings.HasPrefix(x, "--body-data") || strings.HasPrefix(x, "--body-file"):
			return "POST"
		}
	}
	return "GET"
}

// ---------- 금액 ----------

// billPrice: 도메인 하나의 check 가격
type billPrice struct {
	currency, reg string
}

// billPrices: 등록 도메인의 가격 — cf registrar registrations check(읽기 전용, 한 번에 20개까지)로, 6초 안에.
// 못 구하면 빈 표(문구가 「금액 확인 못 함」이라 적는다). 자동 갱신은 이미 등록된 도메인이라 check에 pricing이 없어 부르지 않는다
func billPrices(hits []billHit) map[string]billPrice {
	var ds []string
	seen := map[string]bool{}
	for _, h := range hits {
		if h.kind != billReg {
			continue
		}
		for _, d := range h.domains {
			if !seen[d] && len(ds) < 20 {
				seen[d] = true
				ds = append(ds, d)
			}
		}
	}
	prices := map[string]billPrice{}
	cf := cfBin()
	if len(ds) == 0 || cf == "" {
		return prices
	}
	out, _, rc := hookRun([]string{"cf", "registrar"}, 6*time.Second, nil, "", cf, append([]string{"registrar", "registrations", "check"}, ds...)...)
	if rc != 0 {
		return prices
	}
	var r struct {
		Domains []struct {
			Name    string `json:"name"`
			Pricing *struct {
				Currency string `json:"currency"`
				Reg      string `json:"registration_cost"`
			} `json:"pricing"`
		} `json:"domains"`
	}
	if json.Unmarshal([]byte(out), &r) != nil {
		return prices
	}
	for _, d := range r.Domains {
		if d.Pricing != nil {
			prices[strings.ToLower(d.Name)] = billPrice{d.Pricing.Currency, d.Pricing.Reg}
		}
	}
	return prices
}

func cfBin() string {
	p, err := exec.LookPath("cf")
	if err != nil {
		p = os.Getenv("HOME") + "/.local/bin/cf"
	}
	if fi, err := os.Stat(p); err != nil || fi.IsDir() || fi.Mode()&0o111 == 0 {
		return ""
	}
	return p
}

// sumPrices: 도메인들의 가격 합(통화가 하나이고 모두 있을 때만) — 「USD 111.70」
func sumPrices(ds []string, prices map[string]billPrice) (string, bool) {
	if len(ds) == 0 {
		return "", false
	}
	cur := ""
	var cents int64
	for _, d := range ds {
		p, ok := prices[d]
		if !ok {
			return "", false
		}
		f, err := strconv.ParseFloat(p.reg, 64)
		if err != nil || cur != "" && cur != p.currency {
			return "", false
		}
		cur = p.currency
		cents += int64(f*100 + 0.5)
	}
	return fmt.Sprintf("%s %d.%02d", cur, cents/100, cents%100), true
}

func domainList(ds []string) string {
	if len(ds) == 0 {
		return "도메인 모름"
	}
	if len(ds) > 5 {
		return strings.Join(ds[:5], ", ") + fmt.Sprintf(" 외 %d개", len(ds)-5)
	}
	return strings.Join(ds, ", ")
}

// billReason: 확인 창 한 줄 — 무엇이 얼마로
func billReason(hits []billHit, prices map[string]billPrice) string {
	var parts []string
	for _, h := range hits {
		var p string
		switch h.kind {
		case billReg:
			p = fmt.Sprintf("도메인 등록 %d개(%s)", len(h.domains), domainList(h.domains))
			if s, ok := sumPrices(h.domains, prices); ok {
				p += " — 합계 " + s + "(1년 등록가, 환불 불가)"
			} else {
				p += " — 금액 확인 못 함(cf registrar registrations check로 확인), 환불 불가"
			}
		case billTransfer:
			p = fmt.Sprintf("도메인 이전 %d개(%s) — 이전 비용 청구, 환불 불가(금액은 cf registrar registrations transfer-check로)", len(h.domains), domainList(h.domains))
		case billAutoRenew:
			// 켜는 도메인은 이미 등록된 것이라 check가 pricing을 주지 않는다(cf 도움말 「Pricing is only returned for domains where registrable: true」)
			p = fmt.Sprintf("자동 갱신 켜기(%s) — 만료 30일 전부터 매년 갱신가 청구(금액은 대시보드에서 확인)", domainList(h.domains))
		case billSub:
			plan := h.plan
			if plan == "" {
				plan = "요금제 모름"
			}
			p = fmt.Sprintf("구독 생성·변경(cf %s, %s) — 요금제 가격대로 청구", h.path, plan)
		case billAPI:
			p = "Cloudflare API " + h.path + " — 금액은 요청 본문에 따름"
		}
		parts = append(parts, p)
	}
	return "돈이 나가는 명령: " + strings.Join(parts, "; ") + ". 사용자가 이 금액을 이 대화에서 직접 승인했을 때만 Yes."
}
