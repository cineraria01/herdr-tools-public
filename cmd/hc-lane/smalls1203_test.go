package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/events"
)

// ht-smalls-1203 ⑤: 「에이전트 판 바뀜」(hc-upstream 중간, 키 …:new)은 소식 — 판단 필요가 아니다(12-02 판단 필요 15건 가운데 10건).
// 실물 점검 실패(막힘)는 그대로 판단 필요. 같은 묶음의 여러 기계 소식은 묶음 글에서 한 줄로(03:12 한 원인으로 넷)
func TestUpstreamNewIsNews(t *testing.T) {
	now := time.Now()
	nw := func(m string) string {
		return gl(now, "-", events.OpsUpstream, "중간", "에이전트 판 바뀜("+m+"): claude-2-1_hc-1 → claude-2-2_hc-1 — 실물 점검을 통과하기 전까지 이 판의 에이전트 터미널은 닫기 보류(쉼 모름, R3는 그대로)",
			"-", "*", "hc-upstream:"+m+":claude-2-2_hc-1:new", "")
	}
	if v := classify(events.Cols(nw("w1"))); v.br != brNews {
		t.Errorf("판 바뀜은 소식: %s", v.name)
	}
	bad := gl(now, "-", events.OpsUpstream, "막힘", "실물 점검 틀림(w1): …", "-", "*", "hc-upstream:w1:claude-2-2_hc-1", "")
	if v := classify(events.Cols(bad)); v.br != brNow {
		t.Errorf("점검 실패는 판단 필요: %s", v.name)
	}
	got := (&ev{}).digestText([]string{nw("w1"), nw("w2"), nw("w3"), nw("w4")})
	if n := strings.Count(got, "에이전트 판 바뀜"); n != 1 || !strings.Contains(got, "에이전트 판 바뀜(w1·w2·w3·w4 — 4대): ") {
		t.Errorf("같은 묶음 넷은 한 줄(%d): %s", n, got)
	}
}

// ht-smalls-1203 ⑨: land 종료 3의 운영 기록 줄 까닭 — 미해결 경로가 있으면 「rebase 충돌」(정상), 없이 멈췄으면 「rebase 멈춤(충돌 아님)」
// (help/land.txt 「충돌이 아닌 중단(훅 등)」 — 12-02 08:45 둘이 같은 「종료 3」으로 남아 자가 점검이 못 갈랐다)
func TestRebaseStopWhy(t *testing.T) {
	d := t.TempDir()
	g := func(a ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, a...)...)
		c.Dir = d
		c.Env = append(os.Environ(), "GIT_EDITOR=true")
		_ = c.Run() // rebase는 멈추며 0이 아닌 값 — 아래에서 상태로 본다
	}
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	if err := os.Chdir(d); err != nil {
		t.Fatal(err)
	}
	put := func(f, s string) {
		if err := os.WriteFile(d+"/"+f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g("init", "-q", "-b", "main")
	put("x", "base\n")
	g("add", "x")
	g("commit", "-qm", "base")
	g("checkout", "-qb", "l")
	put("x", "lane\n")
	g("commit", "-qam", "l")
	g("checkout", "-q", "main")
	put("x", "other\n")
	g("commit", "-qam", "o")
	g("checkout", "-q", "l")
	g("rebase", "-q", "main")
	if w := rebaseStopWhy(); w != "rebase 충돌" {
		t.Fatalf("충돌: %q", w)
	}
	g("rebase", "--abort")
	put("y", "y\n")
	g("add", "y")
	g("commit", "-qm", "y")
	g("rebase", "-q", "-x", "false", "HEAD~1") // 충돌 없이 멈춤(exec 실패 — 훅이 막은 것과 같은 꼴)
	if w := rebaseStopWhy(); w != "rebase 멈춤(충돌 아님)" {
		t.Fatalf("충돌 아님: %q", w)
	}
}

// ht-smalls-1203 ⑦: --peek은 같은 새 줄을 보이되 공용 위치(logs-cursor.tsv — 30분마다 자가 점검 모으기도 쓴다)를 옮기지 않는다
func TestLogsPeekKeepsCursor(t *testing.T) {
	d := logsSetup(t)
	clitestPut(t, d+"/home-me/"+lgEv, "e1\n", 0o644)
	for i := range 2 {
		out, rc := logsRunT(t, "--peek")
		if rc != 0 {
			t.Fatalf("종료 %d:\n%s", rc, out)
		}
		logsEq(t, "peek "+string(rune('1'+i)), logsOf(out, "me"), "me\t"+lgEv+"\te1")
	}
	out, _ := logsRunT(t)
	logsEq(t, "peek 뒤 보통 부름은 그대로 받는다", logsOf(out, "me"), "me\t"+lgEv+"\te1")
}

// ht-smalls-1203 ③: requeue로 다시 낸 반송(돌려보낸 그 제출 ID가 그대로 착지 — 고친 제출은 새 ID)은 레인 몫 「병합기 돌려보냄 겪음」이 아니라
// 「다시 냄(거짓 실패)」으로 따로 센다(12-02 lf-e2e10 — 기준 쪽 시험 흔들림 반송)
func TestStatsRequeuedBounceApart(t *testing.T) {
	d := "2026-11-22"
	at := func(s string) string { return d + "T" + s + ":00Z" }
	a1, b1, b2 := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("e", 40)
	rA, rB := "tA@1795338000000", "tB@1795338000000"
	ev := []string{
		shE(d, "10:00", "w1", "tA", "a", "완료", a1, "일 끝", rA, "-", shR1),
		shE(d, "10:10", "w1", "tA", "a", "제출", a1, "제출", rA, "submit:S1", shR1),
		shE(d, "10:00", "w2", "tB", "b", "완료", b1, "일 끝", rB, "-", shR1),
		shE(d, "10:05", "w2", "tB", "b", "제출", b1, "제출", rB, "submit:S2", shR1),
		shE(d, "10:50", "w2", "tB", "b", "완료", b2, "고침", rB, "-", shR1),
		shE(d, "10:55", "w2", "tB", "b", "제출", b2, "제출", rB, "submit:S3", shR1),
	}
	j := func(tm, q, lane, id, sub, t0, res, cand string) string {
		return strings.Join([]string{at(tm), q + "-" + lane, lane, id, "-", at(sub), "1", at(t0), at(tm), res, cand, "병합기 " + res}, tab)
	}
	jr := []string{
		j("10:30", "1795339000", "a", "S1", "10:10", "10:20", "돌려보냄", "-"),
		j("11:00", "1795341000", "a", "S1", "10:10", "10:50", "착지", strings.Repeat("1", 40)), // requeue — 같은 제출 ID, 새 큐 이름
		j("10:30", "1795339000", "b", "S2", "10:05", "10:10", "돌려보냄", "-"),
		j("11:30", "1795339900", "b", "S3", "10:55", "11:00", "착지", strings.Repeat("2", 40)), // 고쳐 다시 제출 — 레인 몫
	}
	got := statsReportOpt(ev, jr, at("00:00"), "2026-11-23T00:00:00Z", stOpt{})
	if want := "병합기 돌려보냄 겪음 1 · 다시 냄(거짓 실패) 1\n"; !strings.Contains(got, want) {
		t.Fatalf("다시 낸 반송은 따로 — %q 없음:\n%s", want, got)
	}
}
