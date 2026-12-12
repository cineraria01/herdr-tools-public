package rest

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// R(2026-12-12 ht-audit-fix-1212): 쉰 세션의 대화 기록에 Claude Code가 timestamp 없는 메타 줄(last-prompt·ai-title·mode·permission-mode·
// atis-latch·api-request-route·cost-state)을 덧붙여 파일 수정 시각만 새로워진다 — 그 수정 시각을 마지막 활동(Last)으로 읽어 끝난 읽기 감사
// 터미널이 11시간 넘게 「대화 기록이 n분 전에 바뀜」으로 남았다. 마지막 활동은 timestamp가 있는 줄의 시각이다(턴 뒤 약 3분에 붙는
// system away_summary(isMeta 요약)도 활동이 아니다). 모르는 꼴·해석 못 하는 줄·줄바꿈 없는 끝은 지금처럼 수정 시각(활동 쪽)
func TestFix1212swTranscriptLast(t *testing.T) {
	dirs(t)
	os.MkdirAll(SessDir, 0o755)
	os.WriteFile(SessDir+"/7.json", []byte(`{"sessionId":"s7"}`), 0o644)
	p := filepath.Join(ProjDir, "-w", "s7.jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	now := time.Now()
	ts := func(ago time.Duration) string { return now.Add(-ago).UTC().Format("2006-01-02T15:04:05.000Z") }
	turn := `{"type":"assistant","message":{"stop_reason":"end_turn"},"timestamp":"` + ts(11*time.Hour+2*time.Minute) + `"}` + "\n" +
		`{"type":"system","subtype":"turn_duration","isMeta":true,"timestamp":"` + ts(11*time.Hour) + `"}` + "\n"
	away := `{"type":"system","subtype":"away_summary","isMeta":true,"content":"요약","timestamp":"` + ts(11*time.Hour-3*time.Minute) + `"}` + "\n"
	meta := `{"type":"last-prompt","lastPrompt":"x","sessionId":"s7"}` + "\n" + `{"type":"ai-title","aiTitle":"x","sessionId":"s7"}` + "\n" +
		`{"type":"mode","mode":"x","sessionId":"s7"}` + "\n" + `{"type":"permission-mode","permissionMode":"x","sessionId":"s7"}` + "\n" +
		`{"type":"atis-latch","atis":{},"sessionId":"s7"}` + "\n" + `{"type":"api-request-route","provider":"x","sessionId":"s7"}` + "\n" +
		`{"type":"cost-state","modelUsage":{},"sessionId":"s7"}` + "\n"
	last := func(body string) float64 {
		t.Helper()
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		v := Look(map[string]any{"pid": 7.0}, float64(now.UnixMilli()), 3.6e7, noPS, nil)
		if v.State != Quiet {
			t.Fatalf("쉼이어야: %+v", v)
		}
		return v.Last
	}
	near := func(got float64, ago time.Duration) bool {
		return math.Abs(got-float64(now.Add(-ago).UnixMilli())) < 2000
	}
	if got := last(turn + away + meta + meta); !near(got, 11*time.Hour) {
		t.Errorf("메타 줄만 붙은 기록: Last %s 전, 바람 11시간 전(턴 끝)", time.Duration(float64(now.UnixMilli())-got)*time.Millisecond)
	}
	if got := last(turn + `{"type":"user","message":{"content":"다시"},"timestamp":"` + ts(5*time.Minute) + `"}` + "\n" + meta); !near(got, 5*time.Minute) {
		t.Error("메타 앞의 실제 대화 줄 시각을 써야")
	}
	// 보호: 모르는 꼴·해석 못 하는 줄·줄바꿈 없는 끝·timestamp 꼴 틀림은 수정 시각(방금)
	for name, tail := range map[string]string{
		"모르는 메타 꼴":    `{"type":"brand-new-meta","sessionId":"s7"}` + "\n",
		"해석 못 하는 줄":   "{깨짐\n",
		"줄바꿈 없는 끝":    `{"type":"mode","mode":"x"}`,
		"timestamp 꼴": `{"type":"user","timestamp":"어제"}` + "\n",
	} {
		if got := last(turn + meta + tail); !near(got, 0) {
			t.Errorf("%s: 수정 시각(방금)이어야 — Last %s 전", name, time.Duration(float64(now.UnixMilli())-got)*time.Millisecond)
		}
	}
	// 64KB 창이 메타 줄로만 차면(앞에 잘린 줄) 모름 — 수정 시각
	if got := last(turn + strings.Repeat(meta, 400)); !near(got, 0) {
		t.Error("창 안에 시각 있는 줄이 없으면 수정 시각")
	}
}
