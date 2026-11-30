package main

// 웹 상황판에서 기계 조정(ht-web-machine-ctl, 2026-12-01 사용자 「http://127.0.0.1:8780/ 에서 바로 내가 자리 수나, 이런것 지정하면 바로바로
// 실시간으로 지정 되도록」 「급하게 그 컴퓨터를 워커 순위에서 빼거나, 워커로 이번 일까지만 하고 다음 일부터는 안하게」 → 한 쪽 설계 승인 「새 일만 막기 (추천)」).
// 화면 단추는 명령줄과 같은 길이다 — POST /api/machine 하나가 검사 뒤 이 실행 파일의 「machine <기계> --<동작> …」(machineAct)을 새로 띄운다
// (설정·손잡이를 그때 읽고, 이 상주 프로세스의 손잡이 캐시·종료 경로를 건드리지 않는다 — /api/state와 같은 까닭). 새 저장소·새 판정 없음.
// 일지의 누가는 「web:<Tailscale 기계 이름>」·「web:이 기계」(자식의 HC_TERMINAL_ID — knobBy·일지가 읽는 그 값).
// 막는 장치(하나라도 어긋나면 거절하고 아무것도 안 바꿈): 누가(127.0.0.1 또는 손잡이 web_write 기계 — web_deny·whois 실패는 access가 이미 막음) ·
// 다른 사이트(Host = 듣는 주소, Origin·Sec-Fetch-Site 같은 곳, application/json + X-HC-Fill: 1 — CORS 허락 머리말은 어디에도 안 냄, 본문 4KB) ·
// 무엇을(동작 일곱 낱말 = 여섯 조정, 설정 machine 줄의 대기열 기계, 값은 손잡이 검사, 기간 0~1440분). docs/ops/web.md 「기계 조정」

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"herdr-tools/internal/journal"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/proc"
)

const (
	webActPath = "/api/machine"
	webLogPath = "/api/machine-log"
	webBodyMax = 4 << 10
	webWhyMax  = 200
	webForMax  = 1440
	webWhyDef  = "웹 상황판"
	webLogN    = 10 // 카드마다 「최근 바꾼 것」 줄 수
	logFresh   = 10 * time.Second
)

// webActs: 화면이 바꿀 수 있는 동작 — machineAct 낱말 그대로(지목만은 켬 pinned-only·끔 all-lanes 둘). 레인·병합기·다른 손잡이는 이 길로 못 바꾼다
var webActs = map[string]bool{maAccept: true, maDrain: true, maOut: true, maSeats: true, maTier: true, maPinned: true, maAll: true}

// webActReq: POST 본문. For는 분(0 = 계속), Why가 비면 「웹 상황판」
type webActReq struct {
	Machine string `json:"machine"`
	Act     string `json:"act"`
	Value   string `json:"value"`
	For     int    `json:"for"`
	Why     string `json:"why"`
}

var webMachName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// webHosts: 쓰기가 받는 Host 머리말 — 듣는 주소마다 「주소:포트」
func webHosts(hs []string, port int) map[string]bool {
	m := map[string]bool{}
	for _, h := range hs {
		m[h+":"+strconv.Itoa(port)] = true
	}
	return m
}

// canWrite: 이 요청의 기기가 바꿀 수 있는가(GET /의 단추 켬·끔과 POST 관문이 같은 판정). who 빈 값 = 127.0.0.1
func (w *webSrv) canWrite(r *http.Request, who string, c webConf) (bool, string) {
	if !w.hosts[r.Host] {
		return false, "이 주소(" + r.Host + ")로는 보기만 — 127.0.0.1이나 Tailscale IP 주소로 열면 바꿀 수 있다"
	}
	if who == "" {
		return true, ""
	}
	for _, x := range c.Write {
		if strings.EqualFold(x, who) {
			return true, ""
		}
	}
	return false, "이 기기(" + who + ")에서는 보기만 — 손잡이 web_write에 없음"
}

// webCSRF: 다른 사이트가 몰래 보내는 요청 막기(빈 값 = 통과)
func webCSRF(r *http.Request, hosts map[string]bool) string {
	if !hosts[r.Host] {
		return "Host가 이 서버 주소가 아님(" + r.Host + ")"
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
		return "다른 곳에서 온 요청(Origin " + o + ")"
	}
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" {
		return "다른 곳에서 온 요청(Sec-Fetch-Site " + s + ")"
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return "Content-Type이 application/json이 아님"
	}
	if r.Header.Get("X-HC-Fill") != "1" {
		return "머리말 X-HC-Fill: 1이 없음"
	}
	return ""
}

func webJSON(rw http.ResponseWriter, code int, v any) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.Header().Set("Cache-Control", "no-store")
	rw.WriteHeader(code)
	json.NewEncoder(rw).Encode(v)
}

func webErr(rw http.ResponseWriter, code int, msg string) {
	webJSON(rw, code, map[string]string{"error": msg})
}

// serveAct: POST /api/machine — 검사(위 차례) → hc-fill machine → 결과 JSON. 거절은 아무것도 안 바꾼다
func (w *webSrv) serveAct(rw http.ResponseWriter, r *http.Request, who string) {
	if r.Method != http.MethodPost {
		rw.Header().Set("Allow", http.MethodPost)
		webErr(rw, http.StatusMethodNotAllowed, "POST만 받는다")
		return
	}
	if why := webCSRF(r, w.hosts); why != "" {
		webErr(rw, http.StatusForbidden, why)
		return
	}
	c, err := w.confNow()
	if err != nil {
		webErr(rw, http.StatusForbidden, "손잡이를 못 읽음 — 막음")
		return
	}
	if ok, why := w.canWrite(r, who, c); !ok {
		webErr(rw, http.StatusForbidden, why)
		return
	}
	var q webActReq
	dec := json.NewDecoder(http.MaxBytesReader(rw, r.Body, webBodyMax))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			webErr(rw, http.StatusRequestEntityTooLarge, fmt.Sprintf("본문이 %dB를 넘음", webBodyMax))
			return
		}
		webErr(rw, http.StatusBadRequest, "본문을 못 읽음: "+err.Error())
		return
	}
	args, why := webArgs(q)
	if why != "" {
		webErr(rw, http.StatusBadRequest, why)
		return
	}
	st, err := w.stateNow()
	if err != nil {
		webErr(rw, http.StatusBadGateway, "상태 한 장을 못 읽음: "+err.Error())
		return
	}
	if why := webMachineOK(st, q); why != "" {
		webErr(rw, http.StatusBadRequest, why)
		return
	}
	by := "web:이 기계"
	if who != "" {
		by = "web:" + who
	}
	out, err := w.act(by, args)
	w.mu.Lock()
	w.st, w.lg = nil, nil // 바꾼 뒤 첫 갱신은 새로 모은 값
	w.mu.Unlock()
	if err != nil {
		webErr(rw, http.StatusConflict, err.Error())
		return
	}
	webJSON(rw, http.StatusOK, map[string]any{"ok": true, "msg": strings.TrimSpace(string(out)), "by": by})
}

// webArgs: 본문 → machine 인자(<기계> --<동작> [값] [--for n] --why 글). 거절 까닭이 있으면 그것
func webArgs(q webActReq) ([]string, string) {
	if !webMachName.MatchString(q.Machine) {
		return nil, fmt.Sprintf("기계 이름 꼴이 아님: %q", q.Machine)
	}
	if !webActs[q.Act] {
		return nil, fmt.Sprintf("모르는 동작: %q — %s", q.Act, "resume·pause·out·seats·tier·pinned-only·all-lanes")
	}
	a := []string{q.Machine, "--" + q.Act}
	if q.Act == maSeats || q.Act == maTier {
		r := machReq{M: q.Machine, Act: q.Act}
		d, ok := knob.Find(r.knob())
		if !ok {
			return nil, "모르는 손잡이: " + r.knob()
		}
		if q.Value != "-" {
			if err := d.Check(q.Value); err != nil {
				return nil, err.Error()
			}
		}
		a = append(a, q.Value)
	} else if q.Value != "" {
		return nil, "값은 자리·순위에만"
	}
	switch {
	case q.For < 0 || q.For > webForMax:
		return nil, fmt.Sprintf("기간은 0(계속) 또는 1~%d분: %d", webForMax, q.For)
	case q.For > 0 && (q.Act == maAccept || q.Act == maAll || q.Value == "-"):
		return nil, "기간은 값을 두는 조정에만(받기·풀기는 기한이 없다)"
	case q.For > 0:
		a = append(a, "--for", strconv.Itoa(q.For))
	}
	why := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, q.Why))
	if utf8.RuneCountInString(why) > webWhyMax {
		return nil, fmt.Sprintf("까닭은 %d자까지", webWhyMax)
	}
	if why == "" {
		why = webWhyDef
	}
	return append(a, "--why", why), ""
}

// webMachineOK: 상태 한 장 기준 — 설정 machine 줄의 대기열 기계이고, 받기 상태를 설정 파일이 정하지 않았을 것
func webMachineOK(st []byte, q webActReq) string {
	var s struct {
		Machines []opsstate.Machine `json:"machines"`
	}
	if err := json.Unmarshal(st, &s); err != nil {
		return "상태 한 장을 못 읽음: " + err.Error()
	}
	for _, m := range s.Machines {
		if m.Name != q.Machine {
			continue
		}
		if m.NoQueue {
			return "대기열 기계가 아님(레인 없음) — 조정할 것이 없다"
		}
		if (q.Act == maAccept || q.Act == maDrain || q.Act == maOut) && m.AcceptFrom == string(knob.FromFile) {
			return "받기 상태를 설정 파일(knobs.tsv)이 정함 — 실행 중 조정으로 바꾸지 않는다(설정 파일에서 고친다)"
		}
		return ""
	}
	return "설정에 없는 기계: " + q.Machine + " — machine 줄의 이름만"
}

// webMachineCmd: 이 실행 파일의 「machine <args>」 — 누가는 자식의 HC_TERMINAL_ID(운영 에이전트 표식은 넘기지 않는다), 상한 1분
func webMachineCmd(by string, args []string) ([]byte, error) {
	var o, e bytes.Buffer
	c := exec.Command(SELF, append([]string{"machine"}, args...)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "HC_TERMINAL_ID=") && !strings.HasPrefix(kv, oaEnvRun+"=") {
			c.Env = append(c.Env, kv)
		}
	}
	c.Env = append(c.Env, "HC_TERMINAL_ID="+by)
	c.Stdout, c.Stderr = &o, &e
	if err := proc.RunMax(c, time.Minute); err != nil {
		msg := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(e.String()), "hc-fill: "))
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	return o.Bytes(), nil
}

// 「최근 바꾼 것」(GET /api/machine-log): 일지(knob set·unset — 명령줄로 바꾼 것도)의 기계 조정 손잡이 줄, 기계마다 마지막 webLogN줄.
// 되돌리기는 손잡이마다 마지막 줄에만 — 일지의 전 값으로(전 값이 없었으면 풀기), 같은 POST 길로 보낸다
type webUndo struct {
	Act   string `json:"act"`
	Value string `json:"value"`
}

type webLogRow struct {
	At    time.Time `json:"at"`
	By    string    `json:"by"`
	What  string    `json:"what"`
	Until string    `json:"until"`
	Why   string    `json:"why"`
	Undo  *webUndo  `json:"undo"`
}

type webLog struct {
	Machines map[string][]webLogRow `json:"machines"`
	Why      string                 `json:"why"` // 일지를 못 읽은 까닭(빈 값 = 읽음)
}

var webLogKnobs = map[string]bool{"pause": true, "seats": true, "tier": true, "pinned_only": true}

func (w *webSrv) machLogNow() webLog {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.lg != nil && time.Since(w.lgAt) < logFresh {
		return *w.lg
	}
	l := machLog()
	w.lg, w.lgAt = &l, time.Now()
	return l
}

func machLog() webLog {
	l := webLog{Machines: map[string][]webLogRow{}}
	es, _, err := journal.Read(journal.Filter{})
	if err != nil {
		l.Why = "일지를 못 읽음: " + err.Error()
		return l
	}
	// 되돌리기는 손잡이마다 마지막 줄에. 값이 안 바뀐 줄(같은 단추 두 번 — 전 2(손잡이) → 2)은 건너뛰고 더 앞 줄의 전 값으로
	at := map[string]int{}    // 손잡이 → 되돌리기를 달 줄 자리(그 기계 목록 안)
	done := map[string]bool{} // 되돌리기를 정한(또는 못 다는) 손잡이
	type undoAt struct {
		m string
		j int
		u *webUndo
	}
	var us []undoAt
	for i := len(es) - 1; i >= 0; i-- {
		e := es[i]
		k, m, ok := strings.Cut(e.Target, "@")
		if e.Tool != "hc-fill" || (e.Action != "knob set" && e.Action != "knob unset") || e.Result != "됨" || !ok || !webLogKnobs[k] {
			continue
		}
		prior, src, to, until := webLogState(e.State)
		shown := len(l.Machines[m]) < webLogN
		if !done[e.Target] {
			j, seen := at[e.Target]
			switch {
			case !seen && !shown, prior == "": // 마지막 줄이 안 보이거나 상태 글을 못 읽음 — 되돌리기 없음
				done[e.Target] = true
			case prior == to && src == string(knob.FromKnob): // 값이 안 바뀐 줄 — 더 앞 줄로
				if !seen {
					at[e.Target] = len(l.Machines[m])
				}
			default:
				if !seen {
					j = len(l.Machines[m])
				}
				done[e.Target] = true
				us = append(us, undoAt{m, j, webUndoOf(k, prior, src)})
			}
		}
		if shown {
			l.Machines[m] = append(l.Machines[m], webLogRow{At: e.Time, By: e.By, Why: e.Why, Until: until, What: webLogWhat(k, to, e.Action == "knob unset")})
		}
	}
	for _, x := range us {
		l.Machines[x.m][x.j].Undo = x.u
	}
	return l
}

// webLogState: 일지 상태 글 「전 <값>(<출처>) → <값>, <기한>」(set)·「전 <값>(<출처>) → <값>(<출처>)」(unset) → 전 값·출처·새 값·기한 글
func webLogState(s string) (prior, src, to, until string) {
	rest, ok := strings.CutPrefix(s, "전 ")
	if !ok {
		return
	}
	p, rest, ok := strings.Cut(rest, "(")
	if !ok {
		return "", "", "", ""
	}
	src, rest, _ = strings.Cut(rest, ") → ")
	to, u, _ := strings.Cut(rest, ", ")
	if strings.Contains(u, "까지") {
		until, _, _ = strings.Cut(u, "(")
	}
	return p, src, to, until
}

func webLogWhat(k, to string, unset bool) string {
	switch {
	case k == "pause" && unset:
		return "받기(풂)"
	case k == "pause":
		return map[string]string{"0": "받기", "1": "이번 일까지만", "2": "지금 빼기"}[to]
	case k == "seats" && unset:
		return "자리 설정 값으로"
	case k == "seats":
		return "자리 " + to
	case k == "tier" && unset:
		return "순위 설정 값으로" // 손잡이를 지우면 설정 파일의 tier@ 값(없으면 기본)
	case k == "tier":
		return "순위 " + to
	case to == "1" && !unset:
		return "지목한 일만"
	}
	return "지목만 풂"
}

// webUndoOf: 전 값 → 그 값으로 되돌리는 동작. 받기 상태·지목만은 값 그대로(0·없음은 받기·풂), 자리·순위는 손잡이에 둔 값이면 그 값, 아니면 풀기(-)
func webUndoOf(k, prior, src string) *webUndo {
	switch k {
	case "pause":
		switch prior {
		case "1":
			return &webUndo{Act: maDrain}
		case "2":
			return &webUndo{Act: maOut}
		}
		return &webUndo{Act: maAccept}
	case "pinned_only":
		if prior == "1" {
			return &webUndo{Act: maPinned}
		}
		return &webUndo{Act: maAll}
	}
	v := "-"
	if src == string(knob.FromKnob) && prior != "-" {
		v = prior
	}
	return &webUndo{Act: k, Value: v}
}
