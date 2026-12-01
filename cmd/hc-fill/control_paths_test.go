package main

// 넘기기 — 받는 기계 판(재감사 2-바)과 묶음 안 대기열 폴더 절대 경로(재감사 2-가·대기열 M18)

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// 받는 기계 hc-fill이 넘겨받기를 모르는 판(--version handoff에 약속 글 없음)이면 넘기지 않는다 — 종료 1·받는 쪽 그대로. dry-run은 그 까닭을
// 찍는다. 옛 판이 control 명령을 보낸 기계로 되넘겨 새 판 답을 돌려줘도 속지 않는다(가짜 옛 판 ctlPeerBin, 감사 atpc7w1 중간 1)
func TestControlHandoffOldPeer(t *testing.T) {
	src, dst := ctlSetup(t)
	ctlPeerBin(t, dst+"/.local/bin", "") // 그 기계만 옛 판(PATH 앞 ~/.local/bin)
	before := ctlFiles(t, src)
	out := captured(t, func() { ctlHandoff("ctl1", true) })
	if !strings.Contains(out, "넘겨받기를 모르는 판") || !strings.Contains(out, "실제 넘기기는 거절된다") {
		t.Errorf("dry-run이 받는 기계 판을 말하지 않는다:\n%s", out)
	}
	var rc int
	se := ctlStderr(t, func() { rc = ctlHandoff("ctl1", false) })
	if rc != 1 || !strings.Contains(se, "넘겨받기를 모르는 판") {
		t.Fatalf("옛 판 받는 기계: 종료 %d(1이어야), 글: %s", rc, se)
	}
	if _, err := os.Stat(dst + "/.local/share"); err == nil {
		t.Errorf("받는 쪽에 대기열 상태가 생겼다")
	}
	if now := ctlFiles(t, src); len(now) != len(before) || ctlMark() != "" {
		t.Errorf("이 기계 상태가 바뀌었다(파일 %d → %d, 표식 %q)", len(before), len(now), ctlMark())
	}
	// 받는 기계에 못 물음 — 모름 75
	t.Setenv("FAKE_EXEC_FAIL", "1")
	if rc := ctlHandoff("ctl1", false); rc != 75 {
		t.Errorf("받는 기계를 못 물음: 종료 %d, 75여야", rc)
	}
}

// 집이 다른 기계로 넘기면 묶음 안 대기열 폴더 경로(대기열 지시문 칸·쓰기 소유 지시문 칸·운영 에이전트 실행 폴더)가 받는 기계 DATA를
// 가리키고 그 파일이 그 자리에 있다. 되돌리면 처음 바이트로(경로도 다시 이 기계 DATA)
func TestControlHandoffPaths(t *testing.T) {
	src, dst := ctlSetup(t)
	oldData := DATA
	c := strings.Split(ctlQRow("bare", "here", "-", "-", "t5"), "\t")
	c[qProj-1], c[qBrief-1] = "app", oldData+"/briefs/added/x.md"
	q := strings.Join(c, "\t")
	own := "bare\tapp\there\tt5\t2026-12-01T00:00:00Z\t" + oldData + "/briefs/added/x.md\t,,\t-\n"
	st, _ := json.MarshalIndent(oaState{Run: &oaRun{ID: "oa1", Addr: "-", Dir: oldData + "/ops-agent/oa1"}}, "", "  ")
	ctlWrite(t, DATA+"/queue.tsv", q+"\n")
	ctlWrite(t, DATA+"/own.tsv", own)
	ctlWrite(t, DATA+"/ops-agent/state.json", string(st)+"\n")
	before := map[string]string{}
	for _, n := range []string{"queue.tsv", "own.tsv", "ops-agent/state.json"} {
		before[n] = ctlRead(t, DATA+"/"+n)
	}
	out := captured(t, func() { ctlHandoff("ctl1", true) })
	newData := dst + "/.local/share/hc-fill"
	if !strings.Contains(out, "경로: 묶음 안 "+oldData+"/… → "+newData+"/…") {
		t.Errorf("dry-run이 경로 고침을 말하지 않는다:\n%s", out)
	}
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Fatalf("넘김 종료 %d", rc)
	}
	gq := ctlRead(t, newData+"/queue.tsv")
	if !strings.Contains(gq, "\t"+newData+"/briefs/added/x.md\t") || strings.Contains(gq, oldData) {
		t.Errorf("받은 대기열 지시문 칸: %q", gq)
	}
	if b := ctlRead(t, newData+"/briefs/added/x.md"); b != "지시문 aaaa\n" {
		t.Errorf("받는 기계 그 경로에 지시문이 없다: %q", b)
	}
	if g := ctlRead(t, newData+"/own.tsv"); !strings.Contains(g, "\t"+newData+"/briefs/added/x.md\t") {
		t.Errorf("받은 own.tsv: %q", g)
	}
	if g := ctlRead(t, newData+"/ops-agent/state.json"); !strings.Contains(g, `"dir": "`+newData+`/ops-agent/oa1"`) {
		t.Errorf("받은 운영 에이전트 상태: %s", g)
	}
	// 되돌리기 — 받은 기계에서 반대로, 경로는 다시 이 기계 DATA
	t.Setenv("FAKE_HOME", src)
	t.Setenv("FAKE_MLS", `{"machines":[{"name":"here","state":"connected"}]}`)
	ctlAt(t, dst, "ctl1")
	if rc := ctlHandoff("here", false); rc != 0 {
		t.Fatalf("되돌림 종료 %d", rc)
	}
	for n, want := range before {
		if got := ctlRead(t, oldData+"/"+n); got != want {
			t.Errorf("되돌린 %s가 처음과 다르다:\n%q\n처음 %q", n, got, want)
		}
	}
}
