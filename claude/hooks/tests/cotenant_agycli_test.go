package tests

// ht-cotenant-agy-cli-pid (2026-12-09): 안티그레비티 임대 주인은 부모 프로세스 이름으로 가른다.
// 터미널 CLI(agy — 터미널 하나에 프로세스 하나, 그 안엔 리드와 리드가 띄운 서브에이전트뿐)는 Claude처럼 pid·시작 시각으로,
// 데스크톱 상주 서버(language_server — 여러 창·대화의 훅을 띄움)는 같은 pid라도 대화(conversationId)로 가른다.
// 부모는 이 시험 바이너리의 사본을 agy·language_server 이름으로 띄운 실제 프로세스다 — /bin/ps -o comm=이 그 이름을 내는지도 본다.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// agyParentEnv: 이 값이 1이면 시험 바이너리는 시험 대신 agyParentLoop를 돈다(TestMain)
const agyParentEnv = "COTENANT_TEST_AGY_PARENT"

type agyReply struct {
	RC  int    `json:"rc"`
	Out string `json:"out"`
	Err string `json:"err"`
}

// agyParentLoop: 표준 입력 한 줄(안티그레비티 훅 입력 JSON)마다 hooks.json 명령 줄 그대로 cotenant-guard를 자식으로 부르고
// 결과를 한 줄 JSON으로 낸다 — 명령 줄이 exec하므로 herdr-hooks의 부모는 이 프로세스(이름 agy·language_server)다
func agyParentLoop() int {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	enc := json.NewEncoder(os.Stdout)
	for sc.Scan() {
		cmd := exec.Command("/bin/sh", "-c", agyHookCmds["cotenant-guard"])
		cmd.Stdin = bytes.NewReader(sc.Bytes())
		var o, e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &o, &e
		r := agyReply{}
		if err := cmd.Run(); err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				r.RC = ee.ExitCode()
			} else {
				r.RC = -1
				e.WriteString(err.Error())
			}
		}
		r.Out, r.Err = o.String(), e.String()
		if err := enc.Encode(r); err != nil {
			return 1
		}
	}
	return 0
}

type agyParent struct {
	t   *testing.T
	pid int
	in  io.Writer
	out *bufio.Scanner
	R   string
}

// startAgyParent: 시험 바이너리를 c.T/<새 폴더>/<name>으로 복사해 부모로 띄운다. ps comm이 name인지 확인한다
func startAgyParent(c *cg, name string, env []string, R string) *agyParent {
	t := c.t
	t.Helper()
	self, err := os.Executable()
	c.fatal(err)
	d, err := os.MkdirTemp(c.T, "parent.")
	c.fatal(err)
	p := filepath.Join(d, name)
	src, err := os.ReadFile(self)
	c.fatal(err)
	c.fatal(os.WriteFile(p, src, 0o755))
	cmd := exec.Command(p)
	cmd.Env = append(withHome(t, env), agyParentEnv+"=1")
	cmd.Dir = R
	in, err := cmd.StdinPipe()
	c.fatal(err)
	out, err := cmd.StdoutPipe()
	c.fatal(err)
	cmd.Stderr = os.Stderr
	c.fatal(cmd.Start())
	c.kids = append(c.kids, cmd)
	ps := exec.Command("/bin/ps", "-o", "comm=", "-p", strconv.Itoa(cmd.Process.Pid))
	ps.Env = envWith(nil, "LC_ALL=C")
	comm, err := ps.Output()
	c.fatal(err)
	if got := filepath.Base(strings.TrimSpace(string(comm))); got != name {
		t.Fatalf("부모 프로세스 ps comm = %q(%q), want %q", got, comm, name)
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	return &agyParent{t: t, pid: cmd.Process.Pid, in: in, out: sc, R: R}
}

func (p *agyParent) hook(conv, tool string, args map[string]any) agyDecision {
	p.t.Helper()
	line := toolInput(map[string]any{
		"conversationId": conv, "hookEventName": "PreToolUse", "cwd": p.R,
		"toolCall": map[string]any{"id": "1", "name": tool, "args": args},
	})
	if _, err := p.in.Write(append(line, '\n')); err != nil {
		p.t.Fatalf("부모 %d에 쓰기: %v", p.pid, err)
	}
	if !p.out.Scan() {
		p.t.Fatalf("부모 %d 응답 없음: %v", p.pid, p.out.Err())
	}
	var r agyReply
	if err := json.Unmarshal(p.out.Bytes(), &r); err != nil {
		p.t.Fatalf("부모 응답 파싱: %v (%q)", err, p.out.Bytes())
	}
	if r.RC != 0 {
		p.t.Fatalf("훅 rc=%d(안티그레비티 훅은 늘 종료 0이어야 함) out=%q err=%q", r.RC, r.Out, r.Err)
	}
	var d agyDecision
	if err := json.Unmarshal([]byte(r.Out), &d); err != nil {
		p.t.Fatalf("훅 stdout JSON 파싱: %v (out=%q err=%q)", err, r.Out, r.Err)
	}
	return d
}

func (p *agyParent) write(conv, rel string) agyDecision {
	p.t.Helper()
	return p.hook(conv, "write_to_file", map[string]any{"TargetFile": p.R + "/" + rel, "CodeContent": "x"})
}

func (p *agyParent) shell(conv, cmd string) agyDecision {
	p.t.Helper()
	return p.hook(conv, "run_command", map[string]any{"CommandLine": cmd})
}

func agyCLIRepo(t *testing.T) (*cg, []string, string) {
	c := newCG(t)
	R := c.T + "/repo"
	c.R = R
	c.mkrepo(R)
	return c, envWith([]string{"HC_LANE", "HC_TERMINAL_ID", "CLAUDE_CONFIG_DIR"}, "HOME="+c.H, "PATH="+c.stdPath()), R
}

// 케이스 1: 한 agy 프로세스 안의 서브에이전트(conv-sub1·conv-sub2) 미커밋 작업물을 리드(conv-lead)가 고치고 add·commit
func TestAgyCLISubagentsOwnedByProcess(t *testing.T) {
	c, env, R := agyCLIRepo(t)
	p := startAgyParent(c, "agy", env, R)
	for _, x := range []struct{ conv, rel string }{{"conv-sub1", "a.txt"}, {"conv-sub2", "b.txt"}} {
		if d := p.write(x.conv, x.rel); d.Decision != "allow" {
			t.Fatalf("%s 첫 편집 %s: %+v", x.conv, x.rel, d)
		}
		c.appendf(R+"/"+x.rel, "uncommitted "+x.conv+"\n")
	}
	if d := p.write("conv-lead", "a.txt"); d.Decision != "allow" {
		t.Errorf("리드가 같은 agy 프로세스 서브에이전트의 미커밋 a.txt 편집: %+v, want allow", d)
	}
	if d := p.shell("conv-lead", "git add a.txt b.txt"); d.Decision != "allow" {
		t.Errorf("리드가 서브에이전트 작업물 git add: %+v, want allow", d)
	}
	c.git(R, "add", "a.txt", "b.txt")
	if d := p.shell("conv-lead", "git commit -m test -- a.txt b.txt"); d.Decision != "allow" {
		t.Errorf("리드가 서브에이전트 작업물 git commit: %+v, want allow", d)
	}
}

// 케이스 2: 산 agy 프로세스 A의 미커밋 a.txt를 다른 agy 프로세스 B(다른 pid)는 고치지도 add 하지도 못한다
func TestAgyCLIProcessesIsolated(t *testing.T) {
	c, env, R := agyCLIRepo(t)
	a := startAgyParent(c, "agy", env, R)
	b := startAgyParent(c, "agy", env, R)
	if a.pid == b.pid {
		t.Fatal("두 agy 부모의 pid가 같다")
	}
	if d := a.write("conv-a", "a.txt"); d.Decision != "allow" {
		t.Fatalf("A 첫 편집: %+v", d)
	}
	c.appendf(R+"/a.txt", "uncommitted\n")
	if d := b.write("conv-b", "a.txt"); d.Decision != "deny" || !strings.Contains(d.Reason, "a.txt") {
		t.Errorf("다른 agy 프로세스 B가 A의 미커밋 a.txt 편집: %+v, want deny(a.txt)", d)
	}
	if d := b.shell("conv-b", "git add a.txt"); d.Decision != "deny" {
		t.Errorf("다른 agy 프로세스 B가 A의 미커밋 a.txt git add: %+v, want deny", d)
	}
	if d := a.write("conv-a2", "a.txt"); d.Decision != "allow" {
		t.Errorf("A 프로세스의 다른 대화(서브에이전트)는 이어 고친다: %+v, want allow", d)
	}
}

// 케이스 3: language_server 이름의 상주 부모 하나 안에서는 같은 pid라도 대화끼리 막는다
func TestAgyLanguageServerConversationsIsolated(t *testing.T) {
	c, env, R := agyCLIRepo(t)
	l := startAgyParent(c, "language_server", env, R)
	if d := l.write("conv-x", "d.txt"); d.Decision != "allow" {
		t.Fatalf("conv-x 첫 편집: %+v", d)
	}
	c.appendf(R+"/d.txt", "uncommitted\n")
	if d := l.write("conv-x", "d.txt"); d.Decision != "allow" {
		t.Errorf("conv-x 자기 파일 다시 편집: %+v, want allow", d)
	}
	if d := l.write("conv-y", "d.txt"); d.Decision != "deny" || !strings.Contains(d.Reason, "d.txt") {
		t.Errorf("같은 language_server의 다른 대화 conv-y가 conv-x 미커밋 d.txt 편집: %+v, want deny(d.txt)", d)
	}
	if d := l.shell("conv-y", "git add d.txt"); d.Decision != "deny" {
		t.Errorf("같은 language_server의 다른 대화 conv-y가 d.txt git add: %+v, want deny", d)
	}
}
