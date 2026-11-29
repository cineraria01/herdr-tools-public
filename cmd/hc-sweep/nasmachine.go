package main

// NAS 단계의 기계 이름(nas.go에서 떼어 냄 — 줄 수 예산)

import (
	"encoding/json"
	"os"
	"strings"
	"time"

	"herdr-tools/internal/verified"
)

// nasMachine: NAS 경로의 기계 이름 = hc 기계 이름. HC_LANE_MACHINE, 없으면 Tailscale 자기 이름(hc 이름을 Tailscale 이름과 같게 맞췄다 —
// 2026-11-24 sync-local-name). 호스트 이름은 hc 이름과 다른 기계가 있어 쓰지 않는다. 모르면 ""
func nasMachine(r runner) string {
	if m := os.Getenv("HC_LANE_MACHINE"); m != "" {
		if verified.MachineOK(m) {
			return m
		}
		return ""
	}
	ts := tsFind()
	if ts == "" {
		return ""
	}
	res := r(30*time.Second, nil, ts, "status", "--self", "--peers=false", "--json")
	var v struct{ Self struct{ DNSName string } }
	if res.err != nil || res.rc != 0 || json.Unmarshal([]byte(res.out), &v) != nil {
		return ""
	}
	m, _, _ := strings.Cut(strings.ToLower(v.Self.DNSName), ".")
	if !verified.MachineOK(m) {
		return ""
	}
	return m
}

// machineNote <실패>: 실패 알림 글의 「, 기계 <이름>」 조각. 띄우기 실패(kick)는 run() 전이라 이름을 아직 안 구했다 — 그때 구한다
// (2026-11-30 ht-alert-smalls — 리눅스 워커에서 「기계 이 기계」). 그래도 모르면 빈 값(사건의 기계 칸에 보낸 기계가 있다)
func (c *nasCtx) machineNote(failed bool) string {
	if c.machine == "" && failed {
		c.machine = nasMachine(c.r)
	}
	if c.machine == "" {
		return ""
	}
	return ", 기계 " + c.machine
}
