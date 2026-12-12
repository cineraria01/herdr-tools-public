package main

// 착지 차례 커밋 읽기(landon.go의 원격 착지 차례 refs/hc-merger/land/<기본>). 바퀴의 착지 직전 landPrep(claimHeld — 앞 실행을 기다리거나
// 치움)과 착지 중 기록을 잃은 바퀴(landfly.go flyClaim — 차례에서 착지 중을 다시 세움)가 같은 읽기를 쓴다.
// 이 맨 앞 제출의 죽은 착지 기계 기록(landDead·landDeadAdd)도 여기에.

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

// claim: 착지 차례 커밋 글(runRemote 「hc-merger-land machine=<기계> at=<띄운 초> lane=<가지> path=<클론>」)과 부모. ok=false면 글이 꼴 밖.
// ct는 그 커밋의 커밋 시각(초, 못 읽으면 0) — 꼴 밖 차례의 기다림 상한을 그것부터 센다(claimHeld)
type claim struct {
	mach, path, par string
	at, ct          int64
	ok              bool
}

// claimRead: 차례 커밋 sha를 받아 읽는다 — got=false 못 받음·못 읽음(모름)
func (m *M) claimRead(sha string) (claim, bool) {
	if fetchr(true, "-q", "origin", m.claimRef()) != 0 {
		return claim{}, false
	}
	o, rc := out("log", "-1", "--format=%ct%n%P%n%s", sha)
	if rc != 0 { // 받았는데 못 읽음(그새 차례가 바뀜·git 실패) — 모름
		return claim{}, false
	}
	cts, o, _ := strings.Cut(o, "\n")
	par, subj, _ := strings.Cut(o, "\n")
	f := map[string]string{}
	head, path, _ := strings.Cut(subj, " path=")
	for _, kv := range strings.Fields(head) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			f[k] = v
		}
	}
	at, err := strconv.ParseInt(f["at"], 10, 64)
	ct, _ := strconv.ParseInt(cts, 10, 64)
	c := claim{mach: f["machine"], path: path, par: par, at: at, ct: ct}
	c.ok = err == nil && addrOK(c.mach) && path != "" && !strings.Contains(par, " ")
	return c, true
}

// landDead: 이 맨 앞 제출의 착지 실행이 죽은 기계들(<일지 폴더>/landdead — 「<맨 앞 SHA> <기계>…」, 다른 제출이면 빈 값)
func (m *M) landDead() []string {
	b, err := os.ReadFile(m.mj + "/landdead")
	if err != nil {
		return nil
	}
	f := strings.Fields(string(b))
	if len(f) < 2 || f[0] != m.b[0].s {
		return nil
	}
	return f[1:]
}

// landDeadAdd: 죽은 기계를 한 번만 적는다 — 차례를 못 지운 끊김은 다음 바퀴가 같은 실행을 다시 읽어 또 부른다(busy_max는 뺀 기계 수,
// 2026-12-12 ht-audit-fix-1212 P6)
func (m *M) landDeadAdd(mach string) {
	d := m.landDead()
	if slices.Contains(d, mach) {
		return
	}
	d = append(d, mach)
	if err := writeVia(m.mj+"/landdead", m.b[0].s+" "+strings.Join(d, " ")+"\n"); err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 죽은 착지 기계를 적지 못했다(다음 바퀴에 그 기계를 다시 고를 수 있다): %v\n", err)
	}
}
