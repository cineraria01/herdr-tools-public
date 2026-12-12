package main

// S5(2026-12-12 ht-audit-fix-1212): 읽은 뒤 바꿔 넣기 전에 다른 프로그램(Claude Code)이 settings.json을 고치면 그 변경을 덮지 않는다 —
// 쓰기 직전 다시 읽어 읽을 때 내용과 다르면 쓰지 않고 종료 1(다음 실행이 다시 합친다)

import (
	"os"
	"os/exec"
	"testing"

	ct "herdr-tools/internal/clitest"
	"herdr-tools/internal/ojson"
	"herdr-tools/internal/proc"
)

const fix1212hbChild = "FIX1212HB_STALE_DIR"

func TestFixHbSettingsChangedAfterRead(t *testing.T) {
	if d := os.Getenv(fix1212hbChild); d != "" { // 자식: 읽을 때 내용이 {"a":1}이었다고 하고 쓴다 — 바뀌었으면 die1(종료 1)로 끝나야
		work, err := ojson.Parse([]byte(`{"a":3}`))
		if err != nil {
			t.Fatal(err)
		}
		writeSettings(d+"/settings.json", d+"/st", []byte(`{"a":1}`+"\n"), work)
		os.Exit(0)
	}
	run := func(now string) (int, string) {
		d := ct.TempDir(t)
		ct.Put(t, d+"/settings.json", now)
		c := exec.Command(os.Args[0], "-test.run=^TestFixHbSettingsChangedAfterRead$")
		c.Env = append(os.Environ(), fix1212hbChild+"="+d)
		out, err := c.CombinedOutput()
		if err != nil && proc.Code(err) == 0 {
			t.Fatalf("자식 실행 실패: %v %s", err, out)
		}
		return proc.Code(err), ct.Read(d + "/settings.json")
	}
	if rc, got := run(`{"a":2}` + "\n"); rc != 1 || got != `{"a":2}`+"\n" {
		t.Errorf("읽은 뒤 바뀐 설정: 종료 %d·내용 %q — 1·그대로여야", rc, got)
	}
	if rc, got := run(`{"a":1}` + "\n"); rc != 0 || canon(got) != canon(`{"a":3}`) {
		t.Errorf("읽을 때와 같은 설정: 종료 %d·내용 %q — 0·새 값이어야", rc, got)
	}
}
