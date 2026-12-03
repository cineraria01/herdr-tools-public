package toolcfg

// 프로젝트 → 그 기계의 저장소 폴더(대기열 설정 hc-fill.tsv의 「repo <프로젝트> <기계> <경로>」 줄). hc-fill 밖의 도구가 같은 줄을 읽는 한 곳
// (2026-12-03 ht-history-notes — hc-history notes가 착지 커밋에 노트를 붙일 이 기계 저장소). 규칙은 hc-fill conf.go repoOf와 같다:
// 첫 칸 repo·프로젝트·기계가 맞는 첫 줄의 넷째 칸부터 끝까지(앞뒤 공백 뗌)

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"unicode"
)

// RepoLine: 설정 폴더 dir의 hc-fill.tsv에서 프로젝트 p·기계 m의 저장소 경로. 파일·줄이 없으면 "". 못 읽으면 오류
func RepoLine(dir, p, m string) (string, error) {
	f := dir + "/hc-fill.tsv"
	b, err := os.ReadFile(f)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("저장소 줄을 읽지 못했다 (%s): %w", f, err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		x := strings.Fields(l)
		if len(x) < 4 || x[0] != "repo" || x[1] != p || x[2] != m {
			continue
		}
		s := strings.TrimLeftFunc(l, unicode.IsSpace)
		for range 3 {
			i := strings.IndexFunc(s, unicode.IsSpace)
			if i < 0 {
				return "", nil
			}
			s = strings.TrimLeftFunc(s[i:], unicode.IsSpace)
		}
		return strings.TrimRightFunc(s, unicode.IsSpace), nil
	}
	return "", nil
}
