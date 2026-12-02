package hclane_test

// 쌓는 때 「완료」(docs/hc-fill/stack.md 「쌓는 때」)의 레인 쪽을 진짜 git으로(hc만 가짜): 레인 환경 HC_LANE_STACK_DONE=1이면 hc-lane report 완료가
// 완료 커밋을 원격 refs/herdr/stack-done/<레인>에 올리고(다시 완료하면 바뀜), 뒤 레인은 HC_LANE_STACK=<앞>@<그 커밋>으로 lane/<앞> 없이도 그
// 표식 위에서 뜨고, 정리(clean)가 표식을 지운다. 환경이 없으면(손잡이 submit) 아무 참조도 올리지 않는다

import (
	"os"
	"strings"
)

func init() {
	reg(133, "stack-done", stackDoneLane)
	reg(134, "stack-done-env", stackDoneEnv)
}

// sdGot: 가짜 hc run이 레인 터미널에 실제로 실은 환경 가운데 HC_LANE·HC_LANE_STACK_DONE(레인 안 hc-lane report가 보는 값 — 손으로 주지 않는다)
func sdGot(k *K) []string {
	var e []string
	for _, l := range k.hclog("") {
		if strings.HasPrefix(l, "HC_LANE=") || strings.HasPrefix(l, "HC_LANE_STACK_DONE=") {
			e = append(e, l)
		}
	}
	return e
}

// stackDoneEnv: 12-03 실물(ht-stack-done-dead) — hc-fill은 hc-lane에 HC_LANE_STACK_DONE=1을 주었는데 laneEnvs가 레인 터미널로 넘기지 않아
// 레인 안 report 완료가 표식을 한 번도 올리지 않았다(원격 refs/herdr/stack-done/ 0줄 → 뒤 레인은 늘 「감사 전」). 실물 꼴 그대로: hc-fill처럼
// 띄우고 → 레인이 받은 환경만으로 완료 보고 → 원격 표식 → 그 위에 쌓아 띄운 레인도 같은 길로 표식 → 그 위에서 또 뜸. 다른 기계(--on)도 같은 환경
func stackDoneEnv(k *K) {
	k.mk("tsde")
	fill := []string{"HC_LANE_STACK_DONE=1"} // hc-fill stackEnvs(launch2.go)가 hc-lane에 주는 값
	os.Remove(k.HCLOG)
	k.runE(fill, "--name", "sde-a", "--repo", k.R, "--", "true")
	ea := sdGot(k)
	k.check("레인 환경: hc-lane이 받은 HC_LANE_STACK_DONE=1을 레인 터미널에 넘김", k.rc == 0 && k.has("HC_LANE_STACK_DONE=1"))
	wa := k.R + ".wt/sde-a"
	k.sh(wa, `echo a >a.txt && git add -- a.txt && git commit -qm "sde-a: 앞 일" -- a.txt`)
	c := k.git(wa, "rev-parse", "HEAD")
	k.runIn(wa, ea, "report", "완료", c, "끝")
	k.check("레인이 받은 환경만으로 완료 보고 → 원격 표식 = 완료 커밋", k.rc == 0 && sdRef(k, "sde-a") == c)

	// 쌓아 띄운 앞 레인(실물 ht-busy-sheet-users 꼴): 그 레인도 표식을 올려 그 뒤 레인이 그 위에서 뜬다
	os.Remove(k.HCLOG)
	k.runE(append([]string{"HC_LANE_STACK=sde-a@" + c}, fill...), "--name", "sde-b", "--repo", k.R, "--", "true")
	eb := sdGot(k)
	wb := k.R + ".wt/sde-b"
	k.check("쌓아 띄운 레인: 완료 표식 위에서 뜨고 레인 환경에 HC_LANE_STACK_DONE=1", k.rc == 0 && k.git(wb, "rev-parse", "HEAD") == c && k.has("HC_LANE_STACK_DONE=1"))
	k.sh(wb, `echo b >b.txt && git add -- b.txt && git commit -qm "sde-b: 뒤 일" -- b.txt`)
	cb := k.git(wb, "rev-parse", "HEAD")
	k.runIn(wb, eb, "report", "완료", cb, "끝")
	k.check("쌓아 띄운 레인의 완료 보고 → 원격 표식", k.rc == 0 && sdRef(k, "sde-b") == cb)
	k.runE([]string{"HC_LANE_STACK=sde-b@" + cb}, "--name", "sde-c", "--repo", k.R, "--", "true")
	k.check("겹침 뒤 레인: 쌓아 띄운 앞 레인의 완료 커밋 위에서 뜸", k.rc == 0 && k.git(k.R+".wt/sde-c", "rev-parse", "HEAD") == cb)

	// 손잡이 submit(환경 없음)은 그대로 — 레인 환경에도 없다 · 다른 기계(리눅스 워커 등 --on)도 같은 laneEnvs
	os.Remove(k.HCLOG)
	k.run("--name", "sde-d", "--repo", k.R, "--", "true")
	k.check("환경 없음(stack_at submit): 레인 환경에 HC_LANE_STACK_DONE 없음", k.rc == 0 && len(sdGot(k)) == 1)
	k.mk("tsde2")
	os.Remove(k.HCLOG)
	k.runE(fill, "--on", "w1", "--name", "sde-r", "--repo", k.R, "--", "true")
	k.check("다른 기계(--on): 레인 환경에 HC_LANE_STACK_DONE=1", k.rc == 0 && k.has("HC_LANE_STACK_DONE=1"))
}

func sdRef(k *K, lane string) string {
	if !k.gitOK(k.D+"/origin.git", "rev-parse", "-q", "--verify", "refs/herdr/stack-done/"+lane) {
		return ""
	}
	return k.git(k.D+"/origin.git", "rev-parse", "refs/herdr/stack-done/"+lane)
}

func stackDoneLane(k *K) {
	k.mk("tsd")
	k.run("--name", "sd-a", "--repo", k.R, "--", "true")
	wa := k.R + ".wt/sd-a"
	k.sh(wa, `echo a >a.txt && git add -- a.txt && git commit -qm "sd-a: 앞 일" -- a.txt`)
	c := k.git(wa, "rev-parse", "HEAD")

	// ① 환경 없음(손잡이 submit — 기본): 완료 보고는 지금과 같고 원격에 아무 참조도 생기지 않는다
	k.runIn(wa, []string{"HC_LANE=sd-a"}, "report", "완료", c, "끝")
	k.check("완료 표식: 환경 없으면 올리지 않음", k.rc == 0 && sdRef(k, "sd-a") == "" && !k.has("완료 커밋 표식"))

	// ② 켬: 완료 커밋을 올리고, 다시 완료하면 그 커밋으로 바뀐다
	k.runIn(wa, []string{"HC_LANE=sd-a", "HC_LANE_STACK_DONE=1"}, "report", "완료", c, "끝")
	k.check("완료 표식: 환경 켜면 refs/herdr/stack-done/<레인> = 완료 커밋", k.rc == 0 && sdRef(k, "sd-a") == c)
	k.sh(wa, `echo a2 >>a.txt && git commit -qm "sd-a: 고침" -- a.txt`)
	c2 := k.git(wa, "rev-parse", "HEAD")
	k.runIn(wa, []string{"HC_LANE=sd-a", "HC_LANE_STACK_DONE=1"}, "report", "완료", c2, "다시")
	k.check("완료 표식: 다시 완료하면 새 커밋으로", k.rc == 0 && sdRef(k, "sd-a") == c2)

	// ③ 뒤 레인: lane/sd-a 없이 완료 표식 위에서 뜬다 · 표식이 다른 커밋이면 거절(11)
	k.runE([]string{"HC_LANE_STACK=sd-a@" + c}, "--name", "sd-x", "--repo", k.R, "--", "true")
	k.check("완료 표식 위 띄움: 표식이 그 커밋이 아니면 거절(11), 작업 트리 없음", k.rc == 11 && !exists(k.R+".wt/sd-x") && s26noref(k, "sd-x"))
	k.runE([]string{"HC_LANE_STACK=sd-a@" + c2}, "--name", "sd-b", "--repo", k.R, "--", "true")
	wb := k.R + ".wt/sd-b"
	k.check("완료 표식 위 띄움: 작업 트리 HEAD = 앞 레인 완료 커밋, 참조 안 남음", k.rc == 0 && k.git(wb, "rev-parse", "HEAD") == c2 && s26noref(k, "sd-b") &&
		!k.gitOK(k.D+"/origin.git", "rev-parse", "-q", "--verify", "refs/heads/lane/sd-a"))

	// ④ 착지 뒤 정리(clean)가 표식을 지운다 — 남는 참조 0
	k.sh(wa, `git push -q origin HEAD:main && git fetch -q origin`)
	k.runE([]string{"HC_LANE=sd-a"}, "clean", "--repo", k.R, "--branch", "sd-a")
	k.check("완료 표식: 착지 뒤 clean이 지움(원격 refs/herdr/stack-done/ 0개)", k.rc == 0 && !exists(wa) &&
		k.git(k.D+"/origin.git", "for-each-ref", "refs/herdr/stack-done/") == "")
}
