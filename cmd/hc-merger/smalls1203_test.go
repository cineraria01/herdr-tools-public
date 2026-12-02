package main

import (
	"os"
	"testing"
)

// ht-smalls-1203 ⑧(c): 시험 실행기가 아닌 검사 스크립트(node assert — 한 웹 저장소의 scripts/check-legal.mjs, 12-02 16:37)의 실패는
// 「AssertionError …」 줄과 바로 뒤 「at <파일>:<줄>」을 첫 실패로 집는다(보이기만 — 시험 실패 근거 firstFail은 그대로 빈 값이라
// 병합기 판정 길은 바뀌지 않는다)
func TestAssertFailPicked(t *testing.T) {
	log := "> check-legal\nnode:assert:408\n    throw err;\n    ^\n\nAssertionError [ERR_ASSERTION]: terms.md에 사업자 번호가 없다\n" +
		"    at file:///w/repo/scripts/check-legal.mjs:42:3\n    at ModuleJob.run (node:internal/modules/esm/module_job:271:25)\n"
	p := t.TempDir() + "/log"
	if err := os.WriteFile(p, []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := firstFail(p, 0); got != "" {
		t.Fatalf("시험 실패 근거는 그대로 없음: %q", got)
	}
	if got, want := assertFail(p, 0), "AssertionError [ERR_ASSERTION]: terms.md에 사업자 번호가 없다 at /w/repo/scripts/check-legal.mjs:42"; got != want {
		t.Fatalf("검사 스크립트 첫 실패:\n%q\n바람\n%q", got, want)
	}
}
