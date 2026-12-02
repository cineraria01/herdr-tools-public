package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// notesRig: 임시 원격(bare)·이 기계 저장소(클론)·커밋 셋(c0 첫 커밋, c1·c2 착지)·레인 가지·태그, 설정 hc-fill.tsv의 local·repo 줄, hc 대역,
// 그리고 c1(감사 2차)·c2(감사 없음) 착지 기록을 DB에 쌓는다
type notesRig struct {
	t              *testing.T
	origin, work   string
	c0, c1, c2     string
	oplog, workdir string
}

func gitIn(t *testing.T, dir string, a ...string) string {
	t.Helper()
	c := exec.Command("git", a...)
	c.Dir = dir
	b, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v (%s): %v\n%s", a, dir, err, b)
	}
	return strings.TrimSpace(string(b))
}

func newNotesRig(t *testing.T) *notesRig {
	t.Helper()
	setup(t)
	home := os.Getenv("HOME")
	for k, v := range map[string]string{"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid", "GIT_COMMITTER_NAME": "t",
		"GIT_COMMITTER_EMAIL": "t@example.invalid", "GIT_CONFIG_NOSYSTEM": "1", "GIT_TERMINAL_PROMPT": "0"} {
		t.Setenv(k, v)
	}
	r := &notesRig{t: t, workdir: t.TempDir()}
	r.origin, r.work = filepath.Join(r.workdir, "o.git"), filepath.Join(r.workdir, "w")
	gitIn(t, r.workdir, "init", "-q", "--bare", "-b", "main", r.origin)
	gitIn(t, r.workdir, "clone", "-q", r.origin, r.work)
	for _, n := range []string{"c0", "c1", "c2"} {
		writeFile(t, filepath.Join(r.work, n), n)
		gitIn(t, r.work, "add", "--", n)
		gitIn(t, r.work, "commit", "-q", "-m", n, "--", n)
	}
	gitIn(t, r.work, "push", "-q", "origin", "main", "main~1:refs/heads/lane-x")
	gitIn(t, r.work, "tag", "v1", "main~2")
	gitIn(t, r.work, "push", "-q", "origin", "v1")
	r.c0, r.c1, r.c2 = gitIn(t, r.work, "rev-parse", "main~2"), gitIn(t, r.work, "rev-parse", "main~1"), gitIn(t, r.work, "rev-parse", "main")

	writeFile(t, filepath.Join(home, "cfg", "hc-fill.tsv"), "local ctl\nrepo proj ctl "+r.work+"\nrepo proj m1 /elsewhere\n")
	bin, root := t.TempDir(), t.TempDir()
	writeFile(t, bin+"/hc", fakeHC)
	if err := os.Chmod(bin+"/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_HC_ROOT", root)
	writeFile(t, root+"/machines.json", `{"machines":[{"name":"m1","state":"connected"}]}`)
	r.oplog = filepath.Join(home, "ops.tsv")
	t.Setenv("HERDR_TOOLS_OPLOG", r.oplog)

	ev := func(m, tm, lane, st, sha string) string {
		return strings.Join([]string{m, fEv, tm, m, "t-" + m, lane, st, sha, st + " " + lane, "-", "-", "-", "-", "-"}, "\t") + "\n"
	}
	logs := ev("m1", "2026-12-02T00:10:00Z", "lane-1", "완료", r.c1[:8]) + ev("ctl", "2026-12-02T00:30:00+09:00", "lane-1", "착지", r.c1) +
		ev("m2", "2026-12-02T01:00:00Z", "lane-2", "완료", r.c2[:8]) + ev("m2", "2026-12-02T01:30:00Z", "lane-2", "착지", r.c2[:8])
	d := home + "/.local/share/hc-fill"
	q := func(name, owner string) string {
		return strings.Join([]string{name, "proj", "/b.md", "-", "-", "up", "m1", "t1", "-", "1796000000", "-", owner, "normal", "-", "auto", "-", "r-" + name}, "\t")
	}
	writeFile(t, d+"/queue.tsv", q("lane-1", "tc1")+"\n"+q("lane-2", "tc2")+"\n")
	au := func(id, round, verdict, flags string) string {
		return strings.Join([]string{id, "lane-1", round, "t1@1", r.c1, "m9", "t1", "taken", "1", verdict, "0", "10", "1", "1", "0", flags, "-"}, "\t")
	}
	writeFile(t, d+"/audit.tsv", au("a1", "1", "fix", "hml=1.2.0")+"\n"+au("a2", "2", "pass", "hml=0.0.1")+"\n")
	if o, e, rc := call(t, logs, "ingest"); rc != 0 {
		t.Fatalf("ingest: %d %s %s", rc, o, e)
	}
	if o, e, rc := call(t, "", "ingest", "--state"); rc != 0 {
		t.Fatalf("ingest --state: %d %s %s", rc, o, e)
	}
	return r
}

// refs: 원격의 참조 전부(이름 → 값). notes만 따로
func (r *notesRig) refs() (other map[string]string, notes string) {
	other = map[string]string{}
	for _, l := range strings.Split(gitIn(r.t, r.origin, "for-each-ref", "--format=%(refname) %(objectname)"), "\n") {
		n, v, _ := strings.Cut(l, " ")
		if n == "refs/notes/hc" {
			notes = v
		} else if n != "" {
			other[n] = v
		}
	}
	return other, notes
}

// note: 원격의 그 커밋 노트(없으면 빈 값)
func (r *notesRig) note(sha string) string {
	c := exec.Command("git", "notes", "--ref=hc", "show", sha)
	c.Dir = r.origin
	b, _ := c.Output()
	return strings.TrimSpace(string(b))
}

func sameRefs(t *testing.T, a, b map[string]string) {
	t.Helper()
	if len(a) != len(b) || len(a) < 3 {
		t.Fatalf("원격 참조가 바뀜:\n%v\n%v", a, b)
	}
	for k, v := range a {
		if b[k] != v {
			t.Fatalf("원격 참조 %s가 바뀜: %s → %s", k, v, b[k])
		}
	}
}

// 착지 둘(감사 있음·없음)이 notes 뒤 원격 refs/notes/hc에 노트로 있고, 다시 불러도 노트·올리기가 그대로다. main·레인 가지·태그는 그대로
func TestNotesAttachPush(t *testing.T) {
	r := newNotesRig(t)
	before, _ := r.refs()
	o, e, rc := call(t, "", "notes", "--dry-run")
	if rc != 0 || !strings.Contains(o, "붙일 것 "+r.c1[:12]+" lane-1 proj") || !strings.Contains(o, "붙일 것 "+r.c2[:8]) {
		t.Fatalf("dry-run: %d\n%s\n%s", rc, o, e)
	}
	if _, n := r.refs(); n != "" || gitIn(t, r.work, "for-each-ref", "refs/notes") != "" {
		t.Fatal("--dry-run이 노트를 붙였다")
	}
	if rows := askJSON(t, "SELECT name FROM sqlite_master WHERE name='notes'"); len(rows) != 0 {
		t.Fatal("--dry-run이 DB에 표를 만들었다")
	}
	o, e, rc = call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "붙임 2") || !strings.Contains(o, "올림 1") {
		t.Fatalf("notes: %d\n%s\n%s", rc, o, e)
	}
	n1, n2 := r.note(r.c1), r.note(r.c2)
	for _, w := range []string{"Lane: lane-1", "Coord: tc1", "Worked-on: m1 unknown/unknown", "Audit: 2 pass 높음 0 중간 0 낮음 1",
		"Merged-by: unknown", "Verified-on: unknown", "Bounced: 0", "PR: unknown", "Landed: 2026-12-01T15:30:00Z"} {
		if !strings.Contains(n1, w+"\n") && !strings.HasSuffix(n1, w) {
			t.Errorf("c1 노트에 %q가 없다:\n%s", w, n1)
		}
	}
	for _, w := range []string{"Lane: lane-2", "Coord: tc2", "Worked-on: m2 unknown/unknown", "Audit: none", "Landed: 2026-12-02T01:30:00Z"} {
		if !strings.Contains(n2, w) {
			t.Errorf("c2 노트에 %q가 없다:\n%s", w, n2)
		}
	}
	// interpret-trailers가 아홉 줄 모두 꼬리말로 읽는다
	c := exec.Command("git", "interpret-trailers", "--parse")
	c.Stdin = strings.NewReader("x\n\n" + n1 + "\n")
	if b, err := c.Output(); err != nil || strings.Count(string(b), "\n") != 9 {
		t.Errorf("꼬리말로 못 읽음: %v\n%s", err, b)
	}
	after, notes := r.refs()
	sameRefs(t, before, after)
	// 다시 불러도 노트·올리기가 그대로
	o, _, rc = call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "붙임 0") || !strings.Contains(o, "올림 0") {
		t.Fatalf("두 번째 notes: %d\n%s", rc, o)
	}
	if again, n := r.refs(); n != notes || r.note(r.c1) != n1 {
		t.Fatal("다시 불러 노트가 바뀌었다")
	} else {
		sameRefs(t, before, again)
	}
	if o, _, _ := call(t, "", "notes", "--dry-run"); strings.Contains(o, "붙일 것 ") {
		t.Fatalf("붙인 뒤 dry-run이 또 붙이려 함:\n%s", o)
	}
}

// 원격 노트가 앞서 있으면(다른 쪽이 먼저 올림) 합쳐서 올리고 두 쪽 노트가 다 남는다
func TestNotesRemoteAhead(t *testing.T) {
	r := newNotesRig(t)
	other := filepath.Join(r.workdir, "other")
	gitIn(t, r.workdir, "clone", "-q", r.origin, other)
	gitIn(t, other, "notes", "--ref=hc", "add", "-m", "Lane: other-side", r.c0)
	gitIn(t, other, "push", "-q", "origin", "refs/notes/hc")
	before, _ := r.refs()
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "올림 1") {
		t.Fatalf("notes: %d\n%s\n%s", rc, o, e)
	}
	if !strings.Contains(r.note(r.c0), "Lane: other-side") || !strings.Contains(r.note(r.c1), "Lane: lane-1") || !strings.Contains(r.note(r.c2), "Lane: lane-2") {
		t.Fatalf("두 쪽 노트가 다 남지 않았다:\n%s\n%s\n%s", r.note(r.c0), r.note(r.c1), r.note(r.c2))
	}
	after, _ := r.refs()
	sameRefs(t, before, after)
}

// 올리기 실패면 종료 0 + 운영 기록 warn 한 줄, 다음 부름에 다시 올린다. main·레인 가지·태그는 그대로
func TestNotesPushFailRetry(t *testing.T) {
	r := newNotesRig(t)
	before, _ := r.refs()
	gitIn(t, r.work, "remote", "set-url", "origin", filepath.Join(r.workdir, "gone.git"))
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "붙임 2") || !strings.Contains(o, "올리기 실패 1") {
		t.Fatalf("notes(원격 없음): %d\n%s\n%s", rc, o, e)
	}
	b, _ := os.ReadFile(r.oplog)
	if ls := strings.Split(strings.TrimSpace(string(b)), "\n"); len(ls) != 1 || !strings.Contains(ls[0], "\tnotes\t") || !strings.Contains(ls[0], "\twarn\t") {
		t.Fatalf("운영 기록 warn 한 줄이 아니다: %q", b)
	}
	if _, n := r.refs(); n != "" {
		t.Fatal("실패했는데 원격에 노트가 있다")
	}
	gitIn(t, r.work, "remote", "set-url", "origin", r.origin)
	o, e, rc = call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "붙임 0") || !strings.Contains(o, "올림 1") {
		t.Fatalf("다음 부름: %d\n%s\n%s", rc, o, e)
	}
	if !strings.Contains(r.note(r.c1), "Lane: lane-1") || !strings.Contains(r.note(r.c2), "Audit: none") {
		t.Fatal("다음 부름에 올리지 않았다")
	}
	after, _ := r.refs()
	sameRefs(t, before, after)
}

// 이미 노트가 있으면: 같으면 건너뛰고(올리기는 함), 다르면 덮지 않고 warn. 이 기계 저장소가 없는 프로젝트는 건너뛴다
func TestNotesExisting(t *testing.T) {
	r := newNotesRig(t)
	gitIn(t, r.work, "notes", "--ref=hc-local", "add", "-m", "Lane: someone-else", r.c1)
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "붙임 1") || !strings.Contains(o, "달라서 남김 1") || !strings.Contains(o, r.c1[:12]) {
		t.Fatalf("notes: %d\n%s\n%s", rc, o, e)
	}
	if n := r.note(r.c1); n != "Lane: someone-else" {
		t.Fatalf("있던 노트를 덮었다: %q", n)
	}
	if b, _ := os.ReadFile(r.oplog); !strings.Contains(string(b), "\twarn\t") {
		t.Fatal("다른 노트에 warn이 없다")
	}
	// 같은 노트가 이미 있으면 건너뛴다(DB가 새로 만들어져도 두 번 붙이지 않음)
	gitIn(t, r.work, "notes", "--ref=hc-local", "remove", r.c1)
	body := r.note(r.c2)
	db, _ := dbPath()
	if _, err := sqlRun(nil, db, []string{"DELETE FROM notes;"}, nil); err != nil {
		t.Fatal(err)
	}
	o, _, rc = call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "같아서 건너뜀 1") || !strings.Contains(o, "붙임 1") || r.note(r.c2) != body {
		t.Fatalf("같은 노트: %d\n%s", rc, o)
	}
	// 이 기계 저장소 줄이 없으면 건너뜀(종료 0, 다음 바퀴에 다시)
	home := os.Getenv("HOME")
	writeFile(t, filepath.Join(home, "cfg", "hc-fill.tsv"), "local ctl\n")
	if _, err := sqlRun(nil, db, []string{"DELETE FROM notes;"}, nil); err != nil {
		t.Fatal(err)
	}
	if o, _, rc := call(t, "", "notes"); rc != 0 || !strings.Contains(o, "저장소 모름 2") {
		t.Fatalf("저장소 줄 없음: %d\n%s", rc, o)
	}
	if _, _, rc := call(t, "", "notes", "--bad"); rc != 2 {
		t.Fatalf("모르는 인자 종료 %d", rc)
	}
}

// 감사 atpfj2p M-1: 이 기계 저장소에 노트 받기 설정(+refs/notes/hc:refs/notes/hc)이 있어도, 없는 커밋을 받는 fetch가 방금 붙인 노트를 덮지 않는다
func TestNotesFetchKeepsNotes(t *testing.T) {
	r := newNotesRig(t)
	other := filepath.Join(r.workdir, "other")
	gitIn(t, r.workdir, "clone", "-q", r.origin, other)
	gitIn(t, other, "notes", "--ref=hc", "add", "-m", "Lane: other-side", r.c0)
	gitIn(t, other, "push", "-q", "origin", "refs/notes/hc")
	w2 := filepath.Join(r.workdir, "w2") // c2가 없는 이 기계 저장소(lane-x = c1까지)
	gitIn(t, r.workdir, "clone", "-q", "--single-branch", "-b", "lane-x", r.origin, w2)
	gitIn(t, w2, "config", "--add", "remote.origin.fetch", "+refs/notes/hc:refs/notes/hc")
	writeFile(t, filepath.Join(os.Getenv("HOME"), "cfg", "hc-fill.tsv"), "local ctl\nrepo proj ctl "+w2+"\n")
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "붙임 2") || !strings.Contains(o, "올림 1") {
		t.Fatalf("notes: %d\n%s\n%s", rc, o, e)
	}
	for _, c := range []string{r.c0, r.c1, r.c2} {
		if r.note(c) == "" {
			t.Fatalf("원격에 %s 노트가 없다 — fetch가 붙인 노트를 덮었다", c[:8])
		}
	}
}

// 감사 atpfj2p M-1·atpfkde L-4: 올리기 전에 이 기계 노트가 사라졌으면(사람의 fetch, 참조가 통째로 없어짐 등) 올리기 전에 맞춰
// 같은 부름에 다시 붙인다 — 노트 하나만 없어진 때도, refs/notes/hc가 통째로 없어진 때도
func TestNotesLostBeforePush(t *testing.T) {
	for _, gone := range []string{"one", "ref"} {
		t.Run(gone, func(t *testing.T) {
			r := newNotesRig(t)
			gitIn(t, r.work, "remote", "set-url", "origin", filepath.Join(r.workdir, "gone.git"))
			if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "올리기 실패 1") {
				t.Fatalf("첫 부름:\n%s", o)
			}
			want := "붙임 1"
			if gone == "one" {
				gitIn(t, r.work, "notes", "--ref=hc-local", "remove", r.c1)
			} else {
				gitIn(t, r.work, "update-ref", "-d", "refs/notes/hc-local")
				want = "붙임 2"
			}
			gitIn(t, r.work, "remote", "set-url", "origin", r.origin)
			// 감사 atpflc3 L-7: --dry-run도 같은 길로 맞춰 다시 붙일 노트를 「붙일 것」으로 보인다(DB는 그대로)
			if o, _, _ := call(t, "", "notes", "--dry-run"); !strings.Contains(o, "붙일 것 "+r.c1[:12]) {
				t.Fatalf("dry-run이 사라진 노트를 안 보임:\n%s", o)
			}
			o, _, rc := call(t, "", "notes")
			if rc != 0 || !strings.Contains(o, "노트가 사라짐") || !strings.Contains(o, want) || !strings.Contains(o, "올림 1") ||
				!strings.Contains(r.note(r.c1), "Lane: lane-1") || !strings.Contains(r.note(r.c2), "Lane: lane-2") {
				t.Fatalf("둘째 부름이 다시 붙여 올리지 않았다: %d\n%s", rc, o)
			}
			if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "붙임 0") || !strings.Contains(o, "올림 0") {
				t.Fatalf("셋째 부름:\n%s", o)
			}
		})
	}
}

// 감사 atpflc3 M-1(회귀 — 감사 재현 TestAuditFetchBeforePush): 붙인 뒤 올리기 직전에 같은 저장소에서 다른 fetch(노트 받기 와일드카드 설정)가
// 돌아도 노트를 잃지 않는다 — 노트는 원격에 없는 이 기계 전용 참조 refs/notes/hc-local에만 쓰니 받기가 덮지 못한다. 첫 부름에 원격에 다 있다
func TestNotesFetchBeforePush(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	r := newNotesRig(t)
	other := filepath.Join(r.workdir, "other")
	gitIn(t, r.workdir, "clone", "-q", r.origin, other)
	gitIn(t, other, "notes", "--ref=hc", "add", "-m", "Lane: other-side", r.c0)
	gitIn(t, other, "push", "-q", "origin", "refs/notes/hc")
	gitIn(t, r.work, "config", "--add", "remote.origin.fetch", "+refs/notes/*:refs/notes/*")
	before, _ := r.refs()
	bin := t.TempDir()
	mark := filepath.Join(r.workdir, "mark")
	// git 대역: 이 기계 저장소의 첫 push 직전에 진짜 git fetch -q origin을 한 번(동시에 도는 레인 착지·hc-fill 띄우기의 fetch를 흉내)
	script := "#!/bin/sh\nif [ \"$1\" = push ] && [ ! -e " + mark + " ] && [ \"$(pwd -P)\" = \"$(cd " + r.work + " && pwd -P)\" ]; then touch " +
		mark + "; " + real + " fetch -q origin; fi\nexec " + real + " \"$@\"\n"
	writeFile(t, bin+"/git", script)
	if err := os.Chmod(bin+"/git", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	o, e, rc := call(t, "", "notes")
	if _, err := os.Stat(mark); err != nil {
		t.Fatal("대역이 push 직전 fetch를 하지 않았다")
	}
	if rc != 0 || !strings.Contains(o, "붙임 2") || !strings.Contains(o, "올림 1") || !strings.Contains(r.note(r.c1), "Lane: lane-1") ||
		!strings.Contains(r.note(r.c2), "Lane: lane-2") || !strings.Contains(r.note(r.c0), "Lane: other-side") {
		t.Fatalf("첫 부름: %d\n%s\n%s\nc1 %q", rc, o, e, r.note(r.c1))
	}
	db, _ := dbPath()
	if rows := askJSON(t, "SELECT state FROM notes WHERE state<>'pushed'"); len(rows) != 0 {
		t.Fatalf("pushed 아닌 줄: %v (%s)", rows, db)
	}
	if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "붙임 0") || !strings.Contains(o, "올림 0") {
		t.Fatalf("둘째 부름:\n%s", o)
	}
	after, _ := r.refs()
	sameRefs(t, before, after)
}

// opsWarns: 운영 기록의 warn 줄 수
func (r *notesRig) opsWarns() int {
	b, _ := os.ReadFile(r.oplog)
	return strings.Count(string(b), "\twarn\t")
}

// 감사 atpfmy1 M-1(회귀 — 감사 재현 TestAuditRemoteDiffer): 원격에 같은 커밋의 다른 노트가 먼저 있으면(다른 기계·옛 DB) 쓰기 전에 받아 보고
// 「달라서 남김」 + warn 한 줄 — 원격 노트는 그대로(섞지 않음). 받기 설정이 없을 때와 와일드카드 받기 설정이 있을 때 둘 다
func TestNotesRemoteDiffer(t *testing.T) {
	for _, cfg := range []string{"plain", "wildcard"} {
		t.Run(cfg, func(t *testing.T) {
			r := newNotesRig(t)
			other := filepath.Join(r.workdir, "other")
			gitIn(t, r.workdir, "clone", "-q", r.origin, other)
			gitIn(t, other, "notes", "--ref=hc", "add", "-m", "Lane: someone-else\nAudit: none", r.c1)
			gitIn(t, other, "push", "-q", "origin", "refs/notes/hc")
			if cfg == "wildcard" {
				gitIn(t, r.work, "config", "--add", "remote.origin.fetch", "+refs/notes/*:refs/notes/*")
				gitIn(t, r.work, "fetch", "-q", "origin")
			}
			before, _ := r.refs()
			o, e, rc := call(t, "", "notes")
			if rc != 0 || !strings.Contains(o, "달라서 남김 1") || !strings.Contains(o, "붙임 1") || !strings.Contains(o, "올림 1") {
				t.Fatalf("notes: %d\n%s\n%s", rc, o, e)
			}
			if n := r.note(r.c1); n != "Lane: someone-else\nAudit: none" {
				t.Fatalf("원격 c1 노트가 바뀌었다(섞임):\n%s", n)
			}
			if !strings.Contains(r.note(r.c2), "Lane: lane-2") {
				t.Fatal("c2 노트가 원격에 없다")
			}
			if n := r.opsWarns(); n != 1 {
				t.Fatalf("warn %d줄, 바람 1", n)
			}
			if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "붙임 0") || !strings.Contains(o, "올림 0") || r.opsWarns() != 1 {
				t.Fatalf("둘째 부름(다시 warn하거나 올림):\n%s", o)
			}
			after, _ := r.refs()
			delete(before, "refs/notes/hc")
			sameRefs(t, before, after)
		})
	}
}

// 받은 뒤 올리기 사이에 다른 쪽이 끼어들어 올리면(거절 → 합치기): 다른 커밋의 노트면 두 쪽 다 남고, 같은 커밋의 다른 노트면 섞지 않고
// 원격 쪽을 남기며 warn·그 줄은 differ(노트 합치기 -s theirs)
func TestNotesRacePush(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"c0", "c1"} {
		t.Run(at, func(t *testing.T) {
			r := newNotesRig(t)
			other := filepath.Join(r.workdir, "other")
			gitIn(t, r.workdir, "clone", "-q", r.origin, other)
			target := map[string]string{"c0": r.c0, "c1": r.c1}[at]
			bin, mark := t.TempDir(), filepath.Join(r.workdir, "mark")
			// git 대역: 이 기계 저장소의 첫 push 직전에 다른 클론이 target에 노트를 붙여 먼저 올린다
			script := "#!/bin/sh\nif [ \"$1\" = push ] && [ ! -e " + mark + " ] && [ \"$(pwd -P)\" = \"$(cd " + r.work + " && pwd -P)\" ]; then touch " +
				mark + "; " + real + " -C " + other + " notes --ref=hc add -m 'Lane: racer' " + target + " && " + real + " -C " + other +
				" push -q origin refs/notes/hc; fi\nexec " + real + " \"$@\"\n"
			writeFile(t, bin+"/git", script)
			if err := os.Chmod(bin+"/git", 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			o, e, rc := call(t, "", "notes")
			if _, err := os.Stat(mark); err != nil || rc != 0 || !strings.Contains(o, "올림 1") {
				t.Fatalf("notes: %d %v\n%s\n%s", rc, err, o, e)
			}
			if r.note(target) != "Lane: racer" {
				t.Fatalf("원격 %s 노트가 바뀌었다:\n%s", at, r.note(target))
			}
			states := askJSON(t, "SELECT full, state FROM notes ORDER BY full")
			st := map[string]string{}
			for _, s := range states {
				st[s["full"].(string)] = s["state"].(string)
			}
			if at == "c0" {
				if !strings.Contains(r.note(r.c1), "Lane: lane-1") || !strings.Contains(r.note(r.c2), "Lane: lane-2") || r.opsWarns() != 0 ||
					st[r.c1] != "pushed" || st[r.c2] != "pushed" {
					t.Fatalf("다른 커밋 끼어듦: warn %d %v\n%s", r.opsWarns(), st, o)
				}
				return
			}
			if !strings.Contains(r.note(r.c2), "Lane: lane-2") || r.opsWarns() != 1 || st[r.c1] != "differ" || st[r.c2] != "pushed" ||
				!strings.Contains(o, "원격 쪽을 남김") {
				t.Fatalf("같은 커밋 끼어듦: warn %d %v\n%s", r.opsWarns(), st, o)
			}
		})
	}
}

// 감사 atpfkde M-1: 문서가 받는 쪽에 권하는 노트 받기 설정은 원격에 노트가 아직 없어도 git fetch를 깨지 않는다
func TestNotesDocFetchConfig(t *testing.T) {
	b, err := os.ReadFile("../../docs/hc-history/notes.md")
	if err != nil {
		t.Fatal(err)
	}
	const want = "git config --add remote.origin.fetch '+refs/notes/*:refs/notes/*'"
	if !strings.Contains(string(b), want) || strings.Contains(string(b), "'+refs/notes/hc:refs/notes/hc'") {
		t.Fatalf("notes.md 받는 쪽 설정이 와일드카드가 아니다")
	}
	r := newNotesRig(t) // 원격에 노트 없음
	gitIn(t, r.work, "config", "--add", "remote.origin.fetch", "+refs/notes/*:refs/notes/*")
	gitIn(t, r.work, "fetch", "-q", "origin")
	if o, e, rc := call(t, "", "notes"); rc != 0 || !strings.Contains(o, "붙임 2") || !strings.Contains(o, "올림 1") {
		t.Fatalf("notes: %d\n%s\n%s", rc, o, e)
	}
	gitIn(t, r.work, "fetch", "-q", "origin")
	if n := gitIn(t, r.work, "notes", "--ref=hc", "show", r.c1); !strings.Contains(n, "Lane: lane-1") {
		t.Fatalf("받은 뒤 이 기계 노트: %q", n)
	}
}

// 감사 atpfj2p M-2: 상태 표(대기열·감사)를 착지 뒤에 아직 안 읽었으면 그 착지는 기다린다 — 감사 전 판으로 Audit: none을 박지 않는다
func TestNotesWaitState(t *testing.T) {
	r := newNotesRig(t)
	db, _ := dbPath()
	if _, err := sqlRun(nil, db, []string{"DELETE FROM audits; UPDATE queue SET seen=1;"}, nil); err != nil {
		t.Fatal(err)
	}
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "상태 기다림 2") || !strings.Contains(o, "붙임 0") || r.note(r.c1) != "" {
		t.Fatalf("옛 상태 판: %d\n%s\n%s", rc, o, e)
	}
	// 감사 atpfkde L-5: 상태 쌓기가 한 시간 넘게 멈췄으면 조용히 기다리지 않고 warn
	if b, _ := os.ReadFile(r.oplog); !strings.Contains(o, "상태 표를 ") || !strings.Contains(string(b), "\twarn\t") {
		t.Fatalf("멈춘 상태 쌓기에 warn이 없다:\n%s\n%s", o, b)
	}
	if o, _, _ := call(t, "", "notes", "--dry-run"); !strings.Contains(o, "기다림 "+r.c1[:12]) {
		t.Fatalf("dry-run이 기다림을 안 보임:\n%s", o)
	}
	// 감사 atpflc3 L-7: 상태 표를 쌓은 적이 없으면(대기열 표가 빔) 분 수 대신 그렇게 말한다
	if _, err := sqlRun(nil, db, []string{"UPDATE queue SET seen=0;"}, nil); err != nil {
		t.Fatal(err)
	}
	if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "상태 표를 쌓은 적 없다") || strings.Contains(o, "분째") {
		t.Fatalf("seen 0:\n%s", o)
	}
	if _, e, rc := call(t, "", "ingest", "--state"); rc != 0 {
		t.Fatal(e)
	}
	o, _, rc = call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "붙임 2") || !strings.Contains(r.note(r.c1), "Audit: 2 pass 높음 0 중간 0 낮음 1") {
		t.Fatalf("상태를 다시 읽은 뒤: %d\n%s\n%s", rc, o, r.note(r.c1))
	}
}

// secondRepo: 두 번째 프로젝트 p의 이 기계 저장소(원격 o2.git) — 첫 저장소의 커밋 c0~c2를 다 받고 그 위에 이 저장소에만 있는 커밋 d1.
// 설정 repo 줄과 대기열 줄(DB가 아는 프로젝트)을 더한다
func (r *notesRig) secondRepo(p string) (origin, d1 string) {
	t := r.t
	t.Helper()
	origin, w2 := filepath.Join(r.workdir, "o2.git"), filepath.Join(r.workdir, "w2")
	gitIn(t, r.workdir, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, r.workdir, "clone", "-q", origin, w2)
	gitIn(t, w2, "pull", "-q", r.origin, "main")
	writeFile(t, filepath.Join(w2, "d1"), "d1")
	gitIn(t, w2, "add", "--", "d1")
	gitIn(t, w2, "commit", "-q", "-m", "d1", "--", "d1")
	gitIn(t, w2, "push", "-q", "origin", "main")
	home := os.Getenv("HOME")
	cfg, _ := os.ReadFile(filepath.Join(home, "cfg", "hc-fill.tsv"))
	writeFile(t, filepath.Join(home, "cfg", "hc-fill.tsv"), string(cfg)+"repo "+p+" ctl "+w2+"\n")
	d := home + "/.local/share/hc-fill"
	q, _ := os.ReadFile(d + "/queue.tsv")
	writeFile(t, d+"/queue.tsv", string(q)+strings.Join([]string{"lane-q2", p, "/b.md", "-", "-", "up", "m1", "t1", "-", "1796000000", "-", "tc9",
		"normal", "-", "auto", "-", "r-q2"}, "\t")+"\n")
	if o, e, rc := call(t, "", "ingest", "--state"); rc != 0 {
		t.Fatalf("ingest --state: %d %s %s", rc, o, e)
	}
	return origin, gitIn(t, w2, "rev-parse", "main")
}

// ht-history-notes-norepo: project·저장소 칸이 다 빈 착지는 설정 repo 줄 저장소들에서 커밋을 찾는다 — 정확히 한 곳에만 있으면 그 프로젝트로
// 붙이고, 두 곳 다 있거나(c0) 어디에도 없으면(ghost) norepo로 처음 한 번만 센다
func TestNotesProjectFromCommit(t *testing.T) {
	r := newNotesRig(t)
	o2, d1 := r.secondRepo("proj2")
	ghost := "abd" + strings.Repeat("0", 37)
	r.landMore(d1[:8], "", false, "lane-8")
	r.landMore(r.c0[:8], "", false, "lane-5")
	r.landMore(ghost, "", false, "lane-6")
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "저장소 모름 2") || !strings.Contains(o, "붙임 3") || !strings.Contains(gitIn(t, o2, "notes", "--ref=hc", "show", d1), "Lane: lane-8") {
		t.Fatalf("첫 부름: %d\n%s\n%s", rc, o, e)
	}
	if noteState(t, d1) != notePushed || noteState(t, r.c0[:8]) != noteNoRepo || noteState(t, ghost) != noteNoRepo || r.note(d1) != "" {
		t.Fatalf("표: %v", askJSON(t, "SELECT * FROM notes"))
	}
	o, _, rc = call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "저장소 모름 0") || strings.Contains(o, "저장소 모름 —") || !strings.Contains(o, "붙임 0") {
		t.Fatalf("둘째 부름: %d\n%s", rc, o)
	}
}

// 옛 판이 norepo로 남긴 줄(사건 sha 열쇠·프로젝트 빈 값)은 새 판의 다음 부름에 커밋 찾기로 붙고 norepo 줄은 지워진다
func TestNotesNoRepoRowRetried(t *testing.T) {
	r := newNotesRig(t)
	o2, d1 := r.secondRepo("proj2")
	if _, _, rc := call(t, "", "notes"); rc != 0 {
		t.Fatal("첫 부름")
	}
	db, _ := dbPath()
	if _, err := sqlRun(nil, db, []string{"INSERT INTO notes(full, project, state, at, lanes) VALUES('" + d1[:8] + "', '', 'norepo', 1, 'lane-8');"}, nil); err != nil {
		t.Fatal(err)
	}
	r.landMore(d1[:8], "", false, "lane-8")
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "저장소 모름 0") || !strings.Contains(o, "붙임 1 ") || !strings.Contains(gitIn(t, o2, "notes", "--ref=hc", "show", d1), "Lane: lane-8") {
		t.Fatalf("새 판: %d\n%s\n%s", rc, o, e)
	}
	if noteState(t, d1[:8]) != "" || noteState(t, d1) != notePushed {
		t.Fatalf("표: %v", askJSON(t, "SELECT * FROM notes"))
	}
}
