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
	seoul, err := time.LoadLocation("Asia/Seoul")
	if err != nil {
		t.Fatal(err)
	}
	zoned := map[string]string{ // 시간대 붙은 꼴: 위치와 상관없이 같다
		"2026-12-01T15:00:00Z":      "2026-12-01T15:00:00Z",
		"2026-12-02T00:00:00+09:00": "2026-12-01T15:00:00Z",
		"2026-12-01T15:00:00.000Z":  "2026-12-01T15:00:00Z",
		"2026-12-02T00:00+09:00":    "2026-12-01T15:00:00Z",
	}
	for _, c := range []struct {
		loc  *time.Location
		want map[string]string
	}{
		{time.UTC, map[string]string{ // UTC 위치면 옛 판과 같다
			"2026-12-01T15:00:00": "2026-12-01T15:00:00Z",
			"2026-12-01T15:00":    "2026-12-01T15:00:00Z",
			"2026-12-01":          "2026-12-01T00:00:00Z",
		}},
		{seoul, map[string]string{ // 시간대 없는 꼴은 그 위치의 시각(2026-12-03 ht-since-local)
			"2026-12-02":          "2026-12-01T15:00:00Z",
			"2026-12-02T00:00":    "2026-12-01T15:00:00Z",
			"2026-12-02T00:00:00": "2026-12-01T15:00:00Z",
		}},
	} {
		for in, want := range zoned {
			c.want[in] = want
		}
		for in, want := range c.want {
			if got := sinceArgIn(in, c.loc); got != want {
				t.Errorf("%s (%s) → %q, 바라는 것 %q", in, c.loc, got, want)
			}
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

// 합격: 시간대 없는 시각·날짜는 이 기계 시간대(TZ)로 읽는다 — TZ=Asia/Seoul에서 2026-12-02 = 2026-12-01T15:00:00Z
// (2026-12-03 ht-since-local — 사람은 이 기계 시각으로 생각한다). 바꾸는 TZ는 자식 프로세스 환경에만.
func TestCliSinceLocalTZ(t *testing.T) {
	bin, env := sinceEnv(t)
	seoul := append(env, "TZ=Asia/Seoul")
	z := runBin(t, bin, env, "events", "--since", "2026-12-01T15:00:00Z")
	for _, s := range []string{"2026-12-02", "2026-12-02T00:00", "2026-12-02T00:00:00"} {
		if k := runBin(t, bin, seoul, "events", "--since", s); z.rc != 0 || k.rc != 0 || k.out != z.out {
			t.Errorf("events --since %s (TZ=Asia/Seoul): %+v\nUTC: %+v", s, k, z)
		}
	}
	z = runBin(t, bin, env, "stats", "--since", "2026-12-01T15:00:00Z", "--until", "2026-12-02T15:00:00Z")
	k := runBin(t, bin, seoul, "stats", "--since", "2026-12-02", "--until", "2026-12-03")
	if z.rc != 0 || k.rc != 0 || k.out != z.out {
		t.Fatalf("stats: UTC %+v\nTZ=Asia/Seoul %+v", z, k)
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
