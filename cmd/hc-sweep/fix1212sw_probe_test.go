package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/rest"
)

// fix1212swProbe: 가짜 세션 자리(7.json)와 짧은 시간. getOut(n)은 n번째(1부터) hc get 답, sends는 hc send 기록
func fix1212swProbe(t *testing.T, getOut func(n int) result, sends *[]string) *prober {
	t.Helper()
	d := t.TempDir()
	oS, oP, oT := rest.SessDir, rest.ProjDir, rest.TaskRoot
	rest.SessDir, rest.ProjDir, rest.TaskRoot = d+"/sessions", d+"/projects", d+"/ctmp"
	oW, oK := probeWait, probeTick
	probeWait, probeTick = 200*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() {
		rest.SessDir, rest.ProjDir, rest.TaskRoot = oS, oP, oT
		probeWait, probeTick = oW, oK
	})
	os.MkdirAll(rest.SessDir, 0o755)
	os.WriteFile(rest.SessDir+"/7.json", []byte(`{"sessionId":"s1","version":"2.0.2","pid":7}`), 0o644)
	n := 0
	return &prober{addr: "t9", end: time.Now().Add(time.Minute), words: map[string]bool{},
		held: func() map[string]bool { return map[string]bool{} },
		r: func(_ time.Duration, _ []string, name string, args ...string) result {
			switch {
			case name == "ps":
				return result{}
			case name == "hc" && len(args) > 0 && args[0] == "get":
				n++
				return getOut(n)
			case name == "hc" && len(args) > 0 && args[0] == "send":
				*sends = append(*sends, strings.Join(args[1:], " "))
				return result{}
			}
			return result{rc: 1}
		}}
}

const fix1212swLive = `{"address":"t9","state":"live","pid":7,"created_ms":1,"status_ms":1,"status":{"state":"idle","app":"claude"}}`

// M3(2026-12-12 ht-audit-fix-1212): 터미널 pid를 세션 찾기 바퀴마다 다시 읽는다 — 첫 hc get이 실패해 pid 0이 고정되면 세션 파일을
// 영영 못 찾아 「세션 파일」 줄이 틀림(Claude가 떠 있음)이 되고 그 판이 Failed로 적혀 터미널 닫기가 보류됐다
func TestFix1212swPidReread(t *testing.T) {
	var sends []string
	p := fix1212swProbe(t, func(n int) result {
		if n == 1 {
			return result{rc: 1, errs: "hc: 잠깐 못 닿음"}
		}
		return result{out: fix1212swLive}
	}, &sends)
	p.drive()
	if len(p.rows) == 0 || p.rows[0].item != "세션 파일" || p.rows[0].res != pOK {
		t.Fatalf("첫 hc get 실패 뒤에도 세션을 찾아야: %+v", p.rows)
	}
}

// M7(2026-12-12 ht-audit-fix-1212): 장면 ③의 hc send 전에 받는 쪽을 본다(hcjson.SendBlocked) — 점검용 Claude가 끝나 셸만 남았으면
// 지시문이 셸 입력으로 들어간다. 막히면 보내지 않고 그 장면은 못 봄
func TestFix1212swProbeSendBlocked(t *testing.T) {
	// 셸만 남은 꼴(internal/hcjson send_test의 실측 견본 sendShell과 같은 칸 — 전경이 맨 위 대화형 셸, status 없음)
	shell := `{"address":"t9","argv":["zsh","-l"],"created_ms":1,"cwd":"/r","foreground":{"argv":["zsh","-l"],"pid":7},"name":"w","pid":7,"state":"live","status":null,"status_ms":1}`
	for name, c := range map[string]struct {
		get  result
		sent bool
	}{
		"셸만 남음":         {result{out: shell}, false},
		"에이전트 있음":       {result{out: fix1212swLive}, true},
		"hc get 실패(모름)": {result{rc: 1}, true}, // 지금 동작(보냄) 그대로 — hcjson.SendBlocked
	} {
		var sends []string
		p := fix1212swProbe(t, func(int) result { return c.get }, &sends)
		p.sendFg()
		if (len(sends) == 1) != c.sent {
			t.Errorf("%s: 보냄 %v, 바람 %v (%+v)", name, sends, c.sent, p.rows)
		}
		if !c.sent && (len(p.rows) != 1 || p.rows[0].res != pUnk || !strings.Contains(p.rows[0].detail, "hc send 안 함")) {
			t.Errorf("%s: 막히면 그 장면은 못 봄: %+v", name, p.rows)
		}
	}
}
