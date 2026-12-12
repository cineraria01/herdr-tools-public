package main

// 감사 1차 보완(2026-12-12 ht-audit-fix-1212 H3): 원격 단계의 Claude 신뢰 넣기만 실패했으면(원격 종료 5) 「끊김」으로 멈추지 않고 뒤
// 단계(저장소 읽기·워커 연결·CodeGraph·체크리스트)를 이어 하고, 끝에 ✗ 줄과 함께 실패(1)로 센다

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	wm "herdr-tools/internal/workermac"
)

func TestFixHbTrustContinues(t *testing.T) {
	fakeSetup(t)
	ctx := context.Background()
	t.Setenv("HC_LS", `{"machines":[{"name":"w1"}]}`)
	t.Setenv("SSH_BODY_RC", "5")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	rc := setup(ctx, &wm.Config{Ctx: ctx}, opts{m: "w1", slots: "1", dry: true}, "", "20261212")
	os.Stdout = old
	w.Close()
	out := <-done
	if rc != 1 {
		t.Errorf("신뢰 넣기 실패인데 rc %d — 1이어야", rc)
	}
	// 가짜 ssh는 bash -c 본문마다 같은 종료라 CodeGraph 단계도 5로 끝난다(그 단계의 「끊김」은 이 시험 밖) — 원격 자동 단계만 본다
	if strings.Contains(out, "원격 자동 단계 끊김") || !strings.Contains(out, "CodeGraph") || !strings.Contains(out, "사람 몫") || !strings.Contains(out, "✗ Claude 첫 실행·신뢰") {
		t.Errorf("뒤 단계·체크리스트를 이어 하고 끝에 ✗ 줄이어야:\n%s", out)
	}
}
