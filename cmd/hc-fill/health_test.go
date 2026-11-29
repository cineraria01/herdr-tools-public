package main

// ht-stats-health(2026-11-29): 손잡이 health_at(시)이 켜지면 그 시가 된 그날 첫 바퀴에 한 번 hc-lane stats --all --since 1d의
// 핵심 줄을 운영 사건 hc-fill-health 소식으로(열쇠 hf:health:<날짜>). 끔이면 0, 같은 날 다시 0, 수집 실패는 그 사실을 적어 한 번

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/events"
)

func hlFx(t *testing.T, statsOut string, statsRC int) {
	t.Helper()
	stFx(t, `{"machines":[]}`)
	SELF = "true" // 배경 실행기는 띄운 척만 — 몸통 healthRun은 아래에서 직접
	sc := "#!/bin/sh\ncase \"$1\" in stats) printf '%s\\n' \"$*\" >>'" + DATA + "/stats.log'; cat '" + DATA + "/stats.out'; exit " + itoa(int64(statsRC)) +
		";; esac\nprintf '%s\\n' \"$*\" >>'" + DATA + "/report.log'\n"
	for f, s := range map[string]string{"hc-lane": sc, "stats.out": statsOut} {
		if err := os.WriteFile(DATA+"/"+f, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func hlAt(day, hm string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", day+" "+hm, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

// 손잡이 끔(없음·「-」) → 띄우지 않고 표식도 없음
func TestHealthTickOff(t *testing.T) {
	for _, v := range []string{"", "health_at -"} {
		hlFx(t, "", 0)
		if v != "" {
			confLines = append(confLines, v)
		}
		if healthTick(hlAt("2026-11-29", "23:30")) {
			t.Errorf("%q: 끔인데 띄움", v)
		}
		if isFile(DATA + "/health.last") {
			t.Errorf("%q: 끔인데 표식", v)
		}
	}
}

// 켬 → 그 시 전에는 0, 그 시의 첫 바퀴에 1, 같은 날 다시 0(같은 바퀴 두 번도), 다음 날 자정 넘긴 바퀴는 그 시 전이라 0,
// 그 시를 건너뛰고 늦게 온 첫 바퀴(15:00)에 1
func TestHealthTickOncePerDay(t *testing.T) {
	hlFx(t, "", 0)
	confLines = append(confLines, "health_at 9")
	steps := []struct {
		day, hm string
		want    bool
	}{
		{"2026-11-29", "08:59", false},
		{"2026-11-29", "09:00", true},
		{"2026-11-29", "09:00", false}, // 같은 바퀴 두 번
		{"2026-11-29", "23:59", false},
		{"2026-11-30", "00:01", false}, // 자정을 걸침 — 그 시 전
		{"2026-11-30", "15:00", true},  // 9시를 건너뛴 바퀴 — 그날 한 번은
		{"2026-11-30", "16:00", false},
	}
	for _, s := range steps {
		if got := healthTick(hlAt(s.day, s.hm)); got != s.want {
			t.Errorf("%s %s: 띄움 %v, 바람 %v", s.day, s.hm, got, s.want)
		}
	}
	if b, _ := os.ReadFile(DATA + "/health.last"); strings.TrimSpace(string(b)) != "2026-11-30" {
		t.Errorf("표식은 마지막 보낸 날: %q", b)
	}
}

const hlNew = `수집: 2/3대 · 수집 못 한 기계: w(hc exec 종료 4) — 그 기계 것은 하나도 세지 않았다
정의: …
기간: 2026-11-28T00:00:00Z ~ 2026-11-29T00:00:00Z
== 착지
착지 12건 (병합기 10 · 레인 직접 2) · 묶음 크기 중앙 1 · 최대 2
제출 → 착지: n 10 · 중앙 31분 · 상위 10% 70분
완료 → 착지: n 11 · 중앙 48분 · 상위 10% 130분
== 레인 자리
막힘 5
== 건강
한 번에 착지: 8/11 (73%) · 완료 2번 2 · 3번 이상 1 · 병합기 돌려보냄 겪음 1
막힘: 도구 3 · 레인 2 · 착지 100건당 도구 25.0 · 레인 16.7
운영 막힘 → 풀림: n 2 · 중앙 12분 · 상위 10% 40분 · 안 풀림 1 · 열쇠 없음 0
== 프로젝트 github.com/org/proj
착지 7건 (병합기 7 · 레인 직접 0)
`

// 몸통: stats를 한 번 부르고 핵심 줄을 한 사건(이름 hc-fill-health · 열쇠 hf:health:<날짜> · 받는 쪽은 한 문에 맡김)
func TestHealthRunReports(t *testing.T) {
	hlFx(t, hlNew, 1) // 수집 못 한 기계가 있으면 stats는 종료 1이어도 표를 낸다
	healthRun("2026-11-29")
	st, _ := os.ReadFile(DATA + "/stats.log")
	if strings.TrimSpace(string(st)) != "stats --all --since 1d" {
		t.Errorf("stats 부름: %q", st)
	}
	rs := reports(t)
	want := "report 중간 - 하루 건강(2026-11-29, 지난 1일): 착지 12건 · 완료→착지 중앙 48분 · 제출→착지 중앙 31분 · 한 번에 착지 73% · 도구 막힘 3 · " +
		"안 풀린 운영 막힘 1 · 수집 못 한 기계: w(hc exec 종료 4) --name " + events.OpsDayHealth + " --key hf:health:2026-11-29"
	if len(rs) != 1 || rs[0] != want {
		t.Errorf("사건 한 번:\n%q\n바람\n%q", rs, want)
	}
}

// 외부 가정: 옛 판 hc-lane(건강 절 없음)은 그 칸만 모름 · 수집 실패(시간 넘김 124)는 그 사실을 적어 한 번
func TestHealthRunOldAndFail(t *testing.T) {
	old := hlNew[:strings.Index(hlNew, "== 건강")]
	old = strings.Replace(old, "수집: 2/3대 · 수집 못 한 기계: w(hc exec 종료 4) — 그 기계 것은 하나도 세지 않았다", "수집: 3/3대", 1)
	hlFx(t, old, 0)
	healthRun("2026-11-29")
	if rs := reports(t); len(rs) != 1 || !strings.Contains(rs[0], "착지 12건 · 완료→착지 중앙 48분 · 제출→착지 중앙 31분 · 한 번에 착지 모름 · 도구 막힘 모름 · 안 풀린 운영 막힘 모름 · 수집 3/3대 ") {
		t.Errorf("옛 판 출력: %q", rs)
	}
	hlFx(t, "", 124)
	healthRun("2026-11-29")
	if rs := reports(t); len(rs) != 1 || !strings.Contains(rs[0], "하루 건강(2026-11-29, 지난 1일): 수집 못 함 — hc-lane stats 종료 124(시간 넘김) — 다시 시도하지 않음") ||
		!strings.Contains(rs[0], "--key hf:health:2026-11-29") {
		t.Errorf("수집 실패: %q", rs)
	}
}
