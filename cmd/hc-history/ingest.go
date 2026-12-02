package main

// ingest: 줄 → 표 줄(row) → CSV 임시 파일 → sqlite3 한 묶음(BEGIN IMMEDIATE … COMMIT). 기록 줄은 믿지 않는 글이라 SQL 글에 잇지 않는다 —
// 값은 모두 CSV 칸으로만 가고(`.import`가 받는 표 hc_stage에), SQL 글에 들어가는 것은 이 파일이 정한 표·칸 이름과 정수뿐이다.
// 한 단계라도 실패하면(-bail) 묶음이 통째로 무르고 종료 1

import (
	"bufio"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/mergerstate"
)

// row: 표 하나의 한 줄 — vals는 그 표 cols 차례
type row struct {
	t, k, src string
	vals      []string
}

// keyOf: 열쇠 — 부분들을 NUL로 이은 sha256의 앞 32자
func keyOf(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:16])
}

// mk: 표 t의 줄. 값이 cols보다 짧으면 빈 값으로 채운다. 열쇠는 (표, 모은 기계, 원본 줄 + extra)
func mk(t, src, line string, vals []string, extra ...string) row {
	tb, ok := findTable(t)
	if !ok {
		panic("모르는 표 " + t)
	}
	v := make([]string, len(tb.cols))
	copy(v, vals)
	return row{t: t, k: keyOf(append([]string{t, src, line}, extra...)...), src: src, vals: v}
}

// split: 탭 칸, 최소 n칸 아니면 nil. want칸보다 많으면 뒤를 마지막 칸에 탭째로 붙인다
func split(line string, n, want int) []string {
	c := strings.Split(line, "\t")
	if len(c) < n {
		return nil
	}
	if len(c) > want {
		c = append(c[:want-1], strings.Join(c[want-1:], "\t"))
	}
	return c
}

// logTable: hc-lane logs 파일 칸(집 아래 경로 — cmd/hc-lane logs.go lgFiles와 같은 글자, main_test가 맞춘다) → 정리할 표.
// 여기 없는 파일은 raw에만
var logTable = map[string]string{
	".local/state/hc-lane/events.tsv":         "events",
	".local/state/hc-lane/merger-journal.tsv": "merges",
	".local/state/hc-lane/runs.tsv":           "runs",
	".local/state/herdr-tools/ops.tsv":        "ops",
	"Library/Logs/hc-sweep.log":               "closes",
	".local/state/hc-fill/watch.log":          "prs",
}

var (
	gapRe   = regexp.MustCompile(`^\(잘림 — 앞 ([0-9]+)바이트 건너뜀\)$`)
	prRe    = regexp.MustCompile(`PR #([0-9]+) (열음|닫음|착지) (\S+)`)
	vmachRe = regexp.MustCompile(`검증 통과 \S+ · ([^ ·)]+)`)
	closeRe = regexp.MustCompile(`^(닫힘|남김|실패)[^:]*: `)
)

// lineRows: 파일 칸 file의 원본 줄 하나 → 정리 표 줄(0개 이상). raw 줄은 부르는 쪽이 따로
func lineRows(src, file, line string) []row {
	switch {
	case strings.HasPrefix(file, "merger-logs/"), strings.HasPrefix(file, "land-logs/"):
		dir, name, _ := strings.Cut(file, "/")
		kind := "FAIL"
		if strings.Contains(line, "panic:") {
			kind = "panic"
		}
		return []row{mk("ops", src, file+"\t"+line, []string{"", dir, name, "", kind, "", "", line})}
	}
	switch logTable[file] {
	case "events":
		if r, ok := eventRow(src, line); ok {
			return []row{r}
		}
	case "merges":
		if r, ok := mergeRow(src, line); ok {
			return []row{r}
		}
	case "ops":
		if c := split(line, 5, 8); c != nil {
			return []row{mk("ops", src, line, c)}
		}
	case "closes":
		if g := closeRe.FindStringSubmatch(line); g != nil {
			return []row{mk("closes", src, line, []string{g[1], line})}
		}
		if strings.Contains(line, "쥔 프로세스") {
			return []row{mk("closes", src, line, []string{"쥔 프로세스", line})}
		}
	case "prs":
		if g := prRe.FindStringSubmatch(line); g != nil {
			return []row{mk("prs", src, line, []string{g[1], g[2], g[3], line})}
		}
	case "runs":
		if r, ok := runRow(src, line); ok {
			return []row{r}
		}
	}
	return nil
}

// runRow: 실행 기록 runs.tsv 13칸(cmd/hc-lane runs.go runCols: at machine addr created_ms lane role owner repo cwd model effort brief
// transcript) → runs 표. transcript는 「<실행 기계>:<대화 기록 폴더>」. 열쇠는 실행 기계·주소·created_ms(그 실행 하나 — 어느 기계가 모아 와도
// 한 줄), created_ms를 모르면(-) 줄 글자 그대로. 지휘·저장소·지시문 사본 칸은 raw에만
func runRow(src, line string) (row, bool) {
	c := split(line, 13, 13)
	if c == nil {
		return row{}, false
	}
	r := mk("runs", src, line, []string{c[0], c[1], c[2], c[4], c[5], c[9], c[10], c[8], c[1] + ":" + c[12]})
	if c[3] != "" && strings.Trim(c[3], "0123456789") == "" {
		r.k = keyOf("runs", c[1], c[2], c[3])
	}
	return r, true
}

func eventRow(src, line string) (row, bool) {
	e, ok := events.Parse(line)
	if !ok {
		return row{}, false
	}
	rest := ""
	if c := strings.SplitN(line, "\t", 15); len(c) == 15 {
		rest = c[14]
	}
	return mk("events", src, line, []string{e.Time, e.Machine, e.Term, e.Lane, e.State, e.SHA, e.Msg, e.Turn, e.To, e.Run, e.Owner,
		e.Key, e.Repo, e.Kind, rest, e.KindOf()}), true
}

// mergeRow: 병합기 일지 줄(13칸, 옛 12칸도) + 검증 길(x_path)·검증 기계(x_vmach)
func mergeRow(src, line string) (row, bool) {
	c := split(line, 10, 13)
	if c == nil {
		return row{}, false
	}
	why := ""
	if len(c) > 11 {
		why = c[11]
	}
	path, vm := "", ""
	switch {
	case mergerstate.PreVerified(why):
		path = "미리 검증"
		if g := vmachRe.FindStringSubmatch(why); g != nil {
			vm = g[1]
		}
	case strings.Contains(why, "직접 검증"):
		path = "직접 검증"
	}
	v := make([]string, 13)
	copy(v, c)
	return mk("merges", src, line, append(v, path, vm)), true
}

// lineTime: 줄 머리 시각(첫 칸이 RFC3339·「2006-01-02T15:04:05-0700」) — 못 읽으면 def
func lineTime(line string, def int64) int64 {
	f, _, _ := strings.Cut(line, "\t")
	f, _, _ = strings.Cut(f, " ")
	for _, l := range []string{time.RFC3339, "2006-01-02T15:04:05-0700"} {
		if t, err := time.Parse(l, f); err == nil {
			return t.Unix()
		}
	}
	return def
}

// readLogs: hc-lane logs 출력(첫 줄 「수집: …」, 그 뒤 「기계<TAB>파일<TAB>줄」) → 표 줄. 모든 줄이 raw에도 가고, 잘림 줄은 gaps 한 줄
// (그 뒤 같은 기계·파일의 첫 줄을 next로 — 같은 입력이면 같은 열쇠). 꼴이 아닌 줄은 raw에 파일 칸 「(꼴 아님)」으로
func readLogs(r io.Reader, now int64) ([]row, error) {
	var out []row
	type gk struct{ src, file string }
	open := map[gk]string{} // 아직 next를 모르는 빠진 구간 → 건너뛴 바이트
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	first := true
	for sc.Scan() {
		line := sc.Text()
		if first && strings.HasPrefix(line, "수집: ") {
			first = false
			continue
		}
		first = false
		c := strings.SplitN(line, "\t", 3)
		if len(c) < 3 || c[0] == "" {
			out = append(out, mk("raw", "-", line, []string{"(꼴 아님)", line, strconv.FormatInt(now, 10)}))
			continue
		}
		src, file, l := c[0], c[1], c[2]
		key := gk{src, file}
		if g := gapRe.FindStringSubmatch(l); g != nil {
			if n, ok := open[key]; ok { // 앞 빠진 구간에 뒤 줄 없이 또 잘림
				out = append(out, mk("gaps", src, n, []string{file, n, ""}, file, ""))
			}
			open[key] = g[1]
			continue
		}
		if n, ok := open[key]; ok {
			out = append(out, mk("gaps", src, n, []string{file, n, l}, file, l))
			delete(open, key)
		}
		out = append(out, lineRows(src, file, l)...)
		out = append(out, mk("raw", src, l, []string{file, l, strconv.FormatInt(lineTime(l, now), 10)}, file))
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("입력 읽기: %w", err)
	}
	for k, n := range open {
		out = append(out, mk("gaps", k.src, n, []string{k.file, n, ""}, k.file, ""))
	}
	return out, nil
}

// clean: CSV 칸 값 — NUL은 sqlite3 .import가 그 자리에서 칸을 끊으니 「␀」(U+2400)로 바꾼다(나머지 바이트는 그대로)
func clean(s string) string { return strings.ReplaceAll(s, "\x00", "␀") }

// writeStage: 줄들을 받는 표 꼴 CSV로(t, k, src, seen, c1…cN)
func writeStage(path string, rows []row, seen int64) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("임시 CSV 만들기: %w", err)
	}
	w := csv.NewWriter(f)
	n := stageCols()
	s := strconv.FormatInt(seen, 10)
	for _, r := range rows {
		rec := make([]string, 4+n)
		rec[0], rec[1], rec[2], rec[3] = r.t, r.k, clean(r.src), s
		for i, v := range r.vals {
			rec[4+i] = clean(v)
		}
		if err := w.Write(rec); err != nil {
			f.Close()
			return fmt.Errorf("임시 CSV 쓰기: %w", err)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return fmt.Errorf("임시 CSV 쓰기: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("임시 CSV 닫기: %w", err)
	}
	return nil
}

// result: 넣기 한 번의 결과 — 표마다 새로 든 줄 수, raw에서 지운 줄 수
type result struct {
	added   map[string]int
	removed int
}

func (r result) String() string {
	var p []string
	for _, t := range tables {
		if n := r.added[t.name]; n > 0 {
			p = append(p, fmt.Sprintf("%s %d", t.name, n))
		}
	}
	if len(p) == 0 {
		p = append(p, "새 줄 없음")
	}
	return "넣음: " + strings.Join(p, " · ") + fmt.Sprintf(" · raw 보관 기한 넘어 지움 %d", r.removed)
}

// store: 줄들을 db에 한 묶음으로. rawCut > 0이면 raw의 at < rawCut 줄을 같은 묶음 끝에 지운다
func store(db string, rows []row, seen, rawCut int64) (result, error) {
	if err := os.MkdirAll(filepath.Dir(db), 0o700); err != nil {
		return result{}, fmt.Errorf("DB 폴더 만들기: %w", err)
	}
	tmp, err := os.MkdirTemp("", "hc-history-")
	if err != nil {
		return result{}, fmt.Errorf("임시 폴더: %w", err)
	}
	defer os.RemoveAll(tmp)
	csvp := filepath.Join(tmp, "stage.csv")
	if err := writeStage(csvp, rows, seen); err != nil {
		return result{}, err
	}
	q, err := dotArg(csvp)
	if err != nil {
		return result{}, err
	}
	out, err := sqlRun(nil, db, nil, []byte(storeScript(q, rawCut)))
	if err != nil {
		return result{}, fmt.Errorf("넣기(아무것도 안 들어감): %w", err)
	}
	return parseCounts(string(out))
}

// storeScript: 넣기 글. 표·칸 이름은 tables에서, 값은 hc_stage 칸에서만 온다
func storeScript(csvArg string, rawCut int64) string {
	n := stageCols()
	var b strings.Builder
	b.WriteString(".timeout 30000\n.bail on\nBEGIN IMMEDIATE;\n")
	b.WriteString(ddl())
	b.WriteString("DROP TABLE IF EXISTS hc_stage;\nCREATE TABLE hc_stage(t, k, src, seen")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, ", c%d", i)
	}
	b.WriteString(");\n.mode csv\n.import " + csvArg + " hc_stage\n.mode json\n")
	counts := func(tag string) {
		for _, t := range tables {
			fmt.Fprintf(&b, "SELECT '%s' AS w, '%s' AS t, count(*) AS n FROM %s;\n", tag, t.name, t.name)
		}
	}
	counts("b")
	for _, t := range tables {
		sel := []string{"k", "src", "CAST(seen AS INTEGER)"}
		for i, c := range t.cols {
			if t.name == "raw" && c == "at" {
				sel = append(sel, fmt.Sprintf("CAST(c%d AS INTEGER)", i+1))
				continue
			}
			sel = append(sel, fmt.Sprintf("c%d", i+1))
		}
		into := t.name + "(k, src, seen, " + strings.Join(t.cols, ", ") + ")"
		if t.state {
			fmt.Fprintf(&b, "INSERT INTO %s SELECT %s FROM hc_stage WHERE t='%s' ON CONFLICT(k) DO UPDATE SET seen=excluded.seen;\n",
				into, strings.Join(sel, ", "), t.name)
		} else {
			fmt.Fprintf(&b, "INSERT OR IGNORE INTO %s SELECT %s FROM hc_stage WHERE t='%s';\n", into, strings.Join(sel, ", "), t.name)
		}
	}
	counts("a")
	if rawCut > 0 {
		fmt.Fprintf(&b, "DELETE FROM raw WHERE at < %d;\nSELECT 'd' AS w, 'raw' AS t, changes() AS n;\n", rawCut)
	}
	b.WriteString("DROP TABLE hc_stage;\nCOMMIT;\n")
	return b.String()
}

// parseCounts: storeScript의 「b|a|d · 표 · 수」 줄(JSON)
func parseCounts(out string) (result, error) {
	before, after := map[string]int{}, map[string]int{}
	r := result{added: map[string]int{}}
	_, rows, err := jsonRows([]byte(out))
	if err != nil {
		return result{}, err
	}
	for _, c := range rows {
		if len(c) != 3 {
			return result{}, fmt.Errorf("sqlite3 출력을 못 읽음: %q", c)
		}
		n, err := strconv.Atoi(c[2])
		if err != nil {
			return result{}, fmt.Errorf("sqlite3 출력을 못 읽음: %q", c)
		}
		switch c[0] {
		case "b":
			before[c[1]] = n
		case "a":
			after[c[1]] = n
		case "d":
			r.removed = n
		}
	}
	for t, n := range after {
		r.added[t] = n - before[t]
	}
	// 지운 raw는 「a」 뒤라 새로 든 수에 안 섞인다
	return r, nil
}
