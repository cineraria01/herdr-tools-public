// hc-history: 작업 이력 DB — 흩어진 도구 기록(사건·병합기 일지·감사·운영 일지·대기열·배포·운영 기록)을 SQLite 한 파일에 쌓고
// 「이 착지는 누가 작업·감사·병합했나」를 한 번에 묻는다(2026-12-03 사용자 「누가 병합 시켰는지 누가 감사를 했는지, 누가 작업을 했는지 등등
// 기록을 좀 모두 남겨놓아야 … sqlite3 같은걸로」 → 「사건 DB + 커밋 꼬리말 (추천)」). 쓰는 쪽 도구는 그대로 두고 읽어서 쌓기만 한다.
// 표 꼴은 docs/hc-history/schema.md, 쓰는 법은 docs/hc-history/README.md
package main

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/helptext"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/toolcfg"
	"herdr-tools/internal/version"
)

const me = "hc-history"

//go:embed help/*.txt
var helpFS embed.FS

var usageText = helptext.Join(helpFS, "help", "usage")

// dbKey: DB 자리 설정 키(개인 설정 config) — 없으면 ${XDG_DATA_HOME:-~/.local/share}/hc-history/history.db
const dbKey = "history.db"

// cmds: 하위 명령 — 명령마다 help/<명령>.txt 도움말 조각이 짝이다(TestSubHelp)
var cmds = map[string]func([]string, io.Reader, io.Writer, io.Writer) int{
	"ingest": ingestCmd, "backfill": backfillCmd, "who": whoCmd, "ask": askCmd, "backup": backupCmd, "notes": notesCmd,
	"defect": defectCmd, "dispatch": dispatchCmd,
}

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

// run: 종료 0 됨 · 1 실패(넣은 것 없음) · 2 인자·sqlite3 없음·ask 쓰기 거절
func run(a []string, in io.Reader, out, errw io.Writer) int {
	if len(a) == 0 || a[0] == "-h" || a[0] == "--help" || a[0] == "help" {
		fmt.Fprint(out, usageText)
		if len(a) == 0 {
			return 2
		}
		return 0
	}
	if a[0] == "--version" {
		fmt.Fprintln(out, version.String(me))
		return 0
	}
	f, ok := cmds[a[0]]
	if !ok {
		fmt.Fprintf(errw, "%s: 모르는 명령 %q\n%s", me, a[0], usageText)
		return 2
	}
	if len(a) > 1 && (a[1] == "-h" || a[1] == "--help") { // 하위 명령 바로 뒤만(hc-fill과 같은 꼴 — ask의 글 인자는 그 뒤)
		t, err := fs.ReadFile(helpFS, "help/"+a[0]+".txt")
		if err != nil { // 명령마다 도움말 조각이 있다(TestSubHelp) — 없으면 프로그래머 오류
			panic(err)
		}
		fmt.Fprint(out, string(t))
		return 0
	}
	if _, err := sqliteBin(); err != nil {
		fmt.Fprintf(errw, "%s: %v\n", me, err)
		return 2
	}
	return f(a[1:], in, out, errw)
}

// argErr: 인자 오류 한 줄 + 종료 2
func argErr(errw io.Writer, format string, x ...any) int {
	fmt.Fprintf(errw, "%s: "+format+" (도움말: %s --help)\n", append(append([]any{me}, x...), me)...)
	return 2
}

// dbPath: 설정 키 history.db(~/는 집), 없으면 기본 자리
func dbPath() (string, error) {
	v, ok, err := toolcfg.Get(toolcfg.Dir(), dbKey)
	if err != nil {
		return "", fmt.Errorf("설정 %s 읽기: %w", dbKey, err)
	}
	if ok && v != "" {
		if rest, cut := strings.CutPrefix(v, "~/"); cut {
			v = filepath.Join(homeDir(), rest)
		}
		return v, nil
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		base = filepath.Join(homeDir(), ".local/share")
	}
	return filepath.Join(base, "hc-history", "history.db"), nil
}

// machineName: 이 기계 이름 — hc-lane logs가 1칸에 적는 이름과 같은 규칙(cmd/hc-lane hcx.go machineName: HC_LANE_MACHINE, 없으면
// hostname 첫 마디). 같아야 logs로 받은 줄과 backfill이 읽은 같은 줄이 한 열쇠가 된다
func machineName() string {
	if m := os.Getenv("HC_LANE_MACHINE"); m != "" {
		return m
	}
	h, err := os.Hostname()
	if err != nil {
		return "-"
	}
	h, _, _ = strings.Cut(h, ".")
	return h
}

// rawCut: raw 보관 기한(손잡이 history_raw_days) 앞 시각. 손잡이 파일이 깨졌으면 설정·기본 값으로(한 줄 알림)
func rawCut(now time.Time, errw io.Writer) int64 {
	v, err := knob.Local(homeDir(), "history_raw_days", errw, now)
	if err != nil {
		fmt.Fprintf(errw, "%s: 알림: 손잡이 파일을 못 읽어 설정·기본 값으로(%v)\n", me, err)
	}
	d, perr := strconv.Atoi(v)
	if perr != nil || d < 1 {
		d = 90
	}
	return now.Add(-time.Duration(d) * 24 * time.Hour).Unix()
}

// ingestCmd: ingest — 표준 입력(hc-lane logs 출력) 또는 --state(이 기계 상태 표)
func ingestCmd(a []string, in io.Reader, out, errw io.Writer) int {
	state := false
	for _, x := range a {
		switch x {
		case "--state":
			state = true
		default:
			return argErr(errw, "ingest: 모르는 인자 %q", x)
		}
	}
	db, err := dbPath()
	if err != nil {
		fmt.Fprintf(errw, "%s: %v\n", me, err)
		return 1
	}
	now := time.Now()
	var rows []row
	if state {
		rows, err = readState(machineName())
	} else {
		rows, err = readLogs(in, now.Unix())
	}
	if err != nil {
		fmt.Fprintf(errw, "%s ingest: %v — 아무것도 안 넣었다\n", me, err)
		return 1
	}
	res, err := store(db, rows, now.Unix(), rawCut(now, errw))
	if err != nil {
		fmt.Fprintf(errw, "%s ingest: %v\n", me, err)
		return 1
	}
	fmt.Fprintf(out, "%s (DB %s)\n", res, db)
	return 0
}

// needDB: 읽기 명령이 쓸 DB — 없으면 안내와 함께 오류
func needDB() (string, error) {
	db, err := dbPath()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(db); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("DB가 없다(%s) — hc-history ingest 또는 backfill로 먼저 쌓는다", db)
		}
		return "", err
	}
	return db, nil
}
