package main

// 감사 터미널이 에이전트 풀 소진으로 멈춘 차수(audit2.go aQueued가 error일 때만 부른다).

import (
	"fmt"
	"regexp"
	"strings"

	"herdr-tools/internal/hcjson"
)

// pool429Re: 풀 소진 코드 429. 5247처럼 다른 숫자 안의 429는 세지 않는다
var pool429Re = regexp.MustCompile(`(?:^|[^0-9])429(?:[^0-9]|$)`)

// poolExhaustedMsg: 터미널 status.msg가 에이전트 풀 소진인가(RESOURCE_EXHAUSTED·pool exhausted·단어 429)
func poolExhaustedMsg(msg string) bool {
	s := strings.ToLower(msg)
	return strings.Contains(s, "resource_exhausted") || strings.Contains(s, "pool exhausted") || pool429Re.MatchString(msg)
}

// dropTerm: 이번 바퀴 터미널 표에서 그 주소만 뺀다. 닫은 뒤에도 표에 error가 남으면 같은 바퀴의 대기가 그 터미널을 채택한다
func dropTerm(addr string) {
	kept := make([]Term, 0, len(TERMS))
	for _, t := range TERMS {
		if t.Addr != addr {
			kept = append(kept, t)
		}
	}
	TERMS = kept
}

// aPoolRetry: 감사 터미널이 풀 소진(error)으로 멈춘 차수를 판정 없음으로 세지 않는다.
// 이름·실행이 try.tsv와 같은 그 주소만 닫고(쉼은 보지 않음 — error는 쉼이 아니다. 문 예외는 internal/rest/gate_test.go), 같은 차수를 wait로 되돌려
// 이 바퀴 뒤의 띄우기가 agentPickOn으로 다음 프로필을 고르게 한다(본 429는 poolHoldExhausted로 그 풀 건너뜀 — 풀 점검이 ok여도). 폴백이 모두 못 쓰면 지휘에 넘긴다.
// 쓰기 레인의 같은 경우는 lanepool.go(같은 작업 트리에 이어 띄움)
// 참 = 이 바퀴는 판정 없음으로 세지 않음. 거짓 = 풀 소진이 아니거나 그 주소가 이 차수 것이 아님
func aPoolRetry(qa, qm string) bool {
	t, found, err := hcGet(qa)
	msg := hcjson.StatusMsg(t)
	if err != nil || !found || t.Status != "error" || !poolExhaustedMsg(msg) {
		return false
	}
	cn := auAn
	run := attemptRun(cn, qa)
	if run == "" || pget(qa) != pLive || PNAME != cn || PRUN != run {
		return false
	}
	kind := termKind(qa) // 닫기(dropTerm) 전에 — 이름 없는 429의 풀을 그 터미널이 띄운 에이전트로
	if _, rc := (Cmd{Name: "hc", Args: []string{"kill", qa}, Err: errMerge}).Run(); rc != 0 {
		fmt.Println("감사 터미널 남김 " + qa + " (" + cn + "): 풀 소진인데 닫지 못함")
		return true
	}
	dropTerm(qa)
	profs := agentCandidates(cn, aproj(auAid), true)
	if len(profs) == 0 { // audit_agent 「-」(기존 launch 틀 하나) — 다시 띄우면 같은 틀이 같은 풀로 떠 바퀴마다 닫기·띄우기만 되풀이한다(ht-audit-fix-1212 F3)
		aEsc(auAid, "pool", fmt.Sprintf("%s 감사 %s번째 감사 에이전트 풀 소진(launch 틀) — 고를 폴백 프로필 없음(audit_agent -), 지휘 판단 (%s @%s %s)",
			auLn, auRnd, cn, qm, "~/.local/share/hc-fill/reports/"+cn+".md"))
		return true
	}
	poolHoldExhausted(qm, profs, kind, qa, run, msg, nowUnix()) // 풀 점검이 ok여도 본 429로 그 풀을 건너뛴다 — 아래 고르기와 이 바퀴 뒤 띄우기가 다음 프로필로
	picked, ok := agentPickOn(profs, qm)
	if !ok {
		aEsc(auAid, "pool", fmt.Sprintf("%s 감사 %s번째 감사 에이전트 풀 모두 소진(%s) — 지휘 판단 (%s @%s %s)",
			auLn, auRnd, strings.Join(profs, ","), cn, qm, "~/.local/share/hc-fill/reports/"+cn+".md"))
		return true
	}
	stuck := "-"
	if qr := qrow(cn); qr != nil && qr.F(qStuck) != "" {
		stuck = qr.F(qStuck)
	}
	if qset(false, "", cn, "wait", "-", "-", stuck, "", "") != 0 {
		fmt.Println("감사 풀 소진 다시 띄움 실패 " + cn + ": 대기열을 고치지 못함")
		return true
	}
	fmt.Printf("감사 풀 소진 다시 띄움 %s @%s 프로필 %s (같은 차수 %s)\n", qa, qm, picked, auAid)
	return true
}
