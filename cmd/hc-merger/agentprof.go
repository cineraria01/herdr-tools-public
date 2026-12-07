package main

// 병합 쪽 충돌 풀이·풀이 감사의 에이전트 프로필(ht-multi-agent):
// 손잡이 merger_resolve_agent(충돌 풀이)·merger_resolve_audit_agent(풀이 감사)가 「-」이 아니면
// config의 agent.<이름> 실행 명령 틀({brief}·{task} 자리)을 읽어 hc run --bg 로 띄운다.
// 쉼표 목록이면 이 기계의 풀 상태(worker.proxy)를 보고 쓸 수 있는 첫 프로필로 폴백한다.

import (
	"fmt"
	"strings"

	"herdr-tools/internal/toolcfg"
	"herdr-tools/internal/workermac"
)

// probePoolStatFn: 로컬 풀 상태 조회(시험이 바꾼다)
var probePoolStatFn = probePoolStat

// resolveAgentProfs: 단계(resolve·audit)에 지정된 에이전트 프로필 목록(없거나 -면 nil)
func (m *M) resolveAgentProfs(phase string) []string {
	k, env := "resolve_agent", "HC_LANE_MERGER_RESOLVE_AGENT"
	if phase == "audit" {
		k, env = "resolve_audit_agent", "HC_LANE_MERGER_RESOLVE_AUDIT_AGENT"
	}
	v := strings.TrimSpace(m.knobStr(k, env))
	if v == "" || v == "-" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, item := range strings.Split(v, ",") {
		item = strings.TrimSpace(item)
		if item == "" || item == "-" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// resolveAgentProf: 첫 에이전트 프로필 이름(없거나 -면 빈 값)
func (m *M) resolveAgentProf(phase string) string {
	if ps := m.resolveAgentProfs(phase); len(ps) > 0 {
		return ps[0]
	}
	return ""
}

// rlaunchProfile: 에이전트 프로필 목록에서 이 기계 풀 가용 첫 프로필을 골라 config agent.<이름> 틀로 hc run --bg 명령을 꾸린다.
// used=false면 기존 resolve_launch 사용
func (m *M) rlaunchProfile(phase, name, wt, bp string) (argv []string, used bool, why string) {
	profs := m.resolveAgentProfs(phase)
	if len(profs) == 0 {
		return nil, false, ""
	}
	cdir := confDir()
	pxRaw, _, _ := toolcfg.Get(cdir, "worker.proxy")
	proxies := strings.Fields(pxRaw)
	cache := map[string]string{}
	checkProxy := func(px string) string {
		if st, ok := cache[px]; ok {
			return st
		}
		_, st, _ := probePoolStatFn(px)
		cache[px] = st
		return st
	}
	type cand struct{ prof, tpl string }
	var chosen, unk *cand
	var skips []string
	for _, prof := range profs {
		if strings.Trim(prof, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" {
			return nil, true, fmt.Sprintf("잘못된 에이전트 프로필 이름: %s", prof)
		}
		tpl, ok, err := toolcfg.Get(cdir, "agent."+prof)
		if err != nil {
			return nil, true, fmt.Sprintf("설정 agent.%s 읽기 실패: %v", prof, err)
		}
		if !ok || strings.TrimSpace(tpl) == "" {
			return nil, true, fmt.Sprintf("설정 agent.%s(에이전트 프로필)가 없다(%s/config)", prof, cdir)
		}
		px := ""
		if v, ok, err := toolcfg.Get(cdir, "agent_proxy."+prof); err == nil && ok {
			if v = strings.TrimSpace(v); v != "" && v != "-" {
				px = v
			}
		}
		if px == "" && len(proxies) > 0 {
			px = workermac.ProxyFromTemplate(tpl, proxies)
		}
		if px == "" {
			chosen = &cand{prof, tpl}
			break
		}
		switch st := checkProxy(px); st {
		case "ok":
			chosen = &cand{prof, tpl}
		case "unknown":
			if unk == nil {
				unk = &cand{prof, tpl}
			}
		default:
			skips = append(skips, fmt.Sprintf("%s(%s=%s)", prof, px, st))
		}
		if chosen != nil {
			break
		}
	}
	if chosen == nil {
		chosen = unk
	}
	if chosen == nil {
		return nil, true, fmt.Sprintf("쓸 수 있는 에이전트 풀이 없다(%s)", strings.Join(skips, ", "))
	}
	// hc-lane(shellWords → placeBrief)처럼 틀을 먼저 단어로 나누고 단어마다 자리를 바꾼다 — 따옴표로 감싼 자리('{task}'·"{task}")도 한 인자
	task := bp + " 지시문을 읽고 진행하라."
	o, rc, e := boundedRun(launchMax, "sh", nil, "-c", `eval "set -- $1" || exit 1; [ $# -eq 0 ] || printf '%s\0' "$@"`, "_", chosen.tpl)
	if rc != 0 || o == "" {
		return nil, true, fmt.Sprintf("설정 agent.%s 틀을 인자로 나누지 못함(%s)", chosen.prof, strings.TrimSpace(e))
	}
	cmdArgs := strings.Split(strings.TrimSuffix(o, "\x00"), "\x00")
	for i, a := range cmdArgs {
		cmdArgs[i] = strings.ReplaceAll(strings.ReplaceAll(a, "{brief}", bp), "{task}", task)
	}
	return append([]string{"run", "--bg", "--name", name, "--cwd", wt, "--"}, cmdArgs...), true, ""
}
