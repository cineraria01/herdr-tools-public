package main

// ht-pid-start-check(보고서 J-11): 배포 표식은 넷째 칸에 그 프로세스의 시작 시각을 적고, --status는 pid가 그 시작 시각으로 살아 있을 때만
// 「지금 도는 배포」로 본다 — 재부팅 등으로 남은 표식의 번호를 다른 프로세스가 받으면 낡은 표식(없음)

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"herdr-tools/internal/proc"
)

func TestDeployMarkStale(t *testing.T) {
	old := STATE
	STATE = t.TempDir()
	t.Cleanup(func() { STATE, deploying = old, false })
	st, err := proc.StartTime(os.Getpid())
	if err != nil {
		t.Skip("ps 없음:", err)
	}
	deployStart() // 표식 쓰기: 넷째 칸 = 이 프로세스의 시작 시각
	b, err := os.ReadFile(deployMarkFile())
	if err != nil {
		t.Fatal(err)
	}
	if f := strings.Split(strings.TrimSpace(string(b)), "\t"); len(f) != 4 || f[3] != st {
		t.Fatalf("표식 꼴: %q (시작 시각 %q)", b, st)
	}
	if r := running(); !strings.Contains(r, "pid "+strconv.Itoa(os.Getpid())) {
		t.Fatalf("도는 배포여야: %q", r)
	}
	me := strconv.Itoa(os.Getpid())
	for _, c := range []struct{ name, mark, want string }{
		{"다른 시작 시각(번호 재사용)", me + "\t1\t배포\tMon Jan  1 00:00:00 2001\n", ""},
		{"옛 꼴 세 칸 — 모름은 도는 것", me + "\t1\t배포\n", "배포 pid " + me},
		{"pid 죽음", "999999999\t1\t배포\t" + st + "\n", ""},
	} {
		if err := os.WriteFile(deployMarkFile(), []byte(c.mark), 0o644); err != nil {
			t.Fatal(err)
		}
		if r := running(); (c.want == "") != (r == "") || !strings.Contains(r, c.want) {
			t.Errorf("%s: %q, 바람 %q", c.name, r, c.want)
		}
	}
}
