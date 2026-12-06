package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestDeployAutoTickCatchupAndCooldown(t *testing.T) {
	dhFx(t)
	oldRun, oldCD := deployAutoRun, deployAutoCooldown
	defer func() { deployAutoRun, deployAutoCooldown = oldRun, oldCD }()
	deployAutoCooldown = 15 * time.Minute

	var calls [][]string
	deployAutoRun = func(name string, ms []string, _ time.Time) error {
		calls = append(calls, append([]string{name}, ms...))
		return nil
	}
	now := time.Now().Add(20 * time.Minute) // deploy_grace(5분) 지난 뒤

	// 기본(deploy_auto_catchup=0)이면 돌지 않는다
	deployAutoTick(now)
	if len(calls) != 0 {
		t.Fatalf("기본 0인데 호출됨: %v", calls)
	}

	// deploy_auto_catchup=1: 밀린 기계 m에 대해 on-land deploy 호출
	confLines = append(confLines, "deploy_auto_catchup 1")
	deployAutoTick(now)
	if len(calls) != 1 || strings.Join(calls[0], ",") != "deploy,m" {
		t.Fatalf("밀린 기계 m 호출 기대, 실제: %v", calls)
	}

	// 쿨다운(15분) 안에는 다시 호출하지 않는다
	deployAutoTick(now.Add(5 * time.Minute))
	if len(calls) != 1 {
		t.Fatalf("쿨다운 안 재호출됨: %v", calls)
	}

	// 쿨다운 지나면 다시 호출
	deployAutoTick(now.Add(16 * time.Minute))
	if len(calls) != 2 {
		t.Fatalf("쿨다운 뒤 재호출 기대, 실제: %v", calls)
	}

	// deployHold(착지 직후 head 갱신) 중이면 호출하지 않는다
	head := onlandDir() + "/deploy.head"
	if err := os.WriteFile(head, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deployAutoTick(time.Now().Add(1 * time.Minute))
	if len(calls) != 2 {
		t.Fatalf("deployHold 중 호출됨: %v", calls)
	}
}
