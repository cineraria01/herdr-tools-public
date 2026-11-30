//go:build !windows

package main

// 감사 「판정 이어 쓰기」가 감사 없이 착지시키거나 감사를 영영 안 여는 길(ht-audit-carry-safe, 2026-12-01 재감사 — ht-audit-no-waste
// 7915f78의 회귀, 그 앞 판에서는 같은 입력에 새 감사가 떴다). 틀은 audit_round_test.go의 arSetup(가짜 대기열에서 바퀴째 auditTick)

import (
	"os"
	"strings"
	"testing"
	"time"
)

// csAuditRow: 감사 터미널 줄(audit-a1 — 끝남). 감사 중(queued) 차수가 판정을 받는 자리
func csAuditRow(k *arT) {
	wr(k.t, Q, k.readQ()+strings.Join([]string{"audit-a1", "app", "b", "-", "m", "up", "m", "m/audit-a1", "-", "t", "-", "c/coord", "urgent", "-", "audit=w1", "-", "r2"}, "\t")+"\n")
	TERMS = append(TERMS, Term{M: "m", Addr: "m/audit-a1", Name: "audit-a1", Status: "done"})
}

// csVerdict: 감사 a1이 옛 커밋 s1에 판정을 적었다
func csVerdict(s1, msg string) {
	EV = append(EV, auTEv(time.Now().Add(9*time.Second).UTC().Format("2006-01-02T15:04:05Z"), "m/audit-a1", "audit-a1", "판정", s1, msg, "-"))
}

// csLimitRows: 그 실행에서 지적 둘을 이미 수거했다(audit_max 2) — 3번째 차수 a1(상태는 arSetup 그대로, 16칸 fl)
func csLimitRows(t *testing.T, fl string) {
	x1, x2 := strings.Repeat("11", 20), strings.Repeat("22", 20)
	rows := []string{
		strings.Join([]string{"p1", "w1", "1", stRun, x1, "m", "m/w1", "taken", "1", "fix", "1", "0", "-", "-", "0", "hml=1.0.0", "r1"}, "\t"),
		strings.Join([]string{"p2", "w1", "2", stRun, x2, "m", "m/w1", "taken", "2", "fix", "1", "0", "-", "-", "0", "hml=1.0.0", "r2"}, "\t"),
		strings.Join(arow("a1").Set(atRound, "3").Set(atFixes, "2").Set(atFlags, fl), "\t"),
	}
	wr(t, AT, strings.Join(rows, "\n")+"\n")
}

// M7 ① 띄어쓰기만 바꾼 판: patch-id(--stable)는 공백을 지워 같다고 보지만 내용이 다르다 — 통과를 잇지 않고 새 감사(수거 전·수거 뒤 둘 다)
func TestCarrySafeWhitespaceNewAudit(t *testing.T) {
	for _, st := range []string{"deliver", "taken"} {
		k, _ := arSetup(t, st, "pass")
		s2 := k.commit("lane.txt", "레인몫\n")
		k.done(s2)
		out := k.tick() + k.tick()
		t.Logf("%s 통과 + 띄어쓰기만 바꾼 완료:\n%s", st, out)
		if a := k.audits(); len(a) != 1 || a[0].F(atSHA) != s2 || a[0].F(atRound) != "2" || strings.Contains(out, "판정 이어 씀") {
			t.Fatalf("%s: 띄어쓰기만 바꾼 판은 통과를 잇지 않고 새 감사(2번째):\n%s\n%s", st, out, k.dump())
		}
	}
}

// M7 ② 더한 줄을 같은 파일 다른 자리로 옮긴 판(-U0 patch-id는 줄 위치를 지워 같다) → 새 감사
func TestCarrySafeLineMovedNewAudit(t *testing.T) {
	k, _ := arSetup(t, "deliver", "pass")
	a := k.commit("base.txt", "하나\nnewcall()\n둘\n")
	wr(t, AT, strings.Join(arow("a1").Set(atSHA, a), "\t")+"\n")
	k.done(a)
	b := k.commit("base.txt", "하나\n둘\nnewcall()\n")
	k.done(b)
	out := k.tick() + k.tick()
	t.Logf("줄 옮긴 완료:\n%s", out)
	if x := k.audits(); len(x) != 1 || x[0].F(atSHA) != b || strings.Contains(out, "판정 이어 씀") {
		t.Fatalf("줄을 옮긴 판은 통과를 잇지 않고 새 감사:\n%s\n%s", out, k.dump())
	}
	if !strings.Contains(out, "내용(트리)이 다름") {
		t.Fatalf("까닭에 patch-id는 같고 트리가 다르다고 남긴다:\n%s", out)
	}
}

// M7 ③ 기준만 옮긴 rebase(내용 같음) → 지금처럼 차수가 안 늘고 통과가 이어진다(트리 대조도 같음)
func TestCarrySafeRebaseStillCarries(t *testing.T) {
	k, _ := arSetup(t, "deliver", "pass")
	s2 := k.rebase()
	k.done(s2)
	out := k.tick()
	t.Logf("통과 + rebase만:\n%s", out)
	if c := k.rowOf(s2); len(k.audits()) != 0 || c == nil || c.F(atVerdict) != "pass" || c.F(atRound) != "1" || !strings.Contains(out, "트리 같음") {
		t.Fatalf("rebase만 한 판은 통과를 이어 쓴다:\n%s\n%s", out, k.dump())
	}
}

// M5: 이어 쓴 지적을 수거한 레인이 고칠 것이 없어 같은 커밋으로 다시 완료 → 그 커밋은 감사를 받은 적이 없으니 그 sha로 진짜 감사.
// 수거 전에 적은 원래 완료로는 열지 않는다(판정을 본 뒤의 완료만)
func TestCarrySafeCarriedFixSameShaAudited(t *testing.T) {
	k, _ := arSetup(t, "deliver", "fix")
	s2 := k.commit("review.txt", "앞 감사 지적까지 이미 고친 판\n")
	k.done(s2)
	k.tick()
	c := k.rowOf(s2)
	if c == nil || flagVal(c.F(atFlags), "carry") != "a1" {
		t.Fatalf("a1 지적을 %s에 이어 써야:\n%s", s2[:8], k.dump())
	}
	cid := c.F(atID)
	k.tick()
	k.take(cid, time.Now().Add(time.Duration(k.ek+1)*time.Second)) // 수거는 원래 완료 뒤
	k.ek++
	out := k.tick() + k.tick()
	if len(k.audits()) != 0 {
		t.Fatalf("수거 전의 완료로는 새 감사를 열지 않는다:\n%s\n%s", out, k.dump())
	}
	k.done(s2) // 고칠 것이 없어 같은 커밋으로 다시 완료
	out = k.tick()
	t.Logf("같은 커밋 다시 완료:\n%s", out)
	if a := k.audits(); len(a) != 1 || a[0].F(atSHA) != s2 || a[0].F(atRound) != "2" || a[0].F(atFixes) != "1" || flagVal(a[0].F(atFlags), "carry") != "" {
		t.Fatalf("감사받은 적 없는 %s 로 진짜 감사(2번째, 지적 수 1):\n%s\n%s", s2[:8], out, k.dump())
	}
}

// M6: 지적 상한에 닿은 차수의 감사 중에 레인이 새 완료를 적었고, 옛 커밋 판정이 지적으로 왔다 — 레인이 못 본 판정은 상한에 들지 않는다:
// 지휘 알림 없이 새 완료에 이어 쓴다(같은 바퀴에 지휘 알림과 새 감사가 함께 나가지 않는다)
func TestCarrySafeStaleLimitCarries(t *testing.T) {
	k, s1 := arSetup(t, "queued", "-")
	csLimitRows(t, "-")
	csAuditRow(k)
	s2 := k.commit("lane.txt", "레인 몫\n지적 고침\n")
	k.done(s2)
	csVerdict(s1, "감사 완료 a1 높음 1·중간 0·낮음 0")
	out := k.tick()
	t.Logf("상한 차수 + 그 사이 새 완료:\n%s", out)
	c := k.rowOf(s2)
	if strings.Contains(k.logged(), "hf:a1:limit") || strings.Contains(out, "지휘로 넘김") || len(k.audits()) != 0 ||
		c == nil || c.F(atVerdict) != "fix" || flagVal(c.F(atFlags), "carry") != "a1" || arow("a1").F(atState) != "superseded" {
		t.Fatalf("상한을 세지 않고 이어 써야(지휘 알림·새 감사 없음):\n%s\n%s", out, k.dump())
	}
}

// M6 못 읽음 갈래: 판정 줄을 못 읽었는데 레인이 이미 새 완료를 적었다 → 지휘 알림 없이 버리고 새 완료로 새 감사
func TestCarrySafeStaleUnreadableDropped(t *testing.T) {
	k, s1 := arSetup(t, "queued", "-")
	csLimitRows(t, "-")
	csAuditRow(k)
	s2 := k.commit("lane.txt", "레인 몫\n지적 고침\n")
	k.done(s2)
	csVerdict(s1, "감사 완료 a1 이상한 글")
	out := k.tick() + k.tick()
	t.Logf("못 읽은 판정 + 새 완료:\n%s", out)
	if strings.Contains(k.logged(), "hf:a1:unreadable") || arow("a1").F(atState) != "superseded" {
		t.Fatalf("레인이 이미 넘어간 판정 줄 못 읽음은 지휘에 안 보낸다:\n%s\n%s", out, k.dump())
	}
	if a := k.audits(); len(a) != 1 || a[0].F(atSHA) != s2 || a[0].F(atRound) != "4" || a[0].F(atFixes) != "2" {
		t.Fatalf("새 완료로 새 감사(4번째, 지적 수 2):\n%s\n%s", out, k.dump())
	}
}

// M6 앞 그대로: 새 완료가 없으면 상한은 지금처럼 지휘에
func TestCarrySafeLimitStillEscalates(t *testing.T) {
	k, s1 := arSetup(t, "queued", "-")
	csLimitRows(t, "-")
	csAuditRow(k)
	csVerdict(s1, "감사 완료 a1 높음 1·중간 0·낮음 0")
	out := k.tick()
	if !strings.Contains(k.logged(), "hf:a1:limit") || len(k.audits()) != 0 {
		t.Fatalf("새 완료 없는 상한은 지휘에:\n%s\n%s", out, k.dump())
	}
}

// L8: (lows 켬) 감사 중에 레인 몫이 바뀐 새 완료 뒤 온 옛 커밋 통과 — 판정 수·낮음을 적기 전에 버린다(낮음 후속·PR 승인으로 새지 않음)
func TestCarrySafeStalePassNoLows(t *testing.T) {
	k, s1 := arSetup(t, "queued", "-")
	wr(t, AT, strings.Join(arow("a1").Set(atFixes, "0").Set(atFlags, "-"), "\t")+"\n")
	csAuditRow(k)
	confLines = append(confLines, "lows app")
	rep := HOME + "/.local/share/hc-fill/reports"
	if err := os.MkdirAll(rep, 0o755); err != nil {
		t.Fatal(err)
	}
	wr(t, rep+"/audit-a1.md", lowsTRep)
	s2 := k.commit("lane.txt", "레인 몫\n더 고침\n")
	k.done(s2)
	csVerdict(s1, "감사 완료 a1 높음 0·중간 0·낮음 2")
	out := k.tick() + captured(t, lowsTick)
	t.Logf("옛 커밋 통과 + 레인 몫 바뀐 새 완료:\n%s", out)
	if r := arow("a1"); r.F(atState) != "superseded" || flagVal(r.F(atFlags), "lows") != "" || flagVal(r.F(atFlags), "hml") != "" || qrow("w1-lows") != nil {
		t.Fatalf("취소된 통과는 판정 수·낮음을 남기지 않는다(후속 없음):\n%s\n%s", out, k.dump())
	}
	if a := k.audits(); len(a) != 1 || a[0].F(atSHA) != s2 {
		t.Fatalf("새 완료로 새 감사:\n%s", k.dump())
	}
}

// L9: 이어 쓴 차수 ID로는 보고서가 없다 — 사람 리뷰 글이 적는 ID는 출처
func TestCarrySafeHumanReviewNamesSource(t *testing.T) {
	k, _ := arSetup(t, "deliver", "fix")
	s2 := k.commit("review.txt", "사람 리뷰만 고침\n")
	k.done(s2)
	k.tick()
	if c := k.rowOf(s2); c == nil || phAudit("w1") != "a1" {
		t.Fatalf("phAudit는 이어 쓴 차수의 출처(a1)를: %q\n%s", phAudit("w1"), k.dump())
	}
}

// L10: 상한으로 지휘에 넘어간 뒤 rebase만 한 완료 → 새 감사 없이 한 줄(지휘 판단을 기다림). 다음 바퀴에 다시 묻지 않고, 레인 몫이 바뀌면 새 감사
func TestCarrySafeAfterLimitRebaseOnly(t *testing.T) {
	k, _ := arSetup(t, "coord", "-")
	csLimitRows(t, "hml=1.0.0")
	s2 := k.rebase()
	k.done(s2)
	out := k.tick()
	t.Logf("상한 뒤 rebase만:\n%s", out)
	if len(k.audits()) != 0 || !strings.Contains(out, "지휘 판단을 기다린다") {
		t.Fatalf("상한 뒤 rebase만 한 판은 새 감사 없이 한 줄:\n%s\n%s", out, k.dump())
	}
	n := strings.Count(k.logged(), "patch-id ")
	out = k.tick()
	if len(k.audits()) != 0 || strings.Count(k.logged(), "patch-id ") != n || strings.Contains(out, "지휘 판단을 기다린다") {
		t.Fatalf("다음 바퀴에는 다시 묻지도 찍지도 않는다:\n%s\n%s", out, k.dump())
	}
	s3 := k.commit("lane.txt", "레인 몫\n다시 고침\n")
	k.done(s3)
	out = k.tick()
	if a := k.audits(); len(a) != 1 || a[0].F(atSHA) != s3 || a[0].F(atRound) != "4" || a[0].F(atFixes) != "2" {
		t.Fatalf("레인 몫이 바뀌면 새 감사(4번째, 지적 수 2):\n%s\n%s", out, k.dump())
	}
}

// L13: 이어 쓴 차수(판정 수를 싣지 않음)도 PR의 그 커밋(이어 쓴 새 완료)에 감사 커밋 상태가 오른다 — 출처 판정 수로, 리뷰·댓글은 출처 것 하나
func TestCarrySafePRStatusForCarried(t *testing.T) {
	k := prSetup(t, "pr app")
	k.ev("2026-11-24T01:00:00Z", "here", "w1", "완료", prSHA1, "끝")
	prTick()
	k.verdict("a1", "pass", "0.0.1", "## 보고\n[낮음] 하나\n")
	c := []string{"a2", "w1", "1", "w1@1", prSHA2, "here", "here/w1", "deliver", "0", "pass", "0", "0", "-", "-", "0", "carry=a1", "~/.local/share/hc-fill/reports/audit-a1.md"}
	b, err := os.ReadFile(AT)
	if err != nil {
		t.Fatal(err)
	}
	wr(t, AT, string(b)+strings.Join(c, "\t")+"\n")
	prTick()
	prTick()
	if k.n("statuses/"+prSHA2) != 1 || k.n("statuses/"+prSHA1) != 1 || k.n("pr comment 7") != 1 || !strings.Contains(k.logged(), "앞 감사 a1 이어 씀") {
		t.Fatalf("이어 쓴 차수는 그 커밋에 상태 하나(출처 판정 수), 댓글은 출처 것 하나:\n%s", k.logged())
	}
}

// L12: 선행을 기다려 보류한 통과를 이어 쓰면 보류 표시(held·hw)도 싣는다 — 같은 까닭의 「제출하지 않았다」 알림이 새 ID로 또 가지 않게
func TestCarrySafeHeldCarried(t *testing.T) {
	k, _ := arSetup(t, "deliver", "pass")
	wr(t, AT, strings.Join(arow("a1").Set(atFlags, "hml=0.0.1,held,hw=pred"), "\t")+"\n")
	s2 := k.rebase()
	k.done(s2)
	out := k.tick()
	c := k.rowOf(s2)
	if c == nil || !inlist("held", dash(c.F(atFlags))) || flagVal(c.F(atFlags), "hw") != "pred" || flagVal(c.F(atFlags), "carry") != "a1" {
		t.Fatalf("이어 쓴 통과에 held·hw를 싣는다:\n%s\n%s", out, k.dump())
	}
}
