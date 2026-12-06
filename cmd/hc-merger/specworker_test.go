package main

import (
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/verified"
)

func TestSpecTryVerifiedReuse(t *testing.T) {
	// 기존 추측 시험 틀(specTest)을 재사용하지 않고 순수 단위 검증:
	// merger_trust_worker_verify=0이면 재사용 비활성
	oldRK := rk
	defer func() { rk = oldRK }()
	rk = map[string]string{"merger_trust_worker_verify": "0"}
	if trustWorkerVerify() {
		t.Fatal("merger_trust_worker_verify=0이면 trustWorkerVerify=false여야")
	}
	rk = map[string]string{"merger_trust_worker_verify": "1"}
	if !trustWorkerVerify() {
		t.Fatal("merger_trust_worker_verify=1이면 trustWorkerVerify=true여야")
	}
	c := &specCtx{refs: map[string]string{verified.Prefix + strings.Repeat("a", 40): "aaaa"}}
	if !hasVerifiedRefs(c) {
		t.Fatal("refs/herdr/verified/ 참조가 있으면 hasVerifiedRefs=true여야")
	}
	cEmpty := &specCtx{refs: map[string]string{"refs/hc-merger/spec/x": "bbbb"}}
	if hasVerifiedRefs(cEmpty) {
		t.Fatal("verified 참조가 없으면 hasVerifiedRefs=false여야")
	}
	m := &M{}
	if _, ok := m.specTryVerified(cEmpty, nil, time.Now().Unix()); ok {
		t.Fatal("빈 스텝·verified 없음이면 false여야")
	}
}
