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

// 하는 일 판정 한 곳(ht-board-busy-truth, 2026-12-03 사용자 「쉬는중이라고 나오면서 90% 돌아가서 병합중이거나」): 레인 터미널이 0이어도
// (b) 병합기 기록이 그 기계에 맡긴 검증(추측·워커 착지 — 기다리는 대상의 기계, 병합기 기계 착지)은 「병합 검증」 일 — 이름은 그 묶음 레인,
// (c) 기록에 대상이 없어도 그 기계가 센 병합기 검증 수가 남으면 「병합 검증 n개(대상 모름)」. 주소가 이번 hc ls에 있으면 그 터미널 줄 하나만
func TestStateSysMergeRecordWork(t *testing.T) {
	fakeHC(t)
	ol := LOCAL
	t.Cleanup(func() { LOCAL = ol })
	LOCAL = "here"
	one, two := 1, 2
	s := opsstate.State{
		Machines: []opsstate.Machine{{Name: "here", Reach: "ok"}, {Name: "w1", Reach: "ok", Verifies: &one, MergeVerifies: &one},
			{Name: "w2", Reach: "ok", Verifies: &one, MergeVerifies: &one}, {Name: "w3", Reach: "ok", Verifies: &one, MergeVerifies: &one},
			{Name: "w4", Reach: "ok", Verifies: &two, MergeVerifies: &two}, {Name: "w5", Reach: "ok", Verifies: &one}},
		Merge: []opsstate.MergeLine{
			{Project: "p", Phase: "spec-wait", Host: "here", Members: []string{"ht-a", "ht-b"},
				Waits: []opsstate.MergeWait{{Machine: "w1", Role: "추측", AgeS: ptrI(360)}, {Machine: "w4", Addr: "w4/t9", Role: "몫 1/2"}}},
			{Project: "q", Phase: "land", Host: "w2", Landing: "ht-c", Members: []string{"ht-c"}, PhaseAgeS: ptrI(60)},
		}}
	terms := []hcjson.Terminal{{Address: "w4/t9", State: "live", Name: "spec-d0e16b05-1", HasName: true, Agent: "env"}}
	src := opsstate.Source{Name: "hc"}
	stateSys(&s, map[string]loadRec{}, terms, true, &src)
	ws := func(i int) []string {
		var o []string
		for _, w := range s.Machines[i].Work {
			o = append(o, w.Kind+"|"+w.Name+"|"+w.Stage)
		}
		return o
	}
	unk := "merge|병합 검증 1개(대상 모름)|병합기 기록에 대상 없음 — 부하 조각이 센 병합기 검증 수"
	want := [][]string{
		nil,
		{"merge|ht-a+ht-b|병합 검증 · 추측 (p)"},
		{"merge|ht-c|병합 검증 · 착지 (q)"},
		{unk},
		{"merge|ht-a+ht-b|병합 검증 · 몫 1/2 (p)", unk},
		nil, // 병합기 검증 수를 모르는 옛 판 워커의 검증 1 — 레인 검증일 수도 있어 병합 검증이라 적지 않는다
	}
	for i, w := range want {
		if got := ws(i); strings.Join(got, "\n") != strings.Join(w, "\n") {
			t.Errorf("%s 하는 일:\n got %q\nwant %q", s.Machines[i].Name, got, w)
		}
	}
	if w := s.Machines[1].Work; len(w) == 1 && (w[0].Since == nil || time.Since(*w[0].Since) < 359*time.Second || time.Since(*w[0].Since) > 400*time.Second) {
		t.Errorf("기록 기다림의 시작 = 기다린 나이 전: %+v", w[0].Since)
	}
	if src.Calls != 1 { // 기록에서 만든 줄은 터미널이 없어 hc get을 안 부른다(주소가 hc ls에 있는 몫 1/2만)
		t.Errorf("hc get 수: %d", src.Calls)
	}
}

// 화면 모양(web/board.css)은 index.html의 <style> 자리에 한 번 들어간다 — 표식이 남거나 모양이 빠지면 같은 모습이 아니다(바깥 자원 없음은 TestWebPage)
func TestWebPageCSSInlined(t *testing.T) {
	if strings.Contains(webPage, "/*BOARDCSS*/") || strings.Count(webPage, webCSS) != 1 || !strings.Contains(webHTML, "<style>\n/*BOARDCSS*/\n</style>") {
		t.Fatal("board.css가 <style> 자리에 한 번 들어가야")
	}
	for _, want := range []string{":root {", ".cpu.hot", ".mr .doing", "@media (max-width: 760px)"} {
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 모양 %q 없음", want)
		}
	}
}

// 아는 일 0 + CPU가 상황판 CPU 문턱(web_cpu_warn_pct — 막대가 노래지는 값과 같은 하나)을 넘으면 「바쁨 — 하는 일 모름」, 문턱 이하·못 잼은 빈 목록(쉬는 중)
func TestStateSysBusyUnknown(t *testing.T) {
	fakeHC(t)
	ol := LOCAL
	t.Cleanup(func() { LOCAL = ol })
	LOCAL = "here"
	thr := float64(knobInt("web_cpu_warn_pct"))
	s := opsstate.State{Machines: []opsstate.Machine{{Name: "hot", Reach: "ok"}, {Name: "cool", Reach: "ok"}, {Name: "edge", Reach: "ok"}, {Name: "unk", Reach: "ok"},
		{Name: "old", Reach: "ok"}, {Name: "ver", Reach: "ok", Sheet: &opsstate.Sheet{Level: opsstate.LvVerify, Why: "검증 1(레인)"}},
		{Name: "load", Reach: "ok", Sheet: &opsstate.Sheet{Level: opsstate.LvHot, Why: "코어당 4.27"}}}}
	now := time.Now().Unix()
	rec := func(cpu float64, at int64) loadRec {
		return loadRec{l: mLoad{Sys: sysM{Got: true, Up: 1, CPU: cpu, MemT: -1, MemF: -1, DiskT: -1, DiskF: -1, At: at}}}
	}
	recs := map[string]loadRec{"hot": rec(thr+7, now-60), "cool": rec(20, now-60), "edge": rec(thr, now-60), "unk": rec(-1, now-60),
		"old": rec(thr+7, now-3600), "ver": rec(20, now-60), "load": rec(20, now-60)}
	stateSys(&s, recs, nil, true, &opsstate.Source{Name: "hc"})
	h := s.Machines[0].Work
	if len(h) != 1 || h[0].Kind != "busy" || h[0].Name != "바쁨 — 하는 일 모름" || h[0].Stage != fmt.Sprintf("CPU %.0f%%", thr+7) {
		t.Fatalf("CPU 높음 + 아는 일 0: %+v", h)
	}
	// 한 장의 판정(ht-busy-sheet-users): 검증 중·바쁨은 아는 일이 0이어도 「쉬는 중」이 아니다 — 레인이 바로 돌리는 시험·부하 넘음
	for i, want := range map[int]string{5: "busy|검증 중 — 하는 일 모름|검증 1(레인)", 6: "busy|바쁨 — 하는 일 모름|코어당 4.27"} {
		if w := s.Machines[i].Work; len(w) != 1 || w[0].Kind+"|"+w[0].Name+"|"+w[0].Stage != want {
			t.Errorf("%s: %+v, want %s", s.Machines[i].Name, w, want)
		}
	}
	s.Machines = s.Machines[:5]
	for _, m := range s.Machines[1:] { // old: CPU가 문턱을 넘지만 한 시간 전 값 — 지금 바쁘다고 적지 않는다(값마다 나이 — S-4)
		if m.Work == nil || len(m.Work) != 0 {
			t.Errorf("%s: 쉬는 중(빈 목록)이어야: %+v", m.Name, m.Work)
		}
	}
	var hb bytes.Buffer
	if err := opsstate.Human(&hb, s); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("일 바쁨 — 하는 일 모름 · CPU %.0f%% · 모름", thr+7); !strings.Contains(hb.String(), want) {
		t.Errorf("사람 표에 %q 없음:\n%s", want, hb.String())
	}
}
