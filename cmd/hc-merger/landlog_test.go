package main

// ht-land-fail-logs: 착지 로그의 「실패 줄」 묶음 → 반송 글 요약(landlog.go). 실제 착지(hc-lane land)·병합기를 함께 돌리는 시험은
// tests/merger/landfail_test.go

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func writeLog(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "공백 있는 폴더", "land.log")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o666); err != nil {
		t.Fatal(err)
	}
	return p
}

// 병합기 기계 착지: 마지막 묶음만(앞 실행의 묶음은 버림), 폴더 경로는 「 (」 앞까지(빈칸 든 경로 그대로)
func TestLandFailsLocal(t *testing.T) {
	lg := writeLog(t, `hc-lane land: 실패 줄(로그에서 — 검증 로그 묶음 먼저 [묶음], 최대 120줄·묶음마다 30줄):
--- FAIL: TestOld (0.01s)
hc-lane land: 전체 로그 /s/old.log
noise
hc-lane land: 실패 줄(로그에서 — 검증 로그 묶음 먼저 [묶음], 최대 120줄·묶음마다 30줄):
[go-test-s1] --- FAIL: TestA (0.01s)
[go-test-s3] --- FAIL: TestB (0.02s)
✗ go-test 실패 (3초)
hc-lane land: 검증 로그 폴더 /st/land-logs/l-20261201.qa/2026-12-01/herdr-verify-1 2 (로그만 남김 — 원래 /w/c/.qa/x)
hc-lane land: 전체 로그 /st/land-logs/l-20261201.log
hc-lane: land: 검증 실패, push하지 않았다
`)
	fails, dirs := landFails(lg)
	if strings.Join(fails, "|") != "[go-test-s1] --- FAIL: TestA (0.01s)|[go-test-s3] --- FAIL: TestB (0.02s)|✗ go-test 실패 (3초)" {
		t.Fatalf("마지막 묶음만: %q", fails)
	}
	if len(dirs) != 1 || dirs[0] != "/st/land-logs/l-20261201.qa/2026-12-01/herdr-verify-1 2" {
		t.Fatalf("폴더(빈칸 든 경로): %q", dirs)
	}
	n := failNote(lg, 600)
	if want := " · 실패 줄 3개(묶음 go-test-s1·go-test-s3): go-test-s1 TestA / go-test-s3 TestB / ✗ go-test 실패 (3초), 검증 로그 폴더 /st/land-logs/l-20261201.qa/2026-12-01/herdr-verify-1 2"; n != want {
		t.Fatalf("요약\n받음 %q\n바람 %q", n, want)
	}
}

// 워커 착지: 병합기 로그에 붙인 워커 로그 끝 뒤 「워커 착지 로그 <기계>:<경로>」 — 폴더는 그 기계의 것(「<기계>:<경로>」)
func TestLandFailsWorker(t *testing.T) {
	lg := writeLog(t, `hc-lane merger: 착지를 w1(/c)에서 돌린다 — 차례 0123abcd
...끝 256KB...
hc-lane land: 실패 줄(로그에서 — 검증 로그 묶음 먼저 [묶음], 최대 120줄·묶음마다 30줄):
[go-test-s2] --- FAIL: TestW (0.01s)
hc-lane land: 검증 로그 폴더 /h/st/land-logs/x.qa/2026-12-01/herdr-verify-9 (로그만 남김 — 원래 /c.land-wt/0123abcd0123/.qa/x)
hc-lane land: 전체 로그 /h/st/land-logs/x.log

hc-lane merger: 워커 착지 로그 w1:/c.land-wt/0123abcd0123.log
hc-lane merger: 워커 착지 로그 w2:/other.log
`)
	_, dirs := landFails(lg)
	if len(dirs) != 1 || dirs[0] != "w1:/h/st/land-logs/x.qa/2026-12-01/herdr-verify-9" {
		t.Fatalf("워커 폴더는 「<기계>:<경로>」(뒤 다른 워커 줄은 안 덧붙임): %q", dirs)
	}
	if n := failNote(lg, 600); !strings.Contains(n, "go-test-s2 TestW") || !strings.HasSuffix(n, ", 검증 로그 폴더 w1:/h/st/land-logs/x.qa/2026-12-01/herdr-verify-9") {
		t.Fatalf("요약: %q", n)
	}
}

// 옛 판 착지(판이 섞이는 동안): 묶음 이름 없는 옛 머리·줄도 읽는다. 묶음이 없거나 비었으면(충돌·push 실패) 요약 없음
func TestLandFailsOldAndEmpty(t *testing.T) {
	lg := writeLog(t, "hc-lane land: 실패 줄(로그에서, 최대 40줄):\n--- FAIL: TestOld (0.01s)\nFAIL\texample.com/p\t0.2s\nhc-lane land: 검증 로그 폴더 /w/.qa/d/herdr-verify-1\nhc-lane land: 전체 로그 /x\n")
	if n := failNote(lg, 600); n != " · 실패 줄 2개: TestOld·FAIL example.com/p, 검증 로그 폴더 /w/.qa/d/herdr-verify-1" {
		t.Fatalf("옛 판: %q", n)
	}
	for _, body := range []string{"hc-lane land: 실패 줄(로그에서, 최대 40줄):\nhc-lane land: 전체 로그 /x\n", "CONFLICT x\n", ""} {
		if n := failNote(writeLog(t, body), 600); n != "" {
			t.Fatalf("실패 줄 없음 → 빈 값: %q (%q)", n, body)
		}
	}
	if n := failNote("/없는/로그", 600); n != "" {
		t.Fatalf("못 읽음 → 빈 값: %q", n)
	}
}

// 한 묶음의 실패가 많아도 다른 묶음의 시험이 보인다(돌아가며 채움), 자리(room) 안, 넘친 수는 「·+k」
func TestFailNoteFair(t *testing.T) {
	var b strings.Builder
	b.WriteString("hc-lane land: 실패 줄(로그에서 — 검증 로그 묶음 먼저 [묶음], 최대 120줄·묶음마다 30줄):\n")
	for i := 0; i < 30; i++ {
		b.WriteString("[go-test-s1] --- FAIL: TestOneLongName" + strings.Repeat("x", i%3) + itoa64(int64(i)) + " (0.01s)\n")
	}
	b.WriteString("[go-test-s2] --- FAIL: TestTwo (0.01s)\n[go-test-s3] --- FAIL: TestThree (0.01s)\n")
	b.WriteString("hc-lane land: 검증 로그 폴더 " + strings.Repeat("/long", 40) + " (로그만 남김)\n")
	lg := writeLog(t, b.String())
	for _, room := range []int{160, 300, 500} {
		n := failNote(lg, room)
		if len(n) > room {
			t.Fatalf("자리 %d 넘음(%d): %q", room, len(n), n)
		}
		if !strings.Contains(n, "실패 줄 32개(묶음 go-test-s1·go-test-s2·go-test-s3)") || !strings.Contains(n, "go-test-s2 TestTwo") ||
			!regexp.MustCompile(`TestOneLongName[x]*\d+·\+\d+ /`).MatchString(n) {
			t.Fatalf("자리 %d — 묶음 이름(머리)·뒤 묶음 시험·넘친 수: %q", room, n)
		}
		// 가장 좁은 자리(반송 글의 바닥 160)에서는 머리의 묶음 이름까지만 꼭 — 못 넣은 묶음은 「외 <k>줄」
		if room >= 300 && !strings.Contains(n, "go-test-s3 TestThree") || room < 300 && !strings.Contains(n, "go-test-s3 TestThree") && !strings.HasSuffix(n, " / 외 1줄") {
			t.Fatalf("자리 %d — 셋째 묶음 시험 또는 「외 1줄」: %q", room, n)
		}
		if strings.Contains(n, "검증 로그 폴더") {
			t.Fatalf("자리 %d — 긴 폴더는 자리가 없으면 뺀다(로그에 있다): %q", room, n)
		}
	}
}

// 반송 글: 요약은 로그 경로 뒤에 빈칸으로 — hc-fill이 경로를 「, 로그 (\S+)」로 그대로 읽는다(cmd/hc-fill reland.go relandLog)
func TestFailNoteKeepsLogPath(t *testing.T) {
	lg := writeLog(t, "hc-lane land: 실패 줄(로그에서, 최대 40줄):\n--- FAIL: TestX (0.01s)\n")
	lgNoSpace := filepath.Join(t.TempDir(), "m.log")
	if err := os.Rename(lg, lgNoSpace); err != nil {
		t.Fatal(err)
	}
	ob := "병합기: 착지 실패(종료 1) — …, 로그 " + lgNoSpace
	ob += failNote(lgNoSpace, max(160, 880-len(ob)))
	m := regexp.MustCompile(`, 로그 (\S+)`).FindStringSubmatch(ob)
	if m == nil || m[1] != lgNoSpace || !strings.HasSuffix(ob, " · 실패 줄 1개: TestX") {
		t.Fatalf("경로 읽기·요약: %q", ob)
	}
}
