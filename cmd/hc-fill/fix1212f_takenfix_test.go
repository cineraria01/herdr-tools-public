//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// F4: 수거 뒤 다시 깨우기 hc send가 계속 실패하면 깨움 시각(woke)이 수거보다 늦어지지 않아, 「한 번은 다시 깨운 뒤」 조건 때문에
// ack_max분이 지나도 주인 지휘 알림(fixidle)이 영영 안 갔다. 보내기에 실패했어도 ack_max분을 넘기면 한 번 알린다
func TestFixFTakenSendFails(t *testing.T) {
	s := tfSetup(t, "done", "fix", 11*time.Minute)
	b, err := os.ReadFile(s.dir + "/hc")
	if err != nil {
		t.Fatal(err)
	}
	failing := strings.Replace(string(b), `send) echo "send $2 $3" >>"$HC_T_LOG"; exit 0 ;;`, `send) echo "sendfail $2" >>"$HC_T_LOG"; exit 1 ;;`, 1)
	if failing == string(b) {
		t.Fatal("가짜 hc의 send 줄을 못 찾음")
	}
	if err := os.WriteFile(s.dir+"/hc", []byte(failing), 0o755); err != nil {
		t.Fatal(err)
	}
	var out string
	for i := 0; i < 4; i++ { // 11·21·31·41분
		out = s.round()
		s.later(10 * time.Minute)
	}
	if !strings.Contains(s.logged(), "sendfail m/w1") {
		t.Fatalf("다시 깨우기를 시도하지 않음\n%s", s.logged())
	}
	if s.alerts() != 1 {
		t.Fatalf("보내기 실패가 이어진 뒤 가져간 뒤 멈춤 알림 %d(기대 1)\n출력:\n%s\n기록:\n%s\n차수: %s", s.alerts(), out, s.logged(), strings.Join(arow("a1"), "\t"))
	}
	s.round()
	s.later(30 * time.Minute)
	s.round()
	if s.alerts() != 1 {
		t.Fatalf("알림 되풀이 %d", s.alerts())
	}
}
