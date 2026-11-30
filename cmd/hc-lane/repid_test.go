package main

import "testing"

// 이어 쓴 차수(hc-fill carry=)의 판정 파일은 보고서가 출처 이름이라, 지적 글의 「hc-lane audit-report <ID>」는 보고서 이름의 ID를 적는다(재감사 L9)
func TestRepIDFromReport(t *testing.T) {
	for _, c := range [][3]string{
		{"~/.local/share/hc-fill/reports/audit-a1.md", "atpbx-carry", "a1"},
		{"~/.local/share/hc-fill/reports/audit-atpbx-carry.md", "atpbx-carry", "atpbx-carry"},
		{"-", "a9", "a9"},
		{"~/x/audit-.md", "a9", "a9"},
		{"~/x/report-a1.md", "a9", "a9"},
	} {
		if g := repID(c[0], c[1]); g != c[2] {
			t.Errorf("repID(%q, %q) = %q, %q 이어야", c[0], c[1], g, c[2])
		}
	}
}
