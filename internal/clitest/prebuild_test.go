package clitest

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// withBinState: Bin 전역 상태와 prebuiltDir·buildOverlay·linkFile을 격리해 시험 뒤 원복한다
func withBinState(t *testing.T) {
	t.Helper()
	binMu.Lock()
	oDir, oErr, oDone := binDir, binErr, binDone
	oPre, oOv, oLink := prebuiltDir, buildOverlay, prebuiltLink
	binDir = ""
	binErr = map[string]error{}
	binDone = map[string]bool{}
	binMu.Unlock()
	t.Cleanup(func() {
		binMu.Lock()
		if binDir != "" {
			os.RemoveAll(binDir) //nolint:errcheck // 시험 임시 폴더
		}
		binDir, binErr, binDone = oDir, oErr, oDone
		prebuiltDir, buildOverlay, prebuiltLink = oPre, oOv, oLink
		binMu.Unlock()
	})
}

// 사전 빌드 폴더가 있고 .root가 맞으면 go build 없이 binDir/<name>으로 꽂아 실행하고, 요청하지 않은 도구는 BinDir에 섞이지 않는다
func TestPrebuiltBinReuseAndIsolation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("셸 실행 파일 시험은 유닉스 전용")
	}
	withBinState(t)
	root, err := filepath.EvalSymlinks(Root(t))
	if err != nil {
		t.Fatal(err)
	}
	pre := TempDir(t)
	Put(t, filepath.Join(pre, ".root"), root+"\n")
	Put(t, filepath.Join(pre, "tool-a"), "#!/bin/sh\necho prebuilt-a:$0\n")
	Put(t, filepath.Join(pre, "tool-unused"), "#!/bin/sh\necho unused\n")
	Chmod(t, filepath.Join(pre, "tool-a"), 0o755)
	Chmod(t, filepath.Join(pre, "tool-unused"), 0o755)

	// 가짜 go가 실패하게 두어 go build가 불리지 않음을 증명한다
	fakeBin := TempDir(t)
	Put(t, filepath.Join(fakeBin, "go"), "#!/bin/sh\necho 'go build should not be called' >&2; exit 99\n")
	Chmod(t, filepath.Join(fakeBin, "go"), 0o755)
	t.Setenv("PATH", fakeBin+":"+os.Getenv("PATH"))

	prebuiltDir = pre
	buildOverlay = ""

	// Isolate가 환경 변수를 지워도 시작 때 읽어 둔 prebuiltDir로 동작해야 한다
	Isolate(t, TempDir(t))
	p := Bin(t, "tool-a")
	if IsLink(p) {
		t.Errorf("심볼릭 링크가 아니라 일반 파일(하드링크·복사)이어야: %s", p)
	}
	if r := (Cmd{}).Run(p); r.RC != 0 || r.Out != "prebuilt-a:"+p {
		t.Fatalf("사전 빌드 실행 실패 rc=%d out=%q err=%q", r.RC, r.Out, r.Err)
	}
	// BinDir에는 요청한 tool-a만 있고 요청하지 않은 tool-unused는 없어야 한다
	if Exists(filepath.Join(filepath.Dir(p), "tool-unused")) {
		t.Errorf("BinDir에 요청하지 않은 도구가 섞였다: %s", filepath.Dir(p))
	}
}

// 하드링크가 실패해도(다른 파일 시스템 등) 파일 복사 + 0755로 폴백해 실행된다
func TestPrebuiltCopyFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("셸 실행 파일 시험은 유닉스 전용")
	}
	withBinState(t)
	root, err := filepath.EvalSymlinks(Root(t))
	if err != nil {
		t.Fatal(err)
	}
	pre := TempDir(t)
	Put(t, filepath.Join(pre, ".root"), root+"\n")
	Put(t, filepath.Join(pre, "tool-b"), "#!/bin/sh\necho copied-b\n")
	Chmod(t, filepath.Join(pre, "tool-b"), 0o755)

	fakeBin := TempDir(t)
	Put(t, filepath.Join(fakeBin, "go"), "#!/bin/sh\nexit 99\n")
	Chmod(t, filepath.Join(fakeBin, "go"), 0o755)
	t.Setenv("PATH", fakeBin+":"+os.Getenv("PATH"))

	prebuiltDir = pre
	buildOverlay = ""
	prebuiltLink = func(string, string) error { return os.ErrInvalid }

	p := Bin(t, "tool-b")
	if !IsExec(p) || IsLink(p) {
		t.Fatalf("복사본은 실행 가능한 일반 파일이어야: %s", p)
	}
	if r := (Cmd{}).Run(p); r.RC != 0 || r.Out != "copied-b" {
		t.Fatalf("복사 폴백 실행 실패 rc=%d out=%q err=%q", r.RC, r.Out, r.Err)
	}
}

// .root가 다르거나 HERDR_BUILD_OVERLAY가 있으면 사전 빌드를 쓰지 않고 직접 go build로 넘어간다
func TestPrebuiltSkippedOnMismatchOrOverlay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("셸 실행 파일 시험은 유닉스 전용")
	}
	root, err := filepath.EvalSymlinks(Root(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		dotRoot string
		overlay string
	}{
		{"다른 .root", TempDir(t), ""},
		{"overlay 켜짐", root, filepath.Join(TempDir(t), "ov.json")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withBinState(t)
			pre := TempDir(t)
			Put(t, filepath.Join(pre, ".root"), tc.dotRoot+"\n")
			Put(t, filepath.Join(pre, "tool-c"), "#!/bin/sh\necho from-prebuilt\n")
			Chmod(t, filepath.Join(pre, "tool-c"), 0o755)

			// 가짜 go build가 직접 불렸음을 출력으로 확인
			fakeBin := TempDir(t)
			logFile := filepath.Join(fakeBin, "called")
			Put(t, filepath.Join(fakeBin, "go"), "#!/bin/sh\necho \"$*\" >'"+logFile+"'\nout=\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -o ]; then out=$2; shift 2; else shift; fi; done\nprintf '#!/bin/sh\\necho from-go-build\\n' >\"$out\"\nchmod +x \"$out\"\n")
			Chmod(t, filepath.Join(fakeBin, "go"), 0o755)
			t.Setenv("PATH", fakeBin+":"+os.Getenv("PATH"))

			prebuiltDir = pre
			buildOverlay = tc.overlay

			p := Bin(t, "tool-c")
			if r := (Cmd{}).Run(p); r.RC != 0 || r.Out != "from-go-build" {
				t.Fatalf("직접 빌드 결과여야 rc=%d out=%q err=%q", r.RC, r.Out, r.Err)
			}
			if got := Read(logFile); !strings.Contains(got, "build -tags herdrtest") || !strings.Contains(got, "./cmd/tool-c") {
				t.Errorf("go build 호출 기록이 맞아야: %q", got)
			}
		})
	}
}
