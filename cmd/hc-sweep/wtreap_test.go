package main

// ht-wt-owner-reap(2026-12-03): 레인 작업 트리를 「지금 주인이 있나」로 거두기 — 설계의 시험 꼴(옮긴 레인 옛 자리 거둠 · 변경 있음은 안 거둠+알림
// 한 번 · 살아 있는 터미널 cwd 아래 · 임대·대기열 줄·병합 줄·주차 가지 · 원격 못 읽음 → 0개)과 watch·off·cherry 판정·같은 이름 다시 띄우기.
// 모두 임시 저장소·임시 bare 원격·가짜 hc(withLs — hc exec는 진짜 git·sh, lsof는 이 프로세스 cwd만)

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/knob"
)

type wtFix struct {
	t                  *testing.T
	G, H, R, B, Q, K   string
	reports, reportKey []string
}

// wtSetup: 집 H 아래 메인 저장소 H/work/repo(원격 G/remote.git, main 한 커밋)
func wtSetup(t *testing.T) *wtFix { return wtSetupAt(t, "work/repo") }

// wtSetupAt: 집 H 아래 rel 자리의 메인 저장소(실물 꼴 work/app/<저장소>)
func wtSetupAt(t *testing.T, rel string) *wtFix {
	G, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &wtFix{t: t, G: G, H: G + "/home", R: G + "/home/" + rel, B: G + "/remote.git", Q: G + "/queue.tsv", K: G + "/keep"}
	saved := tasksDir
	tasksDir = G + "/tasks"
	t.Cleanup(func() { tasksDir = saved })
	j2Git(t, G, "init", "-q", "--bare", "-b", "main", f.B)
	j2Git(t, G, "init", "-q", "-b", "main", f.R)
	j2Git(t, f.R, "commit", "-q", "--allow-empty", "-m", "base")
	j2Git(t, f.R, "remote", "add", "origin", f.B)
	j2Git(t, f.R, "push", "-q", "origin", "main")
	j2Git(t, f.R, "fetch", "-q", "origin")
	return f
}

// lane: 레인 작업 트리 repo.wt/<n>(origin/main에서 가지 n) + 커밋 하나, 나이는 하루 전으로
func (f *wtFix) lane(n string) string {
	W := f.R + ".wt/" + n
	j2Git(f.t, f.R, "worktree", "add", "-q", "-b", n, W, "origin/main")
	os.WriteFile(W+"/"+n+".txt", []byte(n+"\n"), 0o644)
	j2Git(f.t, W, "add", n+".txt")
	j2Git(f.t, W, "commit", "-q", "-m", n)
	f.old(W)
	return W
}

// old: 작업 트리의 마지막 바뀜(HEAD·index·logs/HEAD·맨 위 폴더)을 하루 전으로
func (f *wtFix) old(W string) {
	g := j2Git(f.t, W, "rev-parse", "--absolute-git-dir")
	day := time.Now().Add(-24 * time.Hour)
	for _, p := range []string{g + "/HEAD", g + "/index", g + "/logs/HEAD", W} {
		os.Chtimes(p, day, day)
	}
}

// land: 레인 커밋을 원격 main에 — cherry면 cherry-pick(다른 sha, 다른 기계에서 옮겨 착지), 아니면 그 sha 그대로
func (f *wtFix) land(W string, cherry bool) {
	if !cherry {
		j2Git(f.t, W, "push", "-q", "origin", "HEAD:main")
		return
	}
	C := f.G + "/other"
	j2Git(f.t, f.G, "clone", "-q", f.B, C)
	j2Git(f.t, C, "commit", "-q", "--allow-empty", "-m", "남의 착지")
	j2Git(f.t, C, "fetch", "-q", f.R, j2Git(f.t, W, "rev-parse", "HEAD"))
	j2Git(f.t, C, "cherry-pick", "FETCH_HEAD")
	j2Git(f.t, C, "push", "-q", "origin", "main")
}

func (f *wtFix) env(mode string) wtEnv {
	return wtEnv{mode: mode, suffix: ".wt", home: f.H, keepFile: f.K, queueFile: f.Q, machine: "m1", age: 60 * time.Minute,
		report: func(msg, key string) bool {
			f.reports, f.reportKey = append(f.reports, msg), append(f.reportKey, key)
			return true
		}}
}

// runner: hc ls는 ls(빈 글이면 terminals 없음), lsof는 이 프로세스만(아무도 안 쥠)
func (f *wtFix) runner(ls string) runner {
	if ls == "" {
		ls = noTerms
	}
	base := withLs(ls)
	return func(d time.Duration, env []string, name string, args ...string) result {
		if name == lsofPath() {
			return result{out: "p" + strconv.Itoa(os.Getpid()) + "\ncsweep\nfcwd\nn/\n"}
		}
		return base(d, env, name, args...)
	}
}

func (f *wtFix) reap(mode, ls string) string {
	return strings.Join(wtReap(f.env(mode), f.runner(ls)), "\n")
}

func wtBranch(t *testing.T, R, b string) bool {
	return j2Git(t, R, "branch", "--list", b) != ""
}

// 옮긴 레인의 옛 자리(주인 없음·깨끗·커밋이 원격 main에 그 sha로) → 거둠, 지역 가지 -d. 새것(나이 문턱 안)은 판정도 안 함
func TestWtReapLandedSha(t *testing.T) {
	f := wtSetup(t)
	W := f.lane("moved")
	f.land(W, false)
	Y := f.lane("young")
	f.land(Y, false)
	os.Chtimes(Y, time.Now(), time.Now())
	out := f.reap("on", "")
	if isDir(W) || wtBranch(t, f.R, "moved") || !strings.Contains(out, "작업 트리 거둠(주인 없음): "+W) || !strings.Contains(out, "지움(-d)") {
		t.Fatalf("옛 자리를 안 거둠:\n%s", out)
	}
	if !isDir(Y) || strings.Contains(out, Y) {
		t.Fatalf("새 작업 트리를 판정함:\n%s", out)
	}
	if b, _ := os.ReadFile(tasksDir + "/closed.log"); !strings.Contains(string(b), "작업 트리 거둠(주인 없음)\t"+W) {
		t.Fatalf("closed.log 기록 없음:\n%s", b)
	}
}

// 같은 변경이 다른 sha로 든 옛 자리(지휘 cherry-pick·다른 기계 착지) → 거둠, 지역 가지는 -D(cherry가 모두 「-」일 때만)
func TestWtReapCherry(t *testing.T) {
	f := wtSetup(t)
	W := f.lane("picked")
	f.land(W, true)
	out := f.reap("on", "")
	if isDir(W) || wtBranch(t, f.R, "picked") || !strings.Contains(out, "원격에 듦: cherry") || !strings.Contains(out, "지움(-D)") {
		t.Fatalf("cherry 옛 자리를 안 거둠:\n%s", out)
	}
	// 대조: 원격에 없는 커밋 하나를 더하면 cherry에 「+」 — 못 거둠(알림)
	f2 := wtSetup(t)
	W2 := f2.lane("picked")
	f2.land(W2, true)
	os.WriteFile(W2+"/more.txt", []byte("x\n"), 0o644)
	j2Git(t, W2, "add", "more.txt")
	j2Git(t, W2, "commit", "-q", "-m", "more")
	f2.old(W2)
	out = f2.reap("on", "")
	if !isDir(W2) || !wtBranch(t, f2.R, "picked") || !strings.Contains(out, "커밋이 원격에 없음") || len(f2.reports) != 1 {
		t.Fatalf("원격에 없는 커밋인데 거둠·알림 없음(%d):\n%s", len(f2.reports), out)
	}
}

// 같은데 변경 있음 → 안 거둠 + 알림 한 번(다음 바퀴엔 다시 안 알림)
func TestWtReapDirtyAlertOnce(t *testing.T) {
	f := wtSetup(t)
	W := f.lane("dirty")
	f.land(W, false)
	os.WriteFile(W+"/new.txt", []byte("x\n"), 0o644)
	f.old(W)
	out := f.reap("on", "")
	if !isDir(W) || !strings.Contains(out, "변경 있음") || len(f.reports) != 1 || !strings.HasPrefix(f.reportKey[0], "hc-wt-unreaped:m1:repo:dirty:") {
		t.Fatalf("변경 있는 작업 트리: 남김·알림 한 번이 아님(%v):\n%s", f.reportKey, out)
	}
	out = f.reap("on", "") // 같은 날 두 번째 바퀴 — 알림도 줄도 없다(줄은 하루 한 번, ht-defect-decide)
	if !isDir(W) || len(f.reports) != 1 || strings.Contains(out, "못 거둠") {
		t.Fatalf("두 번째 바퀴에 또 알림(%d)이나 줄:\n%s", len(f.reports), out)
	}
	// 알림이 실패하면 기록하지 않고 다음 바퀴에 다시
	g := wtSetup(t)
	V := g.lane("dirty")
	os.WriteFile(V+"/new.txt", []byte("x\n"), 0o644)
	g.old(V)
	e := g.env("on")
	e.report = func(string, string) bool { return false }
	if out := strings.Join(wtReap(e, g.runner("")), "\n"); !strings.Contains(out, "알림 실패") {
		t.Fatalf("알림 실패를 안 찍음:\n%s", out)
	}
	if g.reap("on", ""); len(g.reports) != 1 {
		t.Fatalf("실패 뒤 다음 바퀴에 다시 알리지 않음(%d)", len(g.reports))
	}
}

// 살아 있는 터미널의 cwd가 그 아래(띄운 폴더·지금 폴더)면 주인 — 안 거둠. hc ls 실패면 그 바퀴 0개
func TestWtReapLiveTerminal(t *testing.T) {
	f := wtSetup(t)
	W := f.lane("busy")
	f.land(W, false)
	os.MkdirAll(W+"/sub", 0o755)
	f.old(W)
	for _, ls := range []string{
		`{"terminals":[{"address":"t1","state":"live","cwd":"` + W + `/sub"}]}`,
		`{"terminals":[{"address":"t1","state":"live","cwd":"/elsewhere","now":"` + W + `"}]}`,
	} {
		if out := f.reap("on", ls); !isDir(W) || strings.Contains(out, "거둠") {
			t.Fatalf("살아 있는 터미널 아래를 거둠(%s):\n%s", ls, out)
		}
	}
	fail := func(d time.Duration, env []string, name string, args ...string) result {
		if name == "hc" && len(args) > 0 && args[0] == "ls" {
			return result{rc: 1, errs: "코어 없음"}
		}
		return f.runner("")(d, env, name, args...)
	}
	if out := strings.Join(wtReap(f.env("on"), fail), "\n"); !isDir(W) || !strings.Contains(out, "hc ls 실패") {
		t.Fatalf("hc ls 실패인데 거둠:\n%s", out)
	}
}

// 대기열 줄·병합 줄·병합 주차·지켜 둠이 각각 있으면 주인 — 안 거둠(임대에 같은 꼴을 더해도). 원격을 못 읽으면 그 바퀴 0개.
// 주차 가지 refs/park/<레인>은 주인이 아니다(ht-wt-reap-silent — TestWtReapParkedRealShape)
func TestWtReapOwners(t *testing.T) {
	lease := func(W string) { j2Git(t, W, "push", "-q", "origin", "HEAD:refs/hc-lanes/own") }
	cases := []struct {
		name string
		set  func(f *wtFix, W string)
	}{
		{"병합 줄", func(f *wtFix, W string) { j2Git(t, W, "push", "-q", "origin", "HEAD:refs/merge-queue/1764700000-own") }},
		{"병합 주차", func(f *wtFix, W string) { j2Git(t, W, "push", "-q", "origin", "HEAD:refs/merge-parked/1764700000-own") }},
		{"대기열", func(f *wtFix, W string) { os.WriteFile(f.Q, []byte("own\tp\tb\t-\t-\tup\tm1\tt1\t-\t0\n"), 0o644) }},
		{"지켜 둠", func(f *wtFix, W string) { os.WriteFile(f.K, []byte("own\n"), 0o644) }},
		{"임대+대기열", func(f *wtFix, W string) {
			lease(W)
			os.WriteFile(f.Q, []byte("own\tp\tb\t-\t-\tup\tm1\tt1\t-\t0\n"), 0o644)
		}},
	}
	for _, c := range cases {
		f := wtSetup(t)
		W := f.lane("own")
		f.land(W, false)
		c.set(f, W)
		f.old(W)
		if out := f.reap("on", ""); !isDir(W) || strings.Contains(out, "거둠") || len(f.reports) != 0 || !strings.Contains(out, "작업 트리 남김(주인 있음): "+W+" — ") {
			t.Fatalf("%s: 주인이 있는데 거둠·알림, 또는 남김 줄 없음:\n%s", c.name, out)
		}
	}
	// 대조: 끝난 대기열 줄(19칸 착지)은 주인이 아니다
	f := wtSetup(t)
	W := f.lane("own")
	f.land(W, false)
	os.WriteFile(f.Q, []byte("own\tp\tb\t-\t-\tup\tm1\tt1\t-\t0\t-\t-\tnormal\t-\t-\t-\tid\t-\t착지\t0\tabc\n"), 0o644)
	if out := f.reap("on", ""); isDir(W) {
		t.Fatalf("끝난 대기열 줄을 주인으로 봄:\n%s", out)
	}
	// 원격을 못 읽음 → 아무것도 안 거둠(알림도 없음)
	g := wtSetup(t)
	V := g.lane("own")
	g.land(V, false)
	j2Git(t, g.R, "remote", "set-url", "origin", g.G+"/없음.git")
	if out := g.reap("on", ""); !isDir(V) || !strings.Contains(out, "이번 바퀴 거두지 않음") || len(g.reports) != 0 {
		t.Fatalf("원격을 못 읽는데 거둠:\n%s", out)
	}
	// 지켜 둠 파일을 못 읽음(폴더) → 0개
	h := wtSetup(t)
	U := h.lane("own")
	h.land(U, false)
	os.MkdirAll(h.K, 0o755)
	if out := h.reap("on", ""); !isDir(U) || !strings.Contains(out, "지켜 둠 목록을 못 읽음") {
		t.Fatalf("지켜 둠을 못 읽는데 거둠:\n%s", out)
	}
}

// watch는 아무것도 지우지 않고 거둘 것·못 거둠을 기록(같은 줄은 한 번)·출력만, off는 판정도 안 함(아무 명령도 안 부름)
func TestWtReapWatchOff(t *testing.T) {
	f := wtSetup(t)
	W := f.lane("moved")
	f.land(W, false)
	D := f.lane("dirty")
	os.WriteFile(D+"/x.txt", []byte("x\n"), 0o644)
	f.old(D)
	for i := 0; i < 2; i++ { // 봄 줄은 같은 작업 트리·HEAD에 하루 한 번 — 둘째 바퀴는 줄 없음(ht-defect-decide)
		out := f.reap("watch", "")
		saw := strings.Contains(out, "작업 트리 거둘 것(봄): "+W) && strings.Contains(out, "작업 트리 못 거둠(봄): "+D)
		quiet := !strings.Contains(out, "(봄)")
		if !isDir(W) || !wtBranch(t, f.R, "moved") || i == 0 && !saw || i == 1 && !quiet || len(f.reports) != 0 {
			t.Fatalf("watch가 지웠거나 %d번째 바퀴 줄이 틀림:\n%s", i+1, out)
		}
	}
	b, _ := os.ReadFile(tasksDir + "/closed.log")
	if n := strings.Count(string(b), "작업 트리 거둘 것(봄)\t"+W); n != 1 {
		t.Fatalf("봄 기록 %d줄(한 줄이어야):\n%s", n, b)
	}
	called := false
	never := func(time.Duration, []string, string, ...string) result { called = true; return result{rc: 1} }
	saved := binDir
	binDir = t.TempDir() // 설정 도구 없음
	t.Cleanup(func() { binDir = saved })
	wtReapRun(false, never, map[string]string{})
	wtReapRun(false, never, map[string]string{"sweep_wt_reap": "off"})
	if called {
		t.Fatal("off(기본)인데 판정함")
	}
}

// 감사 atpg1jd 중간 1: 끝나는 길의 정리가 빠지면 임대도 남는다. 다른 주인 없이 임대만 있고 HEAD가 기본 가지에 들었으면(base·cherry)
// 지우지 않고 「임대만 남음」으로 봄 기록·켬 알림(한 번). 기본 가지에 안 들었으면 임대는 그대로 주인(조용히), 살아 있는 터미널이 있으면 그것이 주인
func TestWtReapLeaseOnly(t *testing.T) {
	for _, c := range []struct {
		name   string
		cherry bool
		hcLane string
	}{{"base", false, ""}, {"cherry", true, ""}, {"hcLane 이름", true, "own-reland"}} {
		f := wtSetup(t)
		W := f.lane("own")
		ln := "own"
		if c.hcLane != "" {
			ln = c.hcLane
			j2Git(t, W, "config", "branch.own.hcLane", ln)
		}
		j2Git(t, W, "push", "-q", "origin", "HEAD:refs/hc-lanes/"+ln)
		f.land(W, c.cherry)
		f.old(W)
		if out := f.reap("watch", ""); !isDir(W) || !strings.Contains(out, "작업 트리 못 거둠(봄): "+W) || !strings.Contains(out, "임대만 남음 — 원격 레인 임대 refs/hc-lanes/"+ln) {
			t.Fatalf("%s: 봄에 임대만 남음이 안 나옴:\n%s", c.name, out)
		}
		for i := 0; i < 2; i++ {
			if out := f.reap("on", ""); !isDir(W) || len(f.reports) != 1 || !strings.Contains(f.reports[0], "임대만 남음") {
				t.Fatalf("%s: 켬에서 지웠거나 알림이 한 번이 아님(%d):\n%s", c.name, len(f.reports), out)
			}
		}
	}
	// 임대 + 기본 가지에 안 듦(레인이 아직 일하는 중일 수 있음) → 주인(알림 없이 화면에 남김 한 줄)
	own := func(W, who string) string {
		return "작업 트리 남김(주인 있음): " + W + " — " + who + "\n작업 트리 거두기: 본 저장소 1 · 나이 넘은 작업 트리 1 · 주인 있음 1"
	}
	f := wtSetup(t)
	W := f.lane("own")
	j2Git(t, W, "push", "-q", "origin", "HEAD:refs/hc-lanes/own")
	f.old(W)
	if out := f.reap("on", ""); !isDir(W) || out != own(W, "원격 레인 임대 refs/hc-lanes/own") || len(f.reports) != 0 {
		t.Fatalf("착지 안 된 임대 레인을 올림:\n%s", out)
	}
	// 임대 + 착지 + 살아 있는 터미널 → 터미널이 주인
	g := wtSetup(t)
	V := g.lane("own")
	j2Git(t, V, "push", "-q", "origin", "HEAD:refs/hc-lanes/own")
	g.land(V, false)
	g.old(V)
	if out := g.reap("on", `{"terminals":[{"address":"t1","state":"live","cwd":"`+V+`"}]}`); !isDir(V) || strings.Contains(out, "임대만 남음") || !strings.Contains(out, "작업 트리 남김(주인 있음): "+V) || len(g.reports) != 0 {
		t.Fatalf("살아 있는 터미널이 있는데 임대만 남음으로 올림:\n%s", out)
	}
}

// 감사 atpg1jd 중간 2: 「모름은 주인」 갈래마다 — 그 조회 하나가 실패하면 이번 바퀴 거두지 않음 한 줄, 폴더 그대로, 알림 0
func TestWtReapUnknownStops(t *testing.T) {
	failOn := func(match string, res result) func(f *wtFix) runner {
		return func(f *wtFix) runner {
			base := f.runner("")
			return func(d time.Duration, env []string, name string, args ...string) result {
				if strings.Contains(strings.Join(args, " "), match) {
					return res
				}
				return base(d, env, name, args...)
			}
		}
	}
	other := result{out: strings.Repeat("ab", 20) + "\n"}
	for _, c := range []struct {
		name string
		r    func(f *wtFix) runner
	}{
		{"merge-base 128", failOn("merge-base --is-ancestor", result{rc: 128})},
		{"cherry 128", failOn("-- git cherry ", result{rc: 128})},
		{"fetch 뒤 origin/main 다름", failOn("rev-parse -q --verify refs/remotes/origin/main", other)},
		{"fetch 실패", failOn("-- git fetch ", result{rc: 128})},
		{"나이 모름", failOn("find \"$f\" -prune", result{rc: 2})},
		{"멈춘 git 작업 모름", failOn("rebase-merge rebase-apply", result{rc: 2})},
		{"status 실패", failOn("--no-optional-locks status", result{rc: 128})},
		{"hcLane 설정 모름", failOn("config --get branch.", result{rc: 128})},
		{"worktree list 실패", failOn("worktree list --porcelain", result{rc: 128})},
		{"저장소 찾기 실패", failOn("pwd -P", result{rc: 2})},
	} {
		f := wtSetup(t)
		W := f.lane("moved")
		f.land(W, true)
		D := f.lane("dirty")
		os.WriteFile(D+"/x.txt", []byte("x\n"), 0o644)
		f.old(D)
		out := strings.Join(wtReap(f.env("on"), c.r(f)), "\n")
		if !isDir(W) || !isDir(D) || len(f.reports) != 0 || !strings.Contains(out, "이번 바퀴 거두지 않음") || strings.Count(out, "\n") != 0 {
			t.Fatalf("%s: 모르는데 거둠·알림(%d):\n%s", c.name, len(f.reports), out)
		}
	}
}

// 감사 atpg1jd 낮음 1·2·3: --dry-run은 closed.log를 안 씀 · 모두 나이 문턱 안이면 hc·원격을 안 부름 · 지우기 실패 기록은 한 번
func TestWtReapDryYoungFailOnce(t *testing.T) {
	f := wtSetup(t)
	W := f.lane("moved")
	f.land(W, false)
	e := f.env("watch")
	e.dry = true
	if out := strings.Join(wtReap(e, f.runner("")), "\n"); !strings.Contains(out, "거둘 것(봄)") || lexists(tasksDir+"/closed.log") {
		t.Fatalf("dry-run이 closed.log를 씀:\n%s", out)
	}
	g := wtSetup(t)
	Y := g.lane("young")
	os.Chtimes(Y, time.Now(), time.Now())
	called := ""
	spy := func(d time.Duration, env []string, name string, args ...string) result {
		if a := strings.Join(args, " "); name == "hc" && (args[0] == "ls" || strings.Contains(a, "ls-remote") || strings.Contains(a, "git fetch")) {
			called += a + "\n"
		}
		return g.runner("")(d, env, name, args...)
	}
	if out := wtReap(g.env("on"), spy); len(out) != 1 || !strings.Contains(out[0], "나이 넘은 작업 트리 0") || called != "" {
		t.Fatalf("모두 새것인데 hc·원격을 부름:\n%s\n%v", called, out)
	}
	h := wtSetup(t)
	V := h.lane("stuck")
	h.land(V, false)
	failRm := func(d time.Duration, env []string, name string, args ...string) result {
		if strings.Contains(strings.Join(args, " "), "worktree remove") {
			return result{rc: 1, errs: "fatal: 하위 모듈"}
		}
		return h.runner("")(d, env, name, args...)
	}
	for i := 0; i < 3; i++ { // 줄도 하루 한 번(감사 atpgaua 낮음 4) — 첫 바퀴만
		if out := strings.Join(wtReap(h.env("on"), failRm), "\n"); strings.Contains(out, "작업 트리 거두기 실패") != (i == 0) || !isDir(V) {
			t.Fatalf("%d번째 바퀴 지우기 실패 줄이 틀림:\n%s", i+1, out)
		}
	}
	if b, _ := os.ReadFile(tasksDir + "/closed.log"); strings.Count(string(b), "작업 트리 거두기 실패\t") != 1 {
		t.Fatalf("지우기 실패 기록이 한 줄이 아님:\n%s", b)
	}
}

// 커밋이 원격 레인 가지 lane/<레인>에만 들었으면(기본 가지엔 아직 없음) 작업 트리는 거두되 지역 가지는 -d가 거절해 남는다(-D는 cherry 때만)
func TestWtReapLaneBranchOnly(t *testing.T) {
	f := wtSetup(t)
	W := f.lane("pushed")
	j2Git(t, W, "push", "-q", "origin", "HEAD:refs/heads/lane/pushed")
	f.old(W)
	out := f.reap("on", "")
	if isDir(W) || !wtBranch(t, f.R, "pushed") || !strings.Contains(out, "원격에 듦: lane") || !strings.Contains(out, "가지 pushed 남김(git branch -d 거절") {
		t.Fatalf("레인 가지에만 든 옛 자리:\n%s", out)
	}
}

// ht-wt-reap-silent(2026-12-03 리눅스 워커 실물 — watch인데 줄 0): 리눅스 집 아래 work/app/<저장소>.wt/<이름>, 끝나는 길의 clean이 빠져 원격 주차 가지
// refs/park/<이름>이 그 HEAD 그대로 남은 옛 자리. 주차 가지는 원격에 둔 일의 주인이지 이 작업 트리의 주인이 아니다(이어 띄우기는 그 참조에서 새 작업
// 트리를, hc-lane clean은 「주차됨」으로 지운다) — 커밋이 원격에 든 것(park)으로 본다. 손잡이는 개인 설정 knobs.tsv(저장 파일·원격 참조 없는 워커)
func TestWtReapParkedRealShape(t *testing.T) {
	oh := home
	t.Cleanup(func() { home = oh })
	home = t.TempDir()
	cd := t.TempDir()
	t.Setenv("HERDR_TOOLS_CONFIG", cd)
	if err := os.WriteFile(cd+"/"+knob.ConfName, []byte("sweep_wt_reap\twatch\t# 봄\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m := knobVal(knobVals(time.Now()), "sweep_wt_reap"); m != "watch" {
		t.Fatalf("설정 knobs.tsv의 손잡이를 못 읽음: %q", m)
	}
	f := wtSetupAt(t, "work/app/proj")
	parked := func(n string) string {
		W := f.lane(n)
		j2Git(t, W, "push", "-q", "origin", "HEAD:refs/park/"+n)
		return W
	}
	S := parked("moved-cherry") // 다른 기계로 옮겨 착지(cherry) — 깨끗
	f.land(S, true)
	P := parked("kept-qa") // .qa 보관물
	os.MkdirAll(P+"/.qa", 0o755)
	os.WriteFile(P+"/.qa/note.txt", []byte("x\n"), 0o644)
	f.old(P)
	C := parked("parked-only") // 착지 안 됨 — 커밋은 주차 가지에만
	out := f.reap("watch", "")
	for _, want := range []string{
		"작업 트리 거둘 것(봄): " + S + " (moved-cherry ", "원격에 듦: cherry",
		"작업 트리 못 거둠(봄): " + P + " (kept-qa ", "보관물 .qa 있음",
		"작업 트리 거둘 것(봄): " + C + " (parked-only ", "원격에 듦: park",
		"작업 트리 거두기: 본 저장소 1 · 나이 넘은 작업 트리 3 · 주인 있음 0",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("watch에 %q 없음:\n%s", want, out)
		}
	}
	if !isDir(S) || !isDir(P) || !isDir(C) || len(f.reports) != 0 {
		t.Fatalf("watch가 지웠거나 알림:\n%s", out)
	}
	// 켬: 주차 가지에만 든 옛 자리도 거두고 지역 가지는 -D(그 HEAD를 원격 주차 가지가 그대로 쥠 — -d는 「병합 안 됨」으로 거절), 원격 주차 가지는 그대로
	before := j2Git(t, f.R, "ls-remote", "origin", "refs/park/parked-only")
	out = f.reap("on", "")
	if isDir(C) || wtBranch(t, f.R, "parked-only") || !strings.Contains(out, "가지 parked-only 지움(-D)") {
		t.Fatalf("주차 옛 자리를 안 거둠:\n%s", out)
	}
	if after := j2Git(t, f.R, "ls-remote", "origin", "refs/park/parked-only"); after != before || after == "" {
		t.Fatalf("원격 주차 가지가 바뀜: %q → %q", before, after)
	}
	// 주차 가지가 HEAD와 다르고(그 뒤 커밋) 원격 어디에도 없으면 못 거둠 — 알림
	g := wtSetupAt(t, "work/app/proj")
	V := g.lane("moved-on")
	j2Git(t, V, "push", "-q", "origin", "HEAD:refs/park/moved-on")
	os.WriteFile(V+"/more.txt", []byte("x\n"), 0o644)
	j2Git(t, V, "add", "more.txt")
	j2Git(t, V, "commit", "-q", "-m", "more")
	g.old(V)
	if out := g.reap("on", ""); !isDir(V) || !strings.Contains(out, "커밋이 원격에 없음") || len(g.reports) != 1 {
		t.Fatalf("주차 뒤 커밋이 원격에 없는데 거둠·알림 없음:\n%s", out)
	}
	// 임대 + 주차 가지(착지 안 됨) — 임대가 그대로 주인(이어 띄운 레인이 다시 쥠): 남김 한 줄, 알림 없음
	h := wtSetupAt(t, "work/app/proj")
	U := h.lane("resumed")
	j2Git(t, U, "push", "-q", "origin", "HEAD:refs/park/resumed", "HEAD:refs/hc-lanes/resumed")
	h.old(U)
	if out := h.reap("on", ""); !isDir(U) || len(h.reports) != 0 || !strings.Contains(out, "작업 트리 남김(주인 있음): "+U+" — 원격 레인 임대") {
		t.Fatalf("임대가 있는데 거둠·알림·남김 줄 없음:\n%s", out)
	}
}

// 지시문 3: watch·on인데 볼 것이 없어도 요약 한 줄 — 아무것도 안 보는 상태(줄 0)와 볼 것이 없는 상태를 가른다
func TestWtReapSummaryWhenNothing(t *testing.T) {
	f := wtSetupAt(t, "work/app/proj")
	if out := f.reap("watch", ""); out != "작업 트리 거두기: 본 저장소 0 · 나이 넘은 작업 트리 0 · 주인 있음 0" {
		t.Fatalf("저장소 없음 요약:\n%s", out)
	}
	Y := f.lane("young")
	os.Chtimes(Y, time.Now(), time.Now())
	if out := f.reap("on", ""); out != "작업 트리 거두기: 본 저장소 1 · 나이 넘은 작업 트리 0 · 주인 있음 0" {
		t.Fatalf("새것뿐 요약:\n%s", out)
	}
}

// 거둔 뒤 같은 자리에 같은 이름 레인을 다시 띄워도 된다 — 지역 가지만 지웠고 원격 가지 lane/<레인>은 그대로
func TestWtReapRelaunchSameName(t *testing.T) {
	f := wtSetup(t)
	W := f.lane("again")
	j2Git(t, W, "push", "-q", "origin", "HEAD:refs/heads/lane/again")
	f.land(W, true)
	before := j2Git(t, f.R, "ls-remote", "origin", "refs/heads/lane/again")
	if out := f.reap("on", ""); isDir(W) {
		t.Fatalf("안 거둠:\n%s", out)
	}
	if after := j2Git(t, f.R, "ls-remote", "origin", "refs/heads/lane/again"); after != before || after == "" {
		t.Fatalf("원격 가지가 바뀜: %q → %q", before, after)
	}
	j2Git(t, f.R, "worktree", "add", "-q", "-b", "again", W, "origin/main")
	if !isDir(W) || !wtBranch(t, f.R, "again") {
		t.Fatal("같은 이름 다시 띄우기 실패")
	}
}
