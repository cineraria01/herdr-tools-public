package main

// notes [--dry-run]: 착지한 커밋마다 「누가 작업·감사·병합했나」를 git notes(refs/notes/hc)로 붙여 origin에 올린다(2026-12-03 ht-history-notes —
// 사용자 「사건 DB + 커밋 꼬리말 (추천)」, 꼬리말 대신 노트: 커밋을 안 바꾸니 착지 검사·PR 거울·감사받은 판과 어긋나지 않는다).
// 노트 글은 보기 provenance(+ 실행 기록 runs의 모델·추론)에서 만들고(커밋 하나에 노트 하나 — 그 커밋으로 착지한 레인 전부, notesshare.go), 붙이는 곳은 그 프로젝트의 이 기계 저장소(대기열 설정의 repo 줄 —
// toolcfg.RepoLine). 어디까지 붙였나는 DB 표 notes 한 곳이다.
// 노트는 원격에 없는 이 기계 전용 참조 refs/notes/hc-local에만 쓰고 push origin refs/notes/hc-local:refs/notes/hc로 올린다 — 같은 저장소의
// 다른 fetch(노트 받기 설정 +refs/notes/*:refs/notes/*)는 원격에 있는 이름만 쓰니 hc-local을 덮지 못한다(감사 atpflc3 M-1 — 같은 문제의
// 세 번째라 확인을 덧대지 않고 지휘 결정으로 구조를 바꿈). 붙이기 전에 원격 노트를 받아 hc-local에 합쳐(-s theirs) 원격에만 있는 다른 노트도
// 「달라서 남김」으로 가린다(감사 atpfmy1 M-1 — git 쪽은 notesgit.go). 건드리는 참조는 이 기계 저장소의 refs/notes/hc-local·refs/notes/hc-remote,
// 커밋 받기의 원격 추적 참조(가지만 받는 명시 refspec, --refmap=), origin의 refs/notes/hc뿐이다. 보는 법은 docs/hc-history/notes.md

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/oplog"
	"herdr-tools/internal/toolcfg"
)

// notesDDL: 어디까지 붙였나 — 커밋 하나에 한 줄(full = 전체 sha, norepo만 사건의 sha). state: noted(이 기계 저장소에 노트 있음, 올리기 남음)·
// pushed(올림)·differ(남의 다른 노트가 있어 덮지 않음)·norepo(이 기계 저장소를 모름). lanes: 그 판정이 본 레인(쉼표) — noted·pushed 커밋에
// lanes에 없는 착지가 생기면 그 커밋을 다시 본다(감사 atpfr50 M-1, 이 칸 전 판의 표는 notesLanes가 칸을 더한다). differ·norepo는 부를 때마다
// 조용히 다시 본다 — 세고 알리는 것은 그 상태로 처음 들 때만(notesshare.go). 커밋을 못 찾거나 붙이기가 실패한 착지는 줄이 없어 다음 부름에 다시 본다
const notesDDL = `CREATE TABLE IF NOT EXISTS notes(full TEXT PRIMARY KEY, project TEXT NOT NULL, state TEXT NOT NULL, at INTEGER NOT NULL, lanes TEXT NOT NULL DEFAULT '');`

const (
	noteNoted  = "noted"
	notePushed = "pushed"
	noteDiffer = "differ"
	noteRef    = "refs/notes/hc"       // origin의 노트 참조(보는 쪽이 받는 이름)
	noteLocal  = "refs/notes/hc-local" // 이 기계 전용 — 원격에 같은 이름이 없어 어떤 받기도 덮지 않는다
	localOpt   = "--ref=hc-local"
)

// notesSelect: 노트에 쓰는 칸(FROM 앞까지 — prev는 notesWork가 잇는다). sha는 사건이 적은 글자 그대로(직접 착지는 8자)라 notes.full과
// 앞자리로 맞춘다. repo는 사건의 저장소 칸(프로젝트가 빈 착지에 쓴다)
const notesSelect = `SELECT p.sha, p.lane, p.landed_at, p.project, p.repo, p.owner, p.work_machine, p.audit_rounds, p.audit_verdict, p.audit_hml,
  p.merger_machine, p.verify_path, p.verify_machine, p.bounces, p.bounce_why, p.prs,
  (SELECT r.model FROM runs r WHERE r.lane=p.lane AND r.role='작업' AND r.model<>'' ORDER BY r.at DESC, r.rowid DESC LIMIT 1) AS model,
  (SELECT r.effort FROM runs r WHERE r.lane=p.lane AND r.role='작업' AND r.effort<>'' ORDER BY r.at DESC, r.rowid DESC LIMIT 1) AS effort`

type noteCount struct{ added, replaced, same, differ, nocommit, norepo, wait, failed, lost, pushed, pushFail int }

func (c noteCount) String() string {
	return fmt.Sprintf("노트: 붙임 %d · 바꿔 붙임 %d · 같아서 건너뜀 %d · 달라서 남김 %d · 커밋 없음 %d · 저장소 모름 %d · 상태 기다림 %d · 붙이기 실패 %d · "+
		"사라져 다시 %d · 올림 %d · 올리기 실패 %d", c.added, c.replaced, c.same, c.differ, c.nocommit, c.norepo, c.wait, c.failed, c.lost, c.pushed, c.pushFail)
}

// notesCmd: 종료 0 됨(경고가 있어도 — 못 한 것은 다음 부름에) · 1 DB·설정·이 기계 이름을 모름 · 2 인자
func notesCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	dry := false
	for _, x := range a {
		if x != "--dry-run" {
			return argErr(errw, "notes: 모르는 인자 %q", x)
		}
		dry = true
	}
	os.Setenv("GIT_TERMINAL_PROMPT", "0") // 올리기·받기가 묻는 창으로 멈추지 않게(herdr-sync와 같음)
	fail := func(err error) int { fmt.Fprintf(errw, "%s notes: %v\n", me, err); return 1 }
	db, err := needDB()
	if err != nil {
		return fail(err)
	}
	here, err := hereName()
	if err != nil {
		return fail(err)
	}
	have, err := notesTable(db)
	if err != nil {
		return fail(err)
	}
	if !have && !dry {
		if _, err := sqlRun(nil, db, nil, []byte(notesDDL)); err != nil {
			return fail(err)
		}
		have = true
	}
	lanes, err := notesLanes(db, have, dry)
	if err != nil {
		return fail(err)
	}
	var c noteCount
	if have {
		if err := reconcileNoted(db, here, &c, out, dry); err != nil {
			return fail(err)
		}
	}
	todo, pend, wait, seen, err := notesWork(db, here, have, lanes)
	if err != nil {
		return fail(err)
	}
	c.wait = len(wait)
	for _, r := range wait {
		if dry {
			fmt.Fprintf(out, "기다림 %s %s — 착지 뒤 상태 표(대기열·감사)를 아직 안 쌓았다(ingest --state)\n", short(str(r, "sha")), str(r, "lane"))
		}
	}
	// 기다림에 끝이 없으니 상태 쌓기가 한 시간(30분 바퀴 둘) 넘게 멈췄으면 조용히 기다리지 않는다(감사 atpfkde L-5)
	if age := time.Now().Unix() - seen; len(wait) > 0 && age > 3600 && !dry {
		since := fmt.Sprintf("%d분째 안 쌓았다", age/60)
		if seen == 0 { // 대기열 표가 빔(감사 atpflc3 L-7 — 분 수가 수천만으로 나왔다)
			since = "쌓은 적 없다(대기열 표가 빔)"
		}
		warn(out, fmt.Sprintf("상태 표를 %s — 착지 %d개가 기다린다: ingest --state가 notes보다 먼저 도는지 본다", since, len(wait)))
	}
	for _, p := range notesProjects(todo, pend) {
		rows := todo[p]
		repo, err := repoFor(p, here)
		if err != nil {
			return fail(err)
		}
		if repo == "" {
			marks := noRepo(p, here, rows, &c, out)
			if !dry {
				if err := notesMark(db, p, marks); err != nil {
					return fail(err)
				}
			}
			continue
		}
		if dry {
			for _, r := range rows {
				what := "붙일 것"
				if pv := str(r, "prev"); pv != "" {
					what = "다시 볼 것(" + pv + ")"
				}
				fmt.Fprintf(out, "%s %s %s %s → %s\n", what, short(str(r, "sha")), str(r, "lane"), p, repo)
			}
			if pend[p] {
				fmt.Fprintf(out, "올릴 것 %s → %s\n", p, repo)
			}
			continue
		}
		// 쓰기 전에 받는다 — 원격에만 있는 다른 노트를 붙이기 전에 보아 「달라서 남김」으로 가린다(감사 atpfmy1 M-1)
		if rows != nil {
			lost, err := pullNotes(repo)
			if err != nil { // 출력 한 줄만 — 올리기가 다시 받아 합치고, 거기서도 실패하면 그 warn 한 줄이 남는다
				fmt.Fprintf(out, "원격 노트를 못 받음 %s(%s) — 그대로 붙이고 올릴 때 다시 합친다: %v\n", p, repo, err)
			}
			if err := keepRemote(db, repo, lost, &c, out); err != nil {
				return fail(err)
			}
		}
		marks := attachAll(repo, rows, &c, out)
		if err := notesMark(db, p, marks); err != nil {
			return fail(err)
		}
		if !pend[p] && !hasNoted(marks) {
			continue
		}
		lost, err := pushNotes(repo)
		if kerr := keepRemote(db, repo, lost, &c, out); kerr != nil {
			return fail(kerr)
		}
		if err != nil {
			c.pushFail++
			warn(out, fmt.Sprintf("올리기 실패 %s(%s) — 다음 부름에 다시: %v", p, repo, err))
			continue
		}
		c.pushed++
		if err := settlePushed(db, repo, p, out); err != nil {
			return fail(err)
		}
	}
	if dry {
		fmt.Fprintln(out, "(--dry-run — 노트·올리기·DB 쓰기 없음)")
		return 0
	}
	fmt.Fprintln(out, c)
	return 0
}

// hereName: 이 기계 이름 — hc-lane fillLocal과 같은 길(toolcfg.Here: 설정 local 줄이 hc machine ls의 원격이 아니면 그 이름, 아니면 HC_LANE_MACHINE·Tailscale)
func hereName() (string, error) {
	l, err := toolcfg.LocalLine(toolcfg.Dir())
	if err != nil {
		return "", err
	}
	var rem []string
	var rerr error
	if l != "" {
		conn, off, err := machines()
		rem, rerr = append(conn, off...), err
	}
	if m := toolcfg.Here(l, rem, rerr, toolcfg.TailscaleSelf); m != "" {
		return m, nil
	}
	return "", errors.New("이 기계 이름을 모른다 — 설정 hc-fill.tsv local 줄·HC_LANE_MACHINE·Tailscale 이름이 다 없다")
}

// repoFor: 프로젝트의 이 기계 저장소(없으면 빈 값). 프로젝트 이름은 꼴을 본 뒤에만 SQL 글·설정 읽기에 든다
func repoFor(p, here string) (string, error) {
	if !laneArgRe.MatchString(p) {
		return "", nil
	}
	return toolcfg.RepoLine(toolcfg.Dir(), p, here)
}

func notesTable(db string) (bool, error) {
	o, err := sqlRun([]string{"-readonly"}, db, []string{"SELECT count(*) FROM sqlite_master WHERE type='table' AND name='notes';"}, nil)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(o)) == "1", nil
}

// notesWork: 볼 커밋의 착지(프로젝트별, prev = 그 커밋의 표 상태), 올리기가 남은 프로젝트, 상태 표를 기다리는 착지.
// 커밋(sha 앞 8자)마다 모아 판정한다 — 착지 하나라도 「덮임」(그 커밋이 noted·pushed이고 lanes에 그 레인이 있음)이 아니면 그 커밋의 착지 전부를
// 고른다(늦게 든 레인도 묶음에 든다 — 감사 atpfr50 M-1). 프로젝트·감사는 ingest --state(상태 표)로, 착지는 ingest(로그)로 따로 들어온다 —
// 마지막 상태 쌓기(대기열 seen의 가장 큰 값 — 쌓을 때마다 지금 판의 seen이 새로 된다)가 착지 시각보다 앞이면 감사 전 판일 수 있어 기다린다
// (감사 atpfj2p M-2: 감사 전 판으로 Audit: none을 박았다). 한 커밋의 착지 하나라도 기다리면 그 커밋이 다 기다린다 — 반쪽만 붙이지 않는다.
// 프로젝트는 커밋마다 하나(같은 커밋 = 같은 저장소 — groupProject)
func notesWork(db, here string, have, lanes bool) (todo map[string][]map[string]any, pend map[string]bool, wait []map[string]any, seen int64, err error) {
	q := notesSelect + ", '' AS prev, 0 AS covered FROM provenance p"
	if have {
		m := "(n.full LIKE p.sha || '%' OR p.sha LIKE n.full || '%')"
		cov := "0" // 담은 레인 칸이 없는 옛 표(--dry-run) — 다 다시 본다
		if lanes {
			cov = fmt.Sprintf("EXISTS (SELECT 1 FROM notes n WHERE %s AND n.state IN ('%s','%s') AND instr(',' || n.lanes || ',', ',' || p.lane || ',') > 0)",
				m, noteNoted, notePushed)
		}
		q = fmt.Sprintf("%s, (SELECT n.state FROM notes n WHERE %s ORDER BY n.state LIMIT 1) AS prev, %s AS covered FROM provenance p", notesSelect, m, cov)
	}
	rows, err := sqlJSON(db, q+" ORDER BY p.landed_at, p.sha;")
	if err != nil {
		return nil, nil, nil, 0, err
	}
	st, err := sqlJSON(db, "SELECT coalesce(max(CAST(seen AS INTEGER)), 0) AS s FROM queue;")
	if err != nil {
		return nil, nil, nil, 0, err
	}
	seen = int64(num(st[0], "s"))
	var order []string
	commits := map[string][]map[string]any{}
	for _, r := range rows {
		// 커밋 앞 8자 + 저장소(사건 저장소 칸, 없으면 대기열 프로젝트) — 다른 저장소의 커밋이 앞 8자만 같으면 가른다
		k := short8(str(r, "sha")) + "\t" + str(r, "repo")
		if val(r, "repo") == "unknown" {
			k = short8(str(r, "sha")) + "\t" + str(r, "project")
		}
		if commits[k] == nil {
			order = append(order, k)
		}
		commits[k] = append(commits[k], r)
	}
	todo = map[string][]map[string]any{}
	var idx *repoIndex
	for _, k := range order {
		g := commits[k]
		if !slices.ContainsFunc(g, func(r map[string]any) bool { return num(r, "covered") == 0 }) {
			continue
		}
		if slices.ContainsFunc(g, func(r map[string]any) bool {
			t, ok := parseTime(str(r, "landed_at"))
			return ok && t.Unix() >= seen
		}) {
			wait = append(wait, g...)
			continue
		}
		p, err := groupProject(db, here, g, &idx)
		if err != nil {
			return nil, nil, nil, 0, err
		}
		for _, r := range g {
			r["project"] = p
		}
		todo[p] = append(todo[p], g...)
	}
	pend = map[string]bool{}
	if have {
		ps, err := sqlJSON(db, fmt.Sprintf("SELECT DISTINCT project FROM notes WHERE state='%s';", noteNoted))
		if err != nil {
			return nil, nil, nil, 0, err
		}
		for _, r := range ps {
			pend[str(r, "project")] = true
		}
	}
	return todo, pend, wait, seen, nil
}

// reconcileNoted: 올리기 전에 — 올리기가 남은(noted) 노트가 이 기계 refs/notes/hc-local에 아직 있는지 맞춘다. hc-local은 받기가 덮지 못하니
// 사라지는 것은 참조가 통째로 지워진 장면(사람의 update-ref -d·노트 지우기, 노트 받기 와일드카드 설정과 함께 쓴 fetch --prune·fetch.prune=true —
// 감사 atpfmy1 L-8)뿐이다. 사라졌으면 줄을 지워 이번 부름의 대상으로 되돌려
// 다시 붙인 뒤 올린다(감사 atpfkde L-4). --dry-run은 같은 길로 「붙일 것」만 보인다(감사 atpflc3 L-7). 이 기계 저장소를 모르는 프로젝트는 그대로 둔다
func reconcileNoted(db, here string, c *noteCount, out io.Writer, dry bool) error {
	rows, err := sqlJSON(db, fmt.Sprintf("SELECT full, project FROM notes WHERE state='%s' ORDER BY project, full;", noteNoted))
	if err != nil || len(rows) == 0 {
		return err
	}
	var b strings.Builder
	b.WriteString("BEGIN;\n")
	for _, r := range rows {
		full, p := str(r, "full"), str(r, "project")
		repo, err := repoFor(p, here)
		if err != nil {
			return err
		}
		if repo == "" || !gitx.ObjID(full) {
			continue
		}
		var e bytes.Buffer
		if _, rc := gitx.Out(repo, &e, "notes", localOpt, "show", full); rc == 0 {
			continue
		} else if rc != 1 { // 「노트 없음」은 종료 1뿐 — 그 밖(저장소 없음·잠금·손상, 128)은 못 본 것이라 지우지 않고 다음 부름에 다시(ht-audit-fix-1212 P8)
			fmt.Fprintf(out, "노트를 못 봄 %s(%s) — 다음 부름에 다시 맞춘다: 종료 %d %s\n", short(full), repo, rc, oneLine(e.String()))
			continue
		}
		if dry {
			fmt.Fprintf(out, "붙일 것 %s — 이 기계 노트가 사라져 다시(%s)\n", short(full), repo)
			continue
		}
		c.lost++
		warn(out, fmt.Sprintf("노트가 사라짐 %s(%s) — 올리기 전에 이 기계 노트가 없어졌다: 다시 붙인다", short(full), repo))
		fmt.Fprintf(&b, "DELETE FROM notes WHERE full='%s';\n", full)
	}
	if dry {
		return nil
	}
	b.WriteString("COMMIT;\n")
	_, err = sqlRun(nil, db, nil, []byte(b.String()))
	return err
}

// settlePushed: 올리기에 성공한 뒤 — 원격 refs/notes/hc가 이 기계 hc-local과 같은 값(= hc-local을 합친 결과)이고 그 노트가 hc-local에 있을 때만
// pushed로 적는다. 원격이 그새 움직였으면(다른 쪽이 올림) noted로 두고 다음 부름이 다시 합쳐 올린다
func settlePushed(db, repo, p string, out io.Writer) error {
	remote, st := gitx.LsRemote(repo, "origin", nil, noteRef)
	local, rc := gitx.Out(repo, nil, "rev-parse", "-q", "--verify", noteLocal)
	if st != gitx.Yes || rc != 0 || remote[noteRef] != local {
		fmt.Fprintf(out, "올린 뒤 원격 노트가 이 기계 값과 다르다(%s) — 다음 부름에 다시 맞춘다\n", repo)
		return nil
	}
	rows, err := sqlJSON(db, fmt.Sprintf("SELECT full FROM notes WHERE project='%s' AND state='%s';", p, noteNoted))
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("BEGIN;\n")
	for _, r := range rows {
		full := str(r, "full")
		if !gitx.ObjID(full) {
			continue
		}
		if _, rc := gitx.Out(repo, nil, "notes", localOpt, "show", full); rc == 0 {
			fmt.Fprintf(&b, "UPDATE notes SET state='%s', at=%d WHERE full='%s';\n", notePushed, time.Now().Unix(), full)
		}
	}
	b.WriteString("COMMIT;\n")
	_, err = sqlRun(nil, db, nil, []byte(b.String()))
	return err
}

func sqlJSON(db, q string) ([]map[string]any, error) {
	o, err := sqlRun([]string{"-readonly", "-json"}, db, []string{q}, nil)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if s := strings.TrimSpace(string(o)); s != "" {
		if err := json.Unmarshal([]byte(s), &rows); err != nil {
			return nil, fmt.Errorf("sqlite3 출력을 못 읽음: %w", err)
		}
	}
	return rows, nil
}

func notesProjects(todo map[string][]map[string]any, pend map[string]bool) []string {
	var ps []string
	for p := range todo {
		ps = append(ps, p)
	}
	for p := range pend {
		if _, ok := todo[p]; !ok {
			ps = append(ps, p)
		}
	}
	sort.Strings(ps)
	return ps
}

// noteMark: 커밋 하나의 판정 — 그 판정이 본 레인(lanes)과 함께
type noteMark struct {
	full, state string
	lanes       []string
}

func hasNoted(ms []noteMark) bool {
	for _, m := range ms {
		if m.state == noteNoted {
			return true
		}
	}
	return false
}

// resolve: 그 저장소에서 커밋 전체 sha(16진 7자 이상만 — 꼴이 아니면 빈 값). 없으면 빈 값
func resolve(repo, sha string) string {
	if !shaArgRe.MatchString(sha) {
		return ""
	}
	full, rc := gitx.Out(repo, nil, "rev-parse", "-q", "--verify", sha+"^{commit}")
	if rc != 0 || !gitx.ObjID(full) {
		return ""
	}
	return full
}

// notesMark: 판정을 표에(값은 16진 sha·꼴을 본 프로젝트·꼴을 본 레인 이름·정한 상태 글·정수뿐). 상태나 본 레인이 바뀔 때만 고친다(at = 바꾼 때).
// 커밋을 찾은 줄은 그 커밋의 앞자리인 norepo 줄(사건 sha 열쇠)을 지운다
func notesMark(db, p string, ms []noteMark) error {
	if len(ms) == 0 {
		return nil
	}
	if !laneArgRe.MatchString(p) {
		p = ""
	}
	now := time.Now().Unix()
	var b strings.Builder
	b.WriteString("BEGIN;\n")
	for _, m := range ms {
		ls := slices.DeleteFunc(slices.Clone(m.lanes), func(l string) bool { return !laneArgRe.MatchString(l) })
		fmt.Fprintf(&b, "INSERT INTO notes(full, project, state, at, lanes) VALUES('%s', '%s', '%s', %d, '%s') ON CONFLICT(full) DO UPDATE SET "+
			"state=excluded.state, project=excluded.project, at=excluded.at, lanes=excluded.lanes WHERE notes.state<>excluded.state OR notes.lanes<>excluded.lanes;\n",
			m.full, p, m.state, now, strings.Join(ls, ","))
		if m.state != noteNoRepo {
			fmt.Fprintf(&b, "DELETE FROM notes WHERE state='%s' AND full<>'%s' AND '%s' LIKE full || '%%';\n", noteNoRepo, m.full, m.full)
		}
	}
	b.WriteString("COMMIT;\n")
	_, err := sqlRun(nil, db, nil, []byte(b.String()))
	return err
}

// keepRemote: 합치기에서 원격 쪽을 남긴 커밋 — warn 한 줄씩, 올리기가 남았던 줄은 differ(다음 부름부터 조용히 다시 본다 — attachOne)
func keepRemote(db, repo string, lost []string, c *noteCount, out io.Writer) error {
	if len(lost) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("BEGIN;\n")
	for _, full := range lost {
		c.differ++
		warn(out, fmt.Sprintf("원격에 다른 노트가 있어 원격 쪽을 남김 — 이 기계 노트는 덮지 않고 버림: %s(%s)", short(full), repo))
		fmt.Fprintf(&b, "UPDATE notes SET state='%s', at=%d WHERE full='%s' AND state='%s';\n", noteDiffer, time.Now().Unix(), full, noteNoted)
	}
	b.WriteString("COMMIT;\n")
	_, err := sqlRun(nil, db, nil, []byte(b.String()))
	return err
}

// warn: 출력 한 줄 + 운영 기록 warn 한 줄
func warn(out io.Writer, msg string) {
	fmt.Fprintln(out, "경고: "+msg)
	oplog.Log(me, "notes", oplog.Warn, -1, msg)
}

// noteBody: git interpret-trailers가 읽는 「열쇠: 값」 아홉 줄. 모르는 칸은 unknown, 감사가 없으면 Audit: none
func noteBody(r map[string]any) string {
	audit := "none"
	if n := num(r, "audit_rounds"); n > 0 {
		hml := "높음 unknown 중간 unknown 낮음 unknown"
		if h := strings.Split(str(r, "audit_hml"), "."); len(h) == 3 {
			hml = fmt.Sprintf("높음 %s 중간 %s 낮음 %s", h[0], h[1], h[2])
		}
		audit = fmt.Sprintf("%d %s %s", n, val(r, "audit_verdict"), hml)
	}
	verified := "unknown"
	switch str(r, "verify_path") {
	case "미리 검증":
		verified = val(r, "verify_machine") + " (추측)"
	case "직접 검증":
		verified = val(r, "merger_machine") + " (직접)"
	}
	bounced := strconv.Itoa(num(r, "bounces"))
	if why := val(r, "bounce_why"); num(r, "bounces") > 0 && why != "unknown" {
		bounced += " " + why
	}
	pr := "unknown"
	if p := val(r, "prs"); p != "unknown" {
		pr = "#" + strings.ReplaceAll(p, ",", " #")
	}
	return strings.Join([]string{
		"Lane: " + val(r, "lane"),
		"Coord: " + val(r, "owner"),
		"Worked-on: " + val(r, "work_machine") + " " + val(r, "model") + "/" + val(r, "effort"),
		"Audit: " + audit,
		"Merged-by: " + val(r, "merger_machine"),
		"Verified-on: " + verified,
		"Bounced: " + bounced,
		"PR: " + pr,
		"Landed: " + utcText(val(r, "landed_at")),
	}, "\n")
}

// str: 칸 글(null은 빈 값)
func str(r map[string]any, k string) string {
	switch v := r[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatInt(int64(v), 10)
	}
	return ""
}

// val: 노트 값 — 한 줄로(공백 하나씩), 빈 값·「-」은 unknown
func val(r map[string]any, k string) string {
	s := strings.Join(strings.Fields(str(r, k)), " ")
	if s == "" || s == "-" {
		return "unknown"
	}
	return s
}

// parseTime: 사건 시각(RFC3339·-0700 꼴)
func parseTime(s string) (time.Time, bool) {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05-0700"} {
		if t, err := time.Parse(f, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// utcText: 사건 시각을 UTC 「…Z」로. 못 읽으면 그대로
func utcText(s string) string {
	if t, ok := parseTime(s); ok {
		return t.UTC().Format("2006-01-02T15:04:05Z")
	}
	return s
}

func short(s string) string { return s[:min(12, len(s))] }

func short8(s string) string { return s[:min(8, len(s))] }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
