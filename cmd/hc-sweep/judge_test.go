package main

// ht-ctl-smalls(2026-11-30): 받은편지 레인 보호(이 기계 hc-fill 대기열에 결과를 아직 안 되돌린 up 줄이면 R2로 안 닫음)를 지웠다.
// 되돌려 주기는 레인 기계의 보고 파일을 읽어(hc-fill inbFix) 터미널이 닫혀도 다 쓴 보고는 가고, 보호는 이 기계 대기열만 봐서 대기열 기계의
// 레인에만 먹었다. 대기열 기계에서 도는 받은편지 레인도 다른 hc-fill 레인처럼 쉰 지 30분이면 R2(쓸기 한 바퀴를 가짜 hc로 — dry-run)

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSweepInboxLaneLikeOtherLanes(t *testing.T) {
	d := t.TempDir()
	h, bin := filepath.Join(d, "home"), filepath.Join(d, "bin")
	for _, p := range []string{filepath.Join(h, ".local", "share", "hc-fill"), bin} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 이 기계 대기열에 결과를 아직 안 되돌린(up) 받은편지 줄 — 이 레인 이름·주소
	q := "inb-lane\tp\t/b\t-\t-\tup\tm\tt5\t-\t2026\treq1:/in/done/inb-lane.md#r1-abcdef\n"
	if err := os.WriteFile(filepath.Join(h, ".local", "share", "hc-fill", "queue.tsv"), []byte(q), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	// Claude가 아닌 CLI(세션 자료 없음 → 쉼 판정은 규칙 그대로)·작업 트리 없음(사라진 폴더)·쉰 지 31분·화면에 배경 실행 없음
	get := `{"address":"t5","name":"inb-lane","state":"live","agent":"codex","status":{"state":"done","app":"codex"},"parent":null,` +
		`"labels":{"hc-lane":"1"},"created_ms":` + strconv.FormatInt(now-2*3600_000, 10) + `,"status_ms":` + strconv.FormatInt(now-31*60_000, 10) +
		`,"turn":5,"cwd":"` + filepath.Join(d, "gone") + `"}`
	hc := "#!/bin/sh\ncase \"$1 $2\" in\n  \"get t5\") echo '" + get + "' ;;\n  \"read t5\") printf '결과: 고침 abc\\n> \\n' ;;\n  *) exit 1 ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "hc"), []byte(hc), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HOME", h)
	t.Setenv("HC_FILL_DATA", filepath.Join(h, ".local", "share", "hc-fill")) // 옛 보호가 읽던 자리(home 전역은 시작 때 정해져 HOME으로는 안 바뀜)
	oldT, oldL, oldLim := tasksDir, laneDir, lim
	t.Cleanup(func() { tasksDir, laneDir, lim = oldT, oldL, oldLim })
	tasksDir, laneDir, lim = filepath.Join(h, ".claude-tasks"), filepath.Join(d, "lane"), limits{30, 30, 360}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	sweepTerminals([]any{map[string]any{"address": "t5", "name": "inb-lane", "state": "live", "status": "done", "agent": "codex"}}, true)
	os.Stdout = old
	w.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if out := string(b); !strings.Contains(out, "닫을 것: R2 t5 inb-lane") || strings.Contains(out, "되돌려 주기 전") {
		t.Fatalf("대기열 up 받은편지 레인이 다른 레인과 다르게 남음:\n%s", out)
	}
}
