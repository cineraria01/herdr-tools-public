//go:build !windows

package selfexec

import (
	"errors"
	"os"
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
