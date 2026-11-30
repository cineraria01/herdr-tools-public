package main

// ht-land-fail-logs: 실패 때 남긴 검증 로그 폴더(<착지 로그>.qa, keepQa)는 착지 로그와 같은 기한(15일)에 폴더째 지운다(llogInit),
// 남길 때는 로그(*.log·*.rc)만 — 큰 증거(브라우저 캡처 등)는 베끼지 않는다

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLandKeepSweep(t *testing.T) {
	st := t.TempDir()
	t.Setenv("XDG_STATE_HOME", st)
	t.Setenv("HC_LANE", "l-k")
	ld := st + "/hc-lane/land-logs"
	old, young := ld+"/l-a-1.qa/2026-11-01/herdr-verify-1", ld+"/l-b-2.qa/2026-11-30/herdr-verify-2"
	for _, d := range []string{old, young} {
		if err := os.MkdirAll(d, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(d+"/go-test.log", []byte("--- FAIL: TestX\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-16 * 24 * time.Hour)
	for _, p := range []string{ld + "/l-a-1.qa", old + "/go-test.log"} {
		if err := os.Chtimes(p, past, past); err != nil {
			t.Fatal(err)
		}
	}
	young10 := time.Now().Add(-10 * 24 * time.Hour)
	if err := os.Chtimes(young+"/go-test.log", past, past); err != nil { // 안의 파일이 오래돼도 폴더가 기한 안이면 통째로 둔다
		t.Fatal(err)
	}
	if err := os.Chtimes(ld+"/l-b-2.qa", young10, young10); err != nil {
		t.Fatal(err)
	}
	llogInit()
	if _, err := os.Stat(ld + "/l-a-1.qa"); !os.IsNotExist(err) {
		t.Fatalf("15일 넘은 남긴 폴더는 폴더째 지움: %v", err)
	}
	if _, err := os.Stat(young + "/go-test.log"); err != nil {
		t.Fatalf("기한 안 남긴 폴더는 안의 로그까지 그대로: %v", err)
	}
	if llog == "" || filepath.Dir(llog) != ld {
		t.Fatalf("착지 로그 자리: %q", llog)
	}
}

func TestLandKeepLogsOnly(t *testing.T) {
	st := t.TempDir()
	t.Setenv("XDG_STATE_HOME", st)
	t.Setenv("HC_LANE", "l-k")
	wt := t.TempDir()
	t.Chdir(wt)
	d := ".qa/2026-12-01/herdr-verify-1-2"
	for p, body := range map[string]string{"go-test-s1.log": "--- FAIL: TestA\n", "go-test.rc": "1 3\n", "smoke/shot.png": "png",
		"smoke/run.log": "✗ x\n", "go-split.note": "n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(d, p)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, p), []byte(body), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	llogInit()
	k, big, err := keepQa(d)
	if err != nil || big != 0 {
		t.Fatalf("keepQa: %v %d", err, big)
	}
	if want := llog[:len(llog)-len(".log")] + ".qa/2026-12-01/herdr-verify-1-2"; k != want {
		t.Fatalf("남긴 자리 %q ≠ %q", k, want)
	}
	for p, want := range map[string]bool{"go-test-s1.log": true, "go-test.rc": true, "smoke/run.log": true, "smoke/shot.png": false, "go-split.note": false} {
		if _, err := os.Stat(filepath.Join(k, p)); (err == nil) != want {
			t.Fatalf("%s 남김 %v 이어야: %v", p, want, err)
		}
	}
	if err := os.RemoveAll(filepath.Join(wt, ".qa")); err != nil { // 착지 작업 트리를 치움
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(k, "go-test-s1.log")); err != nil || string(b) != "--- FAIL: TestA\n" {
		t.Fatalf("작업 트리를 치운 뒤에도 남김: %q %v", b, err)
	}
}
