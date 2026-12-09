package main

// 실행 기록 runs.tsv(ht-history-runs): 띄움이 성공한 뒤 한 줄 — 모델·추론은 실행 인자에서 그 값만, 전체 인자는 남기지 않는다

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestArgVal(t *testing.T) {
	for _, c := range []struct {
		args       []string
		flag, want string
	}{
		{[]string{"claude", "--model", "claude-opus-5-5", "--effort", "high", "x"}, "--model", "claude-opus-5-5"},
		{[]string{"claude", "--model", "claude-opus-5-5", "--effort", "high", "x"}, "--effort", "high"},
		{[]string{"claude", "--model=claude-sonnet-5-5"}, "--model", "claude-sonnet-5-5"},
		// 실행 틀이 셸 글 한 칸에 넣은 꼴(hc-fill launch 줄 — zsh -c '… --model X --effort high "$1"')
		{[]string{"zsh", "-c", `source ~/.zshrc; exec agentx run -- $HC_LANE_CONTINUE --model claude-opus-5-5 --effort high "$1"`}, "--effort", "high"},
		{[]string{"zsh", "-c", `exec x --model 'claude-opus-5-5[1m]' "$1"`}, "--model", "claude-opus-5-5[1m]"},
		{[]string{"claude", "x"}, "--model", "-"},
		{[]string{"claude", "--model"}, "--model", "-"},
		// 값 꼴이 아니면(따옴표 안 공백·$·= 따위) 적지 않는다 — 실행 인자의 다른 글자가 새지 않게
		{[]string{"claude", "--model", "a b"}, "--model", "-"},
		{[]string{"claude", "--model", "$SECRET"}, "--model", "-"},
		{[]string{"claude", "--model", "TOKEN=abc"}, "--model", "-"},
		{[]string{"claude", "--model", strings.Repeat("a", 81)}, "--model", "-"},
	} {
		if g := argVal(c.args, c.flag); g != c.want {
			t.Errorf("argVal(%q, %s) = %q, 바람 %q", c.args, c.flag, g, c.want)
		}
	}
}

// hc-lane logs가 runs.tsv 새 줄을 낸다(30분마다 지휘 맥 hc-history ingest로) — 두 번째는 새 줄만
func TestLogsRunsTsv(t *testing.T) {
	d := logsSetup(t, "box")
	const rel = ".local/state/hc-lane/runs.tsv"
	l1 := "2026-12-03T01:00:00Z\tme\tt7\t1790000000123\trl-w\t작업\tt3yx\t/r\t/r.wt/rl-w\tclaude-opus-5-5\thigh\t/b-run.md\t~/.claude/projects/-r-wt-rl-w/"
	clitestPut(t, d+"/home-me/"+rel, l1+"\n", 0o644)
	out, rc := logsRunT(t, "--all")
	if rc != 0 {
		t.Fatalf("logs 종료 %d: %s", rc, out)
	}
	logsEq(t, "첫 수집", logsOf(out, "me"), "me\t"+rel+"\t"+l1)
	l2 := strings.Replace(l1, "rl-w", "audit-a1", 1)
	appendTo(t, d+"/home-me/"+rel, l2+"\n")
	out, _ = logsRunT(t, "--all")
	logsEq(t, "둘째 수집은 새 줄만", logsOf(out, "me"), "me\t"+rel+"\t"+l2)
}

func readOr(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return string(b)
}

func TestRunRole(t *testing.T) {
	for _, c := range []struct {
		read       bool
		name, want string
	}{
		{false, "ht-x", "작업"}, {true, "site-reaudit", "읽기"}, {true, "audit-atp1", "감사"}, {false, "audit-x", "작업"},
	} {
		if g := runRole(c.read, c.name); g != c.want {
			t.Errorf("runRole(%v, %q) = %q, 바람 %q", c.read, c.name, g, c.want)
		}
	}
}

func TestMultiAgentRunsAndRevive(t *testing.T) {
	if got := runModel([]string{"codex", "-m", "gpt-5.4", "hi"}); got != "gpt-5.4" {
		t.Fatalf("runModel -m: %q", got)
	}
	if got := runEffort([]string{"codex", "-c", "model_reasoning_effort=high", "hi"}); got != "high" {
		t.Fatalf("runEffort codex -c: %q", got)
	}
	for _, tc := range []struct {
		args []string
		want string
		cl   bool
	}{
		{[]string{"claude", "hi"}, "~/.claude/projects/-wt/", true},
		{[]string{"codex", "--no-daemon", "hi"}, "~/.codex/sessions/", false},
		{[]string{"agy", "-i", "hi"}, "~/.gemini/antigravity-cli/brain/", true}, // agy도 대화를 잇는다(--conversation — launchrevive_agy.go)
		{[]string{"grok", "hi"}, "~/.grok/", false},
		{[]string{"teambuild", "run", "--", "hi"}, "~/.cursor/chats/", false},
	} {
		if got := runTranscript(tc.args, "/wt"); got != tc.want {
			t.Errorf("runTranscript(%v) = %q, 바람 %q", tc.args, got, tc.want)
		}
		if got := reviveUsesClaude(tc.args); got != tc.cl {
			t.Errorf("reviveUsesClaude(%v) = %v, 바람 %v", tc.args, got, tc.cl)
		}
	}
}

// runsFake: 띄우기에 필요한 만큼만 답하는 가짜 hc — run은 $D/runfail이 있으면 거절, get은 띄운 주소 t7만 살아 있다(created_ms 있음)
const runsFake = `#!/bin/sh
echo "$*" >>"$D/hc.log"
case $1 in
run) [ ! -e "$D/runfail" ] || { echo '{"error":{"kind":"name_taken","message":"taken"}}' >&2; exit 1; }
     echo '{"address":"t7","agent":"x","state":"live"}' ;;
get) [ "$2" = t7 ] || { echo '{"error":{"kind":"not_found"}}' >&2; exit 3; }
     echo '{"address":"t7","created_ms":1790000000123,"cwd":"/","state":"live","status":{"state":"working"},"turn":0}' ;;
ls) echo '{"machines":[],"terminals":[]}' ;;
machine) echo '{"machines":[]}' ;;
esac
exit 0
`

// TestLaunchRunsLine: 가짜 hc로 쓰기 레인·--read·감사를 띄우면 runs.tsv에 한 줄씩, 모델·추론이 맞고 실행 인자의 다른 글자는 없다.
// 띄움이 거절되면 줄이 없다
func TestLaunchRunsLine(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 띄우기를 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	d := t.TempDir()
	repo := filepath.Join(d, "repo")
	for _, p := range []string{d + "/bin", d + "/st"} {
		if err := os.MkdirAll(p, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(d+"/bin/hc", []byte(runsFake), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + d + "/bin:" + os.Getenv("PATH"), "HOME=" + d, "XDG_STATE_HOME=" + d + "/st", "D=" + d,
		"HC_LANE_MACHINE=box1", "HC_LANE_OWNER=t3yx", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "HC_LANE_POLL=0.1"}
	sh := func(script string) {
		t.Helper()
		c := exec.Command("sh", "-c", script)
		c.Dir, c.Env = d, env
		if o, err := c.CombinedOutput(); err != nil {
			t.Fatalf("준비 실패: %v %s", err, o)
		}
	}
	sh(`git init -q --bare -b main origin.git && git clone -q origin.git repo 2>/dev/null && cd repo && echo a >a && git add a && git commit -qm a && git push -q origin HEAD:main`)
	brief := filepath.Join(d, "brief.md")
	if err := os.WriteFile(brief, []byte("# 지시\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tok := strings.Join([]string{"sk", "ant", "FAKE0TOKEN0do0not0record"}, "-") // 실행 중에 만든다(비밀 꼴 검사 TestTrackedNoSecret)

	// 시작 확인이 켜져야 그 hc get에서 created_ms를 받는다
	sw := "2"
	launch := func(extra ...string) (string, int) {
		a := append([]string{"--start-wait", sw, "--brief", brief}, extra...)
		a = append(a, "--", "zsh", "-c", `TOKEN=`+tok+` exec claude --model claude-opus-5-5 --effort high "$1"`, "_", "{brief} 읽어라 "+tok)
		c := exec.Command(bin, a...)
		c.Dir, c.Env = d, env
		o, err := c.CombinedOutput()
		if ee, ok := err.(*exec.ExitError); ok {
			return string(o), ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(o), 0
	}
	runs := filepath.Join(d, "st/hc-lane/runs.tsv")
	lines := func() []string {
		b, err := os.ReadFile(runs)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	}

	if o, rc := launch("--name", "rl-w", "--repo", repo, "--direct"); rc != 0 {
		t.Fatalf("쓰기 레인 띄우기 종료 %d: %s", rc, o)
	}
	if o, rc := launch("--read", "--name", "rl-r", "--repo", repo); rc != 0 {
		t.Fatalf("읽기 레인 띄우기 종료 %d: %s", rc, o)
	}
	if o, rc := launch("--read", "--name", "audit-atp9", "--repo", repo); rc != 0 {
		t.Fatalf("감사 띄우기 종료 %d: %s", rc, o)
	}
	before := len(strings.Split(readOr(d+"/hc.log"), "\n"))
	sw = "0" // 시작 확인을 끄면 조회 없이 created_ms는 -(실행 기록 때문에 hc get을 더 부르지 않는다)
	if o, rc := launch("--read", "--name", "rl-nosw", "--repo", repo); rc != 0 {
		t.Fatalf("시작 확인 끈 띄우기 종료 %d: %s", rc, o)
	}
	if l := strings.Split(readOr(d+"/hc.log"), "\n")[before-1:]; strings.Contains(strings.Join(l, "\n"), "get t7") {
		t.Errorf("시작 확인을 껐는데 띄운 터미널을 조회했다: %q", l)
	}
	if err := os.WriteFile(d+"/runfail", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if o, rc := launch("--read", "--name", "rl-fail", "--repo", repo); rc == 0 {
		t.Fatalf("거절된 띄우기가 종료 0: %s", o)
	}

	l := lines()
	if len(l) != 4 {
		t.Fatalf("runs.tsv 줄 %d개, 바람 4(거절된 띄우기는 줄 없음):\n%s", len(l), strings.Join(l, "\n"))
	}
	if c := strings.Split(l[3], "\t"); len(c) != len(runCols) || c[3] != "-" || c[4] != "rl-nosw" {
		t.Errorf("시작 확인 끈 줄: %q", c)
	}
	want := []struct{ lane, role, cwd string }{ // 지시문 사본은 --brief 옆 <이름>-run.md(설정 lane.brief_dir 없을 때)
		{"rl-w", "작업", d + "/repo.wt/rl-w"},
		{"rl-r", "읽기", ""}, // 읽기·감사는 버리는 사본 <작업 임시 뿌리>/<6글자>/rc(readcopy.go)
		{"audit-atp9", "감사", ""},
	}
	copyRe := regexp.MustCompile("^" + regexp.QuoteMeta(d) + "/[.]hctmp[.]noindex/[A-Za-z0-9]{6}/rc$")
	for i, w := range want {
		c := strings.Split(l[i], "\t")
		if len(c) != len(runCols) {
			t.Fatalf("줄 %d 칸 %d개, 바람 %d: %q", i, len(c), len(runCols), l[i])
		}
		if w.cwd == "" && copyRe.MatchString(c[8]) {
			w.cwd = c[8]
		}
		if !strings.HasSuffix(c[0], "Z") || c[1] != "box1" || c[2] != "t7" || c[3] != "1790000000123" || c[4] != w.lane || c[5] != w.role ||
			c[6] != "t3yx" || c[7] != repo || c[8] != w.cwd || c[9] != "claude-opus-5-5" || c[10] != "high" ||
			c[11] != d+"/brief-run.md" || c[12] != "~/.claude/projects/"+claudeProj(w.cwd)+"/" {
			t.Errorf("줄 %d 칸이 틀렸다: %q", i, c)
		}
	}
	if b, _ := os.ReadFile(runs); strings.Contains(string(b), tok) || strings.Contains(string(b), "TOKEN") {
		t.Errorf("runs.tsv에 실행 인자의 다른 글자(가짜 토큰)가 남았다:\n%s", b)
	}
}
