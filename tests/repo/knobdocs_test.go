package repo_test

// 손잡이 저장 파일(~/.local/state/herdr-ops/knobs.tsv)은 제어 기계(대기열이 도는 기계)에 있다 — 정본 docs/ops/knobs.md·control-host.md.
// 지휘 기계와 제어 기계가 갈린 설치에서는 「지휘 맥」이 틀린 자리를 가리키니, 저장 파일·잠깐 값을 말하는 문서 줄은
// 그 자리를 「지휘 맥」으로 적지 않는다(감사 atpg8j3 낮음 2 — docs/hc-sweep/wt-reap.md). docs/audit/(감사 기록)는 밖이다.

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"herdr-tools/internal/clitest"
)

var knobStoreWords = regexp.MustCompile(`저장 파일|잠깐 값|herdr-ops/knobs\.tsv`)

// knobStoreDocProblems: docs 아래 .md에서 저장 파일·잠깐 값과 「지휘 맥」이 같은 줄에 있는 자리(없으면 nil)
func knobStoreDocProblems(root string) []string {
	var bad []string
	docs := filepath.Join(root, "docs")
	err := filepath.WalkDir(docs, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == filepath.Join(docs, "audit") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".md") {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<16), 1<<20)
		rel, _ := filepath.Rel(root, p)
		for n := 1; sc.Scan(); n++ {
			if l := sc.Text(); strings.Contains(l, "지휘 맥") && knobStoreWords.MatchString(l) {
				bad = append(bad, fmt.Sprintf("%s:%d 저장 파일 자리를 「지휘 맥」으로 적음 — 제어 기계(docs/ops/control-host.md)로", rel, n))
			}
		}
		return sc.Err()
	})
	if err != nil {
		return append(bad, "docs를 못 읽음: "+err.Error())
	}
	return bad
}

func TestKnobStoreDocs(t *testing.T) {
	for _, p := range knobStoreDocProblems(clitest.Root(t)) {
		t.Error(p)
	}
}

func TestKnobStoreDocsSelf(t *testing.T) {
	R := t.TempDir()
	clitest.Put(t, R+"/docs/a/ok.md", "저장 파일(`~/.local/state/herdr-ops/knobs.tsv` — 제어 기계)\n지휘 맥에서 빌드한다\n")
	clitest.Put(t, R+"/docs/audit/old.md", "저장 파일 — 지휘 맥만\n")
	if p := knobStoreDocProblems(R); p != nil {
		t.Fatalf("맞는 문서인데 문제 %q", p)
	}
	clitest.Put(t, R+"/docs/b/bad.md", "첫 줄\n`hc-fill knob set`은 지휘 맥 저장 파일이라\n지휘 맥 잠깐 값\n")
	p := knobStoreDocProblems(R)
	if len(p) != 2 || !strings.HasPrefix(p[0], filepath.Join("docs", "b", "bad.md")+":2 ") || !strings.HasPrefix(p[1], filepath.Join("docs", "b", "bad.md")+":3 ") {
		t.Fatalf("틀린 줄 둘을 못 잡음: %q", p)
	}
}
