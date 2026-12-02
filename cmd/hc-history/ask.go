package main

// ask '<SQL>' | ask --q <이름>: 읽기 전용 질문. 세 겹으로 막는다 — ① 글 검사: 문장마다 SELECT·WITH·VALUES·EXPLAIN으로 시작하고, 쓰기·붙이기·
// 설정 낱말(INSERT·UPDATE·DELETE·CREATE·DROP·ATTACH·VACUUM·PRAGMA …)이 글 밖(따옴표·주석 밖)에 없어야 한다 — 아니면 거절(종료 2, DB를 열지 않음)
// ② SQL은 표준 입력이 아니라 인자로 준다(점 명령 .shell 등이 끼지 못하게 — 첫 글자 「.」도 거절) ③ sqlite3 -readonly -safe(파일 쓰기 함수·
// 확장 읽기·ATTACH 막음). 결과는 머리 줄이 있는 탭 칸(--json이면 JSON)

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"
)

// namedQ: 이름 붙인 질문 — 이름 → (설명, SQL). 결과가 원본(사건·일지)과 같은지 ingest_test TestNamedQueries가 고정한다.
// 날짜 가르기: 기록은 UTC …Z 그대로, 날짜로 가를 때는 이 기계 시간대(sqlite3 'localtime' — TZ·/etc/localtime, Go time.Local과 같은 출처)로
// 하고 머리에 「(이 기계 시간)」을 적는다(사용자 「한국 시간으로 해야 하는거 아니야?」 — hc-lane --since의 ht-since-local과 같은 뜻, smalls_test)
var namedQ = map[string][2]string{
	"bounce-why": {"반송 까닭 순위(병합기 일지 「돌려보냄」 까닭별 수)",
		`SELECT why AS 까닭, count(*) AS 수 FROM merges WHERE result='돌려보냄' GROUP BY why ORDER BY 수 DESC, why`},
	"held": {"기계별 정리 막힘(운영 기록의 「쥔 프로세스」 줄 + 쓸기 기록의 실패·쥔 프로세스 줄)",
		`SELECT src AS 기계, sum(n) AS 수 FROM (
  SELECT src, count(*) AS n FROM ops WHERE msg LIKE '%쥔 프로세스%' GROUP BY src
  UNION ALL SELECT src, count(*) FROM closes WHERE kind IN ('실패','쥔 프로세스') GROUP BY src)
GROUP BY src ORDER BY 수 DESC, src`},
	"land-time": {"프로젝트별 착지 시간(병합기 「착지」 — 날짜(이 기계 시간)마다 수·제출→착지 분 중앙 근사(평균)·가장 긴 것)",
		`SELECT coalesce((SELECT q.project FROM queue q WHERE q.name=m.lane ORDER BY q.seen DESC LIMIT 1), '모름') AS 프로젝트,
  date(m.land_end,'localtime') AS "날짜(이 기계 시간)", count(*) AS 착지,
  round(avg((julianday(m.land_end)-julianday(m.submitted))*1440),1) AS 평균분,
  round(max((julianday(m.land_end)-julianday(m.submitted))*1440),1) AS 최장분
FROM merges m WHERE m.result='착지' AND m.submitted<>'' AND m.land_end NOT IN ('','-')
GROUP BY 1, 2 ORDER BY 2, 1`},
	"ops-kind": {"오류 종류별 수(운영 기록 종류 칸 — die·warn·timeout·refuse·exit·panic·usage, 병합기·착지 로그 FAIL·panic)",
		`SELECT kind AS 종류, count(*) AS 수 FROM ops GROUP BY kind ORDER BY 수 DESC, kind`},
	"lands-day": {"날짜별 착지·반송(병합기 일지 — 날짜는 이 기계 시간)",
		`SELECT date(at,'localtime') AS "날짜(이 기계 시간)", sum(result='착지') AS 착지, sum(result='돌려보냄') AS 반송 FROM merges GROUP BY 1 ORDER BY 1`},
}

func namedList() string {
	var n []string
	for k := range namedQ {
		n = append(n, k)
	}
	sort.Strings(n)
	var b strings.Builder
	for _, k := range n {
		fmt.Fprintf(&b, "  %-11s %s\n", k, namedQ[k][0])
	}
	return b.String()
}

func askCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	asJSON, sql := false, ""
	for i := 0; i < len(a); i++ {
		switch x := a[i]; {
		case x == "--json":
			asJSON = true
		case x == "--q":
			if i+1 >= len(a) {
				return argErr(errw, "ask --q: 이름이 없다 — 있는 이름:\n%s", namedList())
			}
			q, ok := namedQ[a[i+1]]
			if !ok {
				return argErr(errw, "ask --q: 모르는 이름 %q — 있는 이름:\n%s", a[i+1], namedList())
			}
			sql, i = q[1], i+1
		case sql == "" && !strings.HasPrefix(x, "--"):
			sql = x
		default:
			return argErr(errw, "ask: 모르는 인자 %q", x)
		}
	}
	if strings.TrimSpace(sql) == "" {
		return argErr(errw, "ask: SQL 한 문장(따옴표로) 또는 --q <이름>을 준다 — 이름:\n%s", namedList())
	}
	if why := readOnlyCheck(sql); why != "" {
		fmt.Fprintf(errw, "%s ask: 거절 — %s(읽기 질문만: SELECT·WITH·VALUES·EXPLAIN)\n", me, why)
		return 2
	}
	db, err := needDB()
	if err != nil {
		fmt.Fprintf(errw, "%s ask: %v\n", me, err)
		return 1
	}
	o, err := sqlRun([]string{"-readonly", "-safe", "-json"}, db, []string{sql}, nil)
	if err != nil {
		fmt.Fprintf(errw, "%s ask: %v\n", me, err)
		return 1
	}
	if asJSON {
		if _, err := out.Write(o); err != nil {
			return 1
		}
		return 0
	}
	cols, rows, err := jsonRows(o)
	if err != nil {
		fmt.Fprintf(errw, "%s ask: %v\n", me, err)
		return 1
	}
	var b strings.Builder
	if cols != nil {
		b.WriteString(strings.Join(cols, "\t") + "\n")
	}
	for _, r := range rows {
		b.WriteString(strings.Join(r, "\t") + "\n")
	}
	if _, err := io.WriteString(out, b.String()); err != nil {
		return 1
	}
	return 0
}

// banned: 글 밖에 있으면 거절하는 낱말(쓰기·붙이기·설정·트랜잭션). REPLACE는 함수 replace(…)는 받는다
var banned = map[string]bool{"INSERT": true, "UPDATE": true, "DELETE": true, "REPLACE": true, "CREATE": true, "DROP": true, "ALTER": true,
	"ATTACH": true, "DETACH": true, "VACUUM": true, "PRAGMA": true, "REINDEX": true, "ANALYZE": true, "BEGIN": true, "COMMIT": true,
	"ROLLBACK": true, "SAVEPOINT": true, "RELEASE": true}

var starts = map[string]bool{"SELECT": true, "WITH": true, "VALUES": true, "EXPLAIN": true}

// readOnlyCheck: 거절 까닭(받으면 빈 값). 따옴표 글('…' "…" `…` […])·주석(-- /* */) 안은 보지 않는다
func readOnlyCheck(sql string) string {
	if strings.HasPrefix(strings.TrimSpace(sql), ".") {
		return "점 명령은 받지 않는다"
	}
	var words []string // 문장 끝은 「;」 낱말
	rs := []rune(sql)
	for i := 0; i < len(rs); {
		c := rs[i]
		switch {
		case c == '\'' || c == '"' || c == '`' || c == '[':
			end := map[rune]rune{'\'': '\'', '"': '"', '`': '`', '[': ']'}[c]
			j := i + 1
			for j < len(rs) && rs[j] != end {
				j++
			}
			if j >= len(rs) {
				return "닫히지 않은 따옴표"
			}
			i = j + 1
			words = append(words, "'")
		case c == '-' && i+1 < len(rs) && rs[i+1] == '-':
			for i < len(rs) && rs[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(rs) && rs[i+1] == '*':
			j := i + 2
			for j+1 < len(rs) && (rs[j] != '*' || rs[j+1] != '/') {
				j++
			}
			if j+1 >= len(rs) {
				return "닫히지 않은 주석"
			}
			i = j + 2
		case c == ';':
			words = append(words, ";")
			i++
		case unicode.IsLetter(c) || c == '_':
			j := i
			for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || rs[j] == '_' || rs[j] == '$') {
				j++
			}
			words = append(words, strings.ToUpper(string(rs[i:j])))
			i = j
		case c == '(':
			words = append(words, "(")
			i++
		default:
			i++
		}
	}
	first := true
	for k, w := range words {
		if w == ";" {
			first = true
			continue
		}
		if first {
			if !starts[w] {
				return fmt.Sprintf("문장이 %s로 시작한다", w)
			}
			first = false
		}
		if banned[w] && !(w == "REPLACE" && k+1 < len(words) && words[k+1] == "(") {
			return fmt.Sprintf("쓰기·설정 낱말 %s", w)
		}
	}
	return ""
}
