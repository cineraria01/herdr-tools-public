package main

// ht-reland-quiet 나: 자동 다시 맞춤이 받은 충돌 반송 — 반송 막힘 열쇠 hc-merger-fail:<큐 이름>, 넣음 사건 열쇠 = 그 열쇠 + :up.
// 한 문은 열쇠로 넣음을 소식으로(「실패가 든 중간」보다 먼저), 반송 막힘을 풀림으로 읽는다 — 낱말·레인 이름 꼴이 아니라.

import (
	"testing"
	"time"

	"herdr-tools/internal/events"
	"herdr-tools/internal/tri"
)

func TestGateRelandUp(t *testing.T) {
	now := time.Now()
	reps := map[string][]string{"": {"ca"}}
	bounceAt := func(at time.Time, key string) string {
		return gl(at, "t4pn", "lane-g", "막힘", "병합기: 착지 실패(종료 3, 충돌 a.go) — 미리 훑기(차례 전) — 병합 쪽 풀이 못 함: 푸는 에이전트를 못 띄움", "ca", "ca", key, "")
	}
	upAt := func(at time.Time, key string) string {
		return gl(at, "t9", "lane-g", "중간", "자동 다시 맞춤 넣음 lane-g-reland — lane-g 병합기 rebase 충돌 반송(refs/merge-failed/100-lane-g, 충돌 a.go)", "ca", "-", key, "")
	}
	const k = "hc-merger-fail:100-lane-g"
	judge := func(hist []string, x string) gverdict {
		return stubWorld(now, hist, map[string]tri.State{"ca": tri.Yes}, reps).judge(events.Cols(x))
	}
	// 보류 안에 넣음 → 막힘은 풀림·밀어 넣지 않음, 넣음은 소식
	b, u := bounceAt(now.Add(-5*time.Minute), k), upAt(now.Add(-4*time.Minute), k+upSuffix)
	if v := judge([]string{b, u}, b); v.br != brMute || v.open {
		t.Errorf("다시 맞춤이 받은 반송은 밀어 넣지 않음·풀림: %+v", v)
	}
	if v := judge([]string{b, u}, u); v.br != brNews {
		t.Errorf("넣음 사건은 소식: %+v", v)
	}
	// 바퀴 순서 반대(넣음이 반송보다 앞 시각 — 다른 기계 시계) · 문턱 넘김에도 판단 필요로 가지 않는다
	b20, u21 := bounceAt(now.Add(-20*time.Minute), k), upAt(now.Add(-21*time.Minute), k+upSuffix)
	if v := judge([]string{u21, b20}, b20); v.br == brNow || v.open {
		t.Errorf("넣음이 먼저 읽혀도 반송은 판단 필요가 아니다: %+v", v)
	}
	// 옛 꼴 — 열쇠 없는 반송·옛 열쇠 넣음: 지금처럼(반송은 문턱 뒤 판단 필요, 넣음은 실패가 든 중간)
	ob, ou := bounceAt(now.Add(-20*time.Minute), "-"), upAt(now.Add(-19*time.Minute), "hf:reland:100-lane-g")
	if v := judge([]string{ob, ou}, ob); v.br != brNow || !v.open {
		t.Errorf("옛 꼴 반송은 지금처럼 판단 필요: %+v", v)
	}
	if v := judge([]string{ob, ou}, ou); v.br != brNow || v.kind != "실패가 든 중간" {
		t.Errorf("옛 열쇠 넣음은 지금처럼 실패가 든 중간: %+v", v)
	}
	// 다른 반송의 :up은 풀지 않는다
	if v := judge([]string{b20, upAt(now.Add(-19*time.Minute), "hc-merger-fail:999-lane-g:up")}, b20); v.br != brNow {
		t.Errorf("다른 열쇠의 :up은 이 반송을 풀지 않는다: %+v", v)
	}
	// 운영 막힘은 시각 차례 그대로 — 앞선 :up이 뒤 막힘을 풀지 않는다(같은 열쇠로 다시 막힘)
	ob2 := gl(now.Add(-5*time.Minute), "t4pn", "merger", "막힘", "병합기 멈춤", "-", "*", "hf:x", "")
	oup := gl(now.Add(-10*time.Minute), "t4pn", "merger", "중간", "병합기 다시 돎", "-", "*", "hf:x:up", "")
	if v := judge([]string{oup, ob2}, ob2); !v.open {
		t.Errorf("운영 막힘은 앞선 :up으로 풀리지 않는다: %+v", v)
	}
}
