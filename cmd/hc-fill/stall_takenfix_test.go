//go:build !windows

package main

// 수거된 fix 차수에는 「완료 뒤 멈춤」을 내지 않는다(ht-stall-taken-fix — 2026-11-30 ht-nas-linux-kick이 감사 atp9yiw fix를 수거해 고침 커밋
// 셋을 만들고 배경 검증 중인데 「완료 뒤 멈춤 — 60분째 감사·착지 없음」). 그 뒤의 멈춤은 takenfix.go 한 문(fixidle)이 맡는다.
// 틀은 takenfix_test.go(tfSetup — 완료는 수거 24시간 전)

import (
	"strings"
	"testing"
	"time"
)

func (s *tfT) stalls() int { return strings.Count(s.logged(), "--key hf:w1:stall:") }

// stallRound: run 바퀴가 audit_tick(aRound) 다음에 stallTick을 부르는 그대로
func (s *tfT) stallRound() {
	s.round()
	captured(s.t, stallTick)
}

// ① fix 수거 뒤 61분, 터미널 working(고치는 중) → 「완료 뒤 멈춤」 없음
func TestStallTakenFixWorking(t *testing.T) {
	s := tfSetup(t, "working", "fix", 61*time.Minute)
	s.stallRound()
	if s.stalls() != 0 || s.alerts() != 0 {
		t.Fatalf("수거된 fix에 멈춤 알림 %d · 가져간 뒤 멈춤 %d\n%s", s.stalls(), s.alerts(), s.logged())
	}
}

// ② 같은 꼴에서 판정이 pass(착지 기다림)면 쉬는(턴 끝·쉼) 레인에 지금처럼 낸다. 움직이는 레인(working)은 멈춤이 아니다(조사 J-8 —
// ht-rest-one-door: 완료 뒤 검증·감사를 돌리는 중이던 레인에 「완료 뒤 멈춤」)
func TestStallTakenPassStillAlerts(t *testing.T) {
	s := tfSetup(t, "done", "pass", 61*time.Minute)
	s.stallRound()
	if s.stalls() != 1 {
		t.Fatalf("pass 수거 뒤 착지 없는 멈춤을 안 알렸다\n%s", s.logged())
	}
	s2 := tfSetup(t, "working", "pass", 61*time.Minute)
	s2.stallRound()
	if s2.stalls() != 0 {
		t.Fatalf("움직이는 레인에 완료 뒤 멈춤\n%s", s2.logged())
	}
}

// ③ 판정 전(감사 중 — 끝 상태가 아닌 차수)이면 지금처럼 기다린다(알림 없음)
func TestStallBeforeVerdictWaits(t *testing.T) {
	s := tfSetup(t, "working", "-", 61*time.Minute)
	aupd("a1", cv{atState, "audit"})
	captured(t, stallTick)
	if s.stalls() != 0 {
		t.Fatalf("판정 전 차수에 멈춤 알림\n%s", s.logged())
	}
}

// ⑤ 감사 atpa2bf 중간: 수거 뒤 같은 sha로 「완료」를 다시 적고 쉼 — 새 차수가 안 열리고 takenfix는 손을 뗀다(fixgo). 그러면 지금처럼 낸다
func TestStallTakenFixSameShaRedone(t *testing.T) {
	s := tfSetup(t, "done", "fix", 70*time.Minute)
	EV = append(EV, auTEv(time.Now().Add(-69*time.Minute).UTC().Format("2006-01-02T15:04:05Z"), "m/w1", "w1", "완료", s.sha[:8], "고칠 것 없음", stRun))
	s.stallRound()
	if !inlist("fixgo", arow("a1").F(atFlags)) || s.stalls() != 1 {
		t.Fatalf("같은 sha 다시 완료 뒤 손 뗀 줄에 멈춤 알림 %d(기대 1) · 표시 %s\n%s", s.stalls(), arow("a1").F(atFlags), s.logged())
	}
}

// ⑥ 감사 atpa2bf 낮음: tk= 없는 옛 꼴 줄(takenfix가 안 봄) · 다른 실행의 수거된 fix 줄 → 지금처럼 낸다
func TestStallTakenFixNotWatched(t *testing.T) { // 레인은 턴 끝·쉼(움직이는 레인은 멈춤이 아니다 — ②)
	s := tfSetup(t, "done", "fix", 61*time.Minute)
	aupd("a1", cv{atFlags, "hml=0.1.0"})
	captured(t, stallTick)
	if s.stalls() != 1 {
		t.Fatalf("옛 꼴(tk 없음) 줄에 멈춤 알림 %d(기대 1)\n%s", s.stalls(), s.logged())
	}
	s2 := tfSetup(t, "done", "fix", 61*time.Minute)
	aupd("a1", cv{atRun, "w1@1600000000000"})
	captured(t, stallTick)
	if s2.stalls() != 1 {
		t.Fatalf("다른 실행의 수거된 fix 줄이 막음 — 알림 %d(기대 1)\n%s", s2.stalls(), s2.logged())
	}
}

// ④ fix 수거 뒤 정말 멈춤(쉼·바뀐 것 없음) → takenfix의 「가져간 뒤 멈춤」 한 번만, 「완료 뒤 멈춤」은 함께 나지 않는다
func TestStallTakenFixIdleOneAlert(t *testing.T) {
	s := tfSetup(t, "done", "fix", 11*time.Minute)
	for i := 0; i < 5; i++ { // 11·21·31·41·51분 — 깨움 둘 뒤 31분에 fixidle
		s.stallRound()
		s.later(10 * time.Minute)
	}
	s.stallRound()
	if s.alerts() != 1 || s.stalls() != 0 {
		t.Fatalf("가져간 뒤 멈춤 %d(기대 1) · 완료 뒤 멈춤 %d(기대 0)\n%s", s.alerts(), s.stalls(), s.logged())
	}
}
