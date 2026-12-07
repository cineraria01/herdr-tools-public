package main

// 맥(정본)에서 뺀 관리 훅 지우기 — 넣기(putHook)만 있으면 keys.json이 관리하는 훅을 맥에서 빼도 기계 settings.json에 영구히 남았다

import (
	"bytes"
	"fmt"

	"herdr-tools/internal/ojson"
)

// dropHooks: keys.json hooks의 판별 글자 가운데 맥 입력(wh)에 없는 것. 기계의 그 훅이 우리가 깐 그대로(base와 같음)이거나 --take면 지우고
// base에서도 빼며(「씀」), 따로 고쳤으면 충돌. 깐 적 없는(base 없음) 훅과 예외 키는 그대로 둔다. 바뀐 settings, 고침·base 고침·충돌 여부
func dropHooks(work any, keys, base *ojson.Object, wh []any, exc []string, take func(string) bool, check bool, out *bytes.Buffer) (any, bool, bool, bool) {
	want := map[string]bool{}
	for _, hv := range wh {
		ev, _ := obj(hv).M["event"].(string)
		c, _ := obj(hv).M["command"].(string)
		want["hook:"+ev+":"+markers(keys, ev, c)[0]] = true // 판별 글자가 하나임은 main이 확인했다
	}
	changed, baseSet, bad := false, false, false
	kh := obj(keys.M["hooks"])
	if kh == nil {
		return work, false, false, false
	}
	for _, ev := range kh.Keys {
		for _, mk := range strList(kh.M[ev]) {
			k := "hook:" + ev + ":" + mk
			if want[k] || has(exc, k) {
				continue
			}
			cur, err := curHook(work, ev, mk)
			if err != nil {
				fail("hooks.%s 를 읽을 수 없음", ev)
			}
			b, _ := base.M[k].(string)
			if cur == nil || (b == "" && !take(k)) {
				continue
			}
			if b != "" && ck(ojson.Canon(cur)) != b && !take(k) {
				fmt.Fprintf(out, "충돌 %s\n", k)
				bad = true
				continue
			}
			fmt.Fprintf(out, "씀 %s\n", k)
			bad = bad || check
			if work, err = putHook(work, ev, mk, nil); err != nil {
				fail("jq로 고치기 실패")
			}
			base.Del(k)
			changed, baseSet = true, true
		}
	}
	return work, changed, baseSet, bad
}
