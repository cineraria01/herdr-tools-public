package main

import (
	"os"
	"strings"
	"testing"
)

// specBusyAll: 나눔 검증(specshard)의 아직 안 끝난 보조 몫 기계(2..K)까지 모두 바쁨으로 표시해 중복 배정을 막는다
func TestSpecBusyAllIncludesActiveShardWorkers(t *testing.T) {
	mj := t.TempDir()
	m := &M{mj: mj}
	id := strings.Repeat("a", 40)
	// 몫 1(w1), 몫 2(w2 — 끝남), 몫 3(w3 — 도는 중)
	if err := os.WriteFile(mj+"/specshard", []byte(id+" deadbeef 100 k=3 1:w1 2:w2 3:w3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &specCtx{
		rows: []specRow{{id: id, machine: "w1", state: specRun}},
		refs: map[string]string{specShards + id + "-s2of3": strings.Repeat("b", 40)},
	}
	b := m.specBusyAll(c)
	if !b["w1"] || !b["w3"] {
		t.Fatalf("도는 몫 w1·w3 모두 바쁨이어야: %v", b)
	}
	if b["w2"] {
		t.Fatalf("이미 끝난 몫 w2는 바쁨에서 빠져야: %v", b)
	}
	// fin=가 적혀 나눔이 끝나면 보조 몫은 바쁨이 아니다
	if err := os.WriteFile(mj+"/specshard", []byte(id+" deadbeef 100 k=3 1:w1 2:w2 3:w3 fin=w1@200\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b2 := m.specBusyAll(c)
	if !b2["w1"] || b2["w3"] {
		t.Fatalf("나눔 끝난 뒤에는 대표 w1만 바쁨이어야: %v", b2)
	}
}
