package main

// sqlite3 부르기 — Go 의존성을 늘리지 않으려고 시스템 sqlite3(맥·리눅스 /usr/bin/sqlite3)를 internal/proc로 띄운다.
// 기록 줄은 믿지 않는 글이다: SQL 글에 잇지 않고 CSV 임시 파일 → `.import`로 받는 표(hc_stage) → INSERT … SELECT 길로만 넣는다
// (ingest.go). 읽기 질문은 -readonly -safe(ask.go). ~/.sqliterc는 읽지 않는다(-init 빈 파일 — 표시 꼴이 바뀌지 않게).
// 출력은 늘 JSON으로 받아 jsonRows로 읽는다 — 사람용 탭 꼴은 판마다 다르다(3.54는 공백·한글·빈 값을 따옴표로 감싸고 -header -tabs 차례면 머리 줄도 없다, 3.45는 안 감싼다)

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"herdr-tools/internal/proc"
)

// errNoSqlite: sqlite3가 PATH에 없다 — 모든 하위 명령이 종료 2
var errNoSqlite = errors.New("sqlite3가 없다 — 맥·리눅스의 /usr/bin/sqlite3를 깔면 된다(이 도구만 멈추고 다른 도구는 그대로)")

// sqliteMax: sqlite3 한 번의 상한 — 지난 기록 채우기(기계 하나 수십 MB)도 이 안에 끝난다
const sqliteMax = 10 * time.Minute

// sqlTime: 사건 시각 칸(SQL 식 c)을 SQLite 시각 함수가 읽는 꼴로 — 콜론 없는 오프셋(+0900·-0700, parseTime이 읽는 셸 판 사건 꼴)이면
// strftime·julianday가 NULL을 낸다. 끝 「±HHMM」만 「±HH:MM」으로, 그 밖(Z·±HH:MM·오프셋 없음)은 그대로
func sqlTime(c string) string {
	return fmt.Sprintf("(CASE WHEN %[1]s GLOB '*[+-][0-9][0-9][0-9][0-9]' THEN substr(%[1]s, 1, length(%[1]s) - 2) || ':' || substr(%[1]s, -2) ELSE %[1]s END)", c)
}

// sqlUnix: 사건 시각 칸 c의 유닉스 초(SQL 식, 못 읽으면 NULL)
func sqlUnix(c string) string { return "CAST(strftime('%s', " + sqlTime(c) + ") AS INTEGER)" }

func sqliteBin() (string, error) {
	p, err := exec.LookPath("sqlite3")
	if err != nil {
		return "", errNoSqlite
	}
	return p, nil
}

// sqlRun: sqlite3 <앞 인자…> <db> [<뒤 인자…>], 표준 입력 in. 표준 출력과 오류(0이 아닌 종료면 표준 오류 글을 붙인 오류)
func sqlRun(pre []string, db string, post []string, in []byte) ([]byte, error) {
	bin, err := sqliteBin()
	if err != nil {
		return nil, err
	}
	args := append(append([]string{"-init", os.DevNull, "-batch", "-bail"}, pre...), db)
	args = append(args, post...)
	c := exec.Command(bin, args...)
	var o, e bytes.Buffer
	c.Stdout, c.Stderr = &o, &e
	c.Stdin = bytes.NewReader(in)
	if err := proc.RunMax(c, sqliteMax); err != nil {
		msg := strings.TrimSpace(e.String())
		if msg == "" {
			msg = err.Error()
		}
		return o.Bytes(), fmt.Errorf("sqlite3 실패(종료 %d): %s", proc.Code(err), msg)
	}
	return o.Bytes(), nil
}

// dotArg: 점 명령(.import·.backup) 인자로 쓸 경로 — 큰따옴표로 감싸고, 따옴표·역빗금·줄바꿈이 든 경로는 거절(점 명령 글이 깨지지 않게)
func dotArg(p string) (string, error) {
	if strings.ContainsAny(p, "\"\\\r\n\x00") {
		return "", fmt.Errorf("경로에 따옴표·역빗금·줄바꿈이 있다: %q", p)
	}
	return `"` + p + `"`, nil
}

// jsonRows: sqlite3 -json(.mode json) 출력 — 문장마다 [{칸:값,…},…] 하나가 이어진 흐름 — 을 칸 이름(첫 줄의 차례 그대로)과 줄로.
// 값은 글이다: null은 빈 값, 수는 sqlite3가 쓴 글자 그대로(25.0은 25.0). 결과가 없는 문장은 아무것도 안 낸다
func jsonRows(b []byte) (cols []string, rows [][]string, err error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	bad := func(what string) error { return fmt.Errorf("sqlite3 JSON 출력을 못 읽음: %s", what) }
	for {
		t, err := d.Token()
		if err == io.EOF {
			return cols, rows, nil
		}
		if err != nil {
			return nil, nil, bad(err.Error())
		}
		if t != json.Delim('[') {
			return nil, nil, bad(fmt.Sprintf("배열이 아니다: %v", t))
		}
		for d.More() {
			if t, err := d.Token(); err != nil || t != json.Delim('{') {
				return nil, nil, bad("줄이 객체가 아니다")
			}
			var row, names []string
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return nil, nil, bad(err.Error())
				}
				v, err := d.Token()
				if err != nil {
					return nil, nil, bad(err.Error())
				}
				names = append(names, fmt.Sprint(k))
				switch x := v.(type) {
				case nil:
					row = append(row, "")
				case string:
					row = append(row, x)
				case json.Number:
					row = append(row, x.String())
				case bool:
					row = append(row, fmt.Sprint(x))
				default:
					return nil, nil, bad(fmt.Sprintf("값 꼴 %v", v))
				}
			}
			if _, err := d.Token(); err != nil { // }
				return nil, nil, bad(err.Error())
			}
			if cols == nil {
				cols = names
			}
			rows = append(rows, row)
		}
		if _, err := d.Token(); err != nil { // ]
			return nil, nil, bad(err.Error())
		}
	}
}
