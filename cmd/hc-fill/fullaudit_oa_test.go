//go:build !windows

package main

// ht-full-audit-fix 항목 14: 운영 에이전트 ops_agent_profile 누락 자리

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/knob"
	"herdr-tools/internal/opsstate"
)

// oaProfFx: ops_agent_launch 줄 없이 ops_agent_profile만 둔 운영 에이전트 차림 + 가짜 hc(인자에 fail이 든 프로필 명령은 종료 1)
func oaProfFx(t *testing.T, profs string, cfg string) (hcLog string) {
	t.Helper()
	oaFx(t, "ops_agent 조치", "ops_agent_profile "+profs)
	var cl []string
	for _, l := range confLines {
		if !strings.HasPrefix(l, oaLaunchK+" ") {
			cl = append(cl, l)
		}
	}
	confLines = cl
	oldPool := poolCmd
	poolCmd = func() string { return "" }
	t.Cleanup(func() { poolCmd = oldPool })
	cfgDir := t.TempDir()
	wr(t, filepath.Join(cfgDir, "config"), cfg)
	t.Setenv("HERDR_TOOLS_CONFIG", cfgDir)
	bin := t.TempDir()
	hcLog = DATA + "/hc-oa.log"
	wr(t, bin+"/hc", "#!/bin/sh\necho \"$*\" >>"+hcLog+"\ncase \"$*\" in *fail*) exit 1;; esac\n[ \"$1\" = run ] && echo '{\"address\":\"t77\"}'\nexit 0\n")
	if err := os.Chmod(bin+"/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	return hcLog
}

// (가) 띄울 준비는 ops_agent_launch 줄 또는 ops_agent_profile — 프로필만 둔 설정도 운영 에이전트가 맡는다
func TestOaAdviseTakesProfileOnly(t *testing.T) {
	oaProfFx(t, "p1", "agent.p1 p1cli {brief}\n")
	if !adviseAgentTakes([]opsstate.Item{}) {
		t.Fatal("ops_agent_profile만 있어도 운영 에이전트가 맡아야")
	}
}

// (나) 실행 중 프로필 목록 손잡이를 바꾼 것은 「띄울 명령 바뀜」이 아니다 — 끔으로 내리지 않는다. 쓴 프로필의 틀이 바뀌면 지금처럼 끔
func TestOaProfileKnobChangeKeepsOn(t *testing.T) {
	cfg := "agent.p1 p1cli {brief}\nagent.p2 p2cli {brief}\n"
	oaProfFx(t, "p1,p2", cfg)
	now := time.Now()
	opsAgentTick(now)
	r := oaRunNow(t)
	for i, l := range confLines {
		if strings.HasPrefix(l, "ops_agent_profile ") {
			confLines[i] = "ops_agent_profile p2,p1"
		}
	}
	if err := os.WriteFile(r.Dir+"/result", []byte("다 봄\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opsAgentTick(now.Add(time.Minute))
	if es, err := knob.Load(knob.Path(HOME)); err != nil || es["ops_agent"].Value == "끔" {
		t.Fatalf("프로필 목록 손잡이만 바꿨는데 끔: %v %+v", err, es["ops_agent"])
	}
	// 다음 실행(p2 — 바뀐 목록의 첫째) 중에 그 프로필 틀이 바뀌면 끔
	oaFx2 := func() {
		st, _ := oaLoad()
		st.Keys = map[string]*oaKey{}
		st.Recent = nil
		oaSave(st)
	}
	oaFx2()
	opsAgentTick(now.Add(2 * time.Minute))
	r2 := oaRunNow(t)
	wr(t, filepath.Join(os.Getenv("HERDR_TOOLS_CONFIG"), "config"), "agent.p1 p1cli {brief}\nagent.p2 p2cli --wide {brief}\n")
	if err := os.WriteFile(r2.Dir+"/result", []byte("다 봄\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opsAgentTick(now.Add(3 * time.Minute))
	if es, err := knob.Load(knob.Path(HOME)); err != nil || es["ops_agent"].Value != "끔" {
		t.Fatalf("쓴 프로필 틀이 바뀌면 끔이어야: %v %+v", err, es["ops_agent"])
	}
}

// (다) 프로필 목록 순차 폴백 — 첫 프로필 띄우기가 실패하면 다음 프로필로(같은 바퀴)
func TestOaProfileSequentialFallback(t *testing.T) {
	hcLog := oaProfFx(t, "p1,p2", "agent.p1 failcli {brief}\nagent.p2 p2cli {brief}\n")
	opsAgentTick(time.Now())
	r := oaRunNow(t)
	b, _ := os.ReadFile(hcLog)
	if r.Addr != "t77" || !strings.Contains(string(b), "failcli") || !strings.Contains(string(b), "p2cli") {
		t.Fatalf("p1 실패 뒤 p2로: %+v %s", r, b)
	}
}

// (라) 제어 기계 준비 점검: ops_agent_profile만 둔 설정도 프로필 명령·틀 파일을 그 기계에서 본다
func TestOaCtlProbesProfile(t *testing.T) {
	oaProfFx(t, "p1", "agent.p1 p1cli {brief}\n")
	ps, _ := ctlProbes(LOCAL)
	var got []string
	for _, p := range ps {
		got = append(got, p.kind+":"+p.val)
	}
	g := strings.Join(got, " ")
	if !strings.Contains(g, "cmd:p1cli") || !strings.Contains(g, "file:@cfg/"+oaTmpl) {
		t.Fatalf("프로필 명령·틀 점검 없음: %s", g)
	}
}

// (마) 허용 명령 관문: bundle status는 읽기
func TestOaGateBundleStatusRead(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{{[]string{"status"}, true}, {[]string{"status", "bx"}, true}, {[]string{"land", "bx"}, false}, {[]string{"status", "bx", "by"}, false}} {
		if got := oaReadOnly("bundle", c.args); got != c.want {
			t.Errorf("bundle %v: %v, 바람 %v", c.args, got, c.want)
		}
	}
}
