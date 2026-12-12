package main

// 기능 묶음(통합 브랜치 bundle/<이름>) 레인 지원(2026-12-06):
// HC_LANE_BUNDLE=<이름>이 설정된 레인은 origin/bundle/<이름>(없으면 origin/<기본>에서 자동 생성)에서 작업 트리를 시작하고,
// hc-lane land 호출 시 main 병합기를 거치지 않고 빠른 단위 검증(HERDR_BUNDLE_FAST=1) 뒤 origin/bundle/<이름>에 직접 착지한다.

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const bundleRefPrefix = "refs/heads/bundle/"

func bundleEnv() string {
	b := os.Getenv("HC_LANE_BUNDLE")
	if b == "" {
		return ""
	}
	if !lnameOK(b) || len(b) > 24 {
		die("HC_LANE_BUNDLE 이름(a-z 0-9 - _ 24자까지): %s", b)
	}
	return b
}

func bundleLaneEnvs() []string {
	b := bundleEnv()
	if b == "" || read {
		return nil
	}
	return []string{"HC_LANE_BUNDLE=" + b, "HERDR_BUNDLE_FAST=1"}
}

// bundleFrom: 번들 하위 레인이면 origin/bundle/<이름>을 준비·받아 그 커밋에서 작업 트리를 시작한다
func bundleFrom(wfrom string) string {
	b := bundleEnv()
	if b == "" || read || resume {
		return wfrom
	}
	if !remote {
		refuse("번들 %s: 원격(origin)이 없는 저장소에서는 번들 모드를 쓸 수 없다: %s", b, repo)
	}
	ref := bundleRefPrefix + b
	loc := "refs/remotes/origin/bundle/" + b
	if dry {
		fmt.Printf("[dry-run] 번들 %s: origin/bundle/%s 위에서 시작\n", b, b)
		return wfrom
	}
	ls, rc := xout("git", "-C", repo, "ls-remote", "origin", ref)
	if rc != 0 {
		die("번들 %s: 원격 브랜치 조회 실패(%s)", b, repo)
	}
	if strings.TrimSpace(ls) == "" {
		baseSHA, brc := xout("git", "-C", repo, "rev-parse", "-q", "--verify", bref+"^{commit}")
		if brc != 0 || len(baseSHA) != 40 {
			die("번들 %s: 기준 브랜치 %s 커밋을 읽지 못했다", b, bref)
		}
		// 동시 형제 레인이 같은 순간에 만들어 거절돼도 다음 fetch가 그 브랜치를 받는다
		xrun(nil, nil, "git", "-C", repo, "push", "-q", "--force-with-lease="+ref+":", "origin", baseSHA+":"+ref)
	}
	if xfetch(repo, "-q", "origin", "+"+ref+":"+loc) != 0 {
		die("번들 %s: origin/bundle/%s 를 받지 못했다", b, b)
	}
	c, crc := xout("git", "-C", repo, "rev-parse", "-q", "--verify", loc+"^{commit}")
	if crc != 0 || len(c) != 40 {
		die("번들 %s: origin/bundle/%s 커밋을 읽지 못했다", b, b)
	}
	return c
}

// bundleLand: 번들 하위 레인을 main 병합기 없이 origin/bundle/<이름>에 빠르게 직접 착지한다.
// 일반 착지와 같은 바닥(ht-audit-fix-1212 G1-1·G1-2): 검증 스크립트가 없으면 push하지 않고(건너뛰기 환경 없음), push 실패는 git 글을 보이고
// 원격 번들이 움직였을 때(동시 push)만 다시, 착지 표식을 못 두면 성공으로 끝내지 않고 75(같은 줄을 다시 — 이미 들어간 커밋이라 표식만 다시 둔다)
func bundleLand(b string) int {
	specTreeTake(false) // 물려받은 추측·검증 표시(HERDR_VERIFIED_TREE·HERDR_VERIFY_GATE 등)를 번들 검증에 넘기지 않는다 — 일반 착지와 같다
	ref := bundleRefPrefix + b
	loc := "refs/remotes/origin/bundle/" + b
	ln := os.Getenv("HC_LANE")
	if ln == "" {
		ln, _ = gitOutQ("symbolic-ref", "-q", "--short", "HEAD")
	}
	if !tclean("번들 착지 전") {
		die("land(번들 %s): 커밋 안 된 변경이나 멈춘 rebase가 있다(git status). 커밋하거나 마친 뒤 다시", b)
	}
	noUntracked("land(번들 " + b + ")")
	if gitRunQ("remote", "get-url", "origin") != 0 {
		die("land(번들 %s): origin이 없는 저장소는 번들 착지를 못 한다", b)
	}
	const maxTries = 8
	for try := 1; try <= maxTries; try++ {
		if fetchr(os.Stdout, os.Stderr, "fetch", "-q", "origin", "+"+ref+":"+loc) != 0 {
			// 원격 번들 브랜치가 아직 없으면 기본 브랜치에서 생성
			if fetchr(os.Stdout, os.Stderr, "fetch", "-q", "origin") != 0 {
				die("land(번들 %s): git fetch 실패", b)
			}
			bsha, brc := gitOut("rev-parse", "-q", "--verify", "refs/remotes/origin/"+base+"^{commit}")
			if brc != 0 {
				die("land(번들 %s): origin/%s 조회 실패", b, base)
			}
			gitRunQ("push", "-q", "--force-with-lease="+ref+":", "origin", bsha+":"+ref)
			if fetchr(os.Stdout, os.Stderr, "fetch", "-q", "origin", "+"+ref+":"+loc) != 0 {
				die("land(번들 %s): origin/bundle/%s 받기 실패", b, b)
			}
		}
		// 이 레인 커밋이 이미 번들에 들었으면(앞 실행이 넣고 표식만 못 둠 — 종료 75, 또는 push 응답만 사라짐) 다시 검증·push하지 않고 그 커밋에
		// 표식을 둔다. rebase하면 그사이 다른 하위 레인이 넣은 끝으로 빨리 감겨 표식·착지 보고가 남의 커밋을 가리켰다(감사 1차 G1-2)
		if h, rc := gitOut("rev-parse", "-q", "--verify", "HEAD"); rc == 0 && len(h) == 40 && gitRunQ("merge-base", "--is-ancestor", h, loc) == 0 {
			fmt.Printf("hc-lane land: 번들 bundle/%s 에 %s 가 이미 들어가 있다 — 표식·보고만\n", b, cut(h, 8))
			return bundleDone(b, ln, h)
		}
		if rb(loc) != 0 {
			landStop3(fmt.Sprintf("hc-lane land(번들 %s): rebase 충돌 — 양쪽 내용을 살려 풀고 git add → git rebase --continue 한 뒤 hc-lane land 를 다시", b))
		}
		if !tclean("rebase 뒤") {
			die("land(번들 %s): rebase 뒤 색인·추적 파일이 후보와 다르다(git status) — 보내지 않았다. 같은 줄을 다시", b)
		}
		if !isFile(".claude/herdr-verify.sh") {
			die("land(번들 %s): .claude/herdr-verify.sh 가 없어 push하지 않았다(검증 없는 착지는 없다)", b)
		}
		sh, rc := gitOut("rev-parse", "-q", "--verify", "HEAD")
		if rc != 0 || len(sh) != 40 {
			die("land(번들 %s): HEAD 조회 실패", b)
		}
		committedHook(sh, ".claude/herdr-verify.sh")
		if rc := lrun("env", "HERDR_BUNDLE_FAST=1", "bash", ".claude/herdr-verify.sh"); rc != 0 {
			lfail(rc)
			die("land(번들 %s): 빠른 검증(HERDR_BUNDLE_FAST=1) 실패(종료 %d) — 고쳐 커밋한 뒤 hc-lane land 를 다시", b, rc)
		}
		if h, rc := gitOut("rev-parse", "-q", "--verify", "HEAD"); rc != 0 || h != sh {
			die("land(번들 %s): 검증하는 동안 HEAD가 바뀌었다(또는 못 읽음) — 검증하지 않은 커밋은 보내지 않았다. 같은 줄을 다시", b)
		}
		if !tclean("검증 뒤") { // 검증이 추적 파일을 고쳐 통과하면 그 고침은 보낼 커밋에 없다 — 일반 착지(landBuiltin)와 같다(감사 1차 G1-1)
			die("land(번들 %s): 검증이 추적 파일·색인을 바꿨다(git status) — 검증한 파일과 보낼 커밋이 달라 보내지 않았다. 검증 스크립트를 고치거나 바뀐 것을 커밋한 뒤 같은 줄을 다시", b)
		}
		po, prc := gitOut2([]string{"HERDR_LAND=1"}, "push", "-q", "origin", sh+":"+ref)
		if prc == 0 {
			return bundleDone(b, ln, sh)
		}
		if fetchr(os.Stdout, os.Stderr, "fetch", "-q", "origin", "+"+ref+":"+loc) != 0 {
			die("land(번들 %s): origin/bundle/%s push 실패, 다시 볼 git fetch도 실패 — 들어갔는지 모른다. 같은 줄을 다시: %s", b, b, cut(po, 500))
		}
		if gitRunQ("merge-base", "--is-ancestor", sh, loc) == 0 { // push 응답만 사라짐(들어가 있음)
			fmt.Printf("hc-lane land: push가 실패로 돌아왔지만 origin/bundle/%s 에 %s 가 들어가 있다\n", b, cut(sh, 8))
			return bundleDone(b, ln, sh)
		}
		// 다른 하위 레인이 먼저 넣어 원격 번들이 움직였을 때(받은 끝이 이 커밋의 조상이 아님)만 다시 — 인증·pre-push 거절·망 오류는 까닭과 함께 멈춘다
		if gitRunQ("merge-base", "--is-ancestor", loc, sh) != 1 {
			die("land(번들 %s): origin/bundle/%s push 실패(다른 쪽 push가 앞선 것이 아니다): %s", b, b, cut(po, 500))
		}
		fmt.Printf("hc-lane land: 번들 bundle/%s 동시 push 재시도 (%d/%d)\n", b, try, maxTries)
	}
	die("land(번들 %s): push 재시도 %d회 초과 — 같은 줄을 다시", b, maxTries)
	return 4
}

// bundleDone: 이 레인 커밋 sh가 origin/bundle/<이름>에 들어간 뒤 — 착지 표식(sh)·착지 보고·임대 놓기. 표식을 못 두면 75(같은 줄을 다시 부르면
// bundleLand가 sh가 이미 들었음을 보고 검증·push 없이 여기로 와 표식만 다시 둔다)
func bundleDone(b, ln, sh string) int {
	if lnameOK(ln) {
		mk := "refs/hc-landed/" + ln + "/" + strconv.FormatInt(time.Now().Unix(), 10)
		if mo, mrc := gitOut2([]string{"HERDR_LAND=1"}, "push", "-q", "origin", sh+":"+mk); mrc != 0 {
			eprintf("hc-lane land(번들 %s): %s 는 origin/bundle/%s 에 들어갔지만 착지 표식 %s 를 두지 못했다 — 같은 줄을 다시(표식만 다시 둔다): %s\n", b, cut(sh, 8), b, mk, cut(mo, 300))
			return 75
		}
		prev := os.Getenv("HC_LANE_REPO_ID")
		os.Setenv("HC_LANE_REPO_ID", repoHere())
		_ = reportMain([]string{"착지", sh, "번들 bundle/" + b + " 착지", "--name", ln, "--key", "bundle-land:" + sh})
		if prev == "" {
			os.Unsetenv("HC_LANE_REPO_ID")
		} else {
			os.Setenv("HC_LANE_REPO_ID", prev)
		}
	}
	landAfter(base, "") // 이 실행의 임대(refs/hc-lanes/<레인>)를 놓는다 — 기본 가지 착지와 같은 길(표식은 위에서 따로 둠)
	fmt.Printf("hc-lane land: 번들 착지 %s → origin/bundle/%s (빠른 통합 — main 최종 검증·감사는 bundle-%s 가 1회 수행)\n", cut(sh, 8), b, b)
	return 0
}
