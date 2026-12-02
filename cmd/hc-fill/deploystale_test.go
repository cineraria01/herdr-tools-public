package main

// ht-pid-start-check(보고서 J-11): 배포 보류는 표식의 pid가 표식 넷째 칸의 시작 시각으로 살아 있을 때만 — 번호를 다른 프로세스가 받은
// 낡은 표식이면 배포 밀림 알림을 보류하지 않는다. 이 기계·배포 기계(hc exec 셸) 두 길 모두

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/proc"
)

func TestDeployHoldStaleMark(t *testing.T) {
	for _, remote := range []bool{false, true} {
		dir := ""
		if remote {
			dir = dhRemote(t) + "/.local/state/herdr-sync"
		} else {
			dhFx(t)
			dir = HOME + "/.local/state/herdr-sync"
		}
		head := onlandDir() + "/deploy.head" // 착지 유예 밖
		os.WriteFile(head, []byte("x\n"), 0o644)
		os.Chtimes(head, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour))
		st, err := proc.StartTime(os.Getpid())
		if err != nil {
			t.Skip("ps 없음:", err)
		}
		me := itoa(int64(os.Getpid()))
		for _, c := range []struct {
			name, mark string
			hold       bool
		}{
			{"같은 시작 시각", me + "\t1\t배포\t" + st + "\n", true},
			{"옛 꼴 세 칸 — 모름은 보류", me + "\t1\t배포\n", true},
			{"다른 시작 시각 — 낡은 표식", me + "\t1\t배포\tMon Jan  1 00:00:00 2001\n", false},
		} {
			if err := os.WriteFile(dir+"/deploying", []byte(c.mark), 0o644); err != nil {
				t.Fatal(err)
			}
			if h := deployHold(time.Now()); strings.Contains(h, "배포 도는 중") != c.hold {
				t.Errorf("원격 %v %s: %q", remote, c.name, h)
			}
		}
	}
}
