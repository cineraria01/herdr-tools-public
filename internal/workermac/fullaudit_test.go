package workermac

import (
	"testing"

	"herdr-tools/internal/jobtmp"
)

// ht-full-audit-fix 9: hc-lane이 띄우는 명령은 jobtmp 감싸개(sh -c <글> jobtmp <뿌리> <레인 이름> <꼴> 명령…)와 nice를 앞에 단다 —
// 레인 이름(fix-codex 등)·감싸개 글이 아니라 실제 에이전트 명령에서 종류를 고른다
func TestAgentKindSkipsJobtmpWrapper(t *testing.T) {
	inner := []string{"zsh", "-c", "exec claude --model m \"$1\"", "_", "/tmp/b.md"}
	for _, c := range []struct {
		args []string
		want string
	}{
		{jobtmp.Wrap("~/.hctmp.noindex", "fix-codex", "/w", false, inner), "claude"},
		{append([]string{"nice", "-n", "10"}, jobtmp.Wrap("~/.hctmp.noindex", "lane-grok", "/w", true, inner)...), "claude"},
		{jobtmp.Wrap("~/.hctmp.noindex", "plain", "/w", false, []string{"zsh", "-c", "exec pxcodex run -- \"$1\""}), "codex"},
		{jobtmp.Wrap("~/.hctmp.noindex", "fix-codex", "/w", false, []string{"example-cli", "/x"}), ""},
	} {
		if got := AgentKind(c.args); got != c.want {
			t.Errorf("AgentKind(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}
