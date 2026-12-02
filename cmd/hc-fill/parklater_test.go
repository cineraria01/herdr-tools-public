package main

// ht-stop-first-gaps 틈 ①: 대기열이 주차·반송된 옛 실행 터미널을 닫으면(parkClose·takeover의 endLater) hc-sweep은 그 폴더를 다시 볼 길이 없어,
// 같은 이름이 다른 기계에서 이어 뜨면 원래 폴더가 hc-lane gc 24시간까지 남았다(12-02 7건 가운데 4건). 닫은 그 자리에서 그 기계에
// `hc-sweep --later <저장소> <레인> <작업 트리>` 한 줄 — 그 기계 쓸기가 다음 바퀴에 끝남·쥔 프로세스 0을 본 뒤 바깥 clean으로 거둔다
// (그 뒤 길은 cmd/hc-sweep TestStopFirstLaterAndNewTree). 같은 작업 트리에 이어 띄우는 다시 쌓기(endClose)는 넘기지 않는다

import (
	"strings"
	"testing"
)

// plSetup: 레인 pk의 터미널 cwd가 <저장소>.wt/pk인 주차 상황 + 부른 인자를 적는 가짜 hc-sweep(PATH 앞 — 로컬 기계 m의 sh)
func plSetup(t *testing.T, report string) *clsT {
	k := pcSetup(t, "done", report, "up", "early")
	wt := DATA + "/repo.wt/pk"
	k.wr("terms.tsv", "m/t1\tpk\t1700000000000\tdone\t"+wt+"\n")
	// 쉼 묻기는 restFake 그대로, 나머지(--later)는 인자를 적는다
	k.wr("hc-sweep", "#!/bin/sh\n[ \"$1\" = --rest ] && exec printf 'REST\\tquiet\\t-\\t-\\tend\\n'\nprintf '%s\\n' \"$*\" >>'"+DATA+"/sweep.log'\n")
	t.Setenv("HOME", DATA) // onm의 PATH="$HOME/.local/bin:$PATH" — 시험 PATH(DATA)가 그대로 남는다
	return k
}

func TestParkCloseHandsFolderToSweep(t *testing.T) {
	k := plSetup(t, "주차")
	parkTick()
	if k.pcKills() != 1 {
		t.Fatalf("주차 터미널을 닫아야\n%s", k.read("hc.log"))
	}
	if got, want := strings.TrimSpace(k.read("sweep.log")), "--later "+DATA+"/repo pk "+DATA+"/repo.wt/pk"; got != want {
		t.Fatalf("닫은 폴더를 그 기계 hc-sweep 다음 바퀴로 넘기지 않음:\n받음 %q\n바람 %q", got, want)
	}
}

// 반송된 옛 실행(takeover → endLater)도 같고, 닫지 않았으면(마지막 보고가 다름) 넘기지 않는다. 다시 쌓기 길(endClose)은 넘기지 않는다
func TestEndLaterOnlyWhenClosed(t *testing.T) {
	k := plSetup(t, "제출")
	if gone, why := endLater("pk", "m/t1", "m", "제출"); !gone || !strings.Contains(k.read("sweep.log"), "--later ") {
		t.Fatalf("반송된 옛 실행을 닫고 넘겨야: %v %q\n%s", gone, why, k.read("sweep.log"))
	}

	k = plSetup(t, "중간")
	if gone, _ := endLater("pk", "m/t1", "m", "제출"); gone || k.read("sweep.log") != "" {
		t.Fatalf("닫지 않은 터미널의 폴더를 넘김: %v\n%s", gone, k.read("sweep.log"))
	}

	k = plSetup(t, "완료")
	if gone, _ := endClose("pk", "m/t1", "m", "완료"); !gone || k.read("sweep.log") != "" {
		t.Fatalf("같은 작업 트리에 이어 띄울 다시 쌓기 길이 폴더를 넘김: %v\n%s", gone, k.read("sweep.log"))
	}
}
