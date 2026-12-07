package main

// who <sha 앞 7자 이상 | 레인>: 보기 provenance에서 그 착지(들)를 사람이 읽는 한 덩이로. 빈 칸은 「없음」, 감사가 없는 착지는 「감사 없음」을
// 눈에 띄게. --json은 provenance 칸 그대로. 인자는 꼴을 본 뒤에만 SQL 글에 든다(sha는 16진, 레인은 레인 이름 글자 — 따옴표가 들 수 없다)

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

var (
	shaArgRe  = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	laneArgRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,127}$`)
)

// provCols: provenance 칸 차례(보기 글과 같게 — who_test가 맞춘다)
var provCols = []string{"sha", "lane", "landed_at", "land_machine", "repo", "project", "owner", "work_machine", "work_term",
	"audit_rounds", "audit_verdict", "audit_hml", "audit_machine", "merger_machine", "merge_queue", "merger_clone", "merge_why",
	"verify_path", "verify_machine", "submitted_at", "merged_at", "bounces", "bounce_why", "prs", "deploy"}

func whoCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	asJSON, arg := false, ""
	for _, x := range a {
		switch {
		case x == "--json":
			asJSON = true
		case strings.HasPrefix(x, "-"):
			return argErr(errw, "who: 모르는 인자 %q", x)
		case arg != "":
			return argErr(errw, "who: 대상은 하나(sha 앞 7자 이상 또는 레인 이름)")
		default:
			arg = x
		}
	}
	where := ""
	switch {
	case shaArgRe.MatchString(arg):
		// 양쪽 앞자리 — 사건 sha는 보고한 글자 그대로(직접 착지는 8자)라 더 긴 인자(전체 sha)로 물어도 맞아야 한다(감사 atpfh0e M-1)
		where = fmt.Sprintf("sha LIKE '%s%%' OR '%s' LIKE sha || '%%' OR lane = '%s'", arg, arg, arg)
	case laneArgRe.MatchString(arg):
		where = fmt.Sprintf("lane = '%s'", arg)
	default:
		return argErr(errw, "who: sha 앞 7자 이상(16진 소문자) 또는 레인 이름을 준다: %q", arg)
	}
	db, err := needDB()
	if err != nil {
		fmt.Fprintf(errw, "%s who: %v\n", me, err)
		return 1
	}
	q := "SELECT " + strings.Join(provCols, ", ") + " FROM provenance WHERE " + where + " ORDER BY landed_at;"
	o, err := sqlRun([]string{"-readonly", "-json"}, db, []string{q}, nil)
	if err != nil {
		fmt.Fprintf(errw, "%s who: %v\n", me, err)
		return 1
	}
	var rows []map[string]any
	if s := strings.TrimSpace(string(o)); s != "" {
		if err := json.Unmarshal([]byte(s), &rows); err != nil {
			fmt.Fprintf(errw, "%s who: sqlite3 출력을 못 읽음: %v\n", me, err)
			return 1
		}
	}
	if len(rows) > 0 {
		if err := attachRuns(db, where, rows); err != nil {
			fmt.Fprintf(errw, "%s who: %v\n", me, err)
			return 1
		}
		if err := attachDefects(db, rows); err != nil {
			fmt.Fprintf(errw, "%s who: %v\n", me, err)
			return 1
		}
	}
	if asJSON {
		b, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			fmt.Fprintf(errw, "%s who: %v\n", me, err)
			return 1
		}
		fmt.Fprintln(out, string(b))
		if len(rows) == 0 {
			return 1
		}
		return 0
	}
	if len(rows) == 0 {
		fmt.Fprintf(out, "착지 기록 없음 — %s (아직 착지 전이거나 그 기록을 안 쌓았다)\n", arg)
		return 1
	}
	for i, r := range rows {
		if i > 0 {
			fmt.Fprintln(out)
		}
		fmt.Fprint(out, whoText(r))
	}
	return 0
}

// runsQ: 그 착지들(provenance where)의 실행 기록 — 작업은 같은 레인의 「작업」, 감사는 그 레인 감사 차수의 감사 줄 audit-<ID>, 모두 착지 시각까지
// (같은 이름을 착지 뒤 다시 쓴 실행은 안 붙는다). round는 그 감사 차수
const runsQ = `SELECT p.sha AS sha, r.role AS role, r.machine AS machine, r.model AS model, r.effort AS effort, r.transcript AS transcript, r.at AS at,
  coalesce((SELECT a.round FROM audits a WHERE 'audit-' || a.aid = r.lane ORDER BY a.seen DESC LIMIT 1), '') AS round
FROM (SELECT sha, lane, landed_at FROM provenance WHERE %s) p
JOIN runs r ON r.at <= p.landed_at AND ((r.lane = p.lane AND r.role = '작업')
  OR (r.role = '감사' AND r.lane IN (SELECT 'audit-' || a.aid FROM audits a WHERE a.lane = p.lane)))
ORDER BY r.at, r.machine;`

// attachRuns: 착지 줄마다 칸 runs(실행 기록 목록)를 붙인다 — 글 덩이·--json이 같이 쓴다
func attachRuns(db, where string, rows []map[string]any) error {
	o, err := sqlRun([]string{"-readonly", "-json"}, db, []string{fmt.Sprintf(runsQ, where)}, nil)
	if err != nil {
		return err
	}
	var runs []map[string]any
	if s := strings.TrimSpace(string(o)); s != "" {
		if err := json.Unmarshal([]byte(s), &runs); err != nil {
			return fmt.Errorf("sqlite3 출력을 못 읽음(실행 기록): %w", err)
		}
	}
	for _, r := range rows {
		l := []map[string]any{}
		for _, x := range runs {
			if x["sha"] == r["sha"] {
				l = append(l, x)
			}
		}
		r["runs"] = l
	}
	return nil
}

// sameSHA: 두 커밋 sha(7~40자 16진)가 같은 커밋의 앞자리인가(직접 착지 8자 ↔ decide/triage/병합 8·40자 양쪽)
func sameSHA(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	return shaArgRe.MatchString(a) && shaArgRe.MatchString(b) && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
}

// attachDefects: 착지 줄마다 칸 defects(그 착지가 고친 결함 장부 줄 — k·title·status·fix_sha)
func attachDefects(db string, rows []map[string]any) error {
	ds, err := landedDefects(db)
	if err != nil {
		return err
	}
	for _, r := range rows {
		l := []map[string]any{}
		for _, d := range ds {
			if sameSHA(cell0(d, "fix_sha"), cell0(r, "sha")) {
				l = append(l, d)
			}
		}
		r["defects"] = l
	}
	return nil
}

// runText: 실행 한 줄 — 「<기계> <모델>·<추론> · 대화 기록: <기계>:<폴더> (시작 <시각> 근처)」
func runText(x map[string]any) string {
	return fmt.Sprintf("%s %s·%s · 대화 기록: %s (시작 %s 근처)", cell(x, "machine"), cell(x, "model"), cell(x, "effort"), cell(x, "transcript"), cell(x, "at"))
}

// runsOf: 그 착지의 실행 가운데 종류가 role인 것
func runsOf(r map[string]any, role string) []map[string]any {
	l, _ := r["runs"].([]map[string]any)
	var out []map[string]any
	for _, x := range l {
		if x["role"] == role {
			out = append(out, x)
		}
	}
	return out
}

// cell: 칸 값 글(null·빈 값·「-」은 「없음」)
func cell(r map[string]any, k string) string {
	switch v := r[k].(type) {
	case nil:
		return "없음"
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case string:
		if v == "" || v == "-" {
			return "없음"
		}
		return v
	default:
		return fmt.Sprint(v)
	}
}

func num(r map[string]any, k string) int {
	if v, ok := r[k].(float64); ok {
		return int(v)
	}
	return 0
}

// whoText: 착지 한 번의 덩이
func whoText(r map[string]any) string {
	var b strings.Builder
	sha := cell(r, "sha")
	if len(sha) > 12 {
		sha = sha[:12]
	}
	fmt.Fprintf(&b, "%s  %s  (프로젝트 %s)\n", sha, cell(r, "lane"), cell(r, "project"))
	fmt.Fprintf(&b, "  지휘        %s\n", cell(r, "owner"))
	fmt.Fprintf(&b, "  작업 기계   %s (터미널 %s)\n", cell(r, "work_machine"), cell(r, "work_term"))
	works := runsOf(r, "작업")
	if len(works) == 0 {
		b.WriteString("  작업 실행   실행 기록 없음\n")
	}
	for _, x := range works {
		fmt.Fprintf(&b, "  작업 실행   %s\n", runText(x))
	}
	if num(r, "audit_rounds") == 0 {
		b.WriteString("  감사        !! 감사 없음 !!\n")
	} else {
		hml := "없음"
		if h := strings.Split(cell(r, "audit_hml"), "."); len(h) == 3 {
			hml = fmt.Sprintf("높음 %s · 중간 %s · 낮음 %s", h[0], h[1], h[2])
		}
		fmt.Fprintf(&b, "  감사        %d차 · 마지막 판정 %s · %s · 기계 %s\n", num(r, "audit_rounds"), cell(r, "audit_verdict"), hml, cell(r, "audit_machine"))
	}
	for _, x := range runsOf(r, "감사") {
		fmt.Fprintf(&b, "  감사 실행   %s차 %s\n", cell(x, "round"), runText(x))
	}
	if cell(r, "merge_queue") == "없음" {
		b.WriteString("  병합        병합기 일지 없음(직접 착지이거나 그 일지를 안 쌓았다)\n")
	} else {
		fmt.Fprintf(&b, "  병합        병합기 %s (%s) · 검증 %s · 검증 기계 %s\n", cell(r, "merger_machine"), cell(r, "merger_clone"),
			cell(r, "verify_path"), cell(r, "verify_machine"))
		fmt.Fprintf(&b, "              까닭 %s\n", cell(r, "merge_why"))
	}
	if n := num(r, "bounces"); n == 0 {
		b.WriteString("  반송        없음\n")
	} else {
		fmt.Fprintf(&b, "  반송        %d번 — %s\n", n, cell(r, "bounce_why"))
	}
	pr := cell(r, "prs")
	if pr != "없음" {
		pr = "#" + strings.ReplaceAll(pr, ",", " #")
	}
	fmt.Fprintf(&b, "  PR          %s\n", pr)
	fmt.Fprintf(&b, "  착지        %s (기계 %s)\n", cell(r, "landed_at"), cell(r, "land_machine"))
	fmt.Fprintf(&b, "  배포        %s\n", cell(r, "deploy"))
	ds, _ := r["defects"].([]map[string]any)
	for _, d := range ds {
		fmt.Fprintf(&b, "  닫은 결함   %s %s — %s\n", short(cell(d, "k")), cell(d, "status"), cell(d, "title"))
	}
	return b.String()
}
