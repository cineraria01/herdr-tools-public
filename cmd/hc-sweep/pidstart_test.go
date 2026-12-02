package main

// ht-pid-start-check(보고서 J-11): 살아 있는 Claude 세션은 세션 파일의 pid만이 아니라 그 파일에 적힌 시작 시각(procStart, UTC)으로 가른다 —
// 죽은 세션의 파일 번호를 다른 프로세스가 받았으면 그 옛 판을 산 세션으로 읽지 않는다. 판정은 internal/proc Same·SameStart·FromUTC 한 곳

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"herdr-tools/internal/proc"
	"herdr-tools/internal/rest"
)

func TestCliVersionsPidStart(t *testing.T) {
	d := t.TempDir()
	old := rest.SessDir
	rest.SessDir = d
	t.Cleanup(func() { rest.SessDir = old })
	me := os.Getpid()
	st, err := proc.StartTime(me)
	if err != nil {
		t.Skip("ps 없음:", err)
	}
	lt, err := time.ParseInLocation("Mon Jan _2 15:04:05 2006", st, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	utc := lt.UTC().Format("Mon Jan _2 15:04:05 2006")
	write := func(ver, procStart string) {
		b := `{"pid":` + strconv.Itoa(me) + `,"version":"` + ver + `"`
		if procStart != "" {
			b += `,"procStart":"` + procStart + `"`
		}
		if err := os.WriteFile(filepath.Join(d, strconv.Itoa(me)+".json"), []byte(b+"}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name, ver, start string
		live             bool
	}{
		{"같은 시작 시각(UTC)", "2.0.1", utc, true},
		{"procStart 없음(옛 꼴) — pid만", "2.0.2", "", true},
		{"못 푸는 procStart — 모름은 산 것", "2.0.3", "어제", true},
		{"다른 시작 시각 — 번호를 다른 프로세스가 받음", "2.0.4", "Mon Jan  1 00:00:00 2001", false},
	}
	for _, c := range cases {
		write(c.ver, c.start)
		if got := slices.Contains(cliVersions(), c.ver); got != c.live {
			t.Errorf("%s: 산 세션 %v, 바람 %v", c.name, got, c.live)
		}
	}
}

func TestProcSameStart(t *testing.T) {
	st, err := proc.StartTime(os.Getpid())
	if err != nil {
		t.Skip("ps 없음:", err)
	}
	if !proc.Same(os.Getpid(), st) || !proc.Same(os.Getpid(), "") || !proc.Same(os.Getpid(), "  "+st+" ") {
		t.Fatal("같은 프로세스·모름은 참")
	}
	if proc.Same(os.Getpid(), "Mon Jan  1 00:00:00 2001") {
		t.Fatal("시작 시각이 다르면 거짓")
	}
	if proc.Same(0, st) || proc.Same(-1, "") {
		t.Fatal("pid 0·음수는 거짓")
	}
	if !proc.SameStart("a  b", "a b", nil) || proc.SameStart("a", "b", nil) || !proc.SameStart("a", "", nil) || !proc.SameStart("a", "b", os.ErrDeadlineExceeded) {
		t.Fatal("SameStart: 빈칸 수 무관, 못 잼은 참, 다름은 거짓")
	}
	if proc.FromUTC("x") != "" {
		t.Fatal("못 풀면 빈 값")
	}
}
