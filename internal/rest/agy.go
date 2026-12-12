package rest

// agy(Antigravity CLI) 쉼 판정 어댑터(ht-group-lead-hardening A-1, docs/hc-sweep/busy-idle.md 「agy」). Claude의 세션 파일·대화 기록 대신
// agy가 남기는 대화 요약 DB(<AgyDir>/conversation_summaries.db — SQLite WAL)로 본다: 그 터미널의 agy 프로세스가 연 presence/<대화 id>.lock·
// conversations/<대화 id>.db로 대화를 찾고, 그 대화와 모든 자손 대화(invoke_subagent — conversation_parents·parent_conversation_id)의
// status·not_fully_idle, 그리고 brain/<대화 id>/.system_generated/tasks/*.log 가운데 살아 있는 프로세스가 쥔 것(배경 명령)으로 가른다.
// 자료가 없거나 읽기가 실패하면 모름(WhyUnread — 곧 풀리는 모름: 닫지 않는 쪽). SQLite는 시스템 sqlite3 CLI를 읽기 전용·짧은 상한으로만

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/holders"
	"herdr-tools/internal/proc"
)

// AgyRel: 집 아래 agy 자료 폴더(agy 자신의 규칙 — 2026-12-09 실측). 다른 기계에서 셸로 찾는 쪽(hc-lane --revive)도 이 값을 쓴다
const AgyRel = ".gemini/antigravity-cli"

// agy 대화 상태(conversation_summaries.status — 2026-12-09 실측)
const (
	agyRunning = "CASCADE_RUN_STATUS_RUNNING"
	agyIdle    = "CASCADE_RUN_STATUS_IDLE"
)

// AgyMax: sqlite3 한 번의 상한(.timeout 1000 — WAL 잠금 기다림 1초, 프로세스 전체는 이 값)
const AgyMax = 5 * time.Second

// HeldBy: 그 프로세스들(pid)이 연 경로 집합(링크를 푼 실제 경로). nil이면 못 읽음(모름)
type HeldBy func(pids []int) map[string]bool

var (
	AgyDir  = filepath.Join(home, AgyRel) // 시험이 바꾼다
	AgyHeld = HeldBy(agyHeldOS)           // 시험이 바꾼다
	agyRef  = regexp.MustCompile(`^(?:presence/([^/]+)\.lock|conversations/([^/]+)\.db)$`)
)

// IsAgy: hc get status.app·hc ls agent 칸이 agy(Antigravity)인가(실측 "antigravity" — 이름이 바뀐 판도 agy가 들면)
func IsAgy(app string) bool {
	a := strings.ToLower(app)
	return strings.Contains(a, "antigravity") || strings.Contains(a, "agy")
}

func agyApp(t map[string]any) bool {
	st, ok := t["status"].(map[string]any)
	return ok && IsAgy(str(st, "app"))
}

// agyOf: agy 터미널 하나의 판정 — 규칙 순서: ① 그 대화가 RUNNING·not_fully_idle ② 자손 대화 가운데 하나라도 그렇다 ③ 살아 있는 프로세스가
// 쥔 배경 명령 로그 → 활동. 활동 증거가 없고 그 대화가 IDLE·not_fully_idle 0이면 쉼(Last = 대화 요약·대화 DB·배경 로그의 가장 늦은 시각).
// 그 밖(폴더·DB·대화 id·sqlite3 없음, 읽기 실패, 스키마 다름, 모르는 상태)은 모름
func agyOf(t map[string]any, ps PS, held Held) Verdict {
	pid, _ := t["pid"].(float64)
	if pid <= 0 {
		return Verdict{Sig: "agy 터미널 pid " + WhyUnread}
	}
	if _, err := os.Stat(filepath.Join(AgyDir, "conversation_summaries.db")); err != nil {
		return Verdict{Sig: "agy 대화 요약 DB " + WhyUnread}
	}
	pids, err := subtree(int(pid), ps)
	if err != nil {
		return Verdict{Sig: err.Error()}
	}
	open := AgyHeld(pids)
	if open == nil {
		return Verdict{Sig: "agy가 연 파일 " + WhyUnread}
	}
	ids := agyConvs(open)
	if len(ids) == 0 {
		return Verdict{Sig: "agy 대화 id " + WhyUnread + "(그 터미널 프로세스가 연 presence·conversations 파일 없음)"}
	}
	rows, err := AgyQuery(agyTreeSQL(ids))
	if err != nil {
		return Verdict{Sid: ids[0], Sig: "agy 대화 요약 " + WhyUnread + "(" + err.Error() + ")"}
	}
	return agyJudge(ids[0], rows, held)
}

// agyJudge: agyTreeSQL의 줄(id·최소 깊이·최대 깊이·status·not_fully_idle·killed·last_modified_time)로 판정. 씨앗(그 터미널이 연 대화) 가운데
// 다른 씨앗의 자손이 아닌 것(최대 깊이 0)이 본인 대화, 나머지는 자손
func agyJudge(sid string, rows [][]string, held Held) Verdict {
	v := Verdict{Sid: sid}
	var busy []string
	unknown, kids, own := "", 0, 0
	var all []string
	for _, r := range rows {
		if len(r) != 7 {
			return Verdict{Sid: sid, Sig: "agy 대화 요약 " + WhyUnread + "(칸 수 다름 — 스키마가 바뀌었나)"}
		}
		id, status, nfi := r[0], r[3], r[4] == "1"
		all = append(all, id)
		v.Last = max(v.Last, agyMs(r[6]))
		for _, f := range []string{id + ".db", id + ".db-wal"} { // WAL은 체크포인트 전까지 -wal만 바뀐다(감사 L6)
			if fi, err := os.Stat(filepath.Join(AgyDir, "conversations", f)); err == nil {
				v.Last = max(v.Last, msOf(fi))
			}
		}
		if r[1] == "0" && r[2] == "0" { // 본인 대화 — 진행 중과 배경(타이머) 둘 다 까닭에(멈춤 감지가 배경을 가른다 — AgyBackground)
			own++
			switch {
			case status == "-":
				unknown = "agy 대화 요약에 그 대화(" + id + ") 없음 — " + WhyUnread
			case status == agyRunning:
				busy = append(busy, AgyWhyRun)
			case status != agyIdle && !nfi:
				unknown = "agy 대화 상태 " + WhyUnread + "(" + status + ")" // 곧 풀리는 모름(Passing — 감사 M3)
			}
			if nfi {
				busy = append(busy, AgyWhyBg)
			}
			continue
		}
		if r[5] != "1" && (status == agyRunning || nfi) {
			kids++
		}
	}
	if own == 0 {
		return Verdict{Sid: sid, Sig: "agy 대화 요약 " + WhyUnread + "(본인 대화를 못 가름 — 씨앗끼리 고리)"}
	}
	if kids > 0 {
		busy = append(busy, fmt.Sprintf(agyWhyKids+"%d개 도는 중", kids))
	}
	// 배경 명령은 활동이 이미 보여도 센다(멈춤 감지가 「진행 중」만인지 배경이 있는지 가른다). 쥔 것을 못 읽어도 활동이면 활동
	n, err := agyTasks(all, func(m float64) { v.Last = max(v.Last, m) }, held)
	switch {
	case n > 0:
		busy = append(busy, fmt.Sprintf(agyWhyTasks+"%d개 도는 중", n))
	case len(busy) > 0:
	case errors.Is(err, errHeld):
		return Verdict{Sid: sid, Sig: err.Error()}
	case err != nil:
		return Verdict{Sid: sid, Sig: agyWhyTasks + WhyUnread}
	}
	switch {
	case len(busy) > 0:
		v.State, v.Sig = Busy, strings.Join(busy, " · ")
	case unknown != "":
		return Verdict{Sid: sid, Sig: unknown}
	default:
		v.State = Quiet
	}
	return v
}

// agy 활동 까닭(agyJudge가 짓고 AgyBackground가 같은 글로 가른다 — 까닭 글을 고쳐도 갈래가 따라간다)
const (
	AgyWhyRun   = "agy 대화 진행 중"
	AgyWhyBg    = "agy 배경 작업·타이머 진행 중"
	agyWhyKids  = "agy 하위 에이전트 "
	agyWhyTasks = "agy 배경 명령 "
)

// AgyBackground: agy 판정에 주 대화 진행 밖의 일(배경 작업·타이머, 하위 에이전트, 배경 명령)이 보이는가 — 멈춤 감지(hc-fill hang)가
// 「도는 일이 있어 화면이 그대로인 것」을 멈춤으로 치지 않게. 다른 기계 답(Parse)도 같은 글이라 그대로 가른다
func AgyBackground(v Verdict) bool {
	return v.State == Busy && (strings.Contains(v.Sig, AgyWhyBg) || strings.Contains(v.Sig, agyWhyKids) || strings.Contains(v.Sig, agyWhyTasks))
}

// agyTasks: 그 대화들의 brain/<id>/.system_generated/tasks/*.log 가운데 살아 있는 프로세스가 쥔 것의 수(Claude 배경 작업과 같은 쥠 검사 —
// 후보가 있을 때만 held 한 번). 수정 시각은 쥠과 상관없이 see로
func agyTasks(ids []string, see func(float64), held Held) (int, error) {
	var cands []string
	for _, id := range ids {
		dir := filepath.Join(AgyDir, "brain", id, ".system_generated", "tasks")
		fis, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		for _, x := range fis {
			if !x.Type().IsRegular() || !strings.HasSuffix(x.Name(), ".log") {
				continue
			}
			if fi, err := x.Info(); err == nil {
				see(msOf(fi))
				cands = append(cands, filepath.Join(dir, x.Name()))
			}
		}
	}
	return bgHeld(cands, held)
}

// agyConvs: 연 경로 가운데 <AgyDir>(또는 링크를 푼 실제 경로) 아래 presence/<id>.lock·conversations/<id>.db의 대화 id(정렬·한 번씩)
func agyConvs(open map[string]bool) []string {
	roots := []string{filepath.Clean(AgyDir)}
	if real, err := filepath.EvalSymlinks(AgyDir); err == nil && real != roots[0] {
		roots = append(roots, real)
	}
	seen := map[string]bool{}
	var ids []string
	for p := range open {
		for _, r := range roots {
			rel, ok := strings.CutPrefix(p, r+"/")
			if !ok {
				continue
			}
			if m := agyRef.FindStringSubmatch(rel); m != nil {
				if id := m[1] + m[2]; sidRe.MatchString(id) && !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
	}
	slices.Sort(ids)
	return ids
}

// agyTreeSQL: 씨앗 대화와 모든 자손(conversation_parents·parent_conversation_id 두 길, 깊이 32까지)의 요약. ids는 sidRe를 지난 글자뿐(따옴표 없음)
func agyTreeSQL(ids []string) string {
	seed := make([]string, len(ids))
	for i, id := range ids {
		seed[i] = "('" + id + "')"
	}
	return `WITH RECURSIVE seed(id) AS (VALUES ` + strings.Join(seed, ",") + `),
edge(child, parent) AS (
  SELECT conversation_id, parent_conversation_id FROM conversation_summaries WHERE coalesce(parent_conversation_id, '') != ''
  UNION SELECT conversation_id, parent_id FROM conversation_parents),
tree(id, depth) AS (SELECT id, 0 FROM seed UNION SELECT e.child, t.depth + 1 FROM tree t JOIN edge e ON e.parent = t.id WHERE t.depth < 32)
SELECT t.id, min(t.depth), max(t.depth), coalesce(s.status, '-'), coalesce(s.not_fully_idle, 0), coalesce(s.killed, 0),
  coalesce(s.last_modified_time, '')
FROM tree t LEFT JOIN conversation_summaries s ON s.conversation_id = t.id GROUP BY t.id ORDER BY t.id;`
}

// AgyTopSQL: 작업 폴더(실제 경로 — 여럿이면 어느 것이든)를 workspace_uris에 담은 최상위(nesting_depth 0) 대화를 새것부터(id·workspace_uris·
// last_modified_time — 셋째 칸은 AgySince가 본다).
// 경로는 SQL 글(따옴표 겹침)로 넣는다. 앞·뒤 경계(agyBounded와 같은 두 목록)도 SQL 안에서 한 자리씩 함께 거른다 — LIMIT 50이 형제 폴더
// (/x/a-b·/x/a가 — 결함 3eb94a742cf6)나 남의 상위 폴더 아래 같은 이름(/y/x/a — 감사 atps4rc-nii363) 대화로 차서 정답이 잘리지 않게.
// 글 처음·끝은 w 앞뒤에 붙인 char(1)로 같은 instr 하나에 든다. 마지막 고르기(AgyPick)는 부르는 쪽이 한다(이 꼴은 hc-lane --revive가 대상 기계에서 돌린다)
func AgyTopSQL(paths ...string) string {
	ps := make([]string, len(paths))
	for i, p := range paths {
		ps[i] = "('" + strings.ReplaceAll(p, "'", "''") + "')"
	}
	return `WITH pth(t) AS (VALUES ` + strings.Join(ps, ",") + `),
pre(t) AS (VALUES ('` + agyURIHead + `'),` + agySQLChars(agyPathStart) + `),
post(t) AS (VALUES ` + agySQLChars(agyPathEnd) + `)
SELECT conversation_id, replace(replace(w, char(9), ' '), char(10), ' '), coalesce(last_modified_time, '') FROM
(SELECT conversation_id, last_modified_time, coalesce(workspace_uris, '') AS w FROM conversation_summaries WHERE coalesce(nesting_depth, 0) = 0)
WHERE EXISTS (SELECT 1 FROM pth WHERE instr(w, pth.t) > 0 AND EXISTS (SELECT 1 FROM pre, post
  WHERE instr(char(1) || w || char(1), pre.t || pth.t || post.t) > 0))
ORDER BY last_modified_time DESC LIMIT 50;`
}

// agySQLChars: 글자 목록을 VALUES 줄로(글자마다 char(N) — 따옴표·제어 글자를 SQL 글에 그대로 넣지 않는다). 맨 앞 char(1)은 글 처음·끝 자리
func agySQLChars(cs string) string {
	vs := []string{"(char(1))"}
	for _, c := range []byte(cs) {
		vs = append(vs, "(char("+strconv.Itoa(int(c))+"))")
	}
	return strings.Join(vs, ",")
}

// agyPathEnd: workspace_uris(file:// URI의 JSON 배열)에서 경로 한 칸이 끝났음을 분명히 뜻하는 글자 — 허용 목록이다(이 밖의 글자, 곧
// 비-ASCII·%-인코딩·- _ . 같은 이름 글자가 이어지면 다른 폴더: /x/a는 /x/a-b·/x/a가·/x/a%EA%B0%80에 걸리지 않는다). / 는 하위 폴더(/x/a/b)도
// 그 폴더의 대화로 친다. AgyTopSQL(SQL 거르기)과 AgyPick(Go 거르기 — agyBounded)이 같은 목록을 쓴다
const agyPathEnd = "/\\\"',}])?#& \t\n\r"

// agyPathStart·agyURIHead: 경로 한 칸이 시작됨을 분명히 뜻하는 바로 앞 글자(허용 목록 — agyPathEnd의 짝)와 URI 머리 끝(file:///w/a의
// /w/a 앞). 이 밖의 글자가 앞에 붙으면 남의 상위 폴더 아래 같은 이름이다: /w/a는 file:///x/w/a(앞이 x)에 걸리지 않는다
const (
	agyPathStart = "\"'[,{( \t\n\r"
	agyURIHead   = "://"
)

// agyBounded: s[i:i+n]의 경로가 앞뒤 경계에 맞는가 — 앞은 글 처음·agyURIHead 뒤·agyPathStart 글자 뒤, 뒤는 글 끝·agyPathEnd 글자 앞
func agyBounded(s string, i, n int) bool {
	front := i == 0 || strings.HasSuffix(s[:i], agyURIHead) || strings.IndexByte(agyPathStart, s[i-1]) >= 0
	rest := s[i+n:]
	return front && (rest == "" || strings.IndexByte(agyPathEnd, rest[0]) >= 0)
}

// AgyPick: AgyTopSQL의 줄 가운데 workspace_uris에 그 경로가 온전히(agyBounded) 든 첫(가장 새) 대화 id. 없으면 빈 값
func AgyPick(rows [][]string, paths ...string) string {
	for _, r := range rows {
		if len(r) < 2 || !sidRe.MatchString(r[0]) {
			continue
		}
		for _, p := range paths {
			for off := 0; p != ""; off++ { // 한 글자씩 밀어 겹친 자리도 본다(앞 경계는 원래 글에서 보므로 자르지 않는다)
				i := strings.Index(r[1][off:], p)
				if i < 0 {
					break
				}
				if off += i; agyBounded(r[1], off, len(p)) {
					return r[0]
				}
			}
		}
	}
	return ""
}

// AgySince: AgyTopSQL 줄 가운데 셋째 칸 last_modified_time(agyMs — 쉼 판정과 같은 읽기)이 since(ms) 이후인 것만. 시각을 못 읽는 줄은 뺀다 —
// hc-lane --revive가 지금 작업 트리를 만들기 전 대화(같은 이름 앞 실행)를 잇지 않게(ht-audit-fix-1212 K4 보완, 못 고르면 새 대화)
func AgySince(rows [][]string, since float64) [][]string {
	var o [][]string
	for _, r := range rows {
		if len(r) >= 3 {
			if ms := agyMs(r[2]); ms > 0 && ms >= since {
				o = append(o, r)
			}
		}
	}
	return o
}

// AgyFlags: sqlite3 읽기 전용 인자(DB 경로·SQL 앞) — 다른 기계에서 셸로 같은 읽기를 하는 쪽(hc-lane --revive)도 이것을 쓴다
func AgyFlags() []string {
	return []string{"-readonly", "-batch", "-bail", "-noheader", "-separator", "\t", "-cmd", ".timeout 1000"}
}

// AgyRows: sqlite3 출력(AgyFlags 꼴)을 줄·칸으로
func AgyRows(out string) [][]string {
	var rows [][]string
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if l != "" {
			rows = append(rows, strings.Split(l, "\t"))
		}
	}
	return rows
}

// agyNoWalShm: -wal·-shm이 둘 다 정확히 없음(os.IsNotExist)일 때만 true(권한 오류 등 모름은 false — fail-closed)
func agyNoWalShm(db string) bool {
	_, errWal := os.Stat(db + "-wal")
	_, errShm := os.Stat(db + "-shm")
	return os.IsNotExist(errWal) && os.IsNotExist(errShm)
}

var agyURIEsc = strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23")

// agyImmutableURI: SQLite URI 특수문자(%·?·#)를 이스케이프해 읽기 전용 불변(immutable=1) URI로 감싼다
func agyImmutableURI(db string) string {
	return "file:" + agyURIEsc.Replace(db) + "?mode=ro&immutable=1"
}

// AgyQuery: 이 기계 <AgyDir>/conversation_summaries.db에 SQL 한 번(읽기 전용·AgyMax). sqlite3 없음·실패·시간 넘김은 오류.
// 체크포인트가 끝난 WAL DB(-wal·-shm 둘 다 없음)는 일반 -readonly를 거치지 않고 바로 immutable=1 URI로 읽는다 — macOS sqlite3는
// 일반 경로로 열지 못하고(종료 1), 리눅스 sqlite3(3.45)는 열면서 -wal·-shm을 새로 만든다. 읽는 사이 -wal·-shm이 생겼으면 결과를 버리고
// 일반 -readonly를 한 번. 처음에 -wal·-shm이 있으면 일반 -readonly, 실패했는데 그사이 둘 다 사라졌으면(체크포인트) immutable=1로 같은 차례.
func AgyQuery(sql string) ([][]string, error) {
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		return nil, errors.New("sqlite3 없음")
	}
	db := filepath.Join(AgyDir, "conversation_summaries.db")
	if _, err := os.Stat(db); err != nil {
		return nil, errors.New("DB 없음")
	}
	run := func(target string) ([]byte, error) {
		// target은 DB 경로(일반 -readonly — URI 글자 탈 없이) 또는 agyImmutableURI(file:…?mode=ro&immutable=1 — %·?·# 이스케이프).
		// 어느 쪽이든 AgyFlags(-readonly 등)는 같다 — 셸로 읽는 쪽(hc-lane reviveAgySh)과 같은 꼴
		c := exec.Command(bin, append(AgyFlags(), target, sql)...)
		return proc.OutputMax(c, AgyMax)
	}
	immutable := func() ([]byte, error) {
		out, err := run(agyImmutableURI(db))
		if err == nil && !agyNoWalShm(db) { // 읽는 사이 쓰는 쪽이 생겼다 — 낡은 결과를 버리고 일반 -readonly로
			return run(db)
		}
		return out, err
	}
	var out []byte
	if agyNoWalShm(db) {
		out, err = immutable()
	} else if out, err = run(db); err != nil && agyNoWalShm(db) {
		out, err = immutable()
	}
	if err != nil {
		return nil, fmt.Errorf("sqlite3 실패(종료 %d)", proc.Code(err))
	}
	return AgyRows(string(out)), nil
}

// agyMs: last_modified_time 값을 ms로 — 숫자면 크기로 단위를 가른다(초·ms·µs·ns), 날짜 글이면 RFC 3339(맥 실측 꼴 「2026-12-09
// 09:21:22.598464+00:00」처럼 날짜와 시각 사이가 공백이어도 — 감사 L6). 모르면 0(마지막 활동에 안 든다)
func agyMs(s string) float64 {
	s = strings.TrimSpace(s)
	if len(s) > 10 && s[10] == ' ' {
		s = s[:10] + "T" + s[11:]
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		switch {
		case f < 1e11:
			return f * 1e3
		case f < 1e14:
			return f
		case f < 1e17:
			return f / 1e3
		}
		return f / 1e6
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return float64(t.UnixNano()) / 1e6
	}
	return 0
}

// subtree: pid와 그 자손(ps 한 번). ps 실패는 오류(모름)
func subtree(pid int, ps PS) ([]int, error) {
	out, ok := ps()
	if !ok {
		return nil, errors.New(WhyPS)
	}
	kids := psKids(out)
	all, seen := []int{pid}, map[int]bool{pid: true}
	for i := 0; i < len(all); i++ {
		for _, c := range kids[all[i]] {
			if !seen[c] {
				seen[c] = true
				all = append(all, c)
			}
		}
	}
	return all, nil
}

// agyHeldOS: 그 pid들이 연 경로 — 리눅스는 /proc/<pid>/fd 링크(ProcDir), 맥은 lsof -p(holders.Path, 상한 30초). 사라진·못 읽는 pid는 건너뛴다
// (agy 본체를 못 읽으면 대화 id가 없어 모름이 된다). lsof 실패·시간 넘김은 nil
func agyHeldOS(pids []int) map[string]bool {
	m := map[string]bool{}
	if runtime.GOOS == "linux" {
		for _, p := range pids {
			dir := filepath.Join(ProcDir, strconv.Itoa(p), "fd")
			ents, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if l, err := os.Readlink(filepath.Join(dir, e.Name())); err == nil && strings.HasPrefix(l, "/") {
					m[l] = true
				}
			}
		}
		return m
	}
	ps := make([]string, len(pids))
	for i, p := range pids {
		ps[i] = strconv.Itoa(p)
	}
	out, err := proc.OutputMax(exec.Command(holders.Path(), "-n", "-P", "-w", "-b", "-F", "n", "-p", strings.Join(ps, ",")), 30*time.Second)
	if rc := proc.Code(err); rc != 0 && rc != 1 { // 1: 묻는 사이 끝난 pid가 있음(나머지는 그대로 나온다)
		return nil
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "n/") {
			m[l[1:]] = true
		}
	}
	return m
}
