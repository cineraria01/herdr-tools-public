package hcfill_test

// ht-bounce-one-owner C(2026-11-30, 사용자 결정 「주인 하나」): 지은 hc-fill로 — 진짜 git 저장소(원격 bare, HC_REAL_REPO)에 반송 참조 하나,
// 병합기 기계의 충돌 반송 사건 하나. 겹침으로 뒤 레인이 기다리는 동안 원래 실행이 살아 있으면(작업 트리 없음 — 자동 제출 뒤 clean이 지움) 그 실행에
// 맡김 한 줄만, <레인>-reland 줄 0. 원래가 다시 내고 착지하면 같은 바퀴에 반송 끝·쓰기 소유 풂 → 뒤 레인이 뜬다.

import (
	"strconv"
	"strings"
	"time"
)

func init() { reg(62, "owner", secOwner) }

func secOwner(k *K) {
	T, OR := k.T, k.fOR()
	k.fOfresh("block")
	mkdirs(k.t, OR)
	k.set("HC_REAL_REPO=" + OR)
	git := func(a ...string) {
		k.t.Helper()
		if o, rc := k.exe(T, nil, k.REALGIT, append([]string{"-C", OR, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid"}, a...)...); rc != 0 {
			k.t.Fatalf("git %v: %s", a, o)
		}
	}
	if o, rc := k.exe(T, nil, k.REALGIT, "init", "-qb", "main", "--bare", T+"/origin.git"); rc != 0 {
		k.t.Fatal("git init --bare: " + o)
	}
	git("init", "-qb", "main")
	git("commit", "-qm", "시작", "--allow-empty")
	git("remote", "add", "origin", T+"/origin.git")
	git("push", "-q", "origin", "HEAD:refs/heads/main")
	git("fetch", "-q", "origin")
	git("remote", "set-head", "origin", "main")
	k.confAppend("merger app box-2")

	k.fOadd("o1", "파일: bin/tool")
	k.fOadd("o2", "파일: bin/tool")
	k.run("run")
	k.lj("box-1/o1:claude-code:o1:idle")
	k.run("run")
	k.check("주인 하나 앞: 앞 레인 o1이 떠 있고 뒤 레인 o2는 겹침 대기", k.up("o1") && k.fWait("o2"), read(k.Q)+k.out)

	// 반송: o1의 제출(기본 가지에 없는 커밋)을 병합기가 rebase 충돌로 refs/merge-failed/<n>에
	now := time.Now().UTC()
	n := strconv.FormatInt(now.Unix()+5, 10) + "-o1"
	write(k.t, OR+"/o1.txt", "o1\n")
	git("add", "--", "o1.txt")
	git("commit", "-qm", "o1: 일")
	git("push", "-q", "origin", "HEAD:refs/merge-failed/"+n)
	git("reset", "-q", "--hard", "origin/main")
	ev := func(d time.Duration, mach, term, st, msg string) string {
		return strings.Join([]string{fUTC(now.Add(d)), mach, term, "o1", st, "-", msg, "-", "t9", "-", "-", "-"}, "\t") + "\n"
	}
	write(k.t, T+"/events", ev(10*time.Second, "box-2", "-", "막힘", "병합기: 착지 실패(종료 3, 충돌 bin/tool) — 원본 aaaaaaaa, 기준 bbbbbbbb, 제출 ID box-1-o1, refs/merge-failed/"+n+" 로 옮김(lane/o1 는 그대로), 로그 /s/o1.log"))
	k.run("run")
	rl := k.DATA + "/reland.tsv"
	k.t.Logf("반송 뒤 바퀴 출력:\n%s\n장부:\n%s\n대기열:\n%s\n보낸 글:\n%s", k.out, read(rl), read(k.Q), read(T+"/send.log"))
	k.check("주인 하나: 살아 있는 원래 실행(작업 트리 없음)에 맡김 한 줄, 장부 보냄",
		hasF(rl, n+"\to1\to1\t보냄\tbox-1/o1\t") && strings.Count(read(T+"/send.log"), "send box-1/o1 hc-fill: 이 반송은 네가 고친다") == 1, read(rl)+read(T+"/send.log"))
	k.check("주인 하나: -reland 줄 0, o1 줄은 떠 있는 그대로, o2는 대기", !strings.Contains(read(k.Q), "-reland") && k.up("o1") && k.fWait("o2"), read(k.Q))
	k.run("run")
	k.check("주인 하나: 다음 바퀴에 다시 맡기지 않음", strings.Count(read(T+"/send.log"), "send box-1/o1 ") == 1, read(T+"/send.log"))

	// 원래 실행이 다시 내고 병합기가 착지 → 같은 바퀴에 반송 끝·쓰기 소유 풂 → o2가 뜬다
	appendFile(k.t, T+"/events", ev(time.Minute, "box-1", "box-1/o1", "제출", "box-1-o1-2 → refs/merge-queue/"+strconv.FormatInt(now.Unix()+60, 10)+"-o1")+
		ev(2*time.Minute, "box-2", "-", "착지", "병합기 착지 — 제출 ID box-1-o1-2"))
	k.run("run")
	k.t.Logf("착지 뒤 바퀴 출력:\n%s\n장부:\n%s\n대기열:\n%s", k.out, read(rl), read(k.Q))
	k.check("주인 하나: 착지 → 장부 끝 착지 o1, 같은 바퀴에 o2가 뜸(쓰기 소유 풂), -reland 0",
		hasF(rl, n+"\to1\to1\t끝\t착지 o1\t") && k.up("o2") && !strings.Contains(read(k.Q), "-reland"), read(rl)+read(k.Q)+k.out)
	k.unset("HC_REAL_REPO")
}
