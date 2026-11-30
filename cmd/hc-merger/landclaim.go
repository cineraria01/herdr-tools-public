package main

// 착지 차례 커밋 읽기(landon.go의 원격 착지 차례 refs/hc-merger/land/<기본>). 바퀴의 착지 직전 landPrep(claimHeld — 앞 실행을 기다리거나
// 치움)과 착지 중 기록을 잃은 바퀴(landfly.go flyClaim — 차례에서 착지 중을 다시 세움)가 같은 읽기를 쓴다.

import (
	"strconv"
	"strings"
)

// claim: 착지 차례 커밋 글(runRemote 「hc-merger-land machine=<기계> at=<띄운 초> lane=<가지> path=<클론>」)과 부모. ok=false면 글이 꼴 밖
type claim struct {
	mach, path, par string
	at              int64
	ok              bool
}

// claimRead: 차례 커밋 sha를 받아 읽는다 — got=false 못 받음·못 읽음(모름)
func (m *M) claimRead(sha string) (claim, bool) {
	if fetchr(true, "-q", "origin", m.claimRef()) != 0 {
		return claim{}, false
	}
	o, rc := out("log", "-1", "--format=%P%n%s", sha)
	if rc != 0 { // 받았는데 못 읽음(그새 차례가 바뀜·git 실패) — 모름
		return claim{}, false
	}
	par, subj, _ := strings.Cut(o, "\n")
	f := map[string]string{}
	head, path, _ := strings.Cut(subj, " path=")
	for _, kv := range strings.Fields(head) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			f[k] = v
		}
	}
	at, err := strconv.ParseInt(f["at"], 10, 64)
	c := claim{mach: f["machine"], path: path, par: par, at: at}
	c.ok = err == nil && addrOK(c.mach) && path != "" && !strings.Contains(par, " ")
	return c, true
}
