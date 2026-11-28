package main

// ht-smalls-1129b 1: hc-sweep 실물 점검(docs/hc-sweep/upstream.md)은 점검용 세션을 hc-lane --read로 띄우고 끝나면 hc kill로 닫는다.
// 그 세션은 끝 보고를 한 적이 없어, 부모(점검을 띄운 --rm 터미널)가 먼저 사라지면 「뜻밖의 종료(finished)」가 판단 필요로 갔다.
// 점검이 닫기 전에 그 터미널 이름으로 끝 보고(완료)를 한 번 적으면 한 문이 지금 규칙(끝 보고 뒤 닫힘은 조용)대로 넘긴다 — 표에 줄을 더하지 않는다

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/events"
	"herdr-tools/internal/hcjson"
)

func TestProbeEndQuiet(t *testing.T) {
	bin := t.TempDir() // 부모 조회(hc get)는 모름 — 실제로 부모 --rm 터미널은 이미 사라졌다
	if err := os.WriteFile(filepath.Join(bin, "hc"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	mk := func() *ev {
		d := t.TempDir()
		recLanes(t, d, "t9\tupstream-probe-agent\t-\tread")
		js := `{"terminals":[{"address":"t9","name":"upstream-probe-agent","state":"finished","status":null,"turn":2,"parent":"t8","reason":"killed","cwd":"/tmp/upstream-probe.x"}]}`
		l, err := hcjson.ParseList([]byte(js))
		if err != nil {
			t.Fatal(err)
		}
		return &ev{ed: d, cur: filepath.Join(d, "cur"), all: true, tls: l, lsok: true}
	}
	if s := stopLanes(mk().stopped(nil, nil)); !strings.Contains(s["upstream-probe-agent"], "뜻밖의 종료(finished)") {
		t.Fatalf("끝 보고가 없으면 지금처럼 뜻밖의 종료: %q", s["upstream-probe-agent"])
	}
	// 점검이 적는 끝 보고(cmd/hc-sweep probeClose — hc-lane report 완료 - <글> --name upstream-probe-agent, HC_TERMINAL_ID=그 세션)
	end := events.Event{Time: "2026-11-29T05:40:00Z", Machine: "w1", Term: "t9", Lane: "upstream-probe-agent", State: "완료", SHA: "-",
		Msg: "실물 점검용 세션 — 점검이 닫음", Turn: "2", To: "-", Run: "t9@1", Owner: "-"}.Record()
	if s := stopLanes(mk().stopped([]string{end}, nil)); s["upstream-probe-agent"] != "" {
		t.Fatalf("끝 보고 뒤 닫힘은 조용: %q", s["upstream-probe-agent"])
	}
	if k := classify(events.Cols(end)); k.br == brNow {
		t.Fatalf("끝 보고 자체는 판단 필요가 아니다: %s %s", k.name, k.br)
	}
}
