package main

import (
	"strings"
	"testing"
)

// 상황판 4판 UI/UX 요소 계약(테마 전환·프로젝트 거르기 칩·빠른 검색·단계 색 배지·오랜 병목 강조·병합 줄 배지)
func TestWebPageUXV4(t *testing.T) {
	for _, want := range []string{
		`id="themeBtn"`, `put("hb.theme"`, `applyTheme(`,
		`id="pchips"`, `data-p="`, `id="fsearch"`, `matchLane(`,
		`.kd.k-work`, `.kd.k-audit`, `.kd.k-merge`, `.kd.k-done`,
		`.lr .el.slow`, `ageSec >= 1800`, `.mgr .qpill`, `id="mergeNote"`,
	} {
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 UX 요소 %q 없음", want)
		}
	}
}
