package opsstate

import (
	"encoding/json"
	"strings"
	"testing"
)

// 받기 상태 낱말(ht-machine-out): pause@ 값 0·1·2 → 받는 중·이번 일까지만·뺌, 모르는 값은 받는 중. json 칸 이름 고정
func TestAcceptWord(t *testing.T) {
	for lv, w := range map[int]string{0: AcceptOn, 1: AcceptDrain, 2: AcceptOut, 3: AcceptOn, -1: AcceptOn} {
		if g := AcceptWord(lv); g != w {
			t.Errorf("%d → %q, 바람 %q", lv, g, w)
		}
	}
	b, err := json.Marshal(Machine{Name: "a", Accept: AcceptOut, AcceptUntil: 9, AcceptFrom: "실행 중 조정", OutPending: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"accept":"뺌"`, `"accept_until":9`, `"accept_from":"실행 중 조정"`, `"out_pending":true`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("json에 %s 없음: %s", k, b)
		}
	}
}
