package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// fix1212mSendFx: 보낼 함 하나와 가짜 hc(get은 body, send는 sendBody, 부른 인자는 calls.log). 레인 터미널은 이 기계 t9, 실행 시각 123
func fix1212mSendFx(t *testing.T, body, sendBody string) (*M, string, func() string) {
	t.Helper()
	f := newFx(t)
	m := f.merger()
	bin := t.TempDir()
	log := bin + "/calls.log"
	os.WriteFile(bin+"/hc", []byte("#!/bin/sh\nprintf 'hc %s\\n' \"$1\" >>'"+log+"'\ncase $1 in get) "+body+" ;; send) "+sendBody+" ;; esac\nexit 0\n"), 0o777)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ob := m.mj + "/out/1000000003-y"
	os.WriteFile(ob, []byte("착지\n-\n알림 시험\ny\n-\nbox\nt9\n\n\n123\n-\n"), 0o666)
	return m, ob, func() string { b, _ := os.ReadFile(log); return string(b) }
}

const fix1212mLive = `echo '{"address":"t9","created_ms":123,"cwd":"/r","name":"y","pid":5,"state":"live","status":"working","agent":"claude"}'`

// M2: hc send가 상한을 넘기면(닿았는지 모름) 다음 바퀴에 같은 글을 다시 보내지 않는다 — 보낼 함을 지우고 사건만(이미 적음)
func TestFixMSendTimeoutNotResent(t *testing.T) {
	old := notifyMax
	notifyMax = time.Second
	defer func() { notifyMax = old }()
	m, ob, calls := fix1212mSendFx(t, fix1212mLive, "sleep 5")
	m.send("1000000003-y")
	m.send("1000000003-y")
	if n := strings.Count(calls(), "hc send"); n != 1 {
		t.Fatalf("상한을 넘긴 send는 다시 보내지 않아야(한 번): %d\n%s", n, calls())
	}
	if _, err := os.Stat(ob); err == nil {
		t.Fatal("닿았는지 모르는 send 뒤에는 보낼 함을 지워야(다시 보내면 중복)")
	}
	if _, err := os.Stat(ob + ".try"); err == nil {
		t.Fatal(".try가 남으면 안 된다")
	}
}

// M2 대조: send가 바로 실패하면(0 아닌 종료 — 안 닿음) 지금처럼 다음 바퀴에 다시(.try)
func TestFix1212mSendFailRetried(t *testing.T) {
	m, ob, _ := fix1212mSendFx(t, fix1212mLive, "exit 1")
	m.send("1000000003-y")
	if b, err := os.ReadFile(ob + ".try"); err != nil || strings.TrimSpace(string(b)) != "1" {
		t.Fatalf("안 닿은 send는 다시(.try=1): %q %v", b, err)
	}
}

// M5: hc get 종료 3은 표준 오류의 not_found 오류 객체로 확인된 없음만 끝난 레인 — 다른 오류 객체(machine_unknown 등)·빈 출력은 모름(다시)
func TestFixMSendGetNeedsNotFound(t *testing.T) {
	for _, c := range []struct {
		name, body string
		retry      bool
	}{
		{"not_found", `echo '{"error":{"kind":"not_found","message":"no terminal"}}' >&2; exit 3`, false},
		{"machine_unknown", `echo '{"error":{"kind":"machine_unknown","message":"x"}}' >&2; exit 3`, true},
		{"빈 출력", `exit 3`, true},
		{"끝남 11", `echo '{"address":"t9","created_ms":123,"cwd":"/r","name":"y","pid":5,"state":"finished"}'; exit 11`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, ob, calls := fix1212mSendFx(t, c.body, "exit 0")
			m.send("1000000003-y")
			_, terr := os.Stat(ob + ".try")
			_, oerr := os.Stat(ob)
			if c.retry != (terr == nil && oerr == nil) {
				t.Fatalf("다시 %v 바람 — .try %v 보낼 함 %v", c.retry, terr, oerr)
			}
			if !c.retry && oerr == nil {
				t.Fatal("끝난 레인이면 보낼 함을 지워야")
			}
			if strings.Contains(calls(), "hc send") {
				t.Fatalf("살아 있는 같은 실행이 아니면 보내지 않는다: %s", calls())
			}
		})
	}
}
