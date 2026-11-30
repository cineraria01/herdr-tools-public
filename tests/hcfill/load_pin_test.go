package hcfill_test

import (
	"runtime"
	"testing"
)

// 작업 중 발견해 함께 고침(2026-11-24 contract-subtests): 가짜 hc exec는 명령을 이 기계에서 그대로 돌려, hc-fill의 부하 조각
// (cmd/hc-fill loadSnip — macOS sysctl vm.loadavg)이 실제 부하를 읽었다. 시험을 돌리는 기계의 코어당 부하가 3을 넘으면 「모두 바쁨」으로
// 레인을 안 띄워 f2·g 절 단언이 실패했다(시험 둘을 함께 돌린 기준 실행에서 14개). 틀은 가짜 sysctl(testdata/sysctl)로 부하를 고정한다.
// 리눅스는 조각이 /proc/loadavg를 먼저 읽어(cut) 가짜 sysctl을 지나쳤다 — 가짜 cut(testdata/cut)이 그 길을 같은 값으로 고정한다
// (2026-11-30 ht-linux-verify-b: 바쁜 리눅스 워커에서 relaunch 골든의 부하 칸이 17.7로 깨졌다). 코어 수도 가짜 getconf(testdata/getconf)로
// 10에 고정한다 — 부하를 고정해도 32코어 워커에서 코어당 0.1/32가 「0.00」이라 골든의 「0.01」(10·12코어에서 찍음)과 갈렸다
func TestKitLoadPinned(t *testing.T) {
	k := newK(t)
	cmd, want := `sysctl -n vm.loadavg`, "{ 0.10 0.10 0.10 }"
	if runtime.GOOS == "linux" {
		cmd, want = `cut -d' ' -f1 /proc/loadavg`, "0.10"
	}
	for c, w := range map[string]string{cmd: want, `getconf _NPROCESSORS_ONLN`: "10"} {
		out, rc := k.bash(`hc exec --on box-1 -- sh -c "` + c + `"`)
		if rc != 0 || out != w {
			t.Errorf("틀 안의 부하·코어 수는 고정값이어야(%s): rc=%d %q", c, rc, out)
		}
	}
}
