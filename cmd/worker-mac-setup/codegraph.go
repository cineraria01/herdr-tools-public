package main

// CodeGraph 단계(2026-11-30 ht-codegraph-lane — 사용자 「CodeGraph로 하자」): 원격 조각(codegraph.sh)을 bash로 보낸다. 판 고정·
// 무결성 확인·설치·telemetry off·Claude·Codex MCP 등록(Claude는 alwaysLoad true). 첫 색인은 셋업에서 하지 않고 체크리스트 줄로
// (「한가할 때 저장소 하나씩」 — 큰 저장소는 최고 3.9GB). npm 설치가 길어(플랫폼 패키지 약 300MB) 원격 자동 단계(180초)와 따로 상한을 둔다.

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"time"

	wm "herdr-tools/internal/workermac"
)

//go:embed codegraph.sh
var cgSrc string

// cgSec: CodeGraph 단계 상한 초(시험이 줄인다)
var cgSec = 600

// cgScript: 원격에서 돌 전체 — head(설정·도구) + always(alwaysLoad 넣기) + install + mcp
func cgScript() string {
	return pieceOf(cgSrc, "head") + pieceOf(cgSrc, "always") + pieceOf(cgSrc, "install") + pieceOf(cgSrc, "mcp")
}

// codegraphStep: 기계 m에 CodeGraph를 깔고 등록한다. 결과 줄은 원격이 찍는다. 0 됨·있음·건너뜀, 1 실패·끊김·시간 넘김
func codegraphStep(ctx context.Context, m string, dry bool, d string) int {
	dryArg := "0"
	if dry {
		dryArg = "1"
	}
	tctx, cancel := context.WithTimeout(ctx, time.Duration(cgSec)*time.Second)
	defer cancel()
	c := wm.Command(tctx, "ssh", ssh(m, remoteCmd(cgScript(), dryArg, d))...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	switch rc := wm.Run(tctx, c); {
	case rc == 0:
		return 0
	case rc == wm.TimeoutCode:
		fmt.Printf("✗ CodeGraph 단계 시간 넘김(%d초) — 위 줄까지 했다. 다시 돌린다(있는 것은 건너뛴다)\n", cgSec)
	case rc != 1:
		fmt.Printf("✗ CodeGraph 단계 끊김(종료 %d) — 위 줄까지 했다. 다시 돌린다(있는 것은 건너뛴다)\n", rc)
	}
	return 1
}
