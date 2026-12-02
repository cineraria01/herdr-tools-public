package main

// 표 꼴 — 정본 문서 docs/hc-history/schema.md(뒤 레인이 이것에 맞춘다). 칸은 원본 파일의 칸을 그대로 옮기고(이름은 원본 도구의 칸 이름),
// 도구가 원본에서 갈라 붙인 칸은 x_ 머리다. 모든 표 앞 세 칸:
//   k    — 「같은 줄을 두 번 넣어도 한 줄」 열쇠: sha256(표 · 모은 기계 · 원본 줄)의 앞 32자(gap·raw는 파일 칸도)
//   src  — 줄을 모은 기계(hc-lane logs 출력 1칸, 이 기계에서 읽은 상태 표는 이 기계 이름)
//   seen — 넣은(또는 상태 표에서 다시 본) 때(유닉스 초)
// 쌓는 표(append)는 같은 열쇠면 그대로, 상태 표(state — 같은 줄이 고쳐지는 대기열·감사)는 바뀐 판마다 한 줄이고 같은 판을 다시 보면 seen만 새로.

import (
	"fmt"
	"strings"
)

type table struct {
	name  string
	cols  []string
	state bool // 상태 표 — 같은 열쇠를 다시 보면 seen을 새로(지금 판 = 그 이름의 seen이 가장 큰 줄)
	doc   string
}

// tables: 차례가 곧 만드는 차례. 칸 이름은 SQL 낱말을 피했다(to → to_addr, key → rkey)
var tables = []table{
	{name: "events", doc: "hc-lane 사건 events.tsv(internal/events Event 14칸 + 뒤 칸 rest)",
		cols: []string{"time", "machine", "term", "lane", "state", "sha", "msg", "turn", "to_addr", "run", "owner", "rkey", "repo", "kind", "rest", "x_kind"}},
	{name: "merges", doc: "병합기 일지 merger-journal.tsv 13칸(cmd/hc-merger result.go jline)",
		cols: []string{"at", "queue", "lane", "submit_id", "job_id", "submitted", "batch", "land_start", "land_end", "result", "cand", "why", "clone", "x_path", "x_vmach"}},
	{name: "audits", state: true, doc: "감사 기록 audit.tsv 17칸(cmd/hc-fill cols.go at…)",
		cols: []string{"aid", "lane", "round", "run", "sha", "machine", "addr", "state", "fixes", "verdict", "wakes", "waited", "checked", "woke", "no_verdict", "flags", "note", "x_hml"}},
	{name: "queue", state: true, doc: "대기열 queue.tsv 21칸(cmd/hc-fill cols.go q…)",
		cols: []string{"name", "project", "brief", "after", "only", "state", "machine", "addr", "stuck", "added", "reply", "owner", "prio", "early", "audit", "overlap", "rid", "weight", "end", "end_at", "end_ref"}},
	{name: "landed", doc: "착지 장부 landed.tsv(internal/opsstate LedgerRead — 머리 줄 #read 빼고)",
		cols: []string{"lane", "project", "at"}},
	{name: "lanes", doc: "레인 기록 lanes.tsv(cmd/hc-lane launchsteps.go recordLane)",
		cols: []string{"addr", "name", "owner", "kind"}},
	{name: "actions", doc: "운영 일지 journal.jsonl(internal/journal Entry 키)",
		cols: []string{"time", "by_who", "tool", "action", "target", "why", "result", "undo", "state", "same"}},
	{name: "deploys", doc: "배포 기록 deploy.tsv 8칸(cmd/herdr-sync deploylog.go)",
		cols: []string{"at", "kind", "code", "c12", "source", "p12", "caller", "results"}},
	{name: "ops", doc: "운영 기록 ops.tsv 8칸(internal/oplog) — 병합기·착지 로그의 실패 줄도(tool=merger-logs|land-logs, sub=로그 이름, kind=FAIL|panic)",
		cols: []string{"at", "tool", "sub", "pid", "kind", "code", "cwd", "msg"}},
	{name: "closes", doc: "쓸기 기록 hc-sweep.log의 닫음·남김·실패·쥔 프로세스 줄(cmd/hc-sweep terminals.go 「<결과>: <줄>」)",
		cols: []string{"kind", "msg"}},
	{name: "prs", doc: "대기열 감시 기록 hc-fill watch.log의 「PR #<n> 열음|닫음|착지 <레인> — …」 줄(cmd/hc-fill pr.go·pr2.go·prland.go)",
		cols: []string{"num", "act", "lane", "msg"}},
	{name: "runs", doc: "실행 기록(작업·감사·읽기) — 이 레인은 표만, 채우기는 ht-history-runs",
		cols: []string{"at", "machine", "addr", "lane", "role", "model", "effort", "cwd", "transcript"}},
	{name: "gaps", doc: "빠진 구간 — hc-lane logs 「(잘림 — 앞 n바이트 건너뜀)」 한 줄, next는 그 뒤 첫 줄(없으면 빈 값)",
		cols: []string{"file", "skipped", "next"}},
	{name: "raw", doc: "원본 줄(hc-lane logs의 모든 줄 — 모르는 파일 포함). at = 줄 머리 시각(못 읽으면 넣은 때), history_raw_days 넘으면 지움",
		cols: []string{"file", "line", "at"}},
}

// stageCols: 받는 표 hc_stage의 값 칸 수(가장 긴 표)
func stageCols() int {
	n := 0
	for _, t := range tables {
		n = max(n, len(t.cols))
	}
	return n
}

func findTable(name string) (table, bool) {
	for _, t := range tables {
		if t.name == name {
			return t, true
		}
	}
	return table{}, false
}

// ddl: 표·찾아보기·보기를 만드는 글(있으면 그대로, 보기는 늘 새로 — 판이 바뀌어도 같은 글)
func ddl() string {
	var b strings.Builder
	for _, t := range tables {
		fmt.Fprintf(&b, "CREATE TABLE IF NOT EXISTS %s(k TEXT PRIMARY KEY, src TEXT NOT NULL, seen INTEGER NOT NULL", t.name)
		for _, c := range t.cols {
			if t.name == "raw" && c == "at" {
				b.WriteString(", at INTEGER NOT NULL")
				continue
			}
			fmt.Fprintf(&b, ", %s TEXT NOT NULL DEFAULT ''", c)
		}
		b.WriteString(");\n")
	}
	for _, ix := range []string{"events(lane)", "events(sha)", "events(state)", "merges(lane)", "audits(lane)", "queue(name)",
		"lanes(name)", "prs(lane)", "raw(at)", "ops(kind)"} {
		name := "ix_" + strings.NewReplacer("(", "_", ")", "").Replace(ix)
		fmt.Fprintf(&b, "CREATE INDEX IF NOT EXISTS %s ON %s;\n", name, ix)
	}
	b.WriteString(defectsDDL) // 결함 장부 — 모은 줄이 아니라 판정한 줄이라 tables(k·src·seen 꼴) 밖(defects.go)
	b.WriteString("DROP VIEW IF EXISTS provenance;\n" + provenanceView + ";\n")
	return b.String()
}

// provenanceView: 착지 한 번 = 한 줄(레인·커밋 앞 8자). 착지는 레인 사건 「착지」(운영 사건·「이미 … 에 있음」 정리 빼고 — opsstate.LandedEvents와 같은 셈).
// 이어 붙이는 것은 모두 레인 이름으로(감사·반송은 그 착지 앞의 것): 지휘 = 대기열 12칸(지금 판) → 레인 기록 3칸 → 사건 지휘 칸,
// 작업 기계 = 그 착지 앞 마지막 「완료」 사건의 기계, 병합 = 후보 SHA가 같은 병합기 「착지」 일지 줄, 배포 = 범용 커밋 12자가 같은 배포 줄
const provenanceView = `CREATE VIEW provenance AS
WITH land AS (
  SELECT lane, substr(sha,1,8) AS s8, max(sha) AS sha, min(time) AS landed_at, machine AS land_machine, repo
  FROM events
  WHERE state='착지' AND x_kind='lane' AND lane NOT IN ('','-') AND length(sha)>=7 AND sha<>'-'
    AND NOT (msg LIKE '%이미 %' AND msg LIKE '% 에 있음%')
  GROUP BY lane, s8)
SELECT l.sha, l.lane, l.landed_at, l.land_machine, l.repo,
  (SELECT q.project FROM queue q WHERE q.name=l.lane ORDER BY q.seen DESC, q.added DESC LIMIT 1) AS project,
  coalesce(
    (SELECT q.owner FROM queue q WHERE q.name=l.lane AND q.owner NOT IN ('','-') ORDER BY q.seen DESC, q.added DESC LIMIT 1),
    (SELECT n.owner FROM lanes n WHERE n.name=l.lane AND n.owner NOT IN ('','-') ORDER BY n.rowid DESC LIMIT 1),
    (SELECT e.owner FROM events e WHERE e.lane=l.lane AND e.owner NOT IN ('','-') ORDER BY e.time DESC LIMIT 1)) AS owner,
  (SELECT e.machine FROM events e WHERE e.lane=l.lane AND e.state='완료' AND e.time<=l.landed_at ORDER BY e.time DESC LIMIT 1) AS work_machine,
  (SELECT e.term FROM events e WHERE e.lane=l.lane AND e.state='완료' AND e.time<=l.landed_at ORDER BY e.time DESC LIMIT 1) AS work_term,
  (SELECT count(DISTINCT a.aid) FROM audits a WHERE a.lane=l.lane) AS audit_rounds,
  (SELECT a.verdict FROM audits a WHERE a.lane=l.lane AND a.verdict NOT IN ('','-')
     ORDER BY CAST(a.round AS INTEGER) DESC, a.seen DESC LIMIT 1) AS audit_verdict,
  (SELECT a.x_hml FROM audits a WHERE a.lane=l.lane AND a.x_hml<>'' ORDER BY CAST(a.round AS INTEGER) DESC, a.seen DESC LIMIT 1) AS audit_hml,
  (SELECT a.machine FROM audits a WHERE a.lane=l.lane ORDER BY CAST(a.round AS INTEGER) DESC, a.seen DESC LIMIT 1) AS audit_machine,
  m.src AS merger_machine, m.queue AS merge_queue, m.clone AS merger_clone, m.why AS merge_why, m.x_path AS verify_path,
  m.x_vmach AS verify_machine, m.submitted AS submitted_at, m.land_end AS merged_at,
  (SELECT count(*) FROM merges b WHERE b.lane=l.lane AND b.result='돌려보냄' AND b.at<=l.landed_at) AS bounces,
  (SELECT group_concat(b.why, ' | ') FROM merges b WHERE b.lane=l.lane AND b.result='돌려보냄' AND b.at<=l.landed_at) AS bounce_why,
  (SELECT group_concat(DISTINCT p.num) FROM prs p WHERE p.lane=l.lane) AS prs,
  (SELECT d.at || ' ' || d.results FROM deploys d WHERE length(d.c12)>=7 AND (l.sha LIKE d.c12 || '%' OR d.c12 LIKE l.sha || '%')
     ORDER BY d.rowid LIMIT 1) AS deploy
FROM land l
LEFT JOIN merges m ON m.rowid = (SELECT m2.rowid FROM merges m2 WHERE m2.lane=l.lane AND m2.result='착지'
  AND length(m2.cand)>=7 AND (m2.cand LIKE l.sha || '%' OR l.sha LIKE m2.cand || '%') ORDER BY m2.at LIMIT 1)`
