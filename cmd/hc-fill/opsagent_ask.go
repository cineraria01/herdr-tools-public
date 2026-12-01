package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// oaAsk: 결과 파일의 「사람이 정한다:」 줄이 넘길 것인가 — 뒤 내용이 비었거나 「없음」·「-」 낱말로 시작하면
// (뒤에 「 — 까닭」이 붙어도) 넘길 것 없음이다. 「없음표 …」·「--force …」처럼 낱말이 이어지면 진짜 내용(ht-oa-ask-none)
func oaAsk(l string) bool {
	v := strings.TrimSpace(strings.TrimPrefix(l, "사람이 정한다:"))
	for _, w := range []string{"없음", "-"} {
		if rest, ok := strings.CutPrefix(v, w); ok {
			r, _ := utf8.DecodeRuneInString(rest)
			if rest == "" || !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' {
				return false
			}
		}
	}
	return v != ""
}
