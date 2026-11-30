package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// ops-state-trim(2026-11-24): 병합 줄 절을 이 기계에 있는 병합기 일지로 채운다(읽기만, 원격 호출 없음), 다른 기계 병합기는 모름+까닭.
// 배포 기록에 건너뜀만 있는 기계는 「대상 아님」(모름이 아님).

// stMerge: 병합기 살아 있음 기록(프로젝트 app, 병합기 기계 mach)과 hc-lane 상태 폴더(XDG_STATE_HOME)
func stMerge(t *testing.T, mach string) string {
	t.Helper()
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"}]}`)
	now := time.Now().Unix()
	if err := os.WriteFile(DATA+"/merger-alive.tsv", []byte(strings.Join([]string{"app", mach, "alive", itoa(now - 600), "-", "1", "-", itoa(now - 30), "-", "-"}, "\t")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := t.TempDir()
	t.Setenv("XDG_STATE_HOME", st)
	if err := os.MkdirAll(st+"/hc-lane", 0o755); err != nil {
		t.Fatal(err)
	}
	return st + "/hc-lane/merger-journal.tsv"
}

func jrow(at time.Time, lane, res, cand, why string, sec int) string {
	u := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	return strings.Join([]string{u(at), "1795000000-" + lane, lane, "id", "-", "-", "1", u(at.Add(-time.Duration(sec) * time.Second)), u(at), res, cand, why}, "\t")
}

// maAliveRec: 병합기 살아 있음 줄(프로젝트 app, 병합기 기계 mach)에 run 바퀴가 받아 둔 병합기 기록 한 장(hist는 JSON 조각, 빈 값이면 없음 —
// 옛 판 hc-merger)
func maAliveRec(t *testing.T, mach, hist string) {
	t.Helper()
	n := time.Now().Unix()
	rec := `{"v":1,"at":` + itoa(n) + `,"progress_at":` + itoa(n-2400) + `,"phase":"round","phase_since":` + itoa(n-2400)
	if hist != "" {
		rec += `,"hist":` + hist
	}
	if err := os.WriteFile(DATA+"/merger-alive.tsv", []byte(strings.Join([]string{"app", mach, "alive", itoa(n - 600), "-", "1", "-", itoa(n - 30), "-", "-", "-", "-",
		rec + `}`, "-"}, "\t")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ⑤ 병합기 기록의 일지 요약(병합기가 그 기계 일지의 자기 줄로 센 것)으로 이력을 채운다 — 병합기가 다른 기계(w)여도 같은 길이고, 이 기계에
// 남은 묵은 일지(병합기를 옮기기 전 것)는 읽지 않는다(ht-merger-record-one). 마지막 바퀴는 기록의 마지막 진행 시각(40분)
func TestStateMergeHist(t *testing.T) {
	for _, mach := range []string{"w", "m"} {
		jf := stMerge(t, mach)
		now := time.Now()
		// 이 기계의 묵은 일지: 쓰이면 착지 시간 60·건너뜀 0이 나온다
		os.WriteFile(jf, []byte(jrow(now.Add(-10*time.Hour), "lane-old", "착지", "c0", "착지, 직접 검증(추측 없음)", 60)+"\n"), 0o644)
		maAliveRec(t, mach, `{"n":20,"why":"최근 착지 1번","lands":1,"skipped":1,"delegated":1,"verify_s":300,"last":`+itoa(now.Unix()-120)+`}`)
		s := stateCollect(now)
		if len(s.Merge) != 1 {
			t.Fatalf("병합 줄: %+v", s.Merge)
		}
		g := s.Merge[0]
		if g.LastRoundAgeS == nil || *g.LastRoundAgeS < 2390 || *g.LastRoundAgeS > 2410 || g.RecentVerifyS == nil || *g.RecentVerifyS != 300 ||
			g.SkipRatio == nil || *g.SkipRatio != 1 || g.Lands == nil || *g.Lands != 1 || g.Delegated == nil || *g.Delegated != 1 || strings.Contains(g.Why, "모름") {
			t.Errorf("병합기 %s 기록의 일지 요약: %+v", mach, g)
		}
	}
}

// ⑤ 기록은 있는데 일지 요약이 없음(그 기계 hc-merger가 옛 판) — 수는 모름(nil)과 까닭, 이 기계 일지가 있어도 쓰지 않는다. 일지를 못 읽었으면
// 그 까닭. 프로젝트 모르는 옛 줄을 뺐으면 그 수
func TestStateMergeHistUnknown(t *testing.T) {
	jf := stMerge(t, "m")
	os.WriteFile(jf, []byte(jrow(time.Now(), "lane-a", "착지", "c1", "착지", 60)+"\n"), 0o644)
	maAliveRec(t, "m", "")
	g := stateCollect(time.Now()).Merge[0]
	if g.Lands != nil || g.RecentVerifyS != nil || !strings.Contains(g.Why, "이력 모름") || !strings.Contains(g.Why, "옛 판") {
		t.Errorf("요약 없음: %+v", g)
	}
	maAliveRec(t, "m", `{"n":20,"err":"병합기 일지 못 읽음: 권한"}`)
	if g := stateCollect(time.Now()).Merge[0]; g.Lands != nil || !strings.Contains(g.Why, "이력 모름(병합기 일지 못 읽음: 권한)") {
		t.Errorf("일지 못 읽음: %+v", g)
	}
	maAliveRec(t, "w", `{"n":20,"why":"최근 착지 0번","old":3}`)
	if g := stateCollect(time.Now()).Merge[0]; g.Lands == nil || *g.Lands != 0 || !strings.Contains(g.Why, "옛 일지 줄 3개 뺌(병합기 기계 w — 후보 커밋 없음·같은 큐·레인 줄 없음)") {
		t.Errorf("옛 줄 뺌: %+v", g)
	}
}

// 기록을 못 읽은 병합기(이 기계 일지가 있어도)는 이력도 모름 — 까닭은 기록 쪽 하나(stateRec)
func TestStateMergeNoRec(t *testing.T) {
	jf := stMerge(t, "m")
	os.WriteFile(jf, []byte(jrow(time.Now(), "lane-a", "착지", "c1", "착지", 60)+"\n"), 0o644)
	g := stateCollect(time.Now()).Merge[0]
	if g.LastRoundAgeS != nil || g.RecentVerifyS != nil || g.Lands != nil || !strings.Contains(g.Why, "기록") {
		t.Errorf("기록 없음: %+v", g)
	}
}

// 배포 기록에 건너뜀만 있는 기계는 대상 아님(모름 아님), 실패만 있는 기계는 그대로 모름
func TestStateDeployNotTarget(t *testing.T) {
	stFx(t, "")
	if err := os.MkdirAll(HOME+"/.local/state/herdr-sync", 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(HOME+"/.local/state/herdr-sync/deploy.tsv", []byte("2026-11-24T10:00:00+09:00\t배포\t0\taaaaaaaaaaaa\ts\tc\tby\tp=씀 q=건너뜀 r=실패\n"), 0o644)
	var s opsstate.State
	stateDeploy(&s, time.Now())
	by := map[string]opsstate.Deploy{}
	for _, d := range s.Deploy {
		by[d.Machine] = d
	}
	if by["q"].Why != opsstate.DeployNotTarget || by["r"].Why == opsstate.DeployNotTarget || by["r"].Version != "" {
		t.Errorf("배포: %+v", s.Deploy)
	}
}
