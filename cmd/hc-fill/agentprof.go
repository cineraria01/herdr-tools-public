package main

// 에이전트 프로필(ht-multi-agent): 레인별(--agent) 또는 역할별 손잡이(lane_agent·audit_agent, 프로젝트별 @<프로젝트> 포함)로
// config의 agent.<이름> 실행 명령 틀({brief}·{task} 자리)을 선택해 띄운다.
// 쉼표로 여러 프로필을 적으면 기계별 에이전트 풀 상태(pool-status.tsv)를 보고 쓸 수 있는 첫 프로필·기계 짝으로 폴백한다.
// 줄별 지정은 queue.tsv 칸 수를 깨지 않도록 보조 표 $DATA/agents.tsv(「레인\t프로필[,…]」)에 둔다.

import (
	"fmt"
	"os"
	"strings"

	"herdr-tools/internal/toolcfg"
	"herdr-tools/internal/tri"
	"herdr-tools/internal/workermac"
)

func agentsPath() string { return DATA + "/agents.tsv" }

// agentMatches: 터미널의 agent(app)가 설정 agent(쉼표·공백 목록, 기본 claude-code)에 드나
func agentMatches(app string) bool {
	if app == "" || app == "-" {
		return false
	}
	for _, a := range strings.FieldsFunc(AGENT, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if a == app {
			return true
		}
	}
	return false
}

// agentTerm: 셀 에이전트 터미널인가 — 설정 agent 종류(agentMatches), 또는 설정 agent 줄이 없고 에이전트 프로필을 쓰면(agentProfUsed —
// 프로필마다 다른 CLI가 뜬다) 기본값 claude-code 하나로 묶지 않고 hc가 상태를 읽은 에이전트 모두. hc ls의 agent 칸은 전경 프로그램
// 이름이라 셸·env(풀 프록시 등)도 든다 — 그런 터미널은 상태(status)가 없다
func agentTerm(t Term) bool {
	return agentMatches(t.Agent) || t.Agent != "-" && t.Status != "-" && conf("agent") == "" && agentProfUsed()
}

// agentProfUsed: 에이전트 프로필을 쓰나 — 손잡이·설정의 lane_agent·audit_agent(@<프로젝트> 포함) 또는 레인별 지정(agents.tsv)
func agentProfUsed() bool {
	keys := map[string]bool{}
	for k := range knobEntries() {
		keys[k] = true
	}
	for k := range knobFile() {
		keys[k] = true
	}
	for _, l := range confLines {
		if f := fields(l); len(f) > 0 {
			keys[f[0]] = true
		}
	}
	for k := range keys {
		if b, _, _ := strings.Cut(k, "@"); (b == "lane_agent" || b == "audit_agent") && len(agentSplit(conf(k))) > 0 {
			return true
		}
	}
	return nonEmpty(agentsPath())
}

// okAgentProf: config 키 agent.<이름>의 <이름> 허용 글자(a-z 0-9 _)
func okAgentProf(s string) bool {
	return s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789_") == ""
}

// agentSplit: 쉼표 목록을 정리해 중복 없는 프로필 차례로 푼다(빈 값·「-」은 건너뜀)
func agentSplit(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" || item == "-" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// agentNorm: 쉼표 목록을 정규화한다(빈 값·「-」은 빈 값)
func agentNorm(ag string) string {
	return strings.Join(agentSplit(ag), ",")
}

// agentCheck: add·edit --agent 검증 — 쉼표 목록의 각 이름 꼴과 config에 agent.<이름> 키가 있는지 확인
func agentCheck(ag string, allowDash bool) {
	if ag == "" || (allowDash && ag == "-") {
		return
	}
	parts := strings.Split(ag, ",")
	for _, raw := range parts {
		p := strings.TrimSpace(raw)
		if !okAgentProf(p) {
			die("--agent 프로필 이름(a-z 0-9 _, 쉼표 목록): %s", ag)
		}
		v, ok, err := toolcfg.Get(toolcfg.Dir(), "agent."+p)
		if err != nil {
			die("설정 agent.%s 를 읽지 못했다: %v", p, err)
		}
		if !ok || strings.TrimSpace(v) == "" {
			die("설정에 agent.%s 프로필이 없다 — $HERDR_TOOLS_CONFIG/config", p)
		}
	}
}

// agentPut: 레인에 지정한 에이전트 프로필을 기록한다(빈 값·「-」이면 지움, withQ 안에서 부른다)
func agentPut(lane, ag string) error {
	if dry {
		return nil
	}
	norm := agentNorm(ag)
	var out []Row
	had := false
	for _, r := range readRows(agentsPath()) {
		if r.F(agLane) == lane {
			had = true
			continue
		}
		out = append(out, r)
	}
	if !had && norm == "" {
		return nil
	}
	if norm != "" {
		out = append(out, Row{lane, norm})
	}
	if len(out) == 0 {
		if err := os.Remove(agentsPath()); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("agents.tsv 삭제 실패: %w", err)
		}
		return nil
	}
	if err := writeAtomic(agentsPath(), rowsText(out)); err != nil {
		return fmt.Errorf("agents.tsv 쓰기 실패: %w", err)
	}
	return nil
}

// agentAdd: add가 대기열 잠금 안에서 — 같은 이름 줄이 없을 때만 적고, 미지정 재추가 시 옛 지정은 지운다
func agentAdd(lane, ag string) {
	if (ag == "" && agentGet(lane) == "") || qHasNameW(lane) {
		return
	}
	if err := agentPut(lane, ag); err != nil {
		say("경고: %v", err)
	}
}

// agentDel: rm 때 레인의 에이전트 프로필 기록을 지운다(withQ 안에서 부른다)
func agentDel(lane string) {
	if err := agentPut(lane, ""); err != nil {
		say("경고: %v", err)
	}
}

// agentGet: 레인에 add·edit --agent로 지정한 프로필(쉼표 목록 원문, 없으면 빈 값)
func agentGet(lane string) string {
	for _, r := range readRows(agentsPath()) {
		if r.F(agLane) == lane {
			return strings.TrimSpace(r.F(agProf))
		}
	}
	return ""
}

// knobAgentList: 손잡이 <base>@<proj> → <base> 값에서 프로필 목록(「-」·빈 값은 nil)
func knobAgentList(base, proj string) []string {
	for _, k := range []string{base + "@" + proj, base} {
		if proj == "" && strings.Contains(k, "@") {
			continue
		}
		if xs := agentSplit(conf(k)); len(xs) > 0 {
			return xs
		}
	}
	return nil
}

// agentCandidates: 띄울 레인의 에이전트 프로필 후보 차례(비었으면 기존 launch 틀 사용)
func agentCandidates(lane, proj string, isAudit bool) []string {
	if isAudit {
		profs := knobAgentList("audit_agent", proj)
		if len(profs) < 2 {
			return profs
		}
		return crossAudit(profs, implKind(lane))
	}
	if xs := agentSplit(agentGet(lane)); len(xs) > 0 {
		return xs
	}
	return knobAgentList("lane_agent", proj)
}

// crossAudit: 감사 프로필 차례를 원 구현 회사(impl)와 다른 회사 프로필 먼저(원래 차례 그대로), 같은 회사 프로필은 맨 뒤 폴백으로
// (2026-12-07 사용자 승인 — 구현 회사 ≠ 감사 회사 교차 감사). 구현 종류를 모르면 그대로. 그 기계에 같은 회사 풀만 열려 있으면 뒤의 폴백이 뜬다
func crossAudit(profs []string, impl string) []string {
	if impl == "" {
		return profs
	}
	var other, same []string
	for _, p := range profs {
		if profKind(p) == impl {
			same = append(same, p)
		} else {
			other = append(other, p)
		}
	}
	return append(other, same...)
}

// profKind: 프로필이 띄우는 에이전트 종류 — 프로필 이름이 종류 이름이면 그것, 아니면 설정 agent.<이름> 틀의 실행 낱말(teamagy → agy 등)
func profKind(prof string) string {
	tpl, ok, err := toolcfg.Get(toolcfg.Dir(), "agent."+prof)
	if err == nil && ok {
		if k := workermac.AgentKind([]string{tpl}); k != "" {
			return k
		}
	}
	return workermac.AgentNorm(prof)
}

// implKind: 감사 줄(15칸 audit=<레인>)이 감사하는 구현 레인이 쓴 에이전트 종류 — 살아 있는 그 터미널의 agent 칸(hc ls)이 먼저,
// 없으면 그 레인의 프로필 지정(add --agent → lane_agent 손잡이 → 설정 launch 틀). 모르면 빈 값
func implKind(auditLane string) string {
	r := qrow(auditLane)
	if r == nil {
		return ""
	}
	impl, ok := strings.CutPrefix(r.F(qAudit), "audit=")
	if !ok || impl == "" {
		return ""
	}
	if ir := qrow(impl); ir != nil {
		for _, t := range TERMS {
			if t.Name == impl && t.Addr == ir.F(qAddr) {
				if k := workermac.AgentNorm(t.Agent); k != "" {
					return k
				}
			}
		}
	}
	if xs := agentSplit(agentGet(impl)); len(xs) > 0 {
		return profKind(xs[0])
	}
	if xs := knobAgentList("lane_agent", r.F(qProj)); len(xs) > 0 {
		return profKind(xs[0])
	}
	return workermac.AgentKind([]string{LAUNCH})
}

// agentForLaunch: 띄울 레인의 첫 에이전트 프로필(없으면 빈 값 = 기존 launch 틀)
func agentForLaunch(lane, proj string, isAudit bool) string {
	if xs := agentCandidates(lane, proj, isAudit); len(xs) > 0 {
		return xs[0]
	}
	return ""
}

// agentProxyOf: 프로필이 쓰는 풀 명령(config의 agent_proxy.<이름>, 없으면 agent.<이름> 틀에서 worker.proxy 일치 추정)
func agentProxyOf(prof string) string {
	if !okAgentProf(prof) {
		return ""
	}
	dir := toolcfg.Dir()
	if v, ok, err := toolcfg.Get(dir, "agent_proxy."+prof); err == nil && ok {
		if v = strings.TrimSpace(v); v != "" && v != "-" {
			return v
		}
	}
	proxies := strings.Fields(poolCmd())
	if len(proxies) == 0 {
		return ""
	}
	tpl, ok, err := toolcfg.Get(dir, "agent."+prof)
	if err != nil || !ok {
		return ""
	}
	return workermac.ProxyFromTemplate(tpl, proxies)
}

// agentUsableOn: 기계 m에서 프로필 prof의 에이전트 풀을 쓸 수 있나(풀이 없으면 Yes)
func agentUsableOn(m, prof string) tri.State {
	return poolAvail(m, agentProxyOf(prof))
}

// agentPair: place가 시도할 (프로필, 기계) 짝
type agentPair struct {
	prof string
	mc   Machine
}

// agentPairs: 프로필 폴백 차례와 후보 기계 cands를 짝짓는다.
// cands는 이미 등급 차례(tierSteer — 과부하로 뒤로 민 기계 포함)라 그 차례에서 같은 등급이 이어진 묶음이 1차 기준이고,
// 묶음 안에서만 풀이 확인된(Yes) 짝을 프로필 우선순위로, 그다음 미확인(Unknown) 짝을 같은 차례로 둔다(뒤 등급의 Yes가 앞 등급을
// 앞지르지 않게). zero·missing(No)은 뺀다. profs가 비어 있으면 기존 launch 틀용으로 ("", mc) 짝을 그대로 돌려준다.
func agentPairs(profs []string, cands []Machine) []agentPair {
	if len(profs) == 0 {
		out := make([]agentPair, len(cands))
		for i, mc := range cands {
			out[i] = agentPair{mc: mc}
		}
		return out
	}
	var out []agentPair
	for i := 0; i < len(cands); {
		j, t := i+1, machTier(cands[i].Name)
		for j < len(cands) && machTier(cands[j].Name) == t {
			j++
		}
		var yes, unk []agentPair
		for _, prof := range profs {
			for _, mc := range cands[i:j] {
				switch agentUsableOn(mc.Name, prof) {
				case tri.Yes:
					yes = append(yes, agentPair{prof: prof, mc: mc})
				case tri.Unknown:
					unk = append(unk, agentPair{prof: prof, mc: mc})
				case tri.No:
				}
			}
		}
		out = append(append(out, yes...), unk...)
		i = j
	}
	return out
}

// agentPickOn: 기계 m 한 대에서 profs 가운데 쓸 수 있는 첫 프로필(Yes 우선 → Unknown, 모두 No면 false)
func agentPickOn(profs []string, m string) (string, bool) {
	firstUnk := ""
	for _, p := range profs {
		switch agentUsableOn(m, p) {
		case tri.Yes:
			return p, true
		case tri.Unknown:
			if firstUnk == "" {
				firstUnk = p
			}
		case tri.No:
		}
	}
	if firstUnk != "" {
		return firstUnk, true
	}
	return "", false
}

// expandAgentProf: config의 agent.<ag> 틀을 {brief}·{task} 치환 후 인자 목록으로 푼다
func expandAgentProf(ag, lane, brief, m, repo, dest, owner, rf, task string) ([]string, bool, string) {
	if !okAgentProf(ag) {
		return nil, false, fmt.Sprintf("잘못된 에이전트 프로필 이름: %s", ag)
	}
	tpl, found, err := toolcfg.Get(toolcfg.Dir(), "agent."+ag)
	if err != nil {
		return nil, false, fmt.Sprintf("설정 agent.%s 읽기 실패: %v", ag, err)
	}
	if !found || strings.TrimSpace(tpl) == "" {
		return nil, false, fmt.Sprintf("설정 agent.%s(에이전트 프로필)가 없다", ag)
	}
	t := strings.ReplaceAll(tpl, "{brief}", `"$brief"`)
	t = strings.ReplaceAll(t, "{task}", `"$task"`)
	out, rc := Cmd{Name: "sh", Args: []string{"-c", `brief=$7; task=$8; eval "set -- $9" || exit 1; [ $# -eq 0 ] || printf '%s\0' "$@"`,
		"_", lane, brief, m, repo, dest, owner, rf, task, t}, Err: errPass}.Run()
	if rc != 0 {
		return nil, false, fmt.Sprintf("설정 agent.%s 틀을 인자로 나누지 못함", ag)
	}
	if out == "" {
		return nil, false, fmt.Sprintf("설정 agent.%s 틀이 비어 있음", ag)
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), true, ""
}

// lcAgentLaunch: 프로필이 정해졌으면 config agent.<이름> 틀을 인자 목록으로 푼다.
// used=false면 프로필 미지정(기존 lcLaunchArgs 사용), ok=false면 설정 없음·구문 오류
func lcAgentLaunch(lane, brief, m, repo, dest, owner, rf, task, proj string, isAudit bool) (args []string, used, ok bool, why string) {
	ag := LPROF
	if ag == "" {
		profs := agentCandidates(lane, proj, isAudit)
		if len(profs) == 0 {
			return nil, false, true, ""
		}
		var picked bool
		if ag, picked = agentPickOn(profs, m); !picked {
			return nil, true, false, fmt.Sprintf("기계 %s에 쓸 수 있는 에이전트 풀 없음(%s)", m, strings.Join(profs, ","))
		}
	}
	args, ok, why = expandAgentProf(ag, lane, brief, m, repo, dest, owner, rf, task)
	return args, true, ok, why
}

// lcLaunchArgs: 설정 launch 틀의 {task}를 "$task"로 바꿔 셸이 낱말을 나누게 한다(설정 파일은 믿는다 — 셸 판 eval "set -- …"와 같은 argv).
// $1~$6은 셸 판 launch의 위치 인자와 같다
func lcLaunchArgs(lane, brief, m, repo, dest, owner, task string) ([]string, bool) {
	tmpl := strings.ReplaceAll(LAUNCH, "{task}", `"$task"`)
	out, rc := Cmd{Name: "sh", Args: []string{"-c", `task=$7; eval "set -- $8" || exit 1; [ $# -eq 0 ] || printf '%s\0' "$@"`,
		"_", lane, brief, m, repo, dest, owner, task, tmpl}, Err: errPass}.Run()
	if rc != 0 {
		return nil, false
	}
	if out == "" {
		return nil, true
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), true
}

// AGREJ: 이번 launch의 거절(4)이 고른 프로필 설정(agent.<이름>)만의 까닭 — 설정은 이 기계 것이라 어느 기계든 같고, 다른 프로필은 될 수 있다
// (place가 줄을 멈추지 않고 다음 프로필로 — 같은 기계 포함)
var AGREJ bool

// lcResolveArgs: 프로필(LPROF 또는 add --agent · lane_agent · audit_agent)이 있으면 agent.<이름>, 없으면 기존 launch 틀을 풀어 돌려준다.
// rc=0 성공, rc=4 입력 거절(REJWHY 기록, 프로필 설정 거절이면 AGREJ), rc=1 일시 실패
func lcResolveArgs(lane, brief, m, mm, repo, dest, owner, rf, task, proj string, isAudit bool) ([]string, int) {
	AGREJ = false
	ag := LPROF
	if ag == "" {
		profs := agentCandidates(lane, proj, isAudit)
		if len(profs) > 0 {
			var picked bool
			if ag, picked = agentPickOn(profs, m); !picked {
				LFWHY = fmt.Sprintf("에이전트 풀 없음(%s) @%s", strings.Join(profs, ","), mm)
				say("미룸 %s @%s: %s", lane, mm, LFWHY)
				return nil, 1
			}
		}
	}
	if ag != "" {
		args, ok, awhy := expandAgentProf(ag, lane, brief, m, repo, dest, owner, rf, task)
		if !ok {
			say("실패 %s @%s: %s", lane, mm, awhy)
			REJWHY, REJLEASE, AGREJ = awhy, "", true
			return nil, 4
		}
		return args, 0
	}
	args, ok := lcLaunchArgs(lane, brief, m, repo, dest, owner, task)
	if !ok {
		say("실패 %s @%s: 설정 launch 틀을 인자로 나누지 못함", lane, mm)
		return nil, 1
	}
	return args, 0
}

// placePairs: 후보 기계와 레인의 에이전트 프로필 폴백 차례를 짝짓는다. 풀이 모두 불가면 기계마다 까닭을 적고 nil
func placePairs(lane, proj string, isa bool, cands []Machine) []agentPair {
	profs := agentCandidates(lane, proj, isa)
	pairs := agentPairs(profs, cands)
	if len(profs) > 0 && len(cands) > 0 && len(pairs) == 0 {
		why := "에이전트 풀 없음(" + strings.Join(profs, ",") + ")"
		for _, mc := range cands {
			mwhy(mc.Name, why)
		}
		return nil
	}
	return pairs
}

// agentAllRejected: prof가 설정 거절일 때 남은 짝(다른 프로필, 거절·건너뛴 기계 아님)이 없나 — 없으면 place가 지금처럼 줄을 멈춘다
func agentAllRejected(pairs []agentPair, skipProf, skipMach map[string]bool, prof string) bool {
	for _, pr := range pairs {
		if pr.prof != prof && !skipProf[pr.prof] && !skipMach[pr.mc.Name] {
			return false
		}
	}
	return true
}

func profNote(prof string) string {
	if prof == "" {
		return ""
	}
	return ", 에이전트 " + prof
}
