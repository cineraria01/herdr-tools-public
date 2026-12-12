package main

import (
	"strings"
	"testing"
)

// TestFixHaPerlSwitches: perl -i 판정이 perlrun 스위치 묶음을 따른다(감사 atpxhk7 중간 1) — 인자 받는 글자(-M·-I·-e …) 뒤의 i는
// -i가 아니고, -l·-0 뒤 숫자는 건너뛰고 이어 간다. want는 WRITE로 낸 대상(없으면 "")
func TestFixHaPerlSwitches(t *testing.T) {
	for _, c := range []struct{ cmd, want string }{
		{"perl -pi -e 's/a/b/' f", "f"},
		{"perl -lpi -e 's/a/b/' f g", "f g"},
		{"perl -0777pi -e 's/a/b/' f", "f"},
		{"perl -i.bak -pe 's/a/b/' f", "f"},
		{"perl -pie 's/a/b/' f", "f"},             // -i의 꼬리 e(백업 확장자) — 첫 비옵션이 스크립트 글
		{"perl -pi script.pl f", "f"},             // -e 없으면 첫 비옵션은 스크립트 파일
		{"perl -I lib -pi -e 's/a/b/' f", "f"},    // -I 값
		{"perl -Mstrict -ne 'print' f", ""},       // -M 묶음의 i는 모듈 이름
		{"perl -Ilib -ne 'print' f", ""},          // -I 묶음
		{"perl -MList::Util=sum -lane 'p' f", ""}, // -M 값의 i
		{"perl -ne 'print' -- f", ""},
		{"perl -e 'print 1' -- -i f", ""}, // -- 뒤는 인자
		{"perl -Fi -ane 'print' f", ""},   // -F 패턴의 i
		// 감사 2차(atpxkcs 중간 3·낮음): perl 5.38.2 실측 — -d는 뒤가 : = 일 때만 모듈 인자, 아니면 이어 읽음(-dpi가 f를 고침)
		{"perl -dpi -e 's/a/b/' f", "f"},
		{"perl -dtpi -e 's/a/b/' f", "f"},
		{"perl -d:Foo -pi -e 's/a/b/' f", "f"},
		{"perl -d:Foo=pi -ne 'print' f", ""},     // : 뒤는 모듈 인자
		{"perl -Dpi -e 's/a/b/' f", ""},          // -D는 묶음 나머지를 먹는다
		{"perl -0x1Fpi -e 's/a/b/' f", ""},       // -0은 8진만 — x는 -x 스위치(뒤는 폴더), -e와 함께면 스크립트 없음
		{"perl -x -pi -e 's/a/b/' f", ""},        // -x와 -e: 「No Perl script found」로 돌지 않음
		{"perl -x -pi s.pl f", "f"},              // -x와 스크립트 파일은 돈다
		{"perl -Cpi -e 's/a/b/' f", ""},          // -C 묶음은 유니코드 글자(모르는 p는 죽음)
		{"perl -Ci -pe 's/a/b/' f", ""},          // -C의 i는 유니코드 글자
		{"perl -V -pi -e 's/a/b/' f", "f"},       // -V 뒤에도 돈다(실측)
		{"perl -M strict -pi -e 's/a/b/' f", ""}, // 떨어진 -M은 「Missing argument」로 죽음
	} {
		all, _ := cgAnalyzeExt(c.cmd, "/w", "/h")
		var got []string
		for _, l := range all {
			if f := strings.Split(l, "\x1f"); f[0] == "WRITE" {
				got = append(got, f[2])
			}
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s: WRITE %q, want %q", c.cmd, g, c.want)
		}
	}
}
