package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// jsonRows: 문장마다 배열이 이어진 흐름·null·수 글자·탭·줄바꿈·한글·빈 값. 사람용 탭 꼴(3.54의 따옴표 감싼 것)은 읽지 않고 오류다
func TestJSONRows(t *testing.T) {
	in := "[{\"a\":1,\"f\":25.0,\"n\":null,\"s\":\"x y\",\"e\":\"\",\"q\":\"a\\\"b\\\\\",\"t\":\"\\t\",\"nl\":\"\\n\",\"k\":\"한\",\"big\":1.0e+20}]\n" +
		"[{\"a\":2,\"f\":0.1,\"n\":3,\"s\":\"\",\"e\":\"z\",\"q\":\"'); DROP TABLE x;--\",\"t\":\"\",\"nl\":\"\",\"k\":\"\",\"big\":0}]\n"
	cols, rows, err := jsonRows([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "f", "n", "s", "e", "q", "t", "nl", "k", "big"}; !reflect.DeepEqual(cols, want) {
		t.Errorf("칸: %q", cols)
	}
	want := [][]string{{"1", "25.0", "", "x y", "", `a"b\`, "\t", "\n", "한", "1.0e+20"}, {"2", "0.1", "3", "", "z", "'); DROP TABLE x;--", "", "", "", "0"}}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("줄: %q", rows)
	}
	if c, r, err := jsonRows(nil); err != nil || c != nil || r != nil {
		t.Errorf("빈 출력: %q %q %v", c, r, err)
	}
	for _, bad := range []string{"b\traw\t\"x y\"\t\"한\"\t\"\"\n", "a\tb\n1\t2\n", "[{\"a\":1}", "{\"a\":1}"} {
		if _, _, err := jsonRows([]byte(bad)); err == nil {
			t.Errorf("%q를 읽었다", bad)
		}
	}
}

// 판과 상관없음: sqlite3에 사람용 꼴(-header·-tabs·.mode tabs …)을 부탁하면 실패하는 가짜를 앞에 두고도 ingest·who·ask가 같게 돈다 —
// 3.54(맥)는 탭 꼴에서 공백·한글·빈 값을 따옴표로 감싸고 -header -tabs 차례면 머리 줄도 없어 반송된 적이 있다(병합기 d0e16b05)
func TestSqliteJSONOnly(t *testing.T) {
	real, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 없음")
	}
	setup(t)
	fixtureState(t)
	bin := t.TempDir()
	writeFile(t, filepath.Join(bin, "sqlite3"), `#!/bin/sh
for a in "$@"; do case "$a" in -header|-tabs|-csv|-list|-line|-column|-quote|-ascii|-box|-markdown|-table|-html|-separator)
  echo "가짜 sqlite3: 사람용 꼴 $a" >&2; exit 9;; esac; done
in=$(cat)
case "$in" in *".mode tabs"*|*".mode list"*|*".header"*) echo "가짜 sqlite3: 사람용 꼴(점 명령)" >&2; exit 9;; esac
printf '%s\n' "$in" | exec "$REAL_SQLITE3" "$@"
`)
	if err := os.Chmod(filepath.Join(bin, "sqlite3"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REAL_SQLITE3", real)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ingestAll(t)
	if o, e, rc := call(t, "", "who", "lane-b"); rc != 0 || !strings.Contains(o, "!! 감사 없음 !!") {
		t.Errorf("who: %d %s %s", rc, o, e)
	}
	if o, e, rc := call(t, "", "ask", "--q", "lands-day"); rc != 0 || !strings.HasPrefix(o, "날짜(이 기계 시간)\t착지\t반송\n") {
		t.Errorf("ask: %d %q %s", rc, o, e)
	}
	if o, e, rc := call(t, "", "ask", "SELECT '' AS e, 'x y' AS s, '한' AS k, NULL AS n"); rc != 0 || o != "e\ts\tk\tn\n\tx y\t한\t\n" {
		t.Errorf("ask 빈 값·공백·한글: %d %q %s", rc, o, e)
	}
}

// 가짜 사건·병합기 일지·감사·운영 일지·대기열을 넣은 뒤 who가 작업·감사·병합·반송·착지를 맞게 낸다. 감사 없는 착지는 「감사 없음」
func TestWhoProvenance(t *testing.T) {
	setup(t)
	fixtureState(t)
	ingestAll(t)
	o, e, rc := call(t, "", "who", shaA[:7])
	if rc != 0 {
		t.Fatalf("who: %d %s", rc, e)
	}
	for _, w := range []string{
		shaA[:12] + "  lane-a  (프로젝트 projA)",
		"지휘        tc1",
		"작업 기계   m1 (터미널 t1)",
		"감사        2차 · 마지막 판정 pass · 높음 0 · 중간 0 · 낮음 1 · 기계 m1",
		"병합기 ctl (/c) · 검증 직접 검증 · 검증 기계 없음",
		"반송        1번 — 시험 실패 TestX",
		"PR          #12",
		"착지        2026-12-02T00:30:00Z (기계 ctl)",
		"배포        2026-12-02T00:40:00Z m1=씀 m2=같음",
	} {
		if !strings.Contains(o, w) {
			t.Errorf("who lane-a에 %q가 없다:\n%s", w, o)
		}
	}
	if strings.Count(o, "lane-a") != 1 {
		t.Errorf("병합기 착지와 레인 착지 보고가 두 착지로 나왔다:\n%s", o)
	}
	o, _, rc = call(t, "", "who", "lane-b")
	if rc != 0 {
		t.Fatal(rc)
	}
	for _, w := range []string{"지휘        tc2", "작업 기계   m2", "!! 감사 없음 !!", "검증 미리 검증 · 검증 기계 vm9", "반송        없음", "PR          없음", "배포        없음"} {
		if !strings.Contains(o, w) {
			t.Errorf("who lane-b에 %q가 없다:\n%s", w, o)
		}
	}
	// 「이미 … 에 있음」 정리는 착지로 치지 않는다
	if o, _, rc := call(t, "", "who", "lane-c"); rc != 1 || !strings.Contains(o, "착지 기록 없음") {
		t.Errorf("lane-c: %d %q", rc, o)
	}
	o, _, rc = call(t, "", "who", "--json", shaB[:10])
	var r []map[string]any
	if rc != 0 || json.Unmarshal([]byte(o), &r) != nil || len(r) != 1 || r[0]["lane"] != "lane-b" || r[0]["audit_rounds"] != float64(0) ||
		r[0]["verify_machine"] != "vm9" || r[0]["sha"] != shaB {
		t.Fatalf("who --json: %d %s", rc, o)
	}
	for _, bad := range []string{"x'y", "lane a", "-x", "a;b"} {
		if _, _, rc := call(t, "", "who", bad); rc != 2 {
			t.Errorf("who %q 종료 %d", bad, rc)
		}
	}
}

// 감사 atpfh0e M-1: 직접 착지는 사건에 sha 8자만 남는다 — 전체 sha로 물어도 그 착지가 나오고, 배포 12자와도 이어진다
func TestWhoShortLandingSha(t *testing.T) {
	setup(t)
	full := "1bf93ee9" + strings.Repeat("1", 32) // 40자 — 비밀 꼴 검사에 안 걸리게 실행 중에
	in := "m1\t" + fEv + "\t2026-12-02T03:00:00Z\tm1\tt1\tlane-d\t완료\t" + full + "\tdone\t-\t-\t-\t-\t-\n" +
		"m1\t" + fEv + "\t2026-12-02T03:10:00Z\tm1\tt1\tlane-d\t착지\t" + full[:8] + "\t직접 착지\t-\t-\t-\t-\t-\n"
	if _, e, rc := call(t, in, "ingest"); rc != 0 {
		t.Fatal(e)
	}
	writeFile(t, os.Getenv("HOME")+"/.local/state/herdr-sync/deploy.tsv", "2026-12-02T03:20:00Z\t배포\t0\t"+full[:12]+"\tsrc\tp12\tm1\tm1=씀\n")
	if _, e, rc := call(t, "", "ingest", "--state"); rc != 0 {
		t.Fatal(e)
	}
	for _, a := range []string{full, full[:12], full[:8], full[:7]} {
		o, _, rc := call(t, "", "who", a)
		if rc != 0 || !strings.Contains(o, "lane-d") || !strings.Contains(o, "배포        2026-12-02T03:20:00Z m1=씀") {
			t.Errorf("who %s: %d\n%s", a, rc, o)
		}
	}
	if o, _, rc := call(t, "", "who", "1bf93ee8"+full[8:]); rc != 1 { // 앞 8자가 다른 sha는 안 맞는다
		t.Errorf("다른 sha가 맞았다: %d\n%s", rc, o)
	}
}

// provCols는 보기 provenance의 칸 차례 그대로
func TestProvColsMatchView(t *testing.T) {
	db := setup(t)
	ingestAll(t)
	o, err := sqlRun([]string{"-readonly", "-json"}, db, []string{"SELECT * FROM provenance LIMIT 1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cols, _, err := jsonRows(o)
	if err != nil {
		t.Fatal(err)
	}
	if h := strings.Join(cols, "\t"); h != strings.Join(provCols, "\t") {
		t.Fatalf("보기 칸:\n%s\nprovCols:\n%s", h, strings.Join(provCols, "\t"))
	}
}
