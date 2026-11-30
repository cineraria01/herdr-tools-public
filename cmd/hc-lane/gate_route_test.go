package main

// ht-age-alert-route(2026-12-01 재감사): 손댈 것 사건(hc-fill-advise)의 받는 쪽. 재감사의 재현 시험을 이름을 고쳐 넣었다

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/tri"
)

// opsLine: hc-fill이 적는 손댈 것 사건 꼴(터미널 -, 실행 -, 14칸 ops)
func opsLine(at time.Time, msg, to, key, repo string) string {
	return strings.Join([]string{at.UTC().Format(time.RFC3339), "ctl", "-", events.OpsAdvise, "중간", "-", msg, "-", to, "-", "-", key, repo, "ops"}, tab)
}

// 1-가: 올린 단계는 주인 사건(--to)과 대표 사건(13칸 저장소)이 같은 글로 같은 초에 적힌다 — 대표 사건에 키가 있으면 둘 다 문에 든다.
// 대조: 키가 없으면(고치기 전 hc-fill — 운영 에이전트 끔) 뜻 열쇠가 같아 대표 몫이 버려진다
func TestGateUpRepSameSecond(t *testing.T) {
	now := time.Now()
	msg := "손댈 것: 풀 수 있는 대기: lane-x — 2단계"
	own := opsLine(now, msg, "m/t1", "-", "-")
	rep := opsLine(now, msg, "-", "hf:advise:rep:"+strconv.FormatInt(now.Unix(), 10)+":app", "github.com/some/app")
	old := opsLine(now, msg, "-", "-", "github.com/some/app")
	k := newCwdKit(t)
	run := func(ls ...string) []string {
		e := &ev{ec: "watch", ed: k.d + "/st/hc-lane", cur: k.d + "/cur"}
		return e.newEvents(nil, ls, "")
	}
	got, was := run(own, rep), run(own, old)
	t.Logf("대표 사건에 키: 문에 든 것 %d · 키 없음(고치기 전): %d", len(got), len(was))
	if len(got) != 2 || len(was) != 1 {
		t.Fatalf("키 있음 %d(2여야) · 키 없음 %d(1 — 대조)", len(got), len(was))
	}
}

// 1-다: 저장소 칸이 없는 손댈 것 사건(배포 밀림 등 — 전역 대표 몫)은 창에 다른 프로젝트의 손댈 것 사건이 있어도 그 대표에게 가지 않는다.
// 레인 이름 → 저장소 표(laneRepos)는 진짜 레인 사건만 — 운영 사건은 이름이 모두 hc-fill-advise다
func TestGateAdviseRepoNoLeak(t *testing.T) {
	now := time.Now()
	rep := opsLine(now.Add(-20*time.Minute), "손댈 것: 병합 줄이 느림: a", "-", "-", repoA)
	glob := opsLine(now.Add(-1*time.Minute), "손댈 것: 배포 w: 3커밋 밀림(abc)", "-", "-", "-")
	live := map[string]tri.State{"ca": tri.Yes, "cg": tri.Yes}
	reps := map[string][]string{"": {"cg"}, repoA: {"ca"}}
	alone := stubWorld(now, []string{glob}, live, reps).judge(events.Cols(glob))
	with := stubWorld(now, []string{rep, glob}, live, reps).judge(events.Cols(glob))
	own := stubWorld(now, []string{rep, glob}, live, reps).judge(events.Cols(rep))
	t.Logf("배포 밀림만: %s · 프로젝트 a 사건과 함께: %s · 프로젝트 a 사건: %s", alone.to, with.to, own.to)
	if alone.to != "cg" || with.to != "cg" || own.to != "ca" {
		t.Fatalf("저장소 칸 없는 손댈 것은 전역 대표(cg) — 혼자 %s · 함께 %s, 저장소 칸 있는 것은 그 대표(ca) %s", alone.to, with.to, own.to)
	}
	// 진짜 레인은 지금처럼 이름으로 물려받는다
	if m := laneRepos([]string{gl(now, "t5", "lane-c", "중간", "x", "-", "-", "-", repoA), rep}); m["lane-c"] != repoA || m[events.OpsAdvise] != "" {
		t.Fatalf("laneRepos: %v", m)
	}
}
