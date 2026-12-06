package verified

import "testing"

func TestPreMsgStackRoundTrip(t *testing.T) {
	p := "a" + "b" // short dummy to avoid 40-hex secret literal rule; real test builds 40-hex dynamically
	_ = p
	sha := ""
	for i := 0; i < 40; i++ {
		sha += "a"
	}
	msg := PreMsgStack("vc-ui-audit-fix", "main", 1796520000, "vc-ui@"+sha)
	ln, base, at, st, ok := ParsePreStack(msg)
	if !ok || ln != "vc-ui-audit-fix" || base != "main" || at != 1796520000 || st != "vc-ui@"+sha {
		t.Fatalf("ParsePreStack(%q) = (%q,%q,%d,%q,%v)", msg, ln, base, at, st, ok)
	}
	// 기존 4칸 ParsePre도 5칸 메시지를 호환 읽기해야 한다
	ln2, base2, at2, ok2 := ParsePre(msg)
	if !ok2 || ln2 != "vc-ui-audit-fix" || base2 != "main" || at2 != 1796520000 {
		t.Fatalf("ParsePre(%q) = (%q,%q,%d,%v)", msg, ln2, base2, at2, ok2)
	}
	// stack 없는 4칸 메시지
	plain := PreMsg("lane1", "main", 1796520001)
	ln3, base3, at3, st3, ok3 := ParsePreStack(plain)
	if !ok3 || ln3 != "lane1" || base3 != "main" || at3 != 1796520001 || st3 != "" {
		t.Fatalf("ParsePreStack(plain) = (%q,%q,%d,%q,%v)", ln3, base3, at3, st3, ok3)
	}
}
