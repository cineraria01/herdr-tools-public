package main

// hc-lane patch-id <커밋> <기준 참조>: 레인 몫 변경(갈래점..커밋)의 patch-id 한 줄. 갈래점은 승인 착지와 같은 forkOf(쌓인 레인이면 P,
// 아니면 merge-base), patch-id는 승인 착지(land --verdict)·병합기 묶음 승인 확인과 같은 lpatch(gitx.PatchID) — 기준만 옮긴 rebase는
// 같은 값이다. hc-fill 자동 감사가 「앞 감사가 본 판과 레인 몫이 같은가」를 이 한 줄로 묻는다(ht-audit-no-waste, 2026-11-30 — rebase만
// 한 판이 새 감사 차수를 받아 상한에 닿았다). 변경이 없으면 「-」. 종료 0, 인자 틀림 2, git 실패·상한 75(모름)

import (
	"fmt"
	"os"
)

func init() { register("patch-id", patchIDMain, nil) }

func patchIDMain(a []string) int {
	if len(a) != 2 || a[0] == "" || a[1] == "" || a[0][0] == '-' || a[1][0] == '-' {
		fmt.Fprintln(os.Stderr, "hc-lane patch-id: <커밋> <기준 참조> 둘을 준다(예: hc-lane patch-id HEAD origin/main)")
		return 2
	}
	mb, rc := forkOf(a[0], a[1])
	if rc != 0 {
		fmt.Fprintf(os.Stderr, "hc-lane patch-id: %s 와 %s 의 갈래점을 못 찾았다(git 종료 %d)\n", a[0], a[1], rc)
		return 75
	}
	p, ok := lpatch(mb, a[0])
	if !ok {
		fmt.Fprintf(os.Stderr, "hc-lane patch-id: %s..%s 의 patch-id를 못 구했다(git 실패)\n", cut(mb, 8), a[0])
		return 75
	}
	fmt.Println(p)
	return 0
}
