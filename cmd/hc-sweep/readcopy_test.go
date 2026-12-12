package main

// readCopyHeld: hc-lane --read 레인의 버리는 사본(<뿌리>/<6글자>/rc)은 검토 커밋이 사본 origin/main보다 앞서 unlanded에 늘 걸렸다(R3
// 6시간까지 남음). 사본에만 있는 것이 없음이 입증될 때만 착지 전 커밋 아님 — 하나라도 모르면 남긴다

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/jobtmp"
)

type rcFix struct {
	G, R, root, job, rc string
	term                map[string]any
	ls                  string
}

const rcName = "aB3xY9"

// rcMake: 원본(bare origin·clone, base는 origin/main, lane 가지는 한 커밋 앞섬)과 그 HEAD의 사본 <G>/tmproot/aB3xY9/rc.
// 사본은 cmd/hc-lane/readcopy.go readCopySh와 같은 순서로 만든다(git init → alternates → 참조 복사 → 원격 HEAD → origin·pushurl →
// hc-hooks pre-push·core.hooksPath → checkout --detach → hc-read-orig), 표식 .hc-job은 readCopyOwn과 같은 세 줄
func rcMake(t *testing.T) rcFix {
	t.Helper()
	G, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := rcFix{G: G, R: G + "/repo", root: G + "/tmproot"}
	f.job = f.root + "/" + rcName
	f.rc = f.job + "/rc"
	j2Git(t, G, "init", "-q", "--bare", "-b", "main", G+"/origin.git")
	j2Git(t, G, "clone", "-q", G+"/origin.git", f.R)
	os.WriteFile(f.R+"/a.txt", []byte("a\n"), 0o644)
	os.MkdirAll(f.R+"/sub", 0o755)
	os.WriteFile(f.R+"/sub/b.txt", []byte("b\n"), 0o644)
	j2Git(t, f.R, "add", "a.txt", "sub/b.txt")
	j2Git(t, f.R, "commit", "-q", "-m", "base")
	j2Git(t, f.R, "push", "-q", "origin", "HEAD:main")
	j2Git(t, f.R, "fetch", "-q", "origin")
	j2Git(t, f.R, "remote", "set-head", "origin", "main")
	j2Git(t, f.R, "checkout", "-q", "-b", "lane")
	os.WriteFile(f.R+"/a.txt", []byte("lane\n"), 0o644)
	j2Git(t, f.R, "commit", "-q", "-am", "lane")

	s := j2Git(t, f.R, "rev-parse", "-q", "--verify", "HEAD^{commit}")
	g := j2Git(t, f.R, "rev-parse", "--path-format=absolute", "--git-common-dir")
	os.MkdirAll(f.job, 0o700)
	j2Git(t, f.job, "init", "-q", f.rc)
	os.WriteFile(f.rc+"/.git/objects/info/alternates", []byte(g+"/objects\n"), 0o644)
	refs := j2Git(t, f.R, "for-each-ref", "--format=%(if)%(symref)%(then)%(else)update %(refname) %(objectname)%(end)", "refs/heads", "refs/remotes", "refs/tags")
	var upd []string // sed '/^$/d'
	for _, l := range strings.Split(refs, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			upd = append(upd, l)
		}
	}
	c := exec.Command("git", "-C", f.rc, "update-ref", "--stdin")
	c.Env, c.Stdin = j2GitEnv(), strings.NewReader(strings.Join(upd, "\n")+"\n")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("update-ref: %v %s", err, out)
	}
	syms := j2Git(t, f.R, "for-each-ref", "--format=%(if)%(symref)%(then)%(refname) %(symref)%(end)", "refs/remotes")
	for _, l := range strings.Split(syms, "\n") {
		if x, y, ok := strings.Cut(strings.TrimSpace(l), " "); ok {
			j2Git(t, f.rc, "symbolic-ref", x, y)
		}
	}
	j2Git(t, f.rc, "remote", "add", "origin", j2Git(t, f.R, "config", "--get", "remote.origin.url"))
	j2Git(t, f.rc, "config", "remote.origin.pushurl", jobtmp.ReadNoPush)
	os.MkdirAll(f.rc+"/.git/hc-hooks", 0o755)
	os.WriteFile(f.rc+"/.git/hc-hooks/pre-push", []byte("#!/bin/sh\nexit 1\n"), 0o755)
	j2Git(t, f.rc, "config", "core.hooksPath", f.rc+"/.git/hc-hooks")
	j2Git(t, f.rc, "-c", "advice.detachedHead=false", "checkout", "-q", "--detach", s)
	os.WriteFile(f.rc+"/.git/hc-read-orig", []byte(f.R+"\nrefs/heads/lane "+s+"\n"), 0o644)

	now := time.Now()
	f.term = map[string]any{"address": "w9", "name": "audit-x", "cwd": f.rc, "created_ms": float64(now.UnixMilli() - 2000)}
	rcMark(t, f, "w9", "audit-x", now.Unix())
	f.ls = `{"terminals":[{"address":"w9","name":"audit-x","state":"live","cwd":"` + f.rc + `"}]}`
	return f
}

func rcMark(t *testing.T, f rcFix, addr, name string, at int64) {
	t.Helper()
	if err := os.WriteFile(f.job+"/"+jobtmp.Marker, []byte(addr+"\n"+name+"\n"+strconv.FormatInt(at, 10)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 기존 규칙의 회귀: 깨끗한 사본도 unlanded(cherry +)가 참 — 착지 전 커밋으로 R2를 못 탄다
func TestReadCopyUnlandedBefore(t *testing.T) {
	f := rcMake(t)
	if !unlanded(f.rc, j2HcExecGit) {
		t.Fatal("사본 HEAD가 사본 origin/main보다 앞서는데 unlanded가 거짓 — 재현 실패")
	}
	if out := j2Git(t, f.rc, "count-objects", "-v"); !zeroObjects(out) {
		t.Fatalf("만든 사본의 고유 객체가 0이 아님:\n%s", out)
	}
}

func TestReadCopyHeldClean(t *testing.T) {
	f := rcMake(t)
	if ok, why := readCopyHeld(f.term, f.root, withLs(f.ls)); !ok || why != "" {
		t.Fatalf("깨끗한 사본: (%v, %q) — (true, \"\") 아님", ok, why)
	}
	// 하위 폴더에서 띄움·무시된 메타(.omc/)는 남길 까닭 아님(운영 실측 꼴)
	os.WriteFile(f.rc+"/.git/info/exclude", []byte(".omc/\n"), 0o644)
	os.MkdirAll(f.rc+"/.omc/state", 0o755)
	os.WriteFile(f.rc+"/.omc/state/x.json", []byte("{}"), 0o644)
	f.term["cwd"] = f.rc + "/sub"
	if ok, why := readCopyHeld(f.term, f.root, withLs(f.ls)); !ok {
		t.Fatalf("하위 폴더·무시된 .omc: %q", why)
	}
	// 원본 가지를 지워도 객체는 원본에 있다(실측 사례 — 원본 branch --contains HEAD 비어 있음)
	j2Git(t, f.R, "checkout", "-q", "main")
	j2Git(t, f.R, "branch", "-q", "-D", "lane")
	if ok, why := readCopyHeld(f.term, f.root, withLs(f.ls)); !ok {
		t.Fatalf("원본 가지 지운 뒤: %q", why)
	}
}

// 사본 꼴이 아니면 (false, "") — 일반 worker는 지금 규칙 그대로
func TestReadCopyHeldNotCopy(t *testing.T) {
	f := rcMake(t)
	other := rcMake(t) // 뿌리 밖 같은 꼴 <다른곳>/aB3xY9/rc
	os.MkdirAll(f.job+"/rcx", 0o755)
	cases := map[string]struct{ cwd, root string }{
		"일반 저장소":      {f.R, f.root},
		"뿌리 밖 같은 꼴":   {other.rc, f.root},
		"둘째 마디 rc 아님": {f.job + "/rcx", f.root},
		"뿌리 자신":       {f.job, f.root},
		"상대 경로":       {"tmproot/" + rcName + "/rc", f.root},
		"뿌리 빈 값":      {f.rc, ""},
	}
	for n, c := range cases {
		f.term["cwd"] = c.cwd
		if ok, why := readCopyHeld(f.term, c.root, withLs(f.ls)); ok || why != "" {
			t.Errorf("%s: (%v, %q) — (false, \"\") 아님", n, ok, why)
		}
	}
	// 지우는 중 꼴 <6글자>.rm
	os.Rename(f.job, f.job+jobtmp.DyingSuffix)
	f.term["cwd"] = f.job + jobtmp.DyingSuffix + "/rc"
	if ok, why := readCopyHeld(f.term, f.root, withLs(f.ls)); ok || why != "" {
		t.Errorf("dying: (%v, %q)", ok, why)
	}
}

func TestReadCopyHeldKeeps(t *testing.T) {
	cases := map[string]func(t *testing.T, f *rcFix){
		"로컬 추가 커밋": func(t *testing.T, f *rcFix) {
			os.WriteFile(f.rc+"/c.txt", []byte("c\n"), 0o644)
			j2Git(t, f.rc, "add", "c.txt")
			j2Git(t, f.rc, "commit", "-q", "-m", "local")
		},
		"stash": func(t *testing.T, f *rcFix) {
			os.WriteFile(f.rc+"/a.txt", []byte("stash\n"), 0o644)
			j2Git(t, f.rc, "stash", "-q")
		},
		"추적 파일 수정":  func(_ *testing.T, f *rcFix) { os.WriteFile(f.rc+"/a.txt", []byte("x\n"), 0o644) },
		"추적 안 된 파일": func(_ *testing.T, f *rcFix) { os.WriteFile(f.rc+"/sub/new.txt", []byte("n\n"), 0o644) },
		"멈춘 git 작업": func(_ *testing.T, f *rcFix) { os.WriteFile(f.rc+"/.git/MERGE_HEAD", []byte("x\n"), 0o644) },
		".qa 보관물": func(_ *testing.T, f *rcFix) {
			os.WriteFile(f.rc+"/.git/info/exclude", []byte(".qa/\n"), 0o644)
			os.MkdirAll(f.rc+"/sub/.qa", 0o755)
			os.WriteFile(f.rc+"/sub/.qa/r.txt", []byte("r\n"), 0o644)
		},
		"원본 유실":         func(_ *testing.T, f *rcFix) { os.Rename(f.R, f.R+".gone") },
		"alternates 없음": func(_ *testing.T, f *rcFix) { os.Remove(f.rc + "/.git/objects/info/alternates") },
		"alternates 두 줄": func(_ *testing.T, f *rcFix) {
			p := f.rc + "/.git/objects/info/alternates"
			b, _ := os.ReadFile(p)
			os.WriteFile(p, append(b, []byte(f.G+"/origin.git/objects\n")...), 0o644)
		},
		"pushurl 다름":      func(t *testing.T, f *rcFix) { j2Git(t, f.rc, "config", "remote.origin.pushurl", f.G+"/origin.git") },
		"hc-read-orig 없음": func(_ *testing.T, f *rcFix) { os.Remove(f.rc + "/.git/hc-read-orig") },
		"표식 주소 다름":        func(t *testing.T, f *rcFix) { rcMark(t, *f, "w8", "audit-x", time.Now().Unix()) },
		"표식 이름 다름":        func(t *testing.T, f *rcFix) { rcMark(t, *f, "w9", "audit-y", time.Now().Unix()) },
		"표식 초가 생성 앞": func(t *testing.T, f *rcFix) {
			rcMark(t, *f, "w9", "audit-x", int64(f.term["created_ms"].(float64))/1000-5)
		},
		"표식 없음":         func(_ *testing.T, f *rcFix) { os.Remove(f.job + "/" + jobtmp.Marker) },
		"created_ms 없음": func(_ *testing.T, f *rcFix) { delete(f.term, "created_ms") },
		".git 심볼릭 링크": func(t *testing.T, f *rcFix) {
			if err := os.Rename(f.rc+"/.git", f.job+"/gitdir"); err != nil {
				t.Fatal(err)
			}
			os.Symlink(f.job+"/gitdir", f.rc+"/.git")
		},
		"다른 live 터미널이 씀": func(_ *testing.T, f *rcFix) {
			f.ls = `{"terminals":[{"address":"w9","state":"live","cwd":"` + f.rc + `"},{"address":"w7","state":"live","cwd":"` + f.rc + `/sub"}]}`
		},
		"hc ls 실패": func(_ *testing.T, f *rcFix) { f.ls = "" },
	}
	for n, mut := range cases {
		t.Run(n, func(t *testing.T) {
			f := rcMake(t)
			mut(t, &f)
			if ok, why := readCopyHeld(f.term, f.root, withLs(f.ls)); ok || why == "" {
				t.Fatalf("(%v, %q) — 남김(false·까닭) 아님", ok, why)
			} else {
				t.Logf("까닭: %s", why)
			}
		})
	}
	// git 실패(hc exec 실패) — 모름이면 남김
	f := rcMake(t)
	fail := func(d time.Duration, env []string, name string, args ...string) result {
		if name == "hc" && len(args) > 0 && args[0] == "exec" {
			return result{rc: 1, errs: "error: cannot reach the core"}
		}
		return withLs(f.ls)(d, env, name, args...)
	}
	if ok, why := readCopyHeld(f.term, f.root, fail); ok || why == "" {
		t.Fatalf("hc exec 실패: (%v, %q)", ok, why)
	}
}
