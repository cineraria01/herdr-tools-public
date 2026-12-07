package main

// 상태 한 장의 기계 수치·지금 하는 일·NAS 사용량(2026-11-30 ht-web-board, docs/ops/web.md). 수치는 바퀴 기록(load.tsv — sysm.go)을 다시 쓰고,
// 지금 하는 일은 이번 hc ls(stateCollectF가 이미 부름)의 이름 붙은 에이전트 터미널 + 그 터미널마다 hc get 한 번(띄운 때·마지막 상태 바뀜 — 이 기계 코어에 묻는 것,
// 한 번에 수 ms), NAS는 이 기계가 보관 기계(손잡이 nas_retention_host)일 때만 hc-sweep이 쓴 nas-usage 한 장(원격은 안 읽는다)

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/knob"
	"herdr-tools/internal/mergerstate"
	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/workermac"
)

// stateMachine: 기계 한 줄(stateCollectF) — 연결·조정은 지금, 부하·쓴 자리·까닭은 바퀴 기록. nq(대기열 밖 기계)는 자리·레인 칸 없이 부하만
// (바퀴와 따로 sysTick이 2분마다 재니 바퀴 끝이 아니라 지금 기준 5분 안의 값). end는 마지막 바퀴 끝(초), lanes는 이번 hc ls로 센 레인 수(모름 nil)
func stateMachine(mc Machine, nq bool, recs map[string]loadRec, conn []string, connKnown bool, lanes *int, end int64, now time.Time) opsstate.Machine {
	m := mc.Name
	tags, steer := machAdjTags(m) // 병합 검증 전용 낱말도 그 안(status 조정 글과 한 표)
	switch {
	case m != LOCAL && !connKnown:
		x := opsstate.MachineUnknown(m, "연결 모름(hc machine ls 못 읽음)")
		x.Steer, x.SteerTags, x.NoQueue = steer, tags, nq
		return x
	case m != LOCAL && !has(conn, m):
		x := opsstate.MachineUnknown(m, "연결 안 됨")
		x.Steer, x.SteerTags, x.NoQueue = steer, tags, nq
		return x
	}
	x := opsstate.Machine{Name: m, Reach: "ok", Steer: steer, SteerTags: tags, NoQueue: nq}
	rec, ok := recs[m]
	if nq {
		if ok && rec.l.OK && rec.l.At+stateLoadFresh >= now.Unix() {
			x.Load1, x.Cores, x.LoadPerCore = ptrF(rec.l.L1), ptrI(rec.l.Cores), ptrF(rec.l.Per())
		}
		return x
	}
	if c, err := strconv.Atoi(mc.Cap); err == nil {
		x.Seats = ptrI(c)
	}
	if c, err := strconv.Atoi(mc.LCap); err == nil {
		x.LaneCap = ptrI(c)
	}
	x.Lanes = lanes
	if ok {
		x.Live, x.SkipWhy = ptrI(rec.used), rec.why
		x.Resting, x.Outside = ptrN(rec.rest), ptrN(rec.out) // 자리에 안 드는 것(쉬는 대기열 터미널·대기열 밖 에이전트)
		if rec.freeOK {
			x.Free = ptrI(rec.free) // advise의 빈 자리 — 그 바퀴 띄우기 판정(machRoom) 그대로
		}
		// 마지막 바퀴에 그 기계 부하를 못 읽었으면(loadEnd가 지난 값을 읽은 때와 함께 남긴다) 모름 — 지난 값을 지금 값으로 적지 않는다(감사 atozipa 낮음 2)
		// ponytail: 「그 바퀴」는 바퀴 끝 5분 안에 읽은 것 — 바퀴가 5분 넘게 걸리면 그 바퀴 값도 모름이 된다
		if rec.l.OK && rec.l.At+stateLoadFresh >= end {
			x.Load1, x.Cores, x.LoadPerCore, x.Verifies = ptrF(rec.l.L1), ptrI(rec.l.Cores), ptrF(rec.l.Per()), rec.l.verPtr()
			x.MergeVerifies = rec.l.gatesPtr()
		}
	}
	x.Sheet = stateSheet(m, now.Unix())
	return x
}

// mergeVerifier: 설정 「merger_verifiers <프로젝트> <기계,…>」(병합기 추측 검증 기계 — specverifiers.go)에 든 기계인가
func mergeVerifier(m string) bool {
	for _, f := range confRows("merger_verifiers") {
		if len(f) >= 3 && has(strings.Split(f[2], ","), m) {
			return true
		}
	}
	return false
}

// stateSys: 닿은 기계마다 수치(마지막으로 잰 값과 잰 때 — 묵은 정도는 measured_at으로 보인다)와 지금 하는 일
func stateSys(s *opsstate.State, recs map[string]loadRec, terms []hcjson.Terminal, termsOK bool, hc *opsstate.Source) {
	idx := map[string]int{}
	for i, m := range s.Machines {
		if m.Reach != "ok" {
			continue
		}
		idx[m.Name] = i
		x := &s.Machines[i].Sys
		if termsOK {
			x.Work = []opsstate.Work{}
		}
		r, ok := recs[m.Name]
		if !ok || !r.l.Sys.Got {
			x.SysWhy = "아직 안 잼(바퀴 기록 load.tsv에 수치 없음)"
			if m.NoQueue && r.why != "" { // 대기열 밖 기계 줄의 까닭 칸은 마지막 재기 시도의 못 잰 까닭(sysm.go loadNoQueueRows)
				x.SysWhy = r.why
			}
			continue
		}
		v := r.l.Sys
		at := time.Unix(v.At, 0)
		x.MeasuredAt, x.SweepAct = &at, v.Act
		x.UptimeS, x.MemTotal, x.MemFree, x.DiskTotal, x.DiskFree = ptrN64(v.Up), ptrN64(v.MemT), ptrN64(v.MemF), ptrN64(v.DiskT), ptrN64(v.DiskF)
		if v.CPU >= 0 {
			x.CPUPct = ptrF(v.CPU)
		}
	}
	if !termsOK {
		return
	}
	lanes := map[string]string{}
	for _, l := range s.Lanes {
		if l.Kind != kDone && !opsstate.Ended(l) { // 끝난 단계(착지·정리됨·끝남)는 지금 하는 일이 아니다(ht-board-fix)
			lanes[l.Name] = l.Stage
		}
	}
	live := map[string]bool{}
	for _, t := range terms {
		if t.State == "live" && t.Unknown == "" {
			live[t.Address] = true
		}
	}
	merges, mlanes, recJobs := mergeJobs(s.Merge, live, time.Now())
	type job struct {
		i    int
		addr string
		w    opsstate.Work
	}
	var js []job
	for _, t := range terms {
		if t.State != "live" || t.Unknown != "" {
			continue
		}
		m, _, remote := strings.Cut(t.Address, "/")
		if !remote {
			m = LOCAL
		}
		i, ok := idx[m]
		if !ok {
			continue
		}
		if w, ok := workOf(t, lanes, merges); ok {
			if w.Kind == "merge" && mlanes[t.Address] != "" { // 병합기 터미널 이름(spec-<아이디>)보다 그 묶음 레인
				w.Name = mlanes[t.Address]
			}
			js = append(js, job{i, t.Address, w})
		}
	}
	var wg sync.WaitGroup
	for k := range js {
		wg.Add(1)
		go func(j *job) {
			defer wg.Done()
			g, found, err := hcGet(j.addr)
			if err != nil || !found {
				return
			}
			if g.Created > 0 {
				c := time.UnixMilli(g.Created)
				j.w.Opened = &c
				if j.w.Kind == "lane" || j.w.Kind == "merge" { // 대기열·병합기가 띄운 터미널은 띄운 때가 곧 그 일을 시작한 때
					j.w.Since = &c
				}
			}
			if j.w.Kind == "agent" || j.w.Kind == "audit" { // 단계가 hc 상태 그대로인 줄 — 그 상태가 이어진 시간(지휘·사람 세션은 며칠씩 열려 있다)
				j.w.Since = statusSince(g.Raw["status_ms"])
			}
			// 같은 hc get의 인자에서 회사·모델·추론(statemodel.go)
			j.w.RunModel = termModel(g).Fill(j.w.RunModel)
			if vw := vwText(g.Labels["verify_wait"], time.Now()); vw != "" { // 검증 부하 관문 기다림(같은 hc get — 호출이 늘지 않는다)
				j.w.Stage += " · " + vw
			}
		}(&js[k])
	}
	wg.Wait()
	hc.Calls += len(js)
	for _, j := range js {
		s.Machines[j.i].Work = append(s.Machines[j.i].Work, j.w)
	}
	for _, j := range recJobs {
		if i, ok := idx[j.m]; ok {
			s.Machines[i].Work = append(s.Machines[i].Work, j.w)
		}
	}
	thr := float64(knobInt("web_cpu_warn_pct")) // 상황판 CPU 막대가 노래지는 문턱과 같은 하나(web.go webConf — index.html x.cL)
	for _, i := range idx {
		workRest(&s.Machines[i], thr, time.Now())
	}
}

// mergeJob: 병합기 기록에만 있는 병합 검증 한 줄과 그 기계
type mergeJob struct {
	m string
	w opsstate.Work
}

// mergeJobs: 병합기 기록이 기계마다 맡긴 검증 — 기다리는 대상(추측·몫·마무리·워커 착지 실행 — 그 기계)과 병합기 기계에서의 착지(land).
// 기다리는 주소가 이번 hc ls에 살아 있으면 그 터미널 줄로(merges 주소 → 단계, mlanes 주소 → 묶음 레인 — 띄운 때는 hc get으로), 아니면
// 기록만으로 한 줄(recs — 시작 = 기다린 나이 전). 병합기가 검증을 hc 터미널 밖에서 돌리거나 주소를 아직 못 찾았을 때 그 기계가 「쉬는 중」으로
// 보였다(2026-12-03 사용자 「쉬는중이라고 나오면서 90% 돌아가서 병합중이거나」). 레인은 착지 단계면 맨 앞, 아니면 지금 묶음(「+」)
func mergeJobs(ms []opsstate.MergeLine, live map[string]bool, now time.Time) (merges, mlanes map[string]string, recs []mergeJob) {
	merges, mlanes = map[string]string{}, map[string]string{}
	since := func(a *int) *time.Time {
		if a == nil {
			return nil
		}
		t := now.Add(-time.Duration(*a) * time.Second)
		return &t
	}
	for _, g := range ms {
		ln := cmp.Or(g.Landing, strings.Join(g.Members, "+"))
		stage := func(role string) string {
			return strings.TrimSuffix("병합 검증 · "+role, " · ") + " (" + g.Project + ")"
		}
		add := func(m, addr, role string, age *int) {
			switch {
			case addr != "" && live[addr]:
				merges[addr], mlanes[addr] = stage(role), ln
			case m != "" && m != "-":
				recs = append(recs, mergeJob{m, opsstate.Work{Name: cmp.Or(ln, "병합기 "+g.Project), Kind: "merge", Stage: stage(role), Since: since(age)}})
			}
		}
		for _, w := range g.Waits {
			add(w.Machine, w.Addr, w.Role, w.AgeS)
		}
		if g.Phase == mergerstate.Land { // 병합기 기계에서 착지(기다리는 대상 없음 — 그 기계가 검증·push)
			add(g.Host, "", "착지", g.PhaseAgeS)
		}
	}
	return merges, mlanes, recs
}

// workRest: 하는 일을 다 모은 뒤 한 기계 — (c) 그 기계가 센 병합기 검증 수(부하 조각 gates)가 아는 병합 검증 줄보다 많으면 남은 수를
// 「병합 검증 n개(대상 모름)」 한 줄로, (d) 그래도 아는 일이 0인데 그 기계 한 장의 판정이 검증 중·바쁨이면(ht-busy-sheet-users — 레인이 바로 돌리는
// 시험·렌더, 부하 넘음) 「<판정> — 하는 일 모름」(단계 = 판정 까닭), 아니면 CPU가 문턱(thr)을 넘고 그 값이 flexStale 안에 잰 것이면 「바쁨 — 하는 일
// 모름」(묵은 CPU로 지금 바쁘다고 적지 않는다 — S-4). 「쉬는 중」(빈 목록)은 아는 일이 0이고 바쁘지도 않을(또는 못 잰) 때만. hc ls를 못 읽었으면(null) 그대로 모름
func workRest(m *opsstate.Machine, thr float64, now time.Time) {
	if m.Work == nil {
		return
	}
	k := 0
	for _, w := range m.Work {
		if w.Kind == "merge" {
			k++
		}
	}
	if g := m.MergeVerifies; g != nil && *g > k {
		m.Work = append(m.Work, opsstate.Work{Name: fmt.Sprintf("병합 검증 %d개(대상 모름)", *g-k), Kind: "merge",
			Stage: "병합기 기록에 대상 없음 — 부하 조각이 센 병합기 검증 수"})
	}
	switch {
	case len(m.Work) > 0:
	case m.Sheet != nil && (m.Sheet.Level == opsstate.LvVerify || m.Sheet.Level == opsstate.LvHot):
		m.Work = append(m.Work, opsstate.Work{Name: m.Sheet.Level + " — 하는 일 모름", Kind: "busy", Stage: m.Sheet.Why})
	case m.CPUPct != nil && *m.CPUPct > thr && m.MeasuredAt != nil && now.Sub(*m.MeasuredAt) <= flexStale*time.Second:
		m.Work = append(m.Work, opsstate.Work{Name: "바쁨 — 하는 일 모름", Kind: "busy", Stage: fmt.Sprintf("CPU %.0f%%", *m.CPUPct)})
	}
}

// workOf: 살아 있는 터미널 하나가 지금 움직이는 「하는 일」인가 — 끝나지 않은 대기열 레인(lanes — 단계는 레인 표와 같은 글)·병합 검증(병합기
// 기록이 기다리는 주소 merges — 단계는 그 역할)·그 밖은 상태가 working·blocked인 에이전트만(감사 audit-…·루프·지휘·손 레인 — 끝남·쉼은 뺀다).
// 이름 없는 에이전트는 「<작업 폴더 이름> (<주소>)」(지휘 세션 등, ht-board-fix). 상태 없는 셸·env 터미널(HUD·프록시·지킴이가 띄운 도구)은 일이 아니다
// 이름은 일로 남은 것에만 짓는다 — 다른 기계 지휘의 이름은 그 기계에 묻는 길이라(coordRemote) 일 아닌 셸·HUD마다 묻지 않게(감사 atpc7w1 중간 2)
func workOf(t hcjson.Terminal, lanes, merges map[string]string) (opsstate.Work, bool) {
	w, ok := workKind(t, lanes, merges)
	w.Agent = workermac.AgentNorm(t.Agent) // hc ls의 agent 칸 — hc get이 실패해도 회사는 보이게
	if ok && t.Name == "" {
		w.Name = cmp.Or(coordRepoNames(t.Address), filepath.Base(t.Cwd)) + " (" + t.Address + ")"
	}
	return w, ok
}

// workKind: workOf의 판정(이름 짓기 전)
func workKind(t hcjson.Terminal, lanes, merges map[string]string) (opsstate.Work, bool) {
	w := opsstate.Work{Name: t.Name}
	named := t.Name != ""
	st, isLane := lanes[t.Name]
	mg, isMerge := merges[t.Address]
	switch {
	case isLane && named:
		w.Kind, w.Stage = "lane", st
	case isMerge:
		w.Kind, w.Stage = "merge", mg
	case t.Status != "working" && t.Status != "blocked":
		return w, false
	case strings.HasPrefix(t.Name, "audit-"):
		w.Kind, w.Stage = "audit", "감사 · "+statusKo(t.Status)
	default:
		w.Kind, w.Stage = "agent", statusKo(t.Status)
	}
	return w, true
}

// coordRepoNames <주소>: 이 기계 hc-lane 지휘 기록이 그 지휘가 다룬다고 적은 저장소 이름들(「,」 — coordrepo.<주소>에서 coord.<주소>의
// 지금 pid 줄만, cmd/hc-lane/coord.go coordRepos와 같은 규칙). 기록이 없으면 빈 값 — hc ls의 cwd는 띄운 글자 그대로라 지운 레인 작업
// 트리 이름으로 지휘를 불렀다(ht-smalls-1130). 다른 기계 터미널(<기계>/<ID>)은 그 기계의 기록(coordRemote — 제어 기계를 넘기면 지휘가
// 다른 기계에 있다, 재감사 운영 2-아)
func coordRepoNames(addr string) string {
	var cl, rl []string
	if m, id, ok := strings.Cut(addr, "/"); ok {
		cl, rl = coordRemote(m, id)
	} else {
		cl, rl = readLines(hcLaneDir()+"/coord."+ckeyOf(addr)), readLines(hcLaneDir()+"/coordrepo."+ckeyOf(addr))
	}
	var c []string
	if len(cl) > 0 {
		c = strings.Fields(cl[0])
	}
	if len(c) < 2 {
		return ""
	}
	var o []string
	for _, l := range rl {
		if p, r, ok := strings.Cut(l, "\t"); ok && p == c[1] && r != "" && !has(o, path.Base(r)) {
			o = append(o, path.Base(r))
		}
	}
	sort.Strings(o)
	return strings.Join(o, ",")
}

// coordRemoteSh: 그 기계 hc-lane 지휘 기록 전부(coord.*·coordrepo.*) — 파일마다 「== <이름>」 머리 줄 뒤 내용, 끝에 「== end」
const coordRemoteSh = `d=${XDG_STATE_HOME:-$HOME/.local/state}/hc-lane
for f in "$d"/coord.* "$d"/coordrepo.*; do [ -f "$f" ] && printf '== %s\n' "${f##*/}" && awk 1 "$f"; done; echo '== end'`

var coordRemoteMemo struct {
	sync.Mutex
	m map[string]coordRemoteEnt // 기계 → 그 기계 지휘 기록(파일 이름 → 줄들, 못 읽었으면 nil)
}

type coordRemoteEnt struct {
	at    time.Time
	files map[string][]string
}

// coordRemote <기계> <ID>: 다른 기계 지휘의 지휘 기록 줄들 — 그 기계 기록 전부를 hc exec 한 번(10초)에 읽어 1분 기억한다(기계마다 한 번, 못
// 읽음도 기억 — 감사 atpc7w1 중간 2). 못 읽으면 빈 값(이름은 띄운 폴더로)
func coordRemote(m, id string) (cl, rl []string) {
	mm := &coordRemoteMemo
	mm.Lock()
	defer mm.Unlock()
	e, ok := mm.m[m]
	if !ok || time.Since(e.at) >= time.Minute {
		e = coordRemoteEnt{at: time.Now()}
		out, rc := (Cmd{Name: "hc", Args: []string{"exec", "--timeout", "10", "--on", m, "--", "sh", "-c", coordRemoteSh}, Max: 15 * time.Second}).Run()
		if ls := lines(out); rc == 0 && len(ls) > 0 && ls[len(ls)-1] == "== end" {
			e.files = map[string][]string{}
			cur := ""
			for _, l := range ls[:len(ls)-1] {
				if n, ok := strings.CutPrefix(l, "== "); ok {
					cur = n
				} else if cur != "" {
					e.files[cur] = append(e.files[cur], l)
				}
			}
		}
		if mm.m == nil {
			mm.m = map[string]coordRemoteEnt{}
		}
		mm.m[m] = e
	}
	return e.files["coord."+ckeyOf(id)], e.files["coordrepo."+ckeyOf(id)]
}

// statusSince: hc get status_ms(마지막 상태 바뀜, 밀리초) — 없음·null·0·꼴 틀림은 모름(nil)
func statusSince(raw json.RawMessage) *time.Time {
	var ms float64
	if json.Unmarshal(raw, &ms) != nil || ms <= 0 {
		return nil
	}
	t := time.UnixMilli(int64(ms))
	return &t
}

func statusKo(s string) string {
	// idle·done은 턴 끝일 뿐 — 「쉼」은 쉼 한 문이 답했을 때만 쓴다(restdoor.go, ht-rest-one-door)
	if k, ok := map[string]string{"working": "작업 중", "idle": "턴 끝(idle)", "done": "턴 끝", "blocked": "막힘", "error": "오류"}[s]; ok {
		return k
	}
	return s
}

// ptrN64: 0 이상이면 그 값, 음수(모름)면 nil
func ptrN64(v int64) *int64 {
	if v < 0 {
		return nil
	}
	return &v
}

// knobAny: 다른 도구 손잡이의 지금 값(살아 있는 손잡이 > 설정 파일 > 기본) — 목록 손잡이는 첫 이름
func knobAny(k string) string {
	d, ok := knob.Find(k)
	if !ok {
		return ""
	}
	v := d.Default
	if e, ok := knobEntries()[k]; ok && e.Live(time.Now()) {
		v = e.Value
	} else if c, ok := knobFile()[k]; ok {
		v = c.Value
	}
	if d.List {
		v, _, _ = strings.Cut(v, ",")
	}
	return v
}

// nasUsagePath: hc-sweep NAS 정리(C)가 쓰는 사용량 한 장(cmd/hc-sweep/nasretention.go noteUsage와 같은 자리)
func nasUsagePath() string {
	st := os.Getenv("XDG_STATE_HOME")
	if st == "" {
		st = filepath.Join(HOME, ".local", "state")
	}
	return filepath.Join(st, "hc-sweep", "nas-usage")
}

// stateNAS: 이 기계가 보관 기계면 nas-usage를 읽는다. 아니면·못 읽으면 모름과 까닭
func stateNAS() opsstate.NAS {
	h := knobAny("nas_retention_host")
	switch {
	case h == "" || h == "-":
		return opsstate.NAS{Why: "NAS 정리 꺼짐(손잡이 nas_retention_host)"}
	case h != LOCAL:
		return opsstate.NAS{Why: "보관 기계 " + h + "에만 있음(원격으로 안 읽음)"}
	}
	b, err := os.ReadFile(nasUsagePath())
	if err != nil {
		return opsstate.NAS{Why: "사용량 기록 없음(" + nasUsagePath() + ") — NAS 정리가 아직 안 돎"}
	}
	return nasParse(string(b))
}

// nasParse: 「키<TAB>값」 줄(값 「-」·숫자 아님은 모름). at이 없으면 통째로 모름
func nasParse(body string) opsstate.NAS {
	var n opsstate.NAS
	ptr := map[string]**int64{"secs": &n.Secs, "total": &n.Total, "qa": &n.QA, "archive": &n.Archive, "media": &n.Media, "tools": &n.Tools,
		"other": &n.Other, "quota": &n.Quota, "units": &n.Units, "up": &n.Up, "up_bytes": &n.UpBytes, "deleted": &n.Deleted,
		"deleted_bytes": &n.DeletedBytes, "pending": &n.Pending, "pending_bytes": &n.PendingBytes}
	for _, l := range strings.Split(body, "\n") {
		k, v, _ := strings.Cut(l, "\t")
		x, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil || x < 0 {
			continue
		}
		if k == "at" && x > 0 {
			t := time.Unix(x, 0)
			n.At = &t
		} else if p, ok := ptr[k]; ok {
			*p = &x
		}
	}
	if n.At == nil {
		return opsstate.NAS{Why: "사용량 기록의 꼴이 틀림(at 없음)"}
	}
	return n
}
