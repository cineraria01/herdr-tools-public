package main

// 결함 장부의 출처 다섯(docs/hc-history/defects.md 「출처」) — 있는 자료만 읽는다(새 기록 파일을 만들지 않는다):
// (a) 자가 점검 후보 cand.tsv(설정 selfcheck.host 기계) (b) 착지한 레인의 마지막 차수 감사 보고서에 남은 지적
// (c) 되풀이 알림(advise 같은 항목 하루 adviseRepeat번, 운영 에이전트 「사람이 정한다」) (d) 흔들리는 시험(추측 실패 → 직접 검증 착지, requeue)
// (e) 손으로(defect add — defects.go). (c)(d)는 DB에 이미 쌓인 사건·일지에서, (a)(b)는 그 기계 파일을 backfill과 같은 hc exec 길로

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/mergerstate"
	"herdr-tools/internal/toolcfg"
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
	verdictRe  = regexp.MustCompile(`판정(?:\s*요약)?(?::|[ \t]*\n)[^\n]*?높음\s*(\d+)\s*·\s*중간\s*(\d+)\s*·\s*낮음\s*(\d+)`) // 「판정: 감사 완료 — 높음 0 …」·「판정 요약: **높음 0 …**」·「## 판정 요약」 다음 줄도
	listItem   = regexp.MustCompile(`^\d+\.\s*\*\*\[?(높음|중간|낮음)\]?(?:\s*[HML]?-?\d+)?(.*)$`)                         // 뒤 「**」는 listOf가 뗀다
	tickRe     = regexp.MustCompile("`([^`]+)`")
	pathRe     = regexp.MustCompile(`^\.?[A-Za-z0-9_@-][A-Za-z0-9_.@/-]*\.[A-Za-z0-9]+(?::[0-9,\-–~]+)?$`)
	parenHead  = regexp.MustCompile(`^\([^)]*\)\s*`)
	fixedWords = []string{"고쳐짐", "이미 됨", "고침 확인", "에서 고침"}
)

func isFixed(s string) bool {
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

// prevSec: 앞 차수 지적을 되짚는 절(「앞 지적의 고침」·「앞 차수 지적 — 고쳐졌나」·「앞 감사 지적 — 모두 고쳐짐」) — 그 안의 지적은 「그대로」가 아니면 고쳐진 것
func prevSec(h string) bool {
	return strings.Contains(h, "앞") && (strings.Contains(h, "고침") || strings.Contains(h, "고쳐"))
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

// parseAudit: 보고서 글 → 지적. 절 머리(##~#### 꼴)와 「지적」 절(##)의 번호 목록만 믿는다 — 지적은 심각도로 시작하는 머리·목록 줄, 아니면 「##」는 새 절.
// 지적이 하나도 없는데 판정 줄이 0·0·0이 아니거나 판정 줄도 없으면 못 읽음. 번호 목록을 하나라도 읽었으면 앞 차수 절 밖 지적 수가 판정 줄의
// 「높음 n · 중간 n · 낮음 n」과 같아야 읽음 — 목록은 절 머리보다 느슨해 일부만 읽힐 수 있다(절 머리 꼴은 묶음 머리 「L-1·L-2·L-3 [낮음]」로
// 실물 130개 가운데 6개가 수가 달라 견주지 않는다 — 견주면 읽은 지적까지 버린다)
func parseAudit(text string) ([]finding, bool) {
	if fs, ok, has := findingsBlock(text); has {
		return fs, ok
	}
	var fs []finding
	prev, sec, listed := false, false, false
	cur := -1
	n := map[string]int{} // 앞 차수 절 밖 지적 수(심각도마다)
	add := func(f finding) {
		fs = append(fs, f)
		if !prev {
			n[f.sev]++
		}
	}
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") {
			lv := len(t) - len(strings.TrimLeft(t, "#"))
			cur = -1
			sev, title, file, ok := headOf(strings.TrimSpace(t[lv:]))
			switch {
			case lv >= 2 && ok:
				if lv == 2 {
					prev, sec = false, false
				}
				add(finding{sev: sev, title: title, file: file, fixed: isFixed(t) || prev && !strings.Contains(t, "그대로")})
				cur = len(fs) - 1
			case lv <= 2:
				prev = lv == 2 && prevSec(t)
				sec = lv == 2 && (strings.Contains(t, "지적") || sevWord.MatchString(strings.TrimSpace(t[lv:]))) // 「## 낮음」 절의 목록도
			}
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
	g := verdictRe.FindStringSubmatch(text)
	if listed {
		ok := g != nil && strconv.Itoa(n["높음"]) == g[1] && strconv.Itoa(n["중간"]) == g[2] && strconv.Itoa(n["낮음"]) == g[3]
		return fs, ok
	}
	if len(fs) > 0 {
		return fs, true
	}
	return nil, g != nil && g[1] == "0" && g[2] == "0" && g[3] == "0"
}

// 읽는 쪽 결함 서명 — 보고서를 못 읽음·감사 기계를 모름은 그 레인 프로젝트가 아니라 이 저장소(parseAudit·scan 기계)의 고칠 거리라
// 레인이 어느 프로젝트든 범위 안이다(scopeOf, 감사 atpg56u 중간 1)
const (
	auditUnreadSig = "(보고서 못 읽음)"
	auditLostSig   = "(모르는 기계 " // 뒤에 기계 이름과 「)」
)

// auditSightings: 착지한 레인(landed)마다 마지막 차수 보고서에 남은(고쳐짐 아닌) 지적. 못 읽은 보고서는 「못 읽음」 한 뿌리(읽는 쪽 꼴 맞추기)
func auditSightings(reps []report, landed map[string]bool) []sighting {
	last := map[string]int{}
	var order []string
	for i, r := range reps {
		if !landed[r.lane] {
			continue
		}
		j, ok := last[r.lane]
		if !ok {
			order = append(order, r.lane)
		}
		if !ok || r.round > reps[j].round || r.round == reps[j].round && r.at >= reps[j].at {
			last[r.lane] = i
		}
	}
	var out []sighting
	for _, lane := range order {
		r := reps[last[lane]]
		ev := fmt.Sprintf("감사 %s · %s %d차 · 보고서 %s:reports/audit-%s.md", r.aid, r.lane, r.round, r.machine, r.aid)
		if r.lost { // 기계 목록은 기계마다 다르다 — scan을 모든 감사 기계를 아는 기계(지휘 맥)에서 돌리지 않았다는 흔적(감사 atpftgr L-1)
			out = append(out, sighting{source: "audit", sig: auditLostSig + r.machine + ")", title: "감사 보고서를 못 읽음 — scan 기계의 hc가 감사 기계 " +
				r.machine + "를 모른다(scan은 모든 기계가 연결된 지휘 맥에서)", evidence: ev, obs: r.aid, at: r.at})
			continue
		}
		fs, ok := parseAudit(r.text)
		if !ok {
			out = append(out, sighting{source: "audit", sig: auditUnreadSig, tool: "cmd/hc-history/defects_src.go",
				title: "감사 보고서 절 머리를 못 읽음 — 보고서 꼴과 parseAudit를 맞춘다", evidence: ev, obs: r.aid, at: r.at})
			continue
		}
		for _, f := range fs {
			if f.fixed {
				continue
			}
			sig := f.title
			if f.file != "" {
				sig = f.file + ": " + f.title
			}
			out = append(out, sighting{source: "audit", sig: sig, tool: f.file, title: f.title, evidence: ev + " · " + f.sev, obs: r.aid, at: r.at})
		}
	}
	return out
}

// testRe: 시험 줄의 시험 이름(go test 「--- FAIL: TestX (0.1s)」, 꾸러미 「FAIL<TAB>pkg」)
var testRe = regexp.MustCompile(`(?:--- FAIL:|FAIL\t)\s*(\S+)`)

func testName(s string) string {
	if g := testRe.FindStringSubmatch(s); g != nil {
		return g[1]
	}
	return ""
}

// flakySightings: (d) 흔들리는 시험 — 병합기 일지 「추측 실패 기록」의 첫 실패 시험이 같은 큐 이름의 직접 검증(추측 실패)에서 착지했거나,
// hc-fill requeue가 거짓 실패로 다시 낸 반송(일지 requeue 「됨」 — 시험은 그 까닭·그 앞 마지막 반송 까닭에서, 못 찾으면 「(시험 모름)」 한 뿌리)
func flakySightings(db string) ([]sighting, error) {
	ms, err := defectRead(db, "SELECT k, at, queue, lane, result, why FROM merges WHERE result IN ('"+mergerstate.SpecMissTag+
		"','착지','돌려보냄') ORDER BY at, k;")
	if err != nil {
		return nil, err
	}
	landed := map[string]string{} // 큐 이름 → 추측 실패로 직접 검증 착지한 때
	for _, m := range ms {
		if m["result"] == "착지" && mergerstate.SpecMissWhy(cell(m, "why")) {
			landed[cell(m, "queue")] = cell(m, "at")
		}
	}
	var out []sighting
	for _, m := range ms {
		if m["result"] != mergerstate.SpecMissTag {
			continue
		}
		at, ok := landed[cell(m, "queue")]
		name := testName(mergerstate.SpecMissTestOf(cell(m, "why")))
		if !ok || name == "" {
			continue
		}
		out = append(out, sighting{source: "flaky", sig: name, title: "흔들리는 시험 " + name,
			evidence: fmt.Sprintf("병합기 일지 %s(%s) 추측 실패 → 직접 검증 착지 %s", cell(m, "queue"), cell(m, "lane"), at),
			obs:      "spec:" + cell(m, "k"), at: unix(at)})
	}
	rq, err := defectRead(db, "SELECT k, time, target, why, state FROM actions WHERE action = 'requeue' AND result LIKE '됨%' ORDER BY time, k;")
	if err != nil {
		return nil, err
	}
	for _, a := range rq {
		name, prev := testName(cell(a, "state")+"\n"+cell(a, "why")), ""
		for _, m := range ms { // 그 레인의 그 앞 마지막 반송(시각 차례라 뒤가 이긴다)
			if m["result"] == "돌려보냄" && m["lane"] == a["target"] && cell(m, "at") <= cell(a, "time") {
				prev = testName(cell(m, "why"))
			}
		}
		name = cmpOr(name, prev)
		title := "흔들리는 시험 " + name
		if name == "" {
			name, title = "(시험 모름)", "거짓 실패로 다시 낸 반송(시험 이름 없음)"
		}
		out = append(out, sighting{source: "flaky", sig: name, title: title,
			evidence: fmt.Sprintf("hc-fill requeue %s %s — %s", cell(a, "target"), cell(a, "time"), cell(a, "why")),
			obs:      "requeue:" + cell(a, "k"), at: unix(cell(a, "time"))})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at < out[j].at })
	return out, nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// unix: 기록 시각 글(RFC3339) → 초, 못 읽으면 0
func unix(s string) int64 { return lineTime(s, 0) }

// adviseRepeat: 하루(이 기계 날짜)에 같은 손댈 것이 이만큼 알려지면 되풀이 결함 — 같은 항목은 떠 있는 동안 한 번만 알리고 advise_flap 안의
// 깜빡임도 거르니, 하루 세 번은 풀렸다가 다시 생기기를 두 번 넘게 한 것이다(한 번 되풀이는 고친 뒤 새로 생긴 것일 수 있다)
const adviseRepeat = 3

var digitsRe = regexp.MustCompile(`[0-9]+`)

// adviseSig: advise 사건 글 「손댈 것: <무엇> — <근거>[ · 조치함 …][ 외 n…]」의 <무엇>, 수는 n으로(「12분째」·「5커밋」이 달라도 같은 항목)
func adviseSig(msg string) string {
	s := strings.TrimPrefix(msg, "손댈 것: ")
	for _, cut := range []string{" — ", " · 조치함", " 외 "} {
		s, _, _ = strings.Cut(s, cut)
	}
	return digitsRe.ReplaceAllString(strings.TrimSpace(s), "n")
}

// noticeSightings: (c) 되풀이 알림 — advise 사건 같은 항목 하루 adviseRepeat번 이상(그날 한 봄), 운영 에이전트 「사람이 정한다」 사건마다 한 봄.
// 같은 사건이 여러 기계 기록에서 와도(모은 기계가 열쇠에 든다) 시각·글이 같으면 하나로
func noticeSightings(db string) ([]sighting, error) {
	rs, err := defectRead(db, "SELECT DISTINCT time, lane, msg FROM events WHERE lane IN ('"+events.OpsAdvise+"','"+events.OpsAgent+"') ORDER BY time;")
	if err != nil {
		return nil, err
	}
	type day struct{ sig, day string }
	n, last := map[day]int{}, map[day]map[string]any{}
	var order []day
	var out []sighting
	for _, r := range rs {
		msg, t := cell(r, "msg"), cell(r, "time")
		switch {
		case r["lane"] == events.OpsAdvise && strings.HasPrefix(msg, "손댈 것: "):
			d := day{adviseSig(msg), time.Unix(unix(t), 0).Format("2006-01-02")}
			if n[d] == 0 {
				order = append(order, d)
			}
			n[d]++
			last[d] = r
		case r["lane"] == events.OpsAgent && strings.HasPrefix(msg, "사람이 정한다:"):
			s := strings.TrimSpace(strings.TrimPrefix(msg, "사람이 정한다:"))
			s, _, _ = strings.Cut(s, " — ")
			sig := digitsRe.ReplaceAllString(s, "n")
			out = append(out, sighting{source: "notice", sig: "agent: " + sig, tool: "hc-fill agent", title: "운영 에이전트가 사람에게 넘김: " + s,
				evidence: t + " " + msg, obs: keyOf(t, msg), at: unix(t)})
		}
	}
	for _, d := range order {
		if n[d] < adviseRepeat {
			continue
		}
		r := last[d]
		out = append(out, sighting{source: "notice", sig: "advise: " + d.sig, tool: "hc-fill advise", title: "손댈 것이 되풀이됨: " + d.sig,
			evidence: fmt.Sprintf("%s 하루 %d번 — 마지막 %s %s", d.day, n[d], cell(r, "time"), cell(r, "msg")), obs: d.day, at: unix(cell(r, "time"))})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at < out[j].at })
	return out, nil
}

// scCand: 자가 점검 후보 파일 자리(집 아래 — 루프 기계). 자가 점검은 요청을 내지 않고(요청 모드 끔 — 요청 길은 장부 한 곳) 후보만 낸다
// (설계 「모델 분류 단계」 2026-12-03). 꼴의 정본은 개인 저장소 docs/ht-selfcheck.md
const scCand = ".local/state/ht-selfcheck/cand.tsv"

// scCandHead: 후보 파일 머리 줄 「#cand v1[ <회차 epoch>][<탭>칸 이름…]」 — 판이 다르면 칸 차례를 믿지 않는다. 회차는 자가 점검이 그 파일을 쓴 때
const scCandHead = "#cand v1"

// scStale: 회차가 이만큼 묵으면 「묵음」 한 뿌리 — 자가 점검은 30분 바퀴라 두 시간은 네 바퀴를 거른 것(한 번 자거나 한 바퀴 늦은 것은 넘는다)
const scStale = 2 * time.Hour

var (
	scKeyRe  = regexp.MustCompile(`^[0-9a-f]{6,64}$`)
	scToolRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	scHeadRe = regexp.MustCompile(`^` + scCandHead + `(?: ([0-9]{1,12}))?(?:\t.*)?$`)
)

// scTool: 서명 「<출처>|<글>」의 도구 — 규칙 R3(흔들리는 시험)은 flaky, 운영 기록(ops|<도구> …)은 글의 첫 낱말, 그 밖은 출처의 첫 마디
// (hc-fill/watch.log → hc-fill). 자가 점검 요청 이름(ht-<서명 6자>-<도구>)의 도구와 같다(표본 30건 — TestSelfcheckCandTool)
func scTool(sig, rule string) string {
	src, rest, _ := strings.Cut(sig, "|")
	t, _, _ := strings.Cut(src, "/")
	switch {
	case rule == "R3":
		t = "flaky"
	case src == "ops":
		if f := strings.Fields(rest); len(f) > 0 {
			t = f[0]
		} else {
			t = ""
		}
	}
	if !scToolRe.MatchString(t) {
		return "selfcheck"
	}
	return t
}

// scUnread: 후보 파일·줄을 못 읽음 — 한 뿌리(그 꼴에 이 읽기를 맞춘다). obs는 까닭마다 하나라 같은 까닭은 다시 읽어도 한 번
func scUnread(what, ev string) sighting {
	return sighting{source: "selfcheck", sig: "(cand.tsv 못 읽음)", tool: "cmd/hc-history/defects_src.go",
		title: "자가 점검 후보 파일을 못 읽음 — " + what + " — 파일 꼴과 selfcheckSightings를 맞춘다", evidence: ev, obs: keyOf(what, ev)}
}

// selfcheckSightings: (a) 후보 파일 cand.tsv 줄마다 한 봄. 머리 줄 「#cand v1 <회차 epoch>」, 칸은 12칸 「키 · 서명 · 규칙 · 레인 최대 횟수 ·
// 레인 수 · 위험 영역 · known 상태 · 처음 · 마지막 · 도구 · 기계 · 견본(끝까지)」. 봄 = (키, 마지막) — 후보가 다시 보여 마지막이 바뀔 때만 센다.
// 처음 상태는 「열림」(나누기가 분류로 보낸다). 도구는 서명에서 가른다(scTool — 도구 칸은 증거에). 위험 영역 칸은 표(riskarea)가 도구로 못 가를 때
// 쓴다. 파일 없음·머리 줄 판이 다름·못 읽은 줄은 「못 읽음」 한 뿌리, 회차가 scStale 넘게 묵으면 「묵음」 한 뿌리(회차마다 한 봄)를 더한다
func selfcheckSightings(host, body string, now int64) []sighting {
	ev0 := host + ":~/" + scCand
	ls := completeLines([]byte(body))
	var hd []string
	if len(ls) > 0 {
		hd = scHeadRe.FindStringSubmatch(ls[0])
	}
	switch {
	case len(ls) == 0:
		s := scUnread("파일 없음·빈 파일", ev0)
		s.at = now
		return []sighting{s}
	case hd == nil:
		s := scUnread("머리 줄이 "+scCandHead+"가 아님", ev0+" — "+cutLine(ls[0], 200))
		s.at = now
		return []sighting{s}
	}
	var out, stale []sighting
	if round, _ := strconv.ParseInt(hd[1], 10, 64); round > 0 && now-round > int64(scStale/time.Second) {
		at := time.Unix(round, 0).UTC().Format(time.RFC3339)
		stale = append(stale, sighting{source: "selfcheck", sig: "(cand.tsv 묵음)", tool: "selfcheck", at: now, obs: keyOf("묵음", hd[1]),
			title:    fmt.Sprintf("자가 점검 후보 파일이 묵음 — 회차 %s에서 %d분, 자가 점검 바퀴가 도는지 본다", at, (now-round)/60),
			evidence: ev0 + " — 머리 줄 " + ls[0]})
	}
	for _, l := range ls[1:] {
		if strings.HasPrefix(l, "#") {
			continue
		}
		c := strings.Split(l, "\t")
		var key, sig, last string
		at := int64(0)
		if len(c) >= 12 {
			key, sig, last = strings.TrimSpace(c[0]), strings.TrimSpace(c[1]), strings.TrimSpace(c[8])
			if at = unix(last); at == 0 {
				at, _ = strconv.ParseInt(last, 10, 64)
			}
		}
		if !scKeyRe.MatchString(key) || sig == "" || at <= 0 {
			s := scUnread("줄 꼴", ev0+" — "+l)
			s.at = now
			out = append(out, s)
			continue
		}
		f := func(i int) string { return cmpOr(strings.TrimSpace(c[i]), "-") }
		risk := strings.TrimSpace(c[5])
		if risk == "-" {
			risk = ""
		}
		ev := fmt.Sprintf("%s — 키 %s · 규칙 %s · 레인 최대 %s번 · 레인 %s개 · 위험 영역 %s · known %s · 처음 %s · 마지막 %s · 도구 %s · 기계 %s\n서명: %s\n견본: %s",
			ev0, key, f(2), f(3), f(4), f(5), f(6), f(7), last, f(9), f(10), sig, strings.Join(c[11:], "\t"))
		out = append(out, sighting{source: "selfcheck", sig: sig, tool: scTool(sig, strings.TrimSpace(c[2])),
			title: "자가 점검 후보 " + cutLine(sig, 160), evidence: ev, obs: keyOf(key, last), at: at, risk: cutLine(risk, 40)})
	}
	return append(out, stale...)
}

// readerOf: 그 기계의 파일 읽기(이 기계면 파일, 아니면 hc exec)
func readerOf(m string) reader {
	if m == machineName() {
		return localReader{}
	}
	return remoteReader{m}
}

// auditCand: 읽을 감사 보고서 — 장부 시작(baselineObs) 뒤에 착지한 레인의 마지막 차수, 아직 읽음 표식이 없는 것(그 앞 착지는 읽지도 않는다)
// 착지 시각은 유닉스 초로 견준다(sqlUnix — +0900 꼴은 strftime이 NULL이라 보고서가 스캔에서 빠졌고, 글 min은 오프셋이 섞이면 틀린다)
var auditCand = `WITH last AS (SELECT lane, max(CAST(round AS INTEGER)) AS r FROM audits WHERE lane NOT IN ('','-') GROUP BY lane),
land AS (SELECT lane, min(` + sqlUnix("landed_at") + `) AS t FROM provenance GROUP BY lane)
SELECT a.aid AS aid, a.lane AS lane, CAST(a.round AS INTEGER) AS round, max(a.machine) AS machine, land.t AS at
FROM audits a JOIN last ON last.lane = a.lane AND CAST(a.round AS INTEGER) = last.r JOIN land ON land.lane = a.lane
WHERE NOT EXISTS (SELECT 1 FROM defect_obs o WHERE o.k = '' AND o.obs = 'report:' || a.aid)
  AND land.t >= coalesce((SELECT at FROM defect_obs WHERE k = '' AND obs = '` + baselineObs + `'), 0)
GROUP BY a.aid ORDER BY at, a.aid;`

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// auditReports: 읽을 보고서들 — 이 기계 reports/에 있으면 그것, 없으면 감사 기계에서(hc exec). 없는 보고서·없어진 기계(hc machine_unknown)는
// 표식만(다시 안 찾음), 닿지 않은 기계는 표식 없이 다음에 — 한 번 실패한 기계의 나머지 보고서는 이번 scan에서 건너뛴다(자는 기계마다 hc exec
// 상한을 보고서 수만큼 기다리지 않게 — 감사 atpfs98 L-1)
func auditReports(db string, out io.Writer) ([]report, []string, int, error) {
	cs, err := defectRead(db, auditCand)
	if err != nil {
		return nil, nil, 0, err
	}
	var reps []report
	var marks []string
	down := map[string]bool{}
	for _, c := range cs {
		aid, mach := cell(c, "aid"), cell(c, "machine")
		if !idRe.MatchString(aid) || down[mach] {
			continue
		}
		rel := "reports/audit-" + aid + ".md"
		body, err := os.ReadFile(fillData() + "/" + rel)
		if errors.Is(err, os.ErrNotExist) {
			body, err = nil, nil
		}
		if body == nil && err == nil && idRe.MatchString(mach) && mach != machineName() {
			body, err = readerOf(mach).read(".local/share/hc-fill/" + rel)
		}
		var xe *hcjson.ExecError
		lost := false
		switch {
		case errors.As(err, &xe) && xe.Kind == "machine_unknown": // 이 기계 hc가 모르는 기계 — 표식(다시 안 찾음) + 장부에 「못 읽음」 한 뿌리
			fmt.Fprintf(out, "감사 보고서 %s(%s): 이 기계 hc가 모르는 기계 — 다시 찾지 않음\n", aid, mach)
			body, err, lost = nil, nil, true
		case err != nil:
			down[mach] = true
			fmt.Fprintf(out, "감사 보고서 %s(%s): 못 읽음 — 그 기계는 다음 scan에 다시 (%v)\n", aid, mach, err)
			continue
		}
		marks = append(marks, "report:"+aid)
		if body != nil || lost {
			reps = append(reps, report{aid: aid, lane: cell(c, "lane"), machine: mach, round: num(c, "round"), at: int64(num(c, "at")),
				text: string(body), lost: lost})
		}
	}
	return reps, marks, len(down), nil
}

// selfcheckHostKey: 자가 점검 루프 기계 설정 키(개인 설정 config) — 없으면 출처 (a)를 건너뛴다
const selfcheckHostKey = "selfcheck.host"

// defectScan: 출처 다섯 가운데 (a)~(d)를 모아 장부에 넣고 착지·닫힘을 판정한다. 못 읽은 출처는 한 줄 알리고 나머지는 넣는다(종료 1)
func defectScan(a []string, out, errw io.Writer) int {
	if len(a) > 0 {
		return argErr(errw, "defect scan: 인자를 받지 않는다: %q", a[0])
	}
	db, err := needDB()
	if err != nil {
		fmt.Fprintf(errw, "%s defect scan: %v\n", me, err)
		return 1
	}
	now := time.Now().Unix()
	pv, err := knob.Local(homeDir(), "defect_projects", errw, time.Unix(now, 0)) // 범위(쉼표, - = 없음) — 다른 프로젝트 고침은 그 지휘 몫
	if err != nil {
		fmt.Fprintf(errw, "%s defect scan: 손잡이 defect_projects: %v\n", me, err)
		return 1
	}
	scope := []string{}
	if pv != "-" {
		scope = strings.Split(pv, ",")
	}
	if err := storeMarks(db, nil, []string{baselineObs}, nil, now, nil); err != nil { // 장부 표·장부 시작 표식(처음 한 번만 남는다)을 먼저 — 판정도 한 번
		fmt.Fprintf(errw, "%s defect scan: %v\n", me, err)
		return 1
	}
	bad := 0
	var all []sighting
	var marks []string
	take := func(what string, ss []sighting, err error) {
		if err != nil {
			bad++
			fmt.Fprintf(out, "%s: 못 읽음 — %v\n", what, err)
			return
		}
		fmt.Fprintf(out, "%s: 본 것 %d\n", what, len(ss))
		all = append(all, ss...)
	}
	host, set, err := toolcfg.Get(toolcfg.Dir(), selfcheckHostKey)
	switch {
	case err != nil:
		take("자가 점검", nil, err)
	case !set || host == "":
		fmt.Fprintf(out, "자가 점검: 건너뜀(설정 %s 없음)\n", selfcheckHostKey)
	case !idRe.MatchString(host):
		take("자가 점검", nil, fmt.Errorf("설정 %s 값이 기계 이름 꼴이 아니다: %q", selfcheckHostKey, host))
	default:
		body, err := readerOf(host).read(scCand)
		take("자가 점검", selfcheckSightings(host, string(body), now), err)
	}
	reps, m, nDown, err := auditReports(db, out)
	marks = m
	landed := map[string]bool{}
	for _, r := range reps {
		landed[r.lane] = true
	}
	take("감사 지적", auditSightings(reps, landed), err)
	if nDown > 0 { // 읽은 것은 넣고, 닿지 않은 기계가 있었다는 것은 종료 1로
		bad++
	}
	ns, err := noticeSightings(db)
	take("되풀이 알림", ns, err)
	fs, err := flakySightings(db)
	take("흔들리는 시험", fs, err)
	if err := storeMarks(db, all, marks, heldLanes(db), now, scope); err != nil { // 걸린 레인 되돌리기도 이 한 번(defectScript)
		fmt.Fprintf(errw, "%s defect scan: %v\n", me, err)
		return 1
	}
	if bad > 0 {
		fmt.Fprintf(errw, "%s defect scan: 출처 %d곳을 못 읽었다 — 나머지는 넣었다(다시 불러도 같은 봄은 늘지 않는다)\n", me, bad)
		return 1
	}
	return 0
}
