package rest

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"herdr-tools/internal/upstream"
)

// 묻기: 판정은 그 터미널이 있는 기계에서만 할 수 있다(그 기계의 ~/.claude·임시 뿌리). 다른 도구·다른 기계는 그 기계의
// `hc-sweep --rest <주소>`가 찍는 한 줄 「REST<탭>상태<탭>세션 id<탭>까닭<탭>end」를 읽는다. 그 줄이 없거나 꼴이 틀리면(옛 판 hc-sweep은
// 모르는 인자로 종료 2·연결 안 됨·시간 넘김·잘린 출력) 모름 — 배포 사이 옛 판 워커는 늘 모름으로 읽힌다. 경고 줄이 섞여도 그 줄만 본다

// AskMax: 한 번 묻기의 상한(원격 hc exec --timeout). 부르는 쪽 상한은 이보다 30초 길게
const AskMax = 60 * time.Second

// Runner: argv를 돌려 표준 출력과 종료 코드(못 띄움·시간 넘김은 0이 아닌 값)
type Runner func(argv []string) (string, int)

// Line: hc-sweep --rest가 찍는 한 줄
func Line(v Verdict) string {
	flat := func(s string) string {
		if s = strings.Join(strings.Fields(s), " "); s == "" {
			return "-"
		}
		return s
	}
	return strings.Join([]string{"REST", v.State.String(), flat(v.Sid), flat(v.Sig), "end"}, "\t")
}

// Parse: hc-sweep --rest의 출력(종료 0일 때만)에서 마지막 REST 줄. 없거나 꼴이 틀리면 모름(Sig에 까닭)
func Parse(out string, rc int) Verdict {
	if rc != 0 {
		return Verdict{Sig: WhyAsk + "실패(종료 " + strconv.Itoa(rc) + " — 옛 판·연결 안 됨·시간 넘김)"}
	}
	var line string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "REST\t") {
			line = strings.TrimSuffix(l, "\r")
		}
	}
	f := strings.Split(line, "\t")
	if len(f) != 5 || f[4] != "end" {
		return Verdict{Sig: WhyAsk + "답 꼴이 틀림(REST 줄 없음·잘림)"}
	}
	undash := func(s string) string {
		if s == "-" {
			return ""
		}
		return s
	}
	v := Verdict{Sid: undash(f[2]), Sig: undash(f[3])}
	switch f[1] {
	case "quiet":
		v.State = Quiet
	case "busy":
		v.State = Busy
	case "unknown":
	default:
		return Verdict{Sig: WhyAsk + "답 꼴이 틀림(상태 " + f[1] + ")"}
	}
	if v.State != Quiet && v.Sig == "" {
		v.Sig = "까닭 없음"
	}
	return v
}

// Ask: 주소 addr(다른 기계는 「기계/tN」)의 터미널이 정말 쉬는가를 그 기계의 hc-sweep에 묻는다. local은 이 기계 이름(접두가 이것이거나
// 없으면 이 기계에서 바로 hc-sweep --rest tN). 닫거나 손을 뗀 것으로 치기 직전, 그 터미널 하나에만 부른다(바퀴마다 다 묻지 않는다)
func Ask(run Runner, addr, local string) Verdict {
	on, term := "", addr
	if i := strings.LastIndexByte(addr, '/'); i >= 0 {
		on, term = addr[:i], addr[i+1:]
	}
	argv := []string{"hc-sweep", "--rest", term}
	if on != "" && on != local {
		argv = append([]string{"hc", "exec", "--on", on, "--timeout", strconv.Itoa(int(AskMax / time.Second)), "--"}, argv...)
	}
	return Parse(run(argv))
}

// 여럿 묻기(ht-rest-one-door): 한 기계의 터미널 여럿을 hc exec 한 번에 — `hc-sweep --rest t1 t2 …`는 터미널마다 「RESTOF<탭>tN<탭>」 뒤에
// 한 줄 꼴(Line) 그대로를 찍는다. 터미널이 하나면 옛 꼴(Ask) 그대로다 — 옛 판 hc-sweep은 인자 둘 이상이면 사용 오류(종료 2)라 모두 모름

// LineOf: 여럿 묻기 답의 한 터미널 줄
func LineOf(term string, v Verdict) string { return "RESTOF\t" + term + "\t" + Line(v) }

// ParseMany: 여럿 묻기 출력에서 터미널마다 마지막 RESTOF 줄의 판정. 종료 ≠ 0이면 모두 Parse의 실패 까닭, 줄이 없는 터미널은 모름
func ParseMany(out string, rc int, terms []string) map[string]Verdict {
	got := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if t, rest, ok := strings.Cut(strings.TrimPrefix(l, "RESTOF\t"), "\t"); ok && strings.HasPrefix(l, "RESTOF\t") {
			got[t] = rest
		}
	}
	vs := map[string]Verdict{}
	for _, t := range terms {
		switch l, ok := got[t]; {
		case rc != 0:
			vs[t] = Parse(out, rc)
		case !ok:
			vs[t] = Verdict{Sig: WhyAsk + "답에 그 터미널 없음(옛 판·잘림)"}
		default:
			vs[t] = Parse(l, 0)
		}
	}
	return vs
}

// AskMany: 주소 여럿(다른 기계는 「기계/tN」)의 쉼 판정 — 기계마다 hc exec 한 번(기계끼리는 함께 돈다). 터미널이 하나인 기계는 Ask(옛 꼴).
// 답은 받은 주소 그대로를 열쇠로. 같은 주소를 두 번 주어도 한 번만 묻는다
func AskMany(run Runner, addrs []string, local string) map[string]Verdict {
	by, order := map[string][]string{}, []string{}
	seen := map[string]bool{}
	for _, a := range addrs {
		if seen[a] {
			continue
		}
		seen[a] = true
		on := ""
		if i := strings.LastIndexByte(a, '/'); i >= 0 {
			on = a[:i]
		}
		if on == local {
			on = ""
		}
		if _, ok := by[on]; !ok {
			order = append(order, on)
		}
		by[on] = append(by[on], a)
	}
	vs := map[string]Verdict{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, on := range order {
		as := by[on]
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := map[string]Verdict{}
			if len(as) == 1 {
				got[as[0]] = Ask(run, as[0], local)
			} else {
				terms := make([]string, len(as))
				for i, a := range as {
					terms[i] = a[strings.LastIndexByte(a, '/')+1:]
				}
				argv := append([]string{"hc-sweep", "--rest"}, terms...)
				if on != "" {
					argv = append([]string{"hc", "exec", "--on", on, "--timeout", strconv.Itoa(int(AskMax / time.Second)), "--"}, argv...)
				}
				out, rc := run(argv)
				pm := ParseMany(out, rc, terms)
				for i, a := range as {
					got[a] = pm[terms[i]]
				}
			}
			mu.Lock()
			defer mu.Unlock()
			for a, v := range got {
				vs[a] = v
			}
		}()
	}
	wg.Wait()
	return vs
}

// Why: 조치하지 않은 까닭 한 줄(쉼이면 빈 값) — 「안에서 일이 도는 중(…)」·「쉼 모름(…)」
// Pending: 모름의 까닭이 그 판의 실물 점검 전(곧 풀린다 — 점검이 틀림으로 끝나면 까닭이 바뀐다)
func (v Verdict) Pending() bool {
	return v.State == Unknown && strings.HasPrefix(v.Sig, upstream.PendingWhy)
}

// 곧 풀리는 모름의 까닭 — 한 번의 읽기·묻기가 실패한 것이라 다음 물음에 풀릴 수 있다. 까닭을 짓는 자리(이 꾸러미·hc-sweep --rest)가
// 이 글로 짓고 Passing이 같은 글로 가른다(까닭 글을 고쳐도 갈래가 따라간다 — 감사 atpg2s5 낮음 2: hc-fill이 글 머리를 따로 비교했다)
const (
	WhyAsk    = "묻기 "       // 머리: 묻기 실패·답 꼴이 틀림·답에 그 터미널 없음(Parse·ParseMany)
	WhyHcGet  = "hc get 실패" // hc-sweep --rest가 그 터미널을 못 읽음
	WhyPS     = "ps 실패"     // 세션 파일을 찾는 프로세스 나무를 못 읽음(sessionOf)
	WhyUnread = "못 읽음"      // 꼬리: 세션 파일·판 기록·대화 기록·하위 기록·배경 작업·배경 작업을 쥔 프로세스
)

// Passing: 곧 풀리는 모름인가 — 판 실물 점검 전(Pending)이나 위 까닭. 그 밖의 모름(설치본과 다른 옛 판·점검에서 틀린 판·판 모름·Claude인데
// 세션 자료 없음·앱 모름·세션 파일 JSON 아님·세션 id 꼴·다른 기계 주소·까닭 없음)은 그 세션이 끝날 때까지 안 풀린다. 쓰는 쪽은 곧 풀리는
// 모름만 (상한까지) 미루고 안 풀리는 모름은 옛 동작(턴 끝 = 쉼)으로 친다 — hc-fill restSettle·hc-lane resting
func (v Verdict) Passing() bool {
	if v.State != Unknown {
		return false
	}
	return v.Pending() || strings.HasPrefix(v.Sig, WhyAsk) || strings.HasPrefix(v.Sig, WhyHcGet) ||
		strings.HasPrefix(v.Sig, WhyPS) || strings.Contains(v.Sig, WhyUnread)
}

func Why(v Verdict) string {
	switch v.State {
	case Quiet:
		return ""
	case Busy:
		return "안에서 일이 도는 중(" + v.Sig + ")"
	default: // Unknown·모르는 값
		return "쉼 모름(" + v.Sig + ")"
	}
}
