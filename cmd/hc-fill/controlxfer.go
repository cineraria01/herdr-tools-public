package main

// 넘기기 묶음 보내기(2026-12-01 ht-handoff-transport — 재감사 H1: 실제 hc exec -i는 8MB 넘는 입력을 「at most 8 MB piped in」으로 거절해,
// 지휘 맥 상태 약 95MB를 한 번에 보내던 넘기기가 늘 실패했다). 묶음을 carryMax(7MB) 아래 조각으로 나눠 hc exec -i 여러 번에 보내고 받는 쪽이
// .part에 이어 붙인 뒤, 마지막 한 번(입력 없음)에 전체 크기·sha256을 대조하고 푼다(ctlRecv). 바퀴 로그(state/hc-fill의 *.log)는 상태가
// 아니라 묶지 않는다 — 이 기계 .moved- 사본에 그대로 남는다

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"herdr-tools/internal/journal"
)

// ctlChunk: 조각 하나 받기 — $1 시각 $2 이 조각 앞 바이트 수. 첫 조각이 .part를 새로 만들고, 그 뒤는 .part 크기가 $2일 때만 이어 붙인다
// (빠진 조각·두 번 보낸 조각이 섞이지 않게). 끝까지 가면 ok
const ctlChunk = `set -u
d="$HOME/.local/share/hc-fill-handoff"; mkdir -p "$d" || exit 1
p="$d/$1.tar.part"
if [ "$2" = 0 ]; then : >"$p" || exit 1; fi
[ "$(wc -c <"$p" | tr -d ' ')" = "$2" ] || { echo "받은 조각 자리가 다르다: $p" >&2; exit 3; }
cat >>"$p" && echo ok`

// ctlChunks: size바이트 묶음의 조각 수(조각마다 carryMax 이하)
func ctlChunks(size int64) int64 { return (size + carryMax - 1) / carryMax }

// ctlSend: 묶음 f(size·sha)를 to에 조각으로 보내고 마지막에 대조·풀기. rels는 받는 기계 ~/.local 아래 자리. 0 됨, 아니면 hc 종료 코드(받는 쪽
// 그 시각 .part만 남는다 — 지우지 않는다)
func ctlSend(to string, f *os.File, size int64, sha, stamp string, rels []string) int {
	for off := int64(0); off < size; off += carryMax {
		n := min(int64(carryMax), size-off)
		a := []string{"exec", "-i", "--timeout", "600", "--on", to, "--", "sh", "-c", ctlChunk, "_", stamp, strconv.FormatInt(off, 10)}
		out, rc := Cmd{Name: "hc", Args: a, In: io.NewSectionReader(f, off, n), Err: errPass}.Run()
		if rc != 0 || lastLine(sub(out)) != "ok" {
			return max(rc, 1)
		}
	}
	a := append([]string{"exec", "--timeout", "600", "--on", to, "--", "sh", "-c", ctlRecv, "_", strconv.FormatInt(size, 10), sha, stamp}, rels...)
	out, rc := Cmd{Name: "hc", Args: a, Err: errPass}.Run()
	if rc != 0 || lastLine(sub(out)) != "ok" {
		return max(rc, 1)
	}
	return 0
}

// ctlSkip: 묶지 않는 파일 — 대기열 기록 폴더의 바퀴 로그(watch.log·gc.log·web.log와 그 회전본). 상태가 아니고 가장 크게 자란다
func ctlSkip(it ctlItem, p string) bool {
	if it.rel != "state/hc-fill" {
		return false
	}
	b := filepath.Base(p)
	return strings.HasSuffix(b, ".log") || strings.Contains(b, ".log.")
}

// ctlReceived: 이 기계가 넘기기로 상태를 받은 적이 있나(받는 쪽이 대조를 마친 묶음 ~/.local/share/hc-fill-handoff/<시각>.tar). 설정 local을
// 바꾸기 전 되돌리기(M14)가 이 기계 상태를 local로 돌려보내도 되는 증거
func ctlReceived() bool {
	ts, _ := filepath.Glob(HOME + "/.local/share/hc-fill-handoff/*.tar")
	return len(ts) > 0
}

// ctlBundleSay: dry-run 줄 — 묶음 크기·조각 수·한 번 한도
func ctlBundleSay(size int64) {
	say("묶음: %d바이트 — 조각 %d개로 보냄(hc exec -i 한 번 한도 %d바이트, 받는 쪽이 이어 붙여 크기·sha256 대조)", size, ctlChunks(size), carryMax)
}

// ctlLateMark: 대기열 잠금(withQ)을 얻은 뒤 넘김 표식이 있나 — 있으면 한 줄 알리고 참. 입구(ctlGate)를 지난 뒤 잠금을 기다리는 동안
// 넘기기가 끝났으면 이 폴더는 표식만 든 빈 자리다 — 새 대기열을 만들지 않는다(재감사 L31)
func ctlLateMark() bool {
	m := ctlMark()
	if m != "" {
		fmt.Fprintf(os.Stderr, "hc-fill: 이 기계는 제어 기계를 넘겼다 — 대기열을 바꾸지 않았다. %s\n", m)
	}
	return m != ""
}

// ctlJot: 넘김 일지 한 줄. 되풀이 셈은 같은 갈래끼리만(Same 시작|결과) — 한 넘김의 「시작」과 「됨」·「실패」를 같은 조치 2번째로
// 세지 않게(재감사 운영 2-아)
func ctlJot(to, same, result, undo, state string) {
	journal.Record(os.Stderr, journal.Entry{Tool: "hc-fill", Action: "control handoff", Target: to, Result: result, Undo: undo, State: state, Same: same})
}

// ctlFailText: 보내기 실패 글 — 조각 도중이면 받는 쪽에 .part만, 마지막 대조·풀기에서 응답만 잃었으면 이미 옮겨졌을 수 있다(L29)
func ctlFailText(to string, rc int, stamp string) string {
	return fmt.Sprintf("hc-fill: %s가 받아 대조하지 못했다(종료 %d) — 이 기계 상태는 그대로다. 그 기계에는 보통 반쯤 온 묶음 ~/.local/share/hc-fill-handoff/%s.tar.part만 있다. "+
		"다만 마지막 대조·풀기의 응답만 잃었으면 그 기계에 이미 옮겨졌을 수 있다(%s.tar가 있으면) — 그 기계에서 hc-fill control status로 보고 다시 넘긴다", to, rc, stamp, stamp)
}
