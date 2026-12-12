// evfull.go: 원격 사건 파일 통째 읽기의 잘림 막기(2026-12-12 ht-audit-fix-1212 N2 「events 잘림」). hc exec는 출력이 8 MiB를 넘으면 앞부분만
// 주고 종료 0에 표준 오류 「[hc] output cut …」만 남긴다(실측) — 원격 events.tsv는 자르는 곳 없이 자라니, 통째 읽기(hc-lane events --on — hc-fill이
// 바퀴마다)가 그 크기를 넘으면 가장 새 사건이 소리 없이 빠졌다. 원격 글(evrdFill·evrd)은 사건 파일 앞에 머리 「#hc-lane events <바이트> <inode>」를
// 찍고 통째 읽기는 그 바이트만큼만(head -c) 내보내며, 끝날 때 끝 표식(evEnd)을 붙인다 — 끝 표식이 있고 잘림 신호가 없고 받은 사건 부분이 그
// 크기와 꼭 같으면 그대로(호출 한 번, 지금과 같은 비용), 아니면 같은 파일을 evChunk씩 나눠 읽어 조립한다(cmd/hc-history backfill.go remoteReader와
// 같은 꼴 — 조각마다 inode가 같아야 하고 바이트가 꼭 맞아야 한다, 아니면 모름). 끝만 읽는 바퀴(watch·wait — 기계마다 2000줄·줄 1000바이트라
// 상한에 닿지 않는다)가 잘리면 모름. 끝 표식은 받는 쪽(captTo)이 끝 줄바꿈을 다듬어도 바이트 수를 맞추게 한다
package main

import (
	"fmt"
	"strconv"
	"strings"
)

// evChunk: 나눠 읽기 한 조각(바이트) — hc exec 출력 상한(8 MiB)보다 넉넉히 작게. 시험이 줄인다
var evChunk int64 = 4 << 20

// hcCutMark: hc exec가 출력을 잘랐을 때 표준 오류에 남기는 글(실측 「[hc] output cut: kept the first 8 MB of stdout, 1 MB of stderr」)
const hcCutMark = "[hc] output cut"

// evHead: 원격 글이 사건 파일 앞에 찍는 머리 — 「#hc-lane events <바이트> <inode>」(탭 없는 # 줄이라 사건으로 읽히지 않는다)
const evHead = "#hc-lane events "

// evEnd: 원격 글이 어느 길로 끝나든(exit 0 포함) 맨 끝에 찍는 표식 — 없으면 출력이 잘렸다
const evEnd = "\n#hc-lane end"

// evEndSh: 끝 표식을 찍는 sh 머리
const evEndSh = `trap 'printf "\n%s" "#hc-lane end"' EXIT; `

// evHeadSh: 원격 sh 조각 — 사건 파일 f가 있을 때 머리를 찍고 그 크기를 s에(통째 읽기는 head -c "$s")
const evHeadSh = `s=$(($(wc -c <"$f"))); printf '` + evHead + `%s %s\n' "$s" "$(ls -di "$f" | awk '{print $1}')"; `

// evChunkSh: 한 조각 — inode가 다르면(넘기기·통째 다시 쓰기) 종료 3, 아니면 $1 바이트 자리에서 $2 바이트
const evChunkSh = evEndSh + `f=${XDG_STATE_HOME:-$HOME/.local/state}/hc-lane/events.tsv; ` +
	`[ "$(ls -di "$f" 2>/dev/null | awk '{print $1}')" = "$3" ] || { echo "사건 파일이 바뀜" >&2; exit 3; }; tail -c +$(($1 + 1)) "$f" | head -c "$2"`

// evRaw: 원격 sh 한 번의 결과(rexecE 그대로)
type evRaw struct {
	o, se string
	rc    int
}

// done: 끝 표식을 뗀 출력과, 온전한가(종료 0·끝 표식 있음·잘림 신호 없음)
func (r evRaw) done() (string, bool) {
	o, ok := strings.CutSuffix(r.o, evEnd)
	return o, ok && r.rc == 0 && !strings.Contains(r.se, hcCutMark)
}

// evWhole <기계> <첫 읽기> <통째 읽기냐> <나머지>: 머리를 뗀 원래 꼴(사건 + 대기열 부분)을 돌려준다. 통째 읽기가 잘렸으면 나눠 읽어 조립하고,
// 대기열 부분은 rest(그 부분만 다시 — nil이면 없음)로 붙인다. 조립을 못 하거나 끝 읽기가 잘렸으면 오류(부르는 쪽은 모름). 첫 읽기는 종료 0
func evWhole(m string, first evRaw, full bool, rest func() evRaw) (string, error) {
	o, whole := first.done()
	h, body, ok := strings.Cut(o, "\n")
	if !strings.HasPrefix(o, evHead) || !ok {
		if !whole {
			return "", fmt.Errorf("출력 상한에 잘림")
		}
		return o, nil // 사건 파일 없음(머리 없음) — 대기열 부분만이거나 빈 출력
	}
	sz, ino, _ := strings.Cut(strings.TrimPrefix(h, evHead), " ")
	size, err := strconv.ParseInt(sz, 10, 64)
	if err != nil || !digits(ino) {
		return "", fmt.Errorf("사건 파일 머리를 못 읽음: %q", h)
	}
	if !full {
		if !whole {
			return "", fmt.Errorf("출력 상한에 잘림(끝 읽기)")
		}
		return body, nil
	}
	evs, _, _ := strings.Cut(body, "\n"+fillMark+"\n")
	if whole && int64(len(evs)) == size {
		return body, nil
	}
	// 첫 읽기에서 받은 앞부분은 그 inode 파일의 앞 바이트 그대로다(head -c — 잘려도 앞은 맞다) — 그 뒤부터만 나눠 읽는다(감사 1차: 같은 바퀴에
	// 받은 8 MiB를 버리고 처음부터 다시 읽지 않게). 받는 쪽이 끝 줄바꿈을 다듬었으면 그만큼 짧게 보고 다시 읽는다
	start := min(int64(len(evs)), size)
	var b strings.Builder
	b.WriteString(evs[:start])
	for off := start; off < size; off += evChunk {
		n := min(evChunk, size-off)
		p, rc, pe := rexecE(m, "sh", "-c", evChunkSh, "hc-lane", strconv.FormatInt(off, 10), strconv.FormatInt(n, 10), ino)
		if rc != 0 {
			return "", fmt.Errorf("출력 상한에 잘려 나눠 읽다 실패(%d바이트 자리): %s", off, rdWhy(rc, pe))
		}
		q, ok := evRaw{p, pe, rc}.done()
		if !ok || int64(len(q)) != n {
			return "", fmt.Errorf("출력 상한에 잘려 나눠 읽다 %d바이트 자리에서 %d바이트를 바랐는데 %d", off, n, len(q))
		}
		b.WriteString(q)
	}
	if rest != nil {
		r := rest()
		if r.rc != 0 {
			return "", fmt.Errorf("대기열 부분: %s", rdWhy(r.rc, r.se))
		}
		q, ok := r.done()
		if !ok {
			return "", fmt.Errorf("대기열 부분이 출력 상한에 잘림")
		}
		b.WriteString(q)
	}
	return b.String(), nil
}

// evRemoteAll <기계>: 그 기계 사건 파일 통째(evrd 꼴 — 대기열 부분 없음). 잘렸으면 나눠 읽어 조립, 못 하면 오류. 파일이 없으면 빈 글
func evRemoteAll(m string) (string, error) {
	o, rc, se := rexecE(m, "sh", "-c", evrd, "hc-lane", "0")
	if rc != 0 {
		return "", fmt.Errorf("%s", rdWhy(rc, se))
	}
	return evWhole(m, evRaw{o, se, rc}, true, nil)
}
