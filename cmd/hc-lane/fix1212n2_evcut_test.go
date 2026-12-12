package main

// ht-audit-fix-1212 N2 「events 잘림」: 원격 사건을 통째 읽을 때(hc-lane events --on — hc-fill이 바퀴마다, clean의 옛 주차 판정) hc exec 출력이
// 상한(실측 8 MiB, 넘으면 앞부분만·종료 0·표준 오류 「[hc] output cut …」)에 잘리면 가장 새 사건이 소리 없이 빠졌다. 지금: 원격 글이 사건 파일의
// 크기·inode를 머리로 찍고 그 크기만큼 내보낸다 — 받은 바이트가 크기와 같고 잘림 신호가 없을 때만 그대로(호출 한 번), 아니면 같은 파일을
// evChunk씩 나눠 읽어 조립한다(조각마다 inode 확인 — 바뀌면 모름). 끝만 읽는 바퀴(watch·wait)가 잘리면 모름

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// n2Cut: 기계 w1의 집(home-w1) 사건 파일 n줄 · 가짜 hc exec(HC_FAKE_CAP 바이트 넘으면 자르고 잘림 신호, HC_FAKE_SWAP_AT번째 호출 뒤 파일을 새 inode로)
type n2Cut struct{ d, evf string }

func n2CutSetup(t *testing.T, n int) n2Cut {
	t.Helper()
	d := t.TempDir()
	st := filepath.Join(d, "home-w1", ".local", "state", "hc-lane")
	if err := os.MkdirAll(st, 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "2026-12-12T00:%02d:%02dZ\thost\tt%d\tlane-%03d\t중간\t-\t일 %s\n", i/60, i%60, i, i, strings.Repeat("x", 60))
	}
	evf := filepath.Join(st, "events.tsv")
	n2w(t, evf, b.String())
	n2w(t, filepath.Join(d, "hc"), `#!/bin/sh
D='`+d+`'
[ "$1" = exec ] || exit 1
shift; on=
while [ "$1" != -- ]; do [ "$1" = --on ] && on=$2; shift; done; shift
k=$(($(cat "$D/exec.n" 2>/dev/null || echo 0) + 1)); echo $k >"$D/exec.n"
env -u XDG_STATE_HOME -u HC_FILL_DATA HOME="$D/home-$on" "$@" >"$D/o" 2>"$D/e"; c=$?
if [ "$(($(wc -c <"$D/o")))" -gt "${HC_FAKE_CAP:-99999999}" ]; then head -c "$HC_FAKE_CAP" "$D/o"; echo "[hc] output cut: kept the first 8 MB of stdout, 1 MB of stderr" >&2; else cat "$D/o"; fi
cat "$D/e" >&2
if [ "$k" = "${HC_FAKE_SWAP_AT-}" ]; then f="$D/home-$on/.local/state/hc-lane/events.tsv"; cp "$f" "$f.n"; mv "$f.n" "$f"; fi
exit $c
`)
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	t.Setenv("HC_LANE_MACHINE", "me")
	old := evChunk
	evChunk = 1500
	t.Cleanup(func() { evChunk = old })
	return n2Cut{d: d, evf: evf}
}

func (c n2Cut) calls() int {
	b, _ := os.ReadFile(filepath.Join(c.d, "exec.n"))
	return atoiS(strings.TrimSpace(string(b)))
}

func atoiS(s string) int {
	n := 0
	fmt.Sscanf(s, "%d", &n)
	return n
}

func n2CutEv(c n2Cut) *ev {
	return &ev{ec: "events", ed: filepath.Join(c.d, "local"), ems: []string{"w1"}}
}

func n2Lanes(ls []string) []string {
	var o []string
	for _, l := range ls {
		if f := strings.Split(l, "\t"); len(f) >= 4 {
			o = append(o, f[3])
		} else {
			o = append(o, l)
		}
	}
	return o
}

// 잘림: 고치기 전에는 앞 줄만 오고 「모름」도 없이 끝났다(새 사건 빠짐). 지금은 나눠 읽어 100줄 모두·순서 그대로
func TestFixNTwoEventsCutWhole(t *testing.T) {
	c := n2CutSetup(t, 100)
	t.Setenv("HC_FAKE_CAP", "4000")
	got := n2Lanes(n2CutEv(c).evread(0))
	if len(got) != 100 || got[0] != "lane-001" || got[99] != "lane-100" {
		t.Fatalf("잘린 원격 사건을 조립해 100줄 바람: %d줄 %v…%v", len(got), got[:min(3, len(got))], got[max(0, len(got)-3):])
	}
}

// 감사 1차 보완: 잘린 첫 읽기의 앞부분(그 inode의 앞 바이트)은 버리지 않고 그 뒤부터만 나눠 읽는다 — 호출 1 + ⌈(크기 − 받은 앞)/조각⌉ + 대기열 부분 1
func TestFixNTwoEventsCutReuse(t *testing.T) {
	c := n2CutSetup(t, 100)
	t.Setenv("HC_FAKE_CAP", "4000")
	st, err := os.Stat(c.evf)
	if err != nil {
		t.Fatal(err)
	}
	got := n2Lanes(n2CutEv(c).evread(0))
	rest := st.Size() - (4000 - 40) // 머리 줄(40바이트 안쪽)을 빼고 받은 앞
	most := 2 + int((rest+evChunk-1)/evChunk)
	if len(got) != 100 || got[99] != "lane-100" || c.calls() > most {
		t.Fatalf("앞부분을 다시 읽음: %d줄 · hc exec %d번(바람 %d 이하, 처음부터면 %d)", len(got), c.calls(), most, 2+int((st.Size()+evChunk-1)/evChunk))
	}
}

// 작은 파일은 지금처럼 hc exec 한 번
func TestFixNTwoEventsSmallOnce(t *testing.T) {
	c := n2CutSetup(t, 5)
	e := n2CutEv(c)
	got := n2Lanes(e.evread(0))
	if len(got) != 5 || got[4] != "lane-005" || c.calls() != 1 {
		t.Fatalf("작은 파일: %v · hc exec %d번(바람 1) · 까닭 %q", got, c.calls(), e.rdwhy)
	}
}

// 조각 사이에 파일이 바뀌면(넘기기·통째 다시 쓰기 — inode 다름) 이어 붙이지 않고 모름
func TestFixNTwoEventsCutSwap(t *testing.T) {
	c := n2CutSetup(t, 100)
	t.Setenv("HC_FAKE_CAP", "4000")
	t.Setenv("HC_FAKE_SWAP_AT", "2") // 첫 통째 읽기(1) 뒤 첫 조각(2)을 읽은 다음 파일이 바뀜
	e := n2CutEv(c)
	got := e.evread(0)
	if len(got) != 1 || got[0] != "모름 w1" || e.rdwhy["w1"] == "" {
		t.Fatalf("조각 사이 파일이 바뀌면 「모름 w1」 한 줄 바람: %v (까닭 %q)", n2Lanes(got), e.rdwhy["w1"])
	}
}

// 대기열 기계: 조립한 뒤에도 대기 수·레인 기록 부분(fillPart)이 그대로 온다
func TestFixNTwoEventsCutFill(t *testing.T) {
	c := n2CutSetup(t, 100)
	t.Setenv("HC_FAKE_CAP", "4000")
	h := filepath.Join(c.d, "home-w1")
	if err := os.MkdirAll(filepath.Join(h, ".local/share/hc-fill"), 0o755); err != nil {
		t.Fatal(err)
	}
	n2w(t, filepath.Join(h, ".local/share/hc-fill/queue.tsv"), "a\tb\tc\td\te\twait\n")
	n2w(t, filepath.Join(h, ".local/state/hc-lane/lanes.tsv"), "t7\tlane-q\tta\n")
	e := n2CutEv(c)
	got := n2Lanes(e.evread(0))
	if len(got) != 100 || got[99] != "lane-100" || !e.rwait || len(e.rlanes) != 1 || !strings.HasPrefix(e.rlanes[0], "w1/t7\tlane-q") {
		t.Fatalf("조립 + 대기열 부분: %d줄 rwait %v rlanes %q", len(got), e.rwait, e.rlanes)
	}
}

// 끝만 읽는 바퀴(watch·wait)가 잘리면 앞부분을 사건으로 쓰지 않고 모름
func TestFixNTwoEventsTailCut(t *testing.T) {
	c := n2CutSetup(t, 100)
	t.Setenv("HC_FAKE_CAP", "300")
	e := n2CutEv(c)
	_, win := e.evreadCtx(20, 0)
	if len(win) != 1 || win[0] != "모름 w1" {
		t.Fatalf("끝 읽기가 잘리면 「모름 w1」: %v", n2Lanes(win))
	}
}

// clean의 옛 주차 판정(--on)도 같은 읽기 — 잘린 파일 끝의 주차를 본다
func TestFixNTwoParkedCut(t *testing.T) {
	c := n2CutSetup(t, 100)
	t.Setenv("HC_FAKE_CAP", "4000")
	f, err := os.OpenFile(c.evf, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, "2026-12-12T02:00:00Z\thost\tt1\tlane-p\t주차\tabcdef1234\t주차함\n")
	f.Close()
	oldOn := on
	on = "w1"
	t.Cleanup(func() { on = oldOn })
	if p, k := legacyParkedK("lane-p", "abcdef1234567"); !p || !k {
		t.Fatalf("잘린 원격 사건 끝의 주차를 봐야: parked %v known %v", p, k)
	}
}
