package main

// 릴리스가 볼 기계 OS — 이번에 닿은 기계(machOS)에 예전에 닿아 안 OS(STATE/machine-os.tsv)를 더한다.
// 꺼진 리눅스 기계 하나 때문에 릴리스가 보류되고 기계마다 짓지 않게(2026-12-03 ht-backlog-lane-1203 1번),
// 자산 목록은 그 기계 접속에 따라 갈리지 않는다(R-218 — 한 번도 닿은 적 없는 기계만 보류).

import (
	"os"
	"sort"
	"strings"
)

func osMemFile() string { return STATE + "/machine-os.tsv" }

// memOS: 예전에 닿아 안 기계 OS(Darwin·Linux만) — 없으면(옛 판·처음) 빈 지도
func memOS() map[string]string {
	r := map[string]string{}
	b, _ := os.ReadFile(osMemFile())
	for _, l := range strings.Split(string(b), "\n") {
		if m, o, ok := strings.Cut(l, "\t"); ok && m != "" && (o == "Darwin" || o == "Linux") {
			r[m] = o
		}
	}
	return r
}

// knownOS: now(이번에 닿은 기계)가 앞서고, 기억에만 있는 기계는 그 OS. 합친 값을 다시 적는다(못 적어도 이번 실행은 그대로)
func knownOS(now map[string]string) map[string]string {
	r := memOS()
	for m, o := range now {
		r[m] = o
	}
	var ms []string
	for m := range r {
		ms = append(ms, m)
	}
	sort.Strings(ms)
	var sb strings.Builder
	for _, m := range ms {
		sb.WriteString(m + "\t" + r[m] + "\n")
	}
	tmp := osMemFile() + ".tmp"
	if os.WriteFile(tmp, []byte(sb.String()), 0o644) == nil {
		if err := os.Rename(tmp, osMemFile()); err != nil {
			warn("기계 OS 기억을 적지 못했다 (%v)", err)
		}
	}
	return r
}
