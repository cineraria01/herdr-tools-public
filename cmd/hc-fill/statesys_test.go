package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/opsstate"
)

// fakeHCGets: 주소마다 그 hc get 응답(json)을 돌려주는 가짜 hc — 없는 주소는 빈 객체 없이 실패
func fakeHCGets(t *testing.T, gets map[string]string) {
	t.Helper()
	d := t.TempDir()
	for a, j := range gets {
		if err := os.WriteFile(d+"/get-"+a+".json", []byte(j), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sc := "#!/bin/sh\n[ \"$1\" = get ] || exit 2\nexec cat \"" + d + "/get-$2.json\"\n"
	if err := os.WriteFile(d+"/hc", []byte(sc), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
}

// 며칠씩 열어 둔 지휘·사람 세션(kind agent)은 「작업 중 8일째」가 아니라 지금 상태가 이어진 시간(hc status_ms)과 연 지(created_ms)를 따로.
// status_ms가 없으면 상태 시간은 모름, 연 지는 보임. 대기열 레인 줄은 전처럼 띄운 때(since = created_ms)
func TestWorkAgentStatusAge(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir()) // 지휘 기록 없음 — 이름은 폴더 이름
	ol := LOCAL
	t.Cleanup(func() { LOCAL = ol })
	LOCAL = "here"
	now := time.Now()
	opened, changed := now.Add(-8*24*time.Hour-time.Hour).UnixMilli(), now.Add(-2*time.Minute-5*time.Second).UnixMilli()
	get := func(a, extra string) string {
		return fmt.Sprintf(`{"address":%q,"created_ms":%d,"cwd":"/","state":"live","status":{"app":"claude-code","state":"working"}%s}`, a, opened, extra)
	}
	fakeHCGets(t, map[string]string{
		"t1": get("t1", fmt.Sprintf(`,"status_ms":%d`, changed)),
		"t2": get("t2", ""), // status_ms 없음
		"t3": get("t3", fmt.Sprintf(`,"status_ms":%d,"name":"ht-a"`, changed)),
	})
	s := opsstate.State{At: now, Machines: []opsstate.Machine{{Name: "here", Reach: "ok"}},
		Lanes: []opsstate.Lane{{Name: "ht-a", Machine: "here", Stage: "작업 중(working)", Kind: kWork}}}
	terms := []hcjson.Terminal{
		{Address: "t1", State: "live", Cwd: "/u/app-one", Status: "working"},
		{Address: "t2", State: "live", Cwd: "/u/app-two", Status: "blocked"},
		{Address: "t3", State: "live", Name: "ht-a", HasName: true, Status: "working"},
		{Address: "t4", State: "live", Cwd: "/u/app-three", Status: "idle"}, // 쉬는 세션 — 「작업 중」으로 안 나온다
	}
	stateSys(&s, map[string]loadRec{}, terms, true, &opsstate.Source{Name: "hc"})
	ws := map[string]opsstate.Work{}
	for _, w := range s.Machines[0].Work {
		ws[w.Name] = w
	}
	a, b, l := ws["app-one (t1)"], ws["app-two (t2)"], ws["ht-a"]
	if len(ws) != 3 || a.Kind != "agent" || b.Kind != "agent" || l.Kind != "lane" {
		t.Fatalf("하는 일(쉬는 세션 뺌): %+v", s.Machines[0].Work)
	}
	if a.Since == nil || a.Since.UnixMilli() != changed || a.Opened == nil || a.Opened.UnixMilli() != opened {
		t.Fatalf("agent since = status_ms · opened = created_ms: %+v", a)
	}
	if got := opsstate.WorkAge(a, now); got != "2분째 · 연 지 8일" {
		t.Errorf("agent 시간: %q", got)
	}
	if got := opsstate.WorkAge(b, now); b.Since != nil || got != "모름 · 연 지 8일" {
		t.Errorf("status_ms 없는 agent: %+v %q", b, got)
	}
	// 레인 줄은 지금과 같은 출력 — since는 띄운 때, 레인 절은 「n째(띄운 뒤)」
	if l.Since == nil || l.Since.UnixMilli() != opened || l.Opened == nil || opsstate.WorkAge(l, now) != "193시간00분째" {
		t.Fatalf("레인 줄: %+v %q", l, opsstate.WorkAge(l, now))
	}
	var hb bytes.Buffer
	if err := opsstate.Human(&hb, s); err != nil {
		t.Fatal(err)
	}
	h := hb.String()
	for _, want := range []string{"일 app-one (t1) · 작업 중 · 2분째 · 연 지 8일", "일 app-two (t2) · 막힘 · 모름 · 연 지 8일",
		"일 ht-a · 작업 중(working) · 193시간00분째", "ht-a  here  작업 중(working)  193시간00분째(띄운 뒤)"} {
		if !strings.Contains(h, want) {
			t.Errorf("사람 표에 %q 없음:\n%s", want, h)
		}
	}
	// json 칸 이름: since(지금 단계가 시작된 때)·opened(터미널을 만든 때)
	j, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(j, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["since"]; !ok {
		t.Errorf("since 칸 없음: %s", j)
	}
	if _, ok := m["opened"]; !ok {
		t.Errorf("opened 칸 없음: %s", j)
	}
}
