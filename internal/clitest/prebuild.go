package clitest

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// PrebuiltBinDirEnv: 저장소 검증(tests/repo/verify)이 cmd/* 도구를 한 번 지어 조각들과 공유하는 폴더.
// 시험 프로세스가 뜰 때 한 번 읽어 Isolate가 환경을 줄인 뒤에도 쓴다(buildOverlay와 같은 방식).
const PrebuiltBinDirEnv = "HERDR_VERIFY_BINDIR"

var (
	prebuiltDir  = os.Getenv(PrebuiltBinDirEnv)
	prebuiltLink = os.Link // 시험 고리(다른 파일 시스템 EXDEV 폴백 검증용)
)

// linkOrCopyPrebuilt: 사전 빌드 폴더에 현재 모듈 루트(.root 일치)의 <name> 바이너리가 있고 overlay가 꺼져 있으면
// 이 시험 프로세스의 binDir/<name>(out)에 하드링크(실패 시 파일 복사 + 0755)로 꽂아 넣는다.
// 심볼릭 링크는 쓰지 않는다 — os.Executable() 경로가 binDir/<name>으로 유지되어야 곁 도구 탐색 계약이 같다.
func linkOrCopyPrebuilt(root, out, name string) bool {
	if prebuiltDir == "" || buildOverlay != "" {
		return false
	}
	wantRoot, err := os.ReadFile(filepath.Join(prebuiltDir, ".root"))
	if err != nil {
		return false
	}
	absRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		absRoot, err = filepath.Abs(root)
		if err != nil {
			return false
		}
	}
	if strings.TrimSpace(string(wantRoot)) != absRoot {
		return false
	}
	src := filepath.Join(prebuiltDir, name)
	st, err := os.Stat(src)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	if err := prebuiltLink(src, out); err == nil {
		return true
	}
	return copyExec(src, out) == nil
}

// copyExec: src 일반 파일을 out에 실행 권한(0755)으로 복사한다
func copyExec(src, out string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	w, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, in); err != nil {
		w.Close()
		os.Remove(out) //nolint:errcheck // 반쪽 파일 정리
		return err
	}
	if err := w.Close(); err != nil {
		os.Remove(out) //nolint:errcheck // 반쪽 파일 정리
		return err
	}
	return os.Chmod(out, 0o755)
}
