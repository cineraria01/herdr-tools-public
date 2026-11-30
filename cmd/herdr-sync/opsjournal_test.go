package main

import "testing"

// 배포의 정체는 (범용 판, 개인 판) 짝 — 개인 설정만 바뀐 배포에 「herdr-sync --at <같은 판>」(아무것도 안 돌아감)을 적었다.
// 되돌리기는 바뀐 쪽으로: 범용 판만 → --at, 개인 판만 → 개인 저장소를 되돌려 보통 배포, 둘 다 → 그 순서로 둘 다, 같음 → -
func TestDeployUndo(t *testing.T) {
	ok := func(c12, conf string) logRow { return logRow{rc: "0", c12: c12, conf: conf} }
	prev := []logRow{ok("aaaaaaaaaaaa", "111111111111"), {rc: "1", c12: "ffffffffffff", conf: "999999999999"}}
	for _, c := range []struct {
		c12, conf string
		picked    []string
		want      string
	}{
		{"bbbbbbbbbbbb", "111111111111", nil, "herdr-sync --at aaaaaaaaaaaa"},
		{"bbbbbbbbbbbb", "111111111111", []string{"w1"}, "herdr-sync --at aaaaaaaaaaaa w1"},
		{"aaaaaaaaaaaa", "222222222222", nil, "개인 저장소를 111111111111로 되돌린 뒤 herdr-sync"},
		{"bbbbbbbbbbbb", "222222222222", []string{"w1"}, "개인 저장소를 111111111111로 되돌린 뒤 herdr-sync w1, 그다음 herdr-sync --at aaaaaaaaaaaa w1"},
		{"aaaaaaaaaaaa", "111111111111", nil, "-"},
		{"aaaaaaaaaaaa", "?", nil, "-"}, // 개인 판 모름(신호로 멈춤) — 짐작하지 않음
	} {
		if got := deployUndo(prev, c.c12, c.conf, c.picked); got != c.want {
			t.Errorf("%s/%s %v: %q, 기대 %q", c.c12, c.conf, c.picked, got, c.want)
		}
	}
	if got := deployUndo(nil, "aaaaaaaaaaaa", "111111111111", nil); got != "-" {
		t.Errorf("앞 성공 배포 없음: %q", got)
	}
	if deploySame("aaaaaaaaaaaa", "111111111111") == deploySame("aaaaaaaaaaaa", "222222222222") {
		t.Error("되풀이 값이 개인 판을 가르지 않음 — 개인 설정만 바뀐 배포에 「N번째」가 붙는다")
	}
}
