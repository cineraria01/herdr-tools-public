//go:build !windows

package selfexec

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 넘겨줌 직전 지킴이 기록 돌리기(ht-smalls-1130): 지킴이는 터미널이 살아 있으면 기록을 안 돌려, 새 판으로 같은 터미널에서 이어 도는
// hc-fill watch의 watch.log가 상한 8MB의 세 배를 넘었다. 넘겨줌 직전 표준 출력이 지킴이가 준 기록(HC_LAUNCHD_GUARD_LOG)이고 상한을
// 넘었으면 <파일>.1로 복사하고 비운다(copytruncate — 쓰는 fd·O_APPEND는 그대로). 상한 안·다른 파일이면 그대로
func TestHandoffRotatesGuardLog(t *testing.T) {
	d := t.TempDir()
	lp := d + "/watch.log"
	f, err := os.OpenFile(lp, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	old := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = old }()
	t.Setenv("HC_LAUNCHD_GUARD_LOG", lp)
	t.Setenv("HC_LAUNCHD_GUARD_LOG_MAX", "10")
	f.WriteString("옛 바퀴 기록 한 줄\n")

	s, p, n, log := fake(t, errors.New("가짜 실패"))
	put(t, p, "v2")
	s.Check()
	s.Check()
	b1, _ := os.ReadFile(lp + ".1")
	b, _ := os.ReadFile(lp)
	if *n != 1 || string(b1) != "옛 바퀴 기록 한 줄\n" || len(b) != 0 || !strings.Contains(log.String(), "기록 "+lp+"이 ") {
		t.Fatalf("exec %d번, .1 %q, 기록 %q, 한 줄 %q", *n, b1, b, log.String())
	}
	f.WriteString("뒤 줄\n") // O_APPEND라 비운 파일 끝에 잇는다
	if b, _ = os.ReadFile(lp); string(b) != "뒤 줄\n" {
		t.Fatalf("비운 뒤 기록 %q", b)
	}
}

// stdoutTo: 표준 출력을 O_APPEND 파일로 바꾼다(지킴이의 >>와 같은 꼴)
func stdoutTo(t *testing.T, lp string) *os.File {
	t.Helper()
	f, err := os.OpenFile(lp, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = f
	t.Cleanup(func() { os.Stdout = old; f.Close() })
	return f
}

// 지킴이 환경이 생기기 전에 뜬 상주(ht-recheck-smalls-b — 몇 번을 넘어가도 HC_LAUNCHD_GUARD_LOG가 없어 watch.log 27.8MB):
// 환경이 없어도 표준 출력이 보통 파일이면 그 이름을 찾아 기본 상한(지킴이와 같은 LogMax)으로 돌린다
func TestHandoffRotatesWithoutGuardEnv(t *testing.T) {
	lp := t.TempDir() + "/watch.log"
	f := stdoutTo(t, lp)
	t.Setenv("HC_LAUNCHD_GUARD_LOG", "")
	t.Setenv("HC_LAUNCHD_GUARD_LOG_MAX", "") // 없음 → 기본 상한
	f.Write(make([]byte, DefaultLogMax+1))

	s, p, n, log := fake(t, errors.New("가짜 실패"))
	s.outPath = func() (string, error) { return lp, nil }
	put(t, p, "v2")
	s.Check()
	s.Check()
	st1, err := os.Stat(lp + ".1")
	st, _ := os.Stat(lp)
	if *n != 1 || err != nil || st1.Size() != DefaultLogMax+1 || st.Size() != 0 || !strings.Contains(log.String(), "기록 "+lp+"이 ") {
		t.Fatalf("exec %d번, .1 %v %v, 기록 %d바이트, 한 줄 %q", *n, st1, err, st.Size(), log.String())
	}
}

// 기본 상한 안·표준 출력이 보통 파일이 아님(터미널·파이프)이면 아무것도 안 한다 — 이름도 찾지 않는다
func TestHandoffNoRotateUnderMaxOrPipe(t *testing.T) {
	lp := t.TempDir() + "/watch.log"
	f := stdoutTo(t, lp)
	t.Setenv("HC_LAUNCHD_GUARD_LOG", "")
	f.WriteString("작은 기록\n")
	s, _, _, log := fake(t, nil)
	asked := 0
	s.outPath = func() (string, error) { asked++; return lp, nil }
	s.rotateLog()
	r, w, _ := os.Pipe()
	defer r.Close()
	defer w.Close()
	os.Stdout = w
	s.rotateLog()
	if asked != 0 || log.String() != "" {
		t.Fatalf("이름 찾기 %d번, 한 줄 %q", asked, log.String())
	}
	if _, err := os.Stat(lp + ".1"); err == nil {
		t.Fatal("상한 안인데 돌렸다")
	}
}

// 못 돌릴 꼴(이름을 못 찾음)이면 넘겨줌마다가 아니라 하루 한 번 알림 — 도장은 상태 폴더라 exec 뒤 새 Self에도 이어진다
func TestHandoffCantRotateAlertsDaily(t *testing.T) {
	lp := t.TempDir() + "/watch.log"
	f := stdoutTo(t, lp)
	t.Setenv("HC_LAUNCHD_GUARD_LOG", "")
	t.Setenv("HC_LAUNCHD_GUARD_LOG_MAX", "10")
	t.Setenv("HERDR_TOOLS_OPLOG", t.TempDir()+"/ops.tsv")
	f.WriteString("상한을 넘는 기록 한 줄\n")
	dir := t.TempDir()
	for i := range 3 { // 세 번 넘어감(바퀴마다 새 Self — exec 뒤 메모리는 처음부터)
		s, _, _, log := fake(t, nil)
		s.stateDir = dir
		s.outPath = func() (string, error) { return "", errors.New("가짜 못 찾음") }
		s.rotateLog()
		got := strings.Count(log.String(), "파일 이름을 못 찾아 돌리지 못했다")
		if want := map[bool]int{true: 1, false: 0}[i == 0]; got != want {
			t.Fatalf("%d번째 넘어감: 알림 %d줄(바람 %d) %q", i+1, got, want, log.String())
		}
	}
	ops, _ := os.ReadFile(os.Getenv("HERDR_TOOLS_OPLOG"))
	if strings.Count(string(ops), "파일 이름을 못 찾아") != 1 {
		t.Fatalf("운영 기록 %q", ops)
	}
	if _, err := os.Stat(lp + ".1"); err == nil {
		t.Fatal("이름을 못 찾았는데 돌렸다")
	}
}

// 지킴이 환경이 가리키는 파일이 표준 출력과 다르면(다른 파일로 다시 이었다) 표준 출력 쪽 이름으로 돌린다 — 엉뚱한 파일을 비우지 않는다
func TestHandoffGuardEnvOtherFile(t *testing.T) {
	d := t.TempDir()
	lp, other := d+"/watch.log", d+"/other.log"
	os.WriteFile(other, []byte("남의 기록 — 비우면 안 됨\n"), 0o644)
	f := stdoutTo(t, lp)
	t.Setenv("HC_LAUNCHD_GUARD_LOG", other)
	t.Setenv("HC_LAUNCHD_GUARD_LOG_MAX", "5")
	f.WriteString("내 기록 상한 넘음\n")
	s, _, _, _ := fake(t, nil)
	s.outPath = func() (string, error) { return lp, nil }
	s.rotateLog()
	if b, _ := os.ReadFile(other); string(b) != "남의 기록 — 비우면 안 됨\n" {
		t.Fatalf("남의 기록을 건드렸다 %q", b)
	}
	if st, _ := os.Stat(lp); st.Size() != 0 {
		t.Fatalf("내 기록 %d바이트 — 안 돌았다", st.Size())
	}
}

// 실제 이름 찾기(이 기계): 표준 출력을 파일로 바꾼 자식에서 stdoutPath가 그 파일을 가리킨다
func TestStdoutPathReal(t *testing.T) {
	lp := t.TempDir() + "/out.log"
	stdoutTo(t, lp)
	// os.Stdout을 바꿔도 fd 1은 그대로라 fd 1 자체를 바꾼 자식으로 잰다
	c := exec.Command(os.Args[0], "-test.run=^$")
	c.Env = append(os.Environ(), "SELFEXEC_TEST_STDOUTPATH=1")
	c.Stdout = os.Stdout
	var errb strings.Builder
	c.Stderr = &errb
	if err := c.Run(); err != nil {
		t.Fatalf("자식 실패 %v %s", err, errb.String())
	}
	got, _ := os.ReadFile(lp)
	want, _ := filepath.EvalSymlinks(lp)
	if g, _ := filepath.EvalSymlinks(strings.TrimSpace(string(got))); g != want {
		t.Fatalf("stdoutPath %q, 바람 %q", got, want)
	}
}
