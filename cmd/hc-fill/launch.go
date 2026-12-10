package main

// 띄우기 앞뒤 판정 — 셸 판 lib/hc-fill/launch.sh 앞부분(fetch_proj … afin_sec). 함수 차례도 셸 판과 같다

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/rest"
)

var sinceIDRe = regexp.MustCompile(`^r[0-9]+-[0-9]+-[0-9]+$`) // 줄 ID r<초>-<pid>-<난수>

// lcCut: cut -f <i> 한 줄 — 탭이 없는 줄은 통째로(cut 기본), 칸이 모자라면 빈 값
func lcCut(line string, i int) string {
	if !strings.Contains(line, "\t") {
		return line
	}
	return splitRow(line).F(i)
}

// lcE: [ -e <경로> ] (심볼릭 링크는 따라감)
func lcE(path string) bool { _, err := os.Stat(path); return err == nil }

// fetch_proj <프로젝트>: FR(local 저장소)·FB(기본 가지)를 둔다. 0 됨, 1 설정에 local repo 줄 없음, 2 fetch 실패
func fetchProj(p string) int { return lcFetch(p, false) }

// lcFetch: fetch_proj — quiet면 dry-run 알림 줄을 찍지 않는다(셸 판 fetch_proj … >/dev/null)
func lcFetch(p string, quiet bool) int {
	FR = repoOf(p, LOCAL)
	if FR == "" {
		return 1
	}
	ref, ok := projectRef(FR)
	FB = ref
	if !ok {
		return 2
	}
	if strings.HasPrefix(FB, "refs/heads/") {
		return 0
	}
	if !inlist(p, FETCHED) {
		FETCHED += "," + p
		if dry {
			if !quiet {
				say("%sfetch 건너뜀: 지금 있는 origin 참조로 판정 (%s)", P, FR)
			}
		} else {
			_, rc := (Cmd{Name: "git", Args: []string{"-C", FR, "fetch", "-q", "origin"}, Err: errPass}).Run()
			pcDrop(FR) // 새로 받은 원격 — 이 저장소의 이력·표식 읽기를 다시
			if rc != 0 {
				FETCHBAD += "," + p
			}
		}
	}
	if inlist(p, FETCHBAD) {
		return 2
	}
	return 0
}

// since <선행>: 줄 ID에 기록한 접수 초. ID가 없는 옛 줄만 10칸의 분 시각(이 기계 현지 시각)으로 복원한다
func since(lane string) (string, bool) {
	for _, r := range qRows() {
		if r.F(qName) == lane {
			return sinceOf(r)
		}
	}
	return "", false
}

// sinceOf <대기열 줄>: since의 한 줄 판(status는 줄마다 대기열을 다시 읽지 않는다)
func sinceOf(r Row) (string, bool) {
	sa := r.F(qAdded)
	if x := r.F(qRID); sinceIDRe.MatchString(x) {
		sa = strings.SplitN(x[1:], "-", 2)[0]
	}
	if isDigits(sa) {
		return sa, true
	}
	if sa == "" || sa == "-" {
		return "", false
	}
	t, err := time.ParseInLocation("2006-01-02T15:04:05", sa+":00", time.Local)
	if err != nil {
		return "", false
	}
	return fmt.Sprint(t.Unix()), true
}

// lmark <선행> <접수 초>: 기준 가지에 든 표식은 0(LMS), 없으면 1, 조회 실패는 2
func lmark(lane, sinceS string) int {
	LMS, LMFROM = "", sinceS
	if !strings.HasPrefix(FB, "origin/") {
		return 1
	}
	refs, ok := pcLanded(FR) // 표식 목록은 바퀴에 저장소마다 한 번(aftercost.go)
	if !ok {
		return 2
	}
	pre := "refs/hc-landed/" + lane + "/"
	t := num(sinceS)
	missing := 1
	for _, l := range lines(refs) {
		f := fields(l)
		if len(f) < 2 || !strings.HasPrefix(f[1], pre) {
			continue
		}
		s := f[1][len(pre):]
		if !isDigits(s) || num(s) < t {
			continue
		}
		switch pcAncestor(FR, f[0], FB) {
		case 0:
			LMS = f[0]
			return 0
		case 1:
		default:
			missing = 2
		}
	}
	return missing
}

// cached_mark <프로젝트> <선행>: ls는 원격을 읽지 않고 마지막 바퀴에서 확인한 표식만 로컬 기본 가지와 다시 견준다. 들어간 표식 sha, 아니면 빈 값
func cachedMark(p, lane string) string {
	f := DATA + "/after-landed.tsv"
	if !nonEmpty(f) {
		return ""
	}
	stamp, ok := since(lane)
	if !ok {
		return ""
	}
	sha := ""
	for _, r := range readRows(f) {
		if r.F(alProj) == p && r.F(alLane) == lane && r.F(alFrom) == stamp {
			sha = r.F(alMark)
			break
		}
	}
	if sha == "" || pcAncestor(FR, sha, FB) != 0 {
		return ""
	}
	return sha
}

// landing_hit <선행>: 선행의 제목이나 표식에서 확인한 착지(hit). 0 들어감 · 1 아직 · 2 조회 오류
func landingHit(lane string) int {
	h, ok := landed(lane)
	hit = h
	if !ok {
		return 2
	}
	if hit != "" {
		return 0
	}
	se, ok := since(lane)
	if !ok {
		return 1
	}
	if rc := lmark(lane, se); rc != 0 {
		return rc
	}
	hit = head(LMS, 8) + " — 착지 표식"
	return 0
}

// afterAt <선행 항목> <기다리는 줄 프로젝트>: 선행 이름과 착지를 찾을 프로젝트 — <이름>@<프로젝트>(--after-any-project)면 그 프로젝트.
// 일반 배치(afterOK)·먼저 띄움 판정(afterTick)·ls·실행 지시문(earlySec)이 모두 이것으로 푼다 — 먼저 띄움 쪽이 「spec@tools」를
// 통째로 이 프로젝트에서 찾아 착지한 선행을 「대기열에 없음」 stop으로 봤다(재감사2 fill/R-217)
func afterAt(a, p string) (string, string) {
	if n, op, ok := strings.Cut(a, "@"); ok {
		return n, op
	}
	return a, p
}

// after_ok <레인> <프로젝트> <쉼표 목록>: 0 다 들어감, 1 아직(기본 가지는 bBranch), 2 판정 못 함
func afterOK(lane, p, list string) int {
	switch fetchProj(p) {
	case 1:
		say("선행 %s: 판정 못 함(설정에 %s 의 %s repo 줄이 없다)", lane, p, LOCAL)
		return 2
	case 2:
		say("선행 %s: 판정 못 함(git fetch 실패: %s)", lane, FR)
		return 2
	}
	bBranch = FB
	ok := 0
	for _, a := range words(list) {
		// 들어감 = 커밋 제목 머리 규칙 또는 그 선행 줄을 넣은 뒤의 착지 표식이 origin/<기본>의 조상(대기열에 그 줄이 있을 때)
		// <이름>@<프로젝트>(--after-any-project)는 그 프로젝트 저장소 기본 가지에서 찾는다(fill-edit-after)
		n, op := afterAt(a, p)
		at := op != p
		if at && fetchProj(op) != 0 {
			say("선행 %s ← %s: 판정 못 함(%s 저장소 설정·fetch)", lane, a, op)
			fetchProj(p)
			return 2
		}
		lh := 0
		if bundlePredLanded(lane, n) {
			hit = "번들 착지"
		} else {
			lh = landingHit(n)
		}
		if at {
			fetchProj(p) // FR·FB를 이 프로젝트로 되돌림(fetch는 바퀴에 한 번)
		}
		switch lh {
		case 0:
			say("선행 %s ← %s: 들어감 (%s)", lane, a, hit)
		case 1:
			say("선행 %s ← %s: 아직 (%s)", lane, a, bBranch)
			ok = 1
		default:
			say("선행 %s ← %s: 판정 못 함(커밋·착지 표식 조회 실패)", lane, a)
			return 2
		}
	}
	return ok
}

// agentsOn: 그 기계 자리를 쓰는 에이전트 수 — 대기열이 띄워 지금 일하는 것(countSeats)과 이번 바퀴에 띄운 것
func agentsOn(m string) int { return cnt(SEATS, m) + cnt(NOW, m) }

// fillTerms: 대기열이 띄운 터미널 「주소<TAB>이름」 — 띄울 때 도구가 적은 기록만 본다(이름·폴더로 짐작하지 않는다, slots.md):
// 떠 있는(up)·결과를 보낸(sent — 받은편지) 줄의 주소(쓰기 레인·감사 줄), 줄 남긴것의 <기계>=<주소>, 미확정 시도가 받은 주소, 도는 운영 에이전트 실행 주소,
// 병합기 기록의 agents(충돌 풀이·풀이 감사)
func fillTerms() map[string]bool {
	k := map[string]bool{}
	for _, r := range ROWS {
		n := r.F(qName)
		if st := r.F(qState); (st == "up" || st == "sent") && r.F(qAddr) != "" { // sent: 결과를 보낸 받은편지 줄 — 그 터미널도 대기열 것
			k[r.F(qAddr)+"\t"+n] = true
		}
		for _, s := range strings.Split(r.F(qStuck), ",") {
			if i := strings.IndexByte(s, '='); i > 0 {
				k[s[i+1:]+"\t"+n] = true
			}
		}
	}
	for _, r := range readRows(DATA + "/try.tsv") {
		if r.F(trAddr) == "?" && dash(r.F(trGot)) != "-" {
			k[r.F(trGot)+"\t"+r.F(trName)] = true
		}
	}
	switch st, err := oaLoad(); {
	case err != nil:
		say("경고: %v — 운영 에이전트를 자리로 세지 못함", err)
	case st.Run != nil && st.Run.Addr != "":
		k[st.Run.Addr+"\t"+oaName] = true
	}
	for _, x := range maLoad() { // 병합기가 띄운 에이전트(충돌 풀이·풀이 감사) — 병합기 기록 한 장의 agents(주소·이름)
		if r, ok := maRecOf(x); ok {
			for _, a := range r.Agents {
				if a.Addr != "" && a.Name != "" {
					k[recAddr(a.Addr, r.Machine)+"\t"+a.Name] = true
				}
			}
		}
	}
	return k
}

// machRoom: 그 기계에 지금 띄울 수 있는 수와 못 띄우는 까닭(연결 안 됨·유형 모를 터미널·멈춤(조정)·자리 참·레인상한 참, 상한 글이
// 숫자가 아니면 까닭 없이 0). 띄우기(placeCands)·바퀴 기록(load.tsv 빈 자리 → 상태 한 장 free → advise)·치우침·빈 자리 알림(gc)이
// 모두 이 함수로 센다 — 따로 세면 advise 「빈 자리 1」이 띄우기의 「레인상한 참」과 어긋났다(ht-advise-slot-cap).
// 자동 감사 줄(isa)은 멈춤·레인상한을 안 본다
func machRoom(mc Machine, isa bool) (int, string) {
	m := mc.Name
	switch {
	case m != LOCAL && !connHas(m):
		return 0, "연결 안 됨"
	case has(AGUNK, m): // 유형 모를 터미널이 있다 — 자리를 셀 수 없다(재감사2 fill/R-203)
		return 0, "유형 모를 터미널"
	case cordonOn(m): // 격리(저장소 읽기 막힘·원격 로그인 거절 — cordon.go) — 감사도 그 기계 작업 트리라 함께 막는다. 사람의 멈춤과 따로
		return 0, cordonWhyOf(m)
	case !isa && machPaused(m): // 실행 중 멈춤(hc-fill machine --pause) — 떠 있는 레인의 감사는 그대로 띄운다
		return 0, "멈춤(조정)"
	}
	c, err := strconv.Atoi(mc.Cap)
	if err != nil {
		return 0, ""
	}
	fx := flexHave(mc) // 부하 여유로 바닥 넘게 더 받은 레인 수(seatflex.go, 끈 기계 0) — 그만큼 상한·레인상한을 늘려 그 감사 여유를 지킨다
	c += fx
	n, why := c-agentsOn(m), "자리 참"
	if n > 0 {
		if isa || mc.LCap == "-" { // 자동 감사 줄은 레인상한을 보지 않고 레인 수에도 안 든다
			return n, ""
		}
		lc, err := strconv.Atoi(mc.LCap)
		if err == nil && lanesOn(m) < lc+fx {
			return min(n, lc+fx-lanesOn(m)), ""
		}
		why = "레인상한 참"
	}
	if !isa && agentsOn(m) <= c && flexAdmit(mc) { // 바닥이 찬 순간 — 켠 기계가 한가함이 이어지면 하나 더(seatflex.go)
		flexOffer(m)
		return 1, ""
	}
	return 0, why
}

// lanes_on: hc-fill이 그 기계에 띄워 살아 있는 레인 수. 자동 감사 줄은 빼고 센다. 감사를 기다리는 쓰기 레인은 센다.
// 제출된 레인(이 실행의 마지막 사건이 제출·착지 — 검증은 병합기 기계에서 돈다)이 쉬는 중(done·idle)이면 안 센다(J-13: 「제출됨 · 착지 중」인 채
// 레인 칸을 쥐어 hyeongsu-wsl이 「레인 4 / 레인상한 3 · 빈 0」이었다). 반송은 레인 주소의 사건 없이 맡김 글(relandSend)만 보내 다음 제출까지
// 마지막 사건이 「제출」 그대로라, 쉬지 않는(working·blocked·모름, 턴 끝인데 안에서 일이 돎·쉼 모름 — 쉼 한 문) 제출된 레인은 센다(감사 atpfnua-jsks16 중간 1)
func lanesOn(m string) int {
	k := 0
	for _, r := range ROWS {
		if r.F(qState) != "up" || r.F(qMach) != m || strings.HasPrefix(r.F(qAudit), "audit=") || r.F(qAddr) == "" {
			continue
		}
		for _, t := range TERMS { // 주소+이름(주소 재사용), 끝난 keep 셸 레인·제출된 레인은 빼고
			if t.Addr == r.F(qAddr) && t.Name == r.F(qName) {
				resting := turnEnd(t.Status) && restOf(t.Addr).State == rest.Quiet // 턴 끝이고 정말 쉼(쉼 한 문 — 바퀴가 이미 물은 값, restdoor.go)
				if !laneEnded(t) && !(resting && runSubmitted(t)) {
					k++
				}
				break
			}
		}
	}
	return k + cnt(NOWL, m)
}

// laneEnded: hc keep이 셸로 바꾼(전경이 셸) 레인 터미널인데 그 레인이 끝났나 — 이 기계 작업 트리가 없어졌거나, 이 실행(try.tsv
// 실행 키)의 마지막 사건(정리됨 빼고)이 제출·착지. 띄운 직후(작업 트리 있고 사건 없음)·모름은 false(자리로 센다). 2026-11-21 mini-m4
// land-claim-net이 착지·정리 뒤 keep 셸로 13시간 자리를 붙잡았다
func laneEnded(t Term) bool {
	if !shellAgent(t.Agent) {
		return false
	}
	if t.M == LOCAL && strings.HasPrefix(t.Cwd, "/") {
		if _, err := os.Stat(t.Cwd); os.IsNotExist(err) {
			return true
		}
	}
	return runSubmitted(t)
}

// runSubmitted: 그 레인 터미널의 이 실행(try.tsv 실행 키)의 마지막 사건(정리됨 빼고)이 제출·착지인가. 사건을 못 읽음·실행 키 모름은 false
func runSubmitted(t Term) bool {
	key := attemptRun(t.Name, t.Addr)
	if EVBAD || key == "" {
		return false
	}
	last := ""
	for _, e := range EV {
		r := splitRow(e)
		if r.F(evTerm) == t.Addr && r.F(evLane) == t.Name && r.F(evState) != "정리됨" && r.NF() >= evRun && r.F(evRun) == key {
			last = r.F(evState)
		}
	}
	return last == "제출" || last == "착지"
}

// shellAgent: 전경 프로그램이 셸인가(hc keep이 끝난 에이전트 대신 띄운 셸)
func shellAgent(a string) bool {
	switch strings.TrimPrefix(a, "-") {
	case "zsh", "bash", "sh", "fish", "dash", "ksh":
		return true
	}
	return false
}

// tryput: 시도 기록(이름·줄 ID·기계·먼저·감사·확정 주소·실행). 대기열에서 빠져도 그 터미널이 끝날 때까지 보존한다. 0 됨
func tryput(name, rid, m, e, u, addr, r string) int {
	if dry {
		return 0
	}
	file := DATA + "/try.tsv"
	var b strings.Builder
	if exists(file) {
		text, ok := readFile(file)
		if !ok {
			return 1
		}
		for _, l := range lines(text) {
			if splitRow(l).F(trName) != name {
				b.WriteString(l + "\n")
			}
		}
	}
	b.WriteString(strings.Join([]string{name, rid, m, dash(e), dash(u), dash(addr), dash(r)}, "\t") + "\n")
	if err := writeAtomic(file, b.String()); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
		return 1
	}
	return 0
}

// try_old_busy: 줄을 교체했어도 이전 시도의 기계가 끊겼거나 그 이름의 터미널이 아직 있으면 기다린다(참).
// 이전 시도가 미확정(주소 ?)이면 주소를 모르니 그 기계의 같은 이름 터미널은 다 그 시도일 수 있다(재감사 R-03 — 새 줄이 채택하지 않게)
func tryOldBusy(name, rid string) bool {
	machine, addr := "", ""
	for _, r := range readRows(DATA + "/try.tsv") {
		if r.F(trName) == name && r.F(trRID) != rid {
			machine, addr = r.F(trMach), r.F(trAddr)
			break
		}
	}
	if machine == "" {
		return false
	}
	if machine != LOCAL && !connHas(machine) {
		return true
	}
	for _, t := range TERMS {
		if t.M == machine && t.Name == name && (addr == "" || addr == "-" || addr == "?" || t.Addr == addr) {
			return true
		}
	}
	return false
}

// 미확정 시도 기다림이 손잡이 unsure_warn 바퀴 이어지면 키로 한 번 막힘 사건(fill/R-4M01 — 사건 없이 끝없이 wait였다)
// tryUnsure: 같은 줄 ID의 미확정 시도(주소 칸 ? — 띄우기 시간 넘김·주소 못 읽음·띄운 직후 죽음)가 있으면 그 기계가 끊겼거나
// 그 시도일 수 있는 터미널이 보이는 동안 기다린다(참 — 다른 기계에 또 띄우지 않는다, gofix-fill F01·E02). 그 시도일 수 있는 것:
// 같은 이름, 받은 주소(8칸 — hc-lane 종료 8 등에서 받음), 주소를 못 받았으면 라벨 목록(hc-lane=1)의 이름 모를 터미널(재감사3
// fill/R-202). 받은 주소는 hc get으로 확정한다 — 모름·살아 있음은 기다림, 없음(또는 다른 이름)이면 안 떴다: 확정 실패(-)로
// 고치고 거짓. 무관한 이름 없는 터미널은 보지 않는다(재감사4 fill/R-4M01). 기다림 바퀴 수는 9칸
func tryUnsure(name, rid string) bool {
	var r Row
	for _, x := range readRows(DATA + "/try.tsv") {
		if x.F(trName) == name && x.F(trRID) == rid && x.F(trAddr) == "?" {
			r = x
			break
		}
	}
	if r == nil {
		return false
	}
	m, a := r.F(trMach), dash(r.F(trGot))
	wait := func(f string, v ...any) bool {
		say(f, v...)
		n, _ := strconv.Atoi(r.F(trWaits))
		n++
		if !dry && tryEdit(name, func(x Row) Row {
			if x.F(trRID) == rid && x.F(trAddr) == "?" {
				return x.Set(trGot, a).Set(trWaits, strconv.Itoa(n))
			}
			return x
		}) == 0 && n >= knobInt("unsure_warn") { // 키가 같으면 hc-lane이 한 번만 남긴다
			aesc(name, qown(name), fmt.Sprintf("미확정 시도 %s @%s 기다림 %d바퀴 — 떴는지 확정 못 함(그 기계 터미널을 확인·정리)", name, m, n), "hf:unsure:"+rid)
		}
		return true
	}
	if m != LOCAL && !connHas(m) {
		return wait("미확정 시도 기다림 %s @%s: 연결 안 됨 — 떴는지 몰라 다른 기계에 띄우지 않음", name, m)
	}
	for _, t := range TERMS {
		if t.M == m && (t.Name == name || (a != "-" && t.Addr == a) || (a == "-" && t.Name == "-" && has(LANEADDR, t.Addr))) {
			return wait("미확정 시도 기다림 %s @%s: 그 시도일 수 있는 터미널 %s 가 있다(채택하지 못함 — 지휘가 정리)", name, m, t.Addr)
		}
	}
	if a != "-" {
		t, found, err := hcGet(a)
		switch {
		case err != nil:
			return wait("미확정 시도 기다림 %s @%s: 받은 주소 %s 를 확인하지 못함(%v)", name, m, a, err)
		case found && (!t.HasName || t.Name == name):
			return wait("미확정 시도 기다림 %s @%s: 받은 주소 %s 가 살아 있다(목록엔 아직 없음)", name, m, a)
		}
	}
	if !dry && tryput(name, rid, m, r.F(trEarly), r.F(trAudit), "", "") != 0 {
		return true
	}
	return false
}

// tryEdit: 그 이름의 시도 기록 줄을 f로 고쳐 쓴다(다른 줄은 그대로). 못 읽거나 못 쓰면 1 — 고치지 않는다
func tryEdit(name string, f func(Row) Row) int {
	file := DATA + "/try.tsv"
	text, ok := readFile(file)
	if !ok {
		return 1
	}
	var b strings.Builder
	for _, l := range lines(text) {
		if r := splitRow(l); r.F(trName) == name {
			l = f(r).Line()
		}
		b.WriteString(l + "\n")
	}
	if err := writeAtomic(file, b.String()); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
		return 1
	}
	return 0
}

// try_prune: 대기열에 없고, 연결된 기계에서 그 이름 터미널도 없는 시도 기록을 지운다
func tryPrune() {
	file := DATA + "/try.tsv"
	if dry || !nonEmpty(file) {
		return
	}
	qtext, ok := readFile(Q)
	if !ok {
		return // 셸 판: awk가 대기열을 못 열면 그대로 둔다
	}
	text, ok := readFile(file)
	if !ok {
		return
	}
	mset := map[string]bool{LOCAL: true}
	for _, c := range CONN {
		mset[c] = true
	}
	seen := map[[2]string]bool{}
	for _, t := range TERMS {
		seen[[2]string{t.M, t.Name}] = true
	}
	if len(TERMS) == 0 {
		seen[[2]string{"", ""}] = true // printf '%s\n' "" 의 빈 줄
	}
	q := map[string]bool{}
	for _, l := range lines(qtext) {
		q[splitRow(l).F(qName)] = true
	}
	var b strings.Builder
	for _, l := range lines(text) {
		r := splitRow(l)
		if q[r.F(trName)] || !mset[r.F(trMach)] || seen[[2]string{r.F(trMach), r.F(trName)}] {
			b.WriteString(l + "\n")
		}
	}
	if err := writeAtomic(file, b.String()); err != nil {
		fmt.Fprintf(os.Stderr, "hc-fill: %v\n", err)
	}
}

// tryget: 그 이름·줄 ID·기계의 시도 기록 「먼저<TAB>감사」(기계 ""는 아무 기계 — 다음 기계 시도로 덮인 같은 줄의 기록, stuckMode)
func tryget(name, rid, m string) (string, bool) {
	for _, r := range readRows(DATA + "/try.tsv") {
		if r.F(trName) == name && r.F(trRID) == rid && (m == "" || r.F(trMach) == m) {
			return r.F(trEarly) + "\t" + r.F(trAudit), true
		}
	}
	return "", false
}

// park_candidate: 주차한 줄에서 채택할 수 있는 것은 같은 줄의 --resume 시도뿐이다. 같은 이름의 다른 터미널은 이어 띄우기(hc-lane
// --resume)를 「같은 이름」으로 막으니, 주차를 보고하고 끝낸 터미널이면 닫고(parkClose) 아니면 기다린다(ht-park-close-term — 예전엔
// done·idle을 건너뛰고 띄워 13바퀴 거절이 「자리 없음」으로 찍혔다). 0 채택 · 1 건너뜀(닫혀 없음) · 2 기다림(까닭)
func parkCandidate(name, rid, m, addr, st string) (int, string) {
	attempt, _ := tryget(name, rid, m)
	// 이어 띄운 시도의 기록은 launchedMode — 쌓아 띄우며 이어 띄웠으면 stacked(주차 줄의 같은 줄 ID 시도에서 stacked는 이어 띄움뿐: 쌓아 띄운
	// 실행은 주차하지 않는다 — events.go 주차는 early·parked 줄만)
	if md := modeOf(strings.SplitN(attempt, "\t", 2)[0]); md == mResumed || md == mStacked {
		if EVBAD || has(EV, "모름 "+m) || pget(addr) != pLive {
			return 2, "이어 띄운 실행 " + addr + " 확인 못 함"
		}
		if runlast(name, addr, PRUN, "주차") == "" {
			return 0, ""
		}
	}
	if gone, why := parkClose(name, addr, m); !gone {
		return 2, "같은 이름 주차 터미널 살아 있음 " + addr + " (" + dash(st) + ", 안 닫음: " + why + ")"
	}
	return 1, ""
}

// inproj <프로젝트> <기계> <cwd>: cwd가 그 기계 그 프로젝트 저장소(또는 <저장소>.wt/ 아래)면 참
func inproj(p, m, cwd string) bool {
	ip := strings.TrimSuffix(repoOf(p, m), "/")
	if ip == "" {
		return false
	}
	return cwd == ip || strings.HasPrefix(cwd, ip+"/") || strings.HasPrefix(cwd, ip+".wt/")
}

// old_report <기계> <레인>: 같은 이름의 옛 보고가 새 레인 결과로 나가지 않게 .old-<시각>으로 비켜 둔다(지우지 않음)
func oldReport(m, lane string) int {
	_, rc := onm(nil, m, `[ ! -f "$d" ] || mv -f "$d" "$d.old-$1"`, "~/.local/share/hc-fill/reports/"+lane+".md", time.Now().Format("20060102150405"))
	return rc
}

// afin_sec: 설정 audit_final이 있으면 감사 절 3번을 「통과여도 착지하지 않는다 — 최종 감사 통과 알림 뒤에만」으로
func afinSec() {
	ASEC = strings.Replace(ASEC, "3. 출력이 「감사 통과 …」면 그 출력의 착지 줄",
		"3. 출력이 「감사 통과 …」여도 착지하지 않는다 — 최종 감사("+AFIN+")의 통과 알림을 기다린다. 그 전에는 hc-lane report도 하지 않는다. 최종 통과를 받으면 그 출력의 착지 줄", 1)
	ASEC = strings.Replace(ASEC, "4. 출력이 「감사 지적", "최종 감사가 지적하면 4번처럼 고친다.\n4. 출력이 「감사 지적", 1)
}
