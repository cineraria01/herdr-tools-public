//go:build !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// 봐야 할 것 한 목록(ht-auto-handle, 2026-11-30): 상태 한 장 attention[]의 손댈 것 몫은 hc-fill advise(운영 에이전트가 보는 목록)와 같고,
// 기계 항목은 같은 문턱 손잡이로 — 손잡이 하나 바꾸면 함께 바뀐다. SSD 항목의 처리 상태는 기계 수치 조각이 읽은 hc-sweep 한 줄
func TestStateAttention(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"},{"name":"x","state":"connected"}]}`)
	now := time.Now()
	sys := sysM{Got: true, Up: 100, CPU: 5, MemT: 16 << 30, MemF: 8 << 30, DiskT: 245e9, DiskF: 20e9, At: now.Unix() - 30,
		Act: itoa(now.Unix()-600) + " done Go 캐시 31.0GB 줄임"}
	if err := os.WriteFile(DATA+"/load.tsv", []byte("m\t1.20\t12\t"+itoa(now.Unix()-30)+"\t1\t3\t-\t0\t0\t-\t2\t-\t0\t0"+sysCols(sys)+"\n"+
		"w\t30.00\t10\t"+itoa(now.Unix()-30)+"\t1\t3\t-\t0\t0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	look := func() (opsstate.State, map[string]opsstate.Attn) {
		s, f := stateCollectF(now)
		tr := opsstate.Trim(s, knobInt("state_done"))
		stateAttn(&tr, f, stateThresholds(), stateHandle(f))
		by := map[string]opsstate.Attn{}
		for _, a := range tr.Attention {
			by[a.Key] = a
		}
		return tr, by
	}
	tr, by := look()
	adv := adviseNow(now).Items
	n := 0
	for _, it := range adv {
		if a, ok := by[it.Key]; !ok || a.Text != it.Summary() {
			t.Errorf("hc-fill advise 항목 %s가 attention에 그대로 없음", it.Key)
		}
		n++
	}
	for _, a := range tr.Attention {
		if !strings.Contains(a.Key, ":") {
			t.Errorf("열쇠 없는 항목: %+v", a)
		}
	}
	a := by["ssd:m"]
	if a.Level != opsstate.LvCrit || a.Handling.State != opsstate.HDone || a.Handling.By != "hc-sweep" || a.Handling.What != "Go 캐시 31.0GB 줄임" {
		t.Fatalf("SSD 항목(8%%·20GB → 위험, hc-sweep 처리 줄 → done): %+v", a)
	}
	if len(tr.Attention) < n+1 {
		t.Fatalf("attention %d줄 < advise %d + 기계 1", len(tr.Attention), n)
	}
	var b bytes.Buffer
	if err := opsstate.JSON(&b, tr); err != nil || !strings.Contains(b.String(), `"attention":[`) || !strings.Contains(b.String(), `"recent_acts":[`) ||
		!strings.Contains(b.String(), `"handling":{"state":"done","by":"hc-sweep"`) {
		t.Fatalf("json 칸: %v %s", err, b.String())
	}
	// 손잡이 하나(위험 문턱) 바꾸면 같은 기계가 주의로 — 화면·hc-sweep·대기열이 같은 값을 읽는다
	for _, k := range [][]string{{"web_ssd_crit_pct", "5", "--why", "시험"}, {"web_ssd_crit_gb", "0", "--why", "시험"}} {
		if err := knobSet(k, now); err != nil {
			t.Fatal(err)
		}
	}
	knobOnce, knobES = sync.Once{}, nil
	if _, by := look(); by["ssd:m"].Level != opsstate.LvWarn {
		t.Fatalf("문턱을 바꾸면 등급도: %+v", by["ssd:m"])
	}
}

// 기계 수치 조각이 그 기계 hc-sweep 처리 한 줄(<상태>/hc-sweep/disk-act)을 sweepact 줄로 싣고 loadParse가 Sys.Act로 — 파일이 없으면 줄도 없다
func TestSysSnipSweepAct(t *testing.T) {
	d := t.TempDir()
	run := func() mLoad {
		c := exec.Command("sh", "-c", sysOnlySnip)
		c.Env = append(os.Environ(), "XDG_STATE_HOME="+d)
		out, err := c.Output()
		if err != nil {
			t.Fatal(err)
		}
		return loadParse(string(out))
	}
	if l := run(); !l.Sys.Got || l.Sys.Act != "" {
		t.Fatalf("파일 없음: %+v", l.Sys)
	}
	os.MkdirAll(d+"/hc-sweep", 0o755)
	os.WriteFile(d+"/hc-sweep/disk-act", []byte("1764480000 human 정리 뒤에도 여유 3.0GB — 사람이 정한다\n"), 0o644)
	if l := run(); l.Sys.Act != "1764480000 human 정리 뒤에도 여유 3.0GB — 사람이 정한다" {
		t.Fatalf("처리 줄: %q", l.Sys.Act)
	}
}

// 화면은 봐야 할 것을 따로 재지 않는다 — attention[]·처리 상태 꼬리·최근 자동 조치(읽기만, 조치 단추 없음)
func TestWebPageAttention(t *testing.T) {
	for _, want := range []string{"S.attention", "hdText(", `id="acts"`, "S.recent_acts", "최근 자동 조치", "사람이 정해야 함", "자동 처리 중", "처리됨"} {
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 %q 없음", want)
		}
	}
	for _, bad := range []string{"C.ssd_crit_gb * 1e9", "x.notes", "S.notable", "<form"} {
		if strings.Contains(webPage, bad) {
			t.Errorf("화면이 따로 판정하거나 조치함: %q", bad)
		}
	}
	// 바꾸는 요청은 기계 조정 하나(POST /api/machine — ht-web-machine-ctl, 명령줄 hc-fill machine과 같은 길)뿐
	if n := strings.Count(webPage, `method: "POST"`); n != 1 || !strings.Contains(webPage, `fetch("/api/machine", { method: "POST"`) {
		t.Errorf("POST가 기계 조정 말고도 있음: %d", n)
	}
}
