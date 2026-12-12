package toolcfg

// 개인 값 가리기(2026-11-24 pr-surface): lint와 같은 무늬 파일(private-patterns.txt)·같은 바이트 규칙(byteRunes, 대소문자 무시)으로
// 걸린 곳을 「‹가림›」으로 바꾼다. 무늬를 못 읽으면(파일 없음·패턴 줄 없음·틀린 패턴) 오류 — 부른 쪽은 올리지 않는다(fail-closed)

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

// Hidden: 가린 자리 글
const Hidden = "‹가림›"

// Masker: 무늬 파일(dir/private-patterns.txt, 없으면 ~/.local/share/herdr-tools/private-patterns.txt)을 읽어 가리는 함수
func Masker(dir string) (func(string) string, error) {
	pf := dir + "/private-patterns.txt"
	if !isFile(pf) {
		pf = os.Getenv("HOME") + "/.local/share/herdr-tools/private-patterns.txt"
	}
	data, err := os.ReadFile(pf)
	if err != nil {
		return nil, fmt.Errorf("개인 값 패턴 파일을 읽지 못함: %w", err)
	}
	var res []*regexp.Regexp
	for _, p := range splitLines(data) {
		s := strings.TrimSuffix(string(p), "\r")
		if t := strings.TrimLeft(s, " \t\v\f\r"); t == "" || t[0] == '#' {
			continue
		}
		// lint는 줄마다 건다 — 여러 줄 글을 한 번에 거는 가리기는 (?m)으로 ^·$를 줄마다(2026-12-12 ht-audit-fix-1212 H4)
		g, err := ereToGo(s, true)
		var re *regexp.Regexp
		if err == nil {
			re, err = regexp.Compile("(?m)" + g)
		}
		if err != nil {
			return nil, fmt.Errorf("틀린 패턴 %s (%s)", s, pf)
		}
		res = append(res, re)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("개인 값 패턴 줄 없음(%s)", pf)
	}
	return func(s string) string {
		s = strings.ReplaceAll(s, "\x00", "") // 옛 판의 가린 자리 표시 — 계약(널 글자는 뺀다)은 그대로
		b := byteRunes([]byte(s))
		// 걸린 구간은 모두 원래 글에서 찾는다 — 짧은 무늬가 먼저 가리면 그것을 품은 긴 무늬가 안 걸려 나머지가 드러났다(ht-full-audit-fix)
		var iv [][]int
		for _, re := range res {
			for _, m := range re.FindAllStringIndex(b, -1) {
				if m[1] > m[0] {
					iv = append(iv, m)
				}
			}
		}
		if len(iv) == 0 {
			return s
		}
		sort.Slice(iv, func(i, j int) bool { return iv[i][0] < iv[j][0] })
		var o strings.Builder
		pos := 0
		for i := 0; i < len(iv); {
			st, en := iv[i][0], iv[i][1]
			for i++; i < len(iv) && iv[i][0] < en; i++ { // 겹친 구간은 하나로(맞닿은 것은 따로 — 옛 판과 같다)
				en = max(en, iv[i][1])
			}
			unbyteRunes(&o, b[pos:st])
			o.WriteString(Hidden)
			pos = en
		}
		unbyteRunes(&o, b[pos:])
		return o.String()
	}, nil
}

// unbyteRunes: byteRunes를 되돌린다(U+E080~U+E0FF → 바이트)
func unbyteRunes(o *strings.Builder, b string) {
	for _, r := range b {
		if r >= 0xE080 && r <= 0xE0FF {
			o.WriteByte(byte(r - 0xE000))
		} else {
			o.WriteRune(r)
		}
	}
}
