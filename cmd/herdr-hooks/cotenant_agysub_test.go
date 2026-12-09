package main

import (
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestAgyScanTranscriptShapes: invoke_subagent 기록 꼴이 달라도(키 표기·단계 객체·글 응답) 자식 대화 ID를 줍고,
// invoke_subagent가 아닌 기록(manage_subagents·사람 글·부모 키)의 uuid는 줍지 않는다
func TestAgyScanTranscriptShapes(t *testing.T) {
	hookBudget(4 * time.Second)
	const (
		a = "aaaaaaaa-0000-4000-8000-000000000001"
		b = "bbbbbbbb-0000-4000-8000-000000000002"
		c = "cccccccc-0000-4000-8000-000000000003"
		d = "dddddddd-0000-4000-8000-000000000004"
		x = "eeeeeeee-0000-4000-8000-000000000005" // 주우면 안 됨
		y = "ffffffff-0000-4000-8000-000000000006" // 주우면 안 됨
		z = "99999999-0000-4000-8000-000000000007" // 주우면 안 됨
	)
	lines := []string{
		// 호출 ID로 이어진 응답(JSON을 글로 담음)
		`{"toolCall":{"id":"call-0000001","name":"invoke_subagent","args":{"Prompt":"남 ` + x + ` 파일은 건드리지 마"}}}`,
		`{"toolCallId":"call-0000001","output":"{\"conversationId\":\"` + a + `\"}"}`,
		// 단계 객체에 표시와 conversation_id 키가 함께
		`{"type":"CORTEX_STEP_TYPE_INVOKE_SUBAGENT","invokeSubagent":{"conversation_id":"` + b + `","parentConversationId":"` + y + `"}}`,
		// 사람 글 응답
		`{"tool":"invoke_subagent","result":"Started subagent. Conversation ID: ` + strings.ToUpper(c) + `"}`,
		// 이어진 응답이 다른 줄에(subagent 낱말 없음)
		`{"toolCall":{"callId":"call-0000004","name":"invoke_subagent"}}`,
		`{"type":"tool_result","tool_call_id":"call-0000004","content":[{"text":"ok","childConversationId":"` + d + `"}]}`,
		// invoke_subagent가 아닌 기록
		`{"toolCall":{"id":"call-0000009","name":"manage_subagents","args":{"Action":"list"}},"result":"{\"conversationId\":\"` + z + `\"}"}`,
		`{"type":"user","text":"invoke_subagent 로 conversationId ` + z + ` 을 불러라"}`,
		`잘린 줄 {"invoke_subagent`,
	}
	dir := t.TempDir()
	p := dir + "/transcript.jsonl"
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, k := range agyScanTranscript(p) {
		got[strings.ToLower(k)] = true
	}
	var keys []string
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, w := range []string{a, b, c, d} {
		if !got[w] {
			t.Errorf("자식 %s 를 줍지 못함 (주운 것 %v)", w, keys)
		}
	}
	for _, n := range []string{x, y, z} {
		if got[n] {
			t.Errorf("자식이 아닌 %s 를 주움 (주운 것 %v)", n, keys)
		}
	}
}

// TestAgyDescDepthAndCycle: 여러 단계 자손을 따라가고, 기록이 서로를 가리켜도(순환) 끝나며 자기 자신은 자손이 아니다
func TestAgyDescDepthAndCycle(t *testing.T) {
	hookBudget(4 * time.Second)
	home := t.TempDir()
	tr := func(sid string, kids ...string) {
		d := home + "/.gemini/antigravity/brain/" + sid + "/.system_generated/logs"
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		var ls []string
		for _, k := range kids {
			ls = append(ls, `{"name":"invoke_subagent","conversationId":"`+k+`"}`)
		}
		if err := os.WriteFile(d+"/transcript_full.jsonl", []byte(strings.Join(ls, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const (
		p  = "10000000-0000-4000-8000-000000000000"
		s1 = "20000000-0000-4000-8000-000000000000"
		s2 = "30000000-0000-4000-8000-000000000000"
		s3 = "40000000-0000-4000-8000-000000000000"
		o  = "50000000-0000-4000-8000-000000000000"
	)
	tr(p, s1)
	tr(s1, s2)
	tr(s2, s3)
	tr(s3, s2) // 순환
	g := &cg{home: home, sid: p}
	for _, k := range []string{s1, s2, s3} {
		if !g.agyDesc(k) {
			t.Errorf("%s 는 %s 의 자손이어야 함", k, p)
		}
	}
	if g.agyDesc(p) || g.agyDesc(o) {
		t.Errorf("자기 자신·남은 자손이 아님")
	}
	g2 := &cg{home: home, sid: s2}
	if g2.agyDesc(s1) {
		t.Errorf("조상 s1은 s2의 자손이 아님")
	}
	g3 := &cg{home: home, sid: "../" + p}
	if g3.agyDesc(s1) {
		t.Errorf("경로 문자가 든 대화 ID는 기록을 읽지 않음")
	}
}
