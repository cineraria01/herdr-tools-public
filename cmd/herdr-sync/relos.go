package main

// 릴리스가 볼 기계 OS — 이번에 닿은 기계(machOS)에 예전에 닿아 안 OS(기계 OS 등록부 internal/machineos — 옛 STATE/machine-os.tsv는 그
// 꾸러미가 읽어 넘긴다)를 더한다. 꺼진 리눅스 기계 하나 때문에 릴리스가 보류되고 기계마다 짓지 않게(2026-12-03 ht-backlog-lane-1203 1번),
// 자산 목록은 그 기계 접속에 따라 갈리지 않는다(R-218 — 한 번도 닿은 적 없는 기계만 보류).

import (
	"context"

	"herdr-tools/internal/machineos"
)

// memOS: 예전에 닿아 안 기계 OS(Darwin·Linux만 — 릴리스 자산은 이 둘) — 없으면(처음) 빈 지도
func memOS() map[string]string {
	r := map[string]string{}
	for m, o := range machineos.Known() {
		if o == machineos.Darwin || o == machineos.Linux {
			r[m] = o
		}
	}
	return r
}

// knownOS: now(이번에 닿은 기계 — 조회의 uname, 양성 확인)를 등록부에 적고, now가 앞서며 등록부에만 있는 기계는 그 OS(못 적어도 이번 실행은 그대로)
func knownOS(now map[string]string) map[string]string {
	if err := machineos.Note(context.Background(), now); err != nil {
		warn("기계 OS 등록부를 적지 못했다 (%v)", err)
	}
	r := memOS()
	for m, o := range now {
		r[m] = o
	}
	return r
}
