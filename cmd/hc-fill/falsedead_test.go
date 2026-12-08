package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// ht-fill-false-dead-fix: 원격 워커가 몇 초 늦게 답한 바퀴에 hc ls 목록에서 그 기계 터미널만 빠졌는데, 앞뒤 hc machine ls는 연결이라 그
// 기계가 CONN에 들어가 살아 있는 레인 전부가 「없음」(lsGone)으로 읽혔다 → deadTick이 hc get 확인 없이 「죽음」을 적고 막힘을 냈고,
// 줄 끝 칸 「죽음」은 그 뒤 착지·생존에도 풀리지 않아 상황판에 「꺼져 죽음」으로 고착됐다

// A: hc ls 응답의 machines 칸에서 그 기계가 연결이 아니면(끊김·빠짐) 앞뒤 machine ls가 연결이어도 CONN에 넣지 않는다 — machines 칸이 없는
// 응답(옛 판·최소 입력)은 앞뒤 machine ls만 본다
func TestReadTablesLsMachinesConn(t *testing.T) {
	setData(t)
	ol, oa, oc, ot, os_, ola := LOCAL, AGENT, CONN, TERMS, LSSNAP, LANEADDR
	t.Cleanup(func() { LOCAL, AGENT, CONN, TERMS, LSSNAP, LANEADDR = ol, oa, oc, ot, os_, ola })
	LOCAL, AGENT = "here", "claude-code"
	sc := "#!/bin/sh\nd='" + DATA + "'\ncase \"$1 $2\" in\n" +
		"\"machine ls\") echo '{\"machines\":[{\"name\":\"w\",\"state\":\"connected\"}]}';;\n" +
		"\"ls --json\") cat \"$d/ls.json\";;\n" +
		"\"ls --label\") cat \"$d/lsl.json\";;\n" +
		"*) exit 2;;\nesac\n"
	if err := os.WriteFile(DATA+"/hc", []byte(sc), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", DATA+":"+os.Getenv("PATH"))
	me := `{"address":"t1","state":"live","cwd":"/w","agent":"claude-code","name":"c","status":"working"}`
	wr := func(f, s string) {
		if err := os.WriteFile(DATA+"/"+f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, ls, lsl string
		conn          bool
	}{
		{"옛 판(machines 칸 없음)", `{"terminals":[` + me + `]}`, `{"terminals":[]}`, true},
		{"목록도 연결", `{"machines":[{"name":"w","state":"connected"}],"terminals":[` + me + `]}`, `{"machines":[{"name":"w","state":"connected"}],"terminals":[]}`, true},
		{"목록 때 끊김", `{"machines":[{"name":"w","state":"disconnected"}],"terminals":[` + me + `]}`, `{"machines":[{"name":"w","state":"connected"}],"terminals":[]}`, false},
		{"목록에 기계 빠짐", `{"machines":[],"terminals":[` + me + `]}`, `{"terminals":[]}`, false},
		{"라벨 목록 때 끊김", `{"machines":[{"name":"w","state":"connected"}],"terminals":[` + me + `]}`, `{"machines":[{"name":"w","state":"disconnected"}],"terminals":[]}`, false},
	} {
		wr("ls.json", c.ls)
		wr("lsl.json", c.lsl)
		readTables()
		if has(CONN, "w") != c.conn || lsGone("w/t1") != c.conn {
			t.Errorf("%s: CONN %v lsGone(w/t1) %v, 바람 %v", c.name, CONN, lsGone("w/t1"), c.conn)
		}
	}
}

// B: 표에서 빠진 레인도 「죽음」을 적기 전에 hc get 한 번 — 살아 있는 에이전트·모름(오류)이면 적지도 알리지도 않는다. 없음(not_found)·
// 끝남·빈 셸일 때만 죽음
func TestDeadTickHcGetConfirm(t *testing.T) {
	for _, c := range []struct {
		name, get string // get: 가짜 hc get m/w1 응답 꼴
		dead      bool
	}{
		{"살아 있는 에이전트", "live", false},
		{"모름(시간 넘김·오류)", "err", false},
		{"없음(not_found)", "", true},
		{"끝남", "finished", true},
		{"빈 셸", "shell", true},
		{"같은 주소 다른 이름(재사용)", "other", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := rvFx(t)
			TERMS = nil // 이번 표에서 빠짐(원격 목록 일시 누락)
			k.wr("seen.tsv", "m\tw1\tm/w1\n")
			var body string
			switch c.get {
			case "live":
				body = `echo '{"address":"m/w1","name":"w1","created_ms":1700000000000,"state":"live","cwd":"/w","status":{"app":"claude-code","state":"working"}}'; exit 0`
			case "err":
				body = `exit 1`
			case "finished":
				body = `echo '{"address":"m/w1","name":"w1","created_ms":1700000000000,"state":"finished","cwd":"/w","status":null}'; exit 0`
			case "shell":
				body = `echo '{"address":"m/w1","name":"w1","created_ms":1700000000000,"state":"live","cwd":"/w","status":null,"argv":["/bin/zsh","-l"],"pid":40170,"foreground":{"argv":["/bin/zsh","-l"],"cwd":"/w","name":"zsh","pid":40170}}'; exit 0`
			case "other":
				body = `echo '{"address":"m/w1","name":"zz","created_ms":1700000000000,"state":"live","cwd":"/w","status":{"app":"claude-code","state":"working"}}'; exit 0`
			}
			if body != "" {
				k.wr("hc", strings.Replace(k.read("hc"), "case \"$1\" in\n", "[ \"$1\" != get ] || [ \"$2\" != m/w1 ] || { "+body+"; }\ncase \"$1\" in\n", 1))
			}
			deadTick()
			got := rvHas(readRows(rvFile()), "w1", "r1", "m/w1", "죽음")
			rep := strings.Contains(k.read("lane.log"), "report 막힘")
			if got != c.dead || rep != c.dead {
				t.Fatalf("죽음 %v 막힘 %v, 바람 %v\n%s", got, rep, c.dead, k.read("lane.log"))
			}
			if g := strings.Count(k.read("hc.log"), "get m/w1 "); g != 1 {
				t.Fatalf("hc get은 한 번: %d\n%s", g, k.read("hc.log"))
			}
		})
	}
}

// B 다음 바퀴: 모름으로 미룬 터미널은 바퀴가 쓰는 seen.tsv(seenText)에 남아 다음 바퀴에 다시 본다 — 한 번 모름으로 영영 놓치지 않는다.
// 표에 없고 살아 있다고 답한 터미널도 남아 바퀴마다 다시 본다(그동안 알림 없음)
func TestDeadTickDeferNextTick(t *testing.T) {
	k := rvFx(t)
	TERMS = nil
	k.wr("seen.tsv", "m\tw1\tm/w1\n")
	hc := k.read("hc")
	k.wr("hc", strings.Replace(hc, "case \"$1\" in\n", "[ \"$1\" != get ] || exit 1\ncase \"$1\" in\n", 1))
	deadTick()
	if exists(rvFile()) || strings.Contains(k.read("lane.log"), "report") {
		t.Fatalf("모름이면 적지 않음:\n%s", k.read("lane.log"))
	}
	if s := seenText(); s != "m\tw1\tm/w1\n" {
		t.Fatalf("미룬 터미널을 seen에: %q", s)
	}
	k.wr("seen.tsv", seenText())
	k.wr("hc", hc) // 다음 바퀴: not_found
	deadTick()
	if !rvHas(readRows(rvFile()), "w1", "r1", "m/w1", "죽음") || strings.Count(k.read("lane.log"), "report 막힘") != 1 || seenText() != "" {
		t.Fatalf("다음 바퀴에 죽음·막힘 한 번:\n%s\nseen %q", k.read("lane.log"), seenText())
	}
}

// C: 거짓 「죽음」이 이미 끝 칸에 적힌 줄 — ① 그 뒤 착지 사건이 오면 착지로 고친다 ② 터미널이 살아 있는 에이전트로 보이면 끝 칸을 지운다
// (빈 셸 「-」·모름 「?」이면 그대로)
func TestRowEndDeadRecovers(t *testing.T) {
	setData(t)
	now := time.Now()
	r := reRow("d", "up", "w", "w/t6", "rd", now.Add(-time.Hour))
	dead := rowEndSet(r, rowEndV{endDead, now.Unix() - 600, "-"})
	ol, oev, obad := LOCAL, EV, EVBAD
	t.Cleanup(func() { TERMS, LSSNAP, CONN, LOCAL, EV, EVBAD = nil, false, nil, ol, oev, obad })
	LOCAL = "m"
	put := func() {
		if err := os.WriteFile(Q, []byte(dead.Line()+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rvFile(), []byte("d\trd\tw/t6\t죽음\t-\t"+itoa(now.Unix()-600)+"\t-\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// ① 착지 사건(접수 뒤)
	put()
	TERMS, LSSNAP, CONN = nil, true, []string{"w"}
	EV, EVBAD = []string{auTEv(time.Unix(now.Unix()-60, 0).UTC().Format(time.RFC3339), "w/t6", "d", "착지", "abcdef1234567", "착지", "-")}, false
	rowEndRun(t)
	if e, ok := rowEnd(qRows()[0]); !ok || e.Kind != endLanded || e.Ref != "abcdef12" {
		t.Fatalf("죽음 뒤 착지는 착지로: %q", qRows()[0].Line())
	}
	// ② 살아 있는 에이전트 → 끝 칸 지움
	EV = nil
	for _, c := range []struct {
		status string
		clear  bool
	}{{"working", true}, {"idle", true}, {"-", false}} {
		put()
		TERMS = []Term{{"w", "w/t6", "claude-code", "d", c.status, "/w"}}
		rowEndRun(t)
		e, ok := rowEnd(qRows()[0])
		if c.clear && ok || !c.clear && (!ok || e.Kind != endDead) {
			t.Errorf("터미널 %s: 끝 칸 %q (지움 바람 %v)", c.status, qRows()[0].Line(), c.clear)
		}
	}
	// 모름(기계 끊김 — 표에 없고 CONN에 없음)이면 그대로
	put()
	TERMS, CONN = nil, nil
	rowEndRun(t)
	if e, ok := rowEnd(qRows()[0]); !ok || e.Kind != endDead {
		t.Errorf("모름이면 죽음 그대로: %q", qRows()[0].Line())
	}
}
