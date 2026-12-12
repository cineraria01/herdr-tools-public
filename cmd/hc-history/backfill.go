package main

// backfill: 지금 남은 지난 기록을 한 번 넣는다 — 이 기계 상태 표 전부(ingest --state와 같은 것), 그리고 이 기계와 연결된 기계마다
// 사건·병합기 일지·운영 기록(넘긴 .1까지)·쓸기 기록 전부와 병합기·착지 로그의 실패 줄 전부. 파일 칸은 hc-lane logs와 같은 글자라
// 나중에 logs로 같은 줄이 다시 와도 한 열쇠다. 다시 불러도 줄이 늘지 않는다. 기록 위치 파일(logs-cursor.tsv)은 읽지도 쓰지도 않는다.
// 원격은 hc exec --json으로 4MB씩 나눠 읽는다(hc exec 출력 상한 8MB — 12-01 재감사 H1). 기계 하나 = 한 묶음, 못 읽은 기계는 넣지 않고 종료 1.
// sh 없는 기계(Windows 등)는 원래 기록이 없는 곳 — 「건너뜀」으로 적고 못 넣은 대수에 넣지 않는다

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/machineos"
	"herdr-tools/internal/proc"
)

// bfFiles: 기계마다 통째로 읽는 기록(집 아래 — 파일 칸 그대로). ops.tsv.1은 ops.tsv 칸으로(넘긴 앞 판)
var bfFiles = []struct{ rel, label string }{
	{".local/state/hc-lane/events.tsv", ".local/state/hc-lane/events.tsv"},
	{".local/state/hc-lane/merger-journal.tsv", ".local/state/hc-lane/merger-journal.tsv"},
	{".local/state/hc-lane/runs.tsv", ".local/state/hc-lane/runs.tsv"},
	{".local/state/hc-fill/watch.log", ".local/state/hc-fill/watch.log"},
	{".local/state/herdr-tools/ops.tsv.1", ".local/state/herdr-tools/ops.tsv"},
	{".local/state/herdr-tools/ops.tsv", ".local/state/herdr-tools/ops.tsv"},
	{"Library/Logs/hc-sweep.log", "Library/Logs/hc-sweep.log"},
}

// bfFailDirs: 실패 줄만 읽는 로그 폴더(집 아래) — 파일 칸은 <폴더 이름>/<로그 이름>(logs의 merger-logs/와 같은 꼴)
var bfFailDirs = []string{".local/state/hc-lane/merger-logs", ".local/state/hc-lane/land-logs"}

// failPat: 실패 줄(hc-lane logs lgScript의 grep과 같은 셋)
func failLine(l string) bool {
	return strings.Contains(l, "--- FAIL") || strings.Contains(l, "FAIL\t") || strings.Contains(l, "panic:")
}

// chunk: 원격 한 번에 읽는 바이트(base64로 약 5.3MB — hc exec 상한 8MB 아래)
var chunk int64 = 4 << 20

func backfillCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	if len(a) > 0 {
		return argErr(errw, "backfill: 인자를 받지 않는다: %q", a[0])
	}
	db, err := dbPath()
	if err != nil {
		fmt.Fprintf(errw, "%s: %v\n", me, err)
		return 1
	}
	now := time.Now()
	cut := rawCut(now, errw)
	self := machineName()
	bad := 0
	put := func(m string, rows []row, err error) {
		if err == nil {
			var res result
			res, err = store(db, rows, now.Unix(), cut)
			if err == nil {
				fmt.Fprintf(out, "%s: %s\n", m, res)
				return
			}
		}
		bad++
		fmt.Fprintf(out, "%s: 못 넣음 — %v\n", m, err)
	}
	st, err := readState(self)
	put(self+" 상태 표", st, err)
	rows, err := readMachineErr(self, localReader{})
	put(self, rows, err)
	ms, off, err := machines()
	if err != nil {
		bad++
		fmt.Fprintf(out, "다른 기계: 못 읽음 — %v\n", err)
	}
	for _, m := range off {
		bad++
		fmt.Fprintf(out, "%s: 연결 안 됨 — 건너뜀(연결되면 다시 부른다)\n", m)
	}
	for _, m := range ms {
		if m == self {
			continue
		}
		rows, err := readMachineErr(m, remoteReader{m})
		if errors.Is(err, errWindows) { // 대수 밖(herdr-sync 「건너뜀」·hc-lane logs 「sh 없음 — 대수 밖」과 같다)
			fmt.Fprintf(out, "%s: 건너뜀 (sh 없음 — Windows 등)\n", m)
			continue
		}
		put(m, rows, err)
	}
	if bad > 0 {
		fmt.Fprintf(errw, "%s backfill: %d곳을 못 넣었다 — 다시 불러도 이미 든 줄은 늘지 않는다\n", me, bad)
		return 1
	}
	return 0
}

// reader: 기계 하나의 기록 읽기(이 기계는 파일, 다른 기계는 hc exec)
type reader interface {
	read(rel string) ([]byte, error)             // 집 아래 파일 전부(없으면 nil, nil)
	fails(dir string) (map[string]string, error) // 폴더 안 로그마다 실패 줄(이름 → 줄들)
}

// readMachineErr: 그 기계의 지난 기록 → 표 줄(raw 포함 — logs로 받은 것과 같은 길)
func readMachineErr(m string, r reader) ([]row, error) {
	var b bytes.Buffer
	for _, f := range bfFiles {
		body, err := r.read(f.rel)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.rel, err)
		}
		for _, l := range completeLines(body) {
			fmt.Fprintf(&b, "%s\t%s\t%s\n", m, f.label, l)
		}
	}
	for _, d := range bfFailDirs {
		fl, err := r.fails(d)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d, err)
		}
		names := make([]string, 0, len(fl))
		for n := range fl {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			for _, l := range completeLines([]byte(fl[n])) {
				fmt.Fprintf(&b, "%s\t%s/%s\t%s\n", m, filepath.Base(d), n, l)
			}
		}
	}
	return readLogs(&b, time.Now().Unix())
}

// completeLines: 줄바꿈으로 끝난 줄만(끝의 반쪽 줄은 쓰는 중일 수 있다 — logs와 같이 받지 않는다), 끝 CR 뺌, 빈 줄 빼고
func completeLines(b []byte) []string {
	i := bytes.LastIndexByte(b, '\n')
	if i < 0 {
		return nil
	}
	var o []string
	for _, l := range strings.Split(string(b[:i]), "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			o = append(o, l)
		}
	}
	return o
}

type localReader struct{}

func (localReader) read(rel string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(homeDir(), rel))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

func (localReader) fails(dir string) (map[string]string, error) {
	es, err := os.ReadDir(filepath.Join(homeDir(), dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o := map[string]string{}
	for _, e := range es {
		if !e.Type().IsRegular() {
			continue
		}
		f, err := os.Open(filepath.Join(homeDir(), dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 16<<20)
		for sc.Scan() {
			if failLine(sc.Text()) {
				b.WriteString(sc.Text() + "\n")
			}
		}
		err = sc.Err()
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if b.Len() > 0 {
			o[e.Name()] = b.String()
		}
	}
	return o, nil
}

// remoteReader: hc exec --json --on <기계> sh -c …(로그인 셸 아님 — 집 아래 파일만 읽는다)
type remoteReader struct{ m string }

// errWindows: 그 기계에 sh가 없다(기계 OS 등록부 internal/machineos가 Windows — herdr-sync·hc-fill과 같은 판정, 오류 글은 보지 않는다).
// 원래 기록이 없는 곳이라 실패가 아니다
var errWindows = errors.New("sh 없음")

// hcSh: 원격 sh 글 하나를 돌려 표준 출력(그 글의 종료 0만). 잘림·시간 넘김·닿지 않음은 오류
func (r remoteReader) hcSh(script string, args ...string) ([]byte, error) {
	a := append([]string{"exec", "--json", "--on", r.m, "--timeout", "120", "--", "sh", "-c", script, "sh"}, args...)
	c := exec.Command("hc", a...)
	var o, e bytes.Buffer
	c.Stdout, c.Stderr = &o, &e
	err := proc.Run(c)
	x, perr := hcjson.ParseExec(o.Bytes(), e.Bytes(), proc.Code(err))
	switch {
	case perr != nil && machineos.Of(context.Background(), r.m) == machineos.Windows:
		return nil, errWindows
	case perr != nil:
		return nil, fmt.Errorf("hc exec: %w", perr)
	case x.Truncated:
		return nil, errors.New("hc exec 출력이 잘렸다")
	case x.TimedOut || x.Code != 0:
		return nil, fmt.Errorf("원격 sh 종료 %d(시간 넘김 %v): %s", x.Code, x.TimedOut, strings.TrimSpace(string(x.Stderr)))
	}
	return x.Stdout, nil
}

// read: 크기를 먼저 보고 chunk씩(tail -c +n | head -c chunk). 읽는 사이 자란 뒤쪽은 다음 logs가 받는다. 읽는 사이 줄었으면(넘기기·
// 잘라내기) 짧게 온 조각은 다른 판일 수 있어 버리고 그 앞까지만 — 끝 반쪽 줄은 completeLines가 버리고, 다시 불러도 든 줄은 늘지 않는다.
// 조각 사이에 다른 파일로 바뀌었으면(넘기기·통째 다시 쓰기 — inode가 다름, 더 커졌어도) 그 조각부터 빈 조각으로 와 같은 규칙으로 버린다
// (옛 판 앞 조각과 새 판 뒤 조각을 이어 붙여 경계 줄이 섞이지 않게 — ht-audit-fix-1212 J6)
func (r remoteReader) read(rel string) ([]byte, error) {
	o, err := r.hcSh(`f=$HOME/$1; [ -f "$f" ] || { echo -; exit 0; }; echo $(wc -c < "$f") $(ls -di "$f" | awk '{print $1}')`, rel)
	if err != nil {
		return nil, err
	}
	s := strings.TrimSpace(string(o))
	if s == "-" {
		return nil, nil
	}
	sz, ino, _ := strings.Cut(s, " ")
	size, err := strconv.ParseInt(sz, 10, 64)
	if err != nil || ino == "" || strings.Trim(ino, "0123456789") != "" {
		return nil, fmt.Errorf("크기를 못 읽음: %q", s)
	}
	var b bytes.Buffer
	for off := int64(0); off < size; off += chunk {
		n := min(chunk, size-off)
		p, err := r.hcSh(`f=$HOME/$1; [ "$(ls -di "$f" 2>/dev/null | awk '{print $1}')" = "$4" ] || exit 0; tail -c +$(($2 + 1)) "$f" | head -c "$3"`,
			rel, strconv.FormatInt(off, 10), strconv.FormatInt(n, 10), ino)
		if err != nil {
			return nil, err
		}
		if int64(len(p)) < n {
			break
		}
		if int64(len(p)) != n {
			return nil, fmt.Errorf("%d바이트 자리에서 %d바이트를 바랐는데 %d", off, n, len(p))
		}
		b.Write(p)
	}
	return b.Bytes(), nil
}

// fails: 폴더 안 로그 이름 목록을 받고, 실패 줄을 로그마다 「== <이름>」 머리로 묶어 4MB 아래씩(넘는 로그 하나는 그 로그만, 그래도 넘으면 오류)
func (r remoteReader) fails(dir string) (map[string]string, error) {
	// 빈 폴더(글롭이 글자 그대로)·맨 끝이 파일이 아닌 것은 [ -f ]가 1이라 루프 종료 1 — 끝에 exit 0(ht-audit-fix-1212 작업 중 발견)
	o, err := r.hcSh(`d=$HOME/$1; [ -d "$d" ] || exit 0; for f in "$d"/*; do [ -f "$f" ] && printf '%s\n' "${f##*/}"; done; exit 0`, dir)
	if err != nil {
		return nil, err
	}
	names := completeLines(o)
	res := map[string]string{}
	const grab = `d=$HOME/$1; shift; t=$(printf '\t'); for n in "$@"; do echo "==hc-history== $n"; grep -F -e '--- FAIL' -e "FAIL$t" -e 'panic:' "$d/$n"; [ $? -le 1 ] || exit 1; done`
	for i := 0; i < len(names); {
		k := min(len(names)-i, 50)
		var p []byte
		for {
			p, err = r.hcSh(grab, append([]string{dir}, names[i:i+k]...)...)
			if err == nil && int64(len(p)) < chunk {
				break
			}
			if k == 1 {
				if err == nil {
					err = fmt.Errorf("%s의 실패 줄이 %d바이트를 넘는다", names[i], chunk)
				}
				return nil, err
			}
			k = max(1, k/2)
		}
		cur := ""
		for _, l := range completeLines(p) {
			if n, ok := strings.CutPrefix(l, "==hc-history== "); ok {
				cur = n
				continue
			}
			if cur != "" && failLine(l) {
				res[cur] += l + "\n"
			}
		}
		i += k
	}
	return res, nil
}

// machines: hc machine ls --json — 연결된 기계와 아닌 기계
func machines() (conn, off []string, err error) {
	c := exec.Command("hc", "machine", "ls", "--json")
	var o, e bytes.Buffer
	c.Stdout, c.Stderr = &o, &e
	if err := proc.Run(c); err != nil {
		return nil, nil, fmt.Errorf("hc machine ls 실패(종료 %d): %s", proc.Code(err), strings.TrimSpace(e.String()))
	}
	ms, err := hcjson.ParseMachines(o.Bytes())
	if err != nil {
		return nil, nil, fmt.Errorf("hc machine ls 꼴: %w", err)
	}
	for _, m := range ms {
		if m.State == "connected" {
			conn = append(conn, m.Name)
		} else {
			off = append(off, m.Name)
		}
	}
	return conn, off, nil
}
