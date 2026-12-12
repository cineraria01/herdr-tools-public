package main

// 쌓는 때 「완료」(hc-fill 손잡이 stack_at done, docs/hc-fill/stack.md 「쌓는 때」): 앞 레인이 완료 보고를 낸 커밋 C 위에서 뒤 레인을 띄우려면
// C가 원격에 있어야 한다(lane/<레인>은 제출 때 처음 생긴다). hc-fill이 그 프로젝트 레인에 환경 HC_LANE_STACK_DONE=1을 주고, 레인은 완료를
// 적을 때 C를 stackDoneRefs+<레인>에 올린다. 뒤 레인을 띄울 때(stackFrom)만 읽는다 — 승인이 아니다(감사 통과 판정·승인 patch-id·병합기는
// 읽지 않는다). 다시 완료하면 그 커밋으로 바뀌고 정리(cleanPre — 착지·제출 뒤·작업 트리 걷기) 때 지운다. PR 거울의 refs/herdr/pr-src/<레인>은
// 손잡이 pr·바퀴당 gh 상한·GitHub 원격에 매여 같이 쓰지 않는다

import (
	"fmt"
	"os"
	"strings"
)

const stackDoneRefs = "refs/herdr/stack-done/"

// stackDoneEnv: 레인 터미널에 넘길 HC_LANE_STACK_DONE(laneEnvs) — hc-fill이 hc-lane에 준 값을 레인 안 report 완료(donePost)가 보게.
// 12-01부터 이 줄이 없어 표식이 한 번도 오르지 않았다(12-03 ht-stack-done-dead). 읽기 레인은 착지하지 않으니 넘기지 않는다
func stackDoneEnv() []string {
	if os.Getenv("HC_LANE_STACK_DONE") != "1" || read {
		return nil
	}
	return []string{"HC_LANE_STACK_DONE=1"}
}

// donePost: 자기 작업 트리 완료를 적은 뒤(prePost 머리) — 환경이 켜졌을 때만 올린다. 실패는 알리기만(뒤 레인은 오늘처럼 감사 통과·제출을 기다린다)
func donePost(lane, sha string) {
	if os.Getenv("HC_LANE_STACK_DONE") != "1" || !lnameOK(lane) || mreserved(lane) || len(sha) != 40 {
		return
	}
	if remote, _, ok := repoDefaults("."); !remote || !ok {
		return
	}
	ref := stackDoneRefs + lane
	if o, rc := gitOut2(nil, "push", "-q", "origin", "+"+sha+":"+ref); rc != 0 {
		eprintf("hc-lane report: 경고 — 완료 커밋 표식(%s)을 올리지 못했다(뒤 레인은 이 완료 위에 쌓지 않고 감사 통과·제출을 기다린다): %s\n", ref, cut(o, 200))
		return
	}
	fmt.Printf("hc-lane report: 완료 커밋 표식 %s → %s (쌓는 때 「완료」 — 뒤 레인이 이 커밋 위에서 뜰 수 있다, 승인 아님)\n", ref, cut(sha, 12))
}

// stackSrc <선행> <P>: 띄울 바탕을 받을 원격 참조 — 선행 제출 가지 lane/<선행>이 P가 아니고 선행의 완료 커밋 표식이 있으면 그 표식(P가
// 아니면 받은 뒤 거절 11 — 다음 바퀴에), 아니면 lane/<선행>(지금 길 — 받은 뒤 P가 아니면 거절). 조회 실패는 일시 실패(종료 1)로 멈춘다 —
// lane/<선행>으로 읽으면 완료 표식 위에 쌓을 레인이 「다시 해도 같음」(11)으로 거절돼 대기열이 그 줄을 멈췄다(ht-audit-fix-1212 K7)
func stackSrc(pred, p string) string {
	lane, done := "refs/heads/lane/"+pred, stackDoneRefs+pred
	o, r := xout("git", "-C", repo, "ls-remote", "origin", lane, done)
	if r != 0 {
		die("쌓아 띄움: 선행 %s 의 제출·완료 표식을 읽지 못했다(git ls-remote 종료 %d) — 아무것도 만들지 않았다, 다음 바퀴에: %s", pred, r, repo)
	}
	if strings.Contains(o, p+"\t"+lane) || !strings.Contains(o, "\t"+done) {
		return lane
	}
	return done
}
