package main

// 착지 중 표식(internal/landing — reland-live-lane): 착지를 부르기 직전 묶음 제출마다 원격 refs/herdr/landing/<큐 이름>(= 제출 SHA),
// 다음 바퀴 시작(일지 정리 뒤 — 이 병합기가 착지 중이 아님)에 남은 표식을 지운다. 표식은 길 안내다: 못 올리거나 못 지워도 착지는
// 그대로 하고(정확성은 main CAS·큐 lease), hc-lane land 제출·hc-fill 다시 맞춤이 그 레인을 지금 갈아 끼우지 않게 할 뿐이다.
// 재제출은 같은 표식 자리에 갈아 끼움 표식을 본 값 lease로 쓰므로, 이 표식이 먼저 서면 그 재제출 push는 서버에서 거절된다(lane/R-213).
// 여기서는 lease 없이(+) 올린다 — 재제출이 먼저였으면 이 큐는 이미 지워져 표식이 착지 중으로 보이지 않고, 착지는 큐 lease에 막힌다.

import (
	"fmt"
	"os"
	"strings"

	"herdr-tools/internal/landing"
)

// landMark: 묶음 제출마다 착지 중 표식을 올린다
func (m *M) landMark() { markOf(m.b) }

func markOf(b []entry) {
	args := []string{"push", "-q", "--atomic", "origin"}
	for _, e := range b {
		args = append(args, "+"+e.s+":"+landing.Prefix+strings.TrimPrefix(e.q, "refs/merge-queue/"))
	}
	if run(args...) != 0 {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 착지 중 표식을 올리지 못했다(git push) — 착지는 그대로 한다")
	}
}

// landRemark: 착지 중 바퀴(landfly.go) — 큐가 그대로인 묶음 제출의 표식이 이번 목록(m.qs)에 없으면 다시 올린다. 착지를 띄운 바퀴의
// landMark가 실패했거나 착지 중을 차례에서 다시 세운 바퀴면 착지 내내 표식이 없어, 같은 레인의 새 커밋 재제출이 받아져 감사받은 착지가
// 큐 lease에 막혀 헛되었다(형식 검증 분석 CR-2). 큐가 바뀐 제출은 건드리지 않는다(갈아 끼움 표식을 덮지 않게 — 착지는 큐 lease가 막는다)
func (m *M) landRemark() {
	var miss []entry
	for _, e := range m.b {
		n := strings.TrimPrefix(e.q, "refs/merge-queue/")
		if refsha(m.qs, e.q) == e.s && refsha(m.qs, landing.Prefix+n) != e.s {
			miss = append(miss, e)
		}
	}
	if len(miss) > 0 {
		fmt.Printf("hc-lane merger: 착지 중인 %s 의 착지 중 표식이 없다 — 다시 올린다\n", lanesOf(miss))
		markOf(miss)
	}
}

// landUnmark: 이번 바퀴 원격 목록(m.qs)에 남은 착지 중 표식을 지운다
func (m *M) landUnmark() {
	args := []string{"push", "-q", "origin"}
	refs, ok := landing.Parse(m.qs)
	if !ok {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 원격 목록 꼴이 틀려 남은 착지 중 표식을 모른다 — 지우지 않고 다음 바퀴에")
		return
	}
	for _, r := range refs {
		if strings.HasPrefix(r.Name, landing.Prefix) {
			args = append(args, ":"+r.Name)
		}
	}
	if len(args) > 3 && run(args...) != 0 {
		fmt.Fprintln(os.Stderr, "hc-lane merger: 남은 착지 중 표식을 지우지 못했다(git push) — 다음 바퀴에")
		return
	}
	for _, a := range args[3:] { // 지웠다 — 이 바퀴 목록에서도(쌓인 제출이 선행을 「착지 중」으로 읽어 한 바퀴 늦게 주차하지 않게, stack.go)
		m.qs = dropRefs(m.qs, a[1:])
	}
}
