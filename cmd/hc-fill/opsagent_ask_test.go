package main

// ht-oa-ask-none(2026-12-01): 운영 에이전트가 넘길 것이 없다는 뜻으로 「사람이 정한다: 없음 — …」을 쓰자 결과 파일 읽기가
// 그 줄을 그대로 막힘 사건으로 보냈다(대표 지휘에 거짓 막힘 알림). 넘길 것 없음(없음·-·빈 값 — 뒤에 「 — 까닭」이 붙어도)은
// 사건 없이 일지에 한 줄, 「없음표 …」처럼 낱말이 이어지는 진짜 내용은 지금처럼 막힘. 한 바퀴 다섯 상한 그대로

import (
	"os"
	"strings"
	"testing"
	"time"
)

// 판정 하나: 넘길 것인가(「사람이 정한다:」 뒤 내용)
func TestOpsAgentAskHandoff(t *testing.T) {
	for l, want := range map[string]bool{
		"사람이 정한다: 없음 — hc kill mini-m6-3/t15tz는 필요 없음(배경 실행이 끝나 hc-sweep이 닫을 차례)": false,
		"사람이 정한다: 없음":           false,
		"사람이 정한다: 없음.":          false,
		"사람이 정한다: 없음(넘길 것이 없다)": false,
		"사람이 정한다:없음—까닭":         false,
		"사람이 정한다: -":            false,
		"사람이 정한다: - 까닭":         false,
		"사람이 정한다:":              false,
		"사람이 정한다:   ":           false,
		"사람이 정한다: 없음표 기계를 넣을지 — 권함 넣지 않음":   true,
		"사람이 정한다: 없음2 표식을 지울지":              true,
		"사람이 정한다: --force를 붙일지":             true,
		"사람이 정한다: -x 옵션을 붙일지":               true,
		"사람이 정한다: lane-b 선행 — 산출물이 필요한지 모름": true,
		"사람이 정한다: 레인에 없음이라 적힌 칸 — 권함 지움":    true,
	} {
		if got := oaAsk(l); got != want {
			t.Errorf("넘길 것인가(%q) = %v, 바람 %v", l, got, want)
		}
	}
}

// 끝 바퀴: 넘길 것 없음 셋 → 막힘 0, 일지 셋. 진짜 내용(없음표…)은 막힘. 요약 줄은 첫 줄 그대로
func TestOpsAgentAskNoneNoAlert(t *testing.T) {
	oaFx(t, "ops_agent 조치")
	now := time.Now()
	opsAgentTick(now)
	r := oaRunNow(t)
	res := "할 일 없음\n사람이 정한다: 없음 — hc kill mini-m6-3/t15tz는 필요 없음\n사람이 정한다: -\n사람이 정한다:\n사람이 정한다: 없음표 기계를 넣을지 — 권함 넣지 않음\n"
	if err := os.WriteFile(r.Dir+"/result", []byte(res), 0o644); err != nil {
		t.Fatal(err)
	}
	opsAgentTick(now.Add(time.Minute))
	rep := reports(t)
	if n := grepN(rep, "막힘 - 사람이 정한다:"); n != 1 || grepN(rep, "막힘 - 사람이 정한다: 없음표 기계를 넣을지") != 1 {
		t.Fatalf("막힘은 진짜 내용 하나만이어야 (%d): %q", n, rep)
	}
	if grepN(rep, "중간 - 운영 에이전트 끝: 할 일 없음 (끝남") != 1 {
		t.Errorf("끝 사건: %q", rep)
	}
	jb, _ := os.ReadFile(DATA + "/journal.jsonl")
	if n := strings.Count(string(jb), `"action":"넘길 것 없음"`); n != 3 {
		t.Errorf("일지에 넘길 것 없음 세 줄이어야 (%d): %s", n, jb)
	}
	if !strings.Contains(string(jb), "hc kill mini-m6-3/t15tz는 필요 없음") {
		t.Errorf("일지에 까닭이 없다: %s", jb)
	}
}

// 한 바퀴 다섯 상한 그대로 — 넘길 것 없음 줄은 다섯에 안 든다(진짜 여섯 중 다섯)
func TestOpsAgentAskFiveCap(t *testing.T) {
	oaFx(t, "ops_agent 조치")
	now := time.Now()
	opsAgentTick(now)
	r := oaRunNow(t)
	var b strings.Builder
	b.WriteString("요약\n사람이 정한다: 없음\n사람이 정한다: -\n")
	for _, x := range []string{"가", "나", "다", "라", "마", "바"} {
		b.WriteString("사람이 정한다: 항목 " + x + " — 권함 기다림\n")
	}
	if err := os.WriteFile(r.Dir+"/result", []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	opsAgentTick(now.Add(time.Minute))
	rep := reports(t)
	if n := grepN(rep, "막힘 - 사람이 정한다: 항목 "); n != 5 || grepN(rep, "막힘 - 사람이 정한다: 항목 바") != 0 {
		t.Fatalf("다섯까지(앞 다섯): %d %q", n, rep)
	}
}
