package main

import (
	"os"
	"path/filepath"
	"testing"
)

// hc()가 자격증명 보호를 위해 argv를 지워도 HC_LANE_JOB만 lane_job으로 챙겨 runKey가 실제 실행 열쇠를 돌려준다
func TestHCSweepPreservesLaneJobAfterStrippingArgv(t *testing.T) {
	bin := t.TempDir()
	fake := filepath.Join(bin, "hc")
	script := "#!/bin/sh\n" +
		`printf '{"address":"t9","state":"live","pid":1,"created_ms":1700000000000,"argv":["env","SECRET_TOKEN=xxx","HC_LANE_JOB=job-custom-42","claude"]}\n'` + "\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	m, err := hc("get", "t9")
	if err != nil {
		t.Fatalf("hc get 실패: %v", err)
	}
	if _, hasArgv := m["argv"]; hasArgv {
		t.Fatal("보안상 argv는 지워져야 한다")
	}
	if got := runKey(m); got != "job-custom-42" {
		t.Fatalf("runKey = %q, 기대 job-custom-42", got)
	}
}
