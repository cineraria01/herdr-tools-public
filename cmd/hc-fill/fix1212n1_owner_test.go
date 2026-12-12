package main

// ht-audit-fix-1212 N1 —
// F1: 원격 주인(<기계>/<ID>)의 거절 지문은 지휘 정보 칸이 늘 「-」라, 에이전트가 있는데 「pid·이름 다름」·「지휘 정보 없음」으로 거절된 지휘는
// 지휘 정보가 그 기계에서 고쳐져도 지문이 안 바뀌어 watch 다시 띄우기가 영영 안 됐다. 이제 원격 주인은 에이전트가 없을 때(셸만 남음 — 지문의
// 에이전트 칸이 재개를 잡는다)만 거절을 기억하고, 에이전트가 있는 거절은 다음 바퀴에 다시 묻는다.
// F2: 지휘가 잠깐 셸만 남은 바퀴에 띄운 레인이 주인 없음(*)으로 굳었다 — 셸만 남음은 같은 실행이라 주인 그대로(있음)다

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/tri"
)

func TestN1RemoteOwnerRefusedRetries(t *testing.T) {
	f := wnlSetup(t)
	t0 := time.Unix(1_800_000_000, 0) // 간격 마디 경계에 걸리지 않는 고정 시각
	old := ownerFPNow
	ownerFPNow = func() time.Time { return t0 }
	t.Cleanup(func() { ownerFPNow = old })
	f.dead("w/t1") // 그 기계 hc-lane이 「지휘 아님」(pid·이름 다름 등)으로 거절
	f.queue([4]string{"x5", "w/t8", "w/t1", ""})
	f.ls([3]string{"w/t1", "coord", "idle"}, [3]string{"w/t8", "x5", "working"})
	if c := f.tick(); strings.Join(c, ",") != "w/t1" {
		t.Fatalf("첫 바퀴 부름 %v", c)
	}
	// 감사 1차 L-1: 같은 거절이 이어지는 동안 바퀴마다 원격으로 묻지 않는다 — 고정 간격(remoteReask)마다 한 번
	if c := f.tick(); len(c) != 0 {
		t.Errorf("간격 안에서는 다시 안 부름(바퀴마다 원격 호출 아님): %v", c)
	}
	f.dead() // 그 기계에서 지휘 정보가 고쳐짐(이 기계에서는 안 보임)
	ownerFPNow = func() time.Time { return t0.Add(remoteReask) }
	if c := f.tick(); strings.Join(c, ",") != "w/t1" {
		t.Errorf("에이전트가 있는 원격 주인의 거절은 간격 뒤 다시 물어야: %v", c)
	}
	// 셸만 남은 원격 주인(상태 없음)의 거절은 기억한다 — 에이전트가 돌아오면(상태 생김) 지문이 바뀌어 다시 묻는다
	f.dead("w/t1")
	f.ls([3]string{"w/t1", "coord", "-"}, [3]string{"w/t8", "x5", "working"})
	f.tick()
	if c := f.tick(); len(c) != 0 {
		t.Errorf("셸만 남은 원격 주인은 지문이 그대로인 동안 다시 안 부름: %v", c)
	}
	f.ls([3]string{"w/t1", "coord", "idle"}, [3]string{"w/t8", "x5", "working"})
	if c := f.tick(); strings.Join(c, ",") != "w/t1" {
		t.Errorf("에이전트가 돌아오면 다시 물어야: %v", c)
	}
}

func TestN1OwnerCheckShellKeepsOwner(t *testing.T) {
	dir := t.TempDir()
	fake := "#!/bin/sh\necho \"hc-lane coord --check: t1 의 에이전트가 끝나 셸만 남음(전경 zsh -l)\" >&2\nexit 1\n"
	if err := os.WriteFile(dir+"/hc-lane", []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	if st, why := ownerCheck("t1"); st != tri.Yes {
		t.Fatalf("셸만 남은 주인 = %v(%s) — 같은 실행이라 주인 그대로여야(주인 없음 *로 굳지 않게)", st, why)
	}
}
