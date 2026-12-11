package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/jobtmp"
	"herdr-tools/internal/rest"
)

// 표식 없는 작업 임시 폴더(ht-recheck-smalls-b — 감싸개가 지우다 끊겨 표식만 사라진 <6글자> 폴더가 워커에 약 1GB, hc-sweep은 「모름」으로
// 영영 안 지웠다): 작업 폴더 이름 꼴(<6글자>)이고 표식이 없거나 지우는 중 꼴(<6글자>.rm)이며, 안쪽 모두가 sweep.tmp_hours시간 넘게 그대로이고
// lsof로 그 안을 쓰는 프로세스가 없으면 고아로 지운다. dry-run은 보이기만. 쓰는 프로세스 있음·새 것·꼴 아닌 이름·표식 있는 것은 남긴다
func TestJobUnmarkedOrphans(t *testing.T) {
	mk := func(root, name string, marker bool, age time.Duration) string {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(p, "go-build1"), 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(p, "go-build1", "a.o"), []byte("x"), 0o644)
		if marker {
			os.WriteFile(filepath.Join(p, jobtmp.Marker), []byte("t9\nlane-a\n1\n"), 0o644)
		}
		old := time.Now().Add(-age)
		filepath.Walk(p, func(q string, _ os.FileInfo, _ error) error { return os.Chtimes(q, old, old) })
		return p
	}
	setup := func() (string, map[string]string) {
		root := realpath(t.TempDir())
		return root, map[string]string{
			"고아":      mk(root, "aB3xY9", false, 5*time.Hour),
			"쓰는 중":    mk(root, "Zz9Zz9", false, 5*time.Hour),
			"새 것":     mk(root, "Qq1Qq1", false, time.Hour),
			"꼴 아님":    mk(root, "gortex-dl", false, 5*time.Hour),
			"지우는 중":   mk(root, "Rr2Rr2"+jobtmp.DyingSuffix, true, 5*time.Hour),
			"표식 있음":   mk(root, "Ww3Ww3", true, 5*time.Hour),
			"지우는 중 새": mk(root, "Ss4Ss4"+jobtmp.DyingSuffix, false, time.Hour),
		}
	}
	lsofOut := func(root string) string {
		return "p" + strconv.Itoa(os.Getpid()) + "\nfcwd\nn/\np77\nfcwd\nn" + root + "/Zz9Zz9/go-build1\n"
	}
	gone := map[string]bool{"고아": true, "지우는 중": true}

	// dry-run: 고아로 보이기만(안 지움)
	root, ps := setup()
	var calls []call
	out := capture(t, func() { jobUnmarked(root, 3, 9*time.Second, true, recRun(&calls, result{out: lsofOut(root)})) })
	for k, p := range ps {
		if !exists(p) {
			t.Fatalf("dry-run인데 %s(%s)를 지움", k, p)
		}
		if shown := strings.Contains(out, "지울 작업 임시(표식 없는 고아"); !shown {
			t.Fatalf("dry-run 출력에 고아 줄이 없다:\n%s", out)
		}
		if listed := strings.Contains(out, "지울 작업 임시(표식 없는 고아") && strings.Contains(out, p+" "); listed != gone[k] {
			t.Errorf("%s: dry-run 「지울 것」 %v, 바람 %v\n%s", k, listed, gone[k], out)
		}
	}
	if !strings.Contains(out, "작업 임시 남김(표식 없음·쓰는 프로세스 있음): "+ps["쓰는 중"]) {
		t.Errorf("쓰는 중 남김 줄 없음:\n%s", out)
	}
	if len(calls) != 1 || calls[0].timeout != 9*time.Second {
		t.Fatalf("lsof 한 번·받은 상한: %+v", calls)
	}

	// 지우기: 고아·지우는 중만
	root, ps = setup()
	calls = nil
	n := 0
	capture(t, func() { n = jobUnmarked(root, 3, 9*time.Second, false, recRun(&calls, result{out: lsofOut(root)})) })
	for k, p := range ps {
		if exists(p) == gone[k] {
			t.Errorf("%s: 남음 %v, 바람 지움 %v", k, exists(p), gone[k])
		}
	}
	if n != 2 {
		t.Fatalf("지운 수 %d", n)
	}

	// lsof 실패 → 하나도 안 지움
	root, ps = setup()
	out = capture(t, func() { jobUnmarked(root, 3, time.Second, false, recRun(&calls, result{rc: 1})) })
	for k, p := range ps {
		if !exists(p) {
			t.Fatalf("lsof 실패인데 %s를 지움", k)
		}
	}
	if !strings.Contains(out, "lsof 실패") {
		t.Fatalf("lsof 실패 줄 없음:\n%s", out)
	}
	// 0시간 = 끔: lsof도 안 부름
	calls = nil
	capture(t, func() { jobUnmarked(root, 0, time.Second, false, recRun(&calls, result{out: lsofOut(root)})) })
	if len(calls) != 0 || !exists(ps["고아"]) {
		t.Fatalf("끔인데 부름 %+v", calls)
	}
}

// 진짜 lsof(이 기계): 표식 없는 오래된 <6글자> 폴더 둘 가운데 실제 프로세스(sleep)가 cwd로 쓰는 것은 남기고 다른 것만 고아로 보인다(dry-run)
func TestJobUnmarkedRealLsof(t *testing.T) {
	if lsofPath() == "lsof" {
		if _, err := exec.LookPath("lsof"); err != nil {
			t.Skip("lsof 없음")
		}
	}
	root := realpath(t.TempDir())
	old := time.Now().Add(-5 * time.Hour)
	for _, n := range []string{"aB3xY9", "Zz9Zz9"} {
		os.MkdirAll(filepath.Join(root, n, "go-build1"), 0o755)
		os.WriteFile(filepath.Join(root, n, "go-build1", "a.o"), []byte("x"), 0o644)
		filepath.Walk(filepath.Join(root, n), func(q string, _ os.FileInfo, _ error) error { return os.Chtimes(q, old, old) })
	}
	c := exec.Command("sleep", "30")
	c.Dir = filepath.Join(root, "Zz9Zz9", "go-build1")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() }) // 띄운 그 pid만
	os.Chtimes(c.Dir, old, old)
	out := capture(t, func() { jobUnmarked(root, 3, time.Minute, true, run) })
	t.Logf("dry-run 출력(sleep pid %d가 %s를 cwd로 씀):\n%s", c.Process.Pid, c.Dir, out)
	if !strings.Contains(out, "지울 작업 임시(표식 없는 고아 — 3.0시간 그대로·쓰는 프로세스 없음): "+root+"/aB3xY9 ") ||
		!strings.Contains(out, "작업 임시 남김(표식 없음·쓰는 프로세스 있음): "+root+"/Zz9Zz9") || strings.Contains(out, "쓰는 프로세스 없음): "+root+"/Zz9Zz9") {
		t.Fatalf("진짜 lsof 판정이 다르다:\n%s", out)
	}
}

// capture: f가 표준 출력에 쓴 것
func capture(t *testing.T, f func()) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "out")
	w, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	f()
	os.Stdout = old
	w.Close()
	b, _ := os.ReadFile(p)
	return string(b)
}

// 이름 꼴: mktemp XXXXXX(영문·숫자 6글자)와 지우는 중 꼴만
func TestJobDirName(t *testing.T) {
	for n, want := range map[string][2]bool{"aB3xY9": {true, false}, "aB3xY9.rm": {true, true}, "gortex-dl": {}, "ab-cd1": {}, "abc12": {}, "abc1234": {}, ".hc-job": {}} {
		if ok, dying := jobtmp.DirName(n); ok != want[0] || dying != want[1] {
			t.Errorf("%q → %v %v", n, ok, dying)
		}
	}
}

// Claude 세션 임시 폴더 고아(ht-claude-tmp-orphans — 2026-12-12 워커 한 대 SSD 남음 10%): Claude Code는 cwd마다 <TaskRoot>/<cwd 글자의
// 영문·숫자 아닌 글자를 「-」로>/<세션>/…을 만든다. --read 레인·감사 사본(<뿌리>/<6글자>/rc)의 그 폴더는 작업 폴더를 거둔 뒤에도 남아
// 감사가 빌드한 target/이 한 폴더에 15GB였다. 작업 폴더(.rm 꼴 포함)가 없고 sweep.tmp_hours시간 그대로이며 lsof로 쓰는 프로세스가 없으면 지운다
func TestClaudeTmpOrphans(t *testing.T) {
	setup := func() (string, string, map[string]string) {
		d := realpath(t.TempDir())
		jroot, troot := filepath.Join(d, "home", ".hctmp.noindex"), filepath.Join(d, "ctmp", "claude-501")
		slug := claudeSlug(jroot)
		mk := func(name string, age time.Duration) string {
			p := filepath.Join(troot, name)
			os.MkdirAll(filepath.Join(p, "sess-1", "scratchpad", "target"), 0o755)
			os.WriteFile(filepath.Join(p, "sess-1", "scratchpad", "target", "a.rlib"), []byte("x"), 0o644)
			old := time.Now().Add(-age)
			filepath.Walk(p, func(q string, _ os.FileInfo, _ error) error { return os.Chtimes(q, old, old) })
			return p
		}
		for _, j := range []string{"Live01/rc", "Dyin02.rm/rc"} { // 살아 있는 작업 폴더·지우는 중 꼴
			os.MkdirAll(filepath.Join(jroot, j), 0o755)
		}
		return jroot, troot, map[string]string{
			"주인 없음":      mk(slug+"-aB3xY9-rc", 5*time.Hour),
			"주인 없음 맨이름":  mk(slug+"-cD4zW8", 5*time.Hour),
			"주인 살아 있음":   mk(slug+"-Live01-rc", 5*time.Hour),
			"주인 지우는 중":   mk(slug+"-Dyin02-rc", 5*time.Hour),
			"꼴 다름":       mk("-Users-x-work-app-foo", 5*time.Hour),
			"6글자 아님":     mk(slug+"-abc1234-rc", 5*time.Hour),
			"뿌리 밖 같은 머리": mk(slug+"x-aB3xY9-rc", 5*time.Hour),
			"새 것":        mk(slug+"-Qq1Qq1-rc", time.Hour),
			"쓰는 중":       mk(slug+"-Zz9Zz9-rc", 5*time.Hour),
		}
	}
	gone := map[string]bool{"주인 없음": true, "주인 없음 맨이름": true}

	// 지우기
	jroot, troot, ps := setup()
	held := "p" + strconv.Itoa(os.Getpid()) + "\nfcwd\nn/\np78\nfcwd\nn" + ps["쓰는 중"] + "/sess-1/scratchpad\n"
	var calls []call
	n := 0
	out := capture(t, func() { n = claudeTmpOrphans(troot, jroot, 3, 9*time.Second, false, recRun(&calls, result{out: held})) })
	for k, p := range ps {
		if exists(p) == gone[k] {
			t.Errorf("%s(%s): 남음 %v, 바람 지움 %v\n%s", k, p, exists(p), gone[k], out)
		}
	}
	if n != 2 || len(calls) != 1 || calls[0].timeout != 9*time.Second {
		t.Fatalf("지운 수 %d · lsof %+v\n%s", n, calls, out)
	}
	if !strings.Contains(out, "Claude 세션 임시 남김(쓰는 프로세스 있음): "+ps["쓰는 중"]) {
		t.Errorf("쓰는 중 남김 줄 없음:\n%s", out)
	}

	// dry-run: 보이기만
	jroot, troot, ps = setup()
	held = "p" + strconv.Itoa(os.Getpid()) + "\nfcwd\nn/\n"
	out = capture(t, func() { n = claudeTmpOrphans(troot, jroot, 3, time.Second, true, recRun(&calls, result{out: held})) })
	for k, p := range ps {
		if !exists(p) {
			t.Fatalf("dry-run인데 %s를 지움", k)
		}
		if listed := strings.Contains(out, "지울 Claude 세션 임시(작업 폴더 없음 — 3.0시간 그대로·쓰는 프로세스 없음): "+p+" "); listed != (gone[k] || k == "쓰는 중") {
			t.Errorf("%s: dry-run 「지울」 %v\n%s", k, listed, out)
		}
	}

	// lsof 실패 → 하나도 안 지움 · 0시간 = 끔(lsof도 안 부름)
	out = capture(t, func() { claudeTmpOrphans(troot, jroot, 3, time.Second, false, recRun(&calls, result{rc: 1})) })
	if !exists(ps["주인 없음"]) || !strings.Contains(out, "lsof 실패") {
		t.Fatalf("lsof 실패인데 지움·줄 없음:\n%s", out)
	}
	calls = nil
	capture(t, func() { claudeTmpOrphans(troot, jroot, 0, time.Second, false, recRun(&calls, result{out: held})) })
	if len(calls) != 0 || !exists(ps["주인 없음"]) {
		t.Fatalf("끔인데 부름 %+v", calls)
	}
}

// 쓸기 바퀴 이음: jobOrphans(바퀴마다 hc ls 뒤 — hc ls 목록을 못 믿어도)가 rest.TaskRoot 아래 세션 임시 고아를 본다(dry-run, 진짜 lsof)
func TestJobOrphansClaudeTmp(t *testing.T) {
	if _, err := exec.LookPath(lsofPath()); err != nil {
		t.Skip("lsof 없음")
	}
	d := realpath(t.TempDir())
	oJ, oT := jobRootDir, rest.TaskRoot
	t.Cleanup(func() { jobRootDir, rest.TaskRoot = oJ, oT })
	jobRootDir, rest.TaskRoot = filepath.Join(d, "jroot"), filepath.Join(d, "ctmp", "claude-1")
	os.MkdirAll(jobRootDir, 0o755)
	p := filepath.Join(rest.TaskRoot, claudeSlug(jobRootDir)+"-aB3xY9-rc", "sess", "scratchpad")
	os.MkdirAll(p, 0o755)
	old := time.Now().Add(-5 * time.Hour)
	for q := p; q != filepath.Dir(rest.TaskRoot); q = filepath.Dir(q) {
		os.Chtimes(q, old, old)
	}
	out := capture(t, func() { jobOrphans(map[string]any{"error": "x"}, true) })
	t.Logf("dry-run 출력:\n%s", out)
	if want := "지울 Claude 세션 임시(작업 폴더 없음 — 3.0시간 그대로·쓰는 프로세스 없음): " + filepath.Join(rest.TaskRoot, claudeSlug(jobRootDir)+"-aB3xY9-rc"); !strings.Contains(out, want) {
		t.Fatalf("바퀴가 세션 임시 고아를 안 봄 — 바람 %q:\n%s", want, out)
	}
}

func TestClaudeSlug(t *testing.T) {
	if g := claudeSlug("/Users/u/.hctmp.noindex"); g != "-Users-u--hctmp-noindex" {
		t.Fatal(g)
	}
}
