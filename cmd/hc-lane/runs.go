package main

// 실행 기록 runs.tsv(ht-history-runs, 표 꼴 docs/hc-history/schema.md runs): 띄움이 성공한 뒤(주소를 받은 뒤) 부른 기계의
// <상태 폴더>/hc-lane/runs.tsv에 한 줄 — 어느 기계·어느 모델·추론으로 돌았나, 그 실행의 대화 기록이 어디 남나.
// 쓰기 레인·--read·감사(hc-fill이 --read로 띄우는 audit-<ID>)·--revive·--resume 모두 launchHC 한 곳을 지난다.
// 모델·추론은 실행 인자에서 그 두 값만 꼴을 보고 골라 적는다 — 전체 인자는 비밀이 섞일 수 있어 남기지 않는다

import (
	"strings"

	"herdr-tools/internal/workermac"
)

// runCols: runs.tsv 칸 차례(hc-history ingest runRow가 같은 차례로 읽는다)
var runCols = []string{"at", "machine", "addr", "created_ms", "lane", "role", "owner", "repo", "cwd", "model", "effort", "brief", "transcript"}

// argVal: 실행 인자에서 flag 값(규칙은 workermac.ArgVal — hc-fill 상황판 모델 배지와 같은 판독)
func argVal(args []string, flag string) string { return workermac.ArgVal(args, flag) }

// runRole: 실행 종류 — 감사(hc-fill 감사 줄 audit-<ID>를 --read로)·읽기(--read)·작업
func runRole(read bool, name string) string {
	switch {
	case read && strings.HasPrefix(name, "audit-"):
		return "감사"
	case read:
		return "읽기"
	}
	return "작업"
}

// runBorn: 띄운 터미널의 created_ms — 시작 확인(start.go startPoll)의 hc get이 본 값. 시작 확인을 끄면(--start-wait 0) 빈 값
var runBorn string

// recordRun: 띄운 실행 한 줄(addr가 있을 때만 — 부르는 쪽이 본다). created_ms는 시작 확인이 본 값(모르면 -) — 따로 조회하지 않는다
// (띄운 뒤 hc get을 더하면 시작 확인의 「마감 뒤 새 조회 없음」 계약이 깨진다, tests/hclane s21a2). 실행 기계는 --on 그 기계·아니면 이 기계.
// 쓰기 실패는 경고만(띄움은 그대로)
func recordRun(rest []string) {
	cms := runBorn
	if cms == "" {
		cms = "-"
	}
	mach := on
	if mach == "" {
		mach = machineName()
	}
	vals := []string{utc(), mach, addr, cms, name, runRole(read, name), loOwner, repo, cwd, runModel(rest), runEffort(rest),
		runBrief, runTranscript(rest, cwd)}
	for i, v := range vals {
		if v = flat(v); v == "" {
			v = "-"
		}
		vals[i] = v
	}
	if err := appendLine(evdir()+"/runs.tsv", strings.Join(vals, "\t")+"\n"); err != nil {
		errf("hc-lane: 실행 기록을 쓰지 못했다: %s/runs.tsv\n", evdir())
	}
}

func runModel(rest []string) string { return workermac.ModelArg(rest) }

func runEffort(rest []string) string { return workermac.EffortArg(rest) }

func runTranscript(rest []string, dir string) string {
	switch workermac.AgentKind(rest) {
	case "codex":
		return "~/.codex/sessions/"
	case "agy":
		return "~/.gemini/antigravity-cli/brain/"
	case "grok":
		return "~/.grok/"
	case "cursor":
		return "~/.cursor/chats/"
	default:
		return "~/.claude/projects/" + claudeProj(dir) + "/"
	}
}
