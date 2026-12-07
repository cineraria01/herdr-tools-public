package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/verified"
)

// ht-crossos-verify-upprobe(2026-12-08): specLoad는 refs/herdr/verified/<트리> 참조가 「있다」만으로 추측 통과(specPass)로 읽었다 —
// 리눅스 워커가 올린 기록(tool=…/linux/amd64)이 있으면 맥 병합기는 맥 추측 일꾼이 도는 중인데도 가벼운 착지(specLandFast)를 불렀고,
// 착지(hc-lane land verifiedEnv)는 열쇠 불일치로 병합기 기계에서 31분 직접 검증했다. 통과는 착지와 같은 판정(verified.Lookup)으로만,
// 열쇠 모드 없는 저장소의 tool=NoKey 기록은 Record 계약대로 그대로 통과
func TestSpecLoadVerifiedNeedsMatchingKey(t *testing.T) {
	d := t.TempDir()
	origin, clone := filepath.Join(d, "o.git"), filepath.Join(d, "c")
	for k, v := range map[string]string{"HOME": d, "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_AUTHOR_NAME": "t",
		"GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t", "BASH_ENV": ""} {
		t.Setenv(k, v)
	}
	g := func(dir string, a ...string) string {
		t.Helper()
		c := exec.Command("git", a...)
		c.Dir = dir
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	g(d, "init", "-q", "--bare", "-b", "main", origin)
	g(d, "clone", "-q", origin, clone)
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(clone); err != nil {
		t.Fatal(err)
	}
	oldRK := rk
	defer func() { rk = oldRK }()
	rk = map[string]string{}

	// lane: 검증 스크립트 본문으로 트리 하나를 만들고 그 트리의 추측(spec, state=run)과 일꾼 시작 표식을 원격에 올린다
	n := 0
	lane := func(script string) (tree, blob string) {
		n++
		os.MkdirAll(clone+"/.claude", 0o755)
		os.WriteFile(clone+"/.claude/herdr-verify.sh", []byte(script), 0o755)
		os.WriteFile(clone+"/a.txt", []byte(strings.Repeat("a", n)+"\n"), 0o644)
		g(clone, "add", "-A")
		g(clone, "commit", "-qm", "lane")
		tree, blob = g(clone, "rev-parse", "HEAD^{tree}"), g(clone, "rev-parse", "HEAD:.claude/herdr-verify.sh")
		id := specID("p"+tree[:8], "k")
		cm := g(clone, "commit-tree", tree, "-m", specMsg("p"+tree[:8], "k", "mini-m6-3", time.Now().Unix(), "run"))
		g(clone, "push", "-q", "origin", cm+":"+specRefs+id, cm+":"+specStarts+id)
		return tree, blob
	}
	state := func(tree string) specState {
		t.Helper()
		qs := g(clone, "ls-remote", "origin")
		m := &M{qs: qs}
		c, ok := m.specLoad()
		if !ok {
			t.Fatal("specLoad 실패")
		}
		for _, r := range c.rows {
			if r.tree == tree {
				return r.state
			}
		}
		t.Fatalf("트리 %s 의 추측 줄이 없다", tree)
		return 0
	}

	// 열쇠 모드 저장소: 다른 툴체인 열쇠(리눅스 워커)의 기록이 먼저 있다 — 맥 일꾼이 도는 중이면 기다린다(specRun)
	keyed := "#!/bin/sh\nif [ -n \"${HERDR_VERIFY_KEY-}\" ]; then echo go1.27.4/darwin/arm64; exit 0; fi\nexit 0\n"
	tree, blob := lane(keyed)
	lin := g(clone, "commit-tree", tree, "-m", "herdr-verified tree="+tree+" script="+blob+" tool=go1.27.4/linux/amd64 machine=hyeongsu-wsl at=1")
	g(clone, "push", "-q", "origin", lin+":"+verified.Prefix+tree)
	if st := state(tree); st != specRun {
		t.Fatalf("다른 열쇠 기록인데 state=%v — 도는 중(specRun)이어야", st)
	}
	// 일꾼 끊김 판정(specNoResult)도 같은 규칙 — 다른 열쇠 기록은 그 추측의 결과가 아니다(있다고 읽으면 죽은 일꾼을 상한까지 기다린다)
	id := specID("p"+tree[:8], "k")
	sc := g(clone, "ls-remote", "origin", specRefs+id)[:40]
	if !specNoResult(&specRow{id: id, commit: sc, tree: tree}) {
		t.Fatal("다른 열쇠 기록을 추측 결과로 읽었다(specNoResult=false)")
	}
	// 옛 꼴(열쇠 칸 없음)·다른 스크립트 blob도 통과가 아니다
	old := g(clone, "commit-tree", tree, "-m", "herdr-verified tree="+tree+" script="+blob+" machine=x at=1")
	g(clone, "push", "-q", "-f", "origin", old+":"+verified.Prefix+tree)
	if st := state(tree); st != specRun {
		t.Fatalf("옛 꼴 기록인데 state=%v", st)
	}
	other := g(clone, "commit-tree", tree, "-m", "herdr-verified tree="+tree+" script="+strings.Repeat("e", 40)+" tool=go1.27.4/darwin/arm64 machine=x at=1")
	g(clone, "push", "-q", "-f", "origin", other+":"+verified.Prefix+tree)
	if st := state(tree); st != specRun {
		t.Fatalf("다른 스크립트 기록인데 state=%v", st)
	}
	// 맥 일꾼의 통과가 그 기록을 본 값 lease로 덮어쓰면(같은 열쇠) 통과
	g(clone, "push", "-q", "-f", "origin", lin+":"+verified.Prefix+tree)
	if st := verified.Record(".", verified.Rec{Tree: tree, Machine: "mini-m6-3", At: 2}, io.Discard); st != gitx.Yes {
		t.Fatalf("Record(다른 열쇠 기록 덮어쓰기) = %v", st)
	}
	g(clone, "fetch", "-q", "origin", verified.Prefix+tree)
	if rec := g(clone, "log", "-1", "--format=%s", "FETCH_HEAD"); !strings.Contains(rec, "tool=go1.27.4/darwin/arm64") {
		t.Fatalf("덮어쓴 기록이 이 기계 열쇠가 아니다: %s", rec)
	}
	if st := state(tree); st != specPass {
		t.Fatalf("같은 열쇠로 덮어쓴 뒤 state=%v — 통과(specPass)여야", st)
	}
	if specNoResult(&specRow{id: id, commit: sc, tree: tree}) {
		t.Fatal("같은 열쇠 기록이 있는데 결과 없음으로 읽었다")
	}

	// 열쇠 모드 없는 저장소: tool=NoKey 기록은 그대로 추측 통과(Record 계약 — 착지는 건너뛰지 않는다)
	tree2, _ := lane("#!/bin/sh\nexit 0\n")
	if st := verified.Record(".", verified.Rec{Tree: tree2, Machine: "mini-m6-3", At: 3}, io.Discard); st != gitx.Yes {
		t.Fatalf("Record(NoKey) = %v", st)
	}
	if st := state(tree2); st != specPass {
		t.Fatalf("열쇠 모드 없는 저장소의 NoKey 기록인데 state=%v — 통과여야", st)
	}
	if _, st := verified.Lookup(".", tree2, io.Discard); st != gitx.No {
		t.Fatalf("NoKey 기록으로 착지 건너뛰기(Lookup)가 %v — 없음이어야", st)
	}
}
