package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ht-rest-one-door(조사 S-9 첫째): 「멈춤 쉼」 — 턴이 끝나(done) wait_busy_max(30분)를 넘겨도 그 기계의 쉼 한 문(hc-sweep --rest)이
// 「안에서 일이 도는 중」이면 알리지 않는다(옛 판은 30분이 넘으면 배경 일과 상관없이 알렸다). 쉼·모름이면 지금 그대로(30분 넘으면 알림)
func TestRestingAsksRestDoor(t *testing.T) {
	d := t.TempDir()
	ms := time.Now().Add(-40 * time.Minute).UnixMilli()
	get := `{"address":"t5","argv":["zsh","-l"],"created_ms":1,"cwd":"/w","name":"l","parent":null,"pid":50980,"state":"live",` +
		`"status":{"app":"claude-code","msg":"…","state":"done"},"status_ms":` + strconv.FormatInt(ms, 10) + `,"turn":3}`
	w := func(f, s string) {
		if err := os.WriteFile(d+"/"+f, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w("get.json", get)
	w("hc", "#!/bin/sh\n[ \"$1\" = get ] && exec cat '"+d+"/get.json'\nexit 1\n")
	w("hc-sweep", "#!/bin/sh\necho \"$*\" >>'"+d+"/rest.log'\ncat '"+d+"/rest.line'\n")
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	for _, c := range []struct {
		line string
		want bool
	}{
		{"REST\tbusy\ts1\t배경 작업 1개 도는 중\tend", false},
		{"REST\tquiet\ts1\t-\tend", true},
		{"REST\tunknown\t-\tps 실패\tend", true}, // 모름은 옛 검사로 — 30분 넘으면 알림(숨기지 않는 쪽)
	} {
		w("rest.line", c.line+"\n")
		getMemo = nil
		e := &ev{wgrace: 1, wbmax: 30, cur: d + "/seen." + strconv.Itoa(len(c.line))}
		rd := &round{e: e}
		if got := rd.resting("t5", "멈춤\tt5\tl\t쉼 turn 3", ""); got != c.want {
			t.Errorf("%q: resting %v, 바람 %v", c.line, got, c.want)
		}
	}
	b, _ := os.ReadFile(d + "/rest.log")
	if n := strings.Count(string(b), "--rest t5"); n != 3 {
		t.Fatalf("쉼 묻기 %d번(경우마다 한 번): %s", n, b)
	}
}
