package main

import (
	"strings"
	"testing"
)

const fRuns = ".local/state/hc-lane/runs.tsv"

// runsLine: hc-lane runs.tsv 한 줄(13칸 — cmd/hc-lane runs.go runCols 차례)
func runsLine(at, mach, addr, cms, lane, role, cwd, model, effort string) string {
	return strings.Join([]string{at, mach, addr, cms, lane, role, "tc1", "/w/repo", cwd, model, effort, "/b/" + lane + "-run.md",
		"~/.claude/projects/" + strings.NewReplacer("/", "-", ".", "-").Replace(cwd) + "/"}, "\t")
}

// 실행 기록 줄이 runs 표로 들고(열쇠 = 실행 기계·주소·created_ms — 다른 기계가 모아 와도·두 번 넣어도 한 줄),
// who <레인>에 작업 기계·모델·대화 기록 줄과 감사 실행의 모델이 나온다. 착지 뒤 같은 이름의 실행은 그 착지에 안 붙는다
func TestRunsIngestWho(t *testing.T) {
	setup(t)
	fixtureState(t)
	ingestAll(t)
	work := runsLine("2026-12-02T00:00:00Z", "m1", "t1", "1790000000001", "lane-a", "작업", "/w/repo.wt/lane-a", "claude-opus-5-5", "high")
	aud := runsLine("2026-12-02T00:20:00Z", "m3", "t4", "1790000000002", "audit-a2", "감사", "/w/repo", "claude-opus-5-5", "xhigh")
	late := runsLine("2026-12-02T00:40:00Z", "m2", "t5", "1790000000003", "lane-a", "작업", "/w/repo.wt/lane-a", "claude-sonnet-5-5", "medium")
	in := "수집: 2/2대\nm1\t" + fRuns + "\t" + work + "\nm3\t" + fRuns + "\t" + aud + "\nm2\t" + fRuns + "\t" + late + "\n" +
		"ctl\t" + fRuns + "\t" + work + "\n" // 같은 실행을 다른 기계가 모아 옴
	for i := 0; i < 2; i++ {
		o, e, rc := call(t, in, "ingest")
		if rc != 0 {
			t.Fatalf("ingest: %d %s", rc, e)
		}
		want := "runs 3"
		if i == 1 {
			want = "새 줄 없음"
		}
		if !strings.Contains(o, want) {
			t.Errorf("ingest %d번째: %q가 없다: %s", i+1, want, o)
		}
	}
	o, _, rc := call(t, "", "ask", "SELECT machine, addr, lane, role, model, effort, cwd, transcript FROM runs ORDER BY at")
	if rc != 0 || !strings.Contains(o, "m1\tt1\tlane-a\t작업\tclaude-opus-5-5\thigh\t/w/repo.wt/lane-a\tm1:~/.claude/projects/-w-repo-wt-lane-a/") {
		t.Errorf("runs 표: %d\n%s", rc, o)
	}
	o, _, rc = call(t, "", "who", "lane-a")
	if rc != 0 {
		t.Fatalf("who: %d", rc)
	}
	for _, w := range []string{
		"작업 실행   m1 claude-opus-5-5·high · 대화 기록: m1:~/.claude/projects/-w-repo-wt-lane-a/ (시작 2026-12-02T00:00:00Z 근처)",
		"감사 실행   2차 m3 claude-opus-5-5·xhigh · 대화 기록: m3:~/.claude/projects/-w-repo/ (시작 2026-12-02T00:20:00Z 근처)",
	} {
		if !strings.Contains(o, w) {
			t.Errorf("who lane-a에 %q가 없다:\n%s", w, o)
		}
	}
	if strings.Contains(o, "claude-sonnet-5-5") || strings.Count(o, "작업 실행") != 1 {
		t.Errorf("착지 뒤 실행이 붙었거나 같은 실행이 두 번 나왔다:\n%s", o)
	}
	if o, _, _ = call(t, "", "who", "lane-b"); !strings.Contains(o, "작업 실행   실행 기록 없음") {
		t.Errorf("실행 기록 없는 착지:\n%s", o)
	}
	if o, _, _ = call(t, "", "who", "--json", "lane-a"); !strings.Contains(o, `"model": "claude-opus-5-5"`) {
		t.Errorf("who --json에 실행 기록이 없다:\n%s", o)
	}
}
