package main

// 멈춘 agy 레인(ht-group-lead-hardening A-2, docs/hc-fill/hang.md 「agy」): agy(Antigravity CLI)에는 Claude의 진행 표시 줄(「… (20m 39s」)과
// 도구 셸 표식(shell-snapshots)이 없다. 그래서 (a) 「생각 중」 멈춤만 agy 꼴로 본다 — working인데 ① 화면 본문(프롬프트 구분선 위, 숫자·
// 스피너·진행 표시 줄을 뗀 지문)이 hang_min분 그대로 ② agy 본체 아래 도구 셸(sh·bash·zsh -c — MCP·래퍼 제외)이 없음 ③ 화면 아래쪽에
// 배경 타이머·작업 글이 없고 그 기계 쉼 판정(rest — 대화 요약 DB)에 배경 작업·하위 에이전트·배경 명령이 없음 → 알림 + hangEsc(같은 한 시간
// 한 번). Claude 판정(hang.go hangLane)은 그대로고, 판 실물 점검 보류(upHeld)는 Claude 판 묶음 몫이라 agy에는 쓰지 않는다 — 대신 같은 방향으로
// 쉼 판정 모름·화면 꼴 확인 안 됨(agyTurnShown 거짓)이면 hangEsc 없이 알리기만

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"herdr-tools/internal/rest"
)

// 배경 타이머·작업(화면 아래쪽) · 프롬프트 입력 상자 테두리·구분선 · 진행 표시 줄(재치 문구가 몇 초마다 바뀐다) · 숫자(경과·남은 문맥 %)·스피너 글자
var (
	agyBgScrRe = regexp.MustCompile(`(?i)\btimers?\s+running\b|\btasks?\s+running\b|\btask\(s\)`)
	agyRuleRe  = regexp.MustCompile(`[─━═]{10,}`)
	agyLoadRe  = regexp.MustCompile(`(?i)esc to (cancel|interrupt)`)
	agyVolRe   = regexp.MustCompile(`[0-9]+|[\x{2800}-\x{28FF}✻✶✳✢✽◐◓◑◒]`)
)

// agyTailN: 화면 아래쪽(상태 줄·입력 상자·진행 표시)으로 보는 끝 줄 수
const agyTailN = 15

// agyLines: 끝 빈칸·끝 빈 줄을 뗀 화면 줄
func agyLines(scr string) []string {
	ls := strings.Split(strings.TrimRight(scr, " \n"), "\n")
	for i := range ls {
		ls[i] = strings.TrimRight(ls[i], " ")
	}
	return ls
}

// agyBody <화면>: 바뀜 비교용 본문 — 끝 agyTailN줄 안의 가장 위 구분선 위(없으면 끝 세 줄 앞)에서 진행 표시 줄을 빼고 숫자·스피너 글자를 뗀 것
func agyBody(scr string) string {
	ls := agyLines(scr)
	cut := max(len(ls)-3, 0)
	for i := len(ls) - 1; i >= max(len(ls)-agyTailN, 0); i-- {
		if agyRuleRe.MatchString(ls[i]) {
			cut = i
		}
	}
	var keep []string
	for _, l := range ls[:cut] {
		if !agyLoadRe.MatchString(l) {
			keep = append(keep, agyVolRe.ReplaceAllString(l, ""))
		}
	}
	return strings.TrimRight(strings.Join(keep, "\n"), " \n")
}

// agyBgScreen <화면>: 화면 아래쪽(끝 agyTailN줄)에 배경 타이머·작업 글이 있나 — 본문에 인용된 같은 글은 보지 않는다
func agyBgScreen(scr string) bool {
	ls := agyLines(scr)
	return agyBgScrRe.MatchString(strings.Join(ls[max(len(ls)-agyTailN, 0):], "\n"))
}

// agyTurnShown <화면>: 화면 꼴이 「턴이 도는 중」으로 읽히나 — 비교할 본문이 있고 화면 아래쪽(끝 agyTailN줄)에 진행 표식(esc to cancel·
// interrupt)이 있다. 아니면 지문이 그대로여도 멈춤의 증거가 못 된다(끊지 않음)
func agyTurnShown(scr string) bool {
	ls := agyLines(scr)
	return agyBody(scr) != "" && agyLoadRe.MatchString(strings.Join(ls[max(len(ls)-agyTailN, 0):], "\n"))
}

// agyToolShells <ps -A -ww -o pid=,ppid=,command= 출력> <터미널 pid>: 그 터미널 자손 가운데 agy 본체 아래의 도구 셸(sh·bash·zsh 등 -c,
// 명령 줄에 mcp가 든 것은 MCP 서버라 뺀다) 수. 그 나무에 agy 본체가 없으면(이름이 다른 판) 자손의 -c 셸을 모두 센다 — 멈춤으로 치지 않는 쪽
func agyToolShells(out string, root int) int {
	par, shell, agy := map[int]int{}, map[int]bool{}, map[int]bool{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || !isDigits(f[0]) || !isDigits(f[1]) {
			continue
		}
		p := atoi10(f[0])
		par[p] = atoi10(f[1])
		cmd := f[2:]
		for _, w := range cmd[:min(2, len(cmd))] {
			if b := strings.ToLower(filepath.Base(w)); b == "agy" || strings.Contains(b, "antigravity") {
				agy[p] = true
			}
		}
		sh := strings.TrimPrefix(filepath.Base(cmd[0]), "-")
		if len(cmd) > 1 && strings.HasPrefix(cmd[1], "-") && strings.Contains(cmd[1], "c") && !strings.Contains(strings.ToLower(l), "mcp") {
			switch sh {
			case "sh", "bash", "zsh", "dash", "ksh", "fish":
				shell[p] = true
			}
		}
	}
	under := func(k int) (inTree, viaAgy bool) {
		viaAgy = agy[root]
		for q, i := par[k], 0; q > 1 && i < 10000; q, i = par[q], i+1 {
			if q == root {
				return true, viaAgy
			}
			viaAgy = viaAgy || agy[q]
		}
		return false, false
	}
	anyAgy := agy[root]
	for k := range agy {
		if in, _ := under(k); in {
			anyAgy = true
		}
	}
	n := 0
	for k := range shell {
		if in, via := under(k); in && (via || !anyAgy) {
			n++
		}
	}
	return n
}

// agyShells <기계> <터미널 pid>: agy 도구 셸 수. ok=false면 모름(ps·hc exec 실패)
func agyShells(m string, pid int) (int, bool) {
	o, rc := onm(nil, m, `ps -A -ww -o pid=,ppid=,command=`, "~")
	if rc != 0 || strings.TrimSpace(o) == "" {
		return 0, false
	}
	return agyToolShells(o, pid), true
}

// hangAgy: agy 레인 한 줄 — 의심이면 hang.tsv 줄(종류 a, 아니면 nil), 문턱을 넘고 도구 셸·배경 일이 없으면 알림(키로 한 번)과 hangEsc
func hangAgy(q Row, st string, p Row, now time.Time, lim int) Row {
	n, a, m := q.F(qName), q.F(qAddr), q.F(qMach)
	if st != "working" {
		return nil // 턴 끝·입력 기다림은 멈춤이 아니다(배경 일 기다림은 쉼 한 문이 본다)
	}
	scr, rc := run("hc", "read", a)
	if rc != 0 {
		return p // 모름 — 지난 기록 그대로
	}
	if agyBgScreen(scr) {
		return nil
	}
	fp := hangFP(agyBody(scr))
	since := now.Unix()
	if p != nil && p.F(hgAddr) == a && p.F(hgKind) == "a" && p.F(hgFP) == fp && isDigits(p.F(hgSince)) {
		since = int64(atoi10(p.F(hgSince)))
	}
	row := Row{n, a, "a", fmt.Sprint(since), fp}
	age := int(now.Unix()-since) / 60
	if age < lim {
		return row
	}
	t, found, err := hcGet(a)
	if err != nil || !found || t.Name != n || t.PID <= 0 {
		return row
	}
	if !rest.IsAgy(t.Agent) {
		return nil
	}
	if sh, ok := agyShells(m, t.PID); !ok || sh > 0 {
		return row // 모름, 또는 도구가 도는 중(긴 검증 등)
	}
	v := rest.Ask(restRun, a, LOCAL)
	if rest.AgyBackground(v) {
		return row // 배경 작업·하위 에이전트·배경 명령이 돈다 — 화면이 그대로여도 멈춤이 아니다
	}
	own := dash(q.F(qOwner))
	if _, _, inbox := replyOf(q.F(qReply)); inbox {
		own = "-"
	}
	// 쉼 판정이 모름이면(묻기 실패·DB 못 읽음 등) 배경 일이 있는지 모른다 — 끊지 않고 알리기만(도구 셸 모름과 같은 방향, 감사 L1).
	// agy 화면 꼴은 실물로 확인 전이라, 본문이 비었거나(지문이 늘 같아 「그대로」가 증거가 못 됨) 아래쪽에 턴 진행 표식이 없으면 화면 글자에
	// 기대는 Escape를 보내지 않고 알리기만(hangLane의 판 실물 점검 보류와 같은 방향, 결함 3970458003f0)
	var did string
	switch {
	case v.State == rest.Unknown:
		did = "끊지 않음(그 기계 쉼 판정 모름 — " + v.Sig + ")"
	case !agyTurnShown(scr):
		did = "끊지 않음(agy 화면 꼴 확인 안 됨 — 본문이 비었거나 진행 표식 「esc to cancel」이 없다, 화면 글자에 기대는 조치라 알리기만)"
	default:
		did = hangEsc(n, a, age, now, t)
	}
	aesc(n, own, fmt.Sprintf("%s 멈춘 레인(agy) — 화면 %d분 그대로·도구 셸·배경 작업·하위 에이전트 없음(%s) — %s. 다음: hc read %s", n, age, a, did, a),
		fmt.Sprintf("hf:%s:hang-a:%d", n, since))
	return row
}
