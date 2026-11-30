package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/mergerstate"
)

// ht-requeue-env: 반송 까닭 분류는 병합기가 반송 글을 쓸 때 한 곳(bounceCause) — 제출 탓이 아닌 반송(검증 실패, 도구·환경 탓)에만 다시 넣기
// 표시(mergerstate.RequeueMark)를 반송 참조 뒤·로그 앞에 붙인다(hc-fill requeue는 그 표시만 본다). 제출 탓(충돌·풀이가 못 풂·이름 꼴·착지
// 스크립트 들임)은 표시 없음
func TestBounceCauseMark(t *testing.T) {
	f := newFx(t)
	cases := []struct {
		why  string
		want cause
	}{
		{"착지 실패(종료 1)", causeVerify},
		{"착지 실패(종료 1, 추측 검증 — v1·v2 에서 기준 aaaaaaaa 위 시험 실패 두 번, 첫 실패 「x」)", causeVerify},
		{"착지 실패(종료 1), 직접 검증(맨 앞 혼자)", causeVerify},
		{"착지 실패(종료 75, 일시 실패가 3번 넘음)", causeEnv},
		{"착지 실패(종료 124, 일시 실패가 3번 넘음), 직접 검증(모름)", causeEnv},
		{"착지 실패(종료 1, 일시 실패가 3번 넘음)", causeEnv}, // 로그로 가른 일시 실패(원격 받기 실패)가 상한을 넘음 — 검증 실패가 아니다
		{"착지 실패(종료 3, 충돌 a.go) — 병합 쪽 풀이 못 함: 푸는 에이전트를 못 띄움 — 띄울 명령 종료 1(로그 /l/x.log)", causeEnv},
		{"착지 실패(종료 3, 충돌 a.go) — 병합 쪽 풀이 못 함: 풀이 감사를 못 띄움 — 띄울 명령 종료 127(로그 /l/y.log)", causeEnv},
		{"착지 실패(종료 3, 충돌 a.go) — 병합 쪽 풀이 안 함: 풀이 작업 트리를 만들지 못함(로그 /l/z.log)", causeEnv},
		{"착지 실패(종료 3, 충돌 a.go)", causeSubmit},
		{"착지 실패(종료 3, 충돌 a.go) — 병합 쪽 풀이 안 함: 손잡이 conflict=reject(설정)", causeSubmit},
		{"착지 실패(종료 3, 충돌 a.go) — 병합 쪽 풀이 못 함: 에이전트 「못 풂 — 양쪽 뜻이 부딪힘」", causeSubmit},
		{"착지 실패(종료 3, 충돌 a.go) — 병합 쪽 풀이 못 함: 풀이 시간 넘김(3600초)", causeSubmit},
		// 까닭 글 속 파일 이름이 도구 조각을 흉내 내도 끝 조각만 본다
		{"착지 실패(종료 3, 충돌 x — 병합 쪽 풀이 못 함: 푸는 에이전트를 못 띄움.go) — 병합 쪽 풀이 못 함: 에이전트 「못 풂」", causeSubmit},
		{"착지 실패(종료 3, 충돌 a.go) — 미리 훑기(차례 전)", causeSubmit},
		{"착지 실패(종료 70)", causeSubmit},
		{mhook, causeSubmit},
		{"큐 이름 꼴이 아니다(<UTC초 10자리>-<레인>, 레인은 가지 이름으로 쓸 수 있는 a-z 0-9 - _)", causeSubmit},
	}
	for i, c := range cases {
		if got := bounceCause(c.why); got != c.want {
			t.Errorf("bounceCause(%q) = %d, 바람 %d", c.why, got, c.want)
		}
		// 실제 반송 글: 한 레인씩 내고 반송
		lane := fmt.Sprintf("l%d", i)
		q, sha, rec, _ := f.submit(1000000001+i, lane, "보통")
		f.git(f.clone, "fetch", "-q", "origin", "+refs/merge-queue/*:refs/hc-merger/q/*", "+refs/merge-queue-meta/*:refs/hc-merger/meta/*")
		m := f.merger()
		if !m.fail(q, sha, lane, rec, "/l/merger.log", c.why) {
			t.Fatalf("%s: 반송을 다음 바퀴로 미뤘다", lane)
		}
		var ev string
		b, _ := os.ReadFile(f.events)
		for _, e := range strings.Split(string(b), "\n") {
			if strings.Contains(e, fmt.Sprintf("refs/merge-failed/%d-%s ", 1000000001+i, lane)) {
				ev = e
			}
		}
		mark := mergerstate.RequeueMark(lane)
		fr := fmt.Sprintf("refs/merge-failed/%d-%s 로 옮김(lane/%s 는 그대로)", 1000000001+i, lane, lane)
		_, after, ok := strings.Cut(ev, fr)
		if !ok {
			t.Fatalf("%s: 반송 사건 글에 %q 없음: %q", lane, fr, ev)
		}
		switch c.want {
		case causeSubmit:
			if strings.Contains(ev, "hc-fill requeue") {
				t.Errorf("%s: 제출 탓 반송에 다시 넣기 표시: %q", lane, ev)
			}
		case causeVerify:
			if !strings.HasPrefix(after, " — 거짓 실패(부하·흔들림)면 "+mark+", 진짜 실패면 고쳐 다시 제출, 로그 /l/merger.log") {
				t.Errorf("%s: 검증 실패 반송의 표시(반송 참조 뒤·로그 앞): %q", lane, after)
			}
		case causeEnv:
			if !strings.HasPrefix(after, " — 도구·환경 탓(제출 탓 아님): 그 기계를 고친 뒤 "+mark+"(같은 커밋 그대로 줄 끝에), 로그 /l/merger.log") {
				t.Errorf("%s: 도구·환경 탓 반송의 표시(반송 참조 뒤·로그 앞): %q", lane, after)
			}
		}
	}
}

// 운영 장면(11-30 — 병합기 기계에 도구가 없어 착지가 종료 75): 실제 바퀴로 세 번은 큐에 두고 쉬고, 네 번째에 「종료 75, 일시 실패가 3번
// 넘음」으로 반송 — 그 막힘 사건 글에 도구·환경 탓 다시 넣기 표시가 반송 참조 바로 뒤에
func TestBounceTransEnvRound(t *testing.T) {
	ev := transBounce(t)
	if !strings.Contains(ev, "병합기: 착지 실패(종료 75, 일시 실패가 3번 넘음)") ||
		!strings.Contains(ev, "refs/merge-failed/1000000001-a 로 옮김(lane/a 는 그대로) — 도구·환경 탓(제출 탓 아님): 그 기계를 고친 뒤 "+
			mergerstate.RequeueMark("a")+"(같은 커밋 그대로 줄 끝에)") {
		t.Fatalf("반송 글: %q", ev)
	}
}

// transBounce: 착지가 늘 종료 75인 병합기를 반송까지 바퀴로 돌리고 그 막힘 사건 글(병합기가 hc-lane report에 넘긴 글)
func transBounce(t *testing.T) string {
	t.Helper()
	oldFront(t)
	s := specFx(t)
	old, _ := os.ReadFile(gSelf)
	os.WriteFile(gSelf, []byte(strings.Replace(string(old), "  git fetch -q origin || exit 1\n", "  exit 75\n", 1)), 0o777)
	s.sub(1000000001, "a", false)
	for i := 1; i <= 4; i++ {
		s.round(1)
		bounced := s.has("refs/merge-failed/1000000001-a")
		if bounced != (i == 4) {
			t.Fatalf("바퀴 %d: 반송 %v, 바람 네 번째에만(세 번은 큐에 두고 쉼)", i, bounced)
		}
	}
	for _, e := range s.evs() {
		for _, a := range strings.Split(e, "|") {
			if strings.HasPrefix(a, "병합기: ") && strings.Contains(a, "refs/merge-failed/1000000001-a ") {
				return a
			}
		}
	}
	t.Fatalf("반송 사건 없음: %q", s.evs())
	return ""
}

// 분류 조각이 병합기 코드의 실제 반송 까닭과 같은 글자인지(까닭 글을 바꾸면 분류가 조용히 「제출 탓」으로 새지 않게)
func TestBounceCauseSources(t *testing.T) {
	fs, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var src strings.Builder
	for _, f := range fs {
		if strings.HasSuffix(f, "_test.go") || f == "result.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	s := src.String()
	if !strings.Contains(s, `"`+envTrans+`"`) {
		t.Errorf("일시 실패 상한 조각 %q 이 병합기 코드(judge.go)에 없다", envTrans)
	}
	for pre, rs := range envResolve {
		if !strings.Contains(s, `"`+pre+`"`) {
			t.Errorf("풀이 머리 %q 가 병합기 코드에 없다", pre)
		}
		for _, r := range rs {
			if !strings.Contains(s, `"`+r) {
				t.Errorf("풀이 까닭 %q 가 병합기 코드(resolve.go)에 없다", r)
			}
		}
	}
}
