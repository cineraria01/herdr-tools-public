package mergerstate

import "testing"

// ht-smalls-1201 5: 미리 검증 그대로 착지가 제출 전(미리 줄)·제출 뒤(추측) 어느 쪽인지 — 읽는 쪽(hc-lane stats·merger --why)이 한 곳에서
func TestPreVerifiedWhen(t *testing.T) {
	for _, c := range [][2]string{
		{"병합기 착지, 미리 검증한 판 그대로 착지(제출 전 미리 검증 통과 0123abcd · v1)", PreBefore},
		{"병합기 착지, 미리 검증한 판 그대로 착지(제출 뒤 추측 검증 통과 0123abcd · v1 · 착지 스크립트 0개)", PreAfter},
		{"병합기 착지, 미리 검증한 판 그대로 착지(검증 통과 0123abcd · v1)", ""},
		{"병합기 착지, 검증 건너뜀(추측 0123abcd · v1)", ""},
		{"병합기 착지, 직접 검증(묶음)", ""},
	} {
		if got := PreVerifiedWhen(c[0]); got != c[1] {
			t.Errorf("%q → %q, 바람 %q", c[0], got, c[1])
		}
	}
}
