package main

// 워커 검증 증명 올리기(2026-12-06): 레인 워커가 깨끗한 작업 트리에서 전체 검증(.claude/herdr-verify.sh)을 통과해
// 로컬 herdr-verified-tree 표식이 현재 커밋 트리와 같고 origin/<base> 위에 깨끗이 얹혀 있으면,
// 원격 refs/herdr/verified/<트리>에도 같은 규격(트리·검증 스크립트 blob·툴체인 열쇠)으로 기록한다.
// 병합기는 rebase한 후보 트리가 이 트리와 완전히 같으면 중복 추측 검증(10~25분)을 건너뛰고 바로 착지한다.
// 기록 실패는 경고만 남기고 기존 흐름대로 진행한다(병합기가 직접/추측 검증).

import (
	"bytes"
	"fmt"
	"os"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/verified"
)

func workerVerifyUpload(sha, base string) {
	if os.Getenv("HC_LANE_WORKER_VERIFY_UPLOAD") == "0" || len(sha) != 40 {
		return
	}
	tree, secs, ok := verifiedTreeInfo(sha)
	if !ok {
		return
	}
	if st, rc := gitOutQ("status", "--porcelain", "--untracked-files=normal"); rc != 0 || st != "" {
		return
	}
	if base != "" {
		if gitRunQ("merge-base", "--is-ancestor", "refs/remotes/origin/"+base, sha) != 0 {
			return // 이미 origin/<base> 뒤처져 rebase 시 트리가 달라질 커밋은 올리지 않는다
		}
	}
	sb, st := verified.ScriptBlob(".", tree, nil)
	if st != gitx.Yes {
		return
	}
	var src bytes.Buffer
	if gitx.Run(".", &src, nil, "cat-file", "blob", sb) != 0 || !bytes.Contains(src.Bytes(), []byte(verified.KeyEnv)) {
		return // 툴체인 열쇠 모드(HERDR_VERIFY_KEY)가 없는 저장소는 착지가 건너뛰지 않으므로 올리지 않는다
	}
	mach := os.Getenv("HC_LANE_MACHINE")
	if mach == "" {
		mach = hostShort()
	}
	if mach = trTo(mach, alnum+"_.-"); mach == "" {
		mach = "worker"
	}
	if verified.Record(".", verified.Rec{Tree: tree, Machine: mach, At: secs}, os.Stderr) == gitx.Yes {
		fmt.Printf("hc-lane: 워커 검증 증명 올림 %s%s (%s) — 병합 시 트리가 같으면 중복 검증 생략\n", verified.Prefix, cut(tree, 12), mach)
	}
}
