package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/upstream"
)

// ht-smalls-1129b 2: 점검은 그 기계 설치본으로 새 세션을 띄우니 설치본 판만 잰다 — 한 번 잰 뒤에는 점검을 띄울 때 살아 있던 다른 판 묶음을
// 띄우지 않고 바로 잴 수 없음으로(그 세션이 사는 동안만 보류). 아직 안 쟀으면 한 번, 설치본이 바뀌면(새 판 세션) 다시 잰다

// probeLoop: 대기열처럼 점검할 묶음이 있는 동안 점검을 띄운다 — n번째 점검은 설치본 insts[n](끝을 넘으면 마지막)을 재고, during은 첫 점검
// 도중에 한 번 돈다. 띄운 수
func probeLoop(t *testing.T, p string, during func(), insts ...string) int {
	t.Helper()
	n := 0
	for ; n < 10; n++ {
		r := loadUp(t, p)
		id, _ := r.Owed()
		if id == "" {
			return n
		}
		before := r.Live
		if during != nil && n == 0 {
			during()
		}
		var s sent
		probeApply("w1", p, before, upstream.ID(insts[min(n, len(insts)-1)], "0.1.22"), "pass", nil, s.rep(true))
	}
	t.Fatalf("점검이 끝나지 않음")
	return n
}

func TestUpstreamProbeOncePerInstall(t *testing.T) {
	var s sent
	tick := func(p string, clis ...string) { upstreamCheck("w1", p, false, upRun("hc 0.1.22"), clis, s.rep(true)) }
	// 판 넷(옛 세션들)·설치본 하나 → 1번(고치기 전 판은 묶음마다 한 번씩)
	p := filepath.Join(t.TempDir(), "upstream.json")
	tick(p, "2.0.0")
	tick(p, "2.0.0", "2.0.1", "2.0.2", "2.0.3")
	if n := probeLoop(t, p, nil, "2.0.3"); n != 1 {
		t.Fatalf("판 넷·설치본 하나: 띄움 %d번", n)
	}
	r := loadUp(t, p)
	for _, v := range []string{"2.0.0", "2.0.1", "2.0.2"} {
		if b := r.Bundles[upstream.ID(v, "0.1.22")]; !b.Skip {
			t.Fatalf("%s: 잴 수 없음 표시 %+v", v, b)
		}
	}
	if b := r.Bundles[upstream.ID("2.0.0", "0.1.22")]; b.State != upstream.Trusted {
		t.Fatalf("처음 기준은 믿음 그대로: %+v", b)
	}
	if _, held := r.Owed(); !held || r.Hold("2.0.1") == "" || r.Hold("2.0.3") != "" {
		t.Fatalf("옛 세션이 사는 동안만 보류")
	}
	// 같은 바퀴 두 번 → 더 띄우지 않음
	tick(p, "2.0.0", "2.0.1", "2.0.2", "2.0.3")
	if n := probeLoop(t, p, nil, "2.0.3"); n != 0 {
		t.Fatalf("두 번째 실행: 띄움 %d번", n)
	}
	// 설치본이 바뀜(새 판 세션이 보임) → 새 판에 1번
	tick(p, "2.0.1", "2.0.3", "2.0.4")
	if n := probeLoop(t, p, nil, "2.0.4"); n != 1 {
		t.Fatalf("설치본 바뀜: 띄움 %d번", n)
	}
	// 한 번도 안 잰 기계(처음 깔림에 판 둘) → 1번
	p = filepath.Join(t.TempDir(), "upstream.json")
	tick(p, "2.0.0", "2.0.1")
	if n := probeLoop(t, p, nil, "2.0.1"); n != 1 {
		t.Fatalf("안 잰 기계: 띄움 %d번", n)
	}
	// 판이 올라가는 순간 점검이 도는 중: 점검 도중 처음 보인 새 판은 잴 수 없음으로 두지 않는다(다음 점검이 잰다)
	p = filepath.Join(t.TempDir(), "upstream.json")
	tick(p, "2.0.0")
	tick(p, "2.0.0", "2.0.1")
	if n := probeLoop(t, p, func() { tick(p, "2.0.0", "2.0.1", "2.0.2") }, "2.0.1", "2.0.2"); n != 2 {
		t.Fatalf("도중에 올라감: 띄움 %d번(2.0.1 한 번·2.0.2 한 번)", n)
	}
	if b := loadUp(t, p).Bundles[upstream.ID("2.0.2", "0.1.22")]; b.Skip || b.State != upstream.Trusted {
		t.Fatalf("도중에 올라간 새 판은 잼: %+v", b)
	}
}

// 옛 꼴 기록(live·installed·unmeasurable 칸 없음): 깨지지 않고, 이미 통과한 묶음을 다시 띄우지 않는다
func TestUpstreamOldRecord(t *testing.T) {
	p := filepath.Join(t.TempDir(), "upstream.json")
	old := `{"hc":"0.1.22","last":"claude-2.0.1_hc-0.1.22","bundles":{` +
		`"claude-2.0.1_hc-0.1.22":{"state":"trusted","base":true,"seen":"x","probed":"y","result":"pass"}}}`
	if err := os.WriteFile(p, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	var s sent
	upstreamCheck("w1", p, false, upRun("hc 0.1.22"), []string{"2.0.1"}, s.rep(true))
	if n := probeLoop(t, p, nil, "2.0.1"); n != 0 || len(s) != 0 {
		t.Fatalf("옛 꼴: 띄움 %d번 %v", n, s)
	}
}

// 보기: 옛 꼴 기록(설치본 판 칸 installed 없음 — 칸이 생기기 전 판이 쓴 것)도 「설치본 -과 다름」을 보이지 않는다(ht-smalls-1129c).
// 칸 빔 + 점검이 잰 묶음 있음 → 가장 최근에 잰 묶음의 판 · 잰 묶음 없음 → 「설치본과 다름」. 기록 파일은 고쳐 쓰지 않는다(보기만)
func TestUpstreamPrintNoInst(t *testing.T) {
	for name, c := range map[string]struct{ json, want string }{
		"칸 빔 + 잰 묶음": {`{"hc":"0.1.22","bundles":{` +
			`"claude-2.0.0_hc-0.1.22":{"state":"trusted","seen":"x","probed":"2026-01-02T08:00:00+09:00","result":"pass"},` + // 글로는 더 커 보여도 더 이름
			`"claude-2.0.2_hc-0.1.22":{"state":"trusted","seen":"x","probed":"2026-01-02T00:00:00Z","result":"pass"},` +
			`"claude-2.0.1_hc-0.1.22":{"state":"pending","seen":"x","unmeasurable":true}}}`,
			"claude-2.0.1_hc-0.1.22: pending · 잴 수 없음(설치본 claude-2.0.2_hc-0.1.22과 다름 — 그 세션이 끝나면 사라짐)"},
		"칸 빔 + 잰 묶음 없음": {`{"hc":"0.1.22","bundles":{"claude-2.0.1_hc-0.1.22":{"state":"pending","seen":"x","unmeasurable":true}}}`,
			"claude-2.0.1_hc-0.1.22: pending · 잴 수 없음(설치본과 다름 — 그 세션이 끝나면 사라짐)"},
		"칸 있음": {`{"hc":"0.1.22","installed":"claude-2.0.3_hc-0.1.22","bundles":{` +
			`"claude-2.0.2_hc-0.1.22":{"state":"trusted","seen":"x","probed":"2026-01-02T00:00:00Z","result":"pass"},` +
			`"claude-2.0.1_hc-0.1.22":{"state":"pending","seen":"x","unmeasurable":true}}}`,
			"claude-2.0.1_hc-0.1.22: pending · 잴 수 없음(설치본 claude-2.0.3_hc-0.1.22과 다름 — 그 세션이 끝나면 사라짐)"},
	} {
		p := filepath.Join(t.TempDir(), "upstream.json")
		os.WriteFile(p, []byte(c.json), 0o644)
		rd, w, _ := os.Pipe()
		o := os.Stdout
		os.Stdout = w
		upstreamPrint(p)
		os.Stdout = o
		w.Close()
		b, _ := io.ReadAll(rd)
		if !strings.Contains(string(b), c.want) || strings.Contains(string(b), "설치본 -") {
			t.Errorf("%s:\n%s", name, b)
		}
		if after, _ := os.ReadFile(p); string(after) != c.json {
			t.Errorf("%s: 기록 파일이 바뀜", name)
		}
	}
}

// 보기: 잴 수 없는 묶음은 「점검 - -」(안 잰 것)과 구별되게
func TestUpstreamPrintUnmeasurable(t *testing.T) {
	var s sent
	p := filepath.Join(t.TempDir(), "upstream.json")
	upstreamCheck("w1", p, false, upRun("hc 0.1.22"), []string{"2.0.0"}, s.rep(true))
	upstreamCheck("w1", p, false, upRun("hc 0.1.22"), []string{"2.0.0", "2.0.1", "2.0.2"}, s.rep(true))
	probeLoop(t, p, nil, "2.0.2")
	rd, w, _ := os.Pipe()
	o := os.Stdout
	os.Stdout = w
	rc := upstreamPrint(p)
	os.Stdout = o
	w.Close()
	b, _ := io.ReadAll(rd)
	out := string(b)
	t.Log("\n" + out)
	if rc != 1 || !strings.Contains(out, "claude-2.0.1_hc-0.1.22: pending · 잴 수 없음(설치본 claude-2.0.2_hc-0.1.22과 다름 — 그 세션이 끝나면 사라짐)") ||
		!strings.Contains(out, "claude-2.0.2_hc-0.1.22: trusted · 점검 pass") {
		t.Fatalf("보기 글:\n%s", out)
	}
}
