package main

// 전수조사 Stage 4(31~35) 회귀 시험 — 조각(agent.sh) 쓰기·백업, 모음의 git rm·스냅샷, 이 기계 이름 대상

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"herdr-tools/internal/cksum"
)

// a4Agent: 맥 조각 하나를 HOME=h·입력 in으로(base는 고치지 않음)
func a4Agent(t *testing.T, h, in string, args ...string) int {
	t.Helper()
	t.Setenv("HOME", h)
	return runIn(macCmd("-", args...), strings.NewReader(in), nil)
}

func a4Sig(s, x string) string { return cksum.Dot([]byte(s)) + "." + x }

func a4Put(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(p[:strings.LastIndexByte(p, '/')], 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func a4Read(p string) string { b, _ := os.ReadFile(p); return string(b) }

// 31: 한 실행(같은 시각 STAMP) 안에서 같은 파일을 두 번 쓰거나 쓴 뒤 지워도 bak/에는 처음 원본이 남는다(다중 대상 줄)
func TestAgentBakKeepsFirstOriginal(t *testing.T) {
	h := t.TempDir()
	k := ".claude/docs/a.md"
	a4Put(t, h+"/"+k, "orig\n")
	for _, v := range []string{"v1\n", "v2\n"} {
		if rc := a4Agent(t, h, v, "w", k, "-", a4Sig(v, "-"), "S"); rc != 0 {
			t.Fatalf("w %q: 종료 %d", v, rc)
		}
	}
	bak := h + "/.local/state/herdr-sync/bak/S/" + k
	if got := a4Read(bak); got != "orig\n" {
		t.Fatalf("두 번 쓴 뒤 백업 = %q, 처음 원본이어야", got)
	}
	if rc := a4Agent(t, h, "", "d", k, "S"); rc != 0 {
		t.Fatalf("d 종료 %d", rc)
	}
	if got := a4Read(bak); got != "orig\n" {
		t.Fatalf("쓴 뒤 지운 백업 = %q, 처음 원본이어야", got)
	}
	if _, err := os.Lstat(h + "/" + k); err == nil {
		t.Fatal("지웠는데 파일이 남았다")
	}
}

// 33: 새 기계 — 지침 본문(#body)을 받을 파일이 아직 없으면 표식 줄로 바탕을 만들어 조각을 넣는다
func TestAgentBodyWithoutBase(t *testing.T) {
	h := t.TempDir()
	body := "본문 1\n"
	if rc := a4Agent(t, h, body, "w", ".claude/CLAUDE.md#body", "-", a4Sig(body, "-"), "S"); rc != 0 {
		t.Fatalf("w #body 종료 %d", rc)
	}
	if got := a4Read(h + "/.claude/CLAUDE.md"); got != "<!-- User customizations -->\n"+body {
		t.Fatalf("만든 지침 = %q", got)
	}
	// 표식 없는 파일이 이미 있으면 그대로 실패(덮지 않는다)
	a4Put(t, h+"/.codex/x.md", "남의 것\n")
	if rc := a4Agent(t, h, body, "w", ".codex/x.md#body", "-", a4Sig(body, "-"), "S"); rc == 0 || a4Read(h+"/.codex/x.md") != "남의 것\n" {
		t.Fatalf("표식 없는 파일을 덮었다: 종료 %d", rc)
	}
}

// 33: 대상이 끊긴 심볼릭 링크여도 쓰기가 실패하지 않는다(링크를 새 파일로 바꾼다). 살아 있는 링크는 가리키는 파일에 쓴다
func TestAgentBrokenLink(t *testing.T) {
	h := t.TempDir()
	k := ".claude/docs/a.md"
	if err := os.MkdirAll(h+"/.claude/docs", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(h+"/gone/a.md", h+"/"+k); err != nil {
		t.Fatal(err)
	}
	if rc := a4Agent(t, h, "new\n", "w", k, "-", a4Sig("new\n", "-"), "S"); rc != 0 {
		t.Fatalf("끊긴 링크 w 종료 %d", rc)
	}
	if fi, err := os.Lstat(h + "/" + k); err != nil || !fi.Mode().IsRegular() || a4Read(h+"/"+k) != "new\n" {
		t.Fatalf("끊긴 링크 자리: %v %v %q", fi, err, a4Read(h+"/"+k))
	}
	a4Put(t, h+"/real/b.md", "old\n")
	if err := os.Symlink(h+"/real/b.md", h+"/.claude/docs/b.md"); err != nil {
		t.Fatal(err)
	}
	if rc := a4Agent(t, h, "b2\n", "w", ".claude/docs/b.md", "-", a4Sig("b2\n", "-"), "S"); rc != 0 || a4Read(h+"/real/b.md") != "b2\n" {
		t.Fatalf("살아 있는 링크: 종료 %d, 가리키는 파일 %q", rc, a4Read(h+"/real/b.md"))
	}
}

// a4Repo: 파일 하나를 커밋한 git 저장소
func a4Repo(t *testing.T, files ...string) string {
	t.Helper()
	d := t.TempDir()
	for _, f := range files {
		a4Put(t, d+"/"+f, f+"\n")
	}
	for _, a := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", d}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", a, err, out)
		}
	}
	return d
}

// 31: 같은 저장소 파일을 여러 줄(대상만 다른 sync.list 줄)이 맡으면 지움 모음에서 git rm이 두 번 불린다 — 둘째도 성공
func TestCollectFileDupRm(t *testing.T) {
	d := a4Repo(t, "x.md")
	u := unit{k: ".claude/x.md", r: "x.md", d: d}
	for n := 0; n < 2; n++ {
		if why := collectFile(u, "-", ""); why != "" {
			t.Fatalf("%d번째 git rm: %s", n+1, why)
		}
	}
}

// 32: 모음은 앞서 잰(개인 값 검사가 읽은) 스냅샷을 저장소에 쓴다 — 그 사이 맥 파일이 바뀌어도 서명과 본문이 어긋나지 않게
func TestCollectFileSnapshot(t *testing.T) {
	oldU, oldT, oldH, oldS := U, TMP, home, STATE
	t.Cleanup(func() { U, TMP, home, STATE = oldU, oldT, oldH, oldS })
	d := a4Repo(t, "a.md")
	TMP, home, STATE = t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	U = []unit{{k: "a.md", r: "a.md", d: d}}
	a4Put(t, home+"/a.md", "one\n")
	want := macsig(0, a4Sig("one\n", "-"))
	a4Put(t, home+"/a.md", "two\n")
	if why := collectFile(U[0], want, macval(0)); why != "" {
		t.Fatal(why)
	}
	if got := a4Read(d + "/a.md"); got != "one\n" || want != a4Sig("one\n", "-") {
		t.Fatalf("저장소 = %q 서명 %s — 스냅샷(one)과 그 서명이어야", got, want)
	}
}

// 34: 바이너리 줄 대상에 이 기계 이름(옛 이름 「맥」 포함)을 적어도 OS를 모르는 기계로 보지 않는다(릴리스를 보류하지 않음)
func TestUnknownTargetsLocal(t *testing.T) {
	old := LOCAL
	t.Cleanup(func() { LOCAL = old })
	LOCAL = "here"
	u := unknownTargets([]binUnit{{"a", "here,x"}, {"b", "맥"}, {"c", "y"}}, map[string]string{"x": "Linux"})
	if strings.Join(u, ",") != "y" {
		t.Fatalf("unknownTargets = %v, want [y]", u)
	}
}
