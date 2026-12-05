package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/hcjson"
)

func TestStoppedStartingBlockedGrace(t *testing.T) {
	nowMs := time.Now().UnixMilli()
	cases := []struct {
		name       string
		status     string
		turn       string
		wstart     int64
		getBody    string
		getRC      int
		wantAlert  bool
		wantGetCnt int
	}{
		{
			name:       "turn0_blocked_within_start_wait_suppressed",
			status:     "blocked",
			turn:       "0",
			wstart:     60,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","kind":"auth","msg":"Sign in required","state":"blocked"},"turn":0}`, nowMs-4_000),
			wantAlert:  false,
			wantGetCnt: 1,
		},
		{
			name:       "turn0_blocked_already_recovered_to_working",
			status:     "blocked",
			turn:       "0",
			wstart:     60,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"working"},"turn":0}`, nowMs-90_000),
			wantAlert:  false,
			wantGetCnt: 1,
		},
		{
			name:       "turn0_blocked_past_start_wait_alerts",
			status:     "blocked",
			turn:       "0",
			wstart:     60,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","kind":"auth","msg":"Sign in required","state":"blocked"},"turn":0}`, nowMs-65_000),
			wantAlert:  true,
			wantGetCnt: 1,
		},
		{
			name:       "turn0_blocked_remote_clock_slightly_ahead_suppressed",
			status:     "blocked",
			turn:       "0",
			wstart:     60,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"blocked"},"turn":0}`, nowMs+5_000),
			wantAlert:  false,
			wantGetCnt: 1,
		},
		{
			name:       "turn0_blocked_bogus_far_future_created_ms_alerts",
			status:     "blocked",
			turn:       "0",
			wstart:     60,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"blocked"},"turn":0}`, nowMs+300_000),
			wantAlert:  true,
			wantGetCnt: 1,
		},
		{
			name:       "turn0_blocked_flipped_to_error_alerts",
			status:     "blocked",
			turn:       "0",
			wstart:     60,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"error"},"turn":0}`, nowMs-3_000),
			wantAlert:  true,
			wantGetCnt: 1,
		},
		{
			name:       "turn0_blocked_flipped_to_finished_alerts",
			status:     "blocked",
			turn:       "0",
			wstart:     60,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"finished","turn":0}`, nowMs-3_000),
			wantAlert:  true,
			wantGetCnt: 1,
		},
		{
			name:       "turn0_blocked_get_fails_alerts",
			status:     "blocked",
			turn:       "0",
			wstart:     60,
			getRC:      1,
			wantAlert:  true,
			wantGetCnt: 1,
		},
		{
			name:       "turn0_blocked_missing_created_ms_alerts",
			status:     "blocked",
			turn:       "0",
			wstart:     60,
			getBody:    `{"address":"m1/t1","cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"blocked"},"turn":0}`,
			wantAlert:  true,
			wantGetCnt: 1,
		},
		{
			name:       "turn1_blocked_immediate_no_hc_get",
			status:     "blocked",
			turn:       "1",
			wstart:     60,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"blocked"},"turn":1}`, nowMs-3_000),
			wantAlert:  true,
			wantGetCnt: 0,
		},
		{
			name:       "turn0_blocked_start_wait_zero_immediate_no_hc_get",
			status:     "blocked",
			turn:       "0",
			wstart:     0,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"blocked"},"turn":0}`, nowMs-3_000),
			wantAlert:  true,
			wantGetCnt: 0,
		},
		{
			name:       "turn0_error_immediate_no_hc_get",
			status:     "error",
			turn:       "0",
			wstart:     60,
			getBody:    fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"error"},"turn":0}`, nowMs-3_000),
			wantAlert:  true,
			wantGetCnt: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			ed := filepath.Join(d, "ev")
			if err := os.MkdirAll(ed, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(ed, "lanes.tsv"), []byte("m1/t1\tw1\t-\tfill\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			getFile := filepath.Join(d, "get.json")
			if err := os.WriteFile(getFile, []byte(tc.getBody+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			logFile := filepath.Join(d, "get.log")
			hcScript := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = get ]; then\n  echo \"$*\" >> '%s'\n  if [ %d -ne 0 ]; then exit %d; fi\n  exec cat '%s'\nfi\nexit 1\n", logFile, tc.getRC, tc.getRC, getFile)
			if err := os.WriteFile(filepath.Join(d, "hc"), []byte(hcScript), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", d+":"+os.Getenv("PATH"))
			getMemo = nil

			lsJSON := fmt.Sprintf(`{"terminals":[{"address":"m1/t1","cwd":"/w","name":"w1","state":"live","status":%q,"turn":%s}]}`, tc.status, tc.turn)
			tls, err := hcjson.ParseList([]byte(lsJSON))
			if err != nil {
				t.Fatalf("ParseList: %v", err)
			}
			e := &ev{
				ed:     ed,
				all:    true,
				lsok:   true,
				tls:    tls,
				wstart: tc.wstart,
				cur:    filepath.Join(d, "seen"),
			}
			got := e.stopped(nil, nil)
			if tc.wantAlert && len(got) != 1 {
				t.Fatalf("멈춤 1건 기대, 실제=%v", got)
			}
			if !tc.wantAlert && len(got) != 0 {
				t.Fatalf("멈춤 미발송 기대, 실제=%v", got)
			}
			if tc.wantAlert && !strings.Contains(got[0], "\t멈춤\t-\t"+tc.status+" turn "+tc.turn) {
				t.Fatalf("멈춤 형식 불일치: %q", got[0])
			}
			b, _ := os.ReadFile(logFile)
			cnt := 0
			for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				if ln != "" {
					cnt++
				}
			}
			if cnt != tc.wantGetCnt {
				t.Fatalf("hc get 호출 횟수=%d, 기대=%d (log=%q)", cnt, tc.wantGetCnt, string(b))
			}
		})
	}
}

func TestStoppedStartingBlockedSeenAndRetry(t *testing.T) {
	d := t.TempDir()
	ed := filepath.Join(d, "ev")
	if err := os.MkdirAll(ed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ed, "lanes.tsv"), []byte("m1/t1\tw1\t-\tfill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	getFile := filepath.Join(d, "get.json")
	logFile := filepath.Join(d, "get.log")
	hcScript := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = get ]; then\n  echo \"$*\" >> '%s'\n  exec cat '%s'\nfi\nexit 1\n", logFile, getFile)
	if err := os.WriteFile(filepath.Join(d, "hc"), []byte(hcScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	getMemo = nil

	lsJSON := `{"terminals":[{"address":"m1/t1","cwd":"/w","name":"w1","state":"live","status":"blocked","turn":0}]}`
	tls, err := hcjson.ParseList([]byte(lsJSON))
	if err != nil {
		t.Fatalf("ParseList: %v", err)
	}
	cur := filepath.Join(d, "seen")
	e := &ev{ed: ed, all: true, lsok: true, tls: tls, wstart: 60, cur: cur}

	// 1) 기동 직후(5초): 유예 — 알림 안 함, seen도 안 적힘
	nowMs := time.Now().UnixMilli()
	if err := os.WriteFile(getFile, []byte(fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"blocked"},"turn":0}`, nowMs-5_000)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := e.stopped(nil, nil); len(got) != 0 {
		t.Fatalf("기동 유예 중 알림 기대 안 함: %v", got)
	}
	if _, err := os.Stat(cur); !os.IsNotExist(err) {
		t.Fatalf("기동 유예 중 seen 파일이 생기면 안 됨")
	}

	// 2) 기동 유예 만료 뒤(70초)에도 여전히 blocked: 알림
	if err := os.WriteFile(getFile, []byte(fmt.Sprintf(`{"address":"m1/t1","created_ms":%d,"cwd":"/w","name":"w1","pid":12,"state":"live","status":{"app":"cli","state":"blocked"},"turn":0}`, nowMs-70_000)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := e.stopped(nil, nil); len(got) != 1 || !strings.Contains(got[0], "\t멈춤\t-\tblocked turn 0") {
		t.Fatalf("유예 만료 뒤 멈춤 1건 기대: %v", got)
	}

	// 3) 이미 seen에 기록됐으면 다음 바퀴는 hc get도 안 부르고 건너뜀
	if err := os.WriteFile(cur, []byte("멈춤\tt1\tw1\tblocked turn 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(logFile)
	if got := e.stopped(nil, nil); len(got) != 0 {
		t.Fatalf("이미 보낸 blocked turn 0은 건너뜀 기대: %v", got)
	}
	if b, _ := os.ReadFile(logFile); len(b) != 0 {
		t.Fatalf("이미 seen인데 hc get이 호출됨: %q", string(b))
	}
}
