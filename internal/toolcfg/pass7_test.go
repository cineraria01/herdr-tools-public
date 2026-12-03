package toolcfg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepoLineUnicodeSpaceNoPanic(t *testing.T) {
	dir := t.TempDir()
	// \u00a0(NBSP)·\v·\f는 strings.Fields가 공백으로 가르지만 strings.IndexAny(s, " \t")는 -1을 돌려 패닉했다
	content := "repo\u00a0proj\u00a0m1\u00a0/path/to/repo\n"
	if err := os.WriteFile(filepath.Join(dir, "hc-fill.tsv"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := RepoLine(dir, "proj", "m1")
	if err != nil {
		t.Fatalf("RepoLine err: %v", err)
	}
	if got != "/path/to/repo" {
		t.Errorf("RepoLine = %q, want /path/to/repo", got)
	}
}
