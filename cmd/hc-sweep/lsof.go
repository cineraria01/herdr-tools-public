package main

// 임시 찌꺼기 쓸기·NAS·쉼 판정·작업 트리 정리가 묻는 lsof(disk.go에서 뗌). 인자·출력 읽기는 internal/holders 한 곳(hc-lane clean의 지우기
// 직전 확인과 같은 판정 — 2026-12-02 ht-lane-stop-first). 비용은 출력이 아니라 내 프로세스·fd 열거에 있다(2026-11-25 ht-sweep-lsof 실측:
// 후보만 +D로 물어도, cwd만 물어도 전체를 묻는 것과 걸린 시간이 같다) — 그래서 한 번에 묻고, 느린 기계는 상한 sweep.lsof_secs로 맞춘다

import (
	"fmt"
	"time"

	"herdr-tools/internal/holders"
)

// lsofPath·lsofArgs: internal/holders 그대로(이 꾸러미 시험이 이 이름으로 본다)
func lsofPath() string   { return holders.Path() }
func lsofArgs() []string { return holders.Args() }

// openPaths: 살아 있는 프로세스가 연 경로 집합. 실패(상한 limit 넘김 포함)·온전하지 않은 출력이면 nil(삭제 보류 — holders.Parse)
func openPaths(r runner, limit time.Duration) map[string]bool {
	by := openBy(r, limit)
	if by == nil {
		return nil
	}
	m := map[string]bool{}
	for p := range by {
		m[p] = true
	}
	return m
}

// openBy: openPaths와 같은 읽기로 경로마다 그 경로를 연 프로세스들(pid) — 누가 쥐었는지 기록할 때(stopfirst.go). 실패면 nil
func openBy(r runner, limit time.Duration) map[string][]string {
	res := r(limit, nil, lsofPath(), lsofArgs()...)
	if res.err != nil || res.rc != 0 {
		return nil
	}
	return holders.Parse(res.out)
}

// lsofLimit: lsof 한 번의 상한(설정 sweep.lsof_secs, 기본 60초). 양수가 아니면 그렇다고 찍고 60초 — 상한 없이 돌지도, 쓸기를 끄지도 않는다
func lsofLimit(v string, ok bool) time.Duration {
	if ok {
		if d, good := holders.Limit(v); good {
			return d
		}
		if v != "" {
			fmt.Printf("디스크 쓸기: sweep.lsof_secs 값이 양수가 아님(%s) — 60초로\n", v)
		}
	}
	return holders.DefaultLimit
}
