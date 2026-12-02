package toolcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// RepoLine: hc-fill repoOf와 같은 줄을 고른다 — 프로젝트·기계가 맞는 첫 줄, 경로의 빈칸은 그대로, 줄이 없으면 빈 값
func TestRepoLine(t *testing.T) {
	d := t.TempDir()
	if p, err := RepoLine(d, "app", "box"); p != "" || err != nil {
		t.Fatalf("파일 없음: %q %v", p, err)
	}
	conf := "# repo app box /no\nrepo app other /o\nrepo  app\tbox   /src/my app  \nrepo app box /second\nrepo app\n"
	if err := os.WriteFile(filepath.Join(d, "hc-fill.tsv"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{{"app", "box", "/src/my app"}, {"app", "other", "/o"}, {"app", "none", ""}, {"x", "box", ""}} {
		if p, err := RepoLine(d, c[0], c[1]); p != c[2] || err != nil {
			t.Errorf("%s@%s = %q %v, 바람 %q", c[0], c[1], p, err, c[2])
		}
	}
	// hc-fill과 같은 규칙인지 — 그 함수 글이 바뀌면 여기서 실패(둘을 함께 맞춘다)
	b, err := os.ReadFile("../../cmd/hc-fill/conf.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `f[0] == "repo" && f[1] == p && f[2] == m {
			return restAfter(l, 3)`) {
		t.Error("hc-fill repoOf 규칙이 바뀌었다 — internal/toolcfg RepoLine을 맞춘다")
	}
}
