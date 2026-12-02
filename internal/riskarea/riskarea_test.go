package riskarea

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOf(t *testing.T) {
	for in, want := range map[string]string{
		"cmd/hc-lane/land.go":             "착지 관문",
		"cmd/hc-lane/landpush.go":         "착지 관문",
		"cmd/hc-lane/guard.go":            "착지 관문",
		"cmd/hc-lane/logs.go":             "루프의 눈",
		"internal/oplog/oplog.go":         "루프의 눈",
		"cmd/hc-merger/culprit.go":        "병합기",
		"hc-merger":                       "병합기",
		"cmd/hc-sweep/orphans.go":         "hc-sweep 닫기·지우기·고아 거두기",
		"./cmd/herdr-sync/start.go":       "herdr-sync",
		"herdr-settings-merge":            "herdr-sync",
		"launchd/com.x.plist":             "launchd",
		"cmd/herdr-tools-publish/main.go": "publish",
		"cmd/hc-history/ingest.go":        "",
		"cmd/hc-lane/launch.go":           "",
		"hc-fill":                         "",
		"":                                "",
	} {
		if got := Of(in); got != want {
			t.Errorf("Of(%q) = %q, 바람 %q", in, got, want)
		}
	}
}

// 표의 경로 머리가 저장소에 실제로 있다(폴더·파일 이름이 바뀌면 영역이 조용히 빠지지 않게)
func TestPathsExist(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, a := range Areas {
		for _, p := range a.Paths {
			if strings.HasSuffix(p, "/") {
				if st, err := os.Stat(filepath.Join(root, p)); err != nil || !st.IsDir() {
					t.Errorf("%s: 폴더 %s 없음", a.Name, p)
				}
				continue
			}
			m, _ := filepath.Glob(filepath.Join(root, p) + "*")
			if len(m) == 0 {
				t.Errorf("%s: %s* 파일 없음", a.Name, p)
			}
		}
	}
}
