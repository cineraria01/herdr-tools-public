package main

// 보낼 함(out/<큐 이름>)과 사건·레인 알림(bash moutbox·msend·mflush). 원격을 고친 뒤 사건을 쓰기 전에 죽어도 다음 바퀴가 보낸다.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/proc"
)

// outbox: 보낼 사건을 out/<이름>에 — 상태·sha·글·레인·지휘(--to)·기계·터미널·결과 열쇠·판정 열쇠·터미널 실행 시각·지휘 실행
func (m *M) outbox(mt meta, n, st, sha, msg, ln string) bool {
	vk := ""
	switch {
	case st == "착지" && mt.verdict != "":
		vk = "hf:" + mt.verdict + ":landed"
	case st == "막힘": // 반송(fail) — 자동 다시 맞춤이 받으면 이 열쇠 + :up(docs/hc-lane/watch.md 「종류별 풀림」, ht-reland-quiet)
		vk = failKey(n)
	}
	body := strings.Join([]string{st, sha, msg, ln, mt.owner, mt.host, mt.term, mt.key(n), vk, mt.born, mt.ownerRun}, "\n") + "\n"
	if err := writeVia(m.mj+"/out/"+n, body); err != nil {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 보낼 사건을 적지 못했다")
		return false
	}
	return true
}

// flush: 보낼 함에 남은 것을 모두 보낸다(바퀴 처음에)
func (m *M) flush() {
	des, err := os.ReadDir(m.mj + "/out")
	if err != nil {
		m.listFail("보낼 함", err)
		return
	}
	names := []string{}
	for _, d := range des {
		if n := d.Name(); d.Type().IsRegular() && !strings.HasSuffix(n, ".tmp") && !strings.HasSuffix(n, ".try") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		m.send(n)
	}
}

// haveEvent: 이 기계 사건 파일에 같은 레인·상태로 같은 결과 열쇠가 든 사건이 이미 있나(열쇠가 없으면 같은 글).
// 사건 파일을 끝까지 읽지 못하면 오류 — 모르는 채 「없음」으로 사건을 또 쓰지 않는다(E12)
func haveEvent(ln, st, key, msg string) (bool, error) {
	found := false
	err := events.ScanFile(gEvdir+"/events.tsv", func(e events.Event) bool {
		if e.Lane != ln || e.State != st {
			return true
		}
		if key == "" {
			found = e.Msg == msg
			return !found
		}
		// 열쇠 뒤 글자가 ID 글자면 다른 열쇠(box-123 대 box-1234)
		if p := strings.Index(e.Msg, key); p >= 0 {
			if rest := e.Msg[p+len(key):]; rest == "" || !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.~-", rune(rest[0])) {
				found = true
			}
		}
		return !found
	})
	if found {
		return true, nil // 찾았으면 뒤를 못 읽었어도 있음
	}
	if err != nil {
		return false, err
	}
	return false, nil
}

// 알림 상한 — 사건 쓰기(hc-lane report)
const reportMax = 60 * time.Second

// notifyMax: 레인 터미널 직접 알림의 hc get·hc send 상한(다른 hc 조회와 같은 hcLook — 시험이 줄인다)
var notifyMax = hcLook

// boundedRun: 명령을 새 무리로 띄워 limit 안에서 기다린다(E05·F9) — 넘거나 자식이 끝났는데 출력 관이 안 닫히면 그 무리째 거두고 142
// (bash 판 perl alarm과 같은 종료, 결과는 모름). 표준 출력·종료 코드·표준 오류. env는 os.Environ() 뒤에 더할 것.
// proc.RunMax라 자식은 고아 기록이 쓰인 뒤에야 시작하고(일꾼이 SIGKILL로 죽어도 다음 실행이 거둔다 — 재감사 R-C04), 종료 코드와
// 출력 끝을 따로 확인한다(0이 아닌 종료와 관을 쥔 손자가 겹쳐도 반쪽 결과로 정하지 않는다 — R-H09)
func boundedRun(limit time.Duration, name string, env []string, args ...string) (string, int, string) {
	var o, e bytes.Buffer
	c := exec.Command(name, args...)
	c.Stdout, c.Stderr = &o, &e
	if env != nil {
		c.Env = append(os.Environ(), env...)
	}
	err := proc.RunMax(c, limit)
	if errors.Is(err, proc.ErrTimeout) {
		return "", 142, e.String()
	}
	return o.String(), proc.Code(err), e.String()
}

// hcRun: hc를 시간 상한 안에서. 표준 출력·종료 코드·표준 오류
func hcRun(limit time.Duration, args ...string) (string, int, string) {
	return boundedRun(limit, "hc", nil, args...)
}

// hcGet: hc get <addr> --json을 읽는다 — 종료 3의 not_found 오류 객체는 표준 오류에 온다(hc 0.1.22, hcjson.GetOut). 표준 출력만 읽으면
// 「없음」이 「모름」이 되어 사라진 터미널을 하염없이 기다린다(ht-land-offload-lost). want는 hcjson.ParseGet 그대로
func hcGet(addr, want string) (hcjson.Terminal, bool, error) {
	o, rc, e := hcRun(hcLook, "get", addr, "--json")
	return hcjson.ParseGet([]byte(hcjson.GetOut(o, e, rc)), rc, want)
}

// addrOK: hc에 넘길 주소 조각(기계·터미널) — 옵션으로 읽히지 않게(X1)
func addrOK(s string) bool {
	return s != "" && s[0] != '-' && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.-") == ""
}

// sendBlockedJSON: 이미 받은 hc get 응답(js, 종료 rc)으로 보내지 말아야 할 까닭(hcjson.SendBlocked — 셸만 남음·서비스 터미널). 못 읽으면 ""
func sendBlockedJSON(js string, rc int) string {
	t, found, err := hcjson.ParseGet([]byte(js), rc, "")
	return hcjson.SendBlocked(t, found, err)
}

// sameRun: hc get 결과가 그 레인의 같은 실행인가 — 최상위 state live·name = 레인·created_ms = 제출 때 적은 값.
// ok 거짓 = 응답을 해석하지 못함(잘린 JSON 등 — 다른 실행이라는 근거가 아니다, E06). 응답은 정확히 JSON 객체 하나여야 하고(뒤에 글이
// 붙으면 모름), live면 이름(글자)·시작 시각이 있어야 「다른 실행」으로 확정한다(R-H07 — 칸이 빠진 live로 보낼 함을 지웠다)
func sameRun(js, ln, born string) (same, ok bool) {
	d := json.NewDecoder(strings.NewReader(js))
	d.UseNumber()
	var v map[string]any
	if err := d.Decode(&v); err != nil || v == nil {
		return false, false
	}
	if _, err := d.Token(); err != io.EOF {
		return false, false
	}
	st, isStr := v["state"].(string)
	if !isStr {
		return false, false
	}
	if st != "live" {
		return false, true
	}
	cm := ""
	switch x := v["created_ms"].(type) {
	case json.Number:
		cm = x.String()
	case string:
		cm = x
	}
	name, isStr := v["name"].(string)
	if !isStr || name == "" || cm == "" {
		return false, false
	}
	return name == ln && cm == born, true
}

// laneNote: 레인 터미널에 보내는 한 줄. 반송(막힘)은 알리기만 한다(ht-bounce-one-owner, 2026-11-30 — 병합기 직접 알림의 「다시 맞추기 … 다시
// 낸다」와 hc-fill의 다시 맞춤·반송 다시 띄움이 따로 서서 한 반송을 둘·넷이 고쳤다): 「고쳐라」는 hc-fill의 맡김 글 하나뿐이다. 사건 글은 그대로
func laneNote(n, st, sha, msg, ln string) string {
	if st != "막힘" {
		return fmt.Sprintf("hc-lane merger: %s %s %s — %s", ln, st, strings.TrimPrefix(sha, "-"), msg)
	}
	return fmt.Sprintf("hc-lane merger: %s 반송됨(refs/merge-failed/%s, %s) — 고칠 실행은 hc-fill(대기열 밖 레인·다시 맞춤 꺼짐이면 주인 지휘)이 정해 알린다. 그 알림 전에는 작업 트리를 만들거나 다시 내지 않는다",
		ln, n, bounceWhyHead(msg))
}

// bounceWhyHead <반송 사건 글>: 「병합기: 」 뒤 까닭의 머리 — 괄호 밖 첫 「 — 」 앞까지(쌓인 충돌의 「다시 맞추기 …」, 검증 실패의 「거짓 실패면 …」
// 같은 고치는 법은 사건 글에만 남는다. 괄호 안 「 — 」는 까닭의 일부)
func bounceWhyHead(msg string) string {
	s := strings.TrimPrefix(msg, "병합기: ")
	d := 0
	for i, r := range s {
		switch {
		case r == '(':
			d++
		case r == ')' && d > 0:
			d--
		case d == 0 && strings.HasPrefix(s[i:], " — "):
			return s[:i]
		}
	}
	return s
}

// send: 사건(--name <레인>, 제출 때 적은 지휘가 있으면 --to)을 — 같은 열쇠의 사건이 아직 없을 때만 — 적고, 제출한 레인 터미널이
// 살아 있고 같은 실행이면 hc send로도 알린다(이 기계면 <터미널>, 다른 기계면 <기계>/<터미널>). 알림이 끊기면 보낼 함에 두고 다음
// 바퀴에 다시, 세 번까지(그 기계를 모름 machine_unknown도 잠깐 끊김일 수 있어 같은 길 — E06, 세 번 뒤 사건만). 터미널이 없거나(종료 3의
// not_found)·끝났으면(종료 11) 다시 하지 않는다. hc send가 상한을 넘기면 닿았는지 모르니 다시 보내지 않는다(중복 막기)
// ponytail: hc get과 hc send 사이에 주소가 다른 실행에 다시 쓰이는 것은 막지 못한다(확실한 결과는 제출 ID가 든 사건)
func (m *M) send(n string) {
	of := m.mj + "/out/" + n
	if _, err := os.Stat(of); err != nil {
		return
	}
	v, rerr := readLinesE(of, 11)
	if rerr != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 보낼 사건 %s 를 읽지 못했다 — 두고 다음 바퀴에: %v\n", n, rerr)
		return
	}
	st, sha, msg, ln, to, h, t, k, vk, born, ownerRun := v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8], v[9], v[10]
	have, herr := haveEvent(ln, st, k, msg)
	if herr != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 사건 파일을 끝까지 읽지 못했다(같은 사건이 있는지 모름) — 보낼 함을 두고 다음 바퀴에: %v\n", herr)
		return
	}
	if !have {
		owner := to
		if owner == "" {
			owner = "*"
		}
		args := []string{"report", st, sha, msg, "--name", ln}
		if to != "" {
			args = append(args, "--to", to)
		}
		if vk != "" {
			args = append(args, "--key", vk)
		}
		if _, rc, e := boundedRun(reportMax, gSelf, []string{"HC_LANE_OWNER=" + owner, "HC_LANE_OWNER_RUN=" + ownerRun}, args...); rc != 0 {
			os.Stderr.WriteString(e)
			fmt.Fprintf(os.Stderr, "hc-lane merger: %s 사건을 쓰지 못했다(종료 %d) — 다음 바퀴에 다시\n", st, rc)
			return
		}
	}
	// 실행 시각이 없는 옛 제출도 결과 사건은 남는다. 직접 알림에는 같은 실행이라는 근거가 필요하다
	if t != "" && t != "-" && digits.MatchString(born) && addrOK(t) && (h == m.mme || addrOK(h)) {
		ad := t
		if h != m.mme {
			ad = h + "/" + t
		}
		retry := false
		js, gr, ge := hcRun(notifyMax, "get", ad, "--json")
		switch gr {
		case 0:
			same, ok := sameRun(js, ln, born)
			switch {
			case !ok: // 응답을 해석하지 못함 — 다른 실행이라는 근거가 아니다(E06)
				retry = true
			case same:
				// 받는 쪽 판정(ht-send-target-live) — 이미 받은 응답으로. 셸만 남았으면 보내지 않고 못 보냄 길(세 번 뒤 사건만)
				if why := sendBlockedJSON(js, gr); why != "" {
					fmt.Fprintf(os.Stderr, "hc-lane merger: %s 레인 터미널(%s)에 보내지 않음 — 받는 쪽 %s\n", ln, ad, why)
					retry = true
				} else if _, sr, _ := hcRun(notifyMax, "send", ad, laneNote(n, st, sha, msg, ln)); sr == 142 {
					// 상한을 넘김 — 닿았는지 모른다. 다시 보내면 같은 글이 두 번 갈 수 있어 사건(이미 적음)만 남기고 끝낸다(2026-12-12 ht-audit-fix-1212 M2)
					fmt.Fprintf(os.Stderr, "hc-lane merger: %s 레인 터미널(%s) 알림이 상한(%s)을 넘김 — 닿았는지 모름, 다시 보내지 않는다(사건은 남음)\n", ln, ad, notifyMax)
				} else if sr != 0 {
					retry = true
				}
			}
		case 3: // 표준 오류의 not_found 오류 객체로 확인된 없음만 끝난 레인 — 다른 오류 객체(machine_unknown 등)·꼴 틀림은 모름(다시)
			if _, found, err := hcjson.ParseGet([]byte(hcjson.GetOut(js, ge, gr)), gr, ""); err != nil || found {
				retry = true
			}
		case 11: // 끝난 터미널 — 끝난 레인(다시 물어도 같다)
		default: // 끊김·시간 넘김·그 기계를 모름(machine_unknown — 잠깐 끊긴 것일 수 있다) — bash 판처럼 세 번까지 다시(E06)
			retry = true
		}
		if retry {
			tr := 0
			if b, err := os.ReadFile(of + ".try"); err == nil {
				if x, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
					tr = x
				}
			}
			tr++
			if tr < 3 {
				if err := os.WriteFile(of+".try", []byte(fmt.Sprintf("%d\n", tr)), 0o666); err != nil {
					fmt.Fprintf(os.Stderr, "hc-lane merger: 알림 시도 횟수를 쓰지 못했다: %v\n", err)
				}
				fmt.Fprintf(os.Stderr, "hc-lane merger: %s 레인 터미널(%s)에 알리지 못했다 — 다음 바퀴에 다시(%d/3)\n", ln, ad, tr)
				return
			}
			fmt.Fprintf(os.Stderr, "hc-lane merger: %s 레인 터미널(%s) 알림을 세 번 못 보냈다 — 사건만 남김\n", ln, ad)
		}
	}
	for _, p := range []string{of, of + ".try"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "hc-lane merger: %s 를 지우지 못했다: %v\n", p, err)
		}
	}
}
