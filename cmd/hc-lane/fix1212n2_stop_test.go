package main

// ht-audit-fix-1212 N2 L1: 연결은 됐는데 그 기계 사건 읽기만 실패한 바퀴(e.rdwhy)의 레인은 「연결 안 됨」이 아니다 — unreach.go와 같은 가름으로
// 「사건 못 읽음 <기계> <날짜>」, 쉼(done·idle)은 쉼 유예(resting)를 거친 뒤. hc machine ls 끊김(e.unk)·기계 목록 못 읽음(pbad)은 그대로
// 「연결 안 됨 <기계> <날짜>」(유예 없이). L6: 커서·보냄 기록은 바퀴에 한 번만 읽는다.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/hcjson"
)

// n2Stop: 기계 w1의 레인 w1/t1(이름 l1) 하나 — hc ls 항목(state·status·turn)과 hc get 응답(status_ms 분 전)을 주고 stopped 한 바퀴
type n2Stop struct {
	d, ed, cur, sent string
}

func n2StopSetup(t *testing.T) n2Stop {
	t.Helper()
	d := t.TempDir()
	s := n2Stop{d: d, ed: filepath.Join(d, "ev"), cur: filepath.Join(d, "seen"), sent: filepath.Join(d, "sent")}
	if err := os.MkdirAll(s.ed, 0o755); err != nil {
		t.Fatal(err)
	}
	n2w(t, filepath.Join(s.ed, "lanes.tsv"), "w1/t1\tl1\t-\n")
	// hc get은 get.json, hc-sweep --rest는 조용함(실제 도구에 닿지 않게)
	n2w(t, filepath.Join(d, "hc"), "#!/bin/sh\n[ \"$1\" = get ] && { echo \"$*\" >>'"+d+"/get.log'; exec cat '"+d+"/get.json'; }\nexit 1\n")
	n2w(t, filepath.Join(d, "hc-sweep"), "#!/bin/sh\nprintf 'REST\\tquiet\\ts1\\t-\\tend\\n'\n")
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	t.Setenv("HC_LANE_MACHINE", "me")
	getMemo = nil
	return s
}

func n2w(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
}

// get: hc get 응답 — status_ms는 ago 전
func (s n2Stop) get(t *testing.T, addr, st, ss string, ago time.Duration) {
	ms := strconv.FormatInt(time.Now().Add(-ago).UnixMilli(), 10)
	n2w(t, filepath.Join(s.d, "get.json"), `{"address":"`+addr+`","created_ms":1,"cwd":"/w","name":"l1","pid":12,"state":"`+st+
		`","status":{"app":"cli","state":"`+ss+`"},"status_ms":`+ms+`,"turn":2}`+"\n")
}

func (s n2Stop) ev(t *testing.T, ls string) *ev {
	t.Helper()
	tls, err := hcjson.ParseList([]byte(ls))
	if err != nil {
		t.Fatalf("ParseList: %v", err)
	}
	return &ev{ed: s.ed, all: true, lsok: true, tls: tls, cur: s.cur, wsf: s.sent, wgrace: 10, wbmax: 30}
}

const n2IdleLs = `{"terminals":[{"address":"w1/t1","cwd":"/w","name":"l1","state":"live","status":"idle","turn":2}]}`

func TestN2UnreadIdleGrace(t *testing.T) {
	s := n2StopSetup(t)
	s.get(t, "w1/t1", "live", "idle", time.Minute) // 방금 쉬기 시작 — 유예 안
	e := s.ev(t, n2IdleLs)
	e.rdwhy = map[string]string{"w1": "60초 넘김"}
	if got := e.stopped(nil, []string{"w1"}); len(got) != 0 {
		t.Fatalf("사건만 못 읽은 기계의 방금 쉰 레인은 쉼 유예 — 알림 없음 바람: %q", got)
	}
}

func TestN2UnreadIdleWord(t *testing.T) {
	s := n2StopSetup(t)
	s.get(t, "w1/t1", "live", "idle", 40*time.Minute)
	e := s.ev(t, n2IdleLs)
	e.wgrace, e.wbusyOn, e.wprocs = 0, false, "" // 유예 끔
	e.rdwhy = map[string]string{"w1": "60초 넘김"}
	got := e.stopped(nil, []string{"w1"})
	day := time.Now().UTC().Format("2006-01-02")
	if len(got) != 1 || !strings.HasSuffix(got[0], "\t멈춤\t-\t사건 못 읽음 w1 "+day+" turn 2") {
		t.Fatalf("「사건 못 읽음 w1 <날짜> turn 2」 한 줄 바람: %q", got)
	}
}

func TestN2UnreadEndWord(t *testing.T) {
	s := n2StopSetup(t)
	e := s.ev(t, `{"terminals":[{"address":"w1/t1","cwd":"/w","name":"l1","state":"finished","turn":2}]}`)
	e.rdwhy = map[string]string{"w1": "hc exec 종료 1"}
	got := e.stopped(nil, []string{"w1"})
	if len(got) != 1 || !strings.Contains(got[0], "\t사건 못 읽음 w1 ") || strings.Contains(got[0], "연결 안 됨") {
		t.Fatalf("끝난 레인도 「사건 못 읽음」(연결 안 됨 아님) 바람: %q", got)
	}
}

func TestN2UnreadRestSeen(t *testing.T) {
	s := n2StopSetup(t)
	s.get(t, "w1/t1", "live", "idle", 40*time.Minute)
	n2w(t, s.sent, "멈춤\tt1\tl1\t쉼 turn 2\n") // 이 턴 쉼은 이미 알림
	e := s.ev(t, n2IdleLs)
	e.rdwhy = map[string]string{"w1": "60초 넘김"}
	if got := e.stopped(nil, []string{"w1"}); len(got) != 0 {
		t.Fatalf("이미 알린 쉼은 사건을 못 읽어도 다시 안 냄 바람: %q", got)
	}
}

// 끊김(hc machine ls — rdwhy 없음)·기계 목록 못 읽음은 지금 그대로: 유예 없이 「연결 안 됨 <기계> <날짜>」, hc get도 안 부름
func TestN2UnreachKeeps(t *testing.T) {
	day := time.Now().UTC().Format("2006-01-02")
	for _, pbad := range []bool{false, true} {
		s := n2StopSetup(t)
		s.get(t, "w1/t1", "live", "idle", time.Minute)
		e := s.ev(t, n2IdleLs)
		e.pbad = pbad
		mu := []string{"w1"}
		if pbad {
			mu = nil
		}
		got := e.stopped(nil, mu)
		if len(got) != 1 || !strings.HasSuffix(got[0], "\t연결 안 됨 w1 "+day+" turn 2") {
			t.Fatalf("pbad=%v: 「연결 안 됨 w1 <날짜>」 바람: %q", pbad, got)
		}
		if b, _ := os.ReadFile(filepath.Join(s.d, "get.log")); len(b) != 0 {
			t.Fatalf("pbad=%v: 끊긴 기계 레인에 hc get을 부름: %s", pbad, b)
		}
	}
}

// L6: 한 바퀴 안에서는 커서·보냄 기록을 처음 한 번만 읽는다 — 첫 레인의 hc get(가짜)이 보냄 기록에 둘째 레인 쉼을 더해도 그 바퀴에는 안 보이고
// (옛 판은 레인마다 다시 읽어 보였다), 다음 바퀴(새로 읽음)에는 보인다
func TestN2SeenReadOncePerRound(t *testing.T) {
	s := n2StopSetup(t)
	n2w(t, filepath.Join(s.ed, "lanes.tsv"), "t1\tl1\t-\nt2\tl2\t-\n")
	ms := strconv.FormatInt(time.Now().Add(-40*time.Minute).UnixMilli(), 10)
	n2w(t, filepath.Join(s.d, "get.json"), `{"address":"t1","created_ms":1,"cwd":"/w","name":"l1","pid":12,"state":"live","status":{"app":"cli","state":"idle"},"status_ms":`+ms+`,"turn":1}`+"\n")
	n2w(t, filepath.Join(s.d, "hc"), "#!/bin/sh\n[ \"$1\" = get ] && { printf 'x\\n' >>'"+s.d+"/get.log'; printf '멈춤\\tt2\\tl2\\t쉼 turn 1\\n' >>'"+s.sent+"'; exec cat '"+s.d+"/get.json'; }\nexit 1\n")
	ls := `{"terminals":[{"address":"t1","cwd":"/w","name":"l1","state":"live","status":"idle","turn":1},` +
		`{"address":"t2","cwd":"/w","name":"l2","state":"live","status":"idle","turn":1}]}`
	e := s.ev(t, ls)
	got := e.stopped(nil, nil)
	if len(got) != 2 {
		t.Fatalf("첫 바퀴: 두 레인 다 쉼 알림 바람(보냄 기록은 바퀴 처음 것) — 실제 %q", got)
	}
	// 다음 바퀴: 둘 다 보냄 기록에 쉼이 있게 하면 둘 다 건너뛴다(새 바퀴는 새로 읽음)
	n2w(t, s.sent, "멈춤\tt1\tl1\t쉼 turn 1\n멈춤\tt2\tl2\t쉼 turn 1\n")
	if got := e.stopped(nil, nil); len(got) != 0 {
		t.Fatalf("다음 바퀴는 새 보냄 기록을 읽어 건너뜀 바람: %q", got)
	}
}

// L6: 바퀴 안에서 이 watch가 적은 열쇠(지휘 hc kill로 조용히 넘긴 killed)·쉼 시각(#rest)은 곧바로 보인다
func TestN2SeenWritesVisible(t *testing.T) {
	s := n2StopSetup(t)
	n2w(t, filepath.Join(s.ed, "lanes.tsv"), "t1\tl1\t-\n")
	e := s.ev(t, `{"terminals":[{"address":"t1","cwd":"/w","name":"l1","state":"finished","reason":"killed","turn":3}]}`)
	if got := e.stopped(nil, nil); len(got) != 0 {
		t.Fatalf("parent 없는 killed는 조용히: %q", got)
	}
	b, _ := os.ReadFile(s.cur)
	if strings.Count(string(b), "멈춤\tt1\tl1\t뜻밖의 종료(finished) turn 3") != 1 {
		t.Fatalf("커서에 그 열쇠 한 번: %q", b)
	}
	if got := e.stopped(nil, nil); len(got) != 0 {
		t.Fatalf("두 번째 바퀴도 조용히: %q", got)
	}
	b, _ = os.ReadFile(s.cur)
	if strings.Count(string(b), "멈춤\tt1\tl1\t뜻밖의 종료(finished) turn 3") != 1 {
		t.Fatalf("이미 적은 열쇠는 다시 안 적음: %q", b)
	}
	// #rest: 같은 바퀴 둘째 resting은 처음 적은 쉼 시각을 본다
	s.get(t, "t5", "live", "done", time.Minute)
	e2 := &ev{wgrace: 10, wbmax: 30, cur: filepath.Join(s.d, "seen.r")}
	rd := &round{e: e2}
	k := "멈춤\tt5\tl\t쉼 turn 3"
	if rd.resting("t5", k, "") || rd.resting("t5", k, "") {
		t.Fatal("유예 안은 멈춤 아님")
	}
	b, _ = os.ReadFile(e2.cur)
	if strings.Count(string(b), "#rest\t") != 1 {
		t.Fatalf("#rest는 한 번만 적힘: %q", b)
	}
}
