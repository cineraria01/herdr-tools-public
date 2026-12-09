package main

// ht-group-lead-hardening D-1 — hc-findings 목록이 없는 옛 감사 보고서의 변형 머리(실물 reports/audit-*.md 214개 가운데 판정 수와
// 읽은 지적 수가 달랐던 7개의 꼴 넷)를 판정 수대로 읽는다. 글은 꼴만 옮긴 중립 견본이다

import (
	"testing"
)

// remaining: 고쳐지지 않은 지적의 심각도별 수
func remaining(fs []finding) map[string]int {
	n := map[string]int{}
	for _, f := range fs {
		if !f.fixed {
			n[f.sev]++
		}
	}
	return n
}

func wantLeft(t *testing.T, name, text string, high, mid, low int) []finding {
	t.Helper()
	fs, ok := parseAudit(text)
	n := remaining(fs)
	if !ok || n["높음"] != high || n["중간"] != mid || n["낮음"] != low {
		t.Fatalf("%s: ok %v 남은 지적 %v — 판정 높음 %d·중간 %d·낮음 %d와 같아야\n%+v", name, ok, n, high, mid, low, fs)
	}
	return fs
}

// 묶음 머리 「L-1·L-2·L-3 [낮음] 앞 차수 그대로」는 코드마다 하나 — 밑의 「- L-1: 글」이 그 지적의 제목·파일
func TestParseAuditGroupedHead(t *testing.T) {
	text := "# 감사 a1 — 레인 (2차)\n\n판정: **높음 0 · 중간 1 · 낮음 4**\n\n## 앞 차수 지적 확인\n- **M-1 고쳐짐.** 설명\n- L-1·L-2·L-3은 안 고쳤다.\n\n" +
		"## 지적\n\n### M-1 [중간] 새 중간 제목\n- 무엇이 틀렸나: 설명\n\n### L-4 [낮음] 새 낮음 제목\n- `cmd/a/b.go:3` 근거\n\n" +
		"### L-1·L-2·L-3 [낮음] 앞 차수 그대로(안 고침)\n- L-1: 첫째 이야기 `cmd/a/c.go:1`\n- L-2: 둘째 이야기\n- L-3: 셋째 이야기\n\n## 확인함(지적 없음)\n- 다른 것\n"
	fs := wantLeft(t, "묶음 머리", text, 0, 1, 4)
	var l1, l3 *finding
	for i := range fs {
		switch fs[i].title {
		case "첫째 이야기 `cmd/a/c.go:1`":
			l1 = &fs[i]
		case "셋째 이야기":
			l3 = &fs[i]
		}
	}
	if l1 == nil || l1.file != "cmd/a/c.go" || l3 == nil {
		t.Errorf("묶음 코드의 제목·파일: %+v", fs)
	}
}

// 「## 앞 차수(…) 지적 처리」·「## 앞 차수 지적 확인」도 앞 차수 절 — 그 안의 머리는 「그대로」가 아니면 고쳐진 것(수용·보강도)
func TestParseAuditPrevSectionWords(t *testing.T) {
	text := "# 감사 a2 (3차)\n\n판정: **높음 0 · 중간 0 · 낮음 0**\n\n## 앞 차수(a1) 지적 처리\n\n### [중간] 모순 → 고쳐짐\n\n" +
		"### [낮음] 기록 남김 → 지휘 지시로 유지(수용)\n\n### [낮음] 자체 점검 → 보강됨\n\n## 원 지시문 대조\n- 맞음\n"
	wantLeft(t, "앞 차수 처리 절", text, 0, 0, 0)
	text = "판정: **높음 0 · 중간 0 · 낮음 1**\n\n## 앞 차수 지적 확인\n### [낮음] 옛 것 → 반영함\n### [낮음] 옛 둘 — 그대로\n"
	wantLeft(t, "앞 차수 확인 절의 그대로", text, 0, 0, 1)
}

// 「## 낮음 (앞 차수 이월 — 바뀌지 않음)」 절의 글머리 한 줄에 「낮음 1 …, 낮음 2 …, 낮음 3 …」 — 번호마다 하나
func TestParseAuditCarriedBullet(t *testing.T) {
	text := "# 감사 a3 (2차)\n\n판정: **높음 0 · 중간 0 · 낮음 5** (새 낮음 2 + 앞 차수 낮음 1~3 이월)\n\n## 앞 지적 고침 확인\n" +
		"- **중간 1 — 고침 확인.** `cmd/a/m.go:26` 설명\n\n## 낮음 (새)\n\n### 낮음 A — 첫 새 낮음\n- 근거\n\n### 낮음 B — 둘째 새 낮음\n\n" +
		"## 낮음 (앞 차수 이월 — 바뀌지 않음)\n- 낮음 1 표 시험 범위(`x_test.go`), 낮음 2 목록 실패 때 버림(`cmd/a/n.go`), 낮음 3 구조체 다시 쓰기(`cmd/a/o.go`) — 레인이 까닭을 적음\n\n" +
		"## 운영 상태\n- 낮음 0 같은 글은 이 절 밖\n"
	fs := wantLeft(t, "이월 글머리", text, 0, 0, 5)
	files := map[string]bool{}
	for _, f := range fs {
		files[f.file] = true
	}
	if !files["x_test.go"] || !files["cmd/a/n.go"] || !files["cmd/a/o.go"] {
		t.Errorf("번호마다 파일: %+v", fs)
	}
}

// 제목이 인용한 「이미 됨」·`고쳐짐`은 고침 표시가 아니다(머리 끝 「→ 고쳐짐」은 그대로 고침)
func TestParseAuditQuotedFixedWord(t *testing.T) {
	text := "# 감사 a4\n\n## 판정 요약\n- **높음 0 · 중간 1 · 낮음 1**\n\n## 지적\n\n### 중간 1 — 「고쳐짐」 표시를 믿는다\n\n" +
		"### 낮음 3 — ⑦a 「이미 됨」은 화면으로 확인하지 않았다\n\n### 낮음 4 — 옛 것 → 고쳐짐\n"
	wantLeft(t, "인용한 고침 낱말", text, 0, 1, 1)
}
