//go:build !windows

package main

// ht-full-audit-fix Stage 2 회귀 시험(대기열·배치 영역)

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/tri"
)

// 항목 10: 기계 등급이 1차 — 뒤 등급 기계의 풀 확인(Yes) 짝이 앞 등급 기계의 미확인(Unknown) 짝을 앞지르지 않는다.
// 같은 등급 묶음 안에서만 Yes → Unknown, 프로필 차례
func TestAgentPairsTierFirst(t *testing.T) {
	rdKit(t)
	reround := knobFix(t)
	oldPool, oldProbe, oldStat := poolCmd, PROBE, POOLSTAT
	poolCmd = func() string { return "pxa pxb" }
	t.Cleanup(func() { poolCmd, PROBE, POOLSTAT = oldPool, oldProbe, oldStat })
	cfgDir := t.TempDir()
	wr(t, filepath.Join(cfgDir, "config"), "agent.p1 pxa run -- {brief}\nagent.p2 pxb run -- {brief}\n")
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)
	// w(등급 1)는 아직 점검 안 함(Unknown), c(등급 9 — 지휘 기계)·d(기본 등급)는 풀 확인됨
	PROBE = map[string]map[string]string{
		"c": {"pool": "ok 쓸 계정 2 (pxa 1·pxb 1)"},
		"d": {"pool": "ok 쓸 계정 1 (pxa 0·pxb 1)"},
	}
	poolStatSave(1700000000)
	confLines = []string{"local c", "machine w 3 -", "machine d 3 -", "machine c 3 -"}
	for k, v := range map[string]string{"tier@w": "1", "tier@c": "9"} {
		if err := knobSet([]string{k, v, "--why", "등급 시험"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	reround()
	if poolAvail("w", "pxa") != tri.Unknown {
		t.Fatalf("w는 미점검이어야: %v", poolAvail("w", "pxa"))
	}
	// 등급 차례(tierOrder)로 이미 선 후보: w(1) → d(5) → c(9)
	cands := []Machine{{Name: "w"}, {Name: "d"}, {Name: "c"}}
	var got []string
	for _, pr := range agentPairs([]string{"p1", "p2"}, cands) {
		got = append(got, pr.prof+"@"+pr.mc.Name)
	}
	want := "p1@w,p2@w,p2@d,p1@c,p2@c"
	if strings.Join(got, ",") != want {
		t.Fatalf("agentPairs = %q, 바람 %q", strings.Join(got, ","), want)
	}
}

// 항목 13: 설정 agent 줄이 없고 에이전트 프로필(lane_agent)을 쓰면 구형 기본값 claude-code 하나로 터미널 종류를 묶지 않는다 —
// codex 등 다른 CLI 레인도 셈(hc ls 「종류 하나도 없음」 die·쉰 시각 held 초기화 막기). agent 줄을 적었으면 그 값 그대로
func TestAgentTermProfilesWithoutAgentLine(t *testing.T) {
	reround := knobFix(t)
	old := AGENT
	t.Cleanup(func() { AGENT = old })
	AGENT = "claude-code" // main의 기본값
	// hc ls 실측 꼴: 에이전트는 상태가 있고, 풀 프록시(env)·셸(zsh)은 agent 칸에 이름은 있어도 상태가 없다
	cx, cc := Term{Agent: "codex", Status: "idle"}, Term{Agent: "claude-code", Status: "working"}
	env, sh := Term{Agent: "env", Status: "-"}, Term{Agent: "zsh", Status: "-"}
	confLines = []string{"local here"}
	if agentTerm(cx) || !agentTerm(cc) {
		t.Fatal("프로필 없음: 지금처럼 claude-code만")
	}
	confLines = []string{"local here", "lane_agent cx,cc"}
	reround()
	if !agentTerm(cx) || !agentTerm(cc) || agentTerm(env) || agentTerm(sh) || agentTerm(Term{Agent: "-", Status: "idle"}) {
		t.Fatal("lane_agent 프로필을 쓰면 상태가 잡힌 에이전트 모두(셸·env 아님)")
	}
	confLines = []string{"local here", "agent claude-code", "lane_agent cx"}
	reround()
	if agentTerm(cx) {
		t.Fatal("agent 줄을 적었으면 그 값만")
	}
}

// 항목 15: 실물 점검은 upstream_launch가 없고 lane_agent가 있으면 구형 launch 틀의 풀 대신 lane_agent 프로필 풀로 점검하고 그 프로필로 띄운다
func TestUpstreamPoolFollowsLaneAgent(t *testing.T) {
	reround := knobFix(t)
	oldPool, oldProbe, oldStat, oldL := poolCmd, PROBE, POOLSTAT, LAUNCH
	poolCmd = func() string { return "pxa pxb" }
	t.Cleanup(func() { poolCmd, PROBE, POOLSTAT, LAUNCH = oldPool, oldProbe, oldStat, oldL })
	LAUNCH = "pxa run {task}"
	cfgDir := t.TempDir()
	wr(t, filepath.Join(cfgDir, "config"), "agent.cx pxb run {task}\n")
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)
	PROBE = map[string]map[string]string{"w": {"pool": "ok 쓸 계정 1 (pxa 0·pxb 1)"}}
	poolStatSave(1700000000)
	confLines = []string{"local here"}
	reround()
	if upPoolOK("w") {
		t.Fatal("lane_agent 없음: 지금처럼 launch 틀 풀(pxa 0)로 안 됨")
	}
	confLines = []string{"local here", "lane_agent cx"}
	reround()
	if !upPoolOK("w") {
		t.Fatal("lane_agent cx(pxb 1)면 점검을 띄울 수 있어야")
	}
	if a, ok := upLaunchArgv("w"); !ok || !strings.Contains(strings.Join(a, " "), "pxb run {probe}") {
		t.Fatalf("lane_agent 프로필로 띄워야: %v %v", a, ok)
	}
	confLines = []string{"local here", "lane_agent cx", "upstream_launch pxa run {task}"}
	reround()
	if upPoolOK("w") {
		t.Fatal("upstream_launch를 적었으면 그 틀 그대로")
	}
}

// 항목 16: 자동 배포 복구는 연결된 기계(이 기계·연결 목록)·지금 배포 대상인 기계(마지막 결과가 건너뜀이 아님)의 밀림만 본다 —
// 꺼진 기계·대상에서 뺀 기계 때문에 15분마다 전체 herdr-sync를 되풀이하지 않는다
func TestDeployAutoSkipsOfflineAndNotTarget(t *testing.T) {
	dhFx(t)
	oldRun, oldConn := deployAutoRun, CONN
	t.Cleanup(func() { deployAutoRun, CONN = oldRun, oldConn })
	var calls []string
	deployAutoRun = func(_ string, ms []string, _ time.Time) error {
		calls = append(calls, strings.Join(ms, ","))
		return nil
	}
	confLines = append(confLines, "deploy_auto_catchup 1")
	d := HOME + "/.local/state/herdr-sync/deploy.tsv"
	b, _ := os.ReadFile(d)
	f := strings.Split(strings.TrimSpace(string(b)), "\t")
	f[7] = "w=씀 x=씀"
	l1 := strings.Join(f, "\t")
	f[0], f[7] = time.Now().Add(-50*time.Minute).UTC().Format(time.RFC3339), "x=건너뜀"
	wr(t, d, l1+"\n"+strings.Join(f, "\t")+"\n")
	now := time.Now().Add(20 * time.Minute)
	CONN = nil // w 꺼짐, x는 대상에서 빠짐
	deployAutoTick(now)
	if len(calls) != 0 {
		t.Fatalf("꺼진 기계·대상 아닌 기계로 자동 배포: %q", calls)
	}
	CONN = []string{"w", "x"}
	deployAutoTick(now)
	if strings.Join(calls, ";") != "w" {
		t.Fatalf("연결된 대상 기계 w만: %q", calls)
	}
}

// 항목 17(이미 고쳐짐 — c194456e, 이 시험은 stackRelaunch 단에서 잠근다): 마지막 보고가 「기다림」이고 쉬는 실행도 다시 쌓기 이어 띄움
func TestStackRelaunchAfterWaitReport(t *testing.T) {
	c, p := strings.Repeat("c", 40), strings.Repeat("d", 40)
	k := rvFx(t)
	k.wr("queue.tsv", strings.Replace(k.read("queue.tsv"), "\tnormal\t-\tauto\t", "\tnormal\tstacked\tauto\t", 1))
	k.wr("queue.tsv", strings.Replace(k.read("queue.tsv"), "\t-\t-\tup\t", "\tpre1\t-\tup\t", 1))
	k.wr("terms.tsv", "m/w1\tw1\t1700000000000\tidle\t"+k.wt+"\n")
	TERMS = []Term{{"m", "m/w1", "claude-code", "w1", "idle", k.wt}}
	EV = []string{auTEv("2026-11-28T01:00:00Z", "m/w1", "w1", "기다림", "-", "앞 레인 감사 기다림", "w1@1700000000000")}
	stackPut("w1", Row{"w1", "r1", "pre1", p, "1700000000-pre1", "restack", utcnow(), c})
	out := captured(t, func() { stackRelaunch(qrow("w1"), stackRec("w1")) })
	if !strings.Contains(k.read("hc.log"), "kill m/w1") || stackRec("w1").F(skState) != "up" {
		t.Fatalf("기다림 보고 뒤 쉬는 실행도 이어 띄워야:\n%s\n%s", out, k.read("hc.log"))
	}
}

// 항목 20 ①: 완료 → 레인 기다림(선행 착지) → 통과 보류(hwLane). 레인이 기다린다던 선행이 들어가면 다음 바퀴에 보류가 스스로 풀려 낸다 —
// 선행은 줄의 --after(p2) 또는 기다림 글의 「선행 <레인>」(p3). 선행이 아직이면 지금처럼 보류
func TestStandsLaneWaitPredLanded(t *testing.T) {
	for _, c := range []struct{ after, msg, pred string }{{"p2", "글", "p2"}, {"-", "선행 p3 착지 — 지휘 결정대로 그 뒤 착지", "p3"}} {
		s := stSetup(t, "idle")
		if c.after != "-" {
			s.setAfter(c.after)
		}
		s.ev("완료", "abababab")
		s.ek++
		EV = append(EV, auTEv("2026-11-28T01:"+twoDig(s.ek)+":00Z", "m/w1", "w1", "기다림", "-", c.msg, stRun))
		s.noSubmit("선행 아직", s.round())
		stGit(t, s.repo, "commit", "-q", "--allow-empty", "-m", c.pred+": 선행 일")
		if out := s.round(); s.submitted() != 1 {
			t.Fatalf("%s: 선행이 들어간 바퀴에 보류가 풀려 제출해야: 제출 %d\n%s\n%s", c.pred, s.submitted(), out, s.logged())
		}
	}
}

// 항목 20 ②: 사람 표지는 막힘 글의 시작 접두만(문서 계약 queue.md) — 글 가운데 낱말로 든 「사람이 정한다」는 지휘 판단
func TestStageWhoHumanPrefixOnly(t *testing.T) {
	if _, k := stWho(stIn{}, "선행 레인이 사람이 정한다고 적어 둠 — 지휘가 볼 것"); k != kBlocked {
		t.Fatalf("가운데 표지: %s, 바람 지휘 판단", k)
	}
	if s, k := stWho(stIn{}, " 사람이 정한다: 로그인 필요"); k != kHuman || s != "막힘(사람 할 일): 로그인 필요" {
		t.Fatalf("머리 표지: %q %s", s, k)
	}
}

// 앞 시험의 바퀴(run2.go 부하 조각·sysm.go sysTick)가 실제 이 기계를 재어 here를 바쁨으로 남긴 꼴 — rejSetup이 그 전역을 비우지 않으면
// 부하 차례(tierSteer·levelOrder)가 here를 far 뒤로 보내 시도 차례가 「far\nhere\n」로 흔들렸다(부하 높은 전체 검증 조각에서 거듭 실패)
func TestPlaceAgentProfileFallbackIgnoresLeftLoad(t *testing.T) {
	ol, oy, oh := LOADS, SYSONLY, HOSTNOW
	t.Cleanup(func() { LOADS, SYSONLY, HOSTNOW = ol, oy, oh })
	LOADS = map[string]mLoad{"here": {L1: 64, Cores: 8, OK: true, Ver: 2, VerOK: true}}
	SYSONLY = map[string]sysM{"here": {Got: true, Up: 100, CPU: 99, MemT: 8 << 30, MemF: 1 << 30, DiskT: 100, DiskF: 50}}
	HOSTNOW = map[string]hostM{"here": {Got: true, CPU: 99, DiskF: 1 << 30, At: time.Now().Unix()}}
	TestPlaceAgentProfileFallbackSameMachine(t)
}

// 항목 11: 한 프로필의 설정 거절(agent.<이름> 없음 — 그 프로필만의 까닭)은 줄을 멈추지 않고 다음 프로필로(같은 기계 포함).
// 모든 프로필이 거절이면 지금처럼 멈춰 둔다
func TestPlaceAgentProfileFallbackSameMachine(t *testing.T) {
	for _, c := range []struct {
		profs, calls string
		held         bool
	}{{"p1,p2", "here\nfar\n", false}, {"p1", "", true}} {
		x := rejSetup(t)
		oldPool := poolCmd
		poolCmd = func() string { return "" }
		t.Cleanup(func() { poolCmd = oldPool })
		cfgDir := t.TempDir()
		wr(t, filepath.Join(cfgDir, "config"), "agent.p2 p2cli {task}\n")
		t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)
		if err := agentPut("l1", c.profs); err != nil {
			t.Fatal(err)
		}
		x.place()
		if got := x.read("calls"); got != c.calls {
			t.Fatalf("%s: 시도 %q, 바람 %q", c.profs, got, c.calls)
		}
		if w := rejWhy("l1", "r1"); (w != "") != c.held || (c.held && !strings.Contains(w, "agent.p1")) {
			t.Fatalf("%s: 멈춤 까닭 %q, 바람 멈춤 %v", c.profs, w, c.held)
		}
	}
}
