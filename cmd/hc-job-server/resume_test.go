package main

import "testing"

// 2026-12-07 전수조사(ht-full-audit-fix) 44: 재개 스크립트의 세션 ID — 「--resume "$SID"」처럼 빈 칸에 먼저 걸려 뒤의 진짜 ID를 놓치지 않는다
// (옛 판 `([0-9a-f-]*)`는 빈 값에 걸려 세션 없음으로 보고, hc 밖에서 같은 세션이 돌아도 다시 띄웠다)
func TestResumeIDSkipsEmpty(t *testing.T) {
	for in, want := range map[string]string{
		"#!/bin/sh\n# claude --resume \"$SID\"\nexec claude --resume 0a1b2c3d-4e5f\n": "0a1b2c3d-4e5f",
		"exec claude --resume deadbeef-0000 -p x\n":                                   "deadbeef-0000",
		"exec claude --resume \"$1\"\n":                                               "",
	} {
		got := ""
		if m := resumeRe.FindSubmatch([]byte(in)); m != nil {
			got = string(m[1])
		}
		if got != want {
			t.Errorf("%q → %q, 바람 %q", in, got, want)
		}
	}
}
