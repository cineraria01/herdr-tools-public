package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"herdr-tools/internal/rest"
)

// ht-smalls-1129b 1: 점검이 제 점검용 세션을 닫기 전에 그 터미널의 끝 보고(완료)를 한 번 적는다 — 한 문이 「끝 보고 뒤 닫힘」으로 조용히
// 넘긴다(cmd/hc-lane probeend_test). 끝 보고를 못 적어도 닫는다(세션을 남기지 않는 쪽). 주소를 못 받아 이름으로 찾아 닫는 길도 같다

type probeCalls struct {
	mu  sync.Mutex
	log []string
	dir string
}

func (c *probeCalls) add(s string) { c.mu.Lock(); c.log = append(c.log, s); c.mu.Unlock() }

func (c *probeCalls) all() string { c.mu.Lock(); defer c.mu.Unlock(); return strings.Join(c.log, "\n") }

// probeFake: 가짜 hc·hc-lane. addr = hc-lane --read가 돌려줄 주소(빈 값이면 주소 없음 — hc ls에는 그 폴더의 점검용 세션 t7), repRC = report 종료
func probeFake(c *probeCalls, addr string, repRC int) runner {
	return func(_ time.Duration, env []string, name string, args ...string) result {
		switch {
		case strings.HasSuffix(name, "hc-lane") && len(args) > 0 && args[0] == "--read":
			c.dir = args[2]
			if addr == "" {
				return result{rc: 5, out: "시작 확인 시간 넘김"}
			}
			return result{out: `{"lane":"` + addr + `","name":"upstream-probe-agent"}` + "\n"}
		case strings.HasSuffix(name, "hc-lane") && len(args) > 0 && args[0] == "report":
			tid := ""
			for _, kv := range env {
				if strings.HasPrefix(kv, "HC_TERMINAL_ID=") {
					tid += kv + ";"
				}
			}
			c.add("report " + strings.Join(args[1:], " ") + " | " + tid)
			return result{rc: repRC}
		case name == "hc" && len(args) > 0 && args[0] == "kill":
			c.add("kill " + args[1])
			return result{}
		case name == "hc" && len(args) > 0 && args[0] == "ls":
			return result{out: `{"machines":[],"terminals":[{"address":"t7","cwd":"` + c.dir + `","name":"upstream-probe-agent","state":"live"}]}`}
		case name == "hc" && len(args) == 2 && args[0] == "server" && args[1] == "status":
			return result{out: `{"version":"0.1.22"}` + "\n"}
		case name == "ps":
			return result{}
		}
		return result{rc: 127}
	}
}

func probeQuick(t *testing.T) {
	d := t.TempDir()
	oS, oP, oT := rest.SessDir, rest.ProjDir, rest.TaskRoot
	rest.SessDir, rest.ProjDir, rest.TaskRoot = d+"/sessions", d+"/projects", d+"/ctmp"
	oW, oK, oA := probeWait, probeTick, probeTotal
	probeWait, probeTick, probeTotal = 150*time.Millisecond, 20*time.Millisecond, time.Second
	t.Cleanup(func() {
		rest.SessDir, rest.ProjDir, rest.TaskRoot = oS, oP, oT
		probeWait, probeTick, probeTotal = oW, oK, oA
	})
	t.Setenv("HERDR_UPSTREAM_FILE", filepath.Join(d, "upstream.json"))
	t.Setenv("HC_TERMINAL_ID", "t1") // 점검을 띄운 터미널 자신 — 끝 보고에 실리면 안 된다
}

const probeEndWant = "report 완료 - 실물 점검용 세션 — 점검이 닫음 --name upstream-probe-agent | HC_TERMINAL_ID="

func TestProbeEndBeforeKill(t *testing.T) {
	probeQuick(t)
	// 시간 넘김 길(세션 파일을 상한 안에 못 봄 — 결과 모름): 그래도 닫기 전에 끝 보고 한 번, 그 세션 주소로
	var c probeCalls
	if rc := probeRun(probeFake(&c, "t9", 0), []string{"--", "agent", "{probe}"}); rc != 3 {
		t.Fatalf("결과 모름 종료 3: %d", rc)
	}
	if got := c.all(); got != probeEndWant+"t9;\nkill t9" {
		t.Fatalf("끝 보고 → 닫기 차례:\n%s", got)
	}
	// 끝 보고를 못 적어도 닫는다
	c = probeCalls{}
	probeRun(probeFake(&c, "t9", 1), []string{"--", "agent", "{probe}"})
	if got := c.all(); !strings.HasSuffix(got, "kill t9") || !strings.HasPrefix(got, "report ") {
		t.Fatalf("끝 보고 실패여도 닫음:\n%s", got)
	}
	// 주소를 못 받아 이 폴더의 그 이름을 찾아 닫는 길도 끝 보고 먼저
	c = probeCalls{}
	probeRun(probeFake(&c, "", 0), []string{"--", "agent", "{probe}"})
	if got := c.all(); got != probeEndWant+"t7;\nkill t7" {
		t.Fatalf("남은 세션 닫기도 끝 보고 먼저:\n%s", got)
	}
	if _, err := os.Stat(c.dir); !os.IsNotExist(err) {
		t.Fatalf("세션을 닫았으면 임시 폴더를 거둔다(옛 판은 부를 때마다 하나씩 남겼다): %v", err)
	}
}

// [42] 점검용 임시 폴더: 세션을 닫았으면 거두고(주소를 받은 길도), 못 닫았으면 남긴다(그 세션의 작업 폴더) — 폴더 믿음 장면 probeReap과 같은 규칙
func TestProbeDirReaped(t *testing.T) {
	probeQuick(t)
	var c probeCalls
	probeRun(probeFake(&c, "t9", 0), []string{"--", "agent", "{probe}"})
	if _, err := os.Stat(c.dir); !os.IsNotExist(err) {
		t.Fatalf("닫은 뒤 임시 폴더가 남음: %v", err)
	}
	c = probeCalls{}
	f := probeFake(&c, "t9", 0)
	noKill := func(d time.Duration, env []string, name string, args ...string) result {
		if name == "hc" && len(args) > 0 && args[0] == "kill" {
			return result{rc: 1}
		}
		return f(d, env, name, args...)
	}
	probeRun(noKill, []string{"--", "agent", "{probe}"})
	if _, err := os.Stat(c.dir); err != nil {
		t.Fatalf("못 닫은 세션의 임시 폴더를 지움: %v", err)
	}
	os.RemoveAll(c.dir)
}

// [42] killFg의 lsof도 holders.Path(PATH에 /usr/sbin이 없는 launchd 문맥에서도 찾는다) — 옛 판은 맨 「lsof」라 그 문맥에서 못 띄웠다
func TestKillFgLsofPath(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "lsof"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	t.Setenv("PATH", d)
	var got string
	p := &prober{r: func(_ time.Duration, _ []string, name string, _ ...string) result { got = name; return result{} }}
	p.killFg("/x/out")
	if got != lsofPath() || got != filepath.Join(d, "lsof") {
		t.Errorf("lsof 이름 %q, 바람 %q", got, lsofPath())
	}
}
