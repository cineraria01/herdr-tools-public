// stats.go: hc-lane stats — 착지 통계(go-land-stats, 2026-11-23). 셸 시절 park/land-stats 설계(구조화된 사건만, 모르는 것은 따로)를
// 지금 Go 판이 이미 남기는 기록만으로 다시 했다: 레인 사건(events.tsv — 완료·제출 submit:<제출 ID>·판정·착지·막힘·정리됨, 10칸 실행 ID)과
// 병합기 일지(merger-journal.tsv — 제출 ID·제출 시각·묶음 크기·착지 시작·끝·결과·후보 SHA·까닭). 새 기록 파일은 없다.
// 정의와 병합기 전 기준선은 docs/land-stats-baseline.md, 쓰는 법은 docs/hc-lane/stats.md
package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/mergerstate"
)

func init() { register("stats", thenExit(statsCmd), noHelp) }

const statsDef = "정의: 착지 1건 = 기본 브랜치가 한 번 옮겨 간 것 — 병합기 일지 「착지」 줄을 후보 SHA로 묶은 것과, 병합기 제출이 없는 실행이 보고한 「착지」. " +
	"착지 지표는 착지 시각, 검증 실행은 시작 시각, 정리는 정리 시각으로 기간에 넣는다. 작업 = 레인 터미널 실행(사건 10칸), 완료 → 착지는 직전 착지 뒤 그 작업의 첫 완료부터. " +
	"분위는 정렬 뒤 ⌈p·n⌉번째. 모르는 것은 숫자에 넣지 않고 「모름」에 따로. 병합기 전 기준선은 docs/land-stats-baseline.md"

// stRemote: 원격 수집(sh) — 두 파일을 임시 사본에서 읽어 줄 수를 맞춘다(읽는 사이 더해진 줄이 수를 어긋나게 하지 않게)
// ponytail: --since와 상관없이 파일 전부를 hc exec 출력 한 번으로 받는다(2026-11-23 기계마다 50~200KB, 사건 파일은 돌려 쓰지 않아 계속 큼).
// 출력이 잘리면 END 줄 수가 어긋나 그 기계를 통째로 빼고 종료 1 — 그렇게 되면 원격 sh에서 --since 이후 줄만 보내게 바꾼다
const stRemote = `d=${XDG_STATE_HOME:-$HOME/.local/state}/hc-lane; t=$(mktemp) || exit 1; trap 'rm -f "$t"' EXIT
for f in events.tsv merger-journal.tsv; do echo "== $f"; : > "$t" || exit 1
if [ -f "$d/$f" ]; then cat "$d/$f" > "$t" || exit 1; fi
awk 1 "$t" || exit 1; echo "END $f $(awk 'END{print NR}' "$t")"; done`

func statsCmd(a []string) int {
	e := &ev{ec: "stats", ed: evdir()}
	until := ""
	o := stOpt{loc: time.Local}
	for i := 0; i < len(a); i++ {
		switch a[i] {
		case "--all":
			e.all = true
		case "--on":
			v := val(a, i)
			if v == "" || strings.ContainsAny(v, "/ ") {
				dieArg("--on 기계 이름이 이상하다: %s", v)
			}
			e.ons = append(e.ons, v)
			i++
		case "--since":
			e.since = sinceArg(val(a, i))
			i++
		case "--until":
			until = sinceArg(val(a, i))
			i++
		case "--by":
			if val(a, i) != "project" {
				dieArg("--by 는 project 만 받는다: %s", val(a, i))
			}
			o.byProj = true
			i++
		case "--daily":
			n, err := strconv.Atoi(val(a, i))
			if err != nil || n < 1 || n > 90 {
				dieArg("--daily 는 1~90 일이다: %s", val(a, i))
			}
			o.daily = n
			i++
		default:
			unknownArg(a[i], "", "--all", "--on", "--since", "--until", "--by", "--daily")
		}
	}
	if until == "" {
		until = utcAt(time.Now().Unix()) // 관측 마감은 모으기 전에 고정(그 뒤 사건은 세지 않음)
	}
	if o.daily > 0 && e.since == "" {
		e.since = dailySince(o.daily, until, o.loc) // 위 표도 그 n일
	}
	e.pick()
	var bad []string
	got, want := 1, 1
	ev, jr, ok := statsLocal(e.ed)
	if !ok {
		bad = append(bad, "이 기계(사건·일지 파일 못 읽음)")
		got = 0
	}
	if e.pbad {
		bad = append(bad, "기계 목록(hc machine ls 실패)")
	}
	for _, m := range e.unk {
		want++
		bad = append(bad, m+"(연결 안 됨)")
	}
	for _, m := range e.ems {
		o, rc := rexec(m, "sh", "-c", stRemote)
		if rc == rcWindows { // sh 없는 기계(기계 OS 등록부 Windows — 레인 기록이 없다) — 대수에 넣지 않는다
			bad = append(bad, m+"(sh 없음 — 대수 밖)")
			continue
		}
		want++
		if rc != 0 {
			bad = append(bad, fmt.Sprintf("%s(hc exec 종료 %d)", m, rc))
			continue
		}
		mev, mjr, err := statsParse(o)
		if err != nil {
			bad = append(bad, m+"("+err.Error()+")")
			continue
		}
		got++
		ev, jr = append(ev, mev...), append(jr, mjr...)
	}
	line := fmt.Sprintf("수집: %d/%d대", got, want)
	if !e.all && len(e.ons) == 0 { // 기본 범위를 밝힌다 — 병합기가 다른 기계면 그 착지는 이 기계 파일에 없다(ht-merger-record-one)
		line += " · 이 기계만 — 다른 기계(병합기 기계 포함)의 착지는 --all"
	}
	if len(bad) > 0 {
		line += " · 수집 못 한 기계: " + strings.Join(bad, " ") + " — 그 기계 것은 하나도 세지 않았다"
	}
	fmt.Println(line)
	fmt.Print(statsReportOpt(ev, jr, e.since, until, o))
	if got < want || e.pbad {
		return 1
	}
	return 0
}

// statsLocal: 이 기계 두 파일(없으면 빈 것). 하나라도 못 읽으면 둘 다 버리고 false — 반쪽만 세지 않는다
func statsLocal(dir string) (ev, jr []string, ok bool) {
	ev, err := readLines(dir + "/events.tsv")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, false
	}
	jr, err = readLines(dir + "/merger-journal.tsv")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, false
	}
	return ev, jr, true
}

// statsParse: 원격 수집 출력 → 사건 줄·일지 줄. 두 파일의 「END <파일> <줄 수>」가 있고 받은 줄 수가 맞아야 한다(출력 상한에 잘린 것도 걸린다)
func statsParse(o string) (ev, jr []string, err error) {
	var cur *[]string
	name, done := "", 0
	for _, l := range strings.Split(strings.TrimSuffix(o, "\n"), "\n") {
		switch {
		case cur == nil && (l == "== events.tsv" || l == "== merger-journal.tsv"):
			name = l[3:]
			cur = &ev
			if name != "events.tsv" {
				cur = &jr
			}
		case cur != nil && strings.HasPrefix(l, "END "+name+" "):
			n, e := strconv.Atoi(strings.TrimPrefix(l, "END "+name+" "))
			if e != nil || n != len(*cur) {
				return nil, nil, fmt.Errorf("%s 줄 수가 맞지 않음 — 받음 %d, 그 기계 %s", name, len(*cur), strings.TrimPrefix(l, "END "+name+" "))
			}
			cur, done = nil, done+1
		case cur != nil:
			*cur = append(*cur, l)
		}
	}
	if done != 2 || cur != nil {
		return nil, nil, errors.New("수집 출력이 끝까지 오지 않음")
	}
	return ev, jr, nil
}

// stEv: 사건 한 줄(모자란 칸은 「-」). ops는 한 문이 운영으로 보는 사건(gate.go isOps 그대로), repo는 13칸(없으면 빈 값)
type stEv struct {
	t, term, lane, st, sha, msg, run, key string
	ops                                   bool
	repo                                  string
}

// stLand: 레인 하나의 착지(병합기 일지 「착지」 줄 하나, 또는 레인 직접 착지 보고 하나)
type stLand struct {
	at, subAt  int64
	run, why   string // 작업(실행 ID) · 그 작업을 모르는 까닭
	sub        string // 병합기: 제출 SHA(감사 대조) — 레인 직접이면 빈 값
	merger     bool
	group, key string // 착지 묶음 열쇠(후보 SHA·레인/sha) — 착지 수는 이것으로 한 번
	batch      int
	pre        bool   // 병합기 일지 까닭이 미리 검증 그대로 착지(mergerstate.PreVerified)
	preWhen    string // 그 가운데 제출 전·뒤(mergerstate.PreVerifiedWhen — 가름 없음은 빈 값)
}

func stT(s string) (int64, bool) {
	t, err := time.Parse("2006-01-02T15:04:05Z", s)
	return t.Unix(), err == nil
}

// stCut: 빈 칸·없는 칸은 -
func stCut(s string) string {
	if s != "" {
		return s
	}
	return "-"
}

// stDur: 「n · 중앙 · 상위 10%」(초 목록, 분으로)
func stDur(xs []int64) string {
	if len(xs) == 0 {
		return "n 0"
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
	return fmt.Sprintf("n %d · 중앙 %d분 · 상위 10%% %d분", len(xs), (stQ(xs, 0.5)+30)/60, (stQ(xs, 0.9)+30)/60)
}

// stQ: 정렬된 목록의 ⌈p·n⌉번째(빈 목록은 0)
func stQ(xs []int64, p float64) int64 {
	if len(xs) == 0 {
		return 0
	}
	k := int(float64(len(xs))*p + 0.999999)
	if k < 1 {
		k = 1
	}
	return xs[k-1]
}

// stUnk: 「 · 모름 n(까닭 a · 까닭 b)」 — 0인 까닭은 빼고, 모두 0이면 빈 글. 까닭은 주어진 차례대로
func stUnk(order []string, c map[string]int) string {
	n, parts := 0, []string{}
	for _, k := range order {
		if c[k] > 0 {
			n += c[k]
			parts = append(parts, fmt.Sprintf("%s %d", k, c[k]))
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" · 모름 %d(%s)", n, strings.Join(parts, " · "))
}

var stExit = regexp.MustCompile(`종료 ([0-9]+)`)

// stMergerMsg: 병합기 결과 사건 글(cmd/hc-merger result.go done — 「<까닭> — 제출 <sha8>, <제출 ID x|큐 x>…」)
var stMergerMsg = regexp.MustCompile(` — 제출 [0-9a-f]{8}, (제출 ID |큐 )`)

// stWhy: 돌려보낸 까닭 — 종료 코드(착지 스크립트 약속: 3 충돌 · 5 문서 겹침), 코드가 없으면 글 앞 30바이트
func stWhy(s string) string {
	m := stExit.FindStringSubmatch(s)
	switch {
	case m == nil:
		return stHead(s)
	case m[1] == "3":
		return "충돌(종료 3)"
	case m[1] == "5":
		return "문서 겹침(종료 5)"
	}
	return "종료 " + m[1]
}

func stHead(s string) string {
	r := []rune(s)
	if len(r) > 30 {
		r = r[:30]
	}
	return string(r)
}

// stRun: 병합기 검증 실행 하나(일지에서 착지 시작·끝이 같은 줄들)
type stRun struct {
	t0, t1 int64
	landed bool
}

// stRes: 한 기간의 재료(stCollect) — 기존 표·건강 절·프로젝트별·날짜별이 함께 쓴다
type stRes struct {
	since, until    string
	evs             []stEv            // 시각 순
	dones           map[string][]stEv // 작업 → 완료 사건(시각 순)
	lands           []stLand          // 착지 시각 순
	runs            map[string]*stRun // 병합기 검증 실행(착지 시작·끝)
	runUnk, already int
	whys            map[string]int
	whyOrder        []string
	bounce          map[string][]int64 // 작업 → 그 작업의 제출이 병합기에서 돌려보내진 시각
	requeued        map[string][]int64 // 작업 → 돌려보내졌다 같은 제출 ID로 다시 내 착지한 반송의 시각(requeue — 레인 몫 아님)
	landAt          map[string][]int64 // 작업 → 착지 시각(기간 밖 포함 — 한 번에 착지 구간 시작에만)
	mach, repo      map[string]string  // 작업 → 사건을 적은 기계 · 13칸 저장소(둘이면 stRepoTwo)
}

// stRepoTwo: 한 작업의 사건에 저장소가 둘 — 어림하지 않고 모름
const stRepoTwo = "\x00둘"

func (r *stRes) in(s string) bool { return s != "-" && s >= r.since && s < r.until }

// stCollect: 사건 줄·일지 줄 → 한 기간의 재료. since가 비면 처음부터, until 미만
func stCollect(evl, jrl []string, since, until string) *stRes {
	r := &stRes{since: since, until: until, dones: map[string][]stEv{}, runs: map[string]*stRun{}, whys: map[string]int{},
		bounce: map[string][]int64{}, requeued: map[string][]int64{}, landAt: map[string][]int64{}, mach: map[string]string{}, repo: map[string]string{}}
	in := r.in
	seen := map[string]bool{}
	for _, l := range evl {
		x := events.Cols(l)
		if x.N < 7 || seen[l] {
			continue
		}
		seen[l] = true
		term := x.Term[strings.LastIndex(x.Term, "/")+1:] // 원격 줄의 「<기계>/<t…>」도 터미널만
		r.evs = append(r.evs, stEv{x.Time, x.Machine + "/" + term, x.Lane, x.State, x.SHA, x.Msg, stCut(x.Run), stCut(x.Key), isOps(x), strings.Trim(x.Repo, "-")})
	}
	evs := r.evs
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].t < evs[j].t })
	subEv := map[string]stEv{}  // 제출 ID → 그 제출 사건
	hasSub := map[string]bool{} // 제출한 적 있는 작업
	dones := r.dones
	for _, x := range evs {
		if x.run != "-" {
			r.track(x)
		}
		switch x.st {
		case "제출":
			// 제출 ID가 없는 손 report 제출은 제출로 치지 않는다(그 실행의 직접 착지를 빼지 않게 — events.SubmitID)
			if id := (events.Event{State: x.st, Msg: x.msg, Key: x.key}).SubmitID(); id != "" {
				subEv[id] = x
				hasSub[x.run] = true
			}
		case "완료":
			dones[x.run] = append(dones[x.run], x)
		}
	}
	// 병합기 일지: 같은 큐·제출 ID·결과는 한 줄(jonce와 같은 열쇠 — 같은 파일을 두 번 받아도)
	var lands []stLand
	runs := r.runs
	runUnk, already, whys, whyOrder := 0, 0, r.whys, []string{}
	jseen := map[string]bool{}
	type stBn struct {
		run, id string
		at      int64
	}
	var bns []stBn
	landedID := map[string]bool{} // 착지한 제출 ID
	for _, l := range jrl {
		f := strings.Split(l, tab)
		// 착지·돌려보냄 밖의 바퀴 줄(묶음 실패·lease 바뀜·일시 실패·맨 앞 충돌·추측 기다림 — merger-journal-rounds)은 이 표에 넣지 않는다
		if len(f) < 12 || (f[9] != "착지" && f[9] != "돌려보냄") || jseen[f[1]+tab+f[3]+tab+f[9]] {
			continue
		}
		jseen[f[1]+tab+f[3]+tab+f[9]] = true
		if x, ok := subEv[f[3]]; ok && f[9] == "돌려보냄" && x.run != "-" { // 다시 손댄 비율 — 기간과 상관없이(착지 구간으로 거른다)
			bt, _ := stT(orDefault(strings.Trim(f[8], "-"), f[0]))
			bns = append(bns, stBn{x.run, f[3], bt})
		}
		if f[9] == "착지" {
			landedID[f[3]] = true
		}
		// 「제출이 이미 <기본> 에 있음」·「제출 내용이 이미 … 에 있음」(병합기 existing): 착지를 부르지 않고 정리만 — 기본 브랜치가 안 옮겨 갔다
		if f[9] == "착지" && strings.Contains(f[11], "이미 ") && strings.Contains(f[11], " 에 있음") {
			if lt := orDefault(strings.Trim(f[8], "-"), f[0]); in(lt) {
				already++
			}
			continue
		}
		if f[7] == "-" || f[8] == "-" {
			if (f[9] == "착지" || f[9] == "돌려보냄") && in(f[0]) {
				runUnk++
			}
		} else if in(f[7]) {
			k := f[7] + tab + f[8]
			if runs[k] == nil {
				t0, _ := stT(f[7])
				t1, _ := stT(f[8])
				runs[k] = &stRun{t0: t0, t1: t1}
			}
			if f[9] == "착지" {
				runs[k].landed = true
			} else if f[9] == "돌려보냄" {
				w := stWhy(f[11])
				if whys[w] == 0 {
					whyOrder = append(whyOrder, w)
				}
				whys[w]++
			}
		}
		if f[9] != "착지" {
			continue
		}
		lt := f[8]
		if lt == "-" {
			lt = f[0]
		}
		at, _ := stT(lt)
		if x, ok := subEv[f[3]]; ok && x.run != "-" {
			r.landAt[x.run] = append(r.landAt[x.run], at)
		}
		if !in(lt) {
			continue
		}
		sa, ok := stT(f[5])
		if !ok {
			sa = -1
		}
		b, _ := strconv.Atoi(f[6])
		ld := stLand{at: at, subAt: sa, merger: true, group: f[10], batch: b, why: "제출 사건 없음",
			pre: mergerstate.PreVerified(f[11]), preWhen: mergerstate.PreVerifiedWhen(f[11])}
		if x, ok := subEv[f[3]]; ok {
			ld.run, ld.sub, ld.why = x.run, x.sha, ""
			if x.run == "-" {
				ld.why = "작업 ID 없음"
			}
		}
		lands = append(lands, ld)
	}
	// 돌려보낸 그 제출 ID가 뒤에 그대로 착지 = hc-fill requeue로 다시 냄(거짓 실패·도구 탓 — 고친 제출은 새 ID). 레인 몫에서 뺀다
	for _, b := range bns {
		if landedID[b.id] {
			r.requeued[b.run] = append(r.requeued[b.run], b.at)
		} else {
			r.bounce[b.run] = append(r.bounce[b.run], b.at)
		}
	}
	// 레인 직접 착지: 제출한 적 없는 작업의 「착지」 보고. 병합기가 보낸 착지(「<까닭> — 제출 <sha8>, 제출 ID …|큐 …」 — 10칸은
	// 병합기 터미널 실행이라 hasSub에 안 걸린다)는 까닭과 상관없이 일지로 센다(감사 atoxryx-kxtet1 중간)
	for _, x := range evs {
		if x.st != "착지" || stMergerMsg.MatchString(x.msg) || (x.run != "-" && hasSub[x.run]) {
			continue
		}
		at, _ := stT(x.t)
		if x.run != "-" {
			r.landAt[x.run] = append(r.landAt[x.run], at)
		}
		if !in(x.t) {
			continue
		}
		ld := stLand{at: at, run: x.run, group: x.lane + "/" + x.sha, batch: 1}
		if x.run == "-" {
			ld.why = "작업 ID 없음"
		}
		lands = append(lands, ld)
	}
	sort.SliceStable(lands, func(i, j int) bool { return lands[i].at < lands[j].at })
	r.lands, r.runUnk, r.already, r.whyOrder = lands, runUnk, already, whyOrder
	return r
}

// track: 작업의 기계(처음 본 사건을 적은 기계)·저장소(13칸 — 다른 값이 둘 나오면 stRepoTwo)
func (r *stRes) track(x stEv) {
	if _, ok := r.mach[x.run]; !ok {
		r.mach[x.run], _, _ = strings.Cut(x.term, "/")
	}
	if x.repo == "" {
		return
	}
	if p, ok := r.repo[x.run]; !ok {
		r.repo[x.run] = x.repo
	} else if p != x.repo {
		r.repo[x.run] = stRepoTwo
	}
}
