package main

// 결함 장부(hc-history defect) — 찾은 문제를 뿌리(출처+서명)마다 한 줄로 묶어 쌓는다. 설계: 결함 장부 + 자동 고침 ①(2026-12-03, 사용자
// 「문제점을 찾거나, 고칠 부분들을 찾으면 지금과 같이 자동 처리 되도록」 → 「결함 장부 + 자동 고침 (추천)」), 문서 docs/hc-history/defects.md.
// 한 번 본 것(sighting)은 (열쇠, 봄 ID)로 한 번만 센다 — 바퀴마다 같은 보고서·같은 일지를 다시 읽어도 횟수가 늘지 않는다.
// 값은 ingest와 같은 길로만 간다(CSV → .import → INSERT … SELECT) — 기록·감사 글은 믿지 않는 글이라 SQL 글에 잇지 않는다

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/riskarea"
)

// finding: 감사 보고서 지적 한 절(절 머리에서)
type finding struct {
	sev, title, file string
	fixed            bool // 머리·절에 「고쳐짐」·「이미 됨」·「고침 확인」
}

// report: 감사 보고서 하나 — at은 그 레인이 착지한 때(지적은 그때까지 보였다)
type report struct {
	aid, lane, machine, text string
	round                    int
	at                       int64
	lost                     bool // 감사 기계를 이 기계 hc가 모른다(hc machine_unknown) — 글 없이 「못 읽음」 한 뿌리
}

// sighting: 결함 하나를 한 번 본 것 — 같은 열쇠의 obs가 같은 봄은 다시 읽어도 한 번. requested는 이미 고침 요청이 나간 것(자가 점검 —
// 처음 상태 「요청함」, 착지는 잇지 않는다: 착지 잇기는 장부가 스스로 낸 요청의 고침 레인 이름 fix_lane으로만)
// risk는 출처가 정한 위험 영역(자가 점검 후보 칸) — 표(riskarea)가 도구로 못 가를 때만 쓴다
type sighting struct {
	source, sig, tool, title, evidence, obs, risk string
	at                                            int64
	requested                                     bool
}

// 상태 — 차례가 곧 ls 차례. 「요청함」은 이미 고침 요청이 나간 것(자가 점검 — 기록만), 「분류」는 나누기가 읽기 전용 분류 레인을 띄운 것,
// 「레인」은 나누기(②)가 고침 레인 이름(fix_lane)을 단 것, 「잡음」은 분류가 바깥 원인·옳은 거절로 가른 것(triage.go),
// 「둠」은 사람·지휘가 그대로 두기로 정한 것(defect decide keep — decide.go),
// 「범위 밖」은 손잡이 defect_projects 밖 프로젝트에서만 본 것(scopeOf — 그 고침은 그 프로젝트 지휘 몫)
var defectStates = []string{"열림", "요청함", "분류", "레인", "착지", "닫힘", "잡음", "둠", "범위 밖", "결정 필요", "구조 필요"}

// closeAfter: 고침 착지 뒤 같은 열쇠가 이만큼 안 보이면 닫힘 — 감사·자가 점검·흔들림이 모두 하루 안에 몇 번씩 도니 일주일이면 같은 뿌리가
// 남았을 때 다시 보일 기회가 열 번 넘게 있고, 주 1회 도는 일(백업 정리 등)도 한 번은 돈다
const closeAfter = 7 * 24 * time.Hour

// staleLane: 「레인」인데 그 고침 레인이 어디에도 안 보이면 이만큼 뒤 열림으로 — 받은편지는 hc-fill이 바퀴마다 가져가고(대기열·사건에 바로 남는다)
// 하루면 대기열 감시·ingest가 몇십 바퀴 돈다
const staleLane = 24 * time.Hour

// defectsDDL: 장부 표 둘 — ddl()이 다른 표와 같이 만든다(schema.go). defect_obs의 k가 빈 줄은 읽음 표식(감사 보고서를 다시 읽지 않게)
const defectsDDL = `CREATE TABLE IF NOT EXISTS defects(k TEXT PRIMARY KEY, source TEXT NOT NULL, sig TEXT NOT NULL,
  tool TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', evidence TEXT NOT NULL DEFAULT '', status TEXT NOT NULL,
  fix_lane TEXT NOT NULL DEFAULT '', fix_sha TEXT NOT NULL DEFAULT '', fix_at INTEGER NOT NULL DEFAULT 0,
  hits INTEGER NOT NULL DEFAULT 0, first_at INTEGER NOT NULL, last_at INTEGER NOT NULL, risk TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS defect_obs(k TEXT NOT NULL, obs TEXT NOT NULL, at INTEGER NOT NULL, evidence TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(k, obs));
CREATE INDEX IF NOT EXISTS ix_defects_status ON defects(status);
`

// defectKey: 장부 열쇠 — 출처+서명
func defectKey(source, sig string) string { return keyOf("defect", source, sig) }

// storeDefects: 본 것들을 장부에 한 묶음으로 넣고(새 봄만 센다), 고침 레인 착지·다시 봄·닫힘을 now 기준으로 판정한다
func storeDefects(db string, ss []sighting, now int64) error {
	return storeMarks(db, ss, nil, nil, now, nil)
}

// storeMarks: storeDefects + 읽음 표식(defect_obs 열쇠 칸이 빈 줄 — 다시 읽지 않을 감사 보고서 등) + held(받은편지에 놓였거나 지나간 고침 레인
// 이름 — 걸린 「레인」 되돌리기에서 뺀다. nil은 받은편지를 모름 = 아무것도 되돌리지 않음, defect scan만 넘긴다). scope가 nil이 아니면(defect scan —
// 손잡이 defect_projects) 범위 밖 봄은 넣지 않고 줄마다 범위를 다시 판정한다(scopeOf), nil이면(손으로 넣기) 범위를 보지 않는다
func storeMarks(db string, ss []sighting, marks, held []string, now int64, scope []string) error {
	if err := os.MkdirAll(filepath.Dir(db), 0o700); err != nil {
		return fmt.Errorf("DB 폴더 만들기: %w", err)
	}
	tmp, err := os.MkdirTemp("", "hc-history-defect-")
	if err != nil {
		return fmt.Errorf("임시 폴더: %w", err)
	}
	defer os.RemoveAll(tmp)
	mv, ss, err := scMigrate(db, ss) // 자가 점검 서명 맞추기 — 옛 줄 옮기기와 새 봄의 뿌리(defects_scsig.go)
	if err != nil {
		return err
	}
	p := filepath.Join(tmp, "defects.csv")
	if err := writeDefectStage(p, ss, mv, marks, held, now, scope); err != nil {
		return err
	}
	q, err := dotArg(p)
	if err != nil {
		return err
	}
	if _, err := sqlRun(nil, db, nil, []byte(defectScript(q, now, scope != nil))); err != nil {
		return fmt.Errorf("장부 넣기(아무것도 안 들어감): %w", err)
	}
	return nil
}

// writeDefectStage: w(s 봄·m 표식 — 표식의 때는 now·p 범위 프로젝트 — k가 이름·h 놓인 고침 레인 이름, 받은편지를 모르면 「*」 하나·
// r 옛 줄 옮기기 — k 옛 열쇠, sig 맞춘 서명, title 새 열쇠), k, source, sig, tool, title, evidence, obs, at, risk, status0. 같은 (k, obs)는 한 번
func writeDefectStage(p string, ss []sighting, mv []scMove, marks, held []string, now int64, scope []string) error {
	f, err := os.Create(p)
	if err != nil {
		return fmt.Errorf("임시 CSV 만들기: %w", err)
	}
	w := csv.NewWriter(f)
	seen := map[[2]string]bool{}
	put := func(rec []string) {
		for i := range rec {
			rec[i] = clean(rec[i])
		}
		if err == nil {
			err = w.Write(rec)
		}
	}
	for _, s := range ss {
		k := defectKey(s.source, s.sig)
		if seen[[2]string{k, s.obs}] {
			continue
		}
		seen[[2]string{k, s.obs}] = true
		st := "열림"
		if s.requested {
			st = "요청함"
		}
		put([]string{"s", k, s.source, s.sig, s.tool, s.title, s.evidence, s.obs, strconv.FormatInt(s.at, 10), cmpOr(riskarea.Of(s.tool), s.risk), st})
	}
	for _, m := range marks {
		put([]string{"m", "", "", "", "", "", "읽음", m, strconv.FormatInt(now, 10), "", ""})
	}
	for _, m := range mv {
		put([]string{"r", m.from, "", m.sig, "", m.to, "", "", "0", "", ""})
	}
	for _, s := range scope {
		put([]string{"p", s, "", "", "", "", "", "", "0", "", ""})
	}
	if held == nil {
		held = []string{"*"}
	}
	for _, n := range held {
		put([]string{"h", n, "", "", "", "", "", "", "0", "", ""})
	}
	w.Flush()
	if err == nil {
		err = w.Error()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("임시 CSV 쓰기: %w", err)
	}
	return nil
}

// landedAt: 그 결함의 고침 레인(fix_lane) 그 이름 그대로의 착지(provenance) — 칸 c(sha·시각). fix_lane은 장부가 스스로 낸 요청의 이름만이다:
// 나누기(dispatch)가 요청마다 하나뿐인 이름(ht-dfx-<열쇠 6자>-<n>)을 짓고 적으니 이름이 겹칠 수 없어 시각 비교가 없다
// (감사 atpfs98 M-2·atpftgr M-1 → 지휘 결정: 자가 점검 요청 이름으로 착지를 잇지 않는다)
const landedAt = `(SELECT %s FROM provenance p WHERE p.lane = defects.fix_lane ORDER BY p.landed_at LIMIT 1)`

// baselineObs: 장부 시작 표식(defect_obs 열쇠 칸 빈 줄) — 첫 defect scan의 때. 그 앞에 본 것은 넣지 않는다: 깔리는 순간 쌓인 옛 감사 지적·
// 알림이 모두 「열림」으로 들어가면 이미 다른 레인이 고친 것까지 닫을 길 없이 남는다(감사 atpfs98 M-1). 손으로 넣기·시험은 표식이 없으면 거르지 않는다
const baselineObs = "baseline"

// defectScript: 차례 — ① 고침 레인 착지(그 뒤 이미 본 게 있으면 바로 구조 필요) ② 새 봄(장부 시작 앞의 봄은 버림, 착지·닫힘 뒤 봄 = 구조 필요)
// ③ 닫힘. ①은 「레인」 줄의 fix_sha·fix_at을 scan마다 fix_lane 이름의 착지(없으면 빈 값·0)에서 다시 구한다 — 판정이 fix_lane 하나로 정해져
// 두 번째 고침 요청(-2)에 앞 고침 값이 남아도 그 값을 보지 않는다(감사 atpfv2t M-1). SQL 글에 드는 것은 이 파일이 정한 글과 정수뿐이다.
// scoped(defect scan)면 ②에서 범위 밖 봄을 버리고 ②와 ③ 사이에서 줄마다 범위를 다시 판정한다(scopeOf)
func defectScript(csvArg string, now int64, scoped bool) string {
	sha := fmt.Sprintf(landedAt, "p.sha")
	at := fmt.Sprintf(landedAt, sqlUnix("p.landed_at")) // +0900 꼴도 — 못 읽으면 fix_at 0이라 착지를 「구조 필요」로 봤다
	drop, judge := "", ""
	if scoped {
		in := "EXISTS (SELECT 1 FROM defect_obs o WHERE o.k = defects.k AND " + scopeOf("defects.source", "defects.sig", "o.obs") + ")"
		drop = "DELETE FROM hc_dstage WHERE w = 's' AND NOT " + scopeOf("hc_dstage.source", "hc_dstage.sig", "hc_dstage.obs") + ";\n"
		judge = "UPDATE defects SET status = '범위 밖' WHERE status IN ('열림','결정 필요','구조 필요') AND NOT " + in + ";\n" +
			"UPDATE defects SET status = '열림' WHERE status = '범위 밖' AND " + in + ";\n"
	}
	return ".timeout 30000\n.bail on\nBEGIN IMMEDIATE;\n" + ddl() + defectActsDDL +
		"DROP TABLE IF EXISTS hc_dstage;\nCREATE TABLE hc_dstage(w, k, source, sig, tool, title, evidence, obs, at, risk, st0);\n" +
		".mode csv\n.import " + csvArg + " hc_dstage\n" + scMigrateSQL() +
		"UPDATE defects SET fix_sha = coalesce(" + sha + ", ''), fix_at = coalesce(" + at + ", 0)\n" +
		"  WHERE status = '레인';\n" +
		"UPDATE defects SET status = CASE WHEN last_at > fix_at THEN '구조 필요' ELSE '착지' END WHERE status = '레인' AND fix_sha <> '';\n" +
		// 걸린 레인: 그 고침 레인 이름이 받은편지(held)·대기열·사건 어디에도 없고 요청에서 하루 지남 → 열림(다음 dispatch가 다시 낸다 — 12-03 실물:
		// 요청 쓰기가 실패했는데 레인이 된 묶음). 받은편지를 모르면(「*」) 되돌리지 않는다
		"UPDATE defects SET status = '열림', fix_lane = '' WHERE status = '레인' AND fix_lane <> ''\n" +
		"  AND NOT EXISTS (SELECT 1 FROM hc_dstage h WHERE h.w = 'h' AND h.k IN (defects.fix_lane, '*'))\n" +
		"  AND NOT EXISTS (SELECT 1 FROM queue q WHERE q.name = defects.fix_lane)\n" +
		"  AND NOT EXISTS (SELECT 1 FROM events e WHERE e.lane = defects.fix_lane)\n" +
		fmt.Sprintf("  AND coalesce((SELECT max(a.at) FROM defect_acts a WHERE a.k = defects.k AND a.act = 'req:' || defects.fix_lane), 0) + %d <= %d;\n",
			int64(staleLane/time.Second), now) +
		"DELETE FROM hc_dstage WHERE w = 'h';\n" +
		"DELETE FROM hc_dstage WHERE EXISTS (SELECT 1 FROM defect_obs o WHERE o.k = hc_dstage.k AND o.obs = hc_dstage.obs);\n" +
		"DELETE FROM hc_dstage WHERE w = 's' AND CAST(at AS INTEGER) < coalesce((SELECT at FROM defect_obs WHERE k = '' AND obs = '" + baselineObs + "'), 0);\n" +
		drop +
		"INSERT INTO defect_obs(k, obs, at, evidence) SELECT k, obs, CAST(at AS INTEGER), evidence FROM hc_dstage WHERE w IN ('s','m');\n" +
		"INSERT INTO defects(k, source, sig, tool, title, evidence, status, hits, first_at, last_at, risk)\n" +
		"  SELECT k, source, sig, tool, title, evidence, st0, 1, CAST(at AS INTEGER), CAST(at AS INTEGER), risk FROM hc_dstage\n" +
		"  WHERE w = 's' ORDER BY CAST(at AS INTEGER)\n" +
		"  ON CONFLICT(k) DO UPDATE SET hits = hits + 1,\n" +
		"    status = CASE WHEN status IN ('착지','닫힘') AND excluded.last_at > fix_at THEN '구조 필요' ELSE status END,\n" +
		"    evidence = CASE WHEN excluded.last_at >= last_at THEN excluded.evidence ELSE evidence END,\n" +
		"    title = CASE WHEN excluded.last_at >= last_at THEN excluded.title ELSE title END,\n" +
		"    first_at = min(first_at, excluded.first_at), last_at = max(last_at, excluded.last_at);\n" +
		judge +
		fmt.Sprintf("UPDATE defects SET status = '닫힘' WHERE status = '착지' AND fix_at > 0 AND fix_at + %d <= %d;\n", int64(closeAfter/time.Second), now) +
		"DROP TABLE hc_dstage;\nCOMMIT;\n"
}

// scopeOf: 그 봄(출처 src·봄 ID obs — SQL 칸 이름)이 범위 안인가(SQL 식, 범위는 장부 stage의 p 줄). 레인 없는 출처(자가 점검·알림·손)는 늘 안.
// 감사 지적·흔들리는 시험은 그 봄이 온 레인의 대기열 프로젝트(provenance와 같은 셈 — 지금 판 줄)가 범위에 있을 때만 — 레인은 봄 ID에서 구한다:
// 감사 = 보고서 ID(감사 기록), 흔들림 = spec:<병합기 일지 열쇠>·requeue:<운영 일지 열쇠>(flakySightings). 레인·프로젝트를 모르면 밖.
// 감사 출처라도 읽는 쪽 결함(서명 auditUnreadSig·auditLostSig…)은 이 저장소 고칠 거리라 늘 안(감사 atpg56u 중간 1).
// 새 봄 거르기와 이미 든 줄 판정이 이 한 식을 쓴다
func scopeOf(src, sig, obs string) string {
	return strings.NewReplacer("{src}", src, "{sig}", sig, "{obs}", obs).Replace("({src} NOT IN ('audit','flaky') OR " +
		"{sig} = '" + auditUnreadSig + "' OR {sig} LIKE '" + auditLostSig + "%' OR coalesce((SELECT q.project FROM queue q " +
		"WHERE q.name = (CASE WHEN {src} = 'audit' THEN (SELECT a.lane FROM audits a WHERE a.aid = {obs} ORDER BY a.seen DESC LIMIT 1)" +
		" WHEN substr({obs}, 1, 5) = 'spec:' THEN (SELECT m.lane FROM merges m WHERE m.k = substr({obs}, 6))" +
		" WHEN substr({obs}, 1, 8) = 'requeue:' THEN (SELECT j.target FROM actions j WHERE j.k = substr({obs}, 9)) END)" +
		" ORDER BY q.seen DESC, q.added DESC LIMIT 1), '') IN (SELECT k FROM hc_dstage WHERE w = 'p'))")
}

// defectCmd: defect add|ls|show|scan|decide
func defectCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	if len(a) == 0 {
		return argErr(errw, "defect: add|ls|show|scan|decide 가운데 하나")
	}
	switch a[0] {
	case "decide":
		return defectDecide(a[1:], out, errw)
	case "add":
		return defectAdd(a[1:], out, errw)
	case "ls":
		return defectLs(a[1:], out, errw)
	case "show":
		return defectShow(a[1:], out, errw)
	case "scan":
		return defectScan(a[1:], out, errw)
	}
	return argErr(errw, "defect: 모르는 명령 %q", a[0])
}

// flags: --이름 값 꼴 인자(값 없는 것·모르는 이름은 오류)
func flags(a []string, names ...string) (map[string]string, error) {
	m := map[string]string{}
	for i := 0; i < len(a); i++ {
		n, ok := strings.CutPrefix(a[i], "--")
		if !ok || !contains(names, n) || i+1 >= len(a) {
			return nil, fmt.Errorf("모르는 인자이거나 값이 없다: %q", a[i])
		}
		m[n] = a[i+1]
		i++
	}
	return m, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// defectAdd: 손으로 넣기(지휘·사용자 지적) — 같은 도구·제목은 한 뿌리
func defectAdd(a []string, out, errw io.Writer) int {
	f, err := flags(a, "tool", "title", "evidence")
	if err != nil {
		return argErr(errw, "defect add: %v", err)
	}
	tool, title := strings.TrimSpace(f["tool"]), strings.TrimSpace(f["title"])
	if tool == "" || title == "" {
		return argErr(errw, "defect add: --tool과 --title을 준다")
	}
	db, err := dbPath()
	if err != nil {
		fmt.Fprintf(errw, "%s defect add: %v\n", me, err)
		return 1
	}
	now := time.Now()
	s := sighting{source: "manual", sig: tool + ": " + title, tool: tool, title: title, evidence: f["evidence"],
		obs: keyOf("manual", strconv.FormatInt(now.UnixNano(), 10)), at: now.Unix()}
	if err := storeDefects(db, []sighting{s}, now.Unix()); err != nil {
		fmt.Fprintf(errw, "%s defect add: %v\n", me, err)
		return 1
	}
	fmt.Fprintf(out, "넣음 %s\n", defectKey(s.source, s.sig))
	return 0
}

// defectRead: 읽기 질문(인자는 이 파일이 꼴을 본 글만) → JSON 줄
func defectRead(db, q string) ([]map[string]any, error) {
	o, err := sqlRun([]string{"-readonly", "-json"}, db, []string{q}, nil)
	if err != nil {
		return nil, err
	}
	var r []map[string]any
	if s := strings.TrimSpace(string(o)); s != "" {
		if err := json.Unmarshal([]byte(s), &r); err != nil {
			return nil, fmt.Errorf("sqlite3 출력을 못 읽음: %w", err)
		}
	}
	return r, nil
}

// noDefects: 장부 표가 아직 없는 DB(이 판으로 넣은 적 없음) — 빈 장부로 본다
func noDefects(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no such table: defect")
}

func when(r map[string]any, k string) string {
	v, _ := r[k].(float64)
	if v == 0 {
		return "-"
	}
	return time.Unix(int64(v), 0).Format("2006-01-02 15:04")
}

// defectLs: 상태별 수 한 줄 + 줄마다(상태 차례, 마지막 본 때 늦은 것 먼저). --state면 그 상태 줄만
func defectLs(a []string, out, errw io.Writer) int {
	f, err := flags(a, "state")
	if err != nil {
		return argErr(errw, "defect ls: %v", err)
	}
	st, only := f["state"]
	if only && !contains(defectStates, st) {
		return argErr(errw, "defect ls: 상태는 %s 가운데 하나: %q", strings.Join(defectStates, "·"), st)
	}
	db, err := needDB()
	if err != nil {
		fmt.Fprintf(errw, "%s defect ls: %v\n", me, err)
		return 1
	}
	rows, err := defectRead(db, "SELECT k, source, tool, title, status, hits, last_at, risk, fix_lane FROM defects ORDER BY last_at DESC, k;")
	if err != nil && !noDefects(err) {
		fmt.Fprintf(errw, "%s defect ls: %v\n", me, err)
		return 1
	}
	n := map[string]int{}
	for _, r := range rows {
		n[cell(r, "status")]++
	}
	var p []string
	for _, s := range defectStates {
		p = append(p, fmt.Sprintf("%s %d", s, n[s]))
	}
	fmt.Fprintf(out, "%s (모두 %d)\n", strings.Join(p, " · "), len(rows))
	for _, s := range defectStates {
		if only && s != st {
			continue
		}
		for _, r := range rows {
			if r["status"] != s {
				continue
			}
			line := fmt.Sprintf("%s  %-5s %d번  %s  %s — %s  (마지막 %s)", short(cell(r, "k")), s, num(r, "hits"), cell(r, "source"),
				cell(r, "tool"), cell(r, "title"), when(r, "last_at"))
			if x := cell(r, "fix_lane"); x != "없음" {
				line += " · 고침 레인 " + x
			}
			if x := cell(r, "risk"); x != "없음" {
				line += " · 위험 영역 " + x
			}
			fmt.Fprintln(out, line)
		}
	}
	return 0
}

var defectArgRe = regexp.MustCompile(`^[0-9a-f]{8,32}$`)

// defectShow: 열쇠(앞 8자 이상)의 줄과 본 것 전부(증거)
func defectShow(a []string, out, errw io.Writer) int {
	if len(a) != 1 || !defectArgRe.MatchString(a[0]) {
		return argErr(errw, "defect show: 열쇠 하나(16진 소문자 8~32자 — defect ls 첫 칸)")
	}
	db, err := needDB()
	if err != nil {
		fmt.Fprintf(errw, "%s defect show: %v\n", me, err)
		return 1
	}
	rows, err := defectRead(db, "SELECT * FROM defects WHERE k LIKE '"+a[0]+"%' ORDER BY k;")
	if err != nil && !noDefects(err) {
		fmt.Fprintf(errw, "%s defect show: %v\n", me, err)
		return 1
	}
	if len(rows) == 0 {
		fmt.Fprintf(out, "결함 없음 — %s\n", a[0])
		return 1
	}
	for _, r := range rows {
		k := cell(r, "k")
		fmt.Fprintf(out, "%s\n  상태        %s\n  출처·서명   %s · %s\n  도구·파일   %s\n  제목        %s\n", k, cell(r, "status"),
			cell(r, "source"), cell(r, "sig"), cell(r, "tool"), cell(r, "title"))
		fmt.Fprintf(out, "  본 횟수     %d번 (처음 %s · 마지막 %s)\n  위험 영역   %s\n  고침        레인 %s · 착지 %s (%s)\n", num(r, "hits"),
			when(r, "first_at"), when(r, "last_at"), cell(r, "risk"), cell(r, "fix_lane"), cell(r, "fix_sha"), when(r, "fix_at"))
		obs, err := defectRead(db, "SELECT at, evidence FROM defect_obs WHERE k = '"+k+"' ORDER BY at, obs;")
		if err != nil {
			fmt.Fprintf(errw, "%s defect show: %v\n", me, err)
			return 1
		}
		for _, o := range obs {
			fmt.Fprintf(out, "  본 것       %s  %s\n", when(o, "at"), cell(o, "evidence"))
		}
		if err := showDecisions(db, k, out); err != nil {
			fmt.Fprintf(errw, "%s defect show: %v\n", me, err)
			return 1
		}
	}
	return 0
}

// landedDefects: 그 착지 sha가 고친 결함 줄(who) — 장부가 없으면 빈 것
func landedDefects(db string) ([]map[string]any, error) {
	r, err := defectRead(db, "SELECT k, title, status, fix_sha FROM defects WHERE fix_sha <> '' ORDER BY first_at, k;")
	if noDefects(err) {
		return nil, nil
	}
	return r, err
}
