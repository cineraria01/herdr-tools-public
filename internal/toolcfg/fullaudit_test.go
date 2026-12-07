package toolcfg

import (
	"os"
	"testing"
)

// ht-full-audit-fix 9: 짧은 무늬가 먼저 가린 자리 때문에 그것을 품은 긴 무늬가 안 걸리면 긴 값의 나머지가 드러났다 — 모든 무늬의
// 걸린 구간을 원래 글에서 찾아 합친 뒤 한 번에 가린다
func TestMaskerOverlap(t *testing.T) {
	d := t.TempDir()
	t.Setenv("HOME", d)
	if err := os.WriteFile(d+"/private-patterns.txt", []byte("alice\n/Users/alice/proj\nab\nbc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Masker(d)
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"경로 /Users/alice/proj 끝": "경로 " + Hidden + " 끝",
		"alice 혼자":               Hidden + " 혼자",
		"xabcx":                  "x" + Hidden + "x", // 겹친 두 구간(ab·bc)은 하나로
		"ab ab":                  Hidden + " " + Hidden,
	} {
		if got := m(in); got != want {
			t.Errorf("%q → %q, 기대 %q", in, got, want)
		}
	}
}
