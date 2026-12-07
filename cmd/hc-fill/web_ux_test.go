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

// ht-cross-model-bus: 모델 배지 — 레인 줄(작업·감사)·펼침 상세·기계 카드 요약과 하는 일 목록·오늘 착지·검색, 회사별 색(라이트·다크 둘 다)
func TestWebModelBadge(t *testing.T) {
	for _, want := range []string{
		`function modelBadge(`, `class="mb mb-`, `laneBadges(l)`, `"감사: "`, `["모델", mbFull(`, `["감사 모델", mbFull(`,
		`modelBadge(w.agent, w.model, w.effort)`, `modelBadge(k.agent, k.model, k.effort)`, `modelBadge(d.agent, d.model, d.effort)`,
		`mbText(l.agent, l.model, l.effort)`, `agy:"Antigravity"`,
		`.mb-claude {`, `.mb-codex {`, `.mb-agy {`, `.mb-grok {`, `.mb-cursor {`,
	} {
		if !strings.Contains(webPage, want) {
			t.Errorf("모델 배지 요소 %q 없음", want)
		}
	}
	if n := strings.Count(webPage, "--mb-claude-bg:"); n != 3 { // :root · 다크(시스템) · 다크(직접 고름)
		t.Errorf("회사 색 토큰이 테마 셋에 다 없다: %d", n)
	}
}
