package main

// 운영 에이전트 프로필 폴백(ht-multi-agent): 손잡이 ops_agent_profile 목록에서 로컬 풀 가용 첫 프로필을 골라 hc run --bg --json으로 띄운다.

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"herdr-tools/internal/proc"
	"herdr-tools/internal/toolcfg"
)

// oaProfiles: 손잡이 ops_agent_profile의 프로필 폴백 목록(없거나 -면 nil → 기존 ops_agent_launch 사용)
func oaProfiles() []string { return agentSplit(conf("ops_agent_profile")) }

// oaProfileHash: ops_agent_profile 값과 각 agent.<이름> 틀 지문 재료
func oaProfileHash() string {
	profs := oaProfiles()
	if len(profs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(strings.Join(profs, ","))
	dir := toolcfg.Dir()
	for _, p := range profs {
		v, _, _ := toolcfg.Get(dir, "agent."+p)
		b.WriteString("\n" + p + "=" + v)
	}
	return b.String()
}

// oaRunLaunch: ops_agent_profile이 있으면 프로필 폴백으로, 없으면 기존 ops_agent_launch로 띄운다
func oaRunLaunch(launch string, profs []string, id, work, brief string) (addr, out, errOut, usedProf string, rc int) {
	if len(profs) > 0 {
		return oaLaunchProfile(profs, id, work, brief)
	}
	out, errOut, rc = oaLaunch(launch, []string{oaEnvRun + "=" + id, "HC_FILL_AGENT_NAME=" + oaName, "HC_FILL_AGENT_DIR=" + work, "HC_FILL_AGENT_BRIEF=" + brief})
	addr, _, _ = strings.Cut(strings.TrimSpace(out), "\n")
	addr = strings.TrimSpace(addr)
	return addr, out, errOut, "", rc
}

// oaLaunchProfile: 손잡이 ops_agent_profile 목록에서 로컬 풀 가용 첫 프로필을 골라 hc run --bg --json 으로 띄운다
func oaLaunchProfile(profs []string, id, work, brief string) (addr, out, errOut, prof string, rc int) {
	prof, ok := agentPickOn(profs, LOCAL)
	if !ok {
		return "", "", fmt.Sprintf("로컬 기계(%s)에 쓸 수 있는 에이전트 풀 없음(%s)", LOCAL, strings.Join(profs, ",")), "", 1
	}
	task := brief + " 지시문을 읽고 그대로 진행하라."
	cmdArgs, ok, why := expandAgentProf(prof, oaName, brief, LOCAL, "-", "-", "-", brief, task)
	if !ok {
		return "", "", why, prof, 1
	}
	hcArgs := append([]string{"run", "--bg", "--json", "--name", oaName, "--cwd", work, "--", "env", oaEnvRun + "=" + id}, cmdArgs...)
	tickCall("hc", hcArgs)
	x := exec.Command("hc", hcArgs...)
	var o, e bytes.Buffer
	x.Stdout, x.Stderr = &o, &e
	err := proc.RunMax(x, 60*time.Second)
	var ee *exec.ExitError
	var te *proc.TimeoutError
	switch {
	case errors.As(err, &te):
		return "", o.String(), e.String() + "\n(60초 상한을 넘김)", prof, proc.TimeoutCode
	case err != nil && !errors.As(err, &ee):
		return "", o.String(), e.String() + "\n" + err.Error(), prof, 127
	}
	out, errOut, rc = o.String(), e.String(), proc.Code(err)
	if rc == 0 {
		s := strings.TrimSpace(out)
		if vs, ok := decodeAll(s); ok && len(vs) == 1 {
			if a, isStr := jget(vs[0], "address").(string); isStr {
				addr = strings.TrimSpace(a)
			}
		}
		if addr == "" {
			addr, _, _ = strings.Cut(s, "\n")
			addr = strings.TrimSpace(addr)
		}
	}
	return addr, out, errOut, prof, rc
}
