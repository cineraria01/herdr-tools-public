//go:build !windows

package main

// ht-held-wait-stage(2026-11-29 — 선행이 아직 안 들어가 대기열이 설계대로 감사 통과를 보류한 레인이 「감사 통과 — 수거 기다림」·「같은 단계에
// N분」으로 올라 운영 에이전트가 같은 레인에 두 번 떴다): 보류한 바퀴가 무엇을 기다리는지 차수 16칸 hw=<까닭>에 적고(stands.go aGate),
// 단계 글(anote)과 상태 한 장(Lane.Wait — 대기열이 세워 둔 정상 기다림 한 칸)이 그것을 읽는다. 틀은 stands_test.go(가짜 hc·hc-lane, 진짜 git)
// + 상태 한 장 재료(hc ls·last.tsv)

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// hwSetup: stSetup + 대기 줄 p2(w1의 선행) + w1 완료 100분 전(last.tsv) + hc ls에 쉬는 w1. 가짜 hc는 asTHc에 ls·machine을 더한 것
func hwSetup(t *testing.T, status string) *stT {
	t.Helper()
	s := stSetup(t, status)
	ageOff() // 막힘 100분이 오래 선 것 2단계 열쇠로 바뀌지 않게(ht-wait-age-escalate — 문턱 0이면 지금과 같다)
	s.ev("완료", "abababab")
	q := qrow("w1").Set(qAfter, "p2")
	p2 := []string{"p2", "app", "b2", "-", "-", "wait", "-", "-", "-", "t", "-", "c/coord", "normal", "-", "auto", "-", "r2"}
	wr(t, Q, strings.Join(q, "\t")+"\n"+strings.Join(p2, "\t")+"\n")
	wr(t, s.dir+"/hc", strings.Replace(asTHc, "case $1 in\n", "case $1 in\nls) printf '%s\\n' '{\"terminals\":[{\"address\":\"m/w1\",\"name\":\"w1\",\"state\":\"live\",\"status\":\""+
		status+"\"}]}'; exit 0 ;;\nmachine) echo '{\"machines\":[]}'; exit 0 ;;\n", 1))
	wr(t, DATA+"/last.tsv", "w1\t완료\tabababab\t"+time.Now().Add(-100*time.Minute).Format("15:04")+"\t글\t-\tfresh\tr1\n")
	return s
}

// seen: 상태 한 장의 w1(단계·정상 기다림)과 손댈 것에 lane-long:w1이 있나
func (s *stT) seen() (stage string, w *opsstate.WaitOn, long bool) {
	s.t.Helper()
	now := time.Now()
	for _, l := range stateCollect(now).Lanes {
		if l.Name == "w1" {
			stage, w = l.Stage, l.Wait
		}
	}
	for _, it := range adviseNow(now).Items {
		long = long || it.Key == "lane-long:w1"
	}
	return
}

func (s *stT) hw() string { return flagVal(arow("a1").F(atFlags), "hw") }

// cmdOut: 명령 하나의 표준 출력(exit는 lockExit로 올라온다 — status_done_test.go 꼴)
func (s *stT) cmdOut(f func([]string), args ...string) string {
	s.t.Helper()
	return captured(s.t, func() {
		qHeld = true
		defer func() {
			qHeld = false
			if e, ok := recover().(lockExit); !ok || e.code != 0 {
				s.t.Fatalf("종료 0이어야: %v", e)
			}
		}()
		f(args)
	})
}

const hwPredStage = "감사 통과 — 선행 p2 착지 기다림"

// ① 보류(선행 미착지·선행 줄 대기열에 있음) → 단계 글 「선행 p2 착지 기다림」, 정상 기다림 pred, lane-long 0. 두 번째 실행(같은 바퀴 두 번)도
// 같은 글·같은 지문. 지휘 알림은 0번·held 깃발만(ht-held-pred-quiet — 대기열이 저절로 잇는 기다림을 「막힘」으로 냈다).
// ② 선행이 들어간 다음 바퀴 → 지금처럼 제출, 기다림 풀림
func TestHeldWaitPred(t *testing.T) {
	s := hwSetup(t, "idle")
	s.noSubmit("선행 아직", s.round())
	st, w, long := s.seen()
	if st != hwPredStage || w == nil || w.Kind != opsstate.WaitPred || w.On != "p2" || long || s.hw() != "pred" {
		t.Fatalf("① 보류: %q wait=%+v long=%v hw=%q", st, w, long, s.hw())
	}
	if a := anote("w1"); a != hwPredStage {
		t.Fatalf("① ls 비고: %q", a)
	}
	stOut, adOut := s.cmdOut(statusCmd), s.cmdOut(adviseCmd)
	t.Logf("① 보류 바퀴 뒤\n$ hc-fill status\n%s$ hc-fill advise\n%s", stOut, adOut)
	if !strings.Contains(stOut, hwPredStage) || strings.Contains(adOut, "w1") {
		t.Fatalf("① status·advise 글")
	}
	fp := adviseNow(time.Now()).Fingerprint
	s.noSubmit("두 번째 실행", s.round())
	if st2, _, long2 := s.seen(); st2 != st || long2 || adviseNow(time.Now()).Fingerprint != fp || s.alerts() != 0 || !inlist("held", arow("a1").F(atFlags)) {
		t.Fatalf("두 번째 실행: %q long=%v 알림 %d", st2, long2, s.alerts())
	}
	// 바퀴 순서 반대: 선행이 기본 가지에 들어갔지만 바퀴가 아직 안 읽음 — 그 사이 거짓 lane-long 없음
	stGit(t, s.repo, "commit", "-q", "--allow-empty", "-m", "p2: 선행 일")
	if _, w, long := s.seen(); w == nil || long {
		t.Fatalf("선행 착지를 바퀴가 아직 안 읽음: wait=%+v long=%v", w, long)
	}
	out := s.round()
	if s.submitted() != 1 || s.hw() != "none" {
		t.Fatalf("② 선행이 들어간 바퀴: 제출 %d hw=%q\n%s", s.submitted(), s.hw(), out)
	}
	if st, w, _ := s.seen(); st == hwPredStage || w != nil {
		t.Fatalf("② 풀린 뒤: %q wait=%+v", st, w)
	}
	t.Logf("② 선행 착지 바퀴 뒤\n$ hc-fill status\n%s", s.cmdOut(statusCmd))
}

// ③ 선행이 대기열에서 사라짐(착지 표식 없이 지워짐)·보류 그대로 → 그 바퀴부터 정상 기다림 아님 → 그때부터 센 단계 나이가 문턱을 넘으면
// lane-long(정상 기다림이었던 선행 기다림 구간은 세지 않는다 — ht-stall-after-hold)
func TestHeldWaitPredGone(t *testing.T) {
	s := hwSetup(t, "idle")
	s.round()
	wr(t, Q, strings.Join(qrow("w1"), "\t")+"\n") // hc-fill rm p2
	if _, w, long := s.seen(); w == nil || long {
		t.Fatalf("바퀴 전(지난 바퀴가 본 값): wait=%+v long=%v", w, long)
	}
	if s.alerts() != 0 {
		t.Fatalf("선행 기다림 바퀴에 알림 %d", s.alerts())
	}
	s.noSubmit("선행 사라짐", s.round())
	if s.alerts() != 1 {
		t.Fatalf("③ 정상 기다림에서 선행 사라짐으로 바뀐 바퀴에 지휘 알림 한 번: %d\n%s", s.alerts(), s.logged())
	}
	s.noSubmit("선행 사라짐 두 번째 바퀴", s.round())
	if s.alerts() != 1 {
		t.Fatalf("③ 두 번째 바퀴에 또 알렸다: %d", s.alerts())
	}
	if _, _, long := s.seen(); long || flagVal(arow("a1").F(atFlags), "hwe") == "" {
		t.Fatalf("③ 사라진 바퀴: 정상 기다림 끝(hwe)부터 센다 — long=%v 16칸 %q", long, arow("a1").F(atFlags))
	}
	r := arow("a1")
	wr(t, AT, strings.Join(r.Set(atFlags, flagPut(r.F(atFlags), "hwe", strconv.FormatInt(time.Now().Add(-95*time.Minute).Unix(), 10))), "\t")+"\n")
	st, w, long := s.seen()
	if s.hw() != "gone" || w != nil || !long || st != "감사 통과 — 선행 p2 착지 기다림(선행이 대기열에 없음)" {
		t.Fatalf("③ 선행 사라짐: %q wait=%+v long=%v hw=%q", st, w, long, s.hw())
	}
	t.Logf("③ 선행 사라짐\n$ hc-fill advise\n%s", s.cmdOut(adviseCmd))
}

// ④ 보류 아닌 통과(턴 중이라 판정을 두고 깨웠는데 레인이 안 가져감) → 지금 그대로 「수거 기다림」, 문턱을 넘으면 lane-long
func TestHeldWaitNotHeld(t *testing.T) {
	s := hwSetup(t, "working")
	wr(t, Q, strings.Join(qrow("w1").Set(qAfter, "-"), "\t")+"\n")
	s.round()
	st, w, long := s.seen()
	if st != "감사 통과 — 수거 기다림" || w != nil || !long || s.hw() != "" {
		t.Fatalf("④ 보류 아님: %q wait=%+v long=%v hw=%q", st, w, long, s.hw())
	}
}

// ⑥ 까닭이 주차·막힘(지휘 판단)·사람 리뷰 → 정상 기다림 아님(가리지 않음). 주차·막힘은 사건이 단계 글을 정하고(막힘은 lane-escalated),
// 사람 리뷰는 「사람 리뷰 처리 기다림」으로 문턱을 넘으면 lane-long
func TestHeldWaitHumanReasons(t *testing.T) {
	for _, c := range []struct{ name, ev, hw, stage, kind string }{
		{"주차", "주차", "judge", "주차", "lane-long:w1"},
		{"막힘", "막힘", "judge", "막힘(지휘 판단): 글", "lane-escalated:w1"},
	} {
		s := hwSetup(t, "idle")
		s.ev(c.ev, "abababab")
		wr(t, DATA+"/last.tsv", "w1\t"+c.ev+"\tabababab\t"+time.Now().Add(-100*time.Minute).Format("15:04")+"\t글\t-\tfresh\tr1\n")
		s.noSubmit(c.name, s.round())
		st, w, _ := s.seen()
		keys := map[string]bool{}
		for _, it := range adviseNow(time.Now()).Items {
			keys[it.Key] = true
		}
		if s.hw() != c.hw || w != nil || st != c.stage || !keys[c.kind] {
			t.Errorf("%s: %q wait=%+v hw=%q 항목 %v", c.name, st, w, s.hw(), keys)
		}
	}
	s := hwSetup(t, "idle")
	wr(t, Q, strings.Join(qrow("w1").Set(qAfter, "-"), "\t")+"\n")
	confLines = append(confLines, "pr_human me")
	wr(t, DATA+"/pr.tsv", strings.Join([]string{"w1", "app", "github.com/example-org/proj", "7", "u", "open", "2026-01-01T00:00:00Z", "self", "-"}, "\t")+"\n")
	wr(t, DATA+"/pr-human.tsv", "hand\tgithub.com/example-org/proj#7\tr1\tw1\tsend:m/w1\t2026-11-28T01:30:00Z\t1\n")
	s.ev("완료", strings.Repeat("ab", 20))
	s.noSubmit("사람 리뷰", s.round())
	if st, w, long := s.seen(); s.hw() != "review" || w != nil || !long || st != "감사 통과 — 사람 리뷰 처리 기다림" {
		t.Errorf("사람 리뷰: %q wait=%+v long=%v hw=%q", st, w, long, s.hw())
	}
}

// ⑦ 지휘가 hc-fill edit --after로 선행을 바꾸면 바퀴를 기다리지 않고 새 선행 이름(지금 값). 모르는 바퀴(선행 판정 못 함)는 지난 값 그대로
func TestHeldWaitAfterEdited(t *testing.T) {
	s := hwSetup(t, "idle")
	s.round()
	s.setAfter("p3")
	if a := anote("w1"); a != "감사 통과 — 선행 p3 착지 기다림" {
		t.Fatalf("⑦ 바꾼 선행: %q", a)
	}
	s.setAfter("p2@other") // 다른 프로젝트 저장소 설정 없음 → 판정 못 함(모름)
	s.noSubmit("모름", s.round())
	if s.hw() != "pred" {
		t.Fatalf("모름 바퀴는 지난 값 그대로: hw=%q", s.hw())
	}
}

// 이미 쌓인 상태에 처음 돌 때: 이 판 전에 보류한 줄(16칸 held만, hw 없음)은 바퀴 전에도 지금 선행이 있으면 선행 기다림 — 첫 바퀴가 hw를 적는다.
// 칸 수가 모자란 차수 줄(옛 7칸)은 지금처럼 「옛 감사 기록」(정상 기다림 아님)
func TestHeldWaitLegacyRow(t *testing.T) {
	s := hwSetup(t, "idle")
	wr(t, AT, strings.Join(arow("a1").Set(atFlags, "held"), "\t")+"\n")
	if st, w, long := s.seen(); st != hwPredStage || w == nil || long {
		t.Fatalf("옛 꼴 held: %q wait=%+v long=%v", st, w, long)
	}
	s.round()
	if s.hw() != "pred" || s.alerts() != 0 {
		t.Fatalf("첫 바퀴가 hw를 적고 다시 알리지 않는다: hw=%q 알림 %d", s.hw(), s.alerts())
	}
	wr(t, AT, "a1\tw1\t1\tw1@1700000000000\tdeliver\t0\tpass\n")
	if st, w, _ := s.seen(); w != nil || st != "완료 abababab" {
		t.Fatalf("옛 7칸: %q wait=%+v", st, w)
	}
}

// ⑧ 상태 JSON의 칸 이름: lanes[].wait {kind,on}(정상 기다림 아니면 null) — docs/ops/state.md 표와 같다
func TestHeldWaitJSON(t *testing.T) {
	s := hwSetup(t, "idle")
	s.round()
	var b bytes.Buffer
	if err := opsstate.JSON(&b, stateCollect(time.Now())); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"wait":{"kind":"pred","on":"p2"}`) || strings.Contains(b.String(), `"queued"`) {
		t.Fatalf("lanes[].wait: %s", b.String())
	}
}

// ht-held-pred-quiet 실물(2026-12-03 ht-dtr-report): 쌓아 띄운 레인의 감사 통과, 선행 줄은 병합기가 주차해 대기열에 있음 → 지휘 막힘 0,
// held 깃발, 단계 글 「선행 … 착지 기다림」. 같은 바퀴 두 번에도 0
func TestHeldWaitPredStackedQuiet(t *testing.T) {
	s := hwSetup(t, "idle")
	o := s.dir + "/origin.git"
	stGit(t, s.dir, "init", "-q", "--bare", o)
	stGit(t, s.repo, "remote", "add", "origin", o)
	stGit(t, s.repo, "push", "-q", "origin", "main", "main:refs/merge-parked/1700000000-p2")
	q := qrow("w1").Set(qEarly, "stacked")
	p2 := qrow("p2").Set(qEarly, "parked")
	wr(t, Q, strings.Join(q, "\t")+"\n"+strings.Join(p2, "\t")+"\n")
	for i := 1; i <= 2; i++ {
		s.noSubmit("쌓아 띄운 선행 기다림", s.round())
		st, w, long := s.seen()
		if s.alerts() != 0 || strings.Contains(s.logged(), "report 막힘") || !inlist("held", arow("a1").F(atFlags)) || s.hw() != hwPred ||
			!strings.HasPrefix(st, hwPredStage) || w == nil || long {
			t.Fatalf("%d바퀴: 알림 %d hw=%q 16칸 %q 단계 %q wait=%+v long=%v\n%s", i, s.alerts(), s.hw(), arow("a1").F(atFlags), st, w, long, s.logged())
		}
	}
}

// 선행 줄이 처음부터 대기열에 없음 → 지금처럼 알림 한 번(두 바퀴에도 한 번). 알림이 실패한 바퀴(hc-lane report 실패)는 held를 내려
// 다음 바퀴에 다시 낸다 — 정상 기다림에서 넘어온 바퀴(이미 held)도 같다
func TestHeldWaitGoneAlerts(t *testing.T) {
	s := hwSetup(t, "idle")
	wr(t, Q, strings.Join(qrow("w1"), "\t")+"\n") // p2 없음
	s.round()
	s.round()
	if s.alerts() != 1 || s.hw() != hwGone || !inlist("held", arow("a1").F(atFlags)) {
		t.Fatalf("처음부터 선행 없음: 알림 %d hw=%q 16칸 %q", s.alerts(), s.hw(), arow("a1").F(atFlags))
	}

	s2 := hwSetup(t, "idle")
	s2.round() // 선행 기다림 — held, 알림 없음
	wr(t, Q, strings.Join(qrow("w1"), "\t")+"\n")
	lane, err := os.ReadFile(s2.dir + "/hc-lane")
	if err != nil {
		t.Fatal(err)
	}
	wr(t, s2.dir+"/hc-lane", strings.Replace(string(lane), "report) exit 0 ;;", "report) exit 1 ;;", 1))
	s2.round()
	if s2.alerts() != 1 || inlist("held", arow("a1").F(atFlags)) {
		t.Fatalf("알림 실패 바퀴: 시도 %d 16칸 %q — held를 내려 다음 바퀴에 다시", s2.alerts(), arow("a1").F(atFlags))
	}
	wr(t, s2.dir+"/hc-lane", string(lane))
	s2.round()
	s2.round()
	if s2.alerts() != 2 || !inlist("held", arow("a1").F(atFlags)) {
		t.Fatalf("다시 낸 바퀴: 시도 %d 16칸 %q", s2.alerts(), arow("a1").F(atFlags))
	}
}
