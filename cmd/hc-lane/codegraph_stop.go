package main

// 지우기 직전 그 작업 트리 전용 CodeGraph 데몬 정상 종료(2026-12-09 ht-group-lead-hardening C-4) — termGate로 살아 있는 터미널 0을 확인한 뒤,
// holdGate 앞에서 부른다. 레인 세션이 끝나도 `codegraph serve --mcp --path <작업 트리>`가 .codegraph를 쥐고 남아 holdGate가 「쥔 프로세스」로
// 멈추고 정리가 다음 바퀴로 밀렸다. 판정·종료는 internal/holders.StopCodegraph 하나(소켓·명령 줄이 그 작업 트리의 데몬일 때만 SIGTERM).
// 실패해도 멈추지 않는다 — 쥔 프로세스 0은 holdGate가 그대로 본다

import (
	"herdr-tools/internal/holders"
	"herdr-tools/internal/oplog"
)

// cgStopWorktree: 이 기계 작업 트리 wt의 데몬을 끝낸다(holders.StopCodegraph). 결과 한 줄은 운영 기록 info로만 — clean의 화면·출력 첫 줄은
// hc-sweep laneClean이 까닭으로 읽으니 섞지 않는다
var cgStopWorktree = func(wt string) {
	if msg := holders.StopCodegraph(wt); msg != "" {
		oplog.Log("hc-lane", "clean", oplog.Info, -1, msg+": "+wt)
	}
}

// cgQuiesce: 이 clean의 작업 트리 데몬을 끝낸다 — 이 기계면 cgStopWorktree, 다른 기계(--on)면 그 기계의 `hc-sweep --quiesce-cg <wt>`(같은 판정).
// 옛 판 hc-sweep은 모르는 인자로 쓸기 없이 종료 2 — 결과는 보지 않는다(holdGate가 판정)
func cgQuiesce() {
	if on == "" {
		cgStopWorktree(wt)
		return
	}
	xoutQ("hc-sweep", "--quiesce-cg", wt)
}
