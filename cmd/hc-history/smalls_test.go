package main

// hc-history 첫 실물(2026-12-03 지휘 맥 backfill)에서 본 잘못 셋 — sh 없는 기계, 날짜 가르기 시간대, 하위 명령 --help

import (
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"

	"herdr-tools/internal/helptext"
)

// fakeHCWin: fakeHC 앞에 선다 — --on win은 Windows(cmd /c ver만 답하고 그 밖은 hc가 sh·uname을 못 띄운 꼴 spawn_failed, 종료 1),
// --on flaky는 닿지 않은 꼴(connect_failed, 종료 1), 그 밖은 fakeHC 그대로
const fakeHCWin = `#!/bin/sh
for a; do
  case $a in
  win) case "$*" in *"-- cmd /c ver") printf '\r\nMicrosoft Windows [Version 10.0.26100.4349]\r\n'; exit 0 ;; esac
    echo '{"error":{"hint":"check the program","kind":"spawn_failed","message":"cannot start sh: program not found"}}' >&2; exit 1 ;;
  flaky) echo '{"error":{"hint":"","kind":"connect_failed","message":"connection reset by peer"}}' >&2; exit 1 ;;
  lxspawn) case "$*" in *"-- uname -s") echo Linux; exit 0 ;; esac
    echo '{"error":{"hint":"check the program","kind":"spawn_failed","message":"cannot start sh: No such file or directory (os error 2)"}}' >&2; exit 1 ;;
  esac
done
exec "$(dirname "$0")/hc-real" "$@"
`

func fakeHCBin(t *testing.T, machinesJSON string) {
	t.Helper()
	root, bin := t.TempDir(), t.TempDir()
	writeFile(t, bin+"/hc-real", fakeHC)
	writeFile(t, bin+"/hc", fakeHCWin)
	for _, f := range []string{"/hc-real", "/hc"} {
		if err := os.Chmod(bin+f, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_HC_ROOT", root)
	writeFile(t, root+"/machines.json", machinesJSON)
	writeFile(t, root+"/m1/"+fEv, "2026-12-02T09:00:00Z\tm1\tt1\tlane-x\t완료\tabc\t끝\n")
}

// sh 없는 기계(기계 OS 등록부가 Windows)는 원래 기록이 없는 곳 — 「건너뜀」으로 적고 못 넣은 대수·종료 코드에 넣지 않는다(herdr-sync·hc-fill과 같은 판정 machineos)
func TestBackfillWindowsSkipped(t *testing.T) {
	setup(t)
	fakeHCBin(t, `{"machines":[{"name":"m1","state":"connected"},{"name":"ctl","state":"connected"},{"name":"win","state":"connected"}]}`)
	o, e, rc := call(t, "", "backfill")
	if rc != 0 || !strings.Contains(o, "win: 건너뜀 (sh 없음 — Windows 등)") || strings.Contains(o, "못 넣음") || e != "" ||
		!strings.Contains(o, "m1: 넣음") {
		t.Fatalf("backfill: 종료 %d\n%s\n%s", rc, o, e)
	}
}

// 진짜 연결 실패는 지금처럼 「못 넣음」·종료 1(sh 없음과 섞이지 않는다)
func TestBackfillConnectFailStillBad(t *testing.T) {
	setup(t)
	fakeHCBin(t, `{"machines":[{"name":"win","state":"connected"},{"name":"flaky","state":"connected"}]}`)
	o, e, rc := call(t, "", "backfill")
	if rc != 1 || !strings.Contains(o, "flaky: 못 넣음") || !strings.Contains(o, "connect_failed") ||
		!strings.Contains(o, "win: 건너뜀") || !strings.Contains(e, "1곳을 못 넣었다") {
		t.Fatalf("backfill: 종료 %d\n%s\n%s", rc, o, e)
	}
}

// ht-machine-os: sh 없음 꼴 오류 글이어도 기계 OS 등록부가 Windows가 아닌 기계(uname이 Linux)는 건너뜀이 아니라 못 넣음·종료 1
func TestBackfillSpawnFailOnLinuxIsBad(t *testing.T) {
	setup(t)
	fakeHCBin(t, `{"machines":[{"name":"lxspawn","state":"connected"}]}`)
	o, e, rc := call(t, "", "backfill")
	if rc != 1 || !strings.Contains(o, "lxspawn: 못 넣음") || strings.Contains(o, "lxspawn: 건너뜀") {
		t.Fatalf("backfill: 종료 %d\n%s\n%s", rc, o, e)
	}
}

// 날짜 가르기는 이 기계 시간대 — TZ=Asia/Seoul에서 2026-12-01T15:30:00Z 착지는 12-02 하루(UTC로 가르면 12-01). 머리에 시간대를 적는다
func TestNamedQueriesLocalDate(t *testing.T) {
	setup(t)
	t.Setenv("TZ", "Asia/Seoul") // 자식 sqlite3에만 먹는다(이 시험 안에서만)
	// 병합기 일지 13칸(fxMerges와 같은 꼴) — UTC로는 12-01, 서울로는 12-02 00:30
	in := ""
	for i, r := range [][3]string{{"착지", shaA, "착지"}, {"돌려보냄", "-", "검증 실패"}} {
		in += fmt.Sprintf("ctl\t%s\t2026-12-01T15:30:00Z\t179600000%d-lane-a\tlane-a\tid%d\tj%d\t2026-12-01T15:00:00Z\t1\t2026-12-01T15:20:00Z\t2026-12-01T15:30:00Z\t%s\t%s\t%s\t/c\n",
			fMj, i, i, i, r[0], r[1], r[2])
	}
	if _, e, rc := call(t, in, "ingest"); rc != 0 {
		t.Fatalf("ingest: %s", e)
	}
	if r := askJSON(t, "SELECT count(*) AS n FROM merges"); r[0]["n"] != float64(2) {
		t.Fatalf("일지 줄이 안 들었다: %v", r)
	}
	o, e, rc := call(t, "", "ask", "--q", "lands-day")
	if want := "날짜(이 기계 시간)\t착지\t반송\n2026-12-02\t1\t1\n"; rc != 0 || o != want {
		t.Errorf("lands-day: 종료 %d %s\n%q\n바람 %q", rc, e, o, want)
	}
	o, e, rc = call(t, "", "ask", "--q", "land-time")
	if !strings.HasPrefix(o, "프로젝트\t날짜(이 기계 시간)\t착지\t") || !strings.Contains(o, "\t2026-12-02\t1\t") || rc != 0 {
		t.Errorf("land-time: 종료 %d %s\n%s", rc, e, o)
	}
}

// 하위 명령마다 --help·-h는 그 명령의 도움말 조각(help/<명령>.txt)과 종료 0 — sqlite3가 없어도. 명령과 조각은 짝이다
func TestSubHelp(t *testing.T) {
	setup(t)
	t.Setenv("PATH", t.TempDir())
	names := map[string]bool{}
	for _, n := range helptext.Names(helpFS, "help") {
		if n != "usage" {
			names[n] = true
		}
	}
	for c := range cmds {
		if !names[c] {
			t.Errorf("명령 %s의 도움말 조각 help/%s.txt가 없다", c, c)
		}
		delete(names, c)
		want, err := fs.ReadFile(helpFS, "help/"+c+".txt")
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range []string{"--help", "-h"} {
			if o, e, rc := call(t, "", c, h); rc != 0 || o != string(want) || e != "" {
				t.Errorf("%s %s: 종료 %d %q %q", c, h, rc, o, e)
			}
		}
	}
	for n := range names {
		t.Errorf("도움말 조각 %s에 맞는 명령이 없다", n)
	}
}
