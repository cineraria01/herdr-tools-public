package repo_test

// 저장소 뿌리에서 `go build ./cmd/<도구>`가 남기는 바이너리는 무시한다(2026-12-02 ht-lane-stop-first — 레인이 상태 줄을 그대로 커밋 경로로
// 넘겨 6.8MB hc-sweep 바이너리가 커밋에 섞였다, 착지 전에 뺌). cmd/<도구>마다 뿌리 .gitignore에 「/<도구>」 줄이 있어야 한다

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"herdr-tools/internal/clitest"
)

func TestRootBinIgnored(t *testing.T) {
	root := clitest.Root(t)
	b, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	ents, err := os.ReadDir(filepath.Join(root, "cmd"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !slices.Contains(lines, "/"+e.Name()) {
			t.Errorf("cmd/%s 바이너리가 뿌리 .gitignore에 없다 — 「/%s」 줄을 더하라(go build ./cmd/%s 산출물이 커밋에 섞이지 않게)", e.Name(), e.Name(), e.Name())
		}
	}
}
