package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/opsstate"
)

// ht-cross-model-bus 3절: hc get 인자(status.app·foreground.argv·argv)에서 회사·모델·추론
func TestTermModel(t *testing.T) {
	for _, c := range []struct {
		name, raw string
		want      opsstate.RunModel
	}{
		{"claude 풀 래퍼(node 전경)", `{"status":{"app":"claude-code","state":"working"},"foreground":{"argv":["/x/node","/x/pool.js","run","--","--model","claude-opus-5-5","--effort","high","일"],"pid":2}}`,
			opsstate.RunModel{Agent: "claude", Model: "claude-opus-5-5", Effort: "high"}},
		{"모델 인자 없는 teamagy", `{"argv":["zsh","-c","source ~/.zshrc; exec teamagy run -- 일"]}`, opsstate.RunModel{Agent: "agy"}},
		{"codex -m·-c 추론", `{"argv":["teamcodex","run","--","-c","model_reasoning_effort=medium","-m","gpt-6-astra"]}`,
			opsstate.RunModel{Agent: "codex", Model: "gpt-6-astra", Effort: "medium"}},
		{"모름", `{"argv":["zsh","-l"]}`, opsstate.RunModel{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var raw map[string]json.RawMessage
			if err := json.Unmarshal([]byte(c.raw), &raw); err != nil {
				t.Fatal(err)
			}
			if got := termModel(hcjson.Terminal{Raw: raw}); got != c.want {
				t.Fatalf("%+v, 바람 %+v", got, c.want)
			}
		})
	}
}

// 살아 있는 터미널 값 + 정리된 레인의 runs.tsv 기록 → lanes[]·machines[].work[]·landed_today[]의 agent·model·effort·audit_*
func TestStateModels(t *testing.T) {
	setData(t)
	st := t.TempDir()
	t.Setenv("XDG_STATE_HOME", st)
	ol := LOCAL
	t.Cleanup(func() { LOCAL = ol })
	LOCAL = "here"
	if err := os.MkdirAll(st+"/hc-lane", 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(lane, role, model, effort, tr string) string {
		return strings.Join([]string{"2026-12-07T00:00:00Z", "m1", "m1/t5", "1", lane, role, "t0", "/r", "/r", model, effort, "/b", tr}, "\t") + "\n"
	}
	wr(t, st+"/hc-lane/runs.tsv", run("ht-b", "작업", "claude-opus-5-5", "high", "~/.claude/projects/x/")+
		run("audit-a8", "감사", "claude-opus-5-5", "high", "~/.claude/projects/x/")+
		run("audit-a9", "감사", "gpt-6-astra", "high", "~/.codex/sessions/"))
	au := func(id, lane string) string {
		f := make([]string, 17)
		for i := range f {
			f[i] = "-"
		}
		f[0], f[1] = id, lane
		return strings.Join(f, "\t") + "\n"
	}
	wr(t, AT, au("a8", "ht-b")+au("a9", "ht-b"))
	fakeHCGets(t, map[string]string{
		"t3": `{"address":"t3","created_ms":1,"cwd":"/","name":"ht-a","state":"live","status":{"app":"antigravity","state":"working"},"argv":["teamagy","run","--","--model","g3-pro"]}`,
	})
	s := opsstate.State{At: time.Now(), Machines: []opsstate.Machine{{Name: "here", Reach: "ok"}},
		Lanes:       []opsstate.Lane{{Name: "ht-a", Machine: "here", Kind: kWork}, {Name: "ht-b", Machine: "m1", Kind: "merge"}},
		LandedToday: []opsstate.Landed{{Lane: "ht-b"}}}
	terms := []hcjson.Terminal{{Address: "t3", State: "live", Name: "ht-a", HasName: true, Status: "working", Agent: "antigravity"}}
	stateSys(&s, map[string]loadRec{}, terms, true, &opsstate.Source{Name: "hc"})
	stateModels(&s, nil)

	if w := s.Machines[0].Work; len(w) != 1 || w[0].RunModel != (opsstate.RunModel{Agent: "agy", Model: "g3-pro"}) {
		t.Fatalf("기계 하는 일 %+v", w)
	}
	if l := s.Lanes[0]; l.RunModel != (opsstate.RunModel{Agent: "agy", Model: "g3-pro"}) || l.AuditRun != (opsstate.AuditRun{}) {
		t.Errorf("살아 있는 레인 %+v", l.LaneModels)
	}
	// 터미널이 정리된 레인도 실행 기록으로 — 감사는 뒤 차수(a9, codex)
	l := s.Lanes[1]
	if l.RunModel != (opsstate.RunModel{Agent: "claude", Model: "claude-opus-5-5", Effort: "high"}) ||
		l.AuditRun != (opsstate.AuditRun{AuditAgent: "codex", AuditModel: "gpt-6-astra", AuditEffort: "high"}) {
		t.Errorf("정리된 레인 %+v", l.LaneModels)
	}
	if s.LandedToday[0].Agent != "claude" {
		t.Errorf("오늘 착지 %+v", s.LandedToday[0])
	}
	b, err := json.Marshal(s.Lanes[1])
	if err != nil || !strings.Contains(string(b), `"agent":"claude","model":"claude-opus-5-5","effort":"high","audit_agent":"codex"`) {
		t.Errorf("json 칸 %s %v", b, err)
	}
	if b, _ := json.Marshal(opsstate.Lane{Name: "x"}); strings.Contains(string(b), "agent") {
		t.Errorf("모르면 칸 없음이어야: %s", b)
	}
}
