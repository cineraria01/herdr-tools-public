//go:build !windows

package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fix1212mFakeRest: 풀이 시험의 가짜 hc-sweep — `--rest <터미널>`에 $HCFAKE/rest의 「상태<탭>까닭」(없으면 quiet)으로 REST 한 줄(internal/rest
// Line 꼴). 부른 인자는 hc.log에 「hc-sweep …」
const fix1212mFakeRest = `#!/bin/sh
echo "hc-sweep $*" >>"$HCFAKE/hc.log"
v=quiet; w=-
if [ -f "$HCFAKE/rest" ]; then v=$(cut -f1 "$HCFAKE/rest"); w=$(cut -f2 "$HCFAKE/rest"); fi
printf 'REST\t%s\t-\t%s\tend\n' "$v" "$w"
`

// M1: 쉼(idle) 문턱을 넘겨도 그 터미널 안에서 일이 돌면(rest.Ask busy — 하위 에이전트·배경 셸) 조기 포기(반송)하지 않고 시계를 다시
// 센다. 곧 풀리는 모름(묻기 실패)도 미룬다. 쉼이면 지금처럼 조기 포기
func TestFix1212mResolveIdleAsksRest(t *testing.T) {
	for _, c := range []struct {
		name, rest string
		giveUp     bool
	}{
		{"안에서 일이 돎", "busy\t하위 에이전트 도는 중", false},
		{"곧 풀리는 모름", "unknown\thc get 실패", false},
		{"쉼", "quiet\t-", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, q := resolveFx(t, "none", "")
			hf := os.Getenv("HCFAKE")
			os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "idle")), 0o666)
			os.WriteFile(hf+"/rest", []byte(c.rest+"\n"), 0o666)
			t.Setenv("HC_LANE_MERGER_RESOLVE_IDLE", "4")
			r.rounds(2)
			idlf := r.rdir(q) + "/idle"
			os.WriteFile(idlf, []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-300, 10)+" 1\n"), 0o666)
			r.rounds(1)
			if n := r.hcCalls("hc-sweep --rest box:t-merge-cx"); n < 1 {
				t.Fatalf("조기 포기 전에 쉼 판정을 물어야: %d", n)
			}
			gone := !fileExists(r.rdir(q)+"/st") && !r.has(q)
			if gone != c.giveUp {
				t.Fatalf("조기 포기 %v 바람 %v (일지)\n%s", gone, c.giveUp, r.journal())
			}
			if c.giveUp {
				return
			}
			f := strings.Fields(readS(idlf))
			if len(f) != 3 || f[2] != "1" {
				t.Fatalf("쉼 기록은 깨움 표시를 지킨 채 남아야: %q", readS(idlf))
			}
			if since, _ := strconv.ParseInt(f[1], 10, 64); time.Now().Unix()-since > 60 {
				t.Fatalf("활동·곧 풀리는 모름이면 쉼 시계를 다시 센다: %q", readS(idlf))
			}
		})
	}
}

// M4: 깨움 hc send가 실패하면 깨웠다고 적지 않는다 — 다음 바퀴에 다시 깨운다
func TestFixMResolveWakeFailRetried(t *testing.T) {
	r, q := resolveFx(t, "none", "")
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "idle")), 0o666)
	t.Setenv("HC_LANE_MERGER_RESOLVE_IDLE", "4")
	r.rounds(2)
	idlf := r.rdir(q) + "/idle"
	os.WriteFile(idlf, []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-150, 10)+" 0\n"), 0o666)
	// send만 실패하는 가짜 hc(그 밖은 그대로)
	os.WriteFile(hf+"/bin/hc", []byte(strings.Replace(fakeHcWatch, "case \"$1\" in\n", "case \"$1\" in\nsend) exit 1 ;;\n", 1)), 0o777)
	r.rounds(1)
	if n := r.hcCalls("send box:t-merge-cx "); n != 1 {
		t.Fatalf("첫 깨우기 시도: %d", n)
	}
	if f := strings.Fields(readS(idlf)); len(f) != 3 || f[2] != "0" || strings.TrimSpace(readS(r.rdir(q)+"/woke")) == "box:t-merge-cx" {
		t.Fatalf("깨우기 실패면 깨움 표시를 적지 않는다: idle %q woke %q", readS(idlf), readS(r.rdir(q)+"/woke"))
	}
	os.WriteFile(hf+"/bin/hc", []byte(fakeHcWatch), 0o777)
	r.rounds(1)
	if n := r.hcCalls("send box:t-merge-cx "); n != 2 {
		t.Fatalf("다음 바퀴에 다시 깨워야: %d", n)
	}
	if f := strings.Fields(readS(idlf)); len(f) != 3 || f[2] != "1" {
		t.Fatalf("깨운 뒤 표시 1: %q", readS(idlf))
	}
}
