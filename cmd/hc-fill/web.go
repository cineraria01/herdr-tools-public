package main

// 웹 상황판 hc-fill web(2026-11-30 ht-web-board, docs/ops/web.md — 사용자 「지휘컴에서는 전체 서버들 상태를 웹페이지에서 볼수 있으면 좋겠는데」
// → 「Go 내장 웹 화면 (추천)」·「Tailscale 안 기기도 (휴대폰 포함)」, 시안 승인 「이 시안대로 만들기 (추천)」).
// 표준 net/http + embed 한 파일 화면. GET /api/state는 이 실행 파일의 「state --json」 출력 그대로(같은 함수 — 새 판정 없음, 손잡이·설정을
// 요청마다 새로 읽게 따로 띄운다), GET /는 화면(주의 문턱 손잡이를 박아 넣음). 읽기만 — GET 말고는 405.
// 듣는 곳은 127.0.0.1과 이 기계 Tailscale IPv4. 127.0.0.1 밖 요청은 tailscale whois로 기계 이름을 보고 손잡이 web_deny면 403, whois를 못 하면 403.
// 늘 돌리기는 대기열 바퀴(run)가 지킴이(hc-launchd-guard)로 hc-fill-web 터미널을 띄우고(webKick), 새 판은 selfexec로 스스로 넘어간다

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"herdr-tools/internal/proc"
	"herdr-tools/internal/selfexec"
)

//go:embed web/index.html
var webHTML string

// webCSS: 화면 모양(index.html 600줄 한도로 뗌 — 2026-12-03 ht-board-busy-truth). 바깥 파일을 부르지 않고(<link> 없음 — 화면 한 응답,
// TestWebPage 지킴) 서버가 index.html의 <style> 자리 BOARDCSS 표식에 넣는다
//
//go:embed web/board.css
var webCSS string

// webPage: 내보내는 화면 한 장(index.html + board.css)
var webPage = strings.Replace(webHTML, "/*BOARDCSS*/", webCSS, 1)

func init() { register("web", webCmd) }

// webTerm: 지킴이가 띄우는 터미널 이름
const webTerm = "hc-fill-web"

// webConf: 화면이 쓰는 손잡이(주의 문턱은 화면에, 막을·쓸 기계 목록은 서버만). CanWrite·WriteWhy는 GET / 때 요청한 기기 기준(webwrite.go)
type webConf struct {
	SSDCritPct int      `json:"ssd_crit_pct"`
	SSDCritGB  int      `json:"ssd_crit_gb"`
	SSDWarnPct int      `json:"ssd_warn_pct"`
	MemWarnPct int      `json:"mem_warn_pct"`
	CPUWarnPct int      `json:"cpu_warn_pct"`
	TierDef    int      `json:"tier_def"`
	Deny       []string `json:"deny,omitempty"`
	Write      []string `json:"write,omitempty"`
	CanWrite   bool     `json:"can_write"`
	WriteWhy   string   `json:"write_why"`
}

func webConfNow() webConf {
	return webConf{SSDCritPct: knobInt("web_ssd_crit_pct"), SSDCritGB: knobInt("web_ssd_crit_gb"), SSDWarnPct: knobInt("web_ssd_warn_pct"),
		MemWarnPct: knobInt("web_mem_warn_pct"), CPUWarnPct: knobInt("web_cpu_warn_pct"), TierDef: tierDef,
		Deny: knobList("web_deny"), Write: knobList("web_write")}
}

// knobList: 쉼표 목록 손잡이(- = 없음)
func knobList(k string) []string {
	var o []string
	for _, d := range strings.Split(conf(k), ",") {
		if d = strings.TrimSpace(d); d != "" && d != "-" {
			o = append(o, d)
		}
	}
	return o
}

// webCmd: web [--port <n>] — 서버. web --conf는 화면 손잡이 json 한 줄(서버가 손잡이를 새로 읽으려 부르는 속 명령)
func webCmd(args []string) {
	port, confOnly := knobInt("web_port"), false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--conf":
			confOnly = true
		case args[i] == "--port" && i+1 < len(args) && isDigits(args[i+1]):
			port = atoi10(args[i+1])
			i++
		default:
			usage()
		}
	}
	if confOnly {
		if err := json.NewEncoder(os.Stdout).Encode(webConfNow()); err != nil {
			die("%v", err)
		}
		exit(0)
	}
	if port <= 0 || port > 65535 {
		die("web: 포트가 없다(손잡이 web_port %d — 0이면 꺼짐)", port)
	}
	w := newWebSrv()
	self := selfexec.New("hc-fill web", func(l string) { say("%s %s", stampLog(), l) })
	go func() { // 새 판으로 넘어가기 — 요청 사이 아무 때나(쥔 잠금·자식 없음, 듣는 소켓은 exec 때 닫혀 새 판이 다시 연다)
		for range time.Tick(time.Minute) {
			self.Check()
		}
	}()
	hosts := []string{"127.0.0.1"}
	if ip := tsIP(); ip != "" {
		hosts = append(hosts, ip)
	} else {
		say("%s Tailscale IPv4를 모름 — 127.0.0.1에서만 듣는다", stampLog())
	}
	w.hosts = webHosts(append(hosts, "localhost"), port)
	errc := make(chan error, len(hosts))
	for _, h := range hosts {
		ln, err := net.Listen("tcp", net.JoinHostPort(h, strconv.Itoa(port)))
		if err != nil {
			die("web: %v", err)
		}
		say("%s 듣는 곳 http://%s/", stampLog(), ln.Addr())
		go func() { errc <- http.Serve(ln, w) }()
	}
	die("web: %v", <-errc)
}

// webSrv: 바깥 호출(상태 한 장·손잡이·whois)은 함수 칸 — 시험이 바꿔 끼운다. 바깥 명령은 저장소 실행기 proc(상한·무리 거두기 — 도는 자식이
// 있으면 selfexec가 넘어가지 않는다)로 띄워 요청 context 대신 상한으로 끊는다
type webSrv struct {
	state func() ([]byte, error)
	conf  func() (webConf, error)
	whois func(addr string) (string, error)
	act   func(by string, args []string) ([]byte, error) // hc-fill machine <args> — 누가는 by(webwrite.go)
	hosts map[string]bool                                // 쓰기가 받는 Host 머리말(듣는 주소:포트 — DNS 되묶기 막기)

	mu     sync.Mutex
	st     []byte // 마지막 상태 한 장 — 보는 사람이 여럿이어도 stateFresh 안에서는 한 번만 모은다
	stAt   time.Time
	cf     webConf
	cfAt   time.Time
	cfGood bool
	lg     *webLog // 마지막 「최근 바꾼 것」(logFresh 안에서는 일지를 한 번만 읽는다)
	lgAt   time.Time
}

const (
	stateFresh = 3 * time.Second
	confFresh  = 30 * time.Second
)

func newWebSrv() *webSrv {
	return &webSrv{state: func() ([]byte, error) { return selfOut("state", "--json") },
		conf: func() (webConf, error) {
			var c webConf
			b, err := selfOut("web", "--conf")
			if err == nil {
				err = json.Unmarshal(b, &c)
			}
			return c, err
		},
		whois: tsWhois, act: webMachineCmd}
}

// selfOut: 이 실행 파일을 새로 띄워 표준 출력(손잡이·설정을 그때 읽는다 — 이 프로세스는 처음 한 번만 읽는다), 상한 1분
func selfOut(args ...string) ([]byte, error) {
	var o, e bytes.Buffer
	c := exec.Command(SELF, args...)
	c.Stdout, c.Stderr = &o, &e
	if err := proc.RunMax(c, time.Minute); err != nil {
		return nil, fmt.Errorf("hc-fill %s: %v %s", strings.Join(args, " "), err, strings.TrimSpace(e.String()))
	}
	return o.Bytes(), nil
}

func (w *webSrv) confNow() (webConf, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cfGood && time.Since(w.cfAt) < confFresh {
		return w.cf, nil
	}
	c, err := w.conf()
	if err != nil {
		return webConf{}, err
	}
	w.cf, w.cfAt, w.cfGood = c, time.Now(), true
	return c, nil
}

// access: 보는 기기(빈 값 = 127.0.0.1 — 이 기계)와 막을 까닭(빈 값 = 통과). 127.0.0.1은 통과, 그 밖은 whois 기계 이름이 web_deny면,
// whois·손잡이를 못 읽으면 막는다(모름은 막음)
func (w *webSrv) access(r *http.Request) (who, why string) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); err == nil && ip != nil && ip.IsLoopback() {
		return "", ""
	}
	name, err := w.whois(r.RemoteAddr)
	if err != nil || name == "" {
		return "", "누가 보는지 모름(tailscale whois 실패) — 막음"
	}
	c, err := w.confNow()
	if err != nil {
		return name, "손잡이를 못 읽음 — 막음"
	}
	for _, d := range c.Deny {
		if strings.EqualFold(d, name) {
			return name, "이 기계(" + name + ")는 막혀 있음(손잡이 web_deny)"
		}
	}
	return name, ""
}

func (w *webSrv) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	who, why := w.access(r)
	switch {
	case why != "" && r.URL.Path == webActPath: // 쓰기 길의 답은 늘 JSON(화면 카드가 까닭을 그대로 보인다)
		webErr(rw, http.StatusForbidden, why)
		return
	case why != "":
		http.Error(rw, why, http.StatusForbidden)
		return
	}
	if r.URL.Path == webActPath { // 쓰기 길 하나 — POST만(webwrite.go)
		w.serveAct(rw, r, who)
		return
	}
	if r.Method != http.MethodGet {
		rw.Header().Set("Allow", http.MethodGet)
		http.Error(rw, "읽기만 — GET만 받는다(바꾸기는 POST "+webActPath+" 하나)", http.StatusMethodNotAllowed)
		return
	}
	rw.Header().Set("Cache-Control", "no-store")
	switch r.URL.Path {
	case "/":
		c, err := w.confNow()
		if err != nil {
			http.Error(rw, "손잡이를 못 읽음: "+err.Error(), http.StatusBadGateway)
			return
		}
		c.CanWrite, c.WriteWhy = w.canWrite(r, who, c)
		c.Deny, c.Write = nil, nil // 화면에는 문턱과 이 기기의 쓰기 됨·안 됨만
		j, _ := json.Marshal(c)
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(rw, strings.Replace(webPage, "/*WEBCONF*/null", string(j), 1))
	case "/api/state":
		b, err := w.stateNow()
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadGateway)
			return
		}
		rw.Header().Set("Content-Type", "application/json; charset=utf-8")
		rw.Write(b)
	case webLogPath:
		webJSON(rw, http.StatusOK, w.machLogNow())
	default:
		http.NotFound(rw, r)
	}
}

func (w *webSrv) stateNow() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.st != nil && time.Since(w.stAt) < stateFresh {
		return w.st, nil
	}
	b, err := w.state()
	if err != nil {
		return nil, err
	}
	w.st, w.stAt = b, time.Now()
	return b, nil
}

// tsCands: PATH에 없을 때 볼 Tailscale CLI 자리(cmd/hc-sweep/tailscale.go와 같은 목록)
var tsCands = []string{"/Applications/Tailscale.app/Contents/MacOS/Tailscale", "/opt/homebrew/bin/tailscale", "/usr/local/bin/tailscale"}

func tsPath() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	for _, p := range tsCands {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// tsIP: 이 기계 Tailscale IPv4(첫 줄), 모르면 빈 값
func tsIP() string {
	p := tsPath()
	if p == "" {
		return ""
	}
	out, err := proc.OutputMax(exec.Command(p, "ip", "-4"), 10*time.Second)
	if err != nil {
		return ""
	}
	ip, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if net.ParseIP(ip) == nil {
		return ""
	}
	return ip
}

// tsWhois: 요청 주소의 Tailscale 기계 이름(ComputedName, 없으면 Name의 첫 마디)
func tsWhois(addr string) (string, error) {
	p := tsPath()
	if p == "" {
		return "", errors.New("tailscale CLI 없음")
	}
	out, err := proc.OutputMax(exec.Command(p, "whois", "--json", addr), 10*time.Second)
	if err != nil {
		return "", err
	}
	var x struct {
		Node struct{ ComputedName, Name string }
	}
	if err := json.Unmarshal(out, &x); err != nil {
		return "", err
	}
	if x.Node.ComputedName != "" {
		return x.Node.ComputedName, nil
	}
	n, _, _ := strings.Cut(x.Node.Name, ".")
	return n, nil
}

// webKick: 바퀴 끝(run2.go) — 손잡이 web_port가 0이 아니고 이번 hc ls에 이 기계 hc-fill-web 터미널이 없으면 곁의 지킴이로 「hc-fill web」을
// 띄운다(지킴이가 그 이름 터미널이 살아 있으면 아무것도 안 함 — 겹쳐 띄우지 않는다). 지킴이가 없으면 손으로 띄우는 법은 docs/ops/web.md
func webKick() {
	if dry || knobInt("web_port") <= 0 {
		return
	}
	for _, t := range TERMS {
		if t.M == LOCAL && t.Name == webTerm {
			return
		}
	}
	guard := filepath.Join(filepath.Dir(SELF), "hc-launchd-guard")
	if st, err := os.Stat(guard); err != nil || st.Mode()&0o111 == 0 {
		return
	}
	if out, err := proc.CombinedMax(exec.Command(guard, "--log", DATA+"/web.log", webTerm, "--", SELF, "web"), 90*time.Second); err != nil {
		say("웹 상황판을 못 띄움(다음 바퀴에 다시): %v %s", err, strings.TrimSpace(string(out)))
	}
}
