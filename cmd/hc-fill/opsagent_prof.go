package main

// 운영 에이전트 프로필 폴백(ht-multi-agent): 손잡이 ops_agent_profile 목록에서 로컬 풀 가용 첫 프로필을 골라 hc run --bg --json으로 띄운다.

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/toolcfg"
	"herdr-tools/internal/trustq"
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

// oaHashProf: 띄울 명령·쓴 프로필 틀·틀 파일의 지문 — 프로필 목록 손잡이(ops_agent_profile)의 차례·구성은 넣지 않는다(실행 중 손잡이를
// 바꾼 것은 「띄울 명령 바뀜」이 아니다). prof가 빈 값(ops_agent_launch로 띄움)이면 옛 지문(oaHash, 프로필 없음)과 같다. 틀을 못 읽으면 빈 값
func oaHashProf(prof string) string {
	t, ok := readFile(oaTmplPath())
	if !ok {
		return ""
	}
	pv := ""
	if prof != "" {
		v, _, _ := toolcfg.Get(toolcfg.Dir(), "agent."+prof)
		pv = prof + "=" + v
	}
	return sha256hex([]byte(confRaw(oaLaunchK) + "\n" + pv + "\n" + t))
}

// oaTampered: 도는 실행의 띄울 명령·쓴 프로필 틀·틀 파일이 바뀌었나. 쓴 프로필 기록이 없는 실행(ops_agent_launch·이 판 전 기록)은
// 옛 지문(oaHash — 목록 포함)과도 다를 때만
func oaTampered(r *oaRun) bool {
	return r.Hash != oaHashProf(r.Prof) && (r.Prof != "" || r.Hash != oaHash())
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

// oaLaunchProfile: 손잡이 ops_agent_profile 목록을 로컬 풀 상태 차례(풀 확인 → 미확인, 0·없음은 뺌 — agentPairs)로 하나씩
// hc run --bg --json 으로 띄운다. 한 프로필이 못 뜨면(틀 없음·hc run 실패) 다음 프로필로 — 모두 못 뜨면 마지막 실패와 앞 실패들의 까닭
func oaLaunchProfile(profs []string, id, work, brief string) (addr, out, errOut, prof string, rc int) {
	pairs := agentPairs(profs, []Machine{{Name: LOCAL}})
	if len(pairs) == 0 {
		return "", "", fmt.Sprintf("로컬 기계(%s)에 쓸 수 있는 에이전트 풀 없음(%s)", LOCAL, strings.Join(profs, ",")), "", 1
	}
	var whys []string
	for _, pr := range pairs {
		// 떴거나 떴는지 모르면(시간 넘김·주소 못 읽음) 다음 프로필로 또 띄우지 않는다 — 같은 이름 터미널이 둘 뜬다
		if addr, out, errOut, prof, rc = oaLaunchOne(pr.prof, id, work, brief); rc == 0 || rc == proc.TimeoutCode {
			return addr, out, errOut, prof, rc
		}
		whys = append(whys, fmt.Sprintf("%s: 종료 %d %s", pr.prof, rc, strings.TrimSpace(errOut)))
	}
	return addr, out, strings.Join(whys, "\n"), prof, rc
}

// oaLaunchOne: 프로필 하나로 hc run --bg --json 띄우기
func oaLaunchOne(prof, id, work, brief string) (addr, out, errOut, usedProf string, rc int) {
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

// oaJournalBy: 그 실행의 조치가 일지에 남는 「누가」(에이전트 터미널 주소)
func oaJournalBy(r *oaRun) string {
	if r.Addr != "" {
		return r.Addr
	}
	return "운영 에이전트 " + r.ID
}

// oaTrust: 운영 에이전트 터미널이 폴더 신뢰 질문에 걸렸으면(lane.auto_trust on 기본) 키를 한 번 보낸다.
// 저장소 전체 믿음 창(trustq.Repo)은 키 없이 운영 사건 hc-trust-repo 한 번. 같은 실행에 두 번 안 보낸다(r.Trusted)
func oaTrust(r *oaRun, t hcjson.Terminal) {
	if hcjson.SendBlocked(t, true, nil) != "" {
		return
	}
	scr, rc := run("hc", "read", r.Addr)
	if rc != 0 {
		return
	}
	v, keys := trustq.Look(scr, oaDir()+"/work")
	switch v {
	case trustq.None:
		return
	case trustq.Repo:
		msg := trustq.Human(r.Addr, LOCAL, trustq.RepoPath(scr), oaDir()+"/work")
		if hcLaneReport("막힘", oaFlat(msg), events.OpsTrustRepo, "", trustq.Key(r.Addr)) == 0 {
			r.Trusted = true
		}
		return
	case trustq.Keys:
		if len(keys) == 0 {
			r.Trusted = true
			say("운영 에이전트: 모름 — %s 신뢰 질문 커서가 안 보여 건드리지 않았다(hc read %s)", r.Addr, r.Addr)
			return
		}
	default:
		r.Trusted = true
		say("운영 에이전트: 모름 — %s 신뢰 질문 글자가 다르거나 커서가 안 보여 건드리지 않았다(hc read %s)", r.Addr, r.Addr)
		return
	}
	at, found, err := toolcfg.Get(toolcfg.Dir(), "lane.auto_trust")
	if err != nil {
		return
	}
	at = strings.TrimSpace(at)
	if !found || at == "" {
		at = "on"
	}
	if at == "off" {
		r.Trusted = true
		return
	}
	if at != "on" {
		return
	}
	if _, rc := run("hc", append([]string{"keys", r.Addr}, keys...)...); rc != 0 {
		say("운영 에이전트: %s 신뢰 질문 키를 보내지 못했다(종료 %d)", r.Addr, rc)
		return
	}
	r.Trusted = true
	say("운영 에이전트: 신뢰 질문 넘김(%s)", r.Addr)
}
