//go:build !windows

package main

// 통과 표식(submit-fast, 2026-11-24): 전체 검증(--cheap-only 아님)이 통과로 끝났고, 시작과 끝에 작업 트리가 깨끗하며(추적 파일 변경·추적
// 안 된 파일 없음) HEAD^{tree}가 같을 때만 이 작업 트리의 git 폴더 herdr-verified-tree에 「<트리> <유닉스 초>」를 남긴다(작업 트리마다 따로,
// 원격으로 안 나감). 읽는 곳은 제출(hc-lane land)의 사전 검사 건너뜀 하나 — 병합기·착지는 읽지 않는다. 저장소가 아니거나 git이 실패하면 안 남긴다

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const markName = "herdr-verified-tree"

// cleanTree: 작업 트리가 깨끗하면 HEAD^{tree}, 아니면(또는 git 실패) 빈 값
func cleanTree(root string) string {
	st, err := gitIn(root, "status", "--porcelain", "--untracked-files=all")
	if err != nil || st != "" {
		return ""
	}
	t, err := gitIn(root, "rev-parse", "-q", "--verify", "HEAD^{tree}")
	if err != nil {
		return ""
	}
	return t
}

// markPassed: 통과한 검증 끝에 — 시작 때 트리 t0이 비지 않았고 지금도 깨끗한 같은 트리면 표식을 tmp→rename으로 쓴다
func markPassed(root, t0 string, w *os.File) {
	if t0 == "" || cleanTree(root) != t0 {
		return
	}
	p, err := gitIn(root, "rev-parse", "--path-format=absolute", "--git-path", markName)
	if err != nil || p == "" {
		return
	}
	tmp := fmt.Sprintf("%s.%d", p, os.Getpid())
	if err := os.WriteFile(tmp, fmt.Appendf(nil, "%s %d\n", t0, time.Now().Unix()), 0o644); err != nil {
		fmt.Fprintf(w, "경고 통과 표식을 못 썼다(%v) — 제출 때 사전 검사를 그대로 돈다\n", err)
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		fmt.Fprintf(w, "경고 통과 표식을 못 썼다(%v) — 제출 때 사전 검사를 그대로 돈다\n", err)
		return
	}
	fmt.Fprintf(w, "통과 표식 %s (%s — 이 트리를 제출하면 사전 검사를 건너뛴다)\n", t0[:12], filepath.Base(p))
	// 곁 표식(ht-full-audit-fix 22): 「<트리> <검증 스크립트 blob> <툴체인 열쇠>」 — 워커 증명 올리기(hc-lane workerverify.go)가 지금 트리의
	// 스크립트 blob·이 기계 열쇠와 같을 때만 원격 refs/herdr/verified에 올린다. 열쇠를 못 얻으면(열쇠 모드 없음·실패) 쓰지 않는다
	b, k := scriptKey(root, t0)
	if k == "" || k == "-" { // 「-」는 열쇠 없음 기록의 자리(internal/verified NoKey)
		return
	}
	if err := os.WriteFile(tmp, fmt.Appendf(nil, "%s %s %s\n", t0, b, k), 0o644); err != nil || os.Rename(tmp, p+".key") != nil {
		os.Remove(tmp)
		fmt.Fprintln(w, "경고 열쇠 표식을 못 썼다 — 이 통과는 원격 증명으로 올라가지 않는다")
	}
}

// reducedRun: 전체 검증이 줄어든 실행인가 — 그 까닭(빈 값이면 전체). 줄어든 실행은 통과 표식을 남기지 않는다(ht-full-audit-fix 22).
// --cheap-only·HERDR_BUNDLE_FAST=1은 싼 단계만이라 여기 오기 전에 끝난다. 범위 지문으로 건너뛴 조각은 이 기계의 같은 입력 통과라 줄인 것이 아니다
func reducedRun(sc *scopeRun) string {
	switch {
	case os.Getenv("HERDR_VERIFY_NO_LINT") == "1":
		return "개인 값 검사를 건너뜀(HERDR_VERIFY_NO_LINT=1)"
	case sc.partsN > 0:
		return fmt.Sprintf("앞 실행이 통과한 조각 %d개를 건너뜀(HERDR_VERIFY_PARTS)", sc.partsN)
	}
	return ""
}

// scriptKey: 트리 t의 검증 스크립트 blob과, 그 스크립트를 열쇠 모드(HERDR_VERIFY_KEY=1)로 불러 얻은 열쇠(internal/verified Tool과 같은 읽기 —
// 빈칸 없는 줄을 「/」로 잇는다). 작업 트리는 t 그대로 깨끗하다(markPassed가 봤다). 스크립트에 열쇠 모드가 없으면 부르지 않는다(부르면 전체
// 검증이 돈다). 못 얻으면 빈 값
func scriptKey(root, t string) (blob, key string) {
	const script, keyEnv = ".claude/herdr-verify.sh", "HERDR_VERIFY_KEY"
	blob, err := gitIn(root, "rev-parse", "-q", "--verify", t+":"+script)
	src, rerr := os.ReadFile(filepath.Join(root, script))
	if err != nil || blob == "" || rerr != nil || !strings.Contains(string(src), keyEnv) {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "bash", script)
	c.Dir, c.Env = root, append(os.Environ(), keyEnv+"=1")
	out, err := c.Output()
	if err != nil {
		return "", ""
	}
	var ks []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" && len(strings.Fields(l)) == 1 {
			ks = append(ks, l)
		}
	}
	return blob, strings.Join(ks, "/")
}

func gitIn(root string, args ...string) (string, error) {
	c := exec.Command("git", args...)
	c.Dir = root
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err
}
