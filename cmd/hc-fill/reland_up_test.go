package main

// ht-reland-quiet 나: 자동 다시 맞춤이 받은 충돌 반송 — 넣음 사건의 열쇠는 그 반송 막힘의 열쇠 + :up(한 문이 그 막힘을 풀림으로, 넣음을
// 소식으로 읽는다 — docs/hc-lane/watch.md 「종류별 풀림」). 열쇠 없는 옛 반송은 지금 열쇠(hf:reland:<큐 이름>), 상한·못 넣음은 그대로.

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// rlEvK: rlEv에 12칸 열쇠를 넣은 반송 사건(병합기 fail()이 적는 꼴)
func rlEvK(tm, lane, n, why, to, key string) string {
	return strings.TrimSuffix(rlEv(tm, lane, n, why, to), "\t-") + "\t" + key
}

// relandUpFx: 원격 반송 n들과 가짜 hc-lane(report 인자 한 줄 — $DATA/hcfail이 있으면 종료 1)
func relandUpFx(t *testing.T, ns ...string) {
	t.Helper()
	setData(t)
	git := func(dir string, a ...string) {
		t.Helper()
		c := exec.Command("git", a...)
		c.Dir = dir
		if o, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
	}
	for k, v := range map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_AUTHOR_NAME": "t",
		"GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t"} {
		t.Setenv(k, v)
	}
	o, w := DATA+"/o.git", DATA+"/w"
	git(DATA, "init", "-q", "--bare", "-b", "main", o)
	git(DATA, "init", "-q", "-b", "main", w)
	git(w, "commit", "-q", "--allow-empty", "-m", "base")
	git(w, "remote", "add", "origin", o)
	for _, n := range ns {
		git(w, "push", "-q", "origin", "HEAD:refs/merge-failed/"+n)
	}
	os.WriteFile(DATA+"/hc-lane", []byte("#!/bin/sh\n[ -f "+DATA+"/hcfail ] && exit 1\nprintf '%s|' \"$@\" >>"+DATA+"/reports\necho >>"+DATA+"/reports\n"), 0o755)
	t.Setenv("PATH", DATA+":"+os.Getenv("PATH"))
	confLines = lines("local here\nrepo app here " + w + "\nmerger app box\n")
	LOCAL, MGM, dry, EVBAD, CONN = "here", " box", false, false, []string{"box"}
	MQP, MQS, MQBAD = "", nil, ""
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"), 0o644)
}

const rlConflict = "착지 실패(종료 3, 충돌 a.go)"

// 열쇠 있는 반송 → 넣음 사건 열쇠 = 그 열쇠 + :up, 장부에 열쇠, 같은 바퀴 두 번 → 사건 한 번. 알림이 처음 실패해도 다음 바퀴가 같은 열쇠로
func TestRelandUpKey(t *testing.T) {
	relandUpFx(t, "100-l-a")
	EV = []string{rlEvK("2026-11-22T00:01:00Z", "l-a", "100-l-a", rlConflict, "t9", "hc-merger-fail:100-l-a")}
	os.WriteFile(DATA+"/hcfail", nil, 0o644)
	relandTick()
	if qrow("l-a-reland") == nil {
		t.Fatalf("다시 맞춤 줄: %v", qRows())
	}
	os.Remove(DATA + "/hcfail")
	relandTick()
	relandTick()
	rep, _ := readFile(DATA + "/reports")
	if strings.Count(rep, "\n") != 1 || !strings.Contains(rep, "report|중간|-|자동 다시 맞춤 넣음 l-a-reland — l-a") || !strings.Contains(rep, "--key|hc-merger-fail:100-l-a:up|") {
		t.Fatalf("넣음 사건 한 번 · 반송 열쇠 + :up: %q", rep)
	}
	if rl, _ := readFile(DATA + "/reland.tsv"); !strings.Contains(rl, "\thc-merger-fail:100-l-a:up\n") {
		t.Fatalf("장부 넣음 줄에 열쇠: %q", rl)
	}
}

// 옛 꼴(열쇠 없는 반송 — 옛 판 병합기) → 지금 열쇠 그대로
func TestRelandUpOldBounce(t *testing.T) {
	relandUpFx(t, "100-l-a")
	EV = []string{rlEv("2026-11-22T00:01:00Z", "l-a", "100-l-a", rlConflict, "t9")}
	relandTick()
	if rep, _ := readFile(DATA + "/reports"); !strings.Contains(rep, "--key|hf:reland:100-l-a|") || strings.Contains(rep, ":up") {
		t.Fatalf("옛 꼴은 hf:reland 열쇠: %q", rep)
	}
}

// 상한 넘김 → 열쇠가 있어도 막힘(판단 필요) 그대로, :up 없음
func TestRelandUpOverMax(t *testing.T) {
	relandUpFx(t, "300-l-a-reland")
	confLines = append(confLines, "reland_max 1")
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n100-l-a\tl-a\tl-a\t넣음\tl-a-reland\t2026-11-22T00:01:00Z\n100-l-a\tl-a\tl-a\t알림\t넣음\t2026-11-22T00:01:00Z\n"), 0o644)
	EV = []string{rlEvK("2026-11-22T01:00:00Z", "l-a-reland", "300-l-a-reland", rlConflict, "t9", "hc-merger-fail:300-l-a-reland")}
	relandTick()
	rep, _ := readFile(DATA + "/reports")
	if !strings.Contains(rep, "report|막힘|-|l-a-reland 병합기 rebase 충돌로 또 반송 — 자동 다시 맞춤 1번 넘음") || strings.Contains(rep, ":up") {
		t.Fatalf("상한은 막힘 그대로: %q", rep)
	}
}
