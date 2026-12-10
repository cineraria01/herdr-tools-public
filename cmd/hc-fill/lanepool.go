package main

// 쓰기 레인이 에이전트 풀 소진으로 멈춤(hc-fill-agent-fallback, 2026-12-11): 손잡이 lane_agent agy,claude에서 TeamAgy 풀이 소진돼 agy가 첫 턴에
// 「RESOURCE_EXHAUSTED (code 429): TeamAgy pool exhausted … Retry in 182348s.」로 error에 멈췄는데 풀 점검(probe)은 ok라 같은 레인을 다시 띄울
// 때마다 agy를 골랐다. 감사 차수의 같은 경우(auditpool.go aPoolRetry)와 같이 본 429를 그 기계·풀의 건너뜀으로 적고(poolHoldExhausted — 모든
// 프로필 고르기가 보는 poolAvail 한 곳), 레인은 대기열로 되돌리지 않고 같은 작업 트리에 다음 프로필로 이어 띄운다(revive.go reviveRow — 명령과 같은 판정)

import (
	"fmt"
	"strconv"
	"strings"

	"herdr-tools/internal/hcjson"
)

// lanePoolTick(run 바퀴 띄우기 앞, reviveAutoTick 바로 앞 — 표를 믿을 수 있는 동안): 떠 있는 쓰기 줄 가운데 그 터미널이 이번 표에 error인 것만 본다
func lanePoolTick() {
	if !nonEmpty(Q) {
		return
	}
	for _, q := range qRows() {
		n, a := q.F(qName), q.F(qAddr)
		if q.F(qState) != "up" || strings.HasPrefix(q.F(qAudit), "audit=") || strings.HasPrefix(n, "audit-") {
			continue
		}
		if lalive(a, n) && alive(a) == "error" {
			lanePoolRetry(q)
		}
	}
}

// lanePoolRetry <줄>: 그 줄이 띄운 실행(이름·try.tsv 실행이 같음)이 풀 소진 글로 error면 그 풀을 건너뜀으로 적고, 그 기계에서 고를 다음 프로필이
// 있을 때만 그 주소를 닫고 같은 작업 트리에 이어 띄운다. 다음 프로필이 없으면 기록만 — 터미널은 그대로(지휘가 보는 「오류」), 풀이 돌아오면 그때 고른다
func lanePoolRetry(q Row) {
	n, m, a, own := q.F(qName), q.F(qMach), q.F(qAddr), dash(q.F(qOwner))
	t, found, err := hcGet(a)
	if err != nil || !found || t.State != "live" || t.Status != "error" || !t.HasName || t.Name != n || t.Created <= 0 {
		return
	}
	msg := hcjson.StatusMsg(t)
	if !poolExhaustedMsg(msg) {
		return
	}
	run := a[strings.LastIndexByte(a, '/')+1:] + "@" + strconv.FormatInt(t.Created, 10)
	if attemptRun(n, a) != run {
		return // 그 줄이 띄운 실행이 아니다(주소 재사용·손으로 띄움) — 닫지 않는다
	}
	profs := agentCandidates(n, q.F(qProj), false)
	px := poolHoldExhausted(m, profs, termKind(a), a, run, msg, nowUnix()) // 같은 실행(run)은 한 번만 적는다 — 프로필이 하나여도
	if len(profs) < 2 {
		return // 폴백할 다음 프로필이 없다
	}
	next, ok := agentPickOn(profs, m)
	if px == "" || !ok || agentProxyOf(next) == px {
		return
	}
	if dry {
		say("%s풀 소진 다시 띄울 %s @%s: %s 건너뜀 → 프로필 %s", P, n, m, px, next)
		return
	}
	if _, rc := (Cmd{Name: "hc", Args: []string{"kill", a}, Err: errMerge}).Run(); rc != 0 {
		say("풀 소진 레인 터미널 남김 %s (%s): 닫지 못함 — 다음 바퀴에 다시", a, n)
		return
	}
	dropTerm(a)
	rc, line := reviveRow(n, "스스로")
	say("%s", line)
	to := own
	if to == "-" {
		to = ""
	}
	msg2 := fmt.Sprintf("레인 %s 에이전트 풀 소진(%s @%s) — ", n, px, m)
	if rc == rvDone {
		NOW = append(NOW, m) // 자리는 찬다
		msg2 += fmt.Sprintf("프로필 %s로 같은 작업 트리에서 이어 띄움(%s → %s)", next, a, dash(qrow(n).F(qAddr)))
	} else {
		msg2 += "옛 터미널을 닫았지만 이어 띄우지 못함: " + line + " — 손으로: hc-fill revive " + n
	}
	if hcLaneReport("중간", msg2, n, to, "hf:"+n+":poolrevive:"+a) != 0 {
		say("풀 소진 알림 실패 %s", n)
	}
}
