package hcfill_test

// ht-audit-fix-1212 I1: 접수 표시를 둔 뒤 taken/으로 옮기기 전에 멈췄고 요청자가 같은 이름으로 내용을 고쳐 다시 두면, 옛 판은
// 「그 접수가 끝난 뒤」로 매 바퀴 돌아갔다 — 옛 접수를 끝낼 주체가 없어 영구 정지. 옛 접수가 대기열에 못 들어갔으면 표시를 치우고 새 요청으로
// 받고, 이미 대기열에 들어갔으면 표시만 치워 같은 이름 규칙(이미 대기열에 있는 이름 — 거절)으로 끝낸다

import "os"

func init() { reg(109, "fix1212f-inbox", secFixFInbox) }

func secFixFInbox(k *K) {
	IS := k.IS()
	claim := func(n string) string { return cCut(read(IS+"/.hc-fill/claim/"+n), " ", 1) }

	// ① 접수 표시만 남고(대기열·장부 없음) 지시문이 바뀜 → 첫 바퀴는 손대지 않고, 그다음 바퀴에 새 요청 ID로 받는다
	k.ifresh()
	k.req(IS, "inq-v", "app", "-", "slow")
	k.runE([]string{"HC_FILL_CRASH_AT=inbox-after-claim"}, "run")
	old := claim("inq-v")
	// 지시문을 맥에 가져온 뒤 대기열에 넣기 전에 멈춘 꼴 — 옛 접수 ID의 사본이 남아 있다(감사 atpxhk7: 이 갈래를 덮지 않았다)
	write(k.t, k.DATA+"/briefs/slow/inq-v."+old+".md", "# 요청 inq-v\n")
	write(k.t, IS+"/inq-v.brief.md", "# 바뀐 새 요청\n")
	k.run("run")
	k.check("① 첫 바퀴: 옛 접수와 내용이 달라 받지 않음", k.where("inq-v") == "" && cIsF(IS+"/inq-v.req") && k.cO("접수 중인 요청"))
	k.run("run")
	k.run("run")
	nr := k.rid("inq-v")
	k.check("① 대기열에 못 들어간 옛 접수는 치우고 새 요청으로 받음(영구 정지 아님)", old != "" && nr != "" && nr != old && k.cQn("inq-v") == 1 &&
		cIsF(IS+"/taken/inq-v."+nr+".req") && !exists(IS+"/.hc-fill/claim/inq-v"), k.out)
	_, err := os.Stat(k.DATA + "/briefs/slow/inq-v." + old + ".md")
	k.check("① 옛 접수 ID의 지시문 사본은 남기지 않음", os.IsNotExist(err))

	// ② 옛 접수가 이미 대기열·장부에 들어간 뒤(taken 옮기기 전) 지시문이 바뀜 → 표시를 치우고 같은 이름 규칙으로 거절, 옛 줄은 그대로
	k.ifresh()
	k.req(IS, "inq-w", "app", "-", "slow")
	k.runE([]string{"HC_FILL_CRASH_AT=inbox-after-add"}, "run")
	ow := k.rid("inq-w")
	write(k.t, IS+"/inq-w.brief.md", "# 바뀐 새 요청\n")
	k.run("run")
	k.run("run")
	k.check("② 대기열에 든 옛 접수: 줄 하나·같은 ID 그대로, 새 내용은 거절(이미 대기열에 있는 이름), 표시 지움", ow != "" && k.rid("inq-w") == ow &&
		k.cQn("inq-w") == 1 && cIsF(IS+"/rejected/inq-w.why") && !exists(IS+"/.hc-fill/claim/inq-w") && !cIsF(IS+"/inq-w.req"), k.out)
}
