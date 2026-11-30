package hcfill_test

// ht-overlap-attr(2026-11-30, 사용자 「알림 + 겹침 줄이기 (추천)」): 지은 hc-fill로 — 진짜 git 저장소(HC_REAL_REPO)의 기본 가지 .gitattributes에
// merge=union·merge=ours·linguist-generated 세 표시. 표시된 경로만 겹치는 레인은 함께 뜨고, 보통 코드 파일이 함께 겹치면 지금처럼 기다린다
// (겹침 대기 글에는 코드 파일만). dry-run은 뺀 경로를 보이고, 손잡이 overlap_attr 0이면 그 전 판정 그대로.

import "strings"

func init() { reg(108, "overlap-attr", secOverlapAttr) }

func secOverlapAttr(k *K) {
	T, OR := k.T, k.fOR()
	git := func(a ...string) {
		k.t.Helper()
		if o, rc := k.exe(T, nil, k.REALGIT, append([]string{"-C", OR, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid"}, a...)...); rc != 0 {
			k.t.Fatalf("git %v: %s", a, o)
		}
	}
	fresh := func() {
		k.fOfresh("block")
		mkdirs(k.t, OR)
		k.set("HC_REAL_REPO=" + OR)
		git("init", "-qb", "main")
		write(k.t, OR+"/.gitattributes", "CHANGES.md merge=union\ngen/** merge=ours\n*.pb.go linguist-generated\n")
		mkdirs(k.t, OR+"/gen", OR+"/api", OR+"/cmd")
		for _, f := range []string{"CHANGES.md", "gen/a.ts", "api/x.pb.go", "cmd/x.go"} {
			write(k.t, OR+"/"+f, "x\n")
		}
		git("add", "-A")
		git("commit", "-qm", "시작", "--allow-empty") // 두 번째 fresh는 이미 올린 판
	}
	fresh()
	k.fOadd("a1", "파일: gen/a.ts, CHANGES.md, api/x.pb.go")
	k.fOadd("a2", "파일: gen/a.ts, CHANGES.md, api/x.pb.go")
	k.fOadd("c1", "파일: CHANGES.md, cmd/x.go")
	k.fOadd("c2", "파일: CHANGES.md, cmd/x.go")
	k.run("run", "--dry-run")
	dryOut := k.out
	k.t.Logf("dry-run 출력:\n%s", dryOut)
	k.check("겹침 .gitattributes(dry-run): 뺀 경로와 까닭을 한 번씩 보임",
		strings.Count(dryOut, "겹침 뺌 app: gen/a.ts (.gitattributes merge=ours)") == 1 &&
			strings.Contains(dryOut, "겹침 뺌 app: CHANGES.md (.gitattributes merge=union)") &&
			strings.Contains(dryOut, "겹침 뺌 app: api/x.pb.go (.gitattributes linguist-generated)"), dryOut)
	k.run("run")
	k.t.Logf("바퀴 출력:\n%s", k.out)
	k.check("겹침 .gitattributes: 표시된 경로만 겹치는 a1·a2·c1은 뜨고, 코드 파일이 겹치는 c2는 기다림(글에는 코드 파일만)",
		k.up("a1") && k.up("a2") && k.up("c1") && k.fWait("c2") && strings.Contains(k.out, "겹침 대기 c2: c1 (cmd/x.go)"), k.out)
	k.unset("HC_REAL_REPO")

	// 손잡이 0: .gitattributes를 안 읽는다 — 그 전과 같이 a2는 a1 뒤에서 기다림
	fresh()
	k.confAppend("overlap_attr 0")
	k.fOadd("a1", "파일: gen/a.ts, CHANGES.md, api/x.pb.go")
	k.fOadd("a2", "파일: gen/a.ts, CHANGES.md, api/x.pb.go")
	k.run("run")
	k.check("겹침 .gitattributes: 손잡이 overlap_attr 0이면 그 전 판정(a2 겹침 대기)",
		k.up("a1") && k.fWait("a2") && strings.Contains(k.out, "겹침 대기 a2: a1 (gen/a.ts,CHANGES.md)"), k.out)
	k.unset("HC_REAL_REPO")
}
