package holders

import (
	"os"
	"strconv"
	"testing"
)

// J5(2026-12-12 ht-audit-fix-1212): 온전함(이 프로세스 기록)은 경로(n/…) 줄이 있어야 한다 — 이 프로세스의 n 줄이 경로가 아닌 것뿐이면
// (pipe·소켓·[eventpoll] 같은 이름) 열린 경로를 다 못 받은 출력일 수 있어 모름(nil)이다. 쥔 경로가 빈 목록으로 「성공」하면 쓰는 중인 폴더를 지운다.
// 리눅스 실제 `lsof -n -P -w -b -u <uid> -F cfn`에서 부른 프로세스 레코드는 fcwd·frtd·ftxt마다 n/<절대 경로>를 낸다(이 꼴은 받는다)
func TestFix1212swSelfNeedsPath(t *testing.T) {
	me := strconv.Itoa(os.Getpid())
	for name, out := range map[string]string{
		"pipe만":      "p" + me + "\ncgo\nf0\nnpipe\np1\ncx\nfcwd\nn/held\n",
		"cwd가 경로 아님": "p" + me + "\nfcwd\nn[eventpoll]\nf3\nntype=STREAM\np1\nfcwd\nn/held\n",
	} {
		if m := Parse(out); m != nil {
			t.Errorf("%s: 이 프로세스의 경로 줄 없는 출력을 받아들임 %v", name, m)
		}
	}
	// 실제 리눅스 꼴(부른 프로세스 기록에 cwd·rtd·txt 경로와 pipe·소켓이 섞임)은 받는다
	real := "p" + me + "\ncgo\nfcwd\nn/tmp\nfrtd\nn/\nftxt\nn/usr/bin/x\nf0\nn/dev/null\nf1\nnpipe\nf3\nntype=STREAM\nf4\nnanon_inode:[eventpoll]\n" +
		"p77\ncsh\nfcwd\nn/w/x\nf5\nn[pidfd:12]\n"
	if m := Parse(real); m == nil || len(m["/w/x"]) != 1 || len(m["/tmp"]) != 1 {
		t.Fatalf("실제 리눅스 꼴을 못 받음 %v", m)
	}
}
