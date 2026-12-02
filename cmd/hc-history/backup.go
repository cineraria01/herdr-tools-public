package main

// backup: DB 옆에 날짜 붙은 사본 <DB>.<YYYYMMDD>.bak을 하루 한 번(`sqlite3 .backup` — 쓰는 중에도 맞는 사본), 사본은 가장 새것 7개만.
// 오늘 사본이 이미 있으면 만들지 않는다(정리는 그대로). 다른 기계로 옮기기는 이 명령 밖이다

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const backupKeep = 7

func backupCmd(a []string, _ io.Reader, out, errw io.Writer) int {
	if len(a) > 0 {
		return argErr(errw, "backup: 인자를 받지 않는다: %q", a[0])
	}
	db, err := needDB()
	if err != nil {
		fmt.Fprintf(errw, "%s backup: %v\n", me, err)
		return 1
	}
	made, removed, err := backup(db, time.Now())
	if err != nil {
		fmt.Fprintf(errw, "%s backup: %v\n", me, err)
		return 1
	}
	if made != "" {
		fmt.Fprintf(out, "사본 %s", made)
	} else {
		fmt.Fprint(out, "오늘 사본이 이미 있다")
	}
	fmt.Fprintf(out, " · 옛 사본 지움 %d (가장 새것 %d개만 둔다)\n", removed, backupKeep)
	return 0
}

// backup: 오늘 사본을 만들고(있으면 그대로) 옛 사본을 지운다 — (만든 경로|"", 지운 수)
func backup(db string, now time.Time) (string, int, error) {
	dst := db + "." + now.Format("20060102") + ".bak"
	made := ""
	if _, err := os.Stat(dst); errors.Is(err, fs.ErrNotExist) {
		tmp := dst + ".part"
		q, err := dotArg(tmp)
		if err != nil {
			return "", 0, err
		}
		if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", 0, fmt.Errorf("지난 반쪽 사본 지우기: %w", err)
		}
		if _, err := sqlRun([]string{"-readonly"}, db, []string{".timeout 30000", ".backup " + q}, nil); err != nil {
			return "", 0, err
		}
		if err := os.Rename(tmp, dst); err != nil {
			return "", 0, fmt.Errorf("사본 이름 바꾸기: %w", err)
		}
		made = dst
	} else if err != nil {
		return "", 0, err
	}
	old, err := filepath.Glob(globEsc(db) + ".[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9].bak")
	if err != nil {
		return made, 0, err
	}
	sort.Strings(old)
	n := 0
	for len(old)-n > backupKeep {
		if err := os.Remove(old[n]); err != nil {
			return made, n, fmt.Errorf("옛 사본 지우기: %w", err)
		}
		n++
	}
	return made, n, nil
}
