package main

// ht-lane-stop-first(감사 atpdw11 중간 1): hc kill은 비동기다 — endClose가 kill만 하고 「닫힘」을 돌려주면 같은 바퀴의 같은 이름 띄우기
// (hc-lane leftClean)가 아직 안 끝난 옛 터미널·그 자식에 막혀(clean 종료 75) 다른 기계로 가고, 원래 기계 폴더는 아무도 다시 보지 않았다.
// endClose는 끝남(없음·finished·다른 실행)을 본 뒤에만 「닫힘」, 상한 안에 못 보면 닫힘 아님(띄우지 않음 — 다음 바퀴)

import (
	"strconv"
	"strings"
	"testing"
)

// ecSlowHc: kill 뒤 hc get이 n번 더 live로 답하다 finished가 되는 대역(n < 0이면 끝나지 않음). 부른 get 수는 $d/gets
func (k *clsT) ecSlowHc(n int) {
	k.wr("hc", `#!/bin/sh
d='`+DATA+`'
printf '%s\n' "$*" >>"$d/hc.log"
live='{"address":"m/t1","name":"pk","created_ms":1700000000000,"state":"live","cwd":"`+k.wt+`","status":{"app":"claude-code","state":"idle"}}'
case "$1" in
get)
  if [ -e "$d/killed" ]; then
    echo x >>"$d/gets"; c=$(wc -l <"$d/gets")
    if [ `+strconv.Itoa(n)+` -lt 0 ] || [ "$c" -le `+strconv.Itoa(n)+` ]; then echo "$live"; exit 0; fi
    echo '{"address":"m/t1","name":"pk","created_ms":1700000000000,"state":"finished","cwd":"`+k.wt+`"}'; exit 0
  fi
  echo "$live";;
kill) : >"$d/killed";;
*) exit 2;;
esac
`)
}

func TestEndCloseWaitsFinished(t *testing.T) {
	saved := killWaitMax
	t.Cleanup(func() { killWaitMax = saved })
	killWaitMax = 3

	k := pcSetup(t, "idle", "제출", "wait", "bounced")
	k.ecSlowHc(2)
	gone, why := endClose("pk", "m/t1", "m", "제출")
	if gets := strings.Count(k.read("gets"), "x"); !gone || gets != 3 {
		t.Fatalf("kill 뒤 두 번 live → 세 번째 finished를 본 뒤 닫힘이어야: %v %q get %d", gone, why, gets)
	}

	k = pcSetup(t, "idle", "제출", "wait", "bounced")
	k.ecSlowHc(-1)
	if gone, why := endClose("pk", "m/t1", "m", "제출"); gone || !strings.Contains(why, "끝남을 못 봄") {
		t.Fatalf("끝나지 않으면 닫힘 아님(같은 바퀴에 띄우지 않음): %v %q", gone, why)
	}
}
