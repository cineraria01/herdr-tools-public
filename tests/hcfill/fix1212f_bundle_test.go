package hcfill_test

// ht-audit-fix-1212 작업 중 발견: 끝났거나 통합 중인 번들 이름을 --bundle로 다시 쓰면, 대기열에 남은 옛 통합 줄 bundle-<이름>을 bundleTick이
// 「통합 줄」로 읽어 bundleFinish가 새 번들 기록을 걷고(번들 브랜치가 있으면 지움) 새 하위 레인이 통합 없이 번들 브랜치에만 남았다.
// 대기열에 bundle-<이름> 줄이 있으면 그 이름으로는 넣지 않는다(rm 뒤 다시)

import "strings"

func init() { reg(110, "fix1212f-bundle", secFixFBundle) }

func secFixFBundle(k *K) {
	in := strings.Contains
	add := func(nm, b string) {
		k.runE(nil, "add", "--name", nm, "--project", "app", "--brief", k.brief(nm), "--bundle", b)
	}
	k.fresh()
	add("b1", "bx")
	k.run("bundle", "land", "bx")
	k.check("① 통합 줄 bundle-bx 가 대기열에", k.qcol("bundle-bx", 1) == "bundle-bx", k.out)
	add("b2", "bx")
	k.check("② 통합 줄이 있는 번들 이름으로 넣기 거절·줄 없음·번들 기록 없음", k.rc != 0 && in(k.out, "bundle-bx 이 대기열에 있다") &&
		k.qcol("b2", 1) == "" && !in(read(k.DATA+"/bundle.tsv"), "b2\t"), k.out)
	add("b3", "by")
	k.check("③ 다른 번들 이름은 그대로 넣음", k.rc == 0 && k.qcol("b3", 1) == "b3" && in(read(k.DATA+"/bundle.tsv"), "b3\tby"), k.out)
	k.run("rm", "bundle-bx")
	add("b4", "bx")
	k.check("④ 통합 줄을 rm 한 뒤에는 같은 이름으로 다시 넣음", k.rc == 0 && k.qcol("b4", 1) == "b4" && in(read(k.DATA+"/bundle.tsv"), "b4\tbx"), k.out)
}
