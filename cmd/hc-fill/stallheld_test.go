//go:build !windows

package main

// ht-stall-after-hold(2026-11-29 — 선행 미착지로 대기열이 통과를 3시간 넘게 보류했다가 선행이 들어가 풀리자, 레인이 병합 줄에 제출한 5초 뒤
// 「완료 뒤 멈춤 — 216분째」가 막힘으로 나갔다): 정상 기다림(hw=pred)이었던 구간은 멈춤 시계 밖 — 그 기다림이 끝난 때(16칸 hwe=<초>)부터
// 센다(stands.go aWaitEnd). 틀은 heldwait_test.go(hwSetup — 가짜 hc·hc-lane, 진짜 git) + stallTick

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// shStall: hwSetup + done_stall 60 + 시도 기록(joblast가 그 실행 사건을 읽는다). 완료 사건 시각은 hwSetup 그대로 하루 넘게 전
func shStall(t *testing.T) *stT {
	t.Helper()
	s := hwSetup(t, "idle")
	confLines = append(confLines, "done_stall 60")
	EVBAD, CONN = false, nil
	wr(t, DATA+"/try.tsv", "w1\tr1\tm\t-\t-\tm/w1\t"+stRun+"\n")
	return s
}

func (s *stT) stalls() int { return strings.Count(s.logged(), "--key hf:w1:stall:") }

// stall: 한 바퀴의 stallTick — 차수는 끝 상태(병합 줄·착지가 닫은 꼴, 사건에서 13·14칸 「-」)로 둔다
func (s *stT) stall() string {
	s.t.Helper()
	if r := arow("a1"); r.F(atState) != "taken" {
		wr(s.t, AT, strings.Join(r.Set(atState, "taken"), "\t")+"\n")
	}
	FETCHED, FETCHBAD = "", ""
	pcDrop(s.repo)
	return captured(s.t, stallTick)
}

// setFlag: 차수 16칸 <키>=<값>(시간이 흐른 것을 흉내 — 풀린 시각을 앞으로 당긴다)
func (s *stT) setFlag(k, v string) {
	r := arow("a1")
	wr(s.t, AT, strings.Join(r.Set(atFlags, flagPut(dash(r.F(atFlags)), k, v)), "\t")+"\n")
}

func (s *stT) hwe() string { return flagVal(arow("a1").F(atFlags), "hwe") }

// ① 보류 → 선행 착지로 풀림 → 풀린 바퀴·그 뒤 done_stall분 안 멈춤 0 ② 풀린 뒤 정말 아무것도 안 하면 done_stall분 뒤 한 번, 분 수는 풀린 뒤
// ③ 풀린 바퀴에 레인이 제출 — 같은 장면(가짜 hc-lane land가 병합 줄 제출)이 0. 바퀴 순서 반대(선행 착지를 한 바퀴 늦게 읽음)는 그 사이
// 차수가 열려 있어 건너뜀
func TestStallAfterHoldIncident(t *testing.T) {
	s := shStall(t)
	s.noSubmit("선행 아직", s.round())
	stGit(t, s.repo, "commit", "-q", "--allow-empty", "-m", "p2: 선행 일")
	if out := captured(t, stallTick); s.stalls() != 0 { // 선행이 들어갔지만 대기열 바퀴가 아직 안 읽음 — 차수는 deliver(열림)
		t.Fatalf("바퀴 순서 반대: %s\n%s", out, s.logged())
	}
	out := s.round() // 풀린 바퀴 — 병합 줄 제출
	if s.submitted() != 1 || s.hw() != "none" {
		t.Fatalf("풀린 바퀴: 제출 %d 16칸 %q\n%s", s.submitted(), arow("a1").F(atFlags), out)
	}
	out = s.stall()
	t.Logf("① 풀린 바퀴의 stallTick 출력 %q · 차수 16칸 %q", out, arow("a1").F(atFlags))
	if s.stalls() != 0 || s.hwe() == "" {
		t.Fatalf("① 풀린 바퀴에 완료 뒤 멈춤 %d(hwe=%q): %s", s.stalls(), s.hwe(), s.logged())
	}
	s.setFlag("hwe", strconv.FormatInt(time.Now().Add(-59*time.Minute).Unix(), 10))
	s.stall()
	if s.stalls() != 0 {
		t.Fatalf("① 풀린 뒤 59분: %s", s.logged())
	}
	s.setFlag("hwe", strconv.FormatInt(time.Now().Add(-61*time.Minute).Unix(), 10))
	out = s.stall()
	t.Logf("② 풀린 뒤 61분 stallTick 출력\n%s", out)
	if s.stalls() != 1 || !strings.Contains(s.logged(), "w1 완료 뒤 멈춤 — 61분째 감사·착지 없음 (m/w1, 완료 abababab)") {
		t.Fatalf("② 풀린 뒤 61분 — 분 수는 풀린 때부터: %s", s.logged())
	}
}

// ⑧ 다른 시계 — 상태 한 장의 단계 나이(lane-long 「같은 단계에 N분」)도 마지막 사건(완료)부터 세서, 풀린 바퀴에 정상 기다림(Wait)이 비면
// 보류 구간이 통째로 든 나이로 바로 올랐다. 풀린 때부터 센다 — 풀린 뒤 문턱을 넘으면 지금처럼 lane-long
func TestStallAfterHoldStageAge(t *testing.T) {
	s := shStall(t)
	s.round()
	stGit(t, s.repo, "commit", "-q", "--allow-empty", "-m", "p2: 선행 일")
	s.round() // 풀림(병합기 없음 — 병합 줄 기다림도 아님)
	st, w, long := s.seen()
	if w != nil || long {
		t.Fatalf("⑧ 풀린 바퀴에 lane-long: %q wait=%+v long=%v 16칸 %q", st, w, long, arow("a1").F(atFlags))
	}
	s.setFlag("hwe", strconv.FormatInt(time.Now().Add(-100*time.Minute).Unix(), 10))
	if _, _, long := s.seen(); !long {
		t.Fatalf("⑧ 풀린 뒤 100분이면 지금처럼 lane-long")
	}
}

// ④ 보류 없는 완료 뒤 멈춤은 지금 그대로(완료 시각부터, 같은 글)
func TestStallNoHoldUnchanged(t *testing.T) {
	s := shStall(t)
	s.setAfter("-")
	s.round()
	if s.hw() != "" || s.hwe() != "" {
		t.Fatalf("보류 없음인데 16칸 %q", arow("a1").F(atFlags))
	}
	s.stall()
	if s.stalls() != 1 || !strings.Contains(s.logged(), "report 막힘 - w1 완료 뒤 멈춤 — ") {
		t.Fatalf("④ 보류 없는 완료 뒤 멈춤: %s", s.logged())
	}
}

// ⑤ 보류가 done_stall보다 짧았다 풀림 → 0(완료가 오래전이어도 풀린 때부터)
func TestStallAfterShortHold(t *testing.T) {
	s := shStall(t)
	s.round()
	s.setAfter("-") // 지휘가 선행을 뺌 → 다음 바퀴에 풀림
	s.round()
	if s.hw() != "none" || s.hwe() == "" {
		t.Fatalf("⑤ 풀림: %q", arow("a1").F(atFlags))
	}
	s.stall()
	if s.stalls() != 0 {
		t.Fatalf("⑤ 짧은 보류 뒤: %s", s.logged())
	}
}

// ⑥ 보류 까닭마다 표대로: 정상 기다림은 pred뿐 — 선행이 대기열에 없음(gone)으로 보류했다 풀리면 지금처럼 완료부터 센다(보는 항목은
// lane-long). pred였다가 사람 리뷰(review)로 바뀌면 pred가 끝난 바퀴부터(review 구간은 지금처럼 셈)
func TestStallAfterHoldReasons(t *testing.T) {
	s := shStall(t)
	wr(t, Q, strings.Join(qrow("w1"), "\t")+"\n") // 선행 p2 줄 없음 → gone
	s.round()
	if s.hw() != "gone" {
		t.Fatalf("gone: hw=%q", s.hw())
	}
	stGit(t, s.repo, "commit", "-q", "--allow-empty", "-m", "p2: 선행 일")
	s.round()
	if s.hw() != "none" || s.hwe() != "" {
		t.Fatalf("gone → 풀림은 정상 기다림의 끝이 아님: %q", arow("a1").F(atFlags))
	}
	s.stall()
	if s.stalls() != 1 {
		t.Fatalf("gone 보류 뒤는 지금처럼 완료부터: %s", s.logged())
	}

	s = shStall(t)
	s.round() // pred
	before := time.Now().Unix()
	s.setAfter("-")
	confLines = append(confLines, "pr_human me")
	wr(t, DATA+"/pr.tsv", strings.Join([]string{"w1", "app", "github.com/example-org/proj", "7", "u", "open", "2026-01-01T00:00:00Z", "self", "-"}, "\t")+"\n")
	wr(t, DATA+"/pr-human.tsv", "hand\tgithub.com/example-org/proj#7\tr1\tw1\tsend:m/w1\t2026-11-28T01:30:00Z\t1\n")
	s.round()
	if s.hw() != "review" || int64(atoi10(s.hwe())) < before {
		t.Fatalf("pred → review: 16칸 %q", arow("a1").F(atFlags))
	}
}

// ⑦ 보류 → 풀림 → 다시 보류 → 풀림(같은 sha) → 사건 0·hwe는 마지막 풀림. 두 번째 실행(같은 바퀴 두 번)은 차수 줄 같음
func TestStallAfterHoldTwice(t *testing.T) {
	s := shStall(t)
	s.round()
	s.setAfter("-")
	s.round() // 첫 풀림
	s.setFlag("hwe", "100")
	p2 := []string{"p2", "app", "b2", "-", "-", "wait", "-", "-", "-", "t", "-", "c/coord", "normal", "-", "auto", "-", "r2"}
	// 지휘가 선행을 다시 둠(p2 줄은 대기열에) → 다시 보류(p2는 아직 안 들어감)
	wr(t, Q, strings.Join(qrow("w1").Set(qAfter, "p2"), "\t")+"\n"+strings.Join(p2, "\t")+"\n")
	s.round()
	if s.hw() != "pred" || s.hwe() != "100" {
		t.Fatalf("다시 보류: %q", arow("a1").F(atFlags))
	}
	line := strings.Join(arow("a1"), "\t")
	s.round() // 두 번째 실행(같은 보류 바퀴 두 번)
	if got := strings.Join(arow("a1"), "\t"); got != line {
		t.Fatalf("두 번째 실행에 차수 줄이 바뀜:\n%s\n%s", line, got)
	}
	s.setAfter("-")
	s.round() // 둘째 풀림
	if s.hw() != "none" || s.hwe() == "100" {
		t.Fatalf("둘째 풀림: %q", arow("a1").F(atFlags))
	}
	s.stall()
	s.stall()
	if s.stalls() != 0 {
		t.Fatalf("⑦ 사건: %s", s.logged())
	}
}

// 이미 쌓인 상태에 처음 돌 때: 이 판 전에 보류한 옛 꼴(held만, hw 없음)이 이 판에서 풀리면 그 보류는 pred로 읽혀 hwe를 적는다. 이 판 전에
// 이미 풀린 옛 줄(hw=none, hwe 없음)은 지금 판정 그대로(완료·13·14칸부터). 외부 가정: hwe가 숫자가 아니면 없는 것 · 칸이 모자란 차수 줄은
// 지금처럼 건너뜀
func TestStallAfterHoldLegacy(t *testing.T) {
	s := shStall(t)
	wr(t, AT, strings.Join(arow("a1").Set(atFlags, "held"), "\t")+"\n")
	s.setAfter("-") // 옛 꼴 held가 이 판 첫 바퀴에 풀림 — 지금 선행이 없으니 aWaitOf는 judge로 본다(지금 규칙 그대로)
	s.round()
	if s.hw() != "none" || s.hwe() != "" {
		t.Fatalf("옛 held·선행 없음 → 풀림: %q", arow("a1").F(atFlags))
	}

	s = shStall(t)
	r := arow("a1").Set(atFlags, "held,hw=none").Set(atState, "taken").Set(atChecked, strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10))
	wr(t, AT, strings.Join(r, "\t")+"\n")
	s.stall()
	if s.stalls() != 0 {
		t.Fatalf("옛 줄 — 13칸이 10분 전이면 지금처럼 0: %s", s.logged())
	}
	wr(t, AT, strings.Join(r.Set(atChecked, "-").Set(atFlags, "held,hw=none,hwe=x1"), "\t")+"\n")
	s.stall()
	if s.stalls() != 1 {
		t.Fatalf("hwe가 숫자가 아님 → 없는 것(지금처럼 완료부터): %s", s.logged())
	}
	wr(t, AT, "a1\tw1\t1\tw1@1700000000000\ttaken\t0\tpass\n")
	captured(t, stallTick)
	if s.stalls() != 2 {
		t.Fatalf("옛 7칸 줄은 지금처럼 건너뜀(완료부터): %s", s.logged())
	}
}
