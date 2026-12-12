package main

// 레인 사건 — 셸 판 lib/hc-fill/audit.sh의 mgres·ev_tick·park_tick·wcnt

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/rest"
	"herdr-tools/internal/tri"
)

// evUnk: 사건을 못 읽은 기계(EV의 「모름 <기계>」 줄)
func evUnk() []string {
	var o []string
	for _, e := range EV {
		if strings.HasPrefix(e, "모름 ") {
			o = append(o, strings.TrimPrefix(e, "모름 "))
		}
	}
	return o
}

// mgres <레인> <제출 ID>: 병합기 기계(MGM)가 그 레인 이름·그 제출 ID로 적은 마지막 결과(착지·막힘) 사건 줄, 없으면 빈 값
func mgres(lane, sid string) string {
	if sid == "" {
		return ""
	}
	mg := mgSet() // 이름 바꾼 기계의 옛 이름도(rename.go)
	l := ""
	for _, e := range EV {
		r := splitRow(e)
		if r.F(evLane) != lane || (r.F(evState) != "착지" && r.F(evState) != "막힘") || !mg[r.F(evMach)] {
			continue
		}
		if strings.Contains(" "+strings.ReplaceAll(r.F(evMsg), ",", " ")+" ", " 제출 ID "+sid+" ") {
			l = e
		}
	}
	return l
}

// evSid <제출 사건 줄>: 그 제출 ID(events.SubmitID — 12칸 submit:<ID>, 옛 줄은 ID 꼴 첫 낱말). 손으로 적은 제출이면 ""
func evSid(l string) string {
	e, ok := events.Parse(l)
	if !ok {
		return ""
	}
	return e.SubmitID()
}

// sublast <레인> <주소>: joblast(…, "제출")와 같되 제출 ID가 있는 진짜 제출만 — 손으로 적은 report 제출은 건너뛰고 그 앞의 제출을
func sublast(n, a string) string {
	saved := EV
	defer func() { EV = saved }()
	var f []string
	for _, e := range EV {
		if evF(e, evState) != "제출" || evSid(e) != "" {
			f = append(f, e)
		}
	}
	EV = f
	return joblast(n, a, "제출")
}

// evLast <레인> <주소>: last.tsv에 적을 사건 — 그 실행의 마지막 사건. 제출 뒤 정리 중간 보고가 끼어도 같은 실행의 병합 결과(착지·막힘)를,
// 결과가 아직 없고 그 중간이 제출한 커밋의 것(sha 같음·없음)이면 그 제출을 — 착지·반송을 기다리는 레인이 「작업 중(done)」으로 읽혀
// 「끝났는데 보고 없음」이 났다(ht-advise-done-noreport, 2026-11-25 「착지 안 됨」 중간 메모). 다른 커밋의 중간은 제출 뒤 이어 간 일이라 그대로
func evLast(n, a string) string {
	l := joblast(n, a, "")
	st := evF(l, evState)
	if st != "제출" && st != "중간" {
		return l
	}
	subm := sublast(n, a)
	if subm == "" {
		return l
	}
	if r := mgres(n, evSid(subm)); r != "" {
		return r
	}
	if s, ss := evF(l, evSHA), evF(subm, evSHA); st == "중간" && (dash(s) == "-" || ss != "" && (strings.HasPrefix(s, ss) || strings.HasPrefix(ss, s))) {
		return subm
	}
	return l
}

// evSortU: awk 'NF' | sort -u (바이트 차례)
func evSortU(xs []string) []string {
	var o []string
	seen := map[string]bool{}
	for _, x := range xs {
		if strings.TrimSpace(x) == "" || seen[x] {
			continue
		}
		seen[x] = true
		o = append(o, x)
	}
	sort.Strings(o)
	return o
}

// ev_tick: 바퀴에 한 번 레인 사건을 읽어 EV에 두고, 마지막 보고 last.tsv를 쓴다(dry-run은 안 씀).
// up 줄의 기계·대기 줄 남김(상태 안 잡힘으로 남긴 터미널)의 기계·쓰기 소유 실행 기록(OREC)의 기계·병합기 기계를 hc-lane events --on 하나로
// 묶어 읽는다. 남김 기계: 사라진 남김을 거둘지는 그 주소의 보고로 정한다(stuck.go) — 그 기계에 다른 up 줄이 없으면 사건을 안 읽어 보고가
// 있어도 「없음」으로 보고 끝난 일을 다시 띄웠다(감사 atpfrto 중간 1)
func evTick() {
	var eups []Row
	var projs []string
	var eoms []string
	for _, r := range qRows() {
		if r.F(qState) == "up" {
			eups = append(eups, Row{r.F(qName), r.F(qMach), r.F(qAddr), r.F(qRID)})
			projs = append(projs, r.F(qProj))
		}
		if r.F(qState) == "wait" {
			for _, e := range words(r.F(qStuck)) {
				if m, _, ok := strings.Cut(e, "="); ok {
					eoms = append(eoms, m)
				}
			}
		}
	}
	for _, r := range OREC {
		eoms = append(eoms, r.F(owMach))
		projs = append(projs, r.F(owProj))
	}
	// 병합기를 켠 프로젝트는 떠 있는 줄이 없어도 병합기 사건을 읽는다(반송 → 자동 다시 맞춤, reland.go)
	mgp := relandOn() || len(prProjects()) > 0 // PR 거울도 줄이 빠진 뒤의 착지 사건을 본다(pr.go)
	for _, f := range confRows("merger") {
		if len(f) >= 3 && mgp {
			projs = append(projs, f[1])
		}
	}
	if len(eups) == 0 && strings.TrimSpace(strings.Join(eoms, "")) == "" && !mgp {
		return
	}
	MGM = ""
	for _, p := range evSortU(projs) {
		MGM += " " + strings.Join(mgmach(p), " ")
	}
	ms := strings.Fields(MGM)
	for _, r := range eups {
		ms = append(ms, r.F(upMach))
	}
	ms = append(ms, eoms...)
	args := []string{"events"}
	for _, m := range evSortU(ms) {
		if m != LOCAL && connHas(m) {
			args = append(args, "--on", m)
		}
	}
	out, rc := Cmd{Name: "hc-lane", Args: args}.Run()
	if rc != 0 {
		EVBAD = true
		fmt.Println("레인 사건 읽기 실패(hc-lane events) — 다음 바퀴에")
		return
	}
	EV = lines(sub(out))
	if dry {
		return
	}
	eunk, enow, lrt := evUnk(), time.Now().Format("15:04"), DATA+"/last.tsv"
	old := readRows(lrt)
	var b strings.Builder
	for _, u := range eups {
		n, m, a, rid := u.F(upName), u.F(upMach), u.F(upAddr), u.F(upRID)
		if n == "" {
			continue
		}
		// 끊긴 기계의 지난 값은 줄 ID가 같을 때만 남긴다
		if m != LOCAL && (!connHas(m) || has(eunk, m)) {
			for _, o := range old {
				if o.F(lsName) == n && o.F(lsRID) == rid {
					b.WriteString(o.Set(lsFresh, "old").Line() + "\n")
					break
				}
			}
			continue
		}
		l := evLast(n, a)
		if l == "" {
			b.WriteString(strings.Join([]string{n, "-", "-", "-", "-", enow, "fresh", rid}, "\t") + "\n")
			continue
		}
		eh, ea := "?", "-"
		if t, err := time.Parse("2006-01-02T15:04:05Z", evF(l, evTime)); err == nil {
			eh, ea = t.Local().Format("15:04"), strconv.FormatInt(t.Unix(), 10)
		}
		b.WriteString(strings.Join([]string{n, dash(evF(l, evState)), dash(head(evF(l, evSHA), 8)), eh, dash(runeCut(evF(l, evMsg), 40)), enow, "fresh", rid, ea}, "\t") + "\n")
	}
	if err := writeAtomic(lrt, b.String()); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
	}
}

// park_tick: 먼저 띄운(early)·다시 잡힌(parked) up 줄의 실행이 마지막 report로 「주차」를 적었으면 같은 줄 ID로 대기·parked로 되돌린다
func parkTick() {
	if EVBAD || !nonEmpty(Q) {
		return
	}
	for _, q := range qRows() {
		n, m, a, st, rid, em := q.F(qName), q.F(qMach), q.F(qAddr), q.F(qStuck), q.F(qRID), rowMode(q)
		if q.F(qState) != "up" || (em != mEarly && em != mParked) || n == "" {
			continue
		}
		if parkev(n, a, m) != tri.Yes {
			continue
		}
		w := ""
		if em != mEarly {
			w = " (주차 뒤 다시 잡힌 줄 복구)"
		}
		if dry {
			fmt.Println(P + "주차로 되돌릴 " + n + " (" + a + ")" + w)
			continue
		}
		if qset(true, rid, n, "wait", "-", "-", st, mParked.val(), "") == 0 {
			fmt.Println("주차 " + n + ": " + a + " 가 lane/" + n + " (" + head(evF(PKL, evSHA), 8) + ")에 두고 끝냄 — 자리 비움, 선행 착지 뒤 그 가지에서 이어 띄움" + w)
			if gone, why := parkClose(n, a, m); !gone {
				fmt.Println("주차 터미널 남김 " + a + " (" + n + "): " + why + " — 다음 바퀴에 다시 본다")
			}
		}
	}
}

// parkClose <레인> <주소> <기계>: 주차를 보고하고 차례를 끝낸 터미널을 닫는다(ht-park-close-term, 2026-11-26 — 정리까지 중앙 33분 남아
// 이어 띄우기가 「같은 이름」으로 13바퀴 거절됐다). hc-sweep의 「닫아도 되는 터미널」과 같이 살아 있고 이름이 그 레인이고 done·idle
// (또는 hc keep이 셸만 남김)일 때, 그 실행(<주소>@<created_ms>)의 마지막 보고(정리됨 빼고)가 「주차」면 그 정확한 주소로 hc kill.
// 주차 뒤 닫힘은 hc-lane 감시가 조용히 넘긴다(handedOff). 반환: 이제 없음(닫았거나 이미 없음)·남긴 까닭
func parkClose(n, a, m string) (bool, string) { return endLater(n, a, m, "주차") }

// endLater: endClose 뒤 닫은 그 실행의 작업 트리(<저장소>.wt/<레인> — 레인 터미널의 cwd)를 그 기계 hc-sweep 「다음 바퀴」로 넘긴다(hc-sweep --later —
// 끝남·쥔 프로세스 0을 본 뒤 바깥 clean, 주차·제출 표식이 쥔 커밋만 지운다). 주차·반송된 옛 실행은 같은 이름이 다른 기계에서 이어 뜨면 원래 폴더를
// 아무도 다시 보지 않아 hc-lane gc 24시간까지 남았다(ht-stop-first-gaps, 12-02 7건 가운데 4건). 같은 기계에 이어 뜨면 그 띄우기 앞 clean(leftClean)이
// 먼저 거두고 이 줄은 「같은 자리에 새 작업 트리」로 그만둔다. 같은 작업 트리에 이어 띄우는 다시 쌓기(stackRelaunch)는 endClose 그대로
func endLater(n, a, m, want string) (bool, string) { return endLaterIf(n, a, m, nil, want) }

// endLaterIf: endLater와 같되 닫기 전 문(gate — endCloseIf)을 받는다. nil이면 endLater 그대로(sentclose.go가 문을 준다)
func endLaterIf(n, a, m string, gate func(t hcjson.Terminal, last string) string, want string) (bool, string) {
	t, found, err := hcGet(a) // 닫기 전 cwd(닫은 뒤에는 칸이 없다) — 닫을지·같은 실행인지는 endClose가 본다
	var gone bool
	var why string
	if gate == nil {
		gone, why = endClose(n, a, m, want)
	} else {
		gone, why = endCloseIf(n, a, m, gate, want)
	}
	cwd := t.Cwd
	repo, ok := strings.CutSuffix(cwd, ".wt/"+n)
	if !gone || err != nil || !found || t.Name != n || !ok || !strings.HasPrefix(repo, "/") {
		return gone, why
	}
	if out, rc := onm(nil, m, `PATH="$HOME/.local/bin:$PATH" exec hc-sweep --later "$d" "$1" "$2"`, repo, n, cwd); rc != 0 {
		fmt.Println("다음 바퀴 넘기기 실패 " + m + " " + cwd + " (hc-sweep --later 종료 " + strconv.Itoa(rc) + ": " + runeCut(strings.TrimSpace(out), 120) +
			") — 같은 이름 다시 띄우기·hc-lane gc가 본다")
	}
	return gone, why
}

// killWaitMax: endClose가 hc kill 뒤 끝남을 기다리는 초(hc-sweep closeTerm과 같은 30 — 시험이 줄인다)
var killWaitMax = 30

// endClose <레인> <주소> <기계> <마지막 보고>: parkClose와 같되 마지막 보고를 고른다 — 반송된 줄(bounce.go)은 제출하고 끝낸 옛 실행을 「제출」로 닫는다.
// 빈 값이면 마지막 보고를 가리지 않는다(hc-fill이 맡겼다 거둔 반송의 실행 — bounceAssigned, 쉼·조용함은 그대로 본다)
func endClose(n, a, m, want string) (bool, string) {
	if want == "" {
		return endCloseAny(n, a, m)
	}
	return endCloseAny(n, a, m, want)
}

// endCloseAny: endClose와 같되 허용할 마지막 보고를 여럿 받는다(stackRelaunch는 완료·기다림)
func endCloseAny(n, a, m string, wants ...string) (bool, string) {
	return endCloseIf(n, a, m, nil, wants...)
}

// endCloseIf: endCloseAny와 같되, 쉼·조용함까지 본 뒤 gate(그 실행의 터미널과 그 실행의 마지막 보고 사건 줄 — 남길 까닭, 빈 값이면 닫아도 됨)를
// 묻고, gate가 있으면 kill 직전에 터미널을 다시 읽어 같은 실행(이름·created_ms)·같은 쉼(상태·status_ms·turn·cwd)일 때만 닫는다(hc-sweep
// closeTerm sameRun과 같은 재확인 — gate가 원격을 묻는 사이 새 실행·일 시작을 닫지 않게). gate가 nil이면 endCloseAny 그대로
func endCloseIf(n, a, m string, gate func(t hcjson.Terminal, last string) string, wants ...string) (bool, string) {
	if EVBAD || m != LOCAL && (!connHas(m) || has(evUnk(), m)) {
		return false, "사건 모름"
	}
	t, found, err := hcGet(a)
	switch {
	case err != nil:
		return false, "hc get 모름"
	case !found || t.State == "finished":
		return true, "이미 없음"
	case !t.HasName || t.Name != n || t.Created <= 0:
		return false, "이름·실행이 다름(" + dash(t.Name) + ")"
	case t.Status != "done" && t.Status != "idle" && !keepShellIdle(t):
		return false, "상태 " + dash(t.Status)
	}
	saved := EV
	EV = evNoClean()
	l := runlast(n, a, a[strings.LastIndexByte(a, '/')+1:]+"@"+strconv.FormatInt(t.Created, 10), "")
	EV = saved
	st := evF(l, evState)
	if len(wants) > 0 && !has(wants, st) {
		return false, "그 실행의 마지막 보고가 " + strings.Join(wants, "·") + " 아님(" + dash(st) + ")"
	}
	if gate != nil { // 문 먼저(그 안의 시각 문은 원격을 부르지 않는다) — 남길 줄이 바퀴마다 rest 원격을 부르지 않게
		if w := gate(t, l); w != "" {
			return false, w
		}
	}
	if v := rest.Ask(restRun, a, LOCAL); v.State != rest.Quiet { // 상태 done·idle은 턴 끝일 뿐 — 활동·모름은 다음 바퀴(모름이 이어지면 그 기계 hc-sweep이)
		return false, rest.Why(v)
	}
	if gate != nil {
		g, found, err := hcGet(a)
		switch {
		case err != nil:
			return false, "hc get 모름(닫기 직전)"
		case !found || g.State == "finished":
			return true, "이미 없음"
		case !g.HasName || g.Name != n || g.Created != t.Created || g.Status != t.Status || g.Cwd != t.Cwd ||
			string(g.Raw["turn"]) != string(t.Raw["turn"]) || string(g.Raw["status_ms"]) != string(t.Raw["status_ms"]) ||
			g.Status != "done" && g.Status != "idle" && !keepShellIdle(g):
			return false, "닫기 직전 다시 보니 실행·상태가 바뀜(" + dash(g.Name) + " " + dash(g.Status) + ")"
		}
	}
	lbl := "맡김 거둔"
	if len(wants) > 0 {
		lbl = st
	}
	if dry {
		fmt.Println(P + lbl + " 터미널 닫을 " + a + " (" + n + ")")
		return false, "dry-run"
	}
	if _, rc := (Cmd{Name: "hc", Args: []string{"kill", a}, Err: errMerge}).Run(); rc != 0 {
		return false, fmt.Sprintf("hc kill 종료 %d", rc)
	}
	// kill은 비동기다 — 끝남(없음·finished·그 주소가 다른 실행)을 30초까지 본 뒤에만 「닫힘」(hc-sweep closeTerm과 같은 확인). 같은 바퀴의 같은 이름
	// 띄우기가 그 폴더를 거두려면(hc-lane leftClean) 옛 터미널이 끝나 있어야 한다(ht-lane-stop-first, 감사 atpdw11 중간 1). 못 보면 다음 바퀴
	for i := 0; ; i++ {
		g, found, err := hcGet(a)
		if err == nil && (!found || g.State == "finished" || g.Created != t.Created) {
			break
		}
		if i == killWaitMax {
			return false, fmt.Sprintf("hc kill 뒤 %d초 안에 끝남을 못 봄 — 다음 바퀴에", killWaitMax)
		}
		time.Sleep(time.Second)
	}
	fmt.Println(lbl + " 터미널 닫음 " + a + " (" + n + ", " + dash(t.Status) + ")")
	return true, ""
}

// keepShellIdle: hc keep이 끝난 에이전트 대신 셸만 남긴 쉬는 터미널인가 — keep이고, hc-lane·herdr-hooks가 함께 쓰는 판정
// hcjson.AgentState가 「셸만 남음」(전경 pid가 맨 위 셸과 같고 대화형 셸·status 없음)일 때. 셸에서 무엇이 돌거나 모르면 거짓
// (감사 atp41h9-ie3gcc·atp42ip-3tgv31 — hc get에는 agent·foreground.self 칸이 없다)
func keepShellIdle(t hcjson.Terminal) bool {
	var keep bool
	st, _ := hcjson.AgentState(t)
	return json.Unmarshal(t.Raw["keep"], &keep) == nil && keep && st == tri.No
}

// evNoClean: EV에서 「정리됨」을 뺀 줄(report만)
func evNoClean() []string {
	var f []string
	for _, e := range EV {
		if splitRow(e).F(evState) != "정리됨" {
			f = append(f, e)
		}
	}
	return f
}

// wcnt <레인>: 그 줄을 --after로 기다리는 줄 수
func wcnt(lane string) int { return WC[lane] }
