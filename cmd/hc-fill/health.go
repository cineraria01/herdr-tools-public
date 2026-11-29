package main

// health.go: 하루 한 번 건강 보고(ht-stats-health, 2026-11-29) — 손잡이 health_at(시, 이 기계 시간대)이 켜지면 그 시가 된(또는 지난) 그날 첫
// 바퀴에 한 번 바퀴 밖 배경(<SELF> _health <날짜>)으로 hc-lane stats --all --since 1d를 돌려 핵심 줄을 운영 사건 hc-fill-health 소식으로 적는다.
// 받는 쪽은 한 문(hc-lane watch — 주인 없는 운영 사건이라 대표 지휘). 하루 한 번은 표식 health.last(날짜)로 — 띄우기 전에 적으니 수집이
// 실패해도 그날 다시 하지 않는다(실패는 글에 적어 한 번). stats가 오래 걸려도 바퀴는 기다리지 않는다(gc와 같은 배경 틀, hc-lane 상한 proc.Limit)

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"herdr-tools/internal/proc"
)

func init() { register("_health", healthMain) }

// healthTick: 띄웠으면 true
func healthTick(now time.Time) bool {
	h := conf("health_at")
	if h == "" || h == "-" || !isDigits(h) || now.Hour() < atoi10(h) {
		return false
	}
	day := now.Format("2006-01-02")
	if s, _ := readFile(DATA + "/health.last"); strings.TrimSpace(s) == day {
		return false
	}
	if dry {
		say("하루 건강(%s): 보낼 차례 — dry-run이라 안 띄움", day)
		return false
	}
	if err := writeAtomic(DATA+"/health.last", day+"\n"); err != nil {
		say("하루 건강(%s): 표식을 못 적음(%v) — 다음 바퀴에 다시", day, err)
		return false
	}
	pid, err := bgSpawn(DATA+"/health.log", "_health", day) // 바퀴와 따로(stats는 기계마다 hc exec — 바퀴보다 길 수 있다)
	if err != nil {
		healthSend(day, fmt.Sprintf("수집 못 함 — 실행기를 못 띄움(%v) — 다시 시도하지 않음", err))
		return true
	}
	say("하루 건강(%s): 배경으로 띄움(pid %d) — 출력 %s/health.log", day, pid, DATA)
	return true
}

func healthMain(args []string) {
	if len(args) != 1 {
		usage()
	}
	healthRun(args[0])
}

// healthRun: 배경 몸통 — stats 한 번, 핵심 줄 한 사건
func healthRun(day string) {
	out, rc := Cmd{Name: "hc-lane", Args: []string{"stats", "--all", "--since", "1d"}, Unset: []string{"HC_TERMINAL_ID", "HC_LANE"}}.Run()
	healthSend(day, healthMsg(out, rc))
}

func healthSend(day, body string) {
	msg := "하루 건강(" + day + ", 지난 1일): " + body
	if hcLaneReport("중간", msg, "hc-fill-health", "", "hf:health:"+day) != 0 {
		say("하루 건강(%s): 사건을 못 적음 — %s", day, msg)
		return
	}
	say("하루 건강 → 한 문: %s", msg)
}

var (
	hlMid   = regexp.MustCompile(`중앙 ([0-9]+분)`)
	hlOnce  = regexp.MustCompile(`\(([0-9]+%|-)\)`)
	hlTool  = regexp.MustCompile(`도구 ([0-9]+)`)
	hlOpen  = regexp.MustCompile(`안 풀림 ([0-9]+)`)
	hlLands = regexp.MustCompile(`^착지 ([0-9]+)건`)
)

// healthMsg: stats 출력에서 핵심 줄(첫 「== 착지」 절과 「== 건강」 절 — 프로젝트·날짜 절은 뒤라 첫 줄만 본다). 없는 줄(옛 판 hc-lane)은 모름.
// stats 종료 1은 수집 못 한 기계가 있어도 표를 낸 것이라 그대로 읽고, 표가 없으면(그 밖의 종료·시간 넘김) 수집 못 함
func healthMsg(out string, rc int) string {
	if (rc != 0 && rc != 1) || !strings.Contains(out, "\n기간: ") {
		why := ""
		if rc == proc.TimeoutCode {
			why = "(시간 넘김)"
		}
		return fmt.Sprintf("수집 못 함 — hc-lane stats 종료 %d%s — 다시 시도하지 않음", rc, why)
	}
	got := map[string]string{}
	first := func(k, v string) {
		if _, ok := got[k]; !ok {
			got[k] = v
		}
	}
	sub := func(re *regexp.Regexp, l string) string {
		if m := re.FindStringSubmatch(l); m != nil {
			return m[1]
		}
		return "-"
	}
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "수집: "):
			c, bad, ok := strings.Cut(l, " · 수집 못 한 기계: ")
			if ok {
				bad, _, _ = strings.Cut(bad, " — 그 기계 것은")
				first("수집", "수집 못 한 기계: "+bad)
			} else {
				first("수집", "수집 "+strings.TrimPrefix(c, "수집: "))
			}
		case hlLands.MatchString(l):
			first("착지", sub(hlLands, l)+"건")
		case strings.HasPrefix(l, "완료 → 착지: "):
			first("완료", sub(hlMid, l))
		case strings.HasPrefix(l, "제출 → 착지: "):
			first("제출", sub(hlMid, l))
		case strings.HasPrefix(l, "한 번에 착지: "):
			first("한 번", sub(hlOnce, l))
		case strings.HasPrefix(l, "막힘: 도구 "):
			first("도구", sub(hlTool, l))
		case strings.HasPrefix(l, "운영 막힘 → 풀림: "):
			first("안 풀림", sub(hlOpen, l))
		}
	}
	g := func(k string) string {
		if v, ok := got[k]; ok {
			return v
		}
		return "모름"
	}
	return fmt.Sprintf("착지 %s · 완료→착지 중앙 %s · 제출→착지 중앙 %s · 한 번에 착지 %s · 도구 막힘 %s · 안 풀린 운영 막힘 %s · %s",
		g("착지"), g("완료"), g("제출"), g("한 번"), g("도구"), g("안 풀림"), g("수집"))
}
