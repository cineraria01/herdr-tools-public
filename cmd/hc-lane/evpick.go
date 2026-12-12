// evpick.go: events·wait·watch가 사건을 읽을 기계 고르기와 원격 실행(watch.go에서 옮김 — 줄 수 한도, 동작 그대로)
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/machineos"
	"herdr-tools/internal/proc"
)

// pick: --all이면 hc machine ls에서 연결된 기계를 ems에, 아닌 기계를 unk에. --on으로 준 기계는 늘 ems에
func (e *ev) pick() {
	e.ems, e.unk, e.pbad = append([]string(nil), e.ons...), nil, false
	if !e.all {
		return
	}
	js, rc := hcRun(0, errDrop, "machine", "ls", "--json")
	ms, err := hcjson.ParseMachines([]byte(js))
	if rc != 0 || err != nil {
		fmt.Fprintf(os.Stderr, "hc-lane %s: hc machine ls 실패 — 이 기계만 본다\n", e.ec)
		e.pbad = true
		return
	}
	for _, m := range ms {
		if has(e.ems, m.Name) {
			continue
		}
		if m.State == "connected" {
			e.ems = append(e.ems, m.Name)
		} else {
			e.unk = append(e.unk, m.Name)
		}
	}
}

// evrd: 원격에서 도는 사건 읽기(원격 기계는 sh로 돈다) — 머리(크기·inode) 뒤 통째(그 크기만큼)·끝 $1줄. 받는 쪽은 evWhole(evfull.go)로 뗀다
const evrd = evEndSh + `f=${XDG_STATE_HOME:-$HOME/.local/state}/hc-lane/events.tsv; [ -f "$f" ] || exit 0; ` + evHeadSh +
	`if [ "$1" = 0 ]; then head -c "$s" "$f"; else tail -n "$1" "$f"; fi`

// rcWindows: rexec가 실패했는데 그 기계가 sh 없는 기계(기계 OS 등록부 internal/machineos가 Windows)일 때의 종료 값 — 실제 종료 코드(0~255)와
// 겹치지 않는다(옛 판은 9라 원격이 9로 끝나도 sh 없음으로 읽혔다). 오류 글로 가리지 않는다(ht-machine-os — 옛 nosh는 spawn_failed 글 짐작)
const rcWindows = -9

// rexec: hc exec --on(60초). 실패했는데 그 기계가 Windows로 등록돼 있으면 rcWindows
func rexec(m string, args ...string) (string, int) {
	o, rc, _ := rexecE(m, args...)
	return o, rc
}

// rexecE: rexec와 같고 표준 오류도(실패 까닭 — rdWhy)
func rexecE(m string, args ...string) (string, int, string) {
	var eb strings.Builder
	a := append([]string{"exec", "--on", m, "--timeout", "60", "--"}, args...)
	out, rc := captErr(90, &eb, "hc", a...) // --timeout 60은 원격 명령의 상한 — hc 자신이 멈춰도 끝나게(gofix M4)
	if rc == proc.TimeoutCode {
		// 시간 넘김으로 끊긴 기계에 OS 묻기 두 번(최대 60초)을 더 붙이지 않고 이미 아는 등록부만 본다
		if machineos.Known()[m] == machineos.Windows {
			rc = rcWindows
		}
	} else if rc != 0 && machineos.Of(context.Background(), m) == machineos.Windows {
		rc = rcWindows
	}
	return out, rc, eb.String()
}

// rdWhy <종료> <표준 오류>: 원격 사건 읽기 실패의 까닭 한 구절 — watch의 「사건 못 읽음 <기계>(<까닭>)」(연결 끊김은 hc machine ls만 정한다)
func rdWhy(rc int, se string) string {
	if rc == proc.TimeoutCode {
		return "60초 넘김"
	}
	var xe *hcjson.ExecError
	if _, err := hcjson.ParseExec(nil, []byte(se), rc); errors.As(err, &xe) {
		return "hc " + xe.Kind + ": " + cut(xe.Message, 60)
	}
	if l, _, _ := strings.Cut(strings.TrimSpace(se), "\n"); l != "" {
		return fmt.Sprintf("종료 %d: %s", rc, cut(l, 60))
	}
	return fmt.Sprintf("종료 %d", rc)
}
