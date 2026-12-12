package toolcfg

// H4(2026-12-12 ht-audit-fix-1212): 가리기는 lint와 같은 무늬를 줄 기준으로 건다 — 여러 줄 글에서 ^·$ 닻이 글 처음·끝이 아니라 줄마다
// 걸린다(lint가 그 줄을 잡는데 가리기는 드러내지 않게). 줄을 넘는 [^…]는 더 가릴 뿐이라 그대로 둔다

import (
	"os"
	"testing"
)

func TestFixHbMaskLineAnchors(t *testing.T) {
	d := t.TempDir()
	t.Setenv("HOME", d)
	if err := os.WriteFile(d+"/private-patterns.txt", []byte("^box-[0-9]+\nalpha-x$\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Masker(d)
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"첫 줄\nbox-12 에서\n끝":    "첫 줄\n" + Hidden + " 에서\n끝",
		"앞 alpha-x\n다음 줄":      "앞 " + Hidden + "\n다음 줄",
		"줄 가운데 box-12 는 그대로\n": "줄 가운데 box-12 는 그대로\n",
	} {
		if got := m(in); got != want {
			t.Errorf("%q → %q, 기대 %q", in, got, want)
		}
	}
	// lint(줄마다 Match)와 같은 판정: 가린 줄 = lint가 잡는 줄
	e, err := compileERE("^box-[0-9]+", true)
	if err != nil {
		t.Fatal(err)
	}
	if !e.MatchString(byteRunes([]byte("box-12 에서"))) {
		t.Fatal("lint 쪽 기준이 그 줄을 잡아야")
	}
}
