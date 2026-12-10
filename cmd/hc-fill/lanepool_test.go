package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"herdr-tools/internal/tri"
)

// hc-fill-agent-fallback(2026-12-11 실측): 손잡이 lane_agent agy,claude에서 TeamAgy 풀이 소진돼 agy가 첫 턴에
// 「RESOURCE_EXHAUSTED (code 429): TeamAgy pool exhausted … Retry in 182348s.」로 error에 멈췄는데, 풀 점검(probe)은 계정이 있다고 ok를
// 내 같은 레인을 다시 띄울 때마다 agy를 골랐다(한 프로젝트의 레인, mini-m4 t15cq·t15cr). 본 429를 그 기계·풀의 건너뜀 기록으로 남겨
// 모든 프로필 고르기(poolAvail)가 보고, 레인은 같은 작업 트리에서 다음 프로필로 이어 띄운다

// lpFx: 떠 있는 쓰기 줄 w1의 agy 터미널이 풀 소진 error. 풀 점검은 teamagy·pxc 모두 ok(사고 때 꼴)
func lpFx(t *testing.T, poolLine, msg string) *rvT {
	t.Helper()
	k := rvFx(t)
	k.wr("hc", poolAuditHC(k.d))
	k.wr("status.msg", msg)
	k.wr("terms.tsv", "m/w1\tw1\t1700000000000\terror\t"+k.wt+"\n")
	TERMS = []Term{{"m", "m/w1", "agy", "w1", "error", k.wt}}
	confLines = append(confLines, "lane_agent agy,claude")
	cfg := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfg, "config"), []byte("agent.agy teamagy run -- {task}\nagent.claude pxc run -- claude {task}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_TOOLS_CONFIG", cfg)
	knobOnce, knobES = sync.Once{}, nil
	oldPool, oldProbe, oldStat, oldPSD := poolCmd, PROBE, POOLSTAT, poolStatData
	poolCmd = func() string { return "teamagy pxc" }
	t.Cleanup(func() {
		poolCmd, PROBE, POOLSTAT, poolStatData = oldPool, oldProbe, oldStat, oldPSD
		knobOnce, knobES = sync.Once{}, nil
	})
	PROBE = map[string]map[string]string{"m": {"pool": poolLine}}
	poolStatSave(nowUnix())
	return k
}

func (k *rvT) lpKills() int { return strings.Count(k.read("hc.log"), "kill m/w1\n") }

// ① 사고 장면: 풀 점검은 teamagy ok인데 agy 터미널이 429 error → 그 주소만 닫고 같은 작업 트리에 claude로 이어 띄움, 건너뜀 기록은 Retry in까지
func TestLanePoolExhaustedRevivesNextProfile(t *testing.T) {
	k := lpFx(t, "ok 쓸 계정 2 (teamagy 1·pxc 1)", poolExhaustedText)
	before := nowUnix()
	lanePoolTick()
	if k.lpKills() != 1 {
		t.Fatalf("닫기 %d번, 바람 1\n%s", k.lpKills(), k.read("hc.log"))
	}
	ll := k.read("lane.log")
	if k.launches() != 1 || !strings.Contains(ll, "-- pxc run -- claude ") || strings.Contains(ll, "-- teamagy") {
		t.Fatalf("claude로 한 번 이어 띄워야:\n%s", ll)
	}
	if q := qrow("w1"); q.F(qState) != "up" || q.F(qAddr) != "m/w1b" || q.F(qRID) != "r1" {
		t.Fatalf("줄이 새 실행에 묶여야: %v", q)
	}
	r := poolStatLoad()["m"]["teamagy"]
	if r.Hold < before+5247 || r.Hold > nowUnix()+5247 {
		t.Fatalf("건너뜀 기록이 Retry in 5247초 뒤까지여야: %+v (지금 %d)", r, before)
	}
	if poolAvail("m", "teamagy") != tri.No || poolAvail("m", "pxc") != tri.Yes {
		t.Fatalf("풀 판정: agy %v claude %v", poolAvail("m", "teamagy"), poolAvail("m", "pxc"))
	}
	if !strings.Contains(ll, "report 중간 ") || !strings.Contains(ll, "풀 소진") {
		t.Fatalf("주인 지휘에 중간 한 줄:\n%s", ll)
	}
	// 손으로 hc-fill revive를 불러도(사고 때 지휘가 한 길) 같은 기록으로 claude를 고른다
	if p, ok := agentPickOn([]string{"agy", "claude"}, "m"); !ok || p != "claude" {
		t.Fatalf("다음 고르기: %q %v", p, ok)
	}
}

// ② 건너뜀 기록은 다음 풀 점검이 ok로 덮어도 남고, 그 시각이 지나면 풀린다. Retry in이 없으면 다음 풀 점검 간격까지
func TestPoolHoldSurvivesProbeAndExpires(t *testing.T) {
	_ = lpFx(t, "ok 쓸 계정 2 (teamagy 1·pxc 1)", poolExhaustedText)
	now := nowUnix()
	if px := poolHoldExhausted("m", []string{"agy", "claude"}, "", "w1@1", poolExhaustedText, now); px != "teamagy" {
		t.Fatalf("글에 이름이 나온 풀: %q", px)
	}
	PROBE = map[string]map[string]string{"m": {"pool": "ok 쓸 계정 2 (teamagy 1·pxc 1)"}}
	poolStatSave(now + 60)
	POOLSTAT = nil // 파일에서 다시 읽어도
	if poolAvail("m", "teamagy") != tri.No {
		t.Fatalf("점검이 덮어도 건너뜀이 남아야: %+v", poolStatLoad()["m"]["teamagy"])
	}
	if r := poolStatLoad()["m"]["teamagy"]; r.Hold != now+5247 || r.State != "ok" || r.At != now+60 {
		t.Fatalf("점검 값은 새로, 건너뜀은 그대로: %+v", r)
	}
	// 시각이 지난 기록은 다음 점검이 지운다
	PROBE = map[string]map[string]string{"m": {"pool": "ok 쓸 계정 2 (teamagy 1·pxc 1)"}}
	poolStatSave(now + 6000)
	if r := poolStatLoad()["m"]["teamagy"]; r.Hold != 0 {
		t.Fatalf("지난 건너뜀은 지워야: %+v", r)
	}
	// Retry in 없는 429 — 다음 풀 점검까지(cdPool 간격). 글에 풀 이름도 터미널 종류도 없으면 지금 그 기계에서 고를 프로필의 풀.
	// 다른 사건(w1@2)이라 지난 앞 사건 뒤에 새로 적는다
	if px := poolHoldExhausted("m", []string{"agy", "claude"}, "", "w1@2", "429 Too Many Requests", now); px != "teamagy" {
		t.Fatalf("이름 없는 429는 고른 프로필의 풀: %q", px)
	}
	if r := poolStatLoad()["m"]["teamagy"]; r.Hold != now+cdPool.every {
		t.Fatalf("Retry in 없으면 다음 풀 점검까지: %+v", r)
	}
}

// ③ 다른 오류(error지만 풀 소진 아님)는 닫지도 기록하지도 않는다
func TestLanePoolOtherErrorStays(t *testing.T) {
	k := lpFx(t, "ok 쓸 계정 2 (teamagy 1·pxc 1)", "compile failed")
	lanePoolTick()
	if k.lpKills() != 0 || k.launches() != 0 || poolStatLoad()["m"]["teamagy"].Hold != 0 {
		t.Fatalf("다른 오류는 그대로:\n%s\n%+v", k.read("hc.log"), poolStatLoad()["m"])
	}
}

// ④ 폴백 프로필도 그 기계에 쓸 수 없으면(pxc 0) 기록만 남기고 닫지 않는다 — 다음 바퀴도 되풀이하지 않는다
func TestLanePoolNoAlternativeKeeps(t *testing.T) {
	k := lpFx(t, "ok 쓸 계정 1 (teamagy 1·pxc 0)", poolExhaustedText)
	lanePoolTick()
	lanePoolTick()
	if k.lpKills() != 0 || k.launches() != 0 {
		t.Fatalf("대안이 없으면 닫지 않음:\n%s", k.read("hc.log"))
	}
	if poolAvail("m", "teamagy") != tri.No {
		t.Fatal("기록은 남겨야(풀이 돌아오면 그때 고른다)")
	}
	if strings.Count(k.read("lane.log"), "report ") != 0 {
		t.Fatalf("알림 없음:\n%s", k.read("lane.log"))
	}
}

// ⑤ 이름·실행이 그 줄이 띄운 것이 아니면(try.tsv와 다름) 닫지 않는다
func TestLanePoolRunMismatch(t *testing.T) {
	k := lpFx(t, "ok 쓸 계정 2 (teamagy 1·pxc 1)", poolExhaustedText)
	k.wr("terms.tsv", "m/w1\tw1\t1700000000999\terror\t"+k.wt+"\n")
	lanePoolTick()
	if k.lpKills() != 0 || k.launches() != 0 {
		t.Fatalf("다른 실행은 닫지 않음:\n%s", k.read("hc.log"))
	}
}

// 감사 길도 같은 원인: 풀 점검이 teamagy ok여도 429를 본 감사 차수는 다음 프로필(grok)로 — 고치기 전에는 agy를 다시 골랐다
func TestAuditPoolExhaustedProbeOkStillFallsBack(t *testing.T) {
	k := poolAuditSetup(t, poolExhaustedText, "ok 쓸 계정 2 (teamagy 1·teamgrok 1)")
	out := captureOut(t, func() { k.round() })
	if !strings.Contains(out, "프로필 grok") {
		t.Fatalf("grok을 골라야:\n%s", out)
	}
	if poolAvail("m", "teamagy") != tri.No {
		t.Fatalf("감사 길도 건너뜀을 남겨야: %+v", poolStatLoad()["m"])
	}
}

// lpShiftHold: 기록된 그 풀의 건너뜀 시각을 바꿔 쓴다 — 바퀴 사이에 시각이 흐른 것처럼
func lpShiftHold(t *testing.T, px string, hold int64) {
	t.Helper()
	cur := poolStatLoad()
	r, ok := cur["m"][px]
	if !ok || r.Hold == 0 {
		t.Fatalf("건너뜀 기록이 있어야: %+v", cur["m"])
	}
	r.Hold = hold
	cur["m"][px] = r
	poolStatWrite(cur)
	POOLSTAT = nil
}

// ⑥ 감사 atpui1b 중간 1: 대안이 없어 error 터미널이 남으면 같은 사건(같은 실행)은 한 번만 적는다 — 다음 바퀴(시각이 흐른 뒤)에
// 건너뜀 시각을 밀지 않고 「풀 건너뜀」 줄도 다시 찍지 않는다
func TestLanePoolNoAlternativeHoldNotSlid(t *testing.T) {
	_ = lpFx(t, "ok 쓸 계정 1 (teamagy 1·pxc 0)", poolExhaustedText)
	if out := captureOut(t, lanePoolTick); strings.Count(out, "풀 건너뜀") != 1 {
		t.Fatalf("첫 바퀴에 한 번 적어야:\n%s", out)
	}
	h := poolStatLoad()["m"]["teamagy"].Hold - 10 // 처음 본 바퀴가 10초 앞
	lpShiftHold(t, "teamagy", h)
	if out := captureOut(t, lanePoolTick); strings.Contains(out, "풀 건너뜀") {
		t.Fatalf("같은 사건을 다시 적음:\n%s", out)
	}
	if r := poolStatLoad()["m"]["teamagy"]; r.Hold != h {
		t.Fatalf("건너뜀 시각이 밀림: %d → %d", h, r.Hold)
	}
}

// ⑦ 감사 atpui1b 중간 1: 「Retry in」이 없는 소진 글은 상한 있는 기본 건너뜀(다음 풀 점검 간격) 한 번뿐 — 그 시각이 지나면 같은 error
// 터미널이 남아 있어도 다시 막지 않는다(고치기 전에는 바퀴마다 지금+간격으로 밀려 그 풀이 영영 「없음」)
func TestLanePoolNoRetryInNotForever(t *testing.T) {
	_ = lpFx(t, "ok 쓸 계정 1 (teamagy 1·pxc 0)", "RESOURCE_EXHAUSTED (code 429): TeamAgy pool exhausted")
	before := nowUnix()
	lanePoolTick()
	if r := poolStatLoad()["m"]["teamagy"]; r.Hold < before+cdPool.every || r.Hold > nowUnix()+cdPool.every {
		t.Fatalf("Retry in 없으면 다음 풀 점검 간격까지: %+v", r)
	}
	lpShiftHold(t, "teamagy", nowUnix()-1) // 간격이 지났다
	lanePoolTick()
	if poolAvail("m", "teamagy") != tri.Yes {
		t.Fatalf("지난 뒤 같은 사건으로 다시 막음: %+v", poolStatLoad()["m"]["teamagy"])
	}
}

// ⑥-2 건너뜀 시각은 그 사건을 처음 본 때 기준 — 같은 사건을 늦게 다시 봐도 그대로, 더 짧은 다른 사건은 앞 건너뜀을 줄이지 않고 본 것으로만 적는다
func TestPoolHoldFirstSeenOnce(t *testing.T) {
	_ = lpFx(t, "ok 쓸 계정 2 (teamagy 1·pxc 1)", poolExhaustedText)
	now := nowUnix()
	ps := []string{"agy", "claude"}
	poolHoldExhausted("m", ps, "", "w1@1", poolExhaustedText, now)
	poolHoldExhausted("m", ps, "", "w1@1", poolExhaustedText, now+100)
	if r := poolStatLoad()["m"]["teamagy"]; r.Hold != now+5247 || r.Ev != "w1@1" {
		t.Fatalf("처음 본 때 기준: %+v", r)
	}
	poolHoldExhausted("m", ps, "", "w2@1", "TeamAgy pool exhausted Retry in 60s", now+200)
	if r := poolStatLoad()["m"]["teamagy"]; r.Hold != now+5247 || r.Ev != "w2@1" {
		t.Fatalf("더 짧은 사건은 줄이지 않고 본 것으로만: %+v", r)
	}
	// 시각이 지난 뒤 점검이 덮어도 사건은 남아 같은 사건으로 다시 막지 않는다
	PROBE = map[string]map[string]string{"m": {"pool": "ok 쓸 계정 2 (teamagy 1·pxc 1)"}}
	poolStatSave(now + 6000)
	poolHoldExhausted("m", ps, "", "w2@1", "TeamAgy pool exhausted Retry in 60s", now+6001)
	if r := poolStatLoad()["m"]["teamagy"]; r.Hold != 0 || r.Ev != "w2@1" {
		t.Fatalf("지난 사건은 다시 막지 않음: %+v", r)
	}
}

// ⑧ 감사 atpui1b 낮음 1: 글에 풀 이름이 없으면 그 터미널이 실제로 띄운 에이전트(hc ls agent 칸)의 풀을 적는다 — 지금 고를 첫 프로필(agy)이 아니라
func TestLanePoolNamelessUsesTermAgent(t *testing.T) {
	_ = lpFx(t, "ok 쓸 계정 2 (teamagy 1·pxc 1)", "429 Too Many Requests")
	TERMS = []Term{{"m", "m/w1", "claude", "w1", "error", TERMS[0].Cwd}}
	lanePoolTick()
	if ps := poolStatLoad()["m"]; ps["pxc"].Hold == 0 || ps["teamagy"].Hold != 0 {
		t.Fatalf("claude 터미널의 429는 pxc를 건너뛰어야: %+v", ps)
	}
}

// ⑨ 감사 atpui1b 낮음 2: 프로필이 하나뿐인 레인도 본 429는 적는다(감사 길·문서와 같게) — 폴백이 없으니 닫지는 않는다
func TestLanePoolSingleProfileRecords(t *testing.T) {
	k := lpFx(t, "ok 쓸 계정 2 (teamagy 1·pxc 1)", poolExhaustedText)
	confLines[len(confLines)-1] = "lane_agent agy"
	knobOnce, knobES = sync.Once{}, nil
	lanePoolTick()
	if k.lpKills() != 0 || k.launches() != 0 {
		t.Fatalf("폴백이 없으면 닫지 않음:\n%s", k.read("hc.log"))
	}
	if poolAvail("m", "teamagy") != tri.No {
		t.Fatalf("하나뿐이어도 적어야: %+v", poolStatLoad()["m"])
	}
}
