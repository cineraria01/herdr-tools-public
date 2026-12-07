package workermac

// 실행 인자에서 모델·추론 값 읽기 — hc-lane 실행 기록(runs.tsv)과 hc-fill 상황판 모델 배지(ht-cross-model-bus)가 같은 규칙을 쓴다.
// 전체 인자는 비밀이 섞일 수 있어 남기지 않고, 이 두 값만 꼴을 보고 고른다

import (
	"regexp"
	"strings"
)

// argValRe: 모델·추론 값의 꼴 — 이 밖의 글자(공백·$·=·따옴표 따위)가 들면 적지 않는다
var argValRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/\[\]-]{0,79}$`)

// ArgVal: 실행 인자에서 flag(--model·--effort)의 값 — 「flag 값」·「flag=값」, 셸 글 한 칸 안의 낱말도(실행 틀 zsh -c '… --model X …').
// 처음 것만, 꼴이 아니면 「-」
func ArgVal(args []string, flag string) string {
	for j, a := range args {
		w := strings.Fields(a)
		for i, x := range w {
			v, ok := "", false
			switch {
			case x == flag && i+1 < len(w):
				v, ok = w[i+1], true
			case x == flag && j+1 < len(args): // 값은 다음 인자 통째로(나누지 않는다 — 「a b」는 꼴이 아니다)
				v, ok = args[j+1], true
			case x == flag:
				return "-"
			case strings.HasPrefix(x, flag+"="):
				v, ok = x[len(flag)+1:], true
			}
			if !ok {
				continue
			}
			v = strings.Trim(v, `'"`)
			if argValRe.MatchString(v) {
				return v
			}
			return "-"
		}
	}
	return "-"
}

// ModelArg: --model, 없으면 -m 값(모르면 「-」)
func ModelArg(args []string) string {
	if v := ArgVal(args, "--model"); v != "-" {
		return v
	}
	return ArgVal(args, "-m")
}

// EffortArg: --effort, 없으면 codex의 -c model_reasoning_effort=<값>(모르면 「-」)
func EffortArg(args []string) string {
	if v := ArgVal(args, "--effort"); v != "-" {
		return v
	}
	for _, a := range args {
		for _, w := range strings.Fields(a) {
			if v, ok := strings.CutPrefix(w, "model_reasoning_effort="); ok {
				v = strings.Trim(v, `'"`)
				if argValRe.MatchString(v) {
					return v
				}
			}
		}
	}
	return "-"
}
