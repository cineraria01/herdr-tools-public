package rest

// ht-audit-fix-1212 K4 보완: AgySince는 last_modified_time(초·ms·날짜 글 — agyMs)이 since 이후인 줄만, 시각을 못 읽는 줄은 뺀다.
// TailActive는 lastActive와 같은 규칙(끝 메타 줄·away_summary 건너뜀, 모르는 꼴은 ok 거짓)

import (
	"testing"
	"time"
)

func TestAgySince(t *testing.T) {
	rows := [][]string{{"a", "w", "100"}, {"b", "w", "2026-12-09 09:21:22.598+00:00"}, {"c", "w", "?"}, {"d", "w"}, {"e", "w", "300000"}}
	got := AgySince(rows, 200000)
	if len(got) != 2 || got[0][0] != "b" || got[1][0] != "e" {
		t.Fatalf("since 뒤(날짜 글·ms)만, 못 읽는 시각·칸 없음은 뺌: %v", got)
	}
}

func TestTailActive(t *testing.T) {
	b := []byte(`{"type":"assistant","timestamp":"2026-12-12T01:00:00Z"}` + "\n" + `{"type":"last-prompt"}` + "\n" +
		`{"type":"system","subtype":"away_summary","timestamp":"2026-12-12T05:00:00Z"}` + "\n")
	want := float64(time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC).UnixMilli())
	if at, ok := TailActive(b, false); !ok || at != want {
		t.Fatalf("메타·away_summary 뒤 마지막 활동 줄의 시각: %v %v (바람 %v)", at, ok, want)
	}
	if _, ok := TailActive(b[:len(b)-1], false); ok {
		t.Fatal("줄바꿈 없는 끝은 모름")
	}
	if _, ok := TailActive([]byte(`{"type":"new-meta"}`+"\n"), false); ok {
		t.Fatal("모르는 메타 꼴은 모름")
	}
	if _, ok := TailActive([]byte(`{"type":"last-prompt"}`+"\n"), true); ok {
		t.Fatal("창 앞이 잘렸고 창에 활동 줄이 없으면 모름")
	}
}
