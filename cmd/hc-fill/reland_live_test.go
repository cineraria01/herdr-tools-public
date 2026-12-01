package main

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// rlRepo: 새 DATA에 원격(o.git)과 작업 클론(w), 가짜 hc-lane(report)·hc(send) — 인자를 한 줄로 reports·sends에
func rlRepo(t *testing.T) (string, func(dir string, a ...string)) {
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
	for _, b := range []struct{ name, out string }{{"hc-lane", "reports"}, {"hc", "sends"}} {
		os.WriteFile(DATA+"/"+b.name, []byte("#!/bin/sh\nprintf '%s|' \"$@\" >>"+DATA+"/"+b.out+"\necho >>"+DATA+"/"+b.out+"\n"), 0o755)
	}
	t.Setenv("PATH", DATA+":"+os.Getenv("PATH"))
	confLines = lines("local here\nrepo app here " + w + "\nrepo app far /far/w\nmerger app box\n")
	LOCAL, MGM, dry, EVBAD, CONN = "here", " box", false, false, nil
	MQP, MQS, MQBAD = "", nil, ""
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"), 0o644)
	return w, git
}

// 병합기가 그 레인의 새 제출을 지금 착지 중이면(refs/herdr/landing/<큐> = 큐 SHA) 다시 띄우지도 보내지도 않음(「착지 중」),
// 큐에 서 있기만 해도 새 제출이라 안 함(「다시 냄」). 남은 표식(큐 SHA와 다름)은 착지 중이 아님 — 같은 이름 다시 띄움
func TestRelandLanding(t *testing.T) {
	w, git := bnRepo(t)
	conflict := "착지 실패(종료 3, 충돌 README.md)"
	EV = nil
	for i, l := range []string{"l-land", "l-q", "l-stale"} {
		n := string(rune('1'+i)) + "00-" + l
		rlPush(t, w, git, n)
		bnRow(t, l)
		EV = append(EV, rlEv("2026-11-22T00:0"+string(rune('1'+i))+":00Z", l, n, conflict, "t9"))
	}
	git(w, "push", "-q", "origin", "HEAD:refs/merge-queue/1795317520-l-land", "HEAD:refs/herdr/landing/1795317520-l-land", "HEAD:refs/merge-queue/1795317530-l-q")
	git(w, "commit", "-q", "--allow-empty", "-m", "old")
	git(w, "push", "-q", "origin", "HEAD:refs/herdr/landing/1795317540-l-stale")
	git(w, "reset", "-q", "--hard", "origin/main")
	OREC, TERMS = nil, []Term{{"here", "here/t1", "claude", "l-land", "idle", "-"}} // 원래 실행이 살아 있어도 착지 중이면 보내지 않는다
	relandTick()
	if qrow("l-land").F(qState) != "up" || qrow("l-q").F(qState) != "up" || qrow("l-stale").F(qState) != "wait" {
		t.Fatalf("착지 중·큐에 섬은 그대로, 남은 표식은 다시 띄움: %v", qRows())
	}
	noReland(t)
	if s, _ := readFile(DATA + "/sends"); strings.Contains(s, "send|") {
		t.Fatalf("착지 중인 레인에 보냄: %q", s)
	}
	rl, _ := readFile(DATA + "/reland.tsv")
	// 그 레인의 다른 제출이 착지 중이든 큐에 섰든 「다시 냄」(열린 반송 — 그 제출의 착지·뒤 반송이 닫는다, ht-bounce-state. 옛 「착지 중」은 닫힘이라
	// 그 제출이 다시 반송되면 아무도 안 맡았다)
	for _, s := range []string{"100-l-land\tl-land\tl-land\t다시 냄\t-", "200-l-q\tl-q\tl-q\t다시 냄\t-", "300-l-stale\tl-stale\tl-stale\t다시 띄움"} {
		if !strings.Contains(rl, s) {
			t.Errorf("기록에 %q 없음:\n%s", s, rl)
		}
	}
}

// 장면 1·2·5(주인 하나 — 살아 있음은 실행으로): 원래 실행이 살아 있으면 작업 트리가 있든(l-live) 자동 제출 뒤 clean이 지웠든(l-nowt) 그 터미널에
// 맡김 한 줄(새 줄·다시 띄움 없음), 닫힘(l-gone)은 같은 이름 다시 띄움, 기계 연결 안 됨(l-far, 모름)은 받아 적기만 하고(옴) 맡기지도 띄우지도
// 않는다(모름은 전이하지 않는다 — 감사 atpcen3 중간 1 같은 꼴, 옛 판은 다시 띄웠다). 같은 반송은 두 번 보내지 않는다.
// reland_wait분 뒤: 다시 낸 실행(l-back)은 다시 냄으로 끝, 쉬는 실행(l-live)은 같은 이름 다시 띄움(옛 실행은 띄우기의 takeover가 받는다),
// 일하는 실행(l-nowt)은 새 실행 없이 기다림 + 주인 지휘에 한 줄(한 번). 모든 장면에서 고치는 실행 0~1
func TestRelandLiveLane(t *testing.T) {
	w, git := bnRepo(t)
	lanes := []string{"l-live", "l-gone", "l-far", "l-nowt", "l-back"}
	for i, l := range lanes {
		rlPush(t, w, git, string(rune('1'+i))+"00-"+l)
		bnRow(t, l)
	}
	for _, l := range []string{"l-live", "l-back", "l-gone"} { // l-gone은 작업 트리만 남고 터미널이 없다
		if err := os.MkdirAll(w+".wt/"+l, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	OREC = []Row{
		{"l-live", "app", "here", "here/t1", "2026-11-22T00:00:00Z", "-", ",-,", "-"},
		{"l-gone", "app", "here", "here/t2", "2026-11-22T00:00:00Z", "-", ",-,", "-"},
		{"l-far", "app", "far", "far/t3", "2026-11-22T00:00:00Z", "-", ",-,", "-"},
		{"l-back", "app", "here", "here/t5", "2026-11-22T00:00:00Z", "-", ",-,", "-"},
	}
	TERMS = []Term{ // l-nowt는 실행 기록 없이 터미널 표에만(작업 트리 없음 — 자동 제출 뒤 clean이 지웠다)
		{"here", "here/t1", "claude", "l-live", "idle", "-"},
		{"here", "here/t4", "claude", "l-nowt", "idle", "-"},
		{"here", "here/t5", "claude", "l-back", "working", "-"},
	}
	CONN = []string{"box"} // far는 연결 안 됨
	conflict := "착지 실패(종료 3, 충돌 README.md)"
	EV = nil
	for i, l := range lanes {
		EV = append(EV, rlEv("2026-11-22T00:0"+string(rune('1'+i))+":00Z", l, string(rune('1'+i))+"00-"+l, conflict, "t9"))
	}
	tick := func() {
		MQP, MQS, MQBAD = "", nil, ""
		relandTick()
	}
	state := func(n string) string { return qrow(n).F(qState) }
	one := func() {
		t.Helper()
		for i, l := range lanes {
			if k := fixers(t, string(rune('1'+i))+"00-"+l, l); k > 1 {
				t.Fatalf("%s 고치는 실행 %d개", l, k)
			}
		}
		noReland(t)
	}

	tick()
	if state("l-gone") != "wait" {
		t.Errorf("닫힘은 같은 이름 다시 띄움: %v", qRows())
	}
	if b, _ := bnOf(bnNow(), "300-l-far"); b.St != bsCame || state("l-far") != "up" {
		t.Errorf("모름은 옴 그대로(받아 적기만, 줄 그대로): %+v %v", b, qRows())
	}
	if state("l-live") != "up" || state("l-nowt") != "up" || state("l-back") != "up" {
		t.Fatalf("살아 있는 원래 실행은 다시 띄우지 않는다: %v", qRows())
	}
	one()
	sends, _ := readFile(DATA + "/sends")
	if strings.Count(sends, "send|") != 3 || !strings.Contains(sends, "send|here/t1|hc-fill: 이 반송은 네가 고친다(다른 실행은 띄우지 않는다). 작업 트리가 없으면 git worktree add 로 refs/merge-failed/100-l-live 에서 다시 만든다 — 병합기 반송(rebase 충돌 README.md, refs/merge-failed/100-l-live) — origin/main으로 rebase해") ||
		!strings.Contains(sends, "send|here/t4|") || !strings.Contains(sends, "send|here/t5|") {
		t.Fatalf("원래 실행 셋에 맡김: %q", sends)
	}
	rep, _ := readFile(DATA + "/reports")
	if !strings.Contains(rep, "report|중간|-|원래 레인에 보냄 l-live(here/t1) — 병합기 rebase 충돌 반송(refs/merge-failed/100-l-live") ||
		!strings.Contains(rep, "--to|t9|--key|hf:reland:100-l-live:sent|") {
		t.Fatalf("주인 알림: %q", rep)
	}
	rl, _ := readFile(DATA + "/reland.tsv")
	if !strings.Contains(rl, "100-l-live\tl-live\tl-live\t보냄\there/t1\t") || !strings.Contains(rl, "400-l-nowt\tl-nowt\tl-nowt\t보냄\there/t4\t") {
		t.Fatalf("기록 보냄: %q", rl)
	}

	tick() // 같은 반송: 기다리는 동안 다시 보내지도 띄우지도 않는다
	if s2, _ := readFile(DATA + "/sends"); s2 != sends || state("l-live") != "up" {
		t.Fatalf("같은 반송을 두 번 처리: %q %v", s2, qRows())
	}

	// l-back은 보낸 뒤 다시 냄(제출 사건), l-nowt는 아직 일함, l-live는 쉼 — 셋 다 보낸 지 30분 넘음
	EV = append(EV, strings.Join([]string{"2099-01-01T00:00:00Z", "here", "-", "l-back", "제출", "-", "1700-l-back", "-", "t9", "-", "-", "-"}, "\t"))
	TERMS[1].Status = "working"
	// 보냄 줄은 보내기 전 시도 줄과 보낸 뒤 알림글 줄 둘(재감사2 fill/R-215) — 둘 다 옛 시각으로
	rl = regexp.MustCompile(`(\t보냄\there/t[145]\t)[0-9TZ:-]+`).ReplaceAllString(rl, "${1}2026-11-22T00:00:00Z")
	os.WriteFile(DATA+"/reland.tsv", []byte(rl), 0o644)
	rep0, _ := readFile(DATA + "/reports")
	tick()
	if state("l-live") != "wait" || rowMode(qrow("l-live")) != mBounced {
		t.Fatalf("맡긴 실행이 쉼 → 같은 이름 다시 띄움: %v", qRows())
	}
	if state("l-back") != "up" || state("l-nowt") != "up" {
		t.Fatalf("다시 낸·일하는 실행은 다시 띄우지 않는다: %v", qRows())
	}
	one()
	rl, _ = readFile(DATA + "/reland.tsv")
	for _, s := range []string{"500-l-back\tl-back\tl-back\t다시 냄\there/t5\t", "100-l-live\tl-live\tl-live\t다시 띄움\tl-live\t", "400-l-nowt\tl-nowt\tl-nowt\t기다림\there/t4\t"} {
		if !strings.Contains(rl, s) {
			t.Fatalf("기록에 %q 없음:\n%s", s, rl)
		}
	}
	// 맡김 뒤 다시 띄움 알림은 맡김과 다른 키, 기다림은 :wait(같은 키면 hc-lane report --key가 이미 있다고 삼킨다)
	rep, _ = readFile(DATA + "/reports")
	added := strings.TrimPrefix(rep, rep0)
	if !strings.Contains(added, "반송 다시 띄움 l-live — 병합기가 제출을 돌려보냄(refs/merge-failed/100-l-live)") || !strings.Contains(added, "--key|hf:reland:100-l-live|") ||
		!strings.Contains(added, "원래 레인 l-nowt(here/t4)에 맡긴 반송(refs/merge-failed/400-l-nowt)을 30분 넘게 고치는 중 — 새 실행 없이 더 기다린다") ||
		!strings.Contains(added, "--key|hf:reland:400-l-nowt:wait|") || strings.Count(added, "\n") != 2 {
		t.Fatalf("시간 넘김 알림 둘: %q", added)
	}
	// 맡김을 다시 보내지 않는다 — 쉬어 다시 띄운 l-live도 같은 이름이라 거둠 글 없이 띄우기의 takeover가 받는다(감사 atpbccb 낮음 1)
	if s3, _ := readFile(DATA + "/sends"); s3 != sends {
		t.Fatalf("시간 넘김에 보낸 글: %q", strings.TrimPrefix(s3, sends))
	}
	tick() // 기다림 알림은 한 번 · 끝난 반송은 다시 안 봄
	if rep2, _ := readFile(DATA + "/reports"); rep2 != rep || state("l-nowt") != "up" {
		t.Fatalf("기다림을 두 번 알림: %q", strings.TrimPrefix(rep2, rep))
	}
	TERMS[1].Status = "idle" // 기다리던 실행이 쉬면 그때 같은 이름 다시 띄움
	tick()
	if state("l-nowt") != "wait" {
		t.Fatalf("기다리던 실행이 쉼 → 다시 띄움: %v", qRows())
	}
	one()
}

// 원래 실행 터미널이 목록에 있어도 받는 쪽이 셸만 남음(확인된 안 보냄)이면 reland_wait분 기다리지 않고 바로 같은 이름 다시 띄움 — 「보냄」 기록도
// 「결과 모름」 문구도 없다(감사 atp22qf 낮음 2)
func TestRelandLiveShellOnly(t *testing.T) {
	w, git := bnRepo(t)
	os.WriteFile(DATA+"/hc", []byte("#!/bin/sh\nprintf '%s|' \"$@\" >>"+DATA+"/sends\necho >>"+DATA+"/sends\n"+
		`[ "$1" = get ] && printf '{"address":"here/t1","argv":["zsh","-l"],"created_ms":1,"cwd":"/r","foreground":{"argv":["zsh","-l"],"pid":5},"name":"l-sh","pid":5,"state":"live","status":null}\n'`+
		"\nexit 0\n"), 0o755)
	rlPush(t, w, git, "100-l-sh")
	bnRow(t, "l-sh")
	OREC = []Row{{"l-sh", "app", "here", "here/t1", "2026-11-22T00:00:00Z", "-", ",-,", "-"}}
	TERMS = []Term{{"here", "here/t1", "claude", "l-sh", "idle", "-"}}
	EV = []string{rlEv("2026-11-22T00:01:00Z", "l-sh", "100-l-sh", "착지 실패(종료 3, 충돌 README.md)", "t9")}
	relandTick()
	if r := qrow("l-sh"); r.F(qState) != "wait" || rowMode(r) != mBounced {
		t.Fatalf("셸만 남음 → 바로 같은 이름 다시 띄움: %v", qRows())
	}
	noReland(t)
	if s, _ := readFile(DATA + "/sends"); strings.Contains(s, "send|") {
		t.Fatalf("셸만 남은 터미널에 보냄: %q", s)
	}
	if rl, _ := readFile(DATA + "/reland.tsv"); strings.Contains(rl, "\t보냄\t") {
		t.Fatalf("안 보냈는데 보냄 기록: %q", rl)
	}
}

// 이름을 바꿔 낸 제출(<원래>-fix가 HC_LANE=<원래>로): 원래 이름 터미널은 닫혔어도, 반송된 제출 기록(refs/merge-failed-meta)의
// host=·term=이 가리키는 낸 터미널이 살아 있으면 다시 띄우지 않고 그쪽에 맡긴다
func TestRelandRenamedSubmit(t *testing.T) {
	w, git := bnRepo(t)
	rlPush(t, w, git, "100-l-orig")
	git(w, "commit", "-q", "--allow-empty", "-m", "merge-queue lane=l-orig id=x orig=a fork=b base=main host=here term=t7 owner=t9 job=- created_ms=- priority=보통")
	git(w, "push", "-q", "origin", "HEAD:refs/merge-failed-meta/100-l-orig")
	git(w, "reset", "-q", "--hard", "origin/main")
	bnRow(t, "l-orig")
	OREC = []Row{{"l-orig", "app", "here", "here/t2", "2026-11-22T00:00:00Z", "-", ",-,", "-"}} // 원래 레인 터미널은 닫힘
	TERMS = []Term{{"here", "t7", "claude", "l-orig-fix", "idle", "-"}}
	EV = []string{rlEv("2026-11-22T00:01:00Z", "l-orig", "100-l-orig", "착지 실패(종료 3, 충돌 README.md)", "t9")}
	relandTick()
	if qrow("l-orig").F(qState) != "up" {
		t.Fatalf("낸 터미널이 살아 있으면 다시 띄움 없음: %v", qRows())
	}
	noReland(t)
	if s, _ := readFile(DATA + "/sends"); !strings.Contains(s, "send|t7|hc-fill: 이 반송은 네가 고친다") || !strings.Contains(s, "병합기 반송(rebase 충돌 README.md, refs/merge-failed/100-l-orig)") {
		t.Fatalf("낸 터미널에 보냄: %q", s)
	}
	rl, _ := readFile(DATA + "/reland.tsv")
	if !strings.Contains(rl, "100-l-orig\tl-orig\tl-orig\t보냄\tt7\t") {
		t.Fatalf("기록 보냄: %q", rl)
	}
	// 감사 atpb9hq 중간 1: 시간 넘김도 같은 기준으로 맡긴 실행을 찾는다 — 이름이 달라도 일하는 중이면 기다림(같은 이름을 또 띄우지 않음)
	rl = regexp.MustCompile(`(\t보냄\tt7\t)[0-9TZ:-]+`).ReplaceAllString(rl, "${1}2026-11-22T00:00:00Z")
	os.WriteFile(DATA+"/reland.tsv", []byte(rl), 0o644)
	TERMS[0].Status = "working"
	MQP, MQS, MQBAD = "", nil, ""
	relandTick()
	if rl, _ := readFile(DATA + "/reland.tsv"); qrow("l-orig").F(qState) != "up" || !strings.Contains(rl, "100-l-orig\tl-orig\tl-orig\t기다림\tt7\t") || fixers(t, "100-l-orig", "l-orig") > 1 {
		t.Fatalf("이름 바꾼 실행이 일함 → 기다림: %v\n%s", qRows(), rl)
	}
	// 그 실행이 쉬어도 병합기 큐를 못 읽는 바퀴는 다시 띄움을 미루고 거둠 글도 없다(감사 atpbccb 중간 1 — 전 판은 바퀴마다 거둠 글)
	TERMS[0].Status = "idle"
	s0, _ := readFile(DATA + "/sends")
	for i := 0; i < 3; i++ {
		MQP, MQS, MQBAD = ",app", nil, ",app"
		relandTick()
	}
	if s, _ := readFile(DATA + "/sends"); s != s0 || qrow("l-orig").F(qState) != "up" {
		t.Fatalf("큐 못 읽는 바퀴에 거둠·다시 띄움: %q %v", strings.TrimPrefix(s, s0), qRows())
	}
	// 읽히면 같은 이름 다시 띄움 + 그 실행에 거둠 한 줄(이름이 달라 takeover가 닫지 않는다)
	MQP, MQS, MQBAD = "", nil, ""
	relandTick()
	if r := qrow("l-orig"); r.F(qState) != "wait" || rowMode(r) != mBounced {
		t.Fatalf("쉼 → 같은 이름 다시 띄움: %v", qRows())
	}
	if s, _ := readFile(DATA + "/sends"); strings.Count(s, "맡김을 거둔다") != 1 || !strings.Contains(s, "send|t7|hc-fill: l-orig 반송(refs/merge-failed/100-l-orig) 맡김을 거둔다 — 같은 이름 새 실행이 이어 고친다. 다시 내지 마라|") {
		t.Fatalf("거둠 한 줄: %q", s)
	}
}
