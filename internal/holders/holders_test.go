package holders

import (
	"os"
	"testing"
)

func TestLimitRejectsInfAndOverflow(t *testing.T) {
	for _, in := range []string{"Inf", "+Inf", "-Inf", "NaN", "1e30", "9223372037"} {
		d, ok := Limit(in)
		if ok || d != DefaultLimit {
			t.Errorf("Limit(%q) = (%v, %v), want (%v, false)", in, d, ok, DefaultLimit)
		}
	}
	if d, ok := Limit("45.5"); !ok || d.Milliseconds() != 45500 {
		t.Errorf("Limit(45.5) = (%v, %v), want (45.5s, true)", d, ok)
	}
}

// PATH에 lsof가 없어도 기계의 lsof를 찾는다 — macOS는 /usr/sbin, 리눅스는 /usr/bin(2026-12-08 chw-wsl 검증에서 /usr/sbin·/sbin만 봐 못 찾음)
func TestPathWithoutLsofInPath(t *testing.T) {
	var want string
	for _, p := range []string{"/usr/sbin/lsof", "/sbin/lsof", "/usr/bin/lsof"} {
		if _, err := os.Stat(p); err == nil {
			want = p
			break
		}
	}
	if want == "" {
		t.Skip("이 기계에 lsof가 없다")
	}
	t.Setenv("PATH", t.TempDir())
	if got := Path(); got != want {
		t.Fatalf("Path() = %q, 바람 %q", got, want)
	}
}
