package verified

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/gitx"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	o, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, o)
	}
	return strings.TrimSpace(string(o))
}

// fakeTool: 열쇠 모드가 부르는 go의 대역을 PATH 앞에 둔다. 값은 환경 변수 FAKE_*로 시험마다 바꾼다(FAKE_FAIL이 있으면 실패).
// 실제 go처럼 GOTOOLCHAIN이 local이 아니면 지금 폴더 go.mod의 toolchain 줄이 판을 고르고, local이면 그 기계 판 그대로.
// 실제 출력 꼴: `go env GOVERSION GOOS GOARCH` = 세 줄(go1.27.4 · linux · amd64)
func fakeTool(t *testing.T, d string) {
	bin := d + "/bin"
	os.MkdirAll(bin, 0o777)
	os.WriteFile(bin+"/go", []byte("#!/bin/sh\n[ -n \"${FAKE_FAIL-}\" ] && exit 1\n[ \"$*\" = \"env GOVERSION GOOS GOARCH\" ] || exit 2\n"+
		"v=$FAKE_GOVERSION\nif [ \"${GOTOOLCHAIN-}\" != local ]; then tc=$(sed -n 's/^toolchain //p' go.mod 2>/dev/null); [ -n \"$tc\" ] && v=$tc; fi\n"+
		"printf '%s\\n%s\\n%s\\n' \"$v\" \"$FAKE_GOOS\" \"$FAKE_GOARCH\"\n"), 0o777)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for k, v := range map[string]string{"FAKE_GOVERSION": "go1.27.4", "FAKE_GOOS": "linux", "FAKE_GOARCH": "amd64", "FAKE_FAIL": "",
		"GOTOOLCHAIN": "auto", "BASH_ENV": ""} {
		t.Setenv(k, v)
	}
}

// realScript: 이 저장소의 검증 스크립트(열쇠 모드를 실물로 시험한다 — 정상 모드는 부르지 않는다)
func realScript(t *testing.T) []byte {
	b, err := os.ReadFile("../../" + Script)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fixture: 임시 bare 원격과 클론 둘(a·b). a에 이 저장소 검증 스크립트(열쇠 모드)와 go.mod가 든 커밋(Go 저장소)
func fixture(t *testing.T) (a, b, tree string) {
	src := realScript(t)
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"HOME": d, "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"} {
		t.Setenv(k, v)
	}
	git(t, d, "init", "-q", "--bare", "-b", "main", d+"/o.git")
	a, b = d+"/a", d+"/b"
	git(t, d, "init", "-q", "-b", "main", a)
	os.MkdirAll(a+"/.claude", 0o777)
	os.WriteFile(a+"/.claude/herdr-verify.sh", src, 0o777)
	os.WriteFile(a+"/go.mod", []byte("module x\n"), 0o666)
	fakeTool(t, d)
	git(t, a, "add", "-A")
	git(t, a, "commit", "-qm", "base")
	git(t, a, "remote", "add", "origin", d+"/o.git")
	git(t, a, "push", "-q", "origin", "main")
	git(t, d, "clone", "-q", d+"/o.git", b)
	return a, b, git(t, a, "rev-parse", "HEAD^{tree}")
}

func TestRecordLookup(t *testing.T) {
	a, b, tree := fixture(t)
	if _, st := Lookup(b, tree, io.Discard); st != gitx.No {
		t.Fatalf("기록 전 Lookup = %v, 기대 없음", st)
	}
	if st := Record(a, Rec{Tree: tree, Machine: "box", At: 100}, io.Discard); st != gitx.Yes {
		t.Fatalf("Record = %v", st)
	}
	// 다른 클론(기록 객체가 없음)에서 찾는다 — 받아 와서 본다
	r, st := Lookup(b, tree, io.Discard)
	if st != gitx.Yes || r.Machine != "box" || r.At != 100 || r.Tree != tree {
		t.Fatalf("Lookup = %+v %v", r, st)
	}
	blob := git(t, a, "rev-parse", "HEAD:.claude/herdr-verify.sh")
	if r.Script != blob || r.Tool != "go1.27.4/linux/amd64" {
		t.Fatalf("script·tool = %s %s, 기대 %s go1.27.4/linux/amd64", r.Script, r.Tool, blob)
	}
	// 두 번째 기록은 있는 것을 그대로(덮지 않음)
	if st := Record(a, Rec{Tree: tree, Machine: "other", At: 200}, io.Discard); st != gitx.Yes {
		t.Fatalf("두 번째 Record = %v", st)
	}
	if r, _ := Lookup(b, tree, io.Discard); r.Machine != "box" {
		t.Fatalf("두 번째 기록이 덮었다: %+v", r)
	}
	was := git(t, a, "ls-remote", "origin", Prefix+tree)
	was, _, _ = strings.Cut(was, "\t")
	if !Remove(a, tree, was, io.Discard) {
		t.Fatal("Remove 실패")
	}
	if _, st := Lookup(b, tree, io.Discard); st != gitx.No {
		t.Fatalf("지운 뒤 Lookup = %v", st)
	}
}

// 기록 제목이 다른 트리를 말하거나 스크립트 blob이 다르면 없음
func TestLookupRejectsMismatch(t *testing.T) {
	a, b, tree := fixture(t)
	bad := Rec{Tree: tree, Script: strings.Repeat("0", 40), Tool: "go1.27.4/linux/amd64", Machine: "box", At: 1}
	c := git(t, a, "commit-tree", tree, "-m", bad.Message())
	git(t, a, "push", "-q", "origin", c+":"+Prefix+tree)
	if _, st := Lookup(b, tree, io.Discard); st != gitx.No {
		t.Fatalf("blob 다른 기록 Lookup = %v, 기대 없음", st)
	}
	// 트리가 다른 커밋을 그 이름에 둠
	et := git(t, a, "hash-object", "-t", "tree", "-w", "/dev/null")
	c2 := git(t, a, "commit-tree", et, "-m", Rec{Tree: tree, Script: strings.Repeat("1", 40), Tool: "go1.27.4/linux/amd64", Machine: "x", At: 1}.Message())
	git(t, a, "push", "-q", "-f", "origin", c2+":"+Prefix+tree)
	if _, st := Lookup(b, tree, io.Discard); st != gitx.No {
		t.Fatalf("트리 다른 기록 Lookup = %v, 기대 없음", st)
	}
}

// 원격을 못 보면 모름(없음으로 읽지 않는다)
func TestLookupUnknown(t *testing.T) {
	_, b, tree := fixture(t)
	git(t, b, "remote", "set-url", "origin", "/nonexistent/o.git")
	if _, st := Lookup(b, tree, io.Discard); st != gitx.Unknown {
		t.Fatalf("원격 없음 Lookup = %v, 기대 모름", st)
	}
}

// 검증 스크립트가 없는 트리는 기록하지 않는다
func TestRecordNoScript(t *testing.T) {
	a, _, _ := fixture(t)
	et := git(t, a, "hash-object", "-t", "tree", "-w", "/dev/null")
	if st := Record(a, Rec{Tree: et, Machine: "box", At: 1}, io.Discard); st != gitx.No {
		t.Fatalf("스크립트 없는 Record = %v, 기대 없음", st)
	}
}

func TestParse(t *testing.T) {
	r := Rec{Tree: strings.Repeat("a", 40), Script: strings.Repeat("b", 40), Tool: "go1.27.4/linux/amd64", Machine: "m", At: 5}
	got, ok := Parse(r.Message() + "\n\n본문")
	if !ok || got != r {
		t.Fatalf("Parse = %+v %v", got, ok)
	}
	// 옛 꼴(tool 없음)은 읽되 열쇠가 빈 값 — 건너뛰기에 쓰지 않는다(Lookup)
	old := "herdr-verified tree=" + r.Tree + " script=" + r.Script + " machine=m at=5"
	if got, ok := Parse(old); !ok || got.Tool != "" || got.Machine != "m" {
		t.Fatalf("옛 꼴 Parse = %+v %v", got, ok)
	}
	for _, bad := range []string{"", "herdr-verified tree=x", "other tree=" + r.Tree, strings.Replace(r.Message(), "at=5", "at=x", 1),
		strings.Replace(r.Message(), "tool=go1.27.4/linux/amd64", "tool=", 1), r.Message() + " tool=x"} {
		if _, ok := Parse(bad); ok {
			t.Errorf("Parse(%q) ok", bad)
		}
	}
}

// 툴체인 열쇠(ht-verified-key): 같은 트리·스크립트라도 GOVERSION·GOOS·GOARCH가 다르면 건너뛰지 않는다(없음), 같으면 있음
func TestLookupToolKey(t *testing.T) {
	a, b, tree := fixture(t)
	if st := Record(a, Rec{Tree: tree, Machine: "mac", At: 1}, io.Discard); st != gitx.Yes {
		t.Fatalf("Record = %v", st)
	}
	if _, st := Lookup(b, tree, io.Discard); st != gitx.Yes {
		t.Fatalf("같은 열쇠 Lookup = %v, 기대 있음", st)
	}
	for _, c := range []struct{ k, v string }{{"FAKE_GOVERSION", "go1.28.0"}, {"FAKE_GOOS", "darwin"}, {"FAKE_GOARCH", "arm64"}} {
		t.Run(c.k, func(t *testing.T) {
			t.Setenv(c.k, c.v)
			if _, st := Lookup(b, tree, io.Discard); st != gitx.No {
				t.Fatalf("%s=%s Lookup = %v, 기대 없음", c.k, c.v, st)
			}
		})
	}
	// 열쇠가 다른 기계의 통과는 기록을 새 열쇠로 다시 쓴다(못 쓰면 그 통과가 모름이 된다) — 그 뒤 그 열쇠에서 있음
	t.Setenv("FAKE_GOOS", "darwin")
	if st := Record(a, Rec{Tree: tree, Machine: "mac2", At: 2}, io.Discard); st != gitx.Yes {
		t.Fatalf("열쇠 다른 기록 위 Record = %v, 기대 있음(다시 씀)", st)
	}
	if r, st := Lookup(b, tree, io.Discard); st != gitx.Yes || r.Tool != "go1.27.4/darwin/amd64" || r.Machine != "mac2" {
		t.Fatalf("다시 쓴 뒤 Lookup = %+v %v", r, st)
	}
	// 같은 열쇠의 기록은 덮지 않는다(먼저 쓴 것 그대로)
	if st := Record(a, Rec{Tree: tree, Machine: "mac3", At: 3}, io.Discard); st != gitx.Yes {
		t.Fatalf("같은 열쇠 두 번째 Record = %v", st)
	}
	if r, _ := Lookup(b, tree, io.Discard); r.Machine != "mac2" {
		t.Fatalf("같은 열쇠 기록을 덮었다: %+v", r)
	}
}

// 열쇠를 못 읽으면 모름 — 건너뛰지 않고(Lookup 모름), 기록도 쓰지 않는다
func TestToolUnknown(t *testing.T) {
	a, b, tree := fixture(t)
	if st := Record(a, Rec{Tree: tree, Machine: "box", At: 1}, io.Discard); st != gitx.Yes {
		t.Fatalf("Record = %v", st)
	}
	t.Setenv("FAKE_FAIL", "1")
	if _, st := Lookup(b, tree, io.Discard); st != gitx.Unknown {
		t.Fatalf("열쇠 못 읽음 Lookup = %v, 기대 모름", st)
	}
	_, b2, tree2 := fixture(t)
	t.Setenv("FAKE_FAIL", "1")
	if st := Record(b2, Rec{Tree: tree2, Machine: "box", At: 1}, io.Discard); st != gitx.Unknown {
		t.Fatalf("열쇠 못 읽음 Record = %v, 기대 모름", st)
	}
	if o := git(t, b2, "ls-remote", "origin", Prefix+tree2); o != "" {
		t.Fatalf("열쇠 못 읽었는데 기록이 생겼다: %s", o)
	}
}

// 옛 꼴 기록(tool 없음)은 건너뛰기에 쓰지 않는다. 다음 통과가 새 꼴로 다시 쓴다
// Passed(병합기 추측 통과 판정, ht-crossos-verify-upprobe): Lookup과 같고, tool=NoKey 기록은 그 트리 스크립트에 열쇠 모드가 없을 때만 있음.
// 열쇠 모드 있는 스크립트에 NoKey 기록·다른 열쇠·옛 꼴은 없음, 열쇠를 못 읽으면 모름
func TestPassed(t *testing.T) {
	a, b, tree := fixture(t)
	blob := git(t, a, "rev-parse", "HEAD:.claude/herdr-verify.sh")
	put := func(tool string) {
		c := git(t, a, "commit-tree", tree, "-m", "herdr-verified tree="+tree+" script="+blob+tool+" machine=x at=1")
		git(t, a, "push", "-q", "-f", "origin", c+":"+Prefix+tree)
	}
	if st := Passed(b, tree, io.Discard); st != gitx.No {
		t.Fatalf("기록 없음 Passed = %v", st)
	}
	for _, c := range []struct{ tool, why string }{{" tool=-", "열쇠 모드 있는 스크립트의 NoKey 기록"}, {" tool=go1.0/plan9/mips", "다른 열쇠"}, {"", "옛 꼴"}} {
		put(c.tool)
		if st := Passed(b, tree, io.Discard); st != gitx.No {
			t.Fatalf("%s Passed = %v, 기대 없음", c.why, st)
		}
	}
	git(t, a, "push", "-q", "origin", ":"+Prefix+tree)
	if st := Record(a, Rec{Tree: tree, Machine: "mac", At: 1}, io.Discard); st != gitx.Yes {
		t.Fatalf("Record = %v", st)
	}
	if st := Passed(b, tree, io.Discard); st != gitx.Yes {
		t.Fatalf("같은 열쇠 Passed = %v", st)
	}
	if r, st := PassedRec(b, tree, io.Discard); st != gitx.Yes || r.Tool == "" || r.Tool == NoKey {
		t.Fatalf("같은 열쇠 PassedRec = %+v %v, 기대 열쇠 있음", r, st)
	}
	t.Setenv("FAKE_FAIL", "1")
	if st := Passed(b, tree, io.Discard); st != gitx.Unknown {
		t.Fatalf("열쇠 못 읽음 Passed = %v, 기대 모름", st)
	}
	// 열쇠 모드 없는 스크립트: PassedRec은 있음이되 r.Tool == NoKey로 착지 건너뛰기 불가임을 알린다
	t.Setenv("FAKE_FAIL", "")
	os.WriteFile(a+"/.claude/herdr-verify.sh", []byte("#!/bin/sh\nexit 0\n"), 0o777)
	git(t, a, "commit", "-qam", "nokey script")
	git(t, a, "push", "-q", "origin", "main")
	git(t, b, "fetch", "-q", "origin", "main")
	nkTree := git(t, a, "rev-parse", "HEAD^{tree}")
	if st := Record(a, Rec{Tree: nkTree, Machine: "mac", At: 2}, io.Discard); st != gitx.Yes {
		t.Fatalf("NoKey Record = %v", st)
	}
	if r, st := PassedRec(b, nkTree, io.Discard); st != gitx.Yes || r.Tool != NoKey {
		t.Fatalf("NoKey PassedRec = %+v %v, 기대 tool=%s", r, st, NoKey)
	}
}

func TestLookupOldForm(t *testing.T) {
	a, b, tree := fixture(t)
	blob := git(t, a, "rev-parse", "HEAD:.claude/herdr-verify.sh")
	c := git(t, a, "commit-tree", tree, "-m", "herdr-verified tree="+tree+" script="+blob+" machine=old at=1")
	git(t, a, "push", "-q", "origin", c+":"+Prefix+tree)
	if _, st := Lookup(b, tree, io.Discard); st != gitx.No {
		t.Fatalf("옛 꼴 Lookup = %v, 기대 없음", st)
	}
	if st := Record(a, Rec{Tree: tree, Machine: "new", At: 2}, io.Discard); st != gitx.Yes {
		t.Fatalf("옛 꼴 위 Record = %v, 기대 있음", st)
	}
	if r, st := Lookup(b, tree, io.Discard); st != gitx.Yes || r.Machine != "new" || r.Tool == "" {
		t.Fatalf("다시 쓴 뒤 Lookup = %+v %v", r, st)
	}
}

// 감사 atpgak7 중간 1(지휘 결정 — 검증 스크립트가 열쇠를 낸다): 열쇠는 검증이 실제 쓰는 환경의 판이다. 이 저장소 검증은 GOTOOLCHAIN=local을
// 고정하니, go.mod에 그 기계보다 새 toolchain 줄이 생겨도 열쇠는 그 기계 판(바깥에서 auto로 짐작하면 toolchain 줄의 판이 적혀 거짓 일치)
func TestToolScriptKeyLocal(t *testing.T) {
	a, b, _ := fixture(t)
	os.WriteFile(a+"/go.mod", []byte("module x\n\ntoolchain go1.30.0\n"), 0o666)
	git(t, a, "commit", "-qam", "toolchain")
	git(t, a, "push", "-q", "origin", "main")
	git(t, b, "pull", "-q", "origin", "main")
	tree := git(t, a, "rev-parse", "HEAD^{tree}")
	if k, st := Tool(b, tree, io.Discard); st != gitx.Yes || k != "go1.27.4/linux/amd64" {
		t.Fatalf("toolchain 줄 트리 Tool = %q %v, 기대 그 기계 판 go1.27.4/linux/amd64(검증은 local)", k, st)
	}
	if st := Record(a, Rec{Tree: tree, Machine: "v", At: 1}, io.Discard); st != gitx.Yes {
		t.Fatalf("Record = %v", st)
	}
	t.Setenv("FAKE_GOVERSION", "go1.26.0") // 다른 기계 판 — toolchain 줄이 같아도 다름
	if _, st := Lookup(b, tree, io.Discard); st != gitx.No {
		t.Fatalf("그 기계 판 다름 Lookup = %v, 기대 없음", st)
	}
}

// 열쇠는 그 트리의 검증 스크립트가 낸다 — 꺼내 둔 클론의 스크립트·go.mod가 아니라(감사 atpg7hm 중간 1: 일꾼은 클론에서 Record를 부른다)
func TestToolFromTreeScript(t *testing.T) {
	a, b, old := fixture(t)
	src := strings.Replace(string(realScript(t)), "printf '%s\\n' \"$k_\"", "printf '%s\\n' \"new-$k_\"", 1)
	if !strings.Contains(src, "new-$k_") {
		t.Fatal("열쇠 줄을 못 찾았다 — 검증 스크립트 열쇠 모드 꼴이 바뀌었나")
	}
	os.WriteFile(a+"/.claude/herdr-verify.sh", []byte(src), 0o777)
	git(t, a, "commit", "-qam", "script")
	git(t, a, "push", "-q", "origin", "main")
	git(t, b, "pull", "-q", "origin", "main")
	cur := git(t, a, "rev-parse", "HEAD^{tree}")
	if k, st := Tool(a, old, io.Discard); st != gitx.Yes || k != "go1.27.4/linux/amd64" {
		t.Fatalf("옛 트리 Tool(클론은 새 커밋) = %q %v", k, st)
	}
	git(t, b, "checkout", "-q", "HEAD~1") // 반대: 클론은 옛 커밋, 트리는 새 것
	if k, st := Tool(b, cur, io.Discard); st != gitx.Yes || k != "new-go1.27.4/linux/amd64" {
		t.Fatalf("새 트리 Tool(클론은 옛 커밋) = %q %v", k, st)
	}
}

// 열쇠 모드가 없는 스크립트(옛 판·다른 저장소)는 부르지 않는다(부르면 전체 검증이 돈다) — 열쇠 없음. 통과 기록은 tool=-로 쓰되
// 착지는 그 기록으로 건너뛰지 않는다
func TestToolNoKeyMode(t *testing.T) {
	a, b, _ := fixture(t)
	os.WriteFile(a+"/.claude/herdr-verify.sh", []byte("#!/bin/bash\ntouch \"$HOME/ran\"\nexit 0\n"), 0o777)
	git(t, a, "commit", "-qam", "old script")
	git(t, a, "push", "-q", "origin", "main")
	git(t, b, "pull", "-q", "origin", "main")
	tree := git(t, a, "rev-parse", "HEAD^{tree}")
	if k, st := Tool(b, tree, io.Discard); st != gitx.No || k != "" {
		t.Fatalf("열쇠 모드 없는 Tool = %q %v, 기대 없음", k, st)
	}
	if _, err := os.Stat(os.Getenv("HOME") + "/ran"); err == nil {
		t.Fatal("열쇠 모드 없는 스크립트를 돌렸다(전체 검증이 돌았을 것)")
	}
	if st := Record(a, Rec{Tree: tree, Machine: "v", At: 1}, io.Discard); st != gitx.Yes {
		t.Fatalf("열쇠 없는 Record = %v, 기대 있음(tool=-)", st)
	}
	rc := strings.Fields(git(t, a, "ls-remote", "origin", Prefix+tree))[0]
	if !strings.Contains(git(t, a, "cat-file", "commit", rc), " tool=- ") {
		t.Fatal("통과 기록에 tool=- 가 없다")
	}
	if _, st := Lookup(b, tree, io.Discard); st != gitx.No {
		t.Fatalf("tool=- 기록 Lookup = %v, 기대 없음", st)
	}
}

// 로그인 셸·bash 시작 파일이 표준 출력에 무엇을 섞어도 끝 표식 앞 마지막 줄만 읽는다(감사 atpg7hm 낮음 3)
func TestToolNoise(t *testing.T) {
	_, b, tree := fixture(t)
	env := os.Getenv("HOME") + "/bashenv"
	os.WriteFile(env, []byte("echo '어서 오세요'\necho '두 번째 줄'\n"), 0o666)
	t.Setenv("BASH_ENV", env)
	if k, st := Tool(b, tree, io.Discard); st != gitx.Yes || k != "go1.27.4/linux/amd64" {
		t.Fatalf("섞인 출력 Tool = %q %v", k, st)
	}
}
