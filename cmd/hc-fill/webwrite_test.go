//go:build !windows

package main

// 웹 상황판에서 기계 조정(webwrite.go — docs/ops/web.md 「기계 조정」): 거절 표(모두 손잡이 그대로)·명령줄과 같은 손잡이·일지(누가만 다름)·
// 되돌리기·기한·설정 파일이 정한 받기 상태·「최근 바꾼 것」·화면의 쓰기 됨/안 됨

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"herdr-tools/internal/journal"
	"herdr-tools/internal/knob"
)

const wwHost = "127.0.0.1:8780"

// wwState: 가짜 상태 한 장 — box-1 받는 중, box-2 받기 상태를 설정 파일이 정함, phone-x 대기열 밖
const wwState = `{"machines":[{"name":"box-1","accept":"받는 중"},{"name":"box-2","accept":"이번 일까지만","accept_from":"설정 파일"},{"name":"phone-x","no_queue":true}]}`

// fakeWW: 쓰기 시험용 서버 — 부른 machine 인자를 calls에(누가는 앞에 「by|」), whois 이름·실패, web_write 목록
func fakeWW(name string, whoisErr error, write ...string) (*webSrv, *[]string) {
	var calls []string
	w := fakeWeb(name, whoisErr)
	w.state = func() ([]byte, error) { return []byte(wwState), nil }
	w.conf = func() (webConf, error) { return webConf{TierDef: 5, Write: write}, nil }
	w.hosts = webHosts([]string{"127.0.0.1", "localhost", "192.0.2.1"}, 8780)
	w.act = func(by string, args []string) ([]byte, error) {
		calls = append(calls, by+"|"+strings.Join(args, " "))
		return []byte("손잡이 됨\n"), nil
	}
	return w, &calls
}

// wwPost: 화면이 보내는 꼴(같은 곳 Origin·Sec-Fetch-Site·JSON·X-HC-Fill). hdr 값 "" = 그 머리말 뺌
func wwPost(w *webSrv, from, host, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "http://"+host+webActPath, strings.NewReader(body))
	r.RemoteAddr, r.Host = from, host
	for k, v := range map[string]string{"Content-Type": "application/json", "X-HC-Fill": "1", "Origin": "http://" + host, "Sec-Fetch-Site": "same-origin"} {
		r.Header.Set(k, v)
	}
	for k, v := range hdr {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	rr := httptest.NewRecorder()
	w.ServeHTTP(rr, r)
	return rr
}

// 합격 기준 3: 거절 표 — 하나라도 어긋나면 그 코드이고 machine을 부르지 않는다(손잡이 그대로). 허락은 누가(web:이 기계·web:<기기>)와 인자 그대로
func TestWebWriteGate(t *testing.T) {
	ok := `{"machine":"box-1","act":"out","for":60,"why":"팬 점검"}`
	big := `{"machine":"box-1","act":"out","why":"` + strings.Repeat("가", 2000) + `"}`
	loc, far := "127.0.0.1:5000", "192.0.2.9:5000"
	for _, c := range []struct {
		why       string
		name      string
		whoisErr  error
		write     []string
		from, hst string
		body      string
		hdr       map[string]string
		code      int
		call      string
	}{
		{"127.0.0.1 허락", "", errors.New("안 부름"), nil, loc, wwHost, ok, nil, 200, "web:이 기계|box-1 --out --for 60 --why 팬 점검"},
		{"localhost 주소도", "", errors.New("안 부름"), nil, loc, "localhost:8780", ok, nil, 200, "web:이 기계|box-1 --out --for 60 --why 팬 점검"},
		{"web_write 기계", "phone", nil, []string{"Phone"}, far, "192.0.2.1:8780", ok, nil, 200, "web:phone|box-1 --out --for 60 --why 팬 점검"},
		{"까닭 비면 웹 상황판·받기는 기간 없음", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"resume"}`, nil, 200, "web:이 기계|box-1 --resume --why 웹 상황판"},
		{"자리", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"seats","value":"2","for":30}`, nil, 200, "web:이 기계|box-1 --seats 2 --for 30 --why 웹 상황판"},
		{"순위 풀기", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"tier","value":"-"}`, nil, 200, "web:이 기계|box-1 --tier - --why 웹 상황판"},
		{"지목만", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"pinned-only"}`, nil, 200, "web:이 기계|box-1 --pinned-only --why 웹 상황판"},
		{"설정 파일이 받기 상태를 정해도 자리는 됨", "", nil, nil, loc, wwHost, `{"machine":"box-2","act":"seats","value":"1"}`, nil, 200, "web:이 기계|box-2 --seats 1 --why 웹 상황판"},
		{"밖 + web_write 없음", "phone", nil, nil, far, "192.0.2.1:8780", ok, nil, 403, ""},
		{"밖 + 다른 기계만 web_write", "phone", nil, []string{"pad"}, far, "192.0.2.1:8780", ok, nil, 403, ""},
		{"whois 실패", "", errors.New("tailscale 없음"), []string{"phone"}, far, "192.0.2.1:8780", ok, nil, 403, ""},
		{"Host 다름(DNS 되묶기)", "", nil, nil, loc, "evil.example:8780", ok, nil, 403, ""},
		{"Host 포트 다름", "", nil, nil, loc, "127.0.0.1:9999", ok, nil, 403, ""},
		{"Origin 다름", "", nil, nil, loc, wwHost, ok, map[string]string{"Origin": "http://evil.example"}, 403, ""},
		{"Origin null", "", nil, nil, loc, wwHost, ok, map[string]string{"Origin": "null"}, 403, ""},
		{"Sec-Fetch-Site cross-site", "", nil, nil, loc, wwHost, ok, map[string]string{"Sec-Fetch-Site": "cross-site"}, 403, ""},
		{"X-HC-Fill 없음", "", nil, nil, loc, wwHost, ok, map[string]string{"X-HC-Fill": ""}, 403, ""},
		{"Content-Type 폼", "", nil, nil, loc, wwHost, ok, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, 403, ""},
		{"Content-Type 없음", "", nil, nil, loc, wwHost, ok, map[string]string{"Content-Type": ""}, 403, ""},
		{"모르는 기계", "", nil, nil, loc, wwHost, `{"machine":"nobox","act":"out"}`, nil, 400, ""},
		{"대기열 밖 기계", "", nil, nil, loc, wwHost, `{"machine":"phone-x","act":"out"}`, nil, 400, ""},
		{"설정 파일이 정한 받기 상태", "", nil, nil, loc, wwHost, `{"machine":"box-2","act":"resume"}`, nil, 400, ""},
		{"기계 이름 꼴 아님(인자 주입)", "", nil, nil, loc, wwHost, `{"machine":"--rename","act":"out"}`, nil, 400, ""},
		{"모르는 동작", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"rm"}`, nil, 400, ""},
		{"병합기 손잡이는 못 바꿈", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"merger"}`, nil, 400, ""},
		{"자리 범위 밖", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"seats","value":"100"}`, nil, 400, ""},
		{"순위 범위 밖", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"tier","value":"10"}`, nil, 400, ""},
		{"순위 숫자 아님", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"tier","value":"x"}`, nil, 400, ""},
		{"값 받지 않는 동작에 값", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"out","value":"2"}`, nil, 400, ""},
		{"기간 넘음", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"out","for":1441}`, nil, 400, ""},
		{"기간 음수", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"out","for":-1}`, nil, 400, ""},
		{"받기에 기간", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"resume","for":30}`, nil, 400, ""},
		{"모르는 칸", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"out","force":true}`, nil, 400, ""},
		{"JSON 아님", "", nil, nil, loc, wwHost, `machine=box-1`, nil, 400, ""},
		{"까닭 너무 김", "", nil, nil, loc, wwHost, `{"machine":"box-1","act":"out","why":"` + strings.Repeat("가", 201) + `"}`, nil, 400, ""},
		{"본문 큼", "", nil, nil, loc, wwHost, big, nil, 413, ""},
	} {
		w, calls := fakeWW(c.name, c.whoisErr, c.write...)
		rr := wwPost(w, c.from, c.hst, c.body, c.hdr)
		got := strings.Join(*calls, ";")
		if rr.Code != c.code || got != c.call {
			t.Errorf("%s: %d %q, 바람 %d %q (%s)", c.why, rr.Code, got, c.code, c.call, rr.Body)
		}
		if c.code != 200 && !strings.Contains(rr.Body.String(), `"error"`) {
			t.Errorf("%s: 거절에 까닭 JSON이 없음: %s", c.why, rr.Body)
		}
		if rr.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: CORS 허락 머리말을 냄", c.why)
		}
	}
	// POST 말고는 405(쓰기 길), 다른 길의 POST도 405, web_deny 기계는 쓰기 길도 403
	w, calls := fakeWW("", nil)
	if rr := webHit(w, "GET", webActPath, "127.0.0.1:1"); rr.Code != 405 || rr.Header().Get("Allow") != "POST" {
		t.Errorf("GET 쓰기 길: %d", rr.Code)
	}
	for _, p := range []string{"/", "/api/state", webLogPath} {
		if rr := webHit(w, "POST", p, "127.0.0.1:1"); rr.Code != 405 {
			t.Errorf("POST %s: %d", p, rr.Code)
		}
	}
	d, _ := fakeWW("phone", nil, "phone")
	d.conf = func() (webConf, error) { return webConf{Write: []string{"phone"}, Deny: []string{"phone"}}, nil }
	if rr := wwPost(d, "192.0.2.9:1", "192.0.2.1:8780", ok, nil); rr.Code != 403 {
		t.Errorf("web_deny가 이김: %d", rr.Code)
	}
	// 부른 쪽이 실패하면 409 + 그 까닭 그대로(화면 카드에)
	w.act = func(string, []string) ([]byte, error) {
		return nil, errors.New("손잡이 고정: pause@box-1 — 바꾸려면 --force")
	}
	if rr := wwPost(w, "127.0.0.1:1", wwHost, ok, nil); rr.Code != 409 || !strings.Contains(rr.Body.String(), "--force") {
		t.Errorf("실패 전달: %d %s", rr.Code, rr.Body)
	}
	if len(*calls) != 0 {
		t.Errorf("거절인데 불렀다: %q", *calls)
	}
}

// 운영 장면 ④: 127.0.0.1은 whois를 부르지 않는다(tailscale이 없거나 느려도 그대로), 밖은 whois가 늦어도 상한 안에 403으로 끝난다
func TestWebWriteNoWhoisLocal(t *testing.T) {
	w, calls := fakeWW("", nil)
	w.whois = func(string) (string, error) { t.Error("127.0.0.1에 whois를 부름"); return "", nil }
	if rr := wwPost(w, "127.0.0.1:1", wwHost, `{"machine":"box-1","act":"pause"}`, nil); rr.Code != 200 || len(*calls) != 1 {
		t.Fatalf("127.0.0.1: %d %q", rr.Code, *calls)
	}
	w.whois = func(string) (string, error) {
		time.Sleep(50 * time.Millisecond)
		return "", errors.New("시간 넘김")
	}
	if rr := wwPost(w, "192.0.2.9:1", "192.0.2.1:8780", `{"machine":"box-1","act":"pause"}`, nil); rr.Code != 403 || len(*calls) != 1 {
		t.Fatalf("whois 느림·실패: %d", rr.Code)
	}
}

// 화면의 쓰기 됨·안 됨(GET /에 박음) — 127.0.0.1·web_write 기계는 됨, 그 밖은 까닭, 목록(개인 기계 이름)은 화면에 안 실음
func TestWebPageCanWrite(t *testing.T) {
	for _, c := range []struct {
		why, name, from, host string
		write                 []string
		can                   bool
		whyHas                string
	}{
		{"이 기계", "", "127.0.0.1:1", wwHost, nil, true, ""},
		{"web_write 기계", "pad", "192.0.2.9:1", "192.0.2.1:8780", []string{"pad"}, true, ""},
		{"web_write 없음", "pad", "192.0.2.9:1", "192.0.2.1:8780", []string{"box-9"}, false, "보기만"},
		{"다른 주소(MagicDNS 이름)로 염", "", "127.0.0.1:1", "host.ts.example:8780", nil, false, "이 주소"},
	} {
		w, _ := fakeWW(c.name, nil, c.write...)
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr, r.Host = c.from, c.host
		rr := httptest.NewRecorder()
		w.ServeHTTP(rr, r)
		m := regexp.MustCompile(`const C = (\{.*?\}) \|\|`).FindStringSubmatch(rr.Body.String())
		var got webConf
		if rr.Code != 200 || m == nil || json.Unmarshal([]byte(m[1]), &got) != nil {
			t.Fatalf("%s: %d 박은 설정 못 읽음", c.why, rr.Code)
		}
		if got.CanWrite != c.can || !strings.Contains(got.WriteWhy, c.whyHas) || got.TierDef != 5 || strings.Contains(m[1], "box-9") || strings.Contains(m[1], `"write":`) {
			t.Errorf("%s: %s", c.why, m[1])
		}
	}
}

// 화면: 쓰기 길·머리말을 그대로 보냄, 진짜 단추(aria-pressed), 손가락 크기, confirm·alert 없음, 칸마다 min-width 0(좁은 폭 겹침 막기)
func TestWebPageCtl(t *testing.T) {
	for _, want := range []string{`fetch("/api/machine"`, `"X-HC-Fill": "1"`, `"Content-Type": "application/json"`, `fetch("/api/machine-log"`,
		`aria-pressed="${x.accept === w}"`, "min-height: 44px", ".ctl .cr > * { min-width: 0; }", "다음 바퀴에 적용 (1분 안)", "설정 파일에서 정함",
		"레인 없음 — 대기열 기계가 아니라", "되돌리기", "새로 고침",
		`<option value="${i}"`, `await Promise.all([pull(true), pullLog(true)])`, `V.pend[n] = body`} { // 순위 기본 칸도 숫자(풀기 「-」면 설정 파일 값으로 돌아간다 — 감사 atpc4we 중간 1)
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 %q 없음", want)
		}
	}
	for _, bad := range []string{"confirm(", "alert(", "Access-Control"} {
		if strings.Contains(webPage, bad) {
			t.Errorf("화면에 %q", bad)
		}
	}
}

// 「최근 바꾼 것」: 일지의 기계 조정 손잡이 줄(명령줄 knob set도), 긴 일지에서 기계마다 마지막 10줄, 되돌리기는 손잡이마다 마지막 줄에만 —
// 전 값으로(받기 상태·지목만은 값 그대로, 자리·순위는 손잡이 값이면 그 값·아니면 풀기)
func TestMachLog(t *testing.T) {
	d := t.TempDir()
	t.Setenv(journal.Env, d+"/j.jsonl")
	at := time.Now().Add(-time.Hour)
	add := func(by, action, target, state string) {
		at = at.Add(time.Second)
		if err := journal.Append(journal.Entry{Time: at, By: by, Tool: "hc-fill", Action: action, Target: target, Result: "됨", Why: "w", State: state}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 300; i++ { // 운영 장면 ①: 긴 일지
		add("t1", "knob set", "idle", "전 15(기본) → 20, 기한 없음")
		add("t1", "knob set", "seats@box-9", fmt.Sprintf("전 %d(손잡이) → %d, 기한 없음", i, i+1))
	}
	add("t5", "knob set", "seats@box-1", "전 -(설정) → 2, 기한 없음")
	add("web:이 기계", "knob set", "pause@box-1", "전 -(기본) → 2, 12-01 05:41까지(지나면 설정 값으로)")
	add("t5", "knob set", "tier@box-1", "전 3(손잡이) → 1, 기한 없음")
	add("web:pad", "knob set", "pinned_only@box-1", "전 -(기본) → 1, 기한 없음")
	add("사람", "knob unset", "pause@box-2", "전 2(손잡이) → -(기본)")
	add("t5", "knob set", "pause@box-2", "깨진 상태 글")
	// 운영 장면 ②: 같은 단추 두 번 — 마지막 줄의 전 값은 자기 자신(2 → 2)이라, 되돌리기는 값이 바뀐 앞 줄의 전 값(1 — 이번 일까지만)
	add("web:이 기계", "knob set", "pause@box-3", "전 -(기본) → 1, 기한 없음")
	add("web:이 기계", "knob set", "pause@box-3", "전 1(손잡이) → 2, 기한 없음")
	add("web:이 기계", "knob set", "pause@box-3", "전 2(손잡이) → 2, 기한 없음")
	l := machLog()
	if l.Why != "" || len(l.Machines["box-9"]) != webLogN || len(l.Machines["idle"]) != 0 {
		t.Fatalf("긴 일지: %q %d", l.Why, len(l.Machines["box-9"]))
	}
	if b9 := l.Machines["box-9"]; b9[0].What != "자리 300" || *b9[0].Undo != (webUndo{"seats", "299"}) || b9[1].Undo != nil {
		t.Fatalf("box-9: %+v %+v", b9[0], b9[1])
	}
	b1 := l.Machines["box-1"]
	want := []struct {
		what, until string
		u           webUndo
	}{{"지목한 일만", "", webUndo{"all-lanes", ""}}, {"순위 1", "", webUndo{"tier", "3"}}, {"지금 빼기", "12-01 05:41까지", webUndo{"resume", ""}}, {"자리 2", "", webUndo{"seats", "-"}}}
	if len(b1) != len(want) {
		t.Fatalf("box-1: %+v", b1)
	}
	for i, x := range want {
		if b1[i].What != x.what || b1[i].Until != x.until || b1[i].Undo == nil || *b1[i].Undo != x.u {
			t.Errorf("box-1 %d: %+v %+v, 바람 %+v", i, b1[i], b1[i].Undo, x)
		}
	}
	if b1[0].By != "web:pad" {
		t.Errorf("누가: %q", b1[0].By)
	}
	b2 := l.Machines["box-2"]
	if len(b2) != 2 || b2[0].Undo != nil || b2[1].What != "받기(풂)" || b2[1].Undo != nil {
		t.Fatalf("box-2(깨진 글은 되돌리기 없음, 앞 줄은 마지막 줄이 아님): %+v", b2)
	}
	if b3 := l.Machines["box-3"]; len(b3) != 3 || b3[0].Undo == nil || b3[0].Undo.Act != maDrain || b3[1].Undo != nil || b3[2].Undo != nil {
		t.Fatalf("같은 단추 두 번 뒤 되돌리기: %+v", b3)
	}
	// 일지를 못 읽으면 까닭(없음으로 보이지 않게)
	t.Setenv(journal.Env, d)
	if l := machLog(); l.Why == "" {
		t.Fatal("일지 못 읽음이 빈 목록으로")
	}
}

// 합격 기준 1·2, 운영 장면 ②·③: 진짜 실행 파일로 — 화면 요청과 같은 명령줄이 손잡이 파일(누가·언제 칸 빼고)·일지(시각·누가 빼고)·조정 기록이 같다.
// 같은 단추 두 번은 같은 결과. 되돌리기 한 번에 전 값(없었으면 풀림), 기한이 지나면 전 상태. 서버는 요청 사이 상태가 없다(새 판으로 바뀐 서버도 그대로 받음)
func TestWebWriteSameAsCLI(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "hc-fill")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("빌드: %v %s", err, out)
	}
	steps := []webActReq{
		{Machine: "box-1", Act: maDrain}, {Machine: "box-1", Act: maOut, For: 60, Why: "팬 점검"}, {Machine: "box-1", Act: maOut, For: 60, Why: "팬 점검"},
		{Machine: "box-1", Act: maSeats, Value: "2"}, {Machine: "box-1", Act: maTier, Value: "1", For: 30}, {Machine: "box-1", Act: maPinned},
		{Machine: "box-1", Act: maAll}, {Machine: "box-1", Act: maTier, Value: "-"}, {Machine: "box-1", Act: maAccept},
	}
	sandbox := func(tag string) (string, []string) {
		d := filepath.Join(t.TempDir(), tag)
		cfg := d + "/cfg"
		for _, p := range []string{cfg, d + "/data"} {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(cfg+"/hc-fill.tsv", []byte("local here\nmachine here 3 -\nmachine box-1 3 -\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// 실제 운영 모양: 설정 파일이 순위를 정해 둔 기계(감사 atpc4we 중간 1 — 「기본」이 풀기면 이 7로 돌아갔다)
		if err := os.WriteFile(cfg+"/knobs.tsv", []byte("tier@box-1\t7\t# 뒤로\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return d, []string{"HOME=" + d + "/home", "HERDR_TOOLS_CONFIG=" + cfg, "HC_FILL_DATA=" + d + "/data", "HERDR_TOOLS_OPLOG=" + d + "/ops.tsv",
			"HERDR_TOOLS_JOURNAL=" + d + "/journal.jsonl", "GIT_CONFIG_GLOBAL=/dev/null", "HC_LANE_MACHINE=here", "PATH=" + os.Getenv("PATH")}
	}
	// 명령줄: hc-fill machine <기계> --<동작> … 를 사람이 친 것
	cd, cenv := sandbox("cli")
	cli := []string{ // steps와 같은 것을 사람이 친 꼴(webArgs를 거치지 않고 손으로 — 「;」는 인자 사이)
		"box-1;--pause;--why;웹 상황판", "box-1;--out;--for;60;--why;팬 점검", "box-1;--out;--for;60;--why;팬 점검",
		"box-1;--seats;2;--why;웹 상황판", "box-1;--tier;1;--for;30;--why;웹 상황판", "box-1;--pinned-only;--why;웹 상황판",
		"box-1;--all-lanes;--why;웹 상황판", "box-1;--tier;-;--why;웹 상황판", "box-1;--resume;--why;웹 상황판",
	}
	for _, l := range cli {
		c := exec.Command(bin, append([]string{"machine"}, strings.Split(l, ";")...)...)
		c.Env = append(cenv, "HC_TERMINAL_ID=")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("명령줄 %v: %v %s", l, err, out)
		}
	}
	// 화면: 단계마다 새 서버(요청 사이 상태 없음 — 운영 장면 ③), 진짜 webMachineCmd로
	wd, wenv := sandbox("web")
	for _, kv := range wenv {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	oldSelf := SELF
	SELF = bin
	t.Cleanup(func() { SELF = oldSelf })
	post := func(s webActReq) {
		t.Helper()
		w, _ := fakeWW("", nil)
		w.act = webMachineCmd
		b, _ := json.Marshal(s)
		if rr := wwPost(w, "127.0.0.1:1", wwHost, string(b), nil); rr.Code != 200 {
			t.Fatalf("화면 %+v: %d %s", s, rr.Code, rr.Body)
		}
	}
	for _, s := range steps {
		post(s)
	}
	knobs := func(d string) string { // 이름·값·왜·언제까지 있음 — 누가·언제 칸만 뺌
		b, _ := os.ReadFile(d + "/home/.local/state/herdr-ops/knobs.tsv")
		var o []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if f := strings.Split(l, "\t"); len(f) == 7 {
				o = append(o, f[0]+"\t"+f[1]+"\t"+f[3]+"\t"+map[bool]string{true: "계속", false: "기한"}[f[5] == "-"]+"\t"+f[6])
			}
		}
		return strings.Join(o, "\n")
	}
	jl := func(d, by string) string {
		t.Setenv(journal.Env, d+"/journal.jsonl")
		es, _, err := journal.Read(journal.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		var o []string
		for _, e := range es {
			if e.By != by {
				t.Errorf("일지 누가 %q, 바람 %q: %+v", e.By, by, e)
			}
			st := regexp.MustCompile(`\d\d-\d\d \d\d:\d\d까지`).ReplaceAllString(e.State, "<기한>까지")
			o = append(o, strings.Join([]string{e.Action, e.Target, e.Why, e.Result, e.Undo, st}, " | "))
		}
		return strings.Join(o, "\n")
	}
	mlog := func(d, by string) string {
		b, _ := os.ReadFile(d + "/data/machine.log")
		var o []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			f := strings.Split(l, "\t")
			if len(f) != 6 || f[1] != by {
				t.Errorf("조정 기록 줄: %q", l)
				continue
			}
			o = append(o, strings.Join(f[2:], "\t"))
		}
		return strings.Join(o, "\n")
	}
	if a, b := knobs(cd), knobs(wd); a != b || a == "" {
		t.Errorf("손잡이 파일:\n명령줄 %q\n화면   %q", a, b)
	}
	cj, wj := jl(cd, "사람"), jl(wd, "web:이 기계")
	if cj != wj || strings.Count(cj, "\n") != len(steps)-1 {
		t.Errorf("일지:\n명령줄 %s\n화면   %s", cj, wj)
	}
	if a, b := mlog(cd, "사람"), mlog(wd, "web:이 기계"); a != b || !strings.Contains(a, "box-1\tout\t60\t팬 점검") {
		t.Errorf("조정 기록:\n%s\n%s", a, b)
	}
	if !strings.Contains(wj, "knob set | pause@box-1 | 팬 점검 | 됨 | hc-fill knob set pause@box-1 2 --why 되돌림 | 전 2(손잡이) → 2") {
		t.Errorf("같은 단추 두 번(운영 장면 ②): %s", wj)
	}

	// 되돌리기 한 번에 전 값: 빼기(전 없음) → 되돌리기 = 풀림, 자리 2 → 3 → 되돌리기 = 2
	t.Setenv(journal.Env, wd+"/journal.jsonl")
	undo := func() {
		t.Helper()
		l := machLog()
		if len(l.Machines["box-1"]) == 0 || l.Machines["box-1"][0].Undo == nil {
			t.Fatalf("되돌리기 없음: %+v", l)
		}
		u := l.Machines["box-1"][0].Undo
		post(webActReq{Machine: "box-1", Act: u.Act, Value: u.Value, Why: "되돌리기(웹 상황판)"})
	}
	hold := func(at time.Time) int {
		t.Helper()
		oh := HOME
		HOME = wd + "/home"
		t.Cleanup(func() { HOME = oh; knobOnce, knobES = sync.Once{}, nil })
		knobOnce, knobES = sync.Once{}, nil
		n, _, _ := machHoldAt("box-1", at)
		return n
	}
	post(webActReq{Machine: "box-1", Act: maOut})
	if hold(time.Now()) != holdOut {
		t.Fatal("빼기가 안 먹음")
	}
	undo()
	if hold(time.Now()) != 0 || strings.Contains(knobs(wd), "pause@box-1") && !strings.Contains(knobs(wd), "pause@box-1\t0") {
		t.Fatalf("되돌리기 뒤 받는 중이 아님: %d %s", hold(time.Now()), knobs(wd))
	}
	post(webActReq{Machine: "box-1", Act: maSeats, Value: "3"})
	undo()
	if !strings.Contains(knobs(wd), "seats@box-1\t2\t") {
		t.Fatalf("자리 되돌리기: %s", knobs(wd))
	}
	// 기한이 지나면 저절로 전 상태(이번 일까지만 30분 → 31분 뒤 받는 중)
	// 순위 「기본」 칸은 숫자 tier_def를 보낸다(감사 atpc4we 중간 1): 설정 파일 tier@box-1 7 위에서도 5가 된다 — 「-」(풀기)는 설정 파일 7로
	tierNow := func() string { // 먹는 값(손잡이 > 설정 파일 — HERDR_TOOLS_CONFIG는 위에서 화면 샌드박스)
		t.Helper()
		hold(time.Now()) // HOME을 화면 샌드박스로·손잡이 다시 읽기
		d, _ := knob.Find("tier@box-1")
		v, _, _ := knob.Resolve(d, knobEntries(), knobFile(), "", time.Now())
		return v
	}
	def := strconv.Itoa(tierDef)
	post(webActReq{Machine: "box-1", Act: maTier, Value: def})
	if got := tierNow(); got != def {
		t.Fatalf("기본 칸 뒤 순위 %s, 바람 %s(설정 파일 7 위에서)", got, def)
	}
	post(webActReq{Machine: "box-1", Act: maTier, Value: "-"})
	if got := tierNow(); got != "7" {
		t.Fatalf("풀기 뒤 순위 %s, 바람 설정 파일 7", got)
	}
	if l := machLog(); l.Machines["box-1"][0].What != "순위 설정 값으로" {
		t.Fatalf("풀기 일지 글: %q", l.Machines["box-1"][0].What)
	}
	post(webActReq{Machine: "box-1", Act: maDrain, For: 30})
	if hold(time.Now()) != 1 || hold(time.Now().Add(31*time.Minute)) != 0 {
		t.Fatal("기한")
	}
}
