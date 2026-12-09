package main

// cotenant-guard — 안티그레비티 리드 대화가 invoke_subagent로 띄운 자손 대화(서브에이전트)의 임대를 자기 것으로 읽기.
// 서브에이전트는 리드와 같은 agy 프로세스(pid·시작 시각 같음)에서 대화 ID만 다르다. 세션 격리만 두면 리드가 자손의
// 미커밋 작업물을 통합·git add·commit 하지 못한다(2026-12-09 mini-m6-1/t809). 자손은 리드 대화 기록의 invoke_subagent
// 호출·응답에서 읽고, 형제·조상·별개 대화는 그대로 남이다. 기록을 못 읽으면 자손이 아닌 것으로 친다(막는 쪽).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"time"
)

const agySubDepth = 8 // 자손 깊이 상한

var (
	agyUUIDRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// 응답이 글이면(JSON을 글로 담았거나 사람 글) 「conversationId … <uuid>」 꼴만 — 아무 uuid나 줍지 않는다
	agyConvTextRe = regexp.MustCompile(`(?i)conversation[ _-]?id\W{0,8}([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)
	agySidRe      = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`) // 폴더 이름으로 쓰는 대화 ID — 경로 문자 없이
)

// agyDesc: osid가 이 대화(g.sid)가 invoke_subagent로 띄운 자손(직계·여러 단계) 대화인가 — 한 훅 실행 동안 한 번 모은다
func (g *cg) agyDesc(osid string) bool {
	if g.desc == nil { // 열쇠는 소문자(uuid 대소문자 차이로 놓치지 않게), 기록 폴더는 적힌 글자 그대로 찾는다
		g.desc = map[string]bool{}
		seen := map[string]bool{strings.ToLower(g.sid): true}
		front := []string{g.sid}
		for d := 0; d < agySubDepth && len(front) > 0; d++ {
			var next []string
			for _, s := range front {
				for _, k := range agyKids(g.home, s) {
					if lk := strings.ToLower(k); !seen[lk] {
						seen[lk] = true
						g.desc[lk] = true
						next = append(next, k)
					}
				}
			}
			front = next
		}
	}
	return g.desc[strings.ToLower(osid)]
}

// agyKids: 대화 sid의 기록(<HOME>/.gemini/antigravity-cli|antigravity/brain/<sid>/.system_generated/logs/transcript*.jsonl)에서
// invoke_subagent 호출·응답에 적힌 자식 대화 ID들
func agyKids(home, sid string) []string {
	if home == "" || !agySidRe.MatchString(sid) {
		return nil
	}
	got := map[string]bool{}
	var out []string
	for _, b := range []string{home + "/.gemini/antigravity-cli/brain/", home + "/.gemini/antigravity/brain/"} {
		for _, f := range []string{"transcript.jsonl", "transcript_full.jsonl"} {
			for _, k := range agyScanTranscript(b + sid + "/.system_generated/logs/" + f) {
				if !strings.EqualFold(k, sid) && !got[k] {
					got[k] = true
					out = append(out, k)
				}
			}
		}
	}
	return out
}

// agyScanTranscript: 줄마다 JSON — invoke_subagent 표시가 있는 객체(도구 이름·단계 종류·키)와, 그 호출 ID로 이어진 응답 객체 안의
// 대화 ID를 모은다. 훅 기한을 넘기면 거기서 멈춘다(못 읽은 자식은 남으로 남는다)
func agyScanTranscript(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	calls := map[string]bool{}
	r := bufio.NewReaderSize(f, 1<<16)
	for {
		if time.Now().After(hookDeadline) {
			break
		}
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && agyLineMaybe(line, calls) {
			var v any
			if json.Unmarshal(line, &v) == nil {
				out = append(out, agyWalk(v, calls)...)
			}
		}
		if err != nil {
			break
		}
	}
	return out
}

// agyLineMaybe: 풀어 볼 만한 줄인가 — subagent 낱말이나 앞서 본 호출 ID가 있다
func agyLineMaybe(line []byte, calls map[string]bool) bool {
	if bytes.Contains(bytes.ToLower(line), []byte("subagent")) {
		return true
	}
	for id := range calls {
		if bytes.Contains(line, []byte(id)) {
			return true
		}
	}
	return false
}

func agyNormKey(s string) string {
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(s))
}

// agyTagged: 이 객체가 invoke_subagent 호출·결과다 — 짧은 이름 값(도구 이름·단계 종류)이나 키에 invokesubagent
func agyTagged(m map[string]any) bool {
	for k, v := range m {
		if strings.Contains(agyNormKey(k), "invokesubagent") {
			return true
		}
		if s, ok := v.(string); ok && len(s) <= 64 && !strings.ContainsAny(s, " \n") && strings.Contains(agyNormKey(s), "invokesubagent") {
			return true
		}
	}
	return false
}

var agyCallKeys = map[string]bool{"id": true, "toolcallid": true, "callid": true}

// agyWalk: 표시된 객체(또는 앞서 본 invoke_subagent 호출 ID를 가리키는 응답 객체)마다 그 안의 대화 ID를 모은다
func agyWalk(v any, calls map[string]bool) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		hit := agyTagged(x)
		for k, e := range x {
			s, ok := e.(string)
			if !ok || !agyCallKeys[agyNormKey(k)] || len(s) < 8 {
				continue
			}
			if hit {
				calls[s] = true
			} else if calls[s] {
				hit = true
			}
		}
		if hit {
			out = append(out, agyConvIDs(x)...)
		}
		for _, e := range x {
			out = append(out, agyWalk(e, calls)...)
		}
	case []any:
		for _, e := range x {
			out = append(out, agyWalk(e, calls)...)
		}
	}
	return out
}

// agyConvIDs: 객체 안의 대화 ID — 「…conversationId」 키의 uuid 값(부모 쪽 키는 뺀다)과 글 속 「conversationId … uuid」
func agyConvIDs(v any) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			nk := agyNormKey(k)
			if s, ok := e.(string); ok && strings.HasSuffix(nk, "conversationid") && !strings.Contains(nk, "parent") && agyUUIDRe.MatchString(s) {
				out = append(out, s)
				continue
			}
			out = append(out, agyConvIDs(e)...)
		}
	case []any:
		for _, e := range x {
			out = append(out, agyConvIDs(e)...)
		}
	case string:
		for _, m := range agyConvTextRe.FindAllStringSubmatch(x, -1) {
			out = append(out, m[1])
		}
	}
	return out
}
