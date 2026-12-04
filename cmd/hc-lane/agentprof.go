package main

// 에이전트 프로필(--agent <이름>): config의 agent.<이름> 실행 명령 틀({brief}·{task} 자리)을 읽어 lane.run 대신 쓴다.
// 여러 에이전트 CLI·풀 프록시(Claude·Codex·Antigravity·Grok·Cursor 등)를 범용 키로 갈아 끼울 때 사용한다.

import (
	"strings"

	"herdr-tools/internal/toolcfg"
)

var agentProf string

// okAgentName: agent.<이름> 키의 <이름> 허용 글자(toolcfg 키 규칙 ^[a-z]+\.[a-z0-9_]+$과 같게)
func okAgentName(s string) bool {
	return s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789_") == ""
}

// agentRunTpl: --agent가 지정됐으면 설정 agent.<이름> 틀을 돌려준다(없으면 거절 종료 11)
func agentRunTpl(rest []string) []string {
	if len(rest) > 0 {
		refuse("--agent %s 와 -- 뒤 실행 명령은 함께 쓰지 않는다", agentProf)
	}
	key := "agent." + agentProf
	tpl, ok, err := toolcfg.Get(toolcfg.Dir(), key)
	if err != nil {
		die("설정 %s 을 읽지 못했다: %v", key, err)
	}
	if !ok || strings.TrimSpace(tpl) == "" {
		refuse("설정 %s(에이전트 프로필)가 없다 — $HERDR_TOOLS_CONFIG/config", key)
	}
	return shellWords(tpl)
}
