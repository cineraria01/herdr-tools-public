package main

// ht-wt-qa-archive(2026-12-03 사용자 「거두기 전 NAS 보관을 도구에 (추천)」): 작업 트리 거두기 전 .qa NAS 보관(지우기 전 보관 —
// archive-before-delete). 판정 셋째 갈래 「보관 뒤 거둘 것」(주인 없음 + HEAD가 원격에 듦 + 변경이 .qa/ 아래 추적 안 하는 파일뿐)과
// A 단계 한 길(묶기·올리기·되읽어 대조·등록부·메인 .qa/NAS-ARCHIVE.tsv)을 임시 저장소·임시 bare 원격·가짜 rclone·임시 NAS 폴더로.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// qaFile: 작업 트리 W의 .qa/<rel>에 오래된 파일 하나(안쪽 나이가 거두기 나이를 넘게 이틀 전)
func qaFile(t *testing.T, W, rel string) {
	t.Helper()
	putAged(t, filepath.Join(W, ".qa", rel), "evidence "+rel, 2*day)
	for d := filepath.Dir(filepath.Join(W, ".qa", rel)); strings.HasPrefix(d, W+"/.qa"); d = filepath.Dir(d) {
		at := time.Now().Add(-2 * day)
		os.Chtimes(d, at, at)
	}
}

// qaEnv: NAS 보관 대상 저장소(nas_qa_repos — 원격·공유 폴더가 있는 손잡이)를 둔 거두기 입력
func (f *wtFix) qaEnv(mode string, repos ...string) wtEnv {
	e := f.env(mode)
	e.qaRepos = map[string]bool{}
	for _, r := range repos {
		e.qaRepos[r] = true
	}
	return e
}

// qaLand: 레인 커밋들(갈라진 뒤 모두)을 한 클론에서 차례로 cherry-pick해 원격 main에(다른 기계에서 옮겨 착지 — f.land(…, true)는 클론 자리가
// 하나라 한 번만 되고 맨 위 커밋만 옮긴다. 레인마다 HEAD가 cherry로 원격에 든다 — 감사 atpgdhr 중간 2)
func (f *wtFix) qaLand(Ws ...string) {
	C := f.t.TempDir() + "/c"
	j2Git(f.t, f.G, "clone", "-q", f.B, C)
	for _, W := range Ws {
		j2Git(f.t, C, "fetch", "-q", f.R, j2Git(f.t, W, "rev-parse", "HEAD"))
		j2Git(f.t, C, "cherry-pick", j2Git(f.t, C, "merge-base", "HEAD", "FETCH_HEAD")+"..FETCH_HEAD")
	}
	j2Git(f.t, C, "push", "-q", "origin", "main")
}

// qaLine: out에 head로 시작하고 why를 담은 줄이 있나(못 거둠은 까닭 글까지 — 다른 까닭으로 우연히 맞지 않게)
func qaLine(out, head, why string) bool {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, head) && strings.Contains(l, why) {
			return true
		}
	}
	return false
}

func (f *wtFix) qaReap(mode string) string {
	return strings.Join(wtReap(f.qaEnv(mode, "proj"), f.runner("")), "\n")
}

// qaNas: 같은 집(f.H)의 NAS 단계 — rclone·hc-lane은 가짜 NAS, 나머지(hc ls·hc exec git·lsof)는 거두기 시험 대역
func (f *wtFix) qaNas(t *testing.T, mode string) (*nasCtx, *fakeNas, string) {
	T := t.TempDir()
	fn := &fakeNas{root: T + "/nas", grep: map[string][]string{}}
	os.MkdirAll(T+"/nas/share", 0o755)
	e := f.qaEnv(mode, "proj")
	base := f.runner("")
	r := func(d time.Duration, env []string, name string, args ...string) result {
		switch filepath.Base(name) {
		case "rclone", "hc-lane":
			return fn.run(d, env, name, args...)
		}
		return base(d, env, name, args...)
	}
	c := &nasCtx{remote: "fake", share: "share", machine: "m1", host: "other", repos: []string{"proj"},
		localDays: 7, maxGB: 50, copyDays: 14, qaDays: 60, archiveDays: 180, toolsKeep: 3, quotaGB: 2048, quotaPct: 85,
		now: time.Now(), r: r, rclone: "rclone", lane: "hc-lane", state: T + "/state", home: f.H, lsofLimit: time.Minute,
		refsRead: true, refs: map[string]map[string]bool{}, wt: &e}
	return c, fn, T
}

// 판정 셋째 갈래: .qa/ 아래 추적 안 하는 파일뿐이면 「보관 뒤 거둘 것」 — 봄·켬 모두 지우지 않고 알리지 않는다(켬에서도 거두기는 보관 뒤)
// 다른 변경이 하나라도 있으면(추적 파일 변경·.qa 밖 새 파일·.qa 안 추적 파일·.qa 바로 아래 낱개 파일·깊은 자리 .qa·NAS 대상 아닌 저장소) 「못 거둠」
func TestWtQAJudge(t *testing.T) {
	f := wtSetupAt(t, "work/app/proj")
	A, E, T, O := f.lane("qa-only"), f.lane("qa-empty"), f.lane("tracked"), f.lane("outside")
	I, L, N := f.lane("qa-tracked"), f.lane("qa-loose"), f.lane("qa-nested")
	qaFile(t, I, "fixtures/keep.txt") // .qa 안 추적 파일(바뀌지 않아도 — 보관하면 추적 파일이 지워진다)
	j2Git(t, I, "add", "-f", ".qa/fixtures/keep.txt")
	j2Git(t, I, "commit", "-q", "-m", "tracked qa")
	f.qaLand(A, E, T, O, I, L, N)
	qaFile(t, A, "2026-12-02/a.png")
	qaFile(t, A, "_archive/b.log")
	os.MkdirAll(E+"/.qa", 0o755)     // 보관이 끝나 빈 .qa — 거둘 것
	qaFile(t, T, "2026-12-02/a.png") // 추적 파일 변경 + .qa
	os.WriteFile(T+"/tracked.txt", []byte("changed\n"), 0o644)
	qaFile(t, O, "2026-12-02/a.png") // .qa 밖 새 파일
	os.WriteFile(O+"/new.txt", []byte("x\n"), 0o644)
	qaFile(t, I, "2026-12-02/a.png")
	qaFile(t, L, "2026-12-02/a.png") // .qa 바로 아래 낱개 파일 — A는 낱개 파일을 안 옮긴다
	qaFile(t, L, "note.log")
	qaFile(t, N, "2026-12-02/a.png") // 깊은 자리 .qa — A는 맨 위 .qa만 본다
	putAged(t, N+"/sub/.qa/x.png", "x", 2*day)
	for _, W := range []string{A, E, T, O, I, L, N} {
		f.old(W)
	}
	out := f.qaReap("watch")
	for _, want := range [][2]string{
		{"작업 트리 보관 뒤 거둘 것(봄): " + A + " (qa-only ", ".qa 폴더 2개를 NAS 보관"},
		{"작업 트리 거둘 것(봄): " + E + " (qa-empty ", "원격에 듦: "},
		{"작업 트리 못 거둠(봄): " + T + " (tracked ", "커밋 안 된 변경·새 파일 1개"},
		{"작업 트리 못 거둠(봄): " + O + " (outside ", "커밋 안 된 변경·새 파일 1개"},
		{"작업 트리 못 거둠(봄): " + I + " (qa-tracked ", "보관물 .qa 있음 — .qa 안 추적 파일"},
		{"작업 트리 못 거둠(봄): " + L + " (qa-loose ", "보관물 .qa 있음 — .qa 바로 아래 폴더 아닌 것·숨은 것 note.log"},
		{"작업 트리 못 거둠(봄): " + N + " (qa-nested ", "보관물 .qa 있음 — 깊은 자리 ./sub/.qa"},
	} {
		if !qaLine(out, want[0], want[1]) {
			t.Fatalf("watch에 %q … %q 줄 없음:\n%s", want[0], want[1], out)
		}
	}
	for _, W := range []string{A, E, T, O, I, L, N} {
		if !isDir(W) {
			t.Fatalf("watch가 지움 %s:\n%s", W, out)
		}
	}
	if !exists(A+"/.qa/2026-12-02/a.png") || len(f.reports) != 0 {
		t.Fatalf("watch가 .qa를 건드렸거나 알림:\n%s", out)
	}
	// 켬: 보관 뒤 거둘 것은 지우지도 알리지도 않는다(git worktree remove는 무시된 .qa를 지운다 — 보관이 먼저). 빈 .qa는 거둔다
	out = f.qaReap("on")
	if !isDir(A) || !exists(A+"/.qa/2026-12-02/a.png") || !strings.Contains(out, "작업 트리 보관 뒤 거둘 것: "+A) {
		t.Fatalf("켬이 보관 전에 거둠:\n%s", out)
	}
	if isDir(E) || !strings.Contains(out, "작업 트리 거둠(주인 없음): "+E) {
		t.Fatalf("빈 .qa 작업 트리를 안 거둠:\n%s", out)
	}
	for _, r := range f.reports {
		if strings.Contains(r, A) {
			t.Fatalf("보관 뒤 거둘 것을 알림: %v", f.reports)
		}
	}
	// NAS 보관 대상이 아닌 저장소(nas_qa_repos에 없음)면 보관할 길이 없어 못 거둠
	g := wtSetupAt(t, "work/app/other")
	B := g.lane("qa-only")
	g.land(B, true)
	qaFile(t, B, "2026-12-02/a.png")
	g.old(B)
	if out := strings.Join(wtReap(g.qaEnv("watch", "proj"), g.runner("")), "\n"); !qaLine(out, "작업 트리 못 거둠(봄): "+B, "NAS 보관 대상 아닌 저장소") {
		t.Fatalf("NAS 대상 아닌 저장소인데 보관 뒤 거둘 것:\n%s", out)
	}
}

// 임대가 남은 작업 트리에 .qa가 있으면 예전처럼(.qa가 변경으로 치이던 때) 임대가 주인 — 조용히 남김, 「임대만 남음」 알림도 보관도 없음(감사 atpgdhr 중간 1)
func TestWtQALeaseQuiet(t *testing.T) {
	f := wtSetupAt(t, "work/app/proj")
	W := f.lane("own")
	j2Git(t, W, "push", "-q", "origin", "HEAD:refs/hc-lanes/own")
	f.qaLand(W)
	qaFile(t, W, "2026-12-02/a.png")
	f.old(W)
	out := f.qaReap("on")
	if !isDir(W) || len(f.reports) != 0 || !strings.Contains(out, "작업 트리 남김(주인 있음): "+W+" — 원격 레인 임대 refs/hc-lanes/own") {
		t.Fatalf("임대+.qa가 주인이 아님: reports=%v\n%s", f.reports, out)
	}
	c, fn, _ := f.qaNas(t, "on")
	if c.archiveQA() || len(fn.calls) != 0 || !exists(W+"/.qa/2026-12-02/a.png") {
		t.Fatalf("임대가 쥔 작업 트리 .qa를 옮김: %v", fn.calls)
	}
}

// 합격 기준 1:작업 트리에 .qa/<날짜>/…만 남은 꼴(실물처럼 .qa/가 무시됨) → NAS qa/proj/<기계>/<날짜>-<이름>.tar(+체크섬 둘)·등록부 한 줄·
// 메인 .qa/NAS-ARCHIVE.tsv 한 줄 → 로컬 .qa 지움 → 다음 바퀴 거둠. 메인 폴더의 같은 날짜 묶음과 이름이 부딪히지 않는다. 날짜 아닌 폴더는
// archive/<기계>/<저장소>/.qa/<폴더>-<이름>.tar
func TestWtQAArchiveThenReap(t *testing.T) {
	f := wtSetupAt(t, "work/app/proj")
	os.MkdirAll(f.R+"/.git/info", 0o755)
	os.WriteFile(f.R+"/.git/info/exclude", []byte(".qa/\n"), 0o644) // 실물 proj처럼 .qa/가 무시됨(작업 트리도 같은 info/exclude)
	W := f.lane("lf-x")
	f.land(W, true)
	qaFile(t, W, "2026-01-01/a.png")
	qaFile(t, W, "2026-01-01/sub/b.txt")
	qaFile(t, W, "_archive/c.log")
	if s := j2Git(t, W, "status", "--porcelain", "--untracked-files=all"); s != "" {
		t.Fatalf("시험 꼴: .qa가 무시되지 않음 %q", s)
	}
	f.old(W) // status가 index를 다시 써 새것으로 보이므로 그 뒤에
	c, fn, T := f.qaNas(t, "on")
	main := oldQAAt(t, f.R, "2026-01-01") // 메인 폴더의 같은 날짜 — 그대로 qa/proj/m1/2026-01-01.tar
	if c.archiveQA() {
		t.Fatalf("실패로 봄: %v", fn.calls)
	}
	nas := T + "/nas/share/"
	for _, n := range []string{"qa/proj/m1/2026-01-01-lf-x.tar", "qa/proj/m1/2026-01-01-lf-x.tar.sha256", "qa/proj/m1/2026-01-01-lf-x.files.sha256",
		"qa/proj/m1/2026-01-01.tar", "archive/m1/proj/.qa/_archive-lf-x.tar", "archive/m1/proj/.qa/_archive-lf-x.files.sha256"} {
		if !exists(nas + n) {
			t.Fatalf("NAS에 %s 없음: %v", n, fn.calls)
		}
	}
	if exists(W+"/.qa") || exists(main) || !isDir(W) {
		t.Fatalf("로컬 .qa를 안 지웠거나 작업 트리를 지움(.qa 남음=%v 메인 남음=%v)", exists(W+"/.qa"), exists(main))
	}
	// 등록부: C가 읽는 꼴 그대로, 안내파일은 메인 .qa/NAS-ARCHIVE.tsv, 원래경로는 작업 트리 안 경로
	cat, _ := os.ReadFile(nas + ".catalog/hc-sweep-m1.tsv")
	units := map[string]*catUnit{}
	if err := c.parseCatalog("hc-sweep-m1.tsv", string(cat), units); err != nil {
		t.Fatalf("등록부 칸 틀림: %v %q", err, cat)
	}
	u := units["qa/proj/m1/2026-01-01-lf-x.tar"]
	if u == nil || u.sum != "qa/proj/m1/2026-01-01-lf-x.files.sha256" || units["archive/m1/proj/.qa/_archive-lf-x.tar"] == nil ||
		!strings.Contains(string(cat), "\t"+f.R+"/.qa/NAS-ARCHIVE.tsv\t"+W+"/.qa/2026-01-01\tshare/qa/proj/m1/2026-01-01-lf-x.tar\t") {
		t.Fatalf("등록부: %q", cat)
	}
	tsv, _ := os.ReadFile(f.R + "/.qa/NAS-ARCHIVE.tsv")
	if !strings.HasPrefix(string(tsv), "# 되살리기: rclone copy fake:share/<NAS경로>") ||
		!strings.Contains(string(tsv), "\n"+W+"/.qa/2026-01-01\tqa/proj/m1/2026-01-01-lf-x.tar\t") ||
		!strings.Contains(string(tsv), "\tqa/proj/m1/2026-01-01-lf-x.files.sha256\t"+c.today()) ||
		!strings.Contains(string(tsv), "\n"+W+"/.qa/_archive\tarchive/m1/proj/.qa/_archive-lf-x.tar\t") {
		t.Fatalf("메인 NAS-ARCHIVE.tsv: %q", tsv)
	}
	if exists(W + "/.qa/NAS-ARCHIVE.tsv") {
		t.Fatal("안내 줄을 곧 사라질 작업 트리에 씀")
	}
	// 다음 바퀴: .qa가 없으니 거둘 것 → 켬이면 거둠
	if out := f.qaReap("on"); isDir(W) || !strings.Contains(out, "작업 트리 거둠(주인 없음): "+W) {
		t.Fatalf("보관 뒤 다음 바퀴에 안 거둠:\n%s", out)
	}
}

// oldQAAt: 메인 폴더 repo의 .qa/<date>/ 안에 오래된 파일 하나
func oldQAAt(t *testing.T, repo, date string) string {
	d := filepath.Join(repo, ".qa", date)
	putAged(t, d+"/m.log", "main-"+date, 30*day)
	at := time.Now().Add(-30 * day)
	os.Chtimes(d, at, at)
	return d
}

// watch·--dry-run은 아무것도 옮기거나 지우지 않는다(작업 트리 .qa — rclone도 안 부름)
func TestWtQAWatchDryNoMove(t *testing.T) {
	f := wtSetupAt(t, "work/app/proj")
	W := f.lane("lf-x")
	f.land(W, true)
	qaFile(t, W, "2026-01-01/a.png")
	f.old(W)
	for _, tc := range []struct {
		mode string
		dry  bool
	}{{"watch", false}, {"on", true}, {"off", false}} {
		c, fn, T := f.qaNas(t, tc.mode)
		c.dry = tc.dry
		if c.archiveQA() || !exists(W+"/.qa/2026-01-01/a.png") || exists(T+"/nas/share/qa") || len(fn.calls) != 0 || exists(f.R+"/.qa/NAS-ARCHIVE.tsv") {
			t.Fatalf("%s dry=%v: 옮겼거나 rclone을 부름 %v", tc.mode, tc.dry, fn.calls)
		}
	}
	if out := strings.Join(wtReap(func() wtEnv { e := f.qaEnv("watch", "proj"); e.dry = true; return e }(), f.runner("")), "\n"); !isDir(W) ||
		!strings.Contains(out, "작업 트리 보관 뒤 거둘 것(봄): "+W) {
		t.Fatalf("dry-run 거두기 판정:\n%s", out)
	}
	if b, _ := os.ReadFile(tasksDir + "/closed.log"); strings.Contains(string(b), W) {
		t.Fatalf("dry-run이 closed.log에 씀: %s", b)
	}
}

// NAS에 같은 이름이 있고 체크섬이 다르면 덮지 않고 hc-nas-verify — 로컬 .qa·작업 트리 그대로
func TestWtQAMismatchKeeps(t *testing.T) {
	f := wtSetupAt(t, "work/app/proj")
	W := f.lane("lf-x")
	f.land(W, true)
	qaFile(t, W, "2026-01-01/a.png")
	f.old(W)
	c, fn, T := f.qaNas(t, "on")
	other := T + "/nas/share/qa/proj/m1/2026-01-01-lf-x.tar"
	os.MkdirAll(filepath.Dir(other), 0o755)
	os.WriteFile(other, []byte("다른 내용"), 0o644)
	c.archiveQA()
	if b, _ := os.ReadFile(other); string(b) != "다른 내용" || !exists(W+"/.qa/2026-01-01/a.png") {
		t.Fatal("NAS의 다른 같은 이름을 덮었거나 로컬을 지움")
	}
	if len(fn.reports) != 1 || !strings.HasPrefix(fn.reports[0], "막힘|hc-nas-verify|") || !strings.Contains(fn.reports[0], "같은 이름") {
		t.Fatalf("hc-nas-verify 없음: %v", fn.reports)
	}
	if out := f.qaReap("on"); !isDir(W) {
		t.Fatalf("대조 실패 뒤 거둠:\n%s", out)
	}
}

// 끊긴 실행(올리고 못 지움): 다음 실행이 NAS의 같은 체크섬을 보고 지운다(A 단계 규칙 그대로) — 덮지 않고 알리지 않음
func TestWtQAInterruptedResumes(t *testing.T) {
	f := wtSetupAt(t, "work/app/proj")
	W := f.lane("lf-x")
	f.land(W, true)
	qaFile(t, W, "2026-01-01/a.png")
	f.old(W)
	c, fn, T := f.qaNas(t, "on")
	up := T + "/nas/share/qa/proj/m1"
	os.MkdirAll(up, 0o755)
	if _, err := writeQATar(W+"/.qa/2026-01-01", "2026-01-01-lf-x", up); err != nil { // 앞 실행이 올린 그대로
		t.Fatal(err)
	}
	before, _ := os.ReadFile(up + "/2026-01-01-lf-x.tar")
	if c.archiveQA() || exists(W+"/.qa") || len(fn.reports) != 0 {
		t.Fatalf("같은 체크섬인데 안 지움·알림: %v", fn.reports)
	}
	if after, _ := os.ReadFile(up + "/2026-01-01-lf-x.tar"); string(after) != string(before) {
		t.Fatal("NAS 사본이 바뀜")
	}
}
