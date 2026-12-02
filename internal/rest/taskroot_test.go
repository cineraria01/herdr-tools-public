package rest

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 리눅스 Claude는 배경 작업 출력을 세션 프로세스의 TMPDIR(레인이면 작업 임시 폴더) 아래 claude-<uid>에 둔다(2026-12-03 실측 —
// /tmp/claude-<uid>에는 세션 폴더가 없다, 감사 atpfh6k-g9fdk4 중간 1). 그 세션 프로세스 환경(<ProcDir>/<pid>/environ)의 TMPDIR도
// 뿌리로 본다. 맥은 /proc이 없어 TaskRoot만(지금 그대로)
func TestTaskRootsFollowSessionTMPDIR(t *testing.T) {
	dirs(t)
	oP := ProcDir
	t.Cleanup(func() { ProcDir = oP })
	ProcDir = t.TempDir()
	job := t.TempDir() // 그 세션의 작업 임시 폴더
	now := float64(time.Now().UnixMilli())
	os.MkdirAll(SessDir, 0o755)
	os.WriteFile(SessDir+"/7.json", []byte(`{"sessionId":"s7","pid":7}`), 0o644)
	p := filepath.Join(job, filepath.Base(TaskRoot), "-p", "s7", "tasks", "b1.output")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, nil, 0o644)
	rp, _ := filepath.EvalSymlinks(p)
	held := func() map[string]bool { return map[string]bool{rp: true} }

	// 환경을 못 읽으면(맥 — /proc 없음) TaskRoot만: 그 파일은 안 보인다(지금 그대로)
	if v := Of(map[string]any{"pid": 7.0}, now, 3.6e7, noPS, held); v.State != Quiet {
		t.Fatalf("/proc 없음: 지금 그대로여야 %+v", v)
	}
	os.MkdirAll(filepath.Join(ProcDir, "7"), 0o755)
	os.WriteFile(filepath.Join(ProcDir, "7", "environ"), []byte("HOME=/h\x00TMPDIR="+job+"/\x00X=1\x00"), 0o644)
	if v := Of(map[string]any{"pid": 7.0}, now, 3.6e7, noPS, held); v.State != Busy || v.Sig != "배경 작업 1개 도는 중" {
		t.Fatalf("세션 TMPDIR 아래 도는 배경 셸 → 활동: %+v", v)
	}
	if rs := TaskRoots(map[string]any{"pid": 7.0}); len(rs) != 2 || rs[0] != TaskRoot || rs[1] != filepath.Join(job, filepath.Base(TaskRoot)) {
		t.Fatalf("뿌리 둘: %q", rs)
	}
	// TMPDIR이 TaskRoot 자리와 같으면 한 번만, 세션 pid 없음은 TaskRoot만
	os.WriteFile(filepath.Join(ProcDir, "7", "environ"), []byte("TMPDIR="+filepath.Dir(TaskRoot)+"\x00"), 0o644)
	if rs := TaskRoots(map[string]any{"pid": 7.0}); len(rs) != 1 {
		t.Fatalf("같은 뿌리 되풀이: %q", rs)
	}
	if rs := TaskRoots(map[string]any{}); len(rs) != 1 {
		t.Fatalf("pid 없음: %q", rs)
	}
}
