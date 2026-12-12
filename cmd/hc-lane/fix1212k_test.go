package main

// ht-audit-fix-1212 묶음 K의 단위·바이너리 시험: K5 gc 착지 패치 비교는 공백까지(--verbatim) · G1-1 번들 착지도 검증 없이는 push하지 않음 ·
// G1-2 번들 push 실패 까닭을 보이고 동시 push(원격이 움직임)만 다시, 착지 표식을 못 두면 성공으로 끝내지 않음 · 번들 길도 물려받은 검증 환경을 지움 ·
// G1-4 실은 파일 목록은 작업 트리 밖(..·절대) 경로를 싣지 않고, 거두기는 git 조회 실패를 「추적 안 됨」으로 읽지 않음

import (
	"archive/tar"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/cksum"
)

func fx12git(t *testing.T, dir string, a ...string) string {
	t.Helper()
	c := exec.Command("git", a...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	b, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", a, err, b)
	}
	return strings.TrimSpace(string(b))
}

func fx12write(t *testing.T, p, s string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), mode); err != nil {
		t.Fatal(err)
	}
}

// K5: 공백만 다른 두 커밋은 「착지와 패치 같음」이 아니다(docs/hc-lane/gc.md — 공백만 다른 변경은 안 들어감)
func TestKGcPatchWhitespace(t *testing.T) {
	d := t.TempDir()
	fx12git(t, d, "init", "-q", "-b", "main")
	fx12git(t, d, "commit", "-q", "--allow-empty", "-m", "base")
	fx12git(t, d, "branch", "fork")
	fx12write(t, d+"/f", "a b\n", 0o644)
	fx12git(t, d, "add", "f")
	fx12git(t, d, "commit", "-qm", "landed")
	landed := fx12git(t, d, "rev-parse", "HEAD")
	fx12git(t, d, "checkout", "-q", "-b", "lane", "fork")
	fx12write(t, d+"/f", "a  b\n", 0o644)
	fx12git(t, d, "add", "f")
	fx12git(t, d, "commit", "-qm", "lane")
	lane := fx12git(t, d, "rev-parse", "HEAD")
	fx12git(t, d, "checkout", "-q", "-b", "same", "fork")
	fx12write(t, d+"/f", "a b\n", 0o644)
	fx12git(t, d, "add", "f")
	fx12git(t, d, "commit", "-qm", "same")
	same := fx12git(t, d, "rev-parse", "HEAD")
	oldRepo, oldOn, oldCore, oldSets := repo, on, core, gcPidSets
	defer func() { repo, on, core, gcPidSets = oldRepo, oldOn, oldCore, oldSets }()
	repo, on, core, gcPidSets = d, "", "", map[string]map[string]bool{}
	if gcSamePatch(lane, landed) {
		t.Fatal("공백만 다른 레인 커밋을 착지와 패치 같음으로 봄 — 그 가지·작업 트리를 지울 수 있다")
	}
	if !gcSamePatch(same, landed) {
		t.Fatal("내용이 같은(문맥만 다른) 레인 커밋은 착지와 패치 같음이어야")
	}
}

// fx12bundle: 번들 착지 시험 저장소(origin·clone, 원격 HEAD 있음). verify가 빈 값이면 검증 스크립트 없이
func fx12bundle(t *testing.T, verify string) (origin, clone string) {
	t.Helper()
	d := t.TempDir()
	origin, clone = d+"/origin.git", d+"/repo"
	fx12git(t, d, "init", "-q", "--bare", "-b", "main", origin)
	fx12git(t, d, "clone", "-q", origin, clone)
	fx12write(t, clone+"/a.txt", "init\n", 0o644)
	if verify != "" {
		fx12write(t, clone+"/.claude/herdr-verify.sh", verify, 0o755)
	}
	fx12git(t, clone, "add", "-A")
	fx12git(t, clone, "commit", "-qm", "init")
	fx12git(t, clone, "push", "-q", "origin", "HEAD:main")
	fx12git(t, clone, "fetch", "-q", "origin")
	fx12git(t, clone, "remote", "set-head", "origin", "main")
	fx12write(t, clone+"/sub.txt", "part1\n", 0o644)
	fx12git(t, clone, "add", "sub.txt")
	fx12git(t, clone, "commit", "-qm", "sub-a: 일")
	return origin, clone
}

// fx12land: 바이너리로 번들 착지(hc-lane land) — 종료 코드와 합친 출력
func fx12land(t *testing.T, bin, clone string, extra ...string) (int, string) {
	t.Helper()
	d := t.TempDir()
	c := exec.Command(bin, "land")
	c.Dir = clone
	c.Env = append(os.Environ(), "HOME="+d, "XDG_STATE_HOME="+d+"/st", "XDG_DATA_HOME="+d+"/data", "HC_TERMINAL_ID=", "HC_LANE=sub-a",
		"HC_LANE_BUNDLE=feat-x", "HC_LANE_LEASE=", "HC_LANE_MGON_WAITS=0", "PATH="+fx12fakeHC(t)+":"+os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	c.Env = append(c.Env, extra...)
	o, err := c.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0, string(o)
	case errors.As(err, &ee):
		return ee.ExitCode(), string(o)
	}
	t.Fatalf("land 실행: %v", err)
	return -1, ""
}

// fx12fakeHC: 실제 hc에 닿지 않게 PATH 앞에 둘 폴더(hc는 늘 실패)
func fx12fakeHC(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	fx12write(t, d+"/hc", "#!/bin/sh\nexit 1\n", 0o755)
	return d
}

// G1-1·G1-2: 번들 착지의 검증·push 실패
func TestGBundleVerifyPush(t *testing.T) {
	bin := buildLane(t, t.TempDir())
	t.Run("검증 스크립트 없음", func(t *testing.T) {
		origin, clone := fx12bundle(t, "")
		rc, o := fx12land(t, bin, clone)
		if rc == 0 || strings.Contains(fx12show(origin), "sub.txt") || !strings.Contains(o, "herdr-verify.sh") {
			t.Fatalf("검증 스크립트 없이 번들에 push함(일반 착지와 반대): rc %d\n%s", rc, o)
		}
	})
	t.Run("검증 건너뛰기 환경", func(t *testing.T) {
		origin, clone := fx12bundle(t, "#!/bin/sh\nexit 1\n")
		rc, o := fx12land(t, bin, clone, "HERDR_BUNDLE_SKIP_VERIFY=1")
		if rc == 0 || strings.Contains(fx12show(origin), "sub.txt") {
			t.Fatalf("HERDR_BUNDLE_SKIP_VERIFY=1로 실패하는 검증을 건너뛰고 push함: rc %d\n%s", rc, o)
		}
	})
	t.Run("원격 거절은 까닭을 보이고 다시 하지 않음", func(t *testing.T) {
		origin, clone := fx12bundle(t, "#!/bin/sh\nexit 0\n")
		fx12git(t, origin, "update-ref", "refs/heads/bundle/feat-x", "main") // 번들은 이미 있다 — 이 레인의 올리기만 거절
		fx12write(t, origin+"/hooks/pre-receive", "#!/bin/sh\nwhile read o n r; do case $r in refs/heads/bundle/*) echo '시험-원격-거절' >&2; exit 1 ;; esac; done\nexit 0\n", 0o755)
		rc, o := fx12land(t, bin, clone)
		if rc == 0 || !strings.Contains(o, "시험-원격-거절") || strings.Contains(o, "동시 push 재시도") {
			t.Fatalf("push 거절의 까닭을 버리고 「동시 push 재시도」로 되풀이: rc %d\n%s", rc, o)
		}
	})
	t.Run("착지 표식을 못 두면 성공으로 끝내지 않음", func(t *testing.T) {
		origin, clone := fx12bundle(t, "#!/bin/sh\nexit 0\n")
		fx12write(t, origin+"/hooks/pre-receive", "#!/bin/sh\nwhile read o n r; do case $r in refs/hc-landed/*) echo '표식-거절' >&2; exit 1 ;; esac; done\nexit 0\n", 0o755)
		rc, o := fx12land(t, bin, clone)
		if rc != 75 || !strings.Contains(fx12show(origin), "sub.txt") {
			t.Fatalf("착지 표식 push 실패를 성공(0)으로 보고: rc %d\n%s", rc, o)
		}
		os.Remove(origin + "/hooks/pre-receive")
		rc, o = fx12land(t, bin, clone)
		if rc != 0 || !fx12hasPrefix(origin, "refs/hc-landed/sub-a/") {
			t.Fatalf("같은 줄을 다시 부르면 표식을 두고 끝나야: rc %d\n%s", rc, o)
		}
	})
}

// 감사 1차 G1-1: 검증 스크립트가 추적 파일을 고쳐 통과하면(작업 트리 ≠ 보낼 커밋) 번들에도 보내지 않는다 — 일반 착지(tclean 「검증 뒤」)와 같다
func TestKBundleVerifyDirty(t *testing.T) {
	bin := buildLane(t, t.TempDir())
	origin, clone := fx12bundle(t, "#!/bin/sh\necho fixed >sub.txt\nexit 0\n")
	rc, o := fx12land(t, bin, clone)
	if rc == 0 || strings.Contains(fx12show(origin), "sub.txt") || !strings.Contains(o, "검증이 추적 파일") {
		t.Fatalf("검증이 추적 파일을 고쳐 통과했는데 검증 안 된 커밋을 번들에 push함: rc %d\n%s", rc, o)
	}
}

// 감사 1차 G1-2: 표식 push 실패(75) 뒤 그사이 다른 하위 레인이 번들에 넣어도, 같은 줄을 다시 부르면 표식·착지 보고는 이 레인이 넣은 커밋
func TestKBundleMarkOwn(t *testing.T) {
	bin := buildLane(t, t.TempDir())
	origin, clone := fx12bundle(t, "#!/bin/sh\nexit 0\n")
	fx12write(t, origin+"/hooks/pre-receive", "#!/bin/sh\nwhile read o n r; do case $r in refs/hc-landed/*) echo '표식-거절' >&2; exit 1 ;; esac; done\nexit 0\n", 0o755)
	if rc, o := fx12land(t, bin, clone); rc != 75 {
		t.Fatalf("표식 거절은 75: rc %d\n%s", rc, o)
	}
	own := fx12git(t, clone, "rev-parse", "HEAD")
	os.Remove(origin + "/hooks/pre-receive")
	other := t.TempDir() + "/other"
	fx12git(t, filepath.Dir(other), "clone", "-q", "-b", "bundle/feat-x", origin, other)
	fx12write(t, other+"/o.txt", "o\n", 0o644)
	fx12git(t, other, "add", "o.txt")
	fx12git(t, other, "commit", "-qm", "sub-b: 다른 하위 레인")
	fx12git(t, other, "push", "-q", "origin", "HEAD:bundle/feat-x")
	rc, o := fx12land(t, bin, clone)
	marks, _ := exec.Command("git", "--git-dir", origin, "for-each-ref", "--format=%(objectname)", "refs/hc-landed/sub-a/").Output()
	if rc != 0 || strings.TrimSpace(string(marks)) != own {
		t.Fatalf("다시 부른 뒤 착지 표식이 이 레인 커밋(%s)이 아님: %q rc %d\n%s", own, marks, rc, o)
	}
}

func fx12show(origin string) string {
	o, _ := exec.Command("git", "--git-dir", origin, "ls-tree", "-r", "--name-only", "refs/heads/bundle/feat-x").Output()
	return string(o)
}

func fx12hasPrefix(origin, pre string) bool {
	o, _ := exec.Command("git", "--git-dir", origin, "for-each-ref", "--format=%(refname)", pre).Output()
	return strings.TrimSpace(string(o)) != ""
}

// 열린 질문: 번들 길도 물려받은 검증 환경(HERDR_VERIFIED_TREE·HERDR_VERIFY_GATE 등)을 검증 스크립트에 넘기지 않는다(specTreeTake)
func TestKBundleClearsEnv(t *testing.T) {
	dump := filepath.Join(t.TempDir(), "env")
	origin, clone := fx12bundle(t, "#!/bin/sh\nenv | grep '^HERDR_' >\""+dump+"\"\nexit 0\n")
	_ = origin
	oldRepo, oldBref, oldRemote, oldBase := repo, bref, remote, base
	repo, bref, remote, base = clone, "origin/main", true, "main"
	defer func() { repo, bref, remote, base = oldRepo, oldBref, oldRemote, oldBase }()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(clone); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fx12fakeHC(t)+":"+os.Getenv("PATH"))
	for k, v := range map[string]string{"XDG_DATA_HOME": t.TempDir(), "XDG_STATE_HOME": t.TempDir(), "HC_LANE": "sub-a", "HC_LANE_BUNDLE": "feat-x",
		"HC_LANE_LEASE": "", "GIT_CONFIG_NOSYSTEM": "1", "GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t",
		"HERDR_VERIFIED_TREE": "0123", "HERDR_VERIFY_GATE": "/x/gate", "HERDR_SPEC_TREE": "0456", "HERDR_VERIFY_PARTS_FROM": "/x/parts"} {
		t.Setenv(k, v)
	}
	if rc := bundleLand("feat-x"); rc != 0 {
		t.Fatalf("bundleLand 종료 %d", rc)
	}
	got := string(func() []byte { b, _ := os.ReadFile(dump); return b }())
	for _, k := range []string{"HERDR_VERIFIED_TREE", "HERDR_VERIFY_GATE", "HERDR_SPEC_TREE", "HERDR_VERIFY_PARTS_FROM"} {
		if strings.Contains(got, k+"=") {
			t.Fatalf("번들 검증이 물려받은 %s 를 받음:\n%s", k, got)
		}
	}
	if !strings.Contains(got, "HERDR_BUNDLE_FAST=1") {
		t.Fatalf("빠른 검증 표시가 없음:\n%s", got)
	}
}

// 감사 2차 K1: -z 출력의 추적 안 된 경로 — 빈칸·따옴표·한글 이름 그대로, 이름 바꿈 칸 뒤의 옛 경로는 경로로 세지 않음
func TestKUntrackedZ(t *testing.T) {
	st := "?? .qa/d/Screen Shot 1.png\x00 M a.go\x00R  new.go\x00?? old.go\x00?? .qa/따옴\"표.txt\x00?? 화면 기록.mov\x00"
	got := strings.Join(untrackedZ(st), "|")
	if got != ".qa/d/Screen Shot 1.png|.qa/따옴\"표.txt|화면 기록.mov" {
		t.Fatalf("추적 안 된 경로: %q", got)
	}
}

// G1-4 ①: 목록에는 작업 트리 안 상대 경로만
func TestKCarryManifestInside(t *testing.T) {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, n := range []string{".qa/ok.txt", "../out.txt", "/abs.txt", ".qa/../../up.txt", ".qa/a/../b.txt"} {
		if tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: 1, Typeflag: tar.TypeReg}) != nil {
			t.Fatal("tar")
		}
		tw.Write([]byte("x"))
	}
	tw.Close()
	m, err := carryManifest(bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m, "\t.qa/ok.txt\n") || strings.Contains(m, "out.txt") || strings.Contains(m, "abs.txt") || strings.Contains(m, "up.txt") || strings.Contains(m, "b.txt") {
		t.Fatalf("목록에 작업 트리 밖(또는 .. 마디) 경로가 실림:\n%s", m)
	}
}

// G1-4 ②: 거두기 — 옛 목록의 .. 경로는 건드리지 않고, git 조회가 실패(종료 1 아님)하면 지우지 않고 실패로
func TestKCarryDropScript(t *testing.T) {
	d := t.TempDir()
	w := d + "/wt"
	if err := os.MkdirAll(w, 0o755); err != nil {
		t.Fatal(err)
	}
	fx12git(t, w, "init", "-q", "-b", "main")
	fx12git(t, w, "commit", "-q", "--allow-empty", "-m", "base")
	gd := fx12git(t, w, "rev-parse", "--absolute-git-dir")
	fx12write(t, d+"/outside.txt", "o\n", 0o644)
	fx12write(t, w+"/.qa/in.txt", "i\n", 0o644)
	man := cksum.Space([]byte("o\n")) + "\t../outside.txt\n" + cksum.Space([]byte("i\n")) + "\t.qa/in.txt\n"
	fx12write(t, gd+"/"+carryList, man, 0o644)
	if o, err := exec.Command("sh", "-c", carryDropScript, "hc-lane", w).CombinedOutput(); err != nil {
		t.Fatalf("거두기: %v %s", err, o)
	}
	if _, err := os.Stat(d + "/outside.txt"); err != nil {
		t.Fatal("목록의 .. 경로로 작업 트리 밖 파일을 지움")
	}
	if _, err := os.Stat(w + "/.qa/in.txt"); err == nil {
		t.Fatal("작업 트리 안 바뀌지 않은 실은 파일은 거둬야")
	}
	// 색인이 깨져 git ls-files가 128로 실패 — 「추적 안 됨」(1)으로 읽고 지우면 안 된다
	fx12write(t, w+"/.qa/in.txt", "i\n", 0o644)
	fx12write(t, gd+"/index", "깨진 색인", 0o644)
	o, err := exec.Command("sh", "-c", carryDropScript, "hc-lane", w).CombinedOutput()
	if err == nil {
		t.Fatalf("git 조회 실패인데 거두기가 성공으로 끝남: %s", o)
	}
	if _, err := os.Stat(w + "/.qa/in.txt"); err != nil {
		t.Fatal("git 조회 실패를 「추적 안 됨」으로 읽고 지움")
	}
}
