package main

// 웹 상황판(web.go·sysm.go·statesys.go — docs/ops/web.md): 재기 조각(실제 sh로)·기록 칸 왕복·접근(127.0.0.1 통과, web_deny·whois 실패 403,
// GET 말고 405)·화면에 바깥 자원 없음·/api/state는 이 실행 파일의 「state --json」 그대로·하는 일 고르기·NAS 한 장 읽기

import (
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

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

// 실제 sh로 이 기계에서 — 값이 차고, 늘어난 시간이 1초 안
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
	if took > time.Second {
		t.Fatalf("조각이 %v 걸림 — 1초 안이어야", took)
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
	s := sysM{Got: true, Up: -1, CPU: 12.5, MemT: 100, MemF: 40, DiskT: 1000, DiskF: 900, At: 1700000000} // 가동 칸 모름(「-」)도 왕복
	row := Row(strings.Split("m\t1.00\t8\t1700000000\t0\t5\t-\t0\t0\t-\t5\t-\t0\t0"+sysCols(s), "\t"))
	if g := sysRow(row); g != s {
		t.Fatalf("왕복: %+v → %+v", s, g)
	}
	if g := sysRow(Row(strings.Split("m\t1.00\t8\t1700000000\t0\t5\t-\t0\t0\t-\t5\t-\t0\t0", "\t"))); g.Got {
		t.Fatalf("옛 줄: %+v", g)
	}
	if sysCols(sysM{}) != strings.Repeat("\t-", 7) {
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
		`fetch("/api/state"`, "연결 끊김 · 마지막 갱신", "전에 잼"} {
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
		{hcjson.Terminal{Name: "ht-a", Status: "working"}, "lane", "감사 중(1번째)", true},
		{hcjson.Terminal{Name: "audit-x-1a2b", Status: "done"}, "audit", "감사 · 끝남", true},
		{hcjson.Terminal{Address: "box/t9", Name: "anything", Agent: "env"}, "merge", "병합 검증 · 추측 (p)", true}, // 이름이 아니라 병합기 기록의 주소로
		{hcjson.Terminal{Address: "box/t8", Name: "anything", Agent: "env"}, "", "", false},
		{hcjson.Terminal{Name: "inquiry-loop", Status: "idle"}, "agent", "쉼", true},
		{hcjson.Terminal{Name: "pool-proxy", Agent: "env"}, "", "", false},
		{hcjson.Terminal{Name: "hc-sweep-nas", Agent: "sh"}, "", "", false},
	} {
		w, ok := workOf(c.t, lanes, merges)
		if ok != c.ok || ok && (w.Kind != c.kind || w.Stage != c.stg) {
			t.Errorf("%s: %+v %v", c.t.Name, w, ok)
		}
	}
}

// 상태 한 장에 싣기: 잰 기계는 값과 잰 때, 못 잰 기계는 null과 까닭(0이 아님), 닿지 않는 기계는 칸 없음, 하는 일은 그 기계 이름 붙은 에이전트만 띄운 때와 함께
func TestStateSys(t *testing.T) {
	fakeHC(t)
	ol := LOCAL
	t.Cleanup(func() { LOCAL = ol })
	LOCAL = "here"
	s := opsstate.State{Machines: []opsstate.Machine{{Name: "here", Reach: "ok"}, {Name: "box", Reach: "ok"}, opsstate.MachineUnknown("gone", "연결 안 됨")},
		Lanes: []opsstate.Lane{{Name: "ht-a", Stage: "작업 중(working)"}},
		Merge: []opsstate.MergeLine{{Project: "p", Waits: []opsstate.MergeWait{{Machine: "box", Addr: "box/t3", Role: "몫 1/2"}}}}}
	recs := map[string]loadRec{"here": {l: mLoad{Sys: sysM{Got: true, Up: 3600, CPU: 20, MemT: 100, MemF: 40, DiskT: -1, DiskF: -1, At: 1700000000}}}}
	terms := []hcjson.Terminal{
		{Address: "t1", State: "live", Name: "ht-a", HasName: true, Status: "working"},
		{Address: "t2", State: "live", Name: "pool-proxy", HasName: true, Agent: "env"},
		{Address: "box/t3", State: "live", Name: "v-1", HasName: true, Agent: "env"},
		{Address: "gone/t4", State: "live", Name: "x", HasName: true, Status: "working"},
		{Address: "t5", State: "live", Status: "working"}, // 이름 없음 — HUD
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
	if len(h.Work) != 1 || h.Work[0].Name != "ht-a" || h.Work[0].Kind != "lane" || h.Work[0].Since == nil || h.Work[0].Since.UnixMilli() != 1700000000000 {
		t.Fatalf("이 기계 하는 일(프록시·이름 없음 뺌): %+v", h.Work)
	}
	if len(b.Work) != 1 || b.Work[0].Kind != "merge" || b.Work[0].Stage != "병합 검증 · 몫 1/2 (p)" || g.Work != nil || src.Calls != 2 {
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
