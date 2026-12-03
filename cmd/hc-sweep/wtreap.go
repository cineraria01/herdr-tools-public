package main

// 레인 작업 트리 거두기(ht-wt-owner-reap, 2026-12-03 사용자 「주인 참조로 거두기 (추천)」 — docs/hc-sweep/wt-reap.md). 끝나는 길(착지 정리·
// 주차·반송·옮김)마다의 정리는 그대로 두고, 이 단계가 마지막 그물이다: 바퀴마다 <저장소><접미사>/* 작업 트리를 「지금 주인이 있나」로 판정한다
// (Kubernetes 주인 참조 거두기처럼 끝난 길이 아니라 주인으로). 주인 판정은 wtOwner 한 곳, 거둘 조건은 wtJudge 한 곳.
// 모름은 주인 있음이다 — hc·원격·지켜 둠·대기열 가운데 하나라도 못 읽으면 그 바퀴는 아무것도 거두지 않는다.
// 지우는 길은 하나: 주인 없음 + 깨끗함 + HEAD가 원격에 듦 + 손잡이 나이 넘김 → git worktree remove(강제 없음) → 지역 가지 -d
// (같은 변경이 다른 sha로 든 cherry 판정일 때만 -D). 손잡이 sweep_wt_reap(off·watch·on, 기본 off), 나이 sweep_wt_reap_age(분)

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/landing"
)

// wtAgeScript: 작업 트리 맨 위($PWD)의 마지막 git 활동(HEAD·index·logs/HEAD)과 맨 위 폴더가 $1분 안에 바뀌었으면 종료 1, 아니면 0, 모름 2 —
// hc-lane gc의 나이(gcAgeScript)와 같은 기준. status보다 먼저 본다(status가 index를 다시 쓰면 묵은 폴더가 새것으로 보인다)
const wtAgeScript = `g=$(git rev-parse --absolute-git-dir) || exit 2
for f in "$g/HEAD" "$g/index" "$g/logs/HEAD" .; do
  [ -e "$f" ] || continue
  o=$(find "$f" -prune -mmin -"$1") || exit 2
  [ -z "$o" ] || exit 1
done
exit 0`

// wtRootsScript: 집($PWD) 아래 한두 단계의 <저장소><접미사>($1) 폴더 가운데 곁에 메인 저장소(<저장소>/.git 폴더)가 있는 것 — 메인 저장소의
// 실제 경로 줄마다(NAS 보관 findRepos와 같은 깊이). 링크 폴더는 건너뛴다
const wtRootsScript = `s=$1
for d in */*"$s" */*/*"$s"; do
  [ -d "$d" ] && [ ! -L "$d" ] || continue
  m=${d%"$s"}
  [ -d "$m/.git" ] || continue
  (cd "$m" && pwd -P) || exit 2
done
exit 0`

var reapKeyRe = regexp.MustCompile(`[^A-Za-z0-9_.:/-]`)

// wtEnv: 한 바퀴의 입력(시험이 바꾼다)
type wtEnv struct {
	mode, suffix, home, keepFile, queueFile, machine string
	age                                              time.Duration
	report                                           func(msg, key string) bool // 못 거둠 알림(on에서만)
	dry                                              bool                       // --dry-run: 말만 — closed.log도 안 쓴다
	qaRepos                                          map[string]bool            // 작업 트리 .qa를 NAS로 보관할 저장소 이름(wtQARepos — 없으면 .qa는 못 거둠)
}

// wtTree: 레인 작업 트리 하나(git worktree list의 한 줄 — 메인 저장소·맨 위·가지·HEAD)
type wtTree struct {
	repo, top, branch, head string
	names                   []string // 레인 이름 후보: 폴더 이름·가지·가지 설정 branch.<가지>.hcLane
	dirty                   string   // 지우면 안 되는 것(변경·멈춘 git 작업·.qa) — 빈 값이면 깨끗
	qa                      []string // 보관 뒤 거둘 .qa 바로 아래 폴더들(wtQA — 깨끗해도 이것이 있으면 A가 옮긴 뒤에 거둔다)
}

// wtRepo: 저장소 하나의 원격 — 기본 가지와 이 바퀴에 읽은 참조(이름 → sha)
type wtRepo struct {
	base string
	refs map[string]string
}

// wtWorld: 저장소 밖 주인 — 지켜 둠 목록(⑤)과 대기열의 끝나지 않은 레인(③ — 대기열이 있는 지휘 기계만, 없으면 nil)
type wtWorld struct {
	keep, open map[string]bool
}

// wtReapRun: 쓸기 바퀴의 한 단계(디스크·건강 점검처럼 따로 — 실패해도 다른 단계를 막지 않는다). dry면 watch처럼 지우지 않는다
func wtReapRun(dry bool, r runner, kv map[string]string) {
	e, why := wtEnvOf(r, kv)
	if e.mode == "off" {
		return
	}
	if why != "" {
		fmt.Println("작업 트리 거두기 건너뜀: " + why)
		return
	}
	if dry && e.mode == "on" {
		e.mode = "watch"
	}
	e.dry = dry
	for _, l := range wtReap(e, r) {
		fmt.Println(l)
	}
}

// fillQueue: 이 기계 hc-fill 대기열 파일(hc-lane gc gcQueueEnded와 같은 자리)
func fillQueue() string {
	d := os.Getenv("HC_FILL_DATA")
	if d == "" {
		d = filepath.Join(home, ".local", "share", "hc-fill")
	}
	return filepath.Join(d, "queue.tsv")
}

// wtReap: 한 바퀴 — 찍을 줄들. 판정을 다 모은 뒤 모름이 하나라도 있으면 아무것도 거두지 않는다. 끝에 요약 한 줄(본 저장소·나이 넘은 작업 트리·
// 주인 있음 수 — ht-wt-reap-silent: 아무것도 안 보는 상태와 볼 것이 없는 상태·주인이 다 쥔 상태를 가른다)
func wtReap(e wtEnv, r runner) []string {
	acts, out, nRepo, nTree, why := wtJudgeAll(e, r)
	if why != "" {
		return []string{"작업 트리 거두기: 이번 바퀴 거두지 않음 — " + why + "(모름은 주인 있음)"}
	}
	owned := len(out)
	for _, a := range acts {
		switch {
		case a.why != "":
			out = append(out, wtUnreaped(e, a.t, a.why)...)
		case len(a.t.qa) > 0: // 셋째 갈래 — A(hc-sweep --nas)가 .qa를 옮긴 다음 바퀴에 거둔다
			if l := wtQALater(e, a.t, a.how); l != "" {
				out = append(out, l)
			}
		default:
			if l := wtReapOne(e, a.t, a.how, r); l != "" {
				out = append(out, l)
			}
		}
	}
	return append(out, fmt.Sprintf("작업 트리 거두기: 본 저장소 %d · 나이 넘은 작업 트리 %d · 주인 있음 %d", nRepo, nTree, owned))
}

// wtJudgeAll: 한 바퀴의 판정만(거두기와 A의 작업 트리 후보가 같은 것을 쓴다) — 주인 없는 것의 판정, 주인 있는 것의 「남김」 줄, 본 저장소·나이 넘은
// 작업 트리 수. 모름이 하나라도 있으면 까닭(그 바퀴는 아무것도 안 함)
func wtJudgeAll(e wtEnv, r runner) (acts []wtAct, owned []string, nRepo, nTree int, stop string) {
	repos, why := wtRepos(e, r)
	if why != "" {
		return nil, nil, 0, 0, why
	}
	var trees []wtTree
	for _, repo := range repos {
		ts, why := wtTrees(repo, e, r)
		if why != "" {
			return nil, nil, 0, 0, why
		}
		trees = append(trees, ts...)
	}
	if len(trees) == 0 { // 나이를 넘긴 작업 트리가 없으면 hc·원격을 부르지 않는다
		return nil, nil, len(repos), 0, ""
	}
	fail := func(why string) ([]wtAct, []string, int, int, string) { return nil, nil, 0, 0, why }
	w, why := wtWorldOf(e)
	if why != "" {
		return fail(why)
	}
	if res := r(2*time.Minute, nil, "hc", "ls", "--json"); res.err != nil || res.rc != 0 { // ① 쓰는 터미널을 모름
		return fail("hc ls 실패")
	}
	rm := map[string]*wtRepo{}
	for _, t := range trees {
		if rm[t.repo] != nil {
			continue
		}
		x, why := wtRemote(t.repo, trees, r)
		if why != "" {
			return fail(t.repo + " " + why)
		}
		rm[t.repo] = x
	}
	for _, t := range trees { // 판정을 다 모은 뒤에만 기록·알림·거두기(뒤에서 모름이 나오면 그 바퀴는 아무것도 안 함)
		owner, how, why := wtJudge(t, rm[t.repo], w, r)
		switch {
		case why != "" && how == "?":
			return fail(t.top + " " + why)
		case owner == "": // 거둘 것(how) 또는 못 거둠(why — 변경 있음·커밋이 원격에 없음·임대만 남음, 사람 결정)
			acts = append(acts, wtAct{t, how, why})
		default: // 화면에만(터미널 쓸기의 「남김:」 줄처럼) — 주인이 쥔 까닭이 보이게
			owned = append(owned, "작업 트리 남김(주인 있음): "+t.top+" — "+owner)
		}
	}
	return acts, owned, len(repos), len(trees), ""
}

// wtRepos: 집 아래 <저장소><접미사> 폴더가 있는 메인 저장소들(실제 경로, 중복 없이)
func wtRepos(e wtEnv, r runner) ([]string, string) {
	res := hcExec(r, e.home, 60, "sh", "-c", wtRootsScript, "hc-sweep", e.suffix)
	if res.err != nil || res.rc != 0 {
		return nil, "저장소를 찾지 못함(" + rcWhy(res) + ")"
	}
	var o []string
	for _, l := range strings.Split(strings.TrimSpace(res.out), "\n") {
		if filepath.IsAbs(l) && !slices.Contains(o, l) {
			o = append(o, l)
		}
	}
	return o, ""
}

// wtTrees: 메인 저장소 repo의 등록된 작업 트리 가운데 <repo><접미사>/<이름> 바로 아래 것(잠김·없는 폴더·bare 제외)과 그 로컬 사실.
// 나이 문턱 안의 것은 빼고 돌려준다(판정하지 않음). 하나라도 모르면 까닭
func wtTrees(repo string, e wtEnv, r runner) ([]wtTree, string) {
	res := hcGit(r, repo, 30, "worktree", "list", "--porcelain")
	if res.err != nil || res.rc != 0 {
		return nil, repo + " git worktree list 실패"
	}
	root := repo + e.suffix
	var o []wtTree
	for _, blk := range strings.Split(strings.TrimSpace(res.out), "\n\n") {
		t, skip := wtTree{repo: repo}, false
		for _, l := range strings.Split(blk, "\n") {
			switch {
			case strings.HasPrefix(l, "worktree "):
				t.top = strings.TrimPrefix(l, "worktree ")
			case strings.HasPrefix(l, "HEAD "):
				t.head = strings.TrimPrefix(l, "HEAD ")
			case strings.HasPrefix(l, "branch "):
				t.branch = strings.TrimPrefix(l, "branch refs/heads/")
			case l == "bare", strings.HasPrefix(l, "locked"), strings.HasPrefix(l, "prunable"):
				skip = true // 잠근 것은 사람이 지킨 것, 폴더가 없는 것은 git worktree prune 몫
			}
		}
		if skip || filepath.Dir(t.top) != root || !sha40.MatchString(t.head) {
			continue
		}
		young, why := wtLocal(&t, e, r)
		if why != "" {
			return nil, t.top + " " + why
		}
		if !young {
			o = append(o, t)
		}
	}
	return o, ""
}

// wtLocal: 작업 트리의 로컬 사실 — 나이(문턱 안이면 young, 나머지는 안 봄), 레인 이름 후보, 지우면 안 되는 것(멈춘 git 작업·.qa·변경). 모르면 까닭
func wtLocal(t *wtTree, e wtEnv, r runner) (young bool, why string) {
	mins := strconv.Itoa(max(1, int(e.age/time.Minute)))
	switch res := hcExec(r, t.top, 60, "sh", "-c", wtAgeScript, "hc-sweep", mins); {
	case res.err == nil && res.rc == 1:
		return true, ""
	case res.err != nil || res.rc != 0:
		return false, "나이를 모름"
	}
	return false, wtFacts(t, e, r)
}

// wtFacts: 나이를 넘긴 작업 트리의 레인 이름 후보와 지우면 안 되는 것. 모르면 까닭
func wtFacts(t *wtTree, e wtEnv, r runner) string {
	t.names = []string{filepath.Base(t.top)}
	if t.branch != "" {
		t.names = append(t.names, t.branch)
		switch c := hcGit(r, t.top, 20, "config", "--get", "branch."+t.branch+".hcLane"); {
		case c.err == nil && c.rc == 0:
			t.names = append(t.names, strings.TrimSpace(c.out))
		case c.err != nil || c.rc != 1:
			return "가지 설정 branch." + t.branch + ".hcLane을 모름"
		}
	}
	t.names = slices.Compact(slices.Sorted(slices.Values(t.names)))
	res := hcExec(r, t.top, 60, "sh", "-c", keepScript) // 멈춘 git 작업·.qa 보관물(분리 작업 트리 정리와 같은 검사)
	switch out := strings.TrimSpace(res.out); {
	case res.err != nil || res.rc != 0 || out == "" || strings.Contains(out, "\n"):
		return "멈춘 git 작업·보관물을 모름"
	case out == "보관물 .qa 있음": // 셋째 갈래 판정(wtqa.go) — 보관할 수 있는 꼴이면 t.qa, .qa 밖 변경은 아래 status가 본다
		if why := wtQA(t, e, r); why != "" || t.dirty != "" {
			return why
		}
	case out != "없음":
		t.dirty = out
		return ""
	}
	st := hcGit(r, t.top, 60, "--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all")
	if st.err != nil || st.rc != 0 {
		return "git status 실패"
	}
	n := 0 // -z: 이름을 따옴표로 싸지 않는다(한글 .qa 파일 이름도 「?? .qa/」로 보인다)
	for _, l := range strings.Split(strings.TrimSuffix(st.out, "\x00"), "\x00") {
		if l != "" && !(len(t.qa) > 0 && strings.HasPrefix(l, "?? .qa/")) {
			n++
		}
	}
	if n > 0 {
		t.dirty = fmt.Sprintf("커밋 안 된 변경·새 파일 %d개", n)
	}
	return ""
}

// wtWorldOf: 지켜 둠(⑤ ~/.claude-tasks/keep — hc-sweep keepList와 같은 꼴)·대기열(③ — 끝 칸이 착지·반송끝·되돌려줌·끝남이 아닌 줄의 레인,
// hc-lane gc gcQueueEnded와 같은 규칙. 파일이 없는 기계는 대기열 주인 없음 — 지휘 기계에만 있다). 못 읽으면 까닭
func wtWorldOf(e wtEnv) (wtWorld, string) {
	w := wtWorld{keep: map[string]bool{}}
	if b, err := os.ReadFile(e.keepFile); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				w.keep[l] = true
			}
		}
	} else if !os.IsNotExist(err) {
		return w, "지켜 둠 목록을 못 읽음"
	}
	b, err := os.ReadFile(e.queueFile)
	if os.IsNotExist(err) {
		return w, ""
	} else if err != nil {
		return w, "대기열을 못 읽음"
	}
	w.open = map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Split(l, "\t"); len(f) > 1 && f[0] != "" {
			end := ""
			if len(f) > 18 {
				end = f[18]
			}
			if !slices.Contains([]string{"착지", "반송끝", "되돌려줌", "끝남"}, end) {
				w.open[f[0]] = true
			}
		}
	}
	return w, ""
}

// wtRemote: 메인 저장소 repo의 원격 — 기본 가지(gitx.DefaultBase와 같은 규칙: origin/HEAD, 없으면 main)를 받아 오고(fetch) 주인·착지 참조를
// ls-remote 한 번으로. 원격이 없는 저장소는 거둘 것이 없다(커밋이 원격에 들 수 없다 — 기본 가지 빈 값). 모르면 까닭
func wtRemote(repo string, trees []wtTree, r runner) (*wtRepo, string) {
	switch u := hcGit(r, repo, 20, "remote", "get-url", "origin"); {
	case u.err == nil && u.rc == 2:
		return &wtRepo{}, ""
	case u.err != nil || u.rc != 0:
		return nil, "원격을 모름(git remote get-url)"
	}
	x := &wtRepo{base: "main"}
	if s := hcGit(r, repo, 20, "for-each-ref", "--format=%(symref)", "refs/remotes/origin/HEAD"); s.err != nil || s.rc != 0 {
		return nil, "기본 가지를 모름"
	} else if b := strings.TrimPrefix(strings.TrimSpace(s.out), "refs/remotes/origin/"); b != "" {
		x.base = b
	}
	pats := []string{"refs/heads/" + x.base, "refs/merge-queue/*", "refs/merge-parked/*"}
	for _, t := range trees {
		if t.repo != repo {
			continue
		}
		for _, n := range t.names {
			pats = append(pats, "refs/heads/"+n, "refs/heads/lane/"+n, "refs/hc-lanes/"+n, "refs/park/"+n, "refs/hc-landed/"+n+"/*")
		}
	}
	ls := hcGit(r, repo, 60, append([]string{"ls-remote", "--exit-code", "origin"}, pats...)...)
	switch {
	case ls.err == nil && ls.rc == 2 && ls.out == "":
		x.refs = map[string]string{}
	case ls.err != nil || ls.rc != 0 || !strings.HasSuffix(ls.out, "\n"):
		return nil, "원격을 못 읽음(git ls-remote)"
	default:
		refs, ok := landing.Parse(ls.out) // 줄마다 「<sha>\t<참조>」 — 잘린 줄·같은 이름 두 번은 모름
		if !ok {
			return nil, "원격 참조 꼴이 틀림(git ls-remote)"
		}
		x.refs = map[string]string{}
		for _, rf := range refs {
			x.refs[rf.Name] = rf.SHA
		}
	}
	want := x.refs["refs/heads/"+x.base]
	if want == "" {
		return nil, "원격 기본 가지 " + x.base + "가 없음"
	}
	// 받아 온 원격 추적 가지가 방금 읽은 원격과 같을 때만 그것으로 판정한다(cherry·조상 판정이 옛 값을 보지 않게)
	if f := hcGit(r, repo, 120, "fetch", "-q", "origin", x.base); f.err != nil || f.rc != 0 {
		return nil, "git fetch 실패"
	}
	if v := hcGit(r, repo, 20, "rev-parse", "-q", "--verify", "refs/remotes/origin/"+x.base); v.err != nil || v.rc != 0 || strings.TrimSpace(v.out) != want {
		return nil, "받아 온 origin/" + x.base + "가 원격과 다름(그사이 바뀜)"
	}
	return x, ""
}

// wtOwner: 작업 트리 t의 주인 — 하나라도 있으면 까닭 한 줄, 없으면 "". 판정은 이 한 곳(설계 「주인 다섯」):
// ⑤ 지켜 둠 ③ 대기열의 끝나지 않은 줄 ② 원격 임대 refs/hc-lanes/<레인> ④ 병합 줄 제출 refs/merge-queue/<초>-<레인>·병합기 주차 refs/merge-parked/<초>-<레인>
// ① 그 경로나 그 아래를 cwd(띄운 폴더·지금 폴더)로 쓰는 살아 있는 터미널(dirInUse — 모름도 주인). 레인 이름은 폴더·가지·hcLane 셋 다 본다.
// 주차 가지 refs/park/<레인>은 주인이 아니다(ht-wt-reap-silent — 리눅스 워커 실물 다섯이 이것으로 줄 0): 원격에 둔 일의 주인이지 이 작업 트리의 주인이 아니다.
// 이어 띄우기(--resume)는 그 참조에서 새 작업 트리를 만들고 hc-lane clean은 「주차됨」으로 지운다 — 커밋이 원격에 든 것(wtInRemote 「park」)으로 본다.
// 임대는 맨 끝에 본다 — leaseOnly면 다른 주인 없이 임대만 있다(끝나는 길의 정리가 빠지면 임대도 남는다: 감사 atpg1jd 중간 1, wtJudge가 사람에게 올린다)
func wtOwner(t wtTree, x *wtRepo, w wtWorld, r runner) (owner string, leaseOnly bool) {
	for _, n := range t.names {
		switch {
		case w.keep[n]:
			return "지켜 둠(~/.claude-tasks/keep " + n + ")", false
		case w.open[n]:
			return "대기열에 끝나지 않은 줄 " + n, false
		}
		for rf := range x.refs {
			for _, pre := range []string{"refs/merge-queue/", "refs/merge-parked/"} {
				if q, ok := strings.CutPrefix(rf, pre); ok && landing.LaneOf(q) == n {
					return "병합 줄 " + rf, false
				}
			}
		}
	}
	if o := dirInUse(t.top, "", r); o != "" {
		return o, false
	}
	for _, n := range t.names {
		if x.refs["refs/hc-lanes/"+n] != "" {
			return "원격 레인 임대 refs/hc-lanes/" + n, true
		}
	}
	return "", false
}

// wtJudge: 거둘 조건 한 곳. (주인, 들어간 방법, 못 거둠 까닭). 주인이 있으면 주인만. 주인 없고 깨끗하고 원격에 들었으면 방법(base·cherry·lane),
// 아니면 못 거둠 까닭. 모름이면 방법 「?」와 까닭. 주인이 임대뿐이고 깨끗하고 HEAD가 기본 가지에 들었으면(base·cherry) 지우지 않고 못 거둠
// 「임대만 남음」으로 사람에게 — 끝난 실행의 임대인지, 죽어서 다시 띄우기를 기다리는 레인인지 이 기계는 가르지 못한다(대기열이 없다)
func wtJudge(t wtTree, x *wtRepo, w wtWorld, r runner) (owner, how, why string) {
	if x.base == "" {
		return "원격 없는 저장소", "", ""
	}
	o, lease := wtOwner(t, x, w, r)
	if o != "" && (!lease || t.dirty != "" || len(t.qa) > 0) { // 임대 + 보관할 .qa도 임대가 주인(.qa가 변경으로 치이던 때 그대로 — 감사 atpgdhr 중간 1)
		return o, "", ""
	}
	if lease {
		switch how, known := wtInRemote(t, x, r); {
		case !known:
			return "", "?", "원격에 들었는지 모름"
		case how == "base" || how == "cherry":
			return "", "", "임대만 남음 — " + o + "(끝난 실행?), HEAD는 기본 가지에 듦(" + how + ")"
		}
		return o, "", ""
	}
	if t.dirty != "" {
		return "", "", "주인 없는 작업 트리 — 변경 있음(" + t.dirty + ")"
	}
	how, known := wtInRemote(t, x, r)
	switch {
	case !known:
		return "", "?", "원격에 들었는지 모름"
	case how == "":
		return "", "", "주인 없는 작업 트리 — 커밋이 원격에 없음(" + t.head[:12] + ")"
	}
	return "", how, ""
}

// wtInRemote: HEAD가 원격에 들었나(설계 「원격에 든 커밋」) — sha가 원격 기본 가지에 들면 「base」, 같은 변경이 다른 sha로 기본 가지에
// 들었으면(git cherry 줄이 모두 「-」 — 지휘가 cherry-pick으로 옮김·다른 기계에서 rebase해 착지) 「cherry」, 레인 가지(<레인>·lane/<레인>)·
// 착지 표식 refs/hc-landed/<레인>/<초>에 들면 「lane」, 주차 가지 refs/park/<레인>에 들면 「park」, 아니면 "". 조회 실패는 모름
func wtInRemote(t wtTree, x *wtRepo, r runner) (how string, known bool) {
	anc := func(tip string) (bool, bool) {
		res := hcGit(r, t.top, 30, "merge-base", "--is-ancestor", t.head, tip)
		return res.err == nil && res.rc == 0, res.err == nil && (res.rc == 0 || res.rc == 1)
	}
	if in, ok := anc("refs/remotes/origin/" + x.base); !ok {
		return "", false
	} else if in {
		return "base", true
	}
	// 기본 가지에 같은 변경이 들었나를 레인 가지보다 먼저 — 레인 가지에 같은 sha가 있어도 기본 가지에 cherry로 들었으면 지역 가지는 -D여야 지워진다
	c := hcGit(r, t.top, 60, "cherry", "refs/remotes/origin/"+x.base, t.head)
	if c.err != nil || c.rc != 0 {
		return "", false
	}
	if ls := strings.Split(strings.TrimSpace(c.out), "\n"); ls[0] != "" && !slices.ContainsFunc(ls, func(l string) bool { return !strings.HasPrefix(l, "- ") }) {
		return "cherry", true
	}
	for _, rf := range slices.Sorted(maps.Keys(x.refs)) { // 차례를 고정 — 레인 가지와 주차 가지가 함께 맞으면 늘 같은 판정(가지 지우기 -d·-D가 갈린다)
		sha, kind := x.refs[rf], ""
		for _, n := range t.names {
			switch {
			case kind != "":
			case rf == "refs/park/"+n:
				kind = "park"
			case rf == "refs/heads/"+n || rf == "refs/heads/lane/"+n || strings.HasPrefix(rf, "refs/hc-landed/"+n+"/"):
				kind = "lane"
			}
		}
		if kind == "" {
			continue
		}
		if sha == t.head {
			return kind, true
		}
		if c := hcGit(r, t.top, 20, "cat-file", "-e", sha+"^{commit}"); c.err != nil || c.rc != 0 {
			continue // 그 커밋이 이 클론에 없음 — 그 참조로는 판정하지 않는다(아래 cherry가 본다)
		}
		if in, ok := anc(sha); !ok {
			return "", false
		} else if in {
			return kind, true
		}
	}
	return "", true
}

// wtReapOne: 거둘 것 하나 — watch면 기록·출력만(같은 작업 트리·HEAD에 하루 한 번 — 아니면 빈 글), on이면 지우기 직전 다시 보고(쓰는 터미널·쥔 프로세스·HEAD·깨끗함) git worktree remove
// (강제 없음) → 지역 가지(그 HEAD 그대로일 때만): base·lane이면 -d, cherry면 -D. 원격 가지는 건드리지 않는다
func wtReapOne(e wtEnv, t wtTree, how string, r runner) string {
	what := t.top + " (" + dash(t.branch) + " " + t.head[:12] + ", 원격에 듦: " + how + ")"
	if e.mode != "on" {
		if !wtNote(e, t, "작업 트리 거둘 것(봄)", what) {
			return ""
		}
		return "작업 트리 거둘 것(봄): " + what
	}
	keep := func(why string) string { // 보류·실패 줄도 같은 작업 트리·HEAD에 하루 한 번(감사 atpgaua 낮음 4 — 오래 머무는 터미널이 5분마다 같은 줄)
		msg := "작업 트리 거두기 보류: " + t.top + " (" + t.head[:12] + ") — " + why
		if !wtNote(e, t, "작업 트리 거두기 보류", msg) {
			return ""
		}
		return msg
	}
	if why := dirInUse(t.top, "", r); why != "" {
		return keep(why)
	}
	if why, _ := folderHolders(t.top, map[string]bool{strconv.Itoa(os.Getpid()): true}, r, 2*time.Second); why != "" {
		return keep(why)
	}
	if h := hcGit(r, t.top, 20, "rev-parse", "-q", "--verify", "HEAD^{commit}"); h.err != nil || h.rc != 0 || strings.TrimSpace(h.out) != t.head {
		return keep("그사이 HEAD가 바뀜")
	}
	if rm := hcGit(r, t.repo, 60, "worktree", "remove", t.top); rm.err != nil || rm.rc != 0 { // 그사이 변경이 생겼으면 git이 거절한다
		msg := "작업 트리 거두기 실패: " + t.top + " (" + t.head[:12] + ") — " + rcWhy(rm)
		if !wtNote(e, t, "작업 트리 거두기 실패", msg) { // 같은 작업 트리·HEAD에 하루 한 번(바퀴마다 쌓이지 않게)
			return ""
		}
		return msg
	}
	br := ""
	if t.branch != "" {
		flag := "-d"
		if how == "cherry" || how == "park" {
			flag = "-D" // -d가 「병합 안 됨」으로 거절한다 — cherry는 같은 변경이 다른 sha로 기본 가지에(줄이 모두 「-」일 때만), park는 원격 주차 가지가
		} // 그 커밋을 쥠(hc-lane clean 「주차됨」과 같다 — 지역 가지를 지워야 같은 이름 --resume이 뜬다)
		switch v := hcGit(r, t.repo, 20, "rev-parse", "-q", "--verify", "refs/heads/"+t.branch); {
		case v.err != nil || v.rc != 0 || strings.TrimSpace(v.out) != t.head:
			br = " · 가지 " + t.branch + " 남김(그사이 바뀌었거나 모름)"
		default:
			if d := hcGit(r, t.repo, 20, "branch", flag, "--", t.branch); d.err != nil || d.rc != 0 {
				br = " · 가지 " + t.branch + " 남김(git branch " + flag + " 거절: " + rcWhy(d) + ")"
			} else {
				br = " · 가지 " + t.branch + " 지움(" + flag + ")"
			}
		}
	}
	record("-", filepath.Base(t.top), "작업 트리 거둠(주인 없음)", t.top, "-", what+br)
	return "작업 트리 거둠(주인 없음): " + what + br
}

// wtUnreaped: 못 거둠 — 지우지 않는다. watch면 기록·출력만, on이면 그 기계 대표 지휘에 한 번: 알림이 나간 뒤에만 closed.log에 「작업 트리 못 거둠」
// 줄을 적고, 같은 작업 트리·HEAD 줄이 있으면 다시 알리지 않는다(실패하면 다음 바퀴에 같은 키로 다시 — hc-lane report --key도 거른다).
// 화면·로그 줄은 같은 작업 트리·HEAD에 하루 한 번(봄 기록·알림 보냄 기록이 그날 처음일 때만 — 바퀴마다 찍으면 자가 점검이 「되풀이」로 올린다)
func wtUnreaped(e wtEnv, t wtTree, why string) []string {
	what := t.top + " (" + dash(t.branch) + " " + t.head[:12] + ") — " + why
	if e.mode != "on" {
		if !wtNote(e, t, "작업 트리 못 거둠(봄)", what) {
			return nil
		}
		return []string{"작업 트리 못 거둠(봄): " + what}
	}
	if wtSeen(t, "작업 트리 못 거둠", "") {
		if wtSeen(t, "작업 트리 못 거둠", today()) || !wtNote(e, t, "작업 트리 못 거둠(알림 보냄)", what) {
			return nil
		}
		return []string{"작업 트리 못 거둠(알림 보냄): " + what}
	}
	key := reapKeyRe.ReplaceAllString("hc-wt-unreaped:"+e.machine+":"+filepath.Base(t.repo)+":"+filepath.Base(t.top)+":"+t.head[:12], "_")
	msg := e.machine + " " + what + " — 사람이 본다(지우지 않음)"
	if e.report == nil || !e.report(msg, key) {
		return []string{"작업 트리 못 거둠: " + what, "작업 트리 못 거둠 알림 실패(hc-lane report) — 다음 바퀴에 같은 키로 다시"}
	}
	wtNote(e, t, "작업 트리 못 거둠", what)
	return []string{"작업 트리 못 거둠: " + what}
}

// wtSeen: closed.log에 같은 까닭·작업 트리·HEAD 줄이 있나 — day(「2006-01-02」, record의 이 기계 시각)가 있으면 그날 줄만
func wtSeen(t wtTree, why, day string) bool {
	b, err := os.ReadFile(filepath.Join(tasksDir, "closed.log"))
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if x := strings.Split(l, "\t"); len(x) > 6 && strings.HasPrefix(x[0], day) && x[3] == why && x[4] == t.top && strings.Contains(x[6], t.head[:12]) {
			return true
		}
	}
	return false
}

// wtNote: closed.log에 그날 같은 줄이 없을 때만 한 줄 — 적었으면(그날 처음) true, 화면·로그 줄도 그때만 찍는다(하루 한 번, HEAD가 바뀌면 다시).
// --dry-run은 쓰지 않고 늘 true(말만 — ego 쓸기와 같은 관례)
func wtNote(e wtEnv, t wtTree, why, what string) bool {
	if wtSeen(t, why, today()) {
		return false
	}
	if !e.dry {
		record("-", filepath.Base(t.top), why, t.top, "-", what)
	}
	return true
}

// today: record 시각 칸의 날짜 머리(이 기계 시각)
func today() string { return time.Now().Format("2006-01-02") }
