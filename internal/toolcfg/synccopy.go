package toolcfg

// herdr-sync가 깐 사본(재감사 3-다·대기열 M16): 설정 원본은 한 기계(개인 설정 저장소 클론)에만 있고, 다른 기계의 같은 경로는 herdr-sync가
// 깐 사본이다 — 그 기계 ~/.local/state/herdr-sync/base.tsv(첫 칸 = 집 기준 경로, 기계마다 마지막으로 써 준 판)에 적힌다. 사본에 쓴 줄은
// 원본에 안 남고 다음 배포에서 「충돌」로 서거나 덮인다. 원본 기계(base.tsv에 없음)와 herdr-sync를 안 쓰는 설치는 사본이 아니다

import (
	"os"
	"path/filepath"
	"strings"
)

// SyncCopy: 경로 p가 이 기계에 herdr-sync가 깐 사본인가. base.tsv가 없거나 못 읽으면 아니다(지금처럼 쓴다)
func SyncCopy(p string) bool {
	h, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(h, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	b, err := os.ReadFile(filepath.Join(h, ".local/state/herdr-sync/base.tsv"))
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	for _, l := range strings.Split(string(b), "\n") {
		if k, _, _ := strings.Cut(l, "\t"); k == rel {
			return true
		}
	}
	return false
}
