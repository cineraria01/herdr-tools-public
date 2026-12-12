package main

// ingest --state: 이 기계의 제어 상태 표(대기열·감사·착지 장부·운영 일지·배포 기록·레인 기록)를 읽어 바뀐 줄만 넣는다 — 같은 줄은 열쇠가 같아
// 그대로(대기열·감사는 seen만 새로), 고쳐진 줄은 새 판 한 줄. 읽기만 한다.
// 경로는 각 도구가 쓰는 자리와 같은 규칙이다 — 일지는 internal/journal.Path, 그 밖은 도구 main 꾸러미의 규칙을 옮겼고(가져올 수 없는 꾸러미)
// main_test TestStatePathsMatchTools가 그 도구 코드에 같은 규칙 글이 그대로 있는지 본다(어긋나면 실패)

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"herdr-tools/internal/journal"
)

// stateFile: 읽을 상태 표 하나 — 표 이름과 경로(journal.jsonl은 넘긴 옛 파일까지 여럿)
type stateFile struct {
	table string
	paths []string
}

func homeDir() string { return os.Getenv("HOME") }

// fillData: hc-fill 자료 폴더(cmd/hc-fill main.go — HC_FILL_DATA, 없으면 $HOME/.local/share/hc-fill)
func fillData() string {
	if d := os.Getenv("HC_FILL_DATA"); d != "" {
		return d
	}
	return homeDir() + "/.local/share/hc-fill"
}

// laneState: hc-lane 상태 폴더(cmd/hc-lane common.go evdir — ${XDG_STATE_HOME:-$HOME/.local/state}/hc-lane)
func laneState() string {
	s := os.Getenv("XDG_STATE_HOME")
	if s == "" {
		s = filepath.Join(homeDir(), ".local/state")
	}
	return s + "/hc-lane"
}

// syncState: herdr-sync 상태 폴더(cmd/herdr-sync main.go STATE = home + "/.local/state/herdr-sync")
func syncState() string { return homeDir() + "/.local/state/herdr-sync" }

// stateFiles: 읽을 상태 표. 일지는 지금 파일 + 넘긴 파일(journal.jsonl.<시각>)
func stateFiles() ([]stateFile, error) {
	jp, err := journal.Path()
	if err != nil {
		return nil, fmt.Errorf("운영 일지 자리: %w", err)
	}
	old, err := filepath.Glob(globEsc(jp) + ".*")
	if err != nil {
		return nil, fmt.Errorf("운영 일지 옛 파일: %w", err)
	}
	sort.Strings(old)
	d := fillData()
	return []stateFile{
		{"queue", []string{d + "/queue.tsv"}},
		{"audits", []string{d + "/audit.tsv"}},
		{"landed", []string{d + "/landed.tsv"}},
		{"actions", append(old, jp)},
		{"deploys", []string{syncState() + "/deploy.tsv"}},
		{"lanes", []string{laneState() + "/lanes.tsv"}},
	}, nil
}

func globEsc(s string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(s)
}

// readState: 상태 표 줄 전부(src = 이 기계). 없는 파일은 빈 것
func readState(src string) ([]row, error) {
	fs0, err := stateFiles()
	if err != nil {
		return nil, err
	}
	var out []row
	for _, f := range fs0 {
		for _, p := range f.paths {
			err := eachLine(p, func(l string) {
				if r, ok := stateRow(f.table, src, l); ok {
					out = append(out, r)
				}
			})
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// eachLine: 파일의 줄마다 fn(끝 CR 뺌, 빈 줄 건너뜀). 없는 파일은 줄 없음. 줄바꿈 없는 끝 반쪽 줄은 쓰는 중일 수 있어 넣지 않는다 —
// 다 쓴 뒤 다음 부름에 든다(backfill completeLines와 같은 규칙, ht-audit-fix-1212 J3: 잘린 거짓 줄이 다른 열쇠로 남았다)
func eachLine(p string, fn func(string)) error {
	f, err := os.Open(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("상태 표 열기: %w", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF {
			return len(data), nil, nil // 끝 반쪽 줄 버림
		}
		return 0, nil, nil
	})
	for sc.Scan() {
		if l := strings.TrimRight(sc.Text(), "\r"); l != "" {
			fn(l)
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("상태 표 읽기 %s: %w", p, err)
	}
	return nil
}

var hmlRe = regexp.MustCompile(`(?:^|,)hml=([0-9]+\.[0-9]+\.[0-9]+)`)

// stateRow: 상태 표 줄 하나 → 표 줄. 꼴이 아니면 false
func stateRow(t, src, l string) (row, bool) {
	switch t {
	case "queue":
		if c := split(l, 10, 21); c != nil {
			return mk(t, src, l, c), true
		}
	case "audits":
		return auditRow(src, l)
	case "landed":
		if strings.HasPrefix(l, "#") {
			return row{}, false
		}
		if c := split(l, 3, 3); c != nil {
			return mk(t, src, l, c), true
		}
	case "lanes":
		if c := split(l, 2, 4); c != nil {
			return mk(t, src, l, c), true
		}
	case "deploys":
		if c := split(l, 7, 8); c != nil {
			return mk(t, src, l, c), true
		}
	case "actions":
		return actionRow(src, l)
	}
	return row{}, false
}

// auditRow: 17칸 줄, 옛 꼴(5~16칸 — 레인·sha·차수·지적 수·상태, cmd/hc-fill cols.go ato…)도. x_hml은 표시 칸의 hml=<높음>.<중간>.<낮음>
func auditRow(src, l string) (row, bool) {
	c := split(l, 5, 17)
	if c == nil {
		return row{}, false
	}
	v := make([]string, 18)
	if len(c) >= 17 {
		copy(v, c)
	} else {
		v[1], v[4], v[2], v[8], v[7] = c[0], c[1], c[2], c[3], c[4]
	}
	if g := hmlRe.FindStringSubmatch(v[15]); g != nil {
		v[17] = g[1]
	}
	return mk("audits", src, l, v), true
}

// actionRow: 운영 일지 한 줄(JSON). 글이 아닌 값은 JSON 글 그대로
func actionRow(src, l string) (row, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(l), &m) != nil {
		return row{}, false
	}
	get := func(k string) string {
		r, ok := m[k]
		if !ok || string(r) == "null" {
			return ""
		}
		var s string
		if json.Unmarshal(r, &s) == nil {
			return s
		}
		return string(r)
	}
	return mk("actions", src, l, []string{get("time"), get("by"), get("tool"), get("action"), get("target"), get("why"),
		get("result"), get("undo"), get("state"), get("same")}), true
}
