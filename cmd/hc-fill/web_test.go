package main

// 웹 상황판(web.go·sysm.go·statesys.go — docs/ops/web.md): 재기 조각(실제 sh로)·기록 칸 왕복·접근(127.0.0.1 통과, web_deny·whois 실패 403,
// GET 말고 405)·화면에 바깥 자원 없음·/api/state는 이 실행 파일의 「state --json」 그대로·하는 일 고르기·NAS 한 장 읽기

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/opsstate"
)

func TestSysParse(t *testing.T) {
	s := sysParse(strings.Fields("sys 12345.6 42.5 34359738368 21184299008 1995165736960 1786898493440"))
	if !s.Got || s.Up != 12345 || s.CPU != 42.5 || s.MemT != 34359738368 || s.MemF != 21184299008 || s.DiskT != 1995165736960 || s.DiskF != 1786898493440 {
		t.Fatalf("온전한 줄: %+v", s)
	}
	// 「-」는 그 칸만 모름(0이 아님), 남음이 전체보다 크면 그 짝 모름, CPU 100 넘음 모름
	s = sysParse(strings.Fields("sys - 140 100 200 - -"))
	if !s.Got || s.Up != -1 || s.CPU != -1 || s.MemT != -1 || s.MemF != -1 || s.DiskT != -1 || s.DiskF != -1 {
		t.Fatalf("모름 칸: %+v", s)
	}
	if s := sysParse(strings.Fields("sys 1 2 3")); s.Got {
		t.Fatalf("칸 수 틀림은 통째로 모름: %+v", s)
	}
	// 부하 조각 출력 안의 sys 줄도 읽는다
	if l := loadParse("load 1.50 10\nsys 60 5.0 100 40 1000 900\nclock 1 2\n"); !l.OK || !l.Sys.Got || l.Sys.MemF != 40 {
		t.Fatalf("loadParse: %+v", l)
	}
	if l := loadParse("load 1.50 10\n"); !l.OK || l.Sys.Got {
		t.Fatalf("sys 줄 없는 옛 조각은 수치 모름: %+v", l)
	}
}

// macOS CPU: iostat 둘째 표본(1초)의 100 − id — 첫 줄(부팅 뒤 평균)은 버리고, 칸은 머리 줄 「id」 자리로. 가짜 iostat을 PATH 앞에(ht-board-fix)
func TestSysSnipMacCPU(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS 길")
	}
	d := t.TempDir()
	for _, c := range []struct{ out, want string }{
		{"      cpu    load average\n us sy id   1m   5m   15m\n 25 10 65  1.15 2.22 4.44\n 27 66  6  11.40 9.0 7.0\n", "94.0"}, // 100 − 6(둘째 표본)
		{"      cpu    load average\n us sy id   1m   5m   15m\n 25 10 65  1.15 2.22 4.44\n", "35.0"},                           // 표본 하나뿐이면 그것(모름보다 낫다 — 꼴만 보는 시험)
		{"garbage\n", "-"},
	} {
		os.WriteFile(d+"/iostat", []byte("#!/bin/sh\nprintf '%s' '"+c.out+"'\n"), 0o755)
		cmd := exec.Command("sh", "-c", sysSnip+":")
		cmd.Env = append(os.Environ(), "PATH="+d+":"+os.Getenv("PATH"))
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if f := strings.Fields(strings.TrimSpace(string(out))); len(f) != 7 || f[2] != c.want {
			t.Errorf("iostat %q → %q, CPU 칸 %q이어야", c.out, out, c.want)
		}
	}
}

// 실제 sh로 이 기계에서 — 값이 차고, 늘어난 시간이 2초 안(macOS CPU 표본 1초)
func TestSysSnipReal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh 없음")
	}
	t0 := time.Now()
	out, err := exec.Command("sh", "-c", sysSnip+":").Output()
	took := time.Since(t0)
	if err != nil {
		t.Fatal(err)
	}
	s := sysParse(strings.Fields(strings.TrimSpace(string(out))))
	if !s.Got || s.Up <= 0 || s.MemT <= 0 || s.MemF < 0 || s.DiskT <= 0 || s.DiskF < 0 || s.CPU < 0 {
		t.Fatalf("이 기계 수치(%v): %q → %+v", took, out, s)
	}
	if took > 2*time.Second {
		t.Fatalf("조각이 %v 걸림 — 2초 안이어야", took)
	}
	t.Logf("재기 조각 %v: %s", took.Round(time.Millisecond), strings.TrimSpace(string(out)))
}

// 리눅스 길(가짜 /proc — /proc/stat이 0.2초 사이 안 바뀌면 CPU 모름)
func TestSysSnipLinuxFake(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh 없음")
	}
	d := t.TempDir()
	os.MkdirAll(d+"/proc", 0o755)
	os.WriteFile(d+"/proc/uptime", []byte("12345.67 999.0\n"), 0o644)
	os.WriteFile(d+"/proc/meminfo", []byte("MemTotal:       32768000 kB\nMemFree:  100 kB\nMemAvailable:   16384000 kB\n"), 0o644)
	os.WriteFile(d+"/proc/stat", []byte("cpu  100 0 100 800 0 0 0 0 0 0\n"), 0o644)
	c := exec.Command("sh", "-c", sysSnip+":")
	c.Env = append(os.Environ(), "HC_FILL_SYS_ROOT="+d)
	out, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	s := sysParse(strings.Fields(strings.TrimSpace(string(out))))
	if !s.Got || s.Up != 12345 || s.CPU != -1 || s.MemT != 32768000*1024 || s.MemF != 16384000*1024 || s.DiskT <= 0 {
		t.Fatalf("리눅스 길: %q → %+v", out, s)
	}
}

// load.tsv 칸 왕복 · 칸 없는 옛 줄은 못 잼 · 이번에 못 쟀으면 지난 수치(잰 때 그대로)
func TestSysRecRoundTrip(t *testing.T) {
	s := sysM{Got: true, Up: -1, CPU: 12.5, MemT: 100, MemF: 40, DiskT: 1000, DiskF: 900, At: 1700000000, Act: "1700000000 done Go 캐시 1.0GB 줄임"} // 가동 칸 모름(「-」)·hc-sweep 처리 한 줄도 왕복
	row := Row(strings.Split("m\t1.00\t8\t1700000000\t0\t5\t-\t0\t0\t-\t5\t-\t0\t0"+sysCols(s), "\t"))
	if g := sysRow(row); g != s {
		t.Fatalf("왕복: %+v → %+v", s, g)
	}
	if g := sysRow(Row(strings.Split("m\t1.00\t8\t1700000000\t0\t5\t-\t0\t0\t-\t5\t-\t0\t0", "\t"))); g.Got {
		t.Fatalf("옛 줄: %+v", g)
	}
	if sysCols(sysM{}) != strings.Repeat("\t-", 8) {
		t.Fatalf("못 잼 칸: %q", sysCols(sysM{}))
	}
	now := time.Unix(1800000000, 0)
	if g := sysNext(s, sysM{}, now); g != s {
		t.Fatalf("못 쟀으면 지난 값 그대로: %+v", g)
	}
	if g := sysNext(s, sysM{Got: true, Up: 5}, now); g.Up != 5 || g.At != now.Unix() {
		t.Fatalf("새로 쟀으면 그 값과 지금: %+v", g)
	}
}

func fakeWeb(name string, whoisErr error, deny ...string) *webSrv {
	return &webSrv{
		state: func() ([]byte, error) { return []byte(`{"schema":1}`), nil },
		conf: func() (webConf, error) {
			return webConf{SSDCritPct: 10, SSDCritGB: 25, SSDWarnPct: 15, MemWarnPct: 8, CPUWarnPct: 85, Deny: deny}, nil
		},
		whois: func(string) (string, error) { return name, whoisErr },
	}
}

func webHit(w *webSrv, method, path, from string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.RemoteAddr = from
	rr := httptest.NewRecorder()
	w.ServeHTTP(rr, r)
	return rr
}

// 127.0.0.1은 통과, 그 밖은 whois 이름이 web_deny면 403, whois 실패는 403(모름은 막음), GET 말고는 405
func TestWebAccess(t *testing.T) {
	for _, c := range []struct {
		why          string
		w            *webSrv
		method, from string
		code         int
	}{
		{"127.0.0.1 GET", fakeWeb("", errors.New("안 부름")), "GET", "127.0.0.1:5000", 200},
		{"127.0.0.1 POST", fakeWeb("", nil), "POST", "127.0.0.1:5000", 405},
		{"127.0.0.1 PUT", fakeWeb("", nil), "PUT", "127.0.0.1:5000", 405},
		{"tailscale 허용 기계", fakeWeb("phone", nil, "box-8"), "GET", "192.0.2.9:5000", 200},
		{"web_deny 기계(대소문자 무시)", fakeWeb("Box-8", nil, "box-7", "box-8"), "GET", "192.0.2.9:5000", 403},
		{"whois 실패", fakeWeb("", errors.New("tailscale 없음")), "GET", "192.0.2.9:5000", 403},
		{"막힌 기계는 POST도 403", fakeWeb("box-8", nil, "box-8"), "POST", "192.0.2.9:5000", 403},
	} {
		for _, p := range []string{"/", "/api/state"} {
			if rr := webHit(c.w, c.method, p, c.from); rr.Code != c.code {
				t.Errorf("%s %s: %d, 바람 %d (%s)", c.why, p, rr.Code, c.code, rr.Body)
			}
		}
	}
	if rr := webHit(fakeWeb("", nil), "GET", "/nope", "127.0.0.1:1"); rr.Code != 404 {
		t.Errorf("모르는 길: %d", rr.Code)
	}
}

// 화면 한 파일 — 바깥 자원(URL·스크립트·글꼴) 없음, 문턱 손잡이를 박아 넣음, 두 테마, 폰 폭 뷰포트, 「모름」 글
func TestWebPage(t *testing.T) {
	if m := regexp.MustCompile(`(?i)(https?:)?//[a-z0-9.-]+\.[a-z]{2,}|src\s*=|@import|<link`).FindString(webPage); m != "" {
		t.Fatalf("화면에 바깥 자원: %q", m)
	}
	rr := webHit(fakeWeb("", nil, "box-8"), "GET", "/", "127.0.0.1:1")
	body := rr.Body.String()
	if rr.Code != 200 || strings.Contains(body, "/*WEBCONF*/") || !strings.Contains(body, `"ssd_crit_pct":10`) || strings.Contains(body, "box-8") {
		t.Fatalf("문턱을 박아 넣고 막을 기계는 안 실음: %d %q", rr.Code, body[:200])
	}
	for _, want := range []string{`prefers-color-scheme: dark`, `[data-theme="dark"]`, `name="viewport"`, `width=device-width`, `"모름"`, `overflow-x: hidden`,
		`fetch("/api/state"`, "연결 끊김 · 마지막 갱신", "전에 잼",
		"S.queue.waits", `title="이 까닭으로 ${t}"`, "qw.slice(0, QW_MAX)", "… 외 ${qw.length - QW_MAX}줄"} { // 대기 줄마다 까닭 나이(재감사 운영 1-사 — 웹이 queue.waits를 안 읽었다)
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 %q 없음", want)
		}
	}
	if strings.Contains(webPage, "설계 시안") || strings.Contains(webPage, "const M = [") {
		t.Error("시안의 예시 값·띠가 남음")
	}
}

// /api/state = 이 실행 파일의 「state --json」 출력 그대로(같은 함수 — 새 판정 없음). 가짜 SELF가 받은 인자를 그대로 내게 해 본다
func TestWebAPIStateIsStateJSON(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh 없음")
	}
	old := SELF
	t.Cleanup(func() { SELF = old })
	SELF = filepath.Join(t.TempDir(), "hc-fill")
	os.WriteFile(SELF, []byte("#!/bin/sh\nprintf '{\"args\":\"%s\"}\\n' \"$*\"\n"), 0o755)
	w := newWebSrv()
	w.conf = fakeWeb("", nil).conf
	rr := webHit(w, "GET", "/api/state", "127.0.0.1:1")
	if rr.Code != 200 || strings.TrimSpace(rr.Body.String()) != `{"args":"state --json"}` || !strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("/api/state: %d %q %v", rr.Code, rr.Body, rr.Header())
	}
	// 받기 실패면 502(화면은 「연결 끊김」) — 지난 값을 지금 값처럼 내지 않는다(묵은 한 장은 stateFresh 안에서만)
	w.st = nil
	os.WriteFile(SELF, []byte("#!/bin/sh\nexit 3\n"), 0o755)
	if rr := webHit(w, "GET", "/api/state", "127.0.0.1:1"); rr.Code != 502 {
		t.Fatalf("실패: %d", rr.Code)
	}
}

func TestWorkOf(t *testing.T) {
	lanes, merges := map[string]string{"ht-a": "감사 중(1번째)"}, map[string]string{"box/t9": "병합 검증 · 추측 (p)"}
	for _, c := range []struct {
		t         hcjson.Terminal
		kind, stg string
		ok        bool
	}{
		{hcjson.Terminal{Name: "ht-a", Status: "idle"}, "lane", "감사 중(1번째)", true}, // 끝나지 않은 레인은 터미널 상태와 무관
		{hcjson.Terminal{Name: "audit-x-1a2b", Status: "working"}, "audit", "감사 · 작업 중", true},
		{hcjson.Terminal{Name: "audit-x-1a2b", Status: "done"}, "", "", false},                                // 끝난 감사는 지금 하는 일이 아니다(ht-board-fix)
		{hcjson.Terminal{Address: "box/t9", Name: "anything", Agent: "env"}, "merge", "병합 검증 · 추측 (p)", true}, // 이름이 아니라 병합기 기록의 주소로
		{hcjson.Terminal{Address: "box/t8", Name: "anything", Agent: "env"}, "", "", false},
		{hcjson.Terminal{Name: "inquiry-loop", Status: "working"}, "agent", "작업 중", true},
		{hcjson.Terminal{Name: "inquiry-loop", Status: "blocked"}, "agent", "막힘", true},
		{hcjson.Terminal{Name: "inquiry-loop", Status: "idle"}, "", "", false},
		{hcjson.Terminal{Name: "sec-daily-2026-11-28", Status: "done"}, "", "", false}, // 지휘 맥에서 「끝남」 2일째로 보였다
		{hcjson.Terminal{Name: "ht-old", Status: "done"}, "", "", false},               // 끝난 레인(lanes에 없음)의 쉬는 터미널
		{hcjson.Terminal{Name: "pool-proxy", Agent: "env"}, "", "", false},
		{hcjson.Terminal{Name: "hc-sweep-nas", Agent: "sh"}, "", "", false},
		{hcjson.Terminal{Address: "t7", Cwd: "/u/work/app/herdr-tools", Status: "working"}, "agent", "작업 중", true}, // 이름 없는 지휘 세션
		{hcjson.Terminal{Address: "t8", Cwd: "/u"}, "", "", false},                                                 // 이름·상태 없는 셸(HUD)
	} {
		w, ok := workOf(c.t, lanes, merges)
		if ok != c.ok || ok && (w.Kind != c.kind || w.Stage != c.stg) {
			t.Errorf("%s %s: %+v %v", c.t.Name, c.t.Status, w, ok)
		}
	}
	if w, _ := workOf(hcjson.Terminal{Address: "box/t7", Cwd: "/u/work/app/herdr-tools", Status: "working"}, lanes, merges); w.Name != "herdr-tools (box/t7)" {
		t.Errorf("이름 없는 에이전트 이름: %q", w.Name)
	}
}

// 상태 한 장에 싣기: 잰 기계는 값과 잰 때, 못 잰 기계는 null과 까닭(0이 아님), 닿지 않는 기계는 칸 없음, 하는 일은 그 기계 이름 붙은 에이전트만 띄운 때와 함께
func TestStateSys(t *testing.T) {
	fakeHC(t)
	ol := LOCAL
	t.Cleanup(func() { LOCAL = ol })
	LOCAL = "here"
	s := opsstate.State{Machines: []opsstate.Machine{{Name: "here", Reach: "ok"}, {Name: "box", Reach: "ok"}, opsstate.MachineUnknown("gone", "연결 안 됨")},
		Lanes: []opsstate.Lane{{Name: "ht-a", Stage: "작업 중(working)", Kind: kWork}, {Name: "ht-z", Stage: "착지 abcd1234", Kind: kDone, Open: true}},
		Merge: []opsstate.MergeLine{{Project: "p", Waits: []opsstate.MergeWait{{Machine: "box", Addr: "box/t3", Role: "몫 1/2"}}}}}
	recs := map[string]loadRec{"here": {l: mLoad{Sys: sysM{Got: true, Up: 3600, CPU: 20, MemT: 100, MemF: 40, DiskT: -1, DiskF: -1, At: 1700000000}}}}
	terms := []hcjson.Terminal{
		{Address: "t1", State: "live", Name: "ht-a", HasName: true, Status: "working"},
		{Address: "t2", State: "live", Name: "pool-proxy", HasName: true, Agent: "env"},
		{Address: "box/t3", State: "live", Name: "v-1", HasName: true, Agent: "env"},
		{Address: "gone/t4", State: "live", Name: "x", HasName: true, Status: "working"},
		{Address: "t5", State: "live", Cwd: "/u/herdr-tools", Status: "working"},    // 이름 없는 working 에이전트(지휘 세션) — 폴더 이름과 주소로
		{Address: "t6", State: "live", Cwd: "/u"},                                   // 이름·상태 없음 — HUD
		{Address: "t7", State: "live", Name: "ht-z", HasName: true, Status: "idle"}, // 착지한 레인의 남은 터미널
	}
	src := opsstate.Source{Name: "hc"}
	stateSys(&s, recs, terms, true, &src)
	h, b, g := s.Machines[0], s.Machines[1], s.Machines[2]
	if h.MeasuredAt == nil || h.MeasuredAt.Unix() != 1700000000 || *h.UptimeS != 3600 || *h.CPUPct != 20 || *h.MemFree != 40 || h.DiskTotal != nil || h.SysWhy != "" {
		t.Fatalf("잰 기계: %+v", h.Sys)
	}
	if b.MeasuredAt != nil || b.CPUPct != nil || b.SysWhy == "" {
		t.Fatalf("못 잰 기계는 null과 까닭: %+v", b.Sys)
	}
	if len(h.Work) != 2 || h.Work[0].Name != "ht-a" || h.Work[0].Kind != "lane" || h.Work[0].Since == nil || h.Work[0].Since.UnixMilli() != 1700000000000 ||
		h.Work[1].Name != "herdr-tools (t5)" || h.Work[1].Kind != "agent" {
		t.Fatalf("이 기계 하는 일(프록시·HUD·착지한 레인 뺌, 이름 없는 working 넣음): %+v", h.Work)
	}
	if len(b.Work) != 1 || b.Work[0].Kind != "merge" || b.Work[0].Stage != "병합 검증 · 몫 1/2 (p)" || g.Work != nil || src.Calls != 3 {
		t.Fatalf("원격 병합 검증·닿지 않는 기계 칸 없음·hc get 수: %+v %+v %d", b.Work, g.Work, src.Calls)
	}
	// hc ls를 못 읽으면 하는 일은 null(빈 목록 = 쉼과 다르다)
	s2 := opsstate.State{Machines: []opsstate.Machine{{Name: "here", Reach: "ok"}}}
	stateSys(&s2, recs, nil, false, &src)
	if s2.Machines[0].Work != nil || s2.Machines[0].MeasuredAt == nil {
		t.Fatalf("hc ls 못 읽음: %+v", s2.Machines[0].Sys)
	}
}

func TestNasParse(t *testing.T) {
	n := nasParse("at\t1700000000\ntotal\t300\nqa\t200\nunits\t-\nup\t2\n")
	if n.At == nil || *n.Total != 300 || *n.QA != 200 || n.Units != nil || *n.Up != 2 || n.Media != nil {
		t.Fatalf("%+v", n)
	}
	if n := nasParse("total\t300\n"); n.At != nil || n.Total != nil || n.Why == "" {
		t.Fatalf("at 없으면 통째로 모름: %+v", n)
	}
}

// 대기열 밖 기계 하나 재기(ht-web-board-all): sh 조각이 되면 부하·수치, 안 되면 기계 OS 등록부(machineos)가 Windows일 때만 PowerShell 조각의 「sys …」 한 줄(CRLF),
// PowerShell도 실패면 모름 + 까닭, 그 밖 실패(sh 없음 꼴 오류 글이어도 리눅스·모름 — ht-machine-os)는 PowerShell을 안 부름
func TestSysMeasureNoQueue(t *testing.T) {
	ol, of, oo := LOCAL, sysExecF, sysOSF
	t.Cleanup(func() { LOCAL, sysExecF, sysOSF = ol, of, oo })
	LOCAL = "here"
	nosh := `{"error":{"hint":"","kind":"spawn_failed","message":"cannot start sh: program not found"}}` + "\n"
	for _, c := range []struct {
		why               string
		os                string
		sh, she, ps       string
		shrc, psrc        int
		wantLoad, wantSys bool
		wantWhy           string
		wantPS            bool
		up, memT, diskF   int64
		cpu               float64
	}{
		{"리눅스·macOS sh", "Linux", "load 0.50 4\nsys 3600 12.5 8000 3000 50000 20000\n", "", "", 0, 0, true, true, "", false, 3600, 8000, 20000, 12.5},
		{"Windows 꼴", "Windows", "", nosh, "sys 86400 7.0 34359738368 17179869184 1000202039296 500101019648\r\n", 3, 0, false, true, "", true, 86400, 34359738368, 500101019648, 7},
		{"Windows PowerShell 실패", "Windows", "", nosh, "", 3, 1, false, false, "sh 없음 — PowerShell로도 못 잼(종료 1)", true, 0, 0, 0, 0},
		{"Windows 꼴 틀림", "Windows", "", nosh, "sys 1 2\r\n", 3, 0, false, false, "sh 없음 — PowerShell로도 못 잼(종료 0)", true, 0, 0, 0, 0},
		{"연결 실패(OS 모름)", "", "", `{"error":{"kind":"connect_failed","message":"x"}}`, "", 3, 0, false, false, "재기 실패(hc exec 종료 3)", false, 0, 0, 0, 0},
		{"sh 없음 꼴 오류인데 리눅스로 등록", "Linux", "load 0.5", nosh, "", 1, 0, false, false, "재기 실패(hc exec 종료 1)", false, 0, 0, 0, 0},
		{"sh 없음 꼴 오류인데 OS 모름", "", "", nosh, "", 1, 0, false, false, "재기 실패(hc exec 종료 1)", false, 0, 0, 0, 0},
	} {
		sysOSF = func(string) string { return c.os } // 기계 이름은 sysExecF가 본다
		ps := false
		sysExecF = func(m string, argv ...string) (string, string, int) {
			if m != "srv" {
				t.Fatalf("%s: 기계 %q", c.why, m)
			}
			if argv[0] == "powershell" {
				ps = true
				return c.ps, "", c.psrc
			}
			if argv[0] != "sh" {
				t.Fatalf("%s: %v", c.why, argv)
			}
			return c.sh, c.she, c.shrc
		}
		l, why := sysMeasure("srv")
		if l.OK != c.wantLoad || l.Sys.Got != c.wantSys || why != c.wantWhy || ps != c.wantPS {
			t.Errorf("%s: 부하 %v 수치 %v 까닭 %q PowerShell %v", c.why, l.OK, l.Sys.Got, why, ps)
			continue
		}
		if c.wantSys && (l.Sys.Up != c.up || l.Sys.MemT != c.memT || l.Sys.DiskF != c.diskF || l.Sys.CPU != c.cpu) {
			t.Errorf("%s: 여섯 값 %+v", c.why, l.Sys)
		}
	}
	// PowerShell 조각은 -EncodedCommand(UTF-16LE base64)로 — 풀면 조각 그대로
	a := winArgs()
	b, err := base64.StdEncoding.DecodeString(a[len(a)-1])
	if err != nil || len(b)%2 != 0 {
		t.Fatalf("인코딩: %v", err)
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	if string(utf16.Decode(u)) != winSnip || a[len(a)-2] != "-EncodedCommand" {
		t.Fatalf("풀린 조각이 다름: %v", a[:len(a)-1])
	}
}

// 설정 machine 줄에 없는 hc 기계(hc machine ls에 등록된 것) → 카드(no_queue)와 수치(sysTick이 잰 load.tsv 줄), 끊긴 것은 모름, Windows 실패는 모름 + 까닭.
// 자리·레인 칸은 null, 지문·advise는 그 기계를 안 본다(끊겨도 지문이 그대로)
func TestStateNoQueueMachines(t *testing.T) {
	mls := `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"},{"name":"srv","state":"connected"},{"name":"win","state":"connected"},{"name":"off","state":"disconnected"}]}`
	stFx(t, mls)
	oc, ol, ot := CONN, LOADS, SYSTRY
	t.Cleanup(func() { CONN, LOADS, SYSTRY = oc, ol, ot })
	now := time.Now()
	// sysTick이 잰 것처럼: srv는 부하·수치, win은 sh 없음 + PowerShell 실패
	CONN = []string{"w", "x", "srv", "win"}
	LOADS = map[string]mLoad{"srv": {L1: 0.5, Cores: 4, OK: true, Sys: sysM{Got: true, Up: 3600, CPU: 12.5, MemT: 8000, MemF: 3000, DiskT: 50000, DiskF: 20000}}}
	SYSTRY = map[string]string{"srv": "", "win": "sh 없음 — PowerShell로도 못 잼(종료 1)"}
	old, err := os.ReadFile(DATA + "/load.tsv")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(DATA+"/load.tsv", append(old, loadNoQueueRows(loadRecs(), now)...), 0o644); err != nil {
		t.Fatal(err)
	}
	s := stateCollect(now)
	by := map[string]opsstate.Machine{}
	var names []string
	for _, m := range s.Machines {
		by[m.Name], names = m, append(names, m.Name)
	}
	if strings.Join(names, ",") != "m,w,x,srv,win,off" {
		t.Fatalf("기계 차례(설정 줄 → 등록된 hc 기계): %v", names)
	}
	if v := by["srv"]; !v.NoQueue || v.Reach != "ok" || v.MeasuredAt == nil || *v.CPUPct != 12.5 || *v.MemFree != 3000 || v.LoadPerCore == nil || *v.LoadPerCore != 0.125 ||
		v.Seats != nil || v.Lanes != nil || v.Free != nil || v.Work == nil {
		t.Errorf("설정에 없는 닿은 기계: %+v", v)
	}
	if v := by["win"]; !v.NoQueue || v.Reach != "ok" || v.MeasuredAt != nil || v.SysWhy != "sh 없음 — PowerShell로도 못 잼(종료 1)" {
		t.Errorf("Windows 실패는 모름 + 까닭: %+v %q", v.Sys, v.SysWhy)
	}
	if v := by["off"]; !v.NoQueue || v.Reach != "unknown" || v.Why != "연결 안 됨" {
		t.Errorf("끊긴 등록 기계: %+v", v)
	}
	if by["w"].NoQueue || by["m"].NoQueue {
		t.Error("설정 줄 기계는 no_queue 아님")
	}
	// 지문·advise 밖: 대기열 밖 기계가 끊기거나 붙어도 지문이 같고, 끊긴 기계 항목이 없다
	s2 := s
	s2.Machines = append([]opsstate.Machine(nil), s.Machines...)
	s2.Machines[5] = opsstate.Machine{Name: "off", Reach: "ok", NoQueue: true}
	if opsstate.Fingerprint(s) != opsstate.Fingerprint(s2) {
		t.Error("대기열 밖 기계가 지문을 바꿈")
	}
	for _, it := range opsstate.Advise(s, opsstate.Facts{}, opsstate.Thresholds{}) {
		if strings.Contains(it.What+it.Evidence, "off") || strings.Contains(it.What+it.Evidence, "srv") {
			t.Errorf("advise가 대기열 밖 기계를 봄: %+v", it)
		}
	}
	// 다음 바퀴 재기 간격: 이번에 시도한 기계는 시도 때가 남아 2분 안에는 다시 안 잰다(Windows 실패도 바퀴마다 부르지 않게)
	r := loadRecs()
	if r["win"].sent < now.Unix() || r["win"].why == "" || r["srv"].l.Sys.At != now.Unix() {
		t.Errorf("시도 때·까닭·잰 때: %+v %+v", r["win"], r["srv"].l.Sys)
	}
}

// 감사 atpa73i 중간 1: 원격 머리 X + 부하·수치 조각을 인자 없이(sysMeasure·sysTick·cordon의 꼴) dash(리눅스 /bin/sh)로 돌려도 load·sys 두 줄.
// 인자 없는 shift에 dash가 셸을 끝냈다(종료 2). dash가 없는 기계는 그 기계 sh로 같은 꼴을 돌린다
func TestSysSnipDashNoArgs(t *testing.T) {
	sh := "sh"
	if p, err := exec.LookPath("dash"); err == nil {
		sh = p
	} else if _, err := os.Stat("/bin/dash"); err == nil {
		sh = "/bin/dash"
	}
	for _, args := range [][]string{{"_"}, {"_", "-"}} {
		out, err := exec.Command(sh, append([]string{"-c", X + sysOnlySnip}, args...)...).CombinedOutput()
		if l := loadParse(string(out)); err != nil || !l.OK || !l.Sys.Got {
			t.Fatalf("%s 인자 %v: %v %q", sh, args[1:], err, out)
		}
	}
	t.Logf("셸 %s", sh)
}

// 감사 atpa73i 낮음 2·1: sysTick은 대기열 밖 기계를 2분(sysEvery)에 한 번만 잰다(실패해도 시도 때로), 연결 안 된 기계는 안 잰다.
// 끊긴 지 하루(noQueueKeep) 넘은 줄은 load.tsv에서 빠진다
func TestSysTickNoQueueInterval(t *testing.T) {
	setData(t)
	ol, oc, od, ocf, ox, ot, ols, oo := LOCAL, CONN, dry, confLines, sysExecF, SYSTRY, LOADS, sysOSF
	t.Cleanup(func() {
		LOCAL, CONN, dry, confLines, sysExecF, SYSTRY, LOADS, sysOSF = ol, oc, od, ocf, ox, ot, ols, oo
	})
	sysOSF = func(string) string { return "" } // OS 모름 — 등록부·hc에 묻지 않는다
	LOCAL, dry = "here", false
	confLines = []string{"local here", "machine here 3 - -", "repo p here /x"} // 이 기계(LOCAL)는 로컬 sh로 재서 sysExecF를 안 거친다(calls["here"] 0)
	CONN = []string{"srv", "win"}                                              // gone은 연결 안 됨
	calls := map[string]int{}
	var mu sync.Mutex
	sysExecF = func(m string, argv ...string) (string, string, int) {
		mu.Lock()
		calls[m]++
		mu.Unlock()
		if m == "win" {
			return "", "", 3
		}
		return "load 0.50 4\nsys 3600 12.5 8000 3000 50000 20000\n", "", 0
	}
	write := func(now time.Time) {
		if err := os.WriteFile(DATA+"/load.tsv", []byte(loadNoQueueRows(loadRecs(), now)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ { // 두 바퀴 — 두 번째는 2분 안
		LOADS = map[string]mLoad{}
		sysTick()
		write(time.Now())
	}
	if calls["srv"] != 1 || calls["win"] != 1 || calls["gone"] != 0 || calls["here"] != 0 {
		t.Fatalf("2분 안 두 바퀴: 부름 %v (srv·win 한 번씩, gone·here 0)", calls)
	}
	// 끊긴 지 하루 넘은 줄은 빠지고, 하루 안이면 남는다
	CONN = []string{"srv"}
	LOADS, SYSTRY = map[string]mLoad{}, map[string]string{}
	write(time.Now().Add(noQueueKeep / 2 * time.Second))
	if r := loadRecs(); r["win"].m != "win" {
		t.Fatalf("하루 안 끊긴 줄은 남음: %v", r)
	}
	write(time.Now().Add(2 * noQueueKeep * time.Second))
	if r := loadRecs(); r["win"].m != "" || r["srv"].m != "srv" {
		t.Fatalf("하루 넘게 끊긴 줄은 빠짐, 연결된 줄은 남음: %v", r)
	}
}

// 손잡이 host_only(바탕 운영체제만 있는 기계, 2026-11-30 사용자 결정): 그 기계는 재지 않고(원격 호출 0 — PowerShell 포함) load.tsv 줄도 없고
// 상태 한 장 machines[]에 없다. 손잡이가 없으면(기본 -) 지금과 같다 — 위 TestSysTickNoQueueInterval·TestStateNoQueueMachines
func TestHostOnly(t *testing.T) {
	setData(t)
	ol, oc, od, ocf, ox, ot, ols := LOCAL, CONN, dry, confLines, sysExecF, SYSTRY, LOADS
	t.Cleanup(func() { LOCAL, CONN, dry, confLines, sysExecF, SYSTRY, LOADS = ol, oc, od, ocf, ox, ot, ols })
	LOCAL, dry = "here", false
	confLines = []string{"local here", "machine here 3 - -", "repo p here /x", "machine hq 3 - -", "host_only win, hq"}
	CONN = []string{"srv", "win", "hq"}
	calls := map[string]int{}
	var mu sync.Mutex
	sysExecF = func(m string, argv ...string) (string, string, int) {
		mu.Lock()
		calls[m]++
		mu.Unlock()
		return "", "sh: not found", 127 // 부르면 sh 없음 → PowerShell까지 두 번 부른다
	}
	LOADS = map[string]mLoad{}
	sysTick()
	if calls["win"] != 0 || calls["hq"] != 0 || calls["srv"] == 0 {
		t.Fatalf("host_only 기계를 부름: %v", calls)
	}
	if rows := loadNoQueueRows(loadRecs(), time.Now()); strings.Contains(rows, "win\t") || !strings.Contains(rows, "srv\t") {
		t.Fatalf("load.tsv 대기열 밖 줄: %q", rows)
	}

	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"},{"name":"srv","state":"connected"},{"name":"win","state":"connected"}]}`)
	confLines = append(confLines, "host_only win,x")
	var names []string
	for _, m := range stateCollect(time.Now()).Machines {
		names = append(names, m.Name)
	}
	if strings.Join(names, ",") != "m,w,srv" {
		t.Fatalf("상태 한 장 기계: %v (win·x 빠져야)", names)
	}
}

// 멈춘 기계가 병합기 추측 검증 기계(설정 merger_verifiers)면 칩 낱말은 「병합 검증 전용」, 아니면 「멈춤」 — 까닭 글을 훑지 않는다
// (2026-11-30 사용자 「병합 검증 전용 유지, 표시만 고침」 — mini-m6-3의 「멈춤」을 고장으로 봤다)
func TestStatePausedMergeVerifierTag(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"}]}`)
	confLines = append(confLines, "merger_verifiers app x,y")
	now := time.Now()
	for _, a := range [][]string{{"pause@x", "1", "--why", "레인 안 받음"}, {"pause@w", "1", "--why", "병합 검증 전용으로 쓰자"}} { // w의 까닭 글에 낱말이 있어도 설정 사실만 본다
		if err := knobSet(a, now); err != nil {
			t.Fatal(err)
		}
	}
	knobOnce, knobES = sync.Once{}, nil
	by := map[string]opsstate.Machine{}
	for _, m := range stateCollect(now).Machines {
		by[m.Name] = m
	}
	if g := by["x"].SteerTags; len(g) != 1 || g[0] != "병합 검증 전용" || !strings.Contains(by["x"].Steer, "병합 검증 전용(") || !strings.Contains(machAdj("x"), "병합 검증 전용(") { // S-7: status 조정 글(machAdj)도 같은 낱말
		t.Errorf("병합 검증 기계의 멈춤: %q (원문 %q)", g, by["x"].Steer)
	}
	if g := by["w"].SteerTags; len(g) != 1 || g[0] != "이번 일까지만" {
		t.Errorf("병합 검증 기계 아닌 멈춤: %q", g)
	}
	if !strings.Contains(webPage, `!tags.includes("병합 검증 전용")`) {
		t.Error("화면이 「병합 검증 전용」 기계에 「병합 검증」 칩을 겹쳐 냄")
	}
}

// 칩 글은 조정마다 짧은 낱말(20자 안), 원문(긴 손잡이 까닭)은 steer — 화면은 칩에 steer_tags, title에 steer
func TestMachAdjTagsShort(t *testing.T) {
	stFx(t, `{"machines":[]}`)
	long := "2026-11-27 사용자 『병합 검증 전용 기계로 쓰자 — 레인은 안 띄우고 병합기 추측 검증만 받는다』 지휘 결정"
	now := time.Now()
	for _, a := range [][]string{{"pause@x", "1", "--why", long}, {"seats@x", "1", "--why", long}} {
		if err := knobSet(a, now); err != nil {
			t.Fatal(err)
		}
	}
	knobOnce, knobES = sync.Once{}, nil
	tags, full := machAdjTags("x")
	if len(tags) != 2 || full != machAdj("x") || !strings.Contains(full, long) {
		t.Fatalf("낱말 %q 원문 %q", tags, full)
	}
	for _, g := range tags {
		if n := len([]rune(g)); n > 20 || strings.Contains(g, "사용자") {
			t.Errorf("칩 글이 김(%d자): %q", n, g)
		}
	}
	// 3판(ht-board-redesign): 긴 자리 낱말(「자리 n(바닥 … · 자동: …)」)은 칩에서 빼 자리 점·펼친 칸으로 — 기본 화면에 잘린 글(줄임표) 0
	for _, want := range []string{"x.steer_tags", `title="${esc(full)}"`, `!/^자리 /.test(t)`, "자리 · 레인 없음"} {
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 %q 없음", want)
		}
	}
	if strings.Contains(webPage, "${esc(x.steer)}</span>") || strings.Contains(webPage, "text-overflow: ellipsis") {
		t.Error("칩에 손잡이 원문을 통째로 쓰거나 글을 줄임표로 자름")
	}
}
