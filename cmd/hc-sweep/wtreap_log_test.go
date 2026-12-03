package main

// ht-defect-decide(2026-12-03): 거두기 「못 거둠」·「거둘 것(봄)」 줄은 같은 작업 트리·HEAD에 하루 한 번만 hc-sweep.log(이 단계가 찍는 줄)에 —
// 바퀴(5분)마다 찍히면 자가 점검이 R1 「되풀이」로 올려 결함 장부 「결정 필요」가 된다(실물 6시간 36번). 표식은 closed.log 그날 줄.
// 바퀴 요약 한 줄은 바퀴마다 그대로

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestWtReapLogOncePerDay(t *testing.T) {
	f := wtSetup(t)
	D := f.lane("dirty")
	os.WriteFile(D+"/x.txt", []byte("x\n"), 0o644)
	f.old(D)
	n, sums := 0, 0
	for i := 0; i < 5; i++ {
		out := f.reap("watch", "")
		n += strings.Count(out, "작업 트리 못 거둠(봄): "+D)
		sums += strings.Count(out, "작업 트리 거두기: 본 저장소 1")
	}
	if n != 1 || sums != 5 {
		t.Fatalf("다섯 바퀴에 못 거둠 줄 %d번(1번이어야)·요약 %d번(5번이어야)", n, sums)
	}
	// HEAD가 바뀌면 다시 한 번
	j2Git(t, D, "commit", "-q", "--allow-empty", "-m", "more")
	f.old(D)
	n = 0
	for i := 0; i < 3; i++ {
		n += strings.Count(f.reap("watch", ""), "작업 트리 못 거둠(봄): "+D)
	}
	if n != 1 {
		t.Fatalf("HEAD가 바뀐 뒤 못 거둠 줄 %d번(1번이어야)", n)
	}
	// 다음 날(closed.log의 표식이 어제 날짜뿐) — 다시 한 번
	p := tasksDir + "/closed.log"
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	y := time.Now().Add(-24 * time.Hour).Format("2006-01-02")
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(string(b), today(), y)), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := f.reap("watch", ""); strings.Count(out, "작업 트리 못 거둠(봄): "+D) != 1 {
		t.Fatalf("다음 날 첫 바퀴에 못 거둠 줄이 없음:\n%s", out)
	}
}

// 감사 atpgaua 낮음 4: on에서 지우기 직전 그 폴더를 쥔 프로세스가 있어 보류 — 바퀴마다 보류여도 줄은 그날 한 번
func TestWtReapHoldOncePerDay(t *testing.T) {
	f := wtSetup(t)
	W := f.lane("held")
	f.land(W, false)
	base := f.runner("")
	held := func(d time.Duration, env []string, name string, args ...string) result {
		if name == lsofPath() {
			return result{out: "p1\nclaunchd\nfcwd\nn" + W + "\n"}
		}
		return base(d, env, name, args...)
	}
	n := 0
	for i := 0; i < 5; i++ {
		out := strings.Join(wtReap(f.env("on"), held), "\n")
		n += strings.Count(out, "작업 트리 거두기 보류: "+W)
		if !isDir(W) {
			t.Fatalf("쥔 프로세스가 있는데 지움:\n%s", out)
		}
	}
	if n != 1 {
		t.Fatalf("다섯 바퀴에 보류 줄 %d번(1번이어야)", n)
	}
}

// on: 알림 한 번(바퀴마다 다시 안 함), 줄은 그날 한 번 — 다음 날엔 「알림 보냄」 줄로 한 번 다시 보인다(사람이 아직 안 봤을 수 있다)
func TestWtReapOnLogOncePerDay(t *testing.T) {
	f := wtSetup(t)
	D := f.lane("dirty")
	os.WriteFile(D+"/x.txt", []byte("x\n"), 0o644)
	f.old(D)
	n := 0
	for i := 0; i < 5; i++ {
		n += strings.Count(f.reap("on", ""), "작업 트리 못 거둠")
	}
	if n != 1 || len(f.reports) != 1 {
		t.Fatalf("on 다섯 바퀴: 못 거둠 줄 %d번·알림 %d번(둘 다 1이어야)", n, len(f.reports))
	}
	p := tasksDir + "/closed.log"
	b, _ := os.ReadFile(p)
	y := time.Now().Add(-24 * time.Hour).Format("2006-01-02")
	os.WriteFile(p, []byte(strings.ReplaceAll(string(b), today(), y)), 0o644)
	n = 0
	for i := 0; i < 3; i++ {
		n += strings.Count(f.reap("on", ""), "작업 트리 못 거둠(알림 보냄): "+D)
	}
	if n != 1 || len(f.reports) != 1 {
		t.Fatalf("다음 날: 알림 보냄 줄 %d번(1이어야)·알림 %d번(다시 알리면 안 됨)", n, len(f.reports))
	}
}
