//go:build !windows

package main

// ht-lane-moved(2026-12-01, 같은 꼴 두 번째 — 「일하는 원칙」 4): 「레인이 마지막 보고(막힘이든 완료든) 뒤 움직였나」 판정을 한 함수로.
// 1번째는 막힘 단계(ht-blocked-answered — status_blocked_test.go가 그대로 본다), 2번째는 완료 뒤 멈춤: ht-bounce-state가 완료(e5196d70)
// 뒤 지휘 note 「한 바퀴 더」를 받아 새 커밋 둘을 내고 전체 검증을 배경에서 돌리는데(working) stallTick이 「완료 뒤 멈춤 — 60분째」를 냈다.
// 완료 → 지휘 note(완료 뒤) → 그 뒤 새 커밋·터미널 working이면 알리지 않고, note 뒤 같은 단계 오래(state_stage)분 아무 커밋도 없고 쉬면
// 「지휘 답 뒤 안 움직임」 한 번. note가 없거나 완료 앞 옛 note면 지금 그대로 「완료 뒤 멈춤」

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

type lmT struct {
	t        *testing.T
	n, sha   string
	wt, log  string
	git      string // 진짜 git(가짜 git을 PATH에 두기 전에 찾음)
	now      time.Time
	done     time.Time
	keysFile string
}

// lmFx: 로컬 기계 m의 레인 n이 2시간 전 커밋 있는 완료를 냄(감사 칸 auto, 감사 기록 없음, 기본 브랜치에 없음 — 지금 코드로 「완료 뒤 멈춤」 대상).
// 작업 트리는 진짜 git(커밋 시각을 정해 만든다), 그 밖의 git(fetch·rev-parse·merge-base·ls-remote)은 가짜. 가짜 hc-lane은 인자를 적고,
// 이미 받은 키면 진짜 hc-lane처럼 「이미 있음(키 …)」을 찍는다
func lmFx(t *testing.T, status string) *lmT {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git 없음")
	}
	DATA = t.TempDir()
	Q, AT, LOCAL, dry, EVBAD, CONN = DATA+"/queue.tsv", DATA+"/audit.tsv", "m", false, false, nil
	FETCHED, FETCHBAD, MQP, MQS, MQBAD = "", "", "", nil, ""
	confLines = []string{"done_stall 60", "state_stage 30", "repo app m " + DATA}
	t.Setenv("HOME", DATA) // coord-notes.md 「~/」를 셸이 이 HOME으로 푼다
	s := &lmT{t: t, git: real, n: "ln", sha: "e4e507b4" + strings.Repeat("0", 32), now: time.Now(), wt: DATA + "/wt", log: DATA + "/hc-lane.log", keysFile: DATA + "/keys"}
	s.done = s.now.Add(-2 * time.Hour)
	if err := os.MkdirAll(s.wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(real, "-C", s.wt, "init", "-q", "-b", s.n).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	s.gitCommit(s.done.Add(-10 * time.Minute)) // 완료 앞 커밋
	wx := func(f, body string) {
		if err := os.WriteFile(DATA+"/"+f, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 가짜 git: 작업 트리 log만 진짜로. 큐 ls-remote --exit-code는 맞는 참조 없음 = 종료 2, config --get 값 없음 = 종료 1
	wx("git", "#!/bin/sh\ncase \" $* \" in\n*\" log -1 --format=%ct\"*) exec '"+real+"' \"$@\";;\n"+
		"*\" symbolic-ref \"*) echo origin/main;;\n*\" merge-base \"*) exit 1;;\n*\" ls-remote --exit-code \"*) exit 2;;\n*\" config --get \"*) exit 1;;\nesac\nexit 0\n")
	wx("hc-lane", "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'"+s.log+"'\nk=; p=; for a; do [ \"$p\" = --key ] && k=$a; p=$a; done\n"+
		"[ -n \"$k\" ] && grep -Fxq -- \"$k\" '"+s.keysFile+"' 2>/dev/null && { echo \"$2 막힘: 이미 있음(키 $k)\"; exit 0; }\n"+
		"[ -n \"$k\" ] && printf '%s\\n' \"$k\" >>'"+s.keysFile+"'\nexit 0\n")
	t.Setenv("PATH", DATA+":"+os.Getenv("PATH"))
	restClean(t) // 턴 끝(idle·done)은 쉼(가짜 hc-sweep) — 안에서 일이 도는 꼴은 TestRestDoor*
	wr(t, Q, strings.Join([]string{s.n, "app", "b", "-", "m", "up", "m", "m/" + s.n, "-", "t", "-", "-", "normal", "-", "auto", "-", "r1"}, "\t")+"\n")
	wr(t, DATA+"/try.tsv", s.n+"\tr1\tm\t-\t-\tm/"+s.n+"\t"+s.n+"@1700000000000\n")
	EV = []string{auTEv(s.done.UTC().Format("2006-01-02T15:04:05Z"), "m/"+s.n, s.n, "완료", s.sha, "끝", s.n+"@1700000000000")}
	s.term(status)
	return s
}

func (s *lmT) term(status string) {
	TERMS = []Term{{M: "m", Addr: "m/" + s.n, Name: s.n, Status: status, Cwd: s.wt}}
}

func (s *lmT) gitCommit(at time.Time) {
	s.t.Helper()
	c := exec.Command(s.git, "-C", s.wt, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "c")
	d := strconv.FormatInt(at.Unix(), 10) + " +0000"
	c.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+d, "GIT_AUTHOR_DATE="+d, "PATH=/usr/bin:/bin")
	if out, err := c.CombinedOutput(); err != nil {
		s.t.Fatalf("commit: %v %s", err, out)
	}
}

func (s *lmT) note(at time.Time) {
	p := DATA + "/.local/share/hc-fill/verdicts/" + s.n
	if err := os.MkdirAll(p, 0o755); err != nil {
		s.t.Fatal(err)
	}
	wr(s.t, p+"/coord-notes.md", "## "+at.UTC().Format("2006-01-02T15:04:05Z")+" 지휘\n한 바퀴 더\n\n")
}

// sent: 이번 시험에서 이 레인의 멈춤 쪽 알림(hc-lane report 막힘 … --key hf:<레인>:stall…) 줄
func (s *lmT) sent() []string {
	b, _ := os.ReadFile(s.log)
	var o []string
	for _, l := range lines(string(b)) {
		if strings.Contains(l, "--key hf:"+s.n+":stall") {
			o = append(o, l)
		}
	}
	return o
}

func (s *lmT) clearLog() { _ = os.Remove(s.log) }

// 합격 기준 1·2·3: 완료 → (지휘 note) → 움직임 모양마다 완료 뒤 멈춤 알림
func TestStallLaneMoved(t *testing.T) {
	stall := "ln 완료 뒤 멈춤 — 120분째 감사·착지 없음 (m/ln, 완료 e4e507b4)"
	for _, c := range []struct {
		name   string
		status string
		note   time.Duration // 지금에서 note까지(0 = note 없음)
		commit time.Duration // 지금에서 새 커밋까지(0 = 없음)
		want   string        // 알림 글 머리("" = 알리지 않음)
	}{
		{name: "note 없음 — 지금과 같은 멈춤", status: "idle", want: stall},
		{name: "완료 앞 옛 note — 지금과 같은 멈춤", status: "idle", note: -3 * time.Hour, want: stall},
		{name: "note 뒤 새 커밋 — 쉬어도 알리지 않음", status: "idle", note: -90 * time.Minute, commit: -80 * time.Minute},
		{name: "note 뒤 터미널 working — 커밋 없어도 알리지 않음", status: "working", note: -90 * time.Minute},
		{name: "note 뒤 문턱 안 — 아직 알리지 않음", status: "idle", note: -10 * time.Minute},
		{name: "note 앞 커밋만 — 문턱 뒤 지휘 답 뒤 안 움직임", status: "idle", note: -90 * time.Minute, commit: -100 * time.Minute,
			want: "ln 지휘 답 뒤 안 움직임 — 지휘 지시"},
		{name: "note 뒤 아무 커밋 없음 — 문턱 뒤 지휘 답 뒤 안 움직임", status: "idle", note: -90 * time.Minute,
			want: "ln 지휘 답 뒤 안 움직임 — 지휘 지시"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := lmFx(t, c.status)
			if c.note != 0 {
				s.note(s.now.Add(c.note))
			}
			if c.commit != 0 {
				s.gitCommit(s.now.Add(c.commit))
			}
			stallTick()
			got := s.sent()
			if c.want == "" {
				if len(got) != 0 {
					t.Fatalf("알리지 않아야 — %q", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0], "report 막힘 - "+c.want) {
				t.Fatalf("알림 「%s…」 하나여야 — %q", c.want, got)
			}
			if strings.Contains(c.want, "지휘 답 뒤") && strings.Contains(got[0], "완료 뒤 멈춤") {
				t.Fatalf("지휘 답 뒤 알림에 완료 뒤 멈춤 글 — %q", got[0])
			}
		})
	}
}

// 운영 장면: 같은 바퀴 두 번 — 「지휘 답 뒤 안 움직임」은 같은 키(hc-lane이 한 번만 적는다), 멈춤 키와는 다른 키
func TestStallLaneMovedTwice(t *testing.T) {
	s := lmFx(t, "idle")
	s.note(s.now.Add(-90 * time.Minute))
	stallTick()
	stallTick()
	got := s.sent()
	if len(got) != 2 || got[0] != got[1] {
		t.Fatalf("두 바퀴가 같은 키로 한 번씩 불러야 — %q", got)
	}
	if strings.Contains(got[0], "--key hf:ln:stall:"+s.sha) {
		t.Fatalf("지휘 답 뒤 알림이 완료 뒤 멈춤 키를 씀(이미 알린 멈춤에 묻힌다) — %q", got[0])
	}
	b, _ := os.ReadFile(s.keysFile)
	if n := len(lines(string(b))); n != 1 {
		t.Fatalf("적힌 키 %d개 — 1개여야: %q", n, b)
	}
}

// 운영 장면: 이미 완료 뒤 멈춤을 알린 채(옛 판) 새 판이 처음 돈다 — 지휘가 note로 답했고 레인이 움직이면 아무것도 새로 안 낸다,
// 답 뒤 안 움직이면 멈춤과 다른 키로 「지휘 답 뒤 안 움직임」을 한 번 낸다(옛 멈춤 알림에 묻히지 않는다)
func TestStallLaneMovedAfterOldAlert(t *testing.T) {
	s := lmFx(t, "idle")
	stallTick() // 옛 판처럼 note 없이 멈춤을 알림
	if got := s.sent(); len(got) != 1 || !strings.Contains(got[0], "완료 뒤 멈춤") {
		t.Fatalf("첫 바퀴 멈춤 알림 — %q", got)
	}
	s.clearLog()
	s.note(s.now.Add(-90 * time.Minute))
	s.gitCommit(s.now.Add(-60 * time.Minute))
	stallTick()
	if got := s.sent(); len(got) != 0 {
		t.Fatalf("note 뒤 커밋 — 새로 내지 않아야: %q", got)
	}

	s = lmFx(t, "idle")
	stallTick()
	s.clearLog()
	s.note(s.now.Add(-90 * time.Minute))
	stallTick()
	got := s.sent()
	if len(got) != 1 || !strings.Contains(got[0], "지휘 답 뒤 안 움직임") {
		t.Fatalf("답 뒤 안 움직임 한 번 — %q", got)
	}
	b, _ := os.ReadFile(s.keysFile)
	if n := len(lines(string(b))); n != 2 {
		t.Fatalf("멈춤 키와 답 뒤 키 둘이어야 — %q", b)
	}
}

// 감사 atpclnw 낮음 2: 완료 뒤 멈춤이 장부(자동 다시 맞춤 보냄)·대기열 제출 넘김 깨움(asub) 답도 같은 판정으로 본다 — 답 뒤 커밋이면
// 알리지 않고, 쉬면 「답 뒤 안 움직임 — <답한 쪽>」 한 번. asubok(대기열이 끝냄)의 깨움은 답이 아니라 지금 그대로 멈춤
func TestStallLaneMovedOther(t *testing.T) {
	z := func(s *lmT, d time.Duration) string { return s.now.Add(d).UTC().Format("2006-01-02T15:04:05Z") }
	led := func(s *lmT) {
		wr(t, DATA+"/reland.tsv", "#since\t2026-11-01T00:00:00Z\n"+strings.Join([]string{"1-ln", "ln", "main", "보냄", "m/ln", z(s, -90*time.Minute), "m/t1", "글"}, "\t")+"\n")
	}
	asub := func(fl string) func(*lmT) {
		return func(s *lmT) {
			w := strconv.FormatInt(s.now.Add(-90*time.Minute).Unix(), 10)
			wr(t, AT, strings.Join([]string{"a1", "ln", "1", "-", s.sha, "m", "m/ln", "taken", "0", "pass", "1", "0", w, w, "0", fl, "-"}, "\t")+"\n")
		}
	}
	for _, c := range []struct {
		name   string
		set    func(*lmT)
		commit bool
		want   string
	}{
		{"장부 보냄 뒤 커밋 — 알리지 않음", led, true, ""},
		{"장부 보냄 뒤 쉼 — 답 뒤 안 움직임", led, false, "ln 답 뒤 안 움직임 — 자동 다시 맞춤 보냄"},
		{"제출 넘김 깨움 뒤 커밋 — 알리지 않음", asub("asub"), true, ""},
		{"제출 넘김 깨움 뒤 쉼 — 답 뒤 안 움직임", asub("asub"), false, "ln 답 뒤 안 움직임 — 대기열 제출 넘김"},
		{"대기열이 끝낸 제출의 깨움 — 지금 그대로 멈춤", asub("asub,asubok"), false, "ln 완료 뒤 멈춤 — 90분째"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := lmFx(t, "idle")
			c.set(s)
			if c.commit {
				s.gitCommit(s.now.Add(-80 * time.Minute))
			}
			stallTick()
			got := s.sent()
			if c.want == "" {
				if len(got) != 0 {
					t.Fatalf("알리지 않아야 — %q", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0], "report 막힘 - "+c.want) {
				t.Fatalf("알림 「%s…」 하나여야 — %q", c.want, got)
			}
		})
	}
}

// 감사 atpclnw 중간 1: 병합기 반송 막힘과 같은 분(막힘 초 뒤)에 자동 다시 맞춤이 「보냄」을 적어도 답이다 — 기준은 last.tsv 9칸 사건 초.
// 막힘 초 앞의 같은 분 장부 줄은 답이 아니다
func TestStageBlockedRelandSameMinute(t *testing.T) {
	for _, c := range []struct {
		name string
		d    time.Duration // 막힘 사건 초에서 장부 줄까지
		live string
		want string
		kind string
		esc  bool
	}{
		{"같은 분 뒤 · working", 30 * time.Second, "working", "레인 고치는 중(자동 다시 맞춤 보냄", kWork, false},
		{"같은 분 뒤 · idle", 30 * time.Second, "idle", "막힘(지휘 판단): 자동 다시 맞춤 보냄", kBlocked, false},
		{"막힘 앞 · idle", -5 * time.Second, "idle", "막힘(지휘 판단): 병합기: 착지 실패", kBlocked, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := bsFx(t, "병합기: 착지 실패(종료 3, 충돌 PRD.md)")
			b := s.now.Add(-10 * time.Minute).Truncate(time.Minute).Add(20 * time.Second) // 그 분의 20초
			wr(t, DATA+"/last.tsv", "bl\t막힘\t-\t"+b.Format("15:04")+"\t병합기: 착지 실패(종료 3, 충돌 PRD.md)\t-\tfresh\tr9\t"+strconv.FormatInt(b.Unix(), 10)+"\n")
			wr(t, DATA+"/reland.tsv", "#since\t2026-11-01T00:00:00Z\n"+strings.Join([]string{"1-bl", "bl", "main", "보냄", "t7", b.Add(c.d).UTC().Format("2006-01-02T15:04:05Z"), "m/t1", "글"}, "\t")+"\n")
			s.status = c.live
			s.term()
			if st, k, _ := s.blkSeen(); !strings.HasPrefix(st, c.want) || k != c.kind {
				t.Fatalf("단계 「%s」(%s) — 「%s…」(%s)이어야", st, k, c.want, c.kind)
			}
			if e := s.escalated(); e != c.esc {
				t.Fatalf("lane-escalated %v — %v여야", e, c.esc)
			}
		})
	}
}

// lmStage: bsFx(로컬 레인 bl, 커밋 70분 전)를 자동 감사 줄로 바꿔 60분 전 완료와 그 차수(상태·판정·깃발·마지막 깨움)를 둔다
func lmStage(t *testing.T, state, verdict, flags string, woke time.Time) *bsT {
	t.Helper()
	s := bsFx(t, "-")
	add := s.now.Add(-3 * time.Hour).Format("2006-01-02T15:04")
	wr(t, Q, strings.Join([]string{"bl", "app", "b", "-", "-", "up", "m", "t7", "-", add, "-", "m/t1", "normal", "-", "auto", "-", "r9"}, "\t")+"\n")
	wr(t, DATA+"/last.tsv", "bl\t완료\te4e507b4\t"+s.now.Add(-60*time.Minute).Format("15:04")+"\t끝\t-\tfresh\tr9\n")
	wk := "-"
	if !woke.IsZero() {
		wk = strconv.FormatInt(woke.Unix(), 10)
	}
	wr(t, AT, strings.Join([]string{"a1", "bl", "1", "-", "e4e507b4" + strings.Repeat("0", 32), "m", "t7", state, "0", verdict, "1", "0", "-", wk, "0", flags, "-"}, "\t")+"\n")
	return s
}

// 지휘 추가 장면 ①: 지휘로 넘김(지휘 판단) → 지휘 note(완료 뒤) → 일함(working·note 뒤 커밋)이면 「레인 고치는 중(지휘 답 HH:MM)」, 쉬고
// note 뒤 커밋이 없으면 지휘 판단(답 뒤 안 움직임). 완료 앞 옛 note는 답이 아니다(ht-stage-who-acts — 다음에 움직일 쪽)
func TestStageLaneMovedCoord(t *testing.T) {
	s := lmStage(t, "coord", "-", "-", time.Time{})
	s.want("막힘(지휘 판단): 지휘로 넘김", kBlocked)
	s.note(s.now.Add(-90 * time.Minute))
	s.status = "working"
	s.term()
	s.want("막힘(지휘 판단): 지휘로 넘김", kBlocked)
	at := s.now.Add(-20 * time.Minute)
	s.note(at)
	s.want("레인 고치는 중(지휘 답 "+hm(at)+")", kWork)
	if _, _, a := s.blkSeen(); a == nil || *a/60 != 20 {
		t.Errorf("단계 나이 %v — 답한 뒤 20분이어야", a)
	}
	s.status = "idle"
	s.term()
	s.want("막힘(지휘 판단): 지휘 답 "+hm(at)+" 뒤 레인이 아직 안 움직임 — 지휘로 넘김", kBlocked)
	s.commit(s.now.Add(-5 * time.Minute))
	s.want("레인 고치는 중(지휘 답 "+hm(at)+")", kWork)
}

// 지휘 추가 장면 ②: 감사 통과 → 대기열 제출이 끝나지 못해 레인에 넘기고 깨움(asub·마지막 깨움) → working이면 작업 · 「제출 충돌 풀이」.
// 대기열 제출이 끝난 차수(asubok)의 깨움은 답이 아니다(정리 알림)
func TestStageLaneMovedAsub(t *testing.T) {
	at := time.Now().Add(-10 * time.Minute)
	s := lmStage(t, "taken", "pass", "asub", at)
	s.want("감사 통과 받음", kAudit)
	s.status = "working"
	s.term()
	s.want("레인 고치는 중(제출 충돌 풀이 "+hm(at)+")", kWork)

	s = lmStage(t, "taken", "pass", "asub,asubok", at)
	s.status = "working"
	s.term()
	s.want(asubAud, kAudit)
}
