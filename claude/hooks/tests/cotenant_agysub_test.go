package tests

// ht-cotenant-agy-subagent (2026-12-09 mini-m6-1/t809): 안티그레비티 리드 P가 invoke_subagent로 띄운 서브에이전트(S1·S2, 손자 S1a)는
// 같은 agy 프로세스(pid·시작 시각 같음)에서 대화 ID만 다르다. 세션 격리(TestAgySharedParentSessionIsolation)가 서브에이전트 임대를
// 「산 남」으로 읽어 리드가 자손의 미커밋 작업물을 git add·commit 하지 못했다(데드락). 자손이면 리드의 것, 형제·남은 그대로 막는다.

import (
	"os"
	"strings"
	"testing"
)

const (
	subP     = "11111111-1111-4111-8111-111111111111"
	subS1    = "22222222-2222-4222-8222-222222222222"
	subS2    = "33333333-3333-4333-8333-333333333333"
	subS1a   = "44444444-4444-4444-8444-444444444444"
	subOther = "55555555-5555-4555-8555-555555555555"
)

// agyTranscript: <HOME>/.gemini/antigravity-cli/brain/<sid>/.system_generated/logs/transcript.jsonl
func agyTranscript(c *cg, sid string, lines ...string) {
	d := c.H + "/.gemini/antigravity-cli/brain/" + sid + "/.system_generated/logs"
	c.fatal(os.MkdirAll(d, 0o755))
	c.write(d+"/transcript.jsonl", strings.Join(lines, "\n")+"\n")
}

// invokeLines: invoke_subagent 호출 줄과 (호출 ID로 이어진) 응답 줄 — 응답 본문은 JSON 글
func invokeLines(callID, child string) []string {
	return []string{
		`{"type":"tool_call","toolCall":{"id":"` + callID + `","name":"invoke_subagent","args":{"Prompt":"하위 작업"}}}`,
		`{"type":"tool_result","toolCallId":"` + callID + `","output":"{\"conversationId\":\"` + child + `\",\"status\":\"started\"}"}`,
	}
}

func TestAgySubagentLeasesOwnedByParent(t *testing.T) {
	c := newCG(t)
	R := c.T + "/repo"
	c.R = R
	c.mkrepo(R)
	env := envWith([]string{"HC_LANE", "HC_TERMINAL_ID", "CLAUDE_CONFIG_DIR"}, "HOME="+c.H, "PATH="+c.stdPath())
	hook := func(conv, tool string, args map[string]any) agyDecision {
		return runAgyHook(t, "cotenant-guard", map[string]any{
			"conversationId": conv, "hookEventName": "PreToolUse", "cwd": R,
			"toolCall": map[string]any{"id": "1", "name": tool, "args": args},
		}, env, R)
	}
	write := func(conv, rel string) agyDecision {
		return hook(conv, "write_to_file", map[string]any{"TargetFile": R + "/" + rel, "CodeContent": "x"})
	}
	shell := func(conv, cmd string) agyDecision {
		return hook(conv, "run_command", map[string]any{"CommandLine": cmd})
	}

	// P → S1(→ S1a), P → S2. 남(Other)과 형제의 transcript에는 서로가 없다
	agyTranscript(c, subP, append(append([]string{`{"type":"user","text":"시작"}`}, invokeLines("call-p-000001", subS1)...), invokeLines("call-p-000002", subS2)...)...)
	agyTranscript(c, subS1, invokeLines("call-s1-00001", subS1a)...)
	agyTranscript(c, subS2, `{"type":"user","text":"형제 작업"}`)
	agyTranscript(c, subOther, `{"type":"user","text":"딴 대화"}`)

	for _, x := range []struct{ conv, rel string }{{subP, "p.txt"}, {subS1, "s1.txt"}, {subS2, "s2.txt"}, {subS1a, "s1a.txt"}} {
		if d := write(x.conv, x.rel); d.Decision != "allow" {
			t.Fatalf("%s 첫 편집 %s: %+v", x.conv, x.rel, d)
		}
		c.appendf(R+"/"+x.rel, "uncommitted\n")
	}

	// 케이스 B: 형제 S2가 S1의 미커밋 파일 — 막는다. 자식 S1a가 부모 S1의 파일도(조상은 자손이 아니다)
	if d := write(subS2, "s1.txt"); d.Decision != "deny" || !strings.Contains(d.Reason, "s1.txt") {
		t.Errorf("형제 S2가 S1 미커밋 파일 편집: %+v, want deny(s1.txt)", d)
	}
	if d := shell(subS2, "git add -- s1.txt"); d.Decision != "deny" {
		t.Errorf("형제 S2가 S1 미커밋 파일 git add: %+v, want deny", d)
	}
	if d := write(subS1a, "s1.txt"); d.Decision != "deny" {
		t.Errorf("손자 S1a가 부모 S1 미커밋 파일 편집: %+v, want deny", d)
	}

	// 케이스 C: 자손 관계 없는 Other — P·S1의 미커밋 파일 편집·git add 막는다
	if d := write(subOther, "s1.txt"); d.Decision != "deny" {
		t.Errorf("남 Other가 S1 미커밋 파일 편집: %+v, want deny", d)
	}
	if d := write(subOther, "p.txt"); d.Decision != "deny" {
		t.Errorf("남 Other가 P 미커밋 파일 편집: %+v, want deny", d)
	}
	if d := shell(subOther, "git add -- p.txt s1.txt"); d.Decision != "deny" {
		t.Errorf("남 Other가 P·S1 미커밋 파일 git add: %+v, want deny", d)
	}

	// 중간 부모 S1은 자기 자식 S1a의 파일을 이어 고친다(형제 S2의 것은 위처럼 못 한다)
	if d := write(subS1, "s1a.txt"); d.Decision != "allow" {
		t.Errorf("중간 부모 S1이 자식 S1a 파일 편집: %+v, want allow", d)
	}

	// 케이스 A: 리드 P가 자손(S1·S2·손자 S1a)의 파일을 고치고 git add·commit
	for _, rel := range []string{"s1.txt", "s2.txt", "s1a.txt"} {
		if d := write(subP, rel); d.Decision != "allow" {
			t.Errorf("리드 P가 자손 파일 %s 편집: %+v, want allow", rel, d)
		}
	}
	if d := shell(subP, "git add -- p.txt s1.txt s2.txt s1a.txt"); d.Decision != "allow" {
		t.Errorf("리드 P가 자손 작업물 git add: %+v, want allow", d)
	}
	if d := shell(subP, "git add -A"); d.Decision != "allow" {
		t.Errorf("리드 P가 자손 작업물 git add -A: %+v, want allow", d)
	}
	if d := shell(subP, "git commit -m 'lead integrate' -- p.txt s1.txt s2.txt s1a.txt"); d.Decision != "allow" {
		t.Errorf("리드 P가 자손 작업물 git commit: %+v, want allow", d)
	}
}
