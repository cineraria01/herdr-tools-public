package main

// 동료(hc-peer) 위임 임대 — 그룹 리드가 hc-lane peer ask·spawn --allow-write로 띄운 쓰기 동료는 리드와 다른 프로세스라, 동료의
// 미커밋 작업물이 리드에게 「산 남의 임대」로 읽혀 리드의 Edit·git add·commit이 막혔다. hc-lane이 동료 환경에 리드 표식
// (HC_PEER_CALL=1·HC_PEER_OWNER_PID·HC_PEER_OWNER_START·HC_PEER_OWNER_TERM)을 주고, 동료 안에서 도는 이 훅은 그 pid가 살아 있고
// ps lstart가 같을 때만 임대 줄 8·9칸(parentPID·parentStart)에 리드를 덧붙인다. 리드만 그 줄을 자기 것(mine)으로 읽는다 —
// 동료 자신(1칸 pid)도 그대로 자기 것이고, 형제 동료·외부 세션은 남이다(docs/herdr-hooks/hooks.md 「동료 위임 임대」).
// 위임은 동료가 자기 작업물을 리드에게 넘겨주는 것뿐이라 표식을 위조해도 남의 파일을 가져가지는 못한다.

import (
	"os"
	"strings"
)

// lstartOf: pid의 ps lstart(정규화) — known=false면 모름(ps 실패·시간 넘김). 없는 pid는 ("", true). 한 훅 실행에 pid마다 한 번(psc)
func (g *cg) lstartOf(pid string) (string, bool) {
	if g.psc == nil {
		g.psc = map[string]string{}
	}
	ls, ok := g.psc[pid]
	if !ok {
		s, known := psLstart(pid)
		ls = norm(s)
		if !known {
			ls = psUnknown
		}
		g.psc[pid] = ls
	}
	if ls == psUnknown {
		return "", false
	}
	return ls, true
}

// startIs: st가 pid의 실제 시작인가 — st는 ps lstart 글자(맥 등록부·hc-lane 리드 표식)이거나, 숫자만이면 리눅스 시작 틱(리눅스
// Claude 등록부 procStart = /proc/<pid>/stat 22번째 칸). 틱은 /proc으로 견주고, /proc이 없거나(맥) 못 읽으면 지금처럼 ps lstart
// 글자로 견준다. known=false면 모름(ps를 못 읽음). 없는 pid는 (false, true)
func (g *cg) startIs(pid, st string) (bool, bool) {
	st = norm(st)
	if st != "" && st == digitsOnly(st) {
		if t, ok := procStartTicks(pid); ok {
			return t == st, true
		}
	}
	ls, known := g.lstartOf(pid)
	if !known {
		return false, false
	}
	return ls != "" && ls == st, true
}

// procStartTicks: /proc/<pid>/stat의 시작 틱 — 못 읽으면(맥·없는 pid·권한) ok=false
func procStartTicks(pid string) (string, bool) {
	b, err := os.ReadFile("/proc/" + pid + "/stat")
	if err != nil {
		return "", false
	}
	return statStartTicks(string(b))
}

// statStartTicks: stat 한 줄의 22번째 칸 — comm(2칸)은 괄호 안에 공백·괄호가 들 수 있어 마지막 ')' 뒤로 센다(3칸이 첫째라 20번째)
func statStartTicks(s string) (string, bool) {
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return "", false
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 20 || f[19] == "" || f[19] != digitsOnly(f[19]) {
		return "", false
	}
	return f[19], true
}

// peerParent: 이 훅이 쓰기 동료 안에서 돌고(HC_PEER_CALL=1) 맡긴 리드 HC_PEER_OWNER_PID가 살아 있으며 HC_PEER_OWNER_START가
// 그 pid의 실제 시작(startIs — lstart 글자 또는 리눅스 시작 틱)일 때만 그 pid·시작 값. 아니면 빈 값 — 없음·죽음·시작 불일치(pid 재사용·
// 위조)·ps 모름은 위임하지 않는다
func (g *cg) peerParent() (string, string) {
	if g.ppDone {
		return g.ppPID, g.ppStart
	}
	g.ppDone = true
	if os.Getenv("HC_PEER_CALL") != "1" {
		return "", ""
	}
	p, st := strings.TrimSpace(os.Getenv("HC_PEER_OWNER_PID")), norm(os.Getenv("HC_PEER_OWNER_START"))
	if p == "" || st == "" || p != digitsOnly(p) || p == g.mypid || strings.ContainsAny(st, us+"\n") || !bashKill0(p) {
		return "", ""
	}
	if m, known := g.startIs(p, st); !known || !m {
		return "", ""
	}
	g.ppPID, g.ppStart = p, st
	return p, st
}

// peerName: 위임 줄의 이름 칸 — 「<이름> via peer <리드 터미널|pid>」(막힘 안내에 누가 맡긴 동료인지 보이게)
func peerName(name, ppid string) string {
	by := strings.Map(func(r rune) rune {
		if r == 0x1f || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, os.Getenv("HC_PEER_OWNER_TERM"))
	if by == "" {
		by = "pid " + ppid
	}
	return name + " via peer " + by
}

// ownerAlive: 지금 읽은 임대 줄의 주인이 살아 있는가 — 임대 줄 생존 판정은 모두 여기로(lease·changedLeases·scanForeign).
// 위임 줄(8·9칸)은 동료(1칸)나 맡긴 리드 중 하나라도 살아 있으면 산다 — 동료가 끝난 뒤 리드가 편집 없이 git add·commit만 하거나
// 그대로 두는 동안 외부 세션이 「끝난 주인」으로 읽어 넘겨받았다(결함 c3d9962a82cd). 9칸(리드 시작)이 빈 줄은 pid 재사용을 못 가려 1칸만
func (g *cg) ownerAlive() bool {
	if g.aok[g.oPID+" "+g.oStart] || g.alive(g.oPID, g.oStart) {
		return true
	}
	return g.oParentPID != "" && g.oParentStart != "" && g.alive(g.oParentPID, g.oParentStart)
}

// delegated: 지금 읽은 임대 줄이 이 훅의 주인(리드)이 맡긴 동료의 것인가 — 8칸 pid가 나이고 9칸이 내 시작 시각이다.
// 9칸이 등록부 procStart(맥은 lstart, 리눅스는 시작 틱)와 글자가 다르면 내 실제 시작과 startIs로 견준다(모르면 아니다 — 막는 쪽).
// 상주 부모(안티그레비티 language_server)는 어느 대화가 맡겼는지 모르니 아니다
func (g *cg) delegated() bool {
	if g.oParentPID == "" || g.oParentPID != g.mypid || g.oParentStart == "" {
		return false
	}
	if st := norm(g.oParentStart); st != norm(g.mystart) {
		if m, known := g.startIs(g.mypid, st); !known || !m {
			return false
		}
	}
	return !g.sharedParent()
}
