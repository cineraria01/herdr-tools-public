//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"herdr-tools/internal/tri"
)

func TestAgentProfilePriorityAndExpand(t *testing.T) {
	rdKit(t)
	oldPool := poolCmd
	poolCmd = func() string { return "" }
	t.Cleanup(func() { poolCmd = oldPool })

	cfgDir := t.TempDir()
	wr(t, filepath.Join(cfgDir, "config"), ""+
		"agent.alpha alpha-cli --run {brief}\n"+
		"agent.beta beta-cli --msg {task}\n"+
		"agent.gamma gamma-cli {brief}\n")
	wr(t, filepath.Join(cfgDir, "knobs.tsv"), ""+
		"lane_agent\talpha\t# 공통\n"+
		"lane_agent@app2\tbeta\t# 프로젝트별\n"+
		"audit_agent\tgamma\t# 감사 공통\n")
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)
	knobOnce, knobES = sync.Once{}, nil
	t.Cleanup(func() { knobOnce, knobES = sync.Once{}, nil })

	// 1. 공통 lane_agent
	if got := agentForLaunch("l1", "app1", false); got != "alpha" {
		t.Fatalf("공통 lane_agent: %q", got)
	}
	// 2. 프로젝트별 lane_agent@app2가 앞섬
	if got := agentForLaunch("l1", "app2", false); got != "beta" {
		t.Fatalf("프로젝트별 lane_agent@app2: %q", got)
	}
	// 3. 레인별 add --agent(agents.tsv)가 가장 앞섬(쉼표 폴백 목록 지원)
	if err := agentPut("l1", "gamma, alpha"); err != nil {
		t.Fatal(err)
	}
	if got := agentForLaunch("l1", "app2", false); got != "gamma" {
		t.Fatalf("레인별 지정(agents.tsv): %q", got)
	}
	if cs := agentCandidates("l1", "app2", false); strings.Join(cs, ",") != "gamma,alpha" {
		t.Fatalf("쉼표 목록: %v", cs)
	}
	// rm/edit - 정리
	agentDel("l1")
	if got := agentGet("l1"); got != "" {
		t.Fatalf("삭제 뒤 남음: %q", got)
	}
	// 4. 감사 레인은 audit_agent를 쓴다
	if got := agentForLaunch("audit-a1", "app2", true); got != "gamma" {
		t.Fatalf("감사 audit_agent: %q", got)
	}

	// 5. {brief}·{task} 치환 확인
	args, used, ok, why := lcAgentLaunch("l2", "/b.md", "m1", "/repo", "-", "t0", "/runs/l2-run.md", "읽어라", "app1", false)
	if !used || !ok || why != "" || strings.Join(args, "|") != "alpha-cli|--run|/runs/l2-run.md" {
		t.Fatalf("alpha 풀기: used=%v ok=%v why=%q args=%v", used, ok, why, args)
	}
	args, used, ok, why = lcAgentLaunch("l2", "/b.md", "m1", "/repo", "-", "t0", "/runs/l2-run.md", "읽어라", "app2", false)
	if !used || !ok || why != "" || strings.Join(args, "|") != "beta-cli|--msg|읽어라" {
		t.Fatalf("beta 풀기: used=%v ok=%v why=%q args=%v", used, ok, why, args)
	}
}

func TestAgentPoolFallbackAndPairs(t *testing.T) {
	rdKit(t)
	oldPool, oldProbe, oldStat := poolCmd, PROBE, POOLSTAT
	poolCmd = func() string { return "pxa pxb pxc" }
	t.Cleanup(func() { poolCmd, PROBE, POOLSTAT = oldPool, oldProbe, oldStat })

	cfgDir := t.TempDir()
	wr(t, filepath.Join(cfgDir, "config"), ""+
		"agent.p1 pxa run -- {brief}\n"+
		"agent.p2 pxb run -- {brief}\n"+
		"agent.p3 pxc run -- {brief}\n")
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)

	PROBE = map[string]map[string]string{
		"m1": {"pool": "ok 쓸 계정 2 (pxa 0·pxb 2·pxc 없음)"},
		"m2": {"pool": "ok 쓸 계정 1 (pxa 1·pxb 0·pxc 0)"},
		"m3": {"pool": "bad 쓸 계정 0 (pxa 0·pxb 0·pxc 0)"},
	}
	poolStatSave(1700000000)

	if poolAvail("m1", "pxa") != tri.No || poolAvail("m1", "pxb") != tri.Yes || poolAvail("m1", "pxc") != tri.No {
		t.Fatalf("m1 풀 상태: %v %v %v", poolAvail("m1", "pxa"), poolAvail("m1", "pxb"), poolAvail("m1", "pxc"))
	}
	if poolAvail("m4", "pxa") != tri.Unknown {
		t.Fatalf("미점검 기계는 Unknown: %v", poolAvail("m4", "pxa"))
	}

	cands := []Machine{{Name: "m1"}, {Name: "m2"}, {Name: "m3"}, {Name: "m4"}}
	pairs := agentPairs([]string{"p1", "p2", "p3"}, cands)
	var got []string
	for _, pr := range pairs {
		got = append(got, pr.prof+"@"+pr.mc.Name)
	}
	// Yes 1차(p1@m2, p2@m1) → Unknown 2차(p1@m4, p2@m4, p3@m4); zero/missing 제외
	want := "p1@m2,p2@m1,p1@m4,p2@m4,p3@m4"
	if strings.Join(got, ",") != want {
		t.Fatalf("agentPairs = %q, 바람 %q", strings.Join(got, ","), want)
	}

	// m1만 남으면 p1(0) 건너뛰고 p2로 폴백
	if p, ok := agentPickOn([]string{"p1", "p2"}, "m1"); !ok || p != "p2" {
		t.Fatalf("m1 폴백: %q %v", p, ok)
	}
	// m3는 모두 0 → false
	if p, ok := agentPickOn([]string{"p1", "p2", "p3"}, "m3"); ok {
		t.Fatalf("m3는 불가여야: %q", p)
	}
}

func TestAgentMatchesMulti(t *testing.T) {
	old := AGENT
	t.Cleanup(func() { AGENT = old })
	AGENT = "claude-code,codex,antigravity,grok,cursor"
	for _, a := range []string{"claude-code", "codex", "antigravity", "grok", "cursor"} {
		if !agentMatches(a) {
			t.Errorf("%q 일치해야", a)
		}
	}
	for _, a := range []string{"", "-", "bash", "unknown"} {
		if agentMatches(a) {
			t.Errorf("%q 불일치여야", a)
		}
	}
}

func TestOpsAgentProfileFallback(t *testing.T) {
	oaFx(t, "ops_agent 조치", "ops_agent_profile p1,p2")
	oldPool, oldProbe, oldStat := poolCmd, PROBE, POOLSTAT
	poolCmd = func() string { return "pxa pxb" }
	t.Cleanup(func() { poolCmd, PROBE, POOLSTAT = oldPool, oldProbe, oldStat })

	cfgDir := t.TempDir()
	wr(t, filepath.Join(cfgDir, "config"), ""+
		"agent.p1 pxa run -- {brief}\n"+
		"agent.p2 pxb run -- {brief}\n")
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)

	// 로컬 기계에서 pxa=0, pxb=1 → p2로 폴백
	PROBE = map[string]map[string]string{
		LOCAL: {"pool": "ok 쓸 계정 1 (pxa 0·pxb 1)"},
	}
	poolStatSave(time.Now().Unix())

	// 가짜 hc: run --bg --json 호출 시 인자 기록 후 JSON 주소 반환
	bin := t.TempDir()
	log := DATA + "/hc-oa.log"
	wr(t, bin+"/hc", "#!/bin/sh\necho \"$*\" >>"+log+"\necho '{\"address\":\"t77\"}'\n")
	if err := os.Chmod(bin+"/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	opsAgentTick(time.Now())
	r := oaRunNow(t)
	if r.Addr != "t77" {
		t.Fatalf("ops_agent_profile 주소: %+v", r)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "pxb run -- ") || strings.Contains(string(b), "pxa run") {
		t.Fatalf("pxb로 폴백해야: %s", b)
	}
}

func TestOpsAgentTrustAutoConfirm(t *testing.T) {
	now := time.Now()
	setup := func(t *testing.T, autoTrust, screen string) (keysLog, reportLog string, st oaState) {
		t.Helper()
		oaFx(t, "ops_agent 조치", "ops_agent_profile p1")
		cfgDir := t.TempDir()
		cfg := "agent.p1 p1-cli {brief}\n"
		if autoTrust != "" {
			cfg += "lane.auto_trust " + autoTrust + "\n"
		}
		wr(t, filepath.Join(cfgDir, "config"), cfg)
		t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)

		bin := t.TempDir()
		keysLog = DATA + "/oa-keys.log"
		reportLog = DATA + "/oa-rep.log"
		scrFile := DATA + "/oa-screen.txt"
		wr(t, scrFile, screen)
		wr(t, bin+"/hc", "#!/bin/sh\n"+
			"case \"$1\" in\n"+
			"  get) printf '{\"address\":\"t77\",\"name\":\"hc-fill-agent\",\"cwd\":\"/tmp/work\",\"state\":\"live\",\"status\":{\"app\":\"antigravity\",\"state\":\"blocked\"}}\\n' ;;\n"+
			"  read) cat "+scrFile+" ;;\n"+
			"  keys) echo \"$*\" >>"+keysLog+" ;;\n"+
			"esac\n")
		wr(t, bin+"/hc-lane", "#!/bin/sh\necho \"$*\" >>"+reportLog+"\n")
		for _, n := range []string{"hc", "hc-lane"} {
			if err := os.Chmod(bin+"/"+n, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
		dir := oaDir() + "/oa-1"
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		oaSave(oaState{
			Run:  &oaRun{ID: "oa-1", Addr: "t77", Mode: "조치", Dir: dir, Hash: oaHash(), Started: now.Unix(), Deadline: now.Add(15 * time.Minute).Unix(), Keys: []string{"k1"}},
			Keys: map[string]*oaKey{"k1": {Tries: 1}},
		})
		opsAgentTick(now.Add(time.Minute))
		var err error
		st, err = oaLoad()
		if err != nil {
			t.Fatal(err)
		}
		return keysLog, reportLog, st
	}

	t.Run("agy_enter_once", func(t *testing.T) {
		klog, _, st := setup(t, "", "Do you trust the contents of this project?\n> Yes, I trust this folder\n  No, exit\n")
		b, err := os.ReadFile(klog)
		if err != nil || strings.TrimSpace(string(b)) != "keys t77 enter" {
			t.Fatalf("agy 신뢰 넘김 키: %q err=%v", string(b), err)
		}
		if st.Run == nil || !st.Run.Trusted {
			t.Fatalf("Trusted 기록되어야: %+v", st.Run)
		}
		// 두 번째 바퀴에는 다시 보내지 않는다
		opsAgentTick(now.Add(2 * time.Minute))
		b2, _ := os.ReadFile(klog)
		if string(b2) != string(b) {
			t.Fatalf("두 번 보냄: %q", string(b2))
		}
	})

	t.Run("claude_down_enter", func(t *testing.T) {
		klog, _, st := setup(t, "on", "Is this a project you created or one you trust?\n ❯ No, exit\n   Yes, I trust this folder\n")
		b, err := os.ReadFile(klog)
		if err != nil || strings.TrimSpace(string(b)) != "keys t77 down enter" {
			t.Fatalf("claude 신뢰 넘김 키: %q err=%v", string(b), err)
		}
		if st.Run == nil || !st.Run.Trusted {
			t.Fatalf("Trusted 기록되어야: %+v", st.Run)
		}
	})

	t.Run("codex_enter", func(t *testing.T) {
		klog, _, st := setup(t, "on", "  Folder access\n  /tmp/work\n\n  Trust this folder? Codex can read, edit, and run files here.\n\n› 1. Trust and continue\n  2. Quit\n")
		b, err := os.ReadFile(klog)
		if err != nil || strings.TrimSpace(string(b)) != "keys t77 enter" {
			t.Fatalf("codex 신뢰 넘김 키: %q err=%v", string(b), err)
		}
		if st.Run == nil || !st.Run.Trusted {
			t.Fatalf("Trusted 기록되어야: %+v", st.Run)
		}
	})

	t.Run("auto_trust_off", func(t *testing.T) {
		klog, _, st := setup(t, "off", "Do you trust the contents of this project?\n> Yes, I trust this folder\n  No, exit\n")
		if _, err := os.Stat(klog); !os.IsNotExist(err) {
			t.Fatalf("off일 때는 키를 보내지 않아야")
		}
		if st.Run == nil || !st.Run.Trusted {
			t.Fatalf("off일 때도 다시 보지 않게 Trusted여야: %+v", st.Run)
		}
	})

	t.Run("repo_trust_human", func(t *testing.T) {
		klog, rlog, st := setup(t, "on", "Accessing workspace:\n This folder is part of the repository at:\n /tmp/work\n Saying yes trusts that whole repository.\n ❯ No, exit\n   Yes, I trust this folder and its repository\n")
		if _, err := os.Stat(klog); !os.IsNotExist(err) {
			t.Fatalf("저장소 전체 믿음은 키를 보내지 않아야")
		}
		b, err := os.ReadFile(rlog)
		if err != nil || !strings.Contains(string(b), "hc-trust-repo") {
			t.Fatalf("hc-trust-repo 사건 필요: %q err=%v", string(b), err)
		}
		if st.Run == nil || !st.Run.Trusted {
			t.Fatalf("사건 기록 뒤 Trusted여야: %+v", st.Run)
		}
	})
}
