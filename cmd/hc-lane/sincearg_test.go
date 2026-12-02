package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// --since·--until 시각은 사건 시각(초 단위 …Z)과 글자로 견주니, 받은 시각을 그 꼴로 바꿔 둔다(2026-12-03 ht-since-tz —
// +09:00 시각이 말없이 9시간 뒤부터 읽혔다)
func TestSinceArgForms(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-01T15:00:00Z":      "2026-12-01T15:00:00Z",
		"2026-12-02T00:00:00+09:00": "2026-12-01T15:00:00Z",
		"2026-12-01T15:00:00.000Z":  "2026-12-01T15:00:00Z",
		"2026-12-02T00:00+09:00":    "2026-12-01T15:00:00Z",
		"2026-12-01T15:00:00":       "2026-12-01T15:00:00Z", // 시간대 없음은 UTC(옛 뜻 그대로)
		"2026-12-01":                "2026-12-01T00:00:00Z",
	} {
		if got := sinceArg(in); got != want {
			t.Errorf("%s → %q, 바라는 것 %q", in, got, want)
		}
	}
}

func sinceEnv(t *testing.T) (string, []string) {
	t.Helper()
	bin := buildLane(t, t.TempDir())
	d, _, env := cuEnv(t)
	at := func(s string) time.Time { x, _ := time.Parse(time.RFC3339, s); return x }
	ev := cuEvent(at("2026-12-01T14:59:59Z"), "a", "착지") + cuEvent(at("2026-12-01T15:00:00Z"), "b", "착지") +
		cuEvent(at("2026-12-01T20:00:00Z"), "c", "착지") + cuEvent(at("2026-12-02T14:59:59Z"), "d", "착지") +
		cuEvent(at("2026-12-02T15:00:00Z"), "e", "착지")
	if err := os.WriteFile(d+"/state/hc-lane/events.tsv", []byte(ev), 0o644); err != nil {
		t.Fatal(err)
	}
	return bin, env
}

// 합격: 시간대 붙은 꼴과 UTC 꼴이 같은 사건 집합·같은 통계를 낸다
func TestCliSinceTimezone(t *testing.T) {
	bin, env := sinceEnv(t)
	z := runBin(t, bin, env, "events", "--since", "2026-12-01T15:00:00Z")
	k := runBin(t, bin, env, "events", "--since", "2026-12-02T00:00:00+09:00")
	if z.rc != 0 || strings.Count(z.out, "\n") != 4 || k.rc != 0 || k.out != z.out {
		t.Fatalf("events: UTC %+v\n+09:00 %+v", z, k)
	}
	z = runBin(t, bin, env, "stats", "--since", "2026-12-01T15:00:00Z", "--until", "2026-12-02T15:00:00Z")
	k = runBin(t, bin, env, "stats", "--since", "2026-12-02T00:00:00+09:00", "--until", "2026-12-03T00:00:00+09:00")
	if z.rc != 0 || k.rc != 0 || k.out != z.out {
		t.Fatalf("stats: UTC %+v\n+09:00 %+v", z, k)
	}
}

// 합격: 못 읽는 꼴은 종료 2, 표준 출력은 비어 있다
func TestCliSinceBadForm(t *testing.T) {
	bin, env := sinceEnv(t)
	for _, a := range [][]string{
		{"events", "--since", "2026/12/02"},
		{"events", "--since", "15:00"},
		{"events", "--since", "1h2"},
		{"stats", "--until", "2026/12/02"},
	} {
		if r := runBin(t, bin, env, a...); r.rc != 2 || r.out != "" || !strings.Contains(r.err, "예:") {
			t.Errorf("%q: 종료 2·출력 없음이어야: %+v", a, r)
		}
	}
}
