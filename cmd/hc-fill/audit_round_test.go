//go:build !windows

package main

// 감사 한 바퀴가 헛돌지 않게(ht-audit-no-waste, auditcarry.go): 가짜 대기열(레인 w1 · 기계 m · 실행 stRun)에서 auditTick을 바퀴째 돌린다.
// 레인 작업 트리는 진짜 git(저장소 app의 워크트리 <repo>.wt/w1), 가짜 hc-lane의 patch-id는 진짜 git으로 갈래점..커밋 patch-id를 낸다
// (진짜 hc-lane patch-id는 cmd/hc-lane/patchid_test.go가 승인 착지와 같은 값인지 본다)

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

const arLane = `#!/bin/sh
echo "$1 $*" >>"$HC_T_LOG"
case $1 in
-h) if [ -n "$HC_T_OLDLANE" ]; then echo "사용법: hc-lane --name <레인> …" >&2; else echo "사용법: …
       hc-lane patch-id <커밋> <기준 참조>   (…)" >&2; fi; exit 2 ;;
patch-id) [ -z "$HC_T_OLDLANE" ] || exit 2; mb=$(git merge-base "$2" "$3") || exit 75
	p=$(git diff -U0 --binary "$mb" "$2" -- | git patch-id --stable | cut -d ' ' -f 1); echo "${p:--}"; exit 0 ;;
report) exit 0 ;;
esac
exit 9
`

type arT struct {
	*subT
	repo, wt string
	ek       int
}

// arSetup: 레인 w1(쉼) · 차수 a1(상태 st, 판정 v)이 레인 커밋 S1을 봤다 · 감사 틀 · auto_submit 꺼짐
func arSetup(t *testing.T, st, v string) (*arT, string) {
	t.Helper()
	k := &arT{subT: asTSetup(t, "m", "idle", "")}
	oa, oe, om, ow, ok := AUD, EVBAD, AMAX, WAKE, ACKMAX
	t.Cleanup(func() { AUD, EVBAD, AMAX, WAKE, ACKMAX = oa, oe, om, ow, ok })
	AUD, EV, EVBAD, THENMAP, CONN, AMAX, WAKE, ACKMAX = DATA+"/tpl.md", nil, false, nil, nil, 2, 10, 30 // 기본값 그대로
	pcRef = map[string]pcRes{}
	wr(t, AUD, "감사 {audit_id} {lane} {sha} {round}번째 앞 {prev_sha}\n")
	k.repo, k.wt = k.dir+"/app", k.dir+"/app.wt/w1"
	if err := os.Remove(k.wt); err != nil {
		t.Fatal(err)
	}
	stGit(t, k.dir, "init", "-q", "-b", "main", k.repo)
	k.put(k.repo, "base.txt", "하나\n둘\n")
	stGit(t, k.repo, "add", "base.txt")
	stGit(t, k.repo, "commit", "-q", "-m", "처음")
	stGit(t, k.repo, "worktree", "add", "-q", "-b", "w1", k.wt)
	s1 := k.commit("lane.txt", "레인 몫\n")
	wr(t, k.dir+"/hc-lane", arLane)
	t.Setenv("HC_T_OLDLANE", "")
	at := []string{"a1", "w1", "1", stRun, s1, "m", "m/w1", st, "1", v, "0", "0", "-", "-", "0", "hml=1.0.0", "~/.local/share/hc-fill/reports/audit-a1.md"}
	if v == "pass" {
		at[8], at[15] = "0", "hml=0.0.1"
	}
	wr(t, AT, strings.Join(at, "\t")+"\n")
	k.done(s1)
	return k, s1
}

func (k *arT) put(dir, f, s string) {
	k.t.Helper()
	wr(k.t, dir+"/"+f, s)
}

// commit: 레인 작업 트리에 f를 s로 커밋하고 그 sha
func (k *arT) commit(f, s string) string {
	k.t.Helper()
	k.put(k.wt, f, s)
	stGit(k.t, k.wt, "add", f)
	stGit(k.t, k.wt, "commit", "-q", "-m", "레인 "+f)
	return strings.TrimSpace(gitOutT(k.t, k.wt, "rev-parse", "HEAD"))
}

// rebase: 기본 가지가 한 걸음 나아가고 레인이 그 위로 다시 맞춘다(레인 몫 그대로)
func (k *arT) rebase() string {
	k.t.Helper()
	k.ek++
	k.put(k.repo, "other"+strconv.Itoa(k.ek)+".txt", "다른 레인 착지\n")
	stGit(k.t, k.repo, "add", ".")
	stGit(k.t, k.repo, "commit", "-q", "-m", "기준 전진")
	stGit(k.t, k.wt, "rebase", "-q", "main")
	return strings.TrimSpace(gitOutT(k.t, k.wt, "rev-parse", "HEAD"))
}

func gitOutT(t *testing.T, dir string, a ...string) string {
	t.Helper()
	o, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", a, err, o)
	}
	return string(o)
}

// done: 레인 실행이 그 sha로 완료를 적었다(시각은 지금 — 차례대로 1초씩 뒤)
func (k *arT) done(sha string) {
	k.ek++
	EV = append(EV, auTEv(time.Now().Add(time.Duration(k.ek)*time.Second).UTC().Format("2006-01-02T15:04:05Z"), "m/w1", "w1", "완료", sha[:8], "글", stRun))
}

func (k *arT) tick() string {
	k.t.Helper()
	pcDrop(k.repo)
	return captured(k.t, auditTick)
}

// audits: 열린 새 감사(감사 줄을 띄운 차수)
func (k *arT) audits() []Row {
	var o []Row
	for _, r := range readRows(AT) {
		if s := r.F(atState); s == "opening" || s == "queued" {
			o = append(o, r)
		}
	}
	return o
}

func (k *arT) rowOf(sha string) Row {
	for _, r := range readRows(AT) {
		if r.F(atSHA) == sha {
			return r
		}
	}
	return nil
}

// take: 레인이 그 판정을 수거했다(hc-lane verdict가 남기는 표시 「taken<TAB>시각<TAB>실행」)
func (k *arT) take(aid string, at time.Time) {
	wr(k.t, k.vdir+"/"+aid+".ack", "taken\t"+at.UTC().Format("2006-01-02T15:04:05Z")+"\t"+stRun+"\n")
}

func (k *arT) dump() string {
	b, _ := os.ReadFile(AT)
	return string(b) + "\n--- 가짜 hc·hc-lane:\n" + k.logged()
}

// ① 지적(fix) 판정이 레인에 닿기 전에 레인이 다른 것을 고쳐 다시 완료 → 새 감사가 뜨지 않고 앞 판정이 그 새 완료에 이어 써져 먼저 전해진다.
// 레인이 그것을 수거한 뒤의 완료부터 새 차수(2번째), 지적 수는 레인이 본 판정 하나
func TestAuditNoWasteFixBeforeSeen(t *testing.T) {
	k, s1 := arSetup(t, "deliver", "fix")
	s2 := k.commit("review.txt", "사람 리뷰 지적만 고침\n")
	k.done(s2)
	out := k.tick()
	t.Logf("1바퀴(판정 전 새 완료) 출력:\n%s", out)
	c := k.rowOf(s2)
	if len(k.audits()) != 0 || c == nil || c.F(atState) != "deliver" || c.F(atVerdict) != "fix" || c.F(atRound) != "1" || c.F(atFixes) != "1" ||
		flagVal(c.F(atFlags), "carry") != "a1" || arow("a1").F(atState) != "superseded" || !strings.Contains(out, "판정 이어 씀") {
		t.Fatalf("새 감사 없이 a1 판정을 %s에 이어 써야:\n%s", s2[:8], k.dump())
	}
	cid := c.F(atID)
	out = k.tick()
	t.Logf("2바퀴(이어 쓴 판정 전달) 출력:\n%s", out)
	if !strings.Contains(k.logged(), "send m/w1 hc-fill: 감사 판정이 왔다 — 이 작업 트리에서 hc-lane verdict "+cid) ||
		!strings.Contains(k.logged(), "앞 감사 a1 의 판정을 이 커밋에 이어 씀") || len(k.audits()) != 0 {
		t.Fatalf("이어 쓴 판정을 깨워 전해야:\n%s", k.dump())
	}
	if b, _ := os.ReadFile(k.vdir + "/" + cid + ".md"); !strings.Contains(string(b), "sha\t"+s2) || !strings.Contains(string(b), "verdict\tfix") ||
		!strings.Contains(string(b), "report\t~/.local/share/hc-fill/reports/audit-a1.md") {
		t.Fatalf("판정 파일(새 완료 sha·fix·앞 보고서): %s", b)
	}
	at := time.Now().Add(-time.Minute)
	k.take(cid, at)
	k.tick()
	if r := arow(cid); r.F(atState) != "taken" || flagVal(r.F(atFlags), "seen") != strconv.FormatInt(at.Unix(), 10) || flagVal(r.F(atFlags), "tk") == "" {
		t.Fatalf("수거 표시 시각 seen=(레인이 표시를 만든 때)와 tk=: %v", r)
	}
	s3 := k.commit("lane.txt", "레인 몫\n지적 고침\n")
	k.done(s3)
	out = k.tick()
	t.Logf("수거 뒤 고친 완료 출력:\n%s", out)
	if a := k.audits(); len(a) != 1 || a[0].F(atSHA) != s3 || a[0].F(atRound) != "2" || a[0].F(atFixes) != "1" {
		t.Fatalf("판정을 본 뒤의 완료로 2번째 차수(지적 수 1):\n%s", k.dump())
	}
	_ = s1
}

// 판정 전 감사(queued)가 끝나기 전에 레인이 다시 완료 — 판정을 버리지 않고 받아 이어 쓴다
func TestAuditNoWasteQueuedVerdictKept(t *testing.T) {
	k, s1 := arSetup(t, "queued", "-")
	r := arow("a1").Set(atFixes, "0").Set(atFlags, "-")
	wr(t, AT, strings.Join(r, "\t")+"\n")
	wr(t, Q, k.readQ()+strings.Join([]string{"audit-a1", "app", "b", "-", "m", "up", "m", "m/audit-a1", "-", "t", "-", "c/coord", "urgent", "-", "audit=w1", "-", "r2"}, "\t")+"\n")
	TERMS = append(TERMS, Term{M: "m", Addr: "m/audit-a1", Name: "audit-a1", Status: "done"})
	s2 := k.commit("review.txt", "사람 리뷰\n")
	k.done(s2)
	EV = append(EV, auTEv(time.Now().Add(9*time.Second).UTC().Format("2006-01-02T15:04:05Z"), "m/audit-a1", "audit-a1", "판정", s1, "감사 완료 a1 높음 1·중간 0·낮음 0", "-"))
	out := k.tick()
	t.Logf("출력:\n%s", out)
	c := k.rowOf(s2)
	if len(k.audits()) != 0 || !strings.Contains(out, "판정 받음 audit-a1") || c == nil || c.F(atVerdict) != "fix" || c.F(atFixes) != "1" ||
		flagVal(c.F(atFlags), "carry") != "a1" {
		t.Fatalf("판정을 받아 새 완료에 이어 써야(새 감사 없음):\n%s", k.dump())
	}
}

func (k *arT) readQ() string {
	b, _ := os.ReadFile(Q)
	return string(b)
}

// 지적을 수거하기 전에 적은 완료(수거 시각 앞)는 수거 뒤에도 새 차수를 열지 않는다 — 판정을 본 뒤의 완료부터
func TestAuditNoWasteDoneBeforeTake(t *testing.T) {
	k, _ := arSetup(t, "taken", "fix")
	s2 := k.commit("review.txt", "사람 리뷰\n")
	k.done(s2)
	seen := time.Now().Add(time.Hour) // 완료(지금)보다 뒤에 수거 표시
	r := arow("a1").Set(atFlags, "hml=1.0.0,tk=1,seen="+strconv.FormatInt(seen.Unix(), 10))
	wr(t, AT, strings.Join(r, "\t")+"\n")
	out := k.tick()
	if len(k.audits()) != 0 || k.rowOf(s2) != nil {
		t.Fatalf("수거 전 완료로 차수를 열었다:\n%s\n%s", out, k.dump())
	}
	r = arow("a1").Set(atFlags, "hml=1.0.0,tk=1,seen="+strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10))
	wr(t, AT, strings.Join(r, "\t")+"\n")
	out = k.tick()
	if a := k.audits(); len(a) != 1 || a[0].F(atRound) != "2" || a[0].F(atFixes) != "1" {
		t.Fatalf("수거 뒤의 완료(레인 몫이 바뀜)는 새 차수:\n%s\n%s", out, k.dump())
	}
}

// ② 앞 감사와 레인 몫 patch-id가 같은 판(rebase만) → 차수가 안 늘고 앞 판정이 그대로 쓰인다. 수거한 지적·둘 수거 전 통과 모두.
// 같은 출처를 두 번 수거하고도 레인 몫이 그대로면 더 잇지 않고 새 감사(끝없는 이어 쓰기 막음)
func TestAuditNoWasteRebaseSame(t *testing.T) {
	k, _ := arSetup(t, "taken", "fix")
	r := arow("a1").Set(atFlags, "hml=1.0.0,tk="+strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10))
	wr(t, AT, strings.Join(r, "\t")+"\n")
	s2 := k.rebase()
	k.done(s2)
	out := k.tick()
	t.Logf("rebase만 한 완료 출력:\n%s", out)
	c := k.rowOf(s2)
	if len(k.audits()) != 0 || c == nil || c.F(atRound) != "1" || c.F(atFixes) != "1" || c.F(atVerdict) != "fix" || !strings.Contains(out, "레인 몫 같음(patch-id") {
		t.Fatalf("rebase만 한 판은 차수가 안 늘고 앞 지적을 이어 써야:\n%s", k.dump())
	}
	k.tick()
	k.take(c.F(atID), time.Now().Add(-time.Second))
	k.tick()
	s3 := k.rebase()
	k.done(s3)
	out = k.tick()
	t.Logf("같은 출처 두 번 수거 뒤 또 rebase만 출력:\n%s", out)
	if a := k.audits(); len(a) != 1 || a[0].F(atSHA) != s3 || a[0].F(atRound) != "2" || a[0].F(atFixes) != "1" {
		t.Fatalf("두 번 수거하고도 그대로면 새 감사(2번째, 지적 수 1):\n%s", k.dump())
	}

	// 통과 판정을 두기 전에 rebase만 한 완료 → 통과를 이어 써서 전한다(새 감사 없음)
	k2, _ := arSetup(t, "deliver", "pass")
	p2 := k2.rebase()
	k2.done(p2)
	out = k2.tick()
	t.Logf("통과 + rebase만 출력:\n%s", out)
	if c := k2.rowOf(p2); len(k2.audits()) != 0 || c == nil || c.F(atVerdict) != "pass" || c.F(atRound) != "1" || arow("a1").F(atState) != "superseded" {
		t.Fatalf("통과도 레인 몫이 같으면 이어 쓴다:\n%s", k2.dump())
	}
}

// 통과 판정을 두기 전에 레인 몫이 바뀐 완료 → 지금처럼 취소하고 새 감사. 옛 판 hc-lane(patch-id 모름)도 지금처럼(레인을 띄우지 않는다)
func TestAuditNoWastePassChanged(t *testing.T) {
	for _, old := range []bool{false, true} {
		k, _ := arSetup(t, "deliver", "pass")
		if old {
			t.Setenv("HC_T_OLDLANE", "1")
		}
		s2 := k.commit("lane.txt", "레인 몫\n더 고침\n")
		k.done(s2)
		out := k.tick() + k.tick()
		t.Logf("옛 판 %v 출력:\n%s", old, out)
		if a := k.audits(); len(a) != 1 || a[0].F(atSHA) != s2 || arow("a1").F(atState) != "superseded" || a[0].F(atRound) != "2" || a[0].F(atFixes) != "0" {
			t.Fatalf("통과인데 레인 몫이 바뀌면 새 감사:\n%s", k.dump())
		}
		if old && (!strings.Contains(out, "patch-id를 모른다(옛 판)") || strings.Contains(k.logged(), "patch-id patch-id")) {
			t.Fatalf("옛 판은 patch-id를 부르지 않고 까닭을 남긴다:\n%s", k.dump())
		}
	}
}
