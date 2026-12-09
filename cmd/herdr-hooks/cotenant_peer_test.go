//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// 동료 위임 임대 시험(ht-group-lead-hardening B-1). 리드·동료·형제 동료·외부 세션은 실제로 떠 있는 sleep 프로세스이고,
// 가짜 CLAUDE_CONFIG_DIR 등록부가 세션 ID마다 그 pid·시작 시각을 준다 — 훅 판정(cotenantGuard)을 이 프로세스 안에서 통째로 부른다.

type peerBox struct {
	t      *testing.T
	R, cfg string
	pids   map[string]int    // 세션 ID → pid
	starts map[string]string // 세션 ID → ps lstart
	procs  map[string]*exec.Cmd
}

func newPeerBox(t *testing.T) *peerBox {
	t.Helper()
	b := &peerBox{t: t, R: t.TempDir(), cfg: t.TempDir(), pids: map[string]int{}, starts: map[string]string{}, procs: map[string]*exec.Cmd{}}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "i"}} {
		if out, err := exec.Command(git, append([]string{"-C", b.R}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if err := os.MkdirAll(b.cfg+"/sessions", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(".") // 훅 판정(cdP)이 작업 폴더를 시험 저장소로 옮긴다 — 끝나면 되돌린다(뒤 시험의 상대 경로)
	t.Setenv("CLAUDE_CONFIG_DIR", b.cfg)
	t.Setenv("HC_TERMINAL_ID", "")
	t.Setenv("PATH", t.TempDir()+":/usr/bin:/bin") // 진짜 hc(사용자 bin)를 부르지 않게
	for _, k := range []string{"HC_PEER_CALL", "HC_PEER_OWNER_PID", "HC_PEER_OWNER_START", "HC_PEER_OWNER_TERM"} {
		t.Setenv(k, "")
	}
	return b
}

// session: 세션 하나를 산 sleep 프로세스로 띄우고 등록부에 적는다(st가 비면 ps lstart — Claude 맥 꼴, 아니면 그 값)
func (b *peerBox) session(sid, st string) {
	b.t.Helper()
	c := exec.Command("sleep", "120")
	if err := c.Start(); err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { c.Process.Kill(); c.Wait() }) //nolint:errcheck // 이 시험이 띄운 정확한 pid
	pid := c.Process.Pid
	ls, known := psLstart(strconv.Itoa(pid))
	if !known || ls == "" {
		b.t.Fatalf("ps lstart %d 를 못 읽음", pid)
	}
	b.pids[sid], b.starts[sid] = pid, norm(ls)
	b.procs[sid] = c
	b.reg(sid, st)
}

// reg: 등록부의 그 세션 시작 값을 다시 적는다(""은 ps lstart — 맥 꼴, "ticks"는 /proc 시작 틱 — 리눅스 Claude 꼴, 아니면 그 값)
func (b *peerBox) reg(sid, st string) {
	b.t.Helper()
	pid := b.pids[sid]
	if st == "" {
		st = b.starts[sid]
	} else if st == "ticks" {
		st = testStartTicks(b.t, pid)
	}
	j, _ := json.Marshal(map[string]any{"pid": pid, "sessionId": sid, "procStart": st, "cwd": b.R, "name": sid})
	if err := os.WriteFile(filepath.Join(b.cfg, "sessions", strconv.Itoa(pid)+".json"), j, 0o644); err != nil {
		b.t.Fatal(err)
	}
}

// end: 그 세션 프로세스를 끝낸다(이 시험이 띄운 정확한 pid) — 등록부 파일은 남긴다(끝난 Claude도 그렇다)
func (b *peerBox) end(sid string) {
	b.t.Helper()
	c := b.procs[sid]
	if err := c.Process.Kill(); err != nil {
		b.t.Fatal(err)
	}
	c.Wait() //nolint:errcheck // 죽인 결과
}

// hook: 세션 sid로 도구 하나를 판정한다 — 종료 코드와 stderr
func (b *peerBox) hook(sid, tool string, input map[string]any, env ...string) (int, string) {
	b.t.Helper()
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		b.t.Setenv(k, v)
	}
	defer func() {
		for _, kv := range env {
			k, _, _ := strings.Cut(kv, "=")
			os.Setenv(k, "") //nolint:errcheck // t.Setenv가 끝에 되돌린다
		}
	}()
	in, _ := json.Marshal(map[string]any{"session_id": sid, "cwd": b.R, "tool_name": tool, "tool_input": input})
	var o, e bytes.Buffer
	rc := cotenantGuard(in, &o, &e)
	return rc, e.String()
}

func (b *peerBox) edit(sid, rel string, env ...string) (int, string) {
	return b.hook(sid, "Edit", map[string]any{"file_path": filepath.Join(b.R, rel), "old_string": "a", "new_string": "b"}, env...)
}

func (b *peerBox) bash(sid, cmd string) (int, string) {
	return b.hook(sid, "Bash", map[string]any{"command": cmd})
}

// write: 동료가 편집을 허용받은 뒤 실제로 고친 것처럼 파일을 바꾼다(미커밋)
func (b *peerBox) write(rel string) {
	b.t.Helper()
	if err := os.WriteFile(filepath.Join(b.R, rel), []byte("x\n"), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

func (b *peerBox) owner(rel string) []string {
	b.t.Helper()
	gd, err := exec.Command("git", "-C", b.R, "rev-parse", "--git-common-dir").Output()
	if err != nil {
		b.t.Fatal(err)
	}
	d := strings.TrimSpace(string(gd))
	if !filepath.IsAbs(d) {
		d = filepath.Join(b.R, d)
	}
	line, err := os.ReadFile(filepath.Join(d, "agent-leases", md5hex(rel), "owner"))
	if err != nil {
		b.t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(line), "\n"), us)
}

// delegate: 리드 sid가 동료에게 주는 환경(hc-lane peer ask·spawn --allow-write와 같은 꼴)
func (b *peerBox) delegate(lead string) []string {
	return []string{"HC_PEER_CALL=1", "HC_PEER_OWNER_PID=" + strconv.Itoa(b.pids[lead]), "HC_PEER_OWNER_START=" + b.starts[lead], "HC_PEER_OWNER_TERM=t1"}
}

// ① 부모 리드가 띄운 쓰기 동료가 고친 파일 — 리드의 Edit·git add·git commit은 통과한다(고치기 전: 동료 pid의 산 임대라 막혔다)
// ② 같은 리드의 다른 동료(형제)는 그 미커밋 파일을 고치지 못한다 ③ 무관한 외부 세션도 못 한다
func TestPeerDelegatedLease(t *testing.T) {
	for _, c := range []struct{ name, leadStart string }{{"맥 꼴 등록부", ""}, {"리눅스 꼴 등록부(시작 틱)", "ticks"}} {
		t.Run(c.name, func(t *testing.T) {
			if c.leadStart == "ticks" && runtime.GOOS != "linux" {
				t.Skip("시작 틱은 리눅스 /proc만")
			}
			b := newPeerBox(t)
			b.session("lead", c.leadStart)
			b.session("peer", "")
			b.session("sib", "")
			b.session("ext", "")
			if rc, e := b.edit("peer", "a.txt", b.delegate("lead")...); rc != 0 {
				t.Fatalf("동료 첫 편집 rc=%d %s", rc, e)
			}
			b.write("a.txt")
			f := b.owner("a.txt")
			if len(f) != 9 || f[1] != strconv.Itoa(b.pids["peer"]) || f[7] != strconv.Itoa(b.pids["lead"]) || f[8] != b.starts["lead"] || !strings.Contains(f[4], "via peer") {
				t.Errorf("동료 임대 줄 8·9칸(리드 pid·시작 시각)이 없다: %q", f)
			}
			if rc, e := b.edit("sib", "a.txt", b.delegate("lead")...); rc != 2 || !strings.Contains(e, "고치는 중") {
				t.Errorf("② 형제 동료 편집 rc=%d(want 2) %s", rc, e)
			}
			if rc, e := b.edit("ext", "a.txt"); rc != 2 {
				t.Errorf("③ 외부 세션 편집 rc=%d(want 2) %s", rc, e)
			}
			if rc, e := b.bash("ext", "git add a.txt"); rc != 2 {
				t.Errorf("③ 외부 세션 git add rc=%d(want 2) %s", rc, e)
			}
			if rc, e := b.edit("lead", "a.txt"); rc != 0 {
				t.Errorf("① 리드 편집 rc=%d(want 0) %s", rc, e)
			}
			if rc, e := b.bash("lead", "git add a.txt"); rc != 0 {
				t.Errorf("① 리드 git add rc=%d(want 0) %s", rc, e)
			}
			if rc, e := b.bash("lead", "git commit -m peer-work -- a.txt"); rc != 0 {
				t.Errorf("① 리드 git commit rc=%d(want 0) %s", rc, e)
			}
		})
	}
}

// ④ 위조된 HC_PEER_OWNER_PID(시작 시각 불일치·죽은 pid·없음) — 위임 칸을 쓰지 않으니 리드도 동료의 미커밋 파일을 못 고친다
func TestPeerDelegationForged(t *testing.T) {
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		env  func(b *peerBox) []string
	}{
		{"시작 시각 불일치", func(b *peerBox) []string {
			return []string{"HC_PEER_CALL=1", "HC_PEER_OWNER_PID=" + strconv.Itoa(b.pids["lead"]), "HC_PEER_OWNER_START=Thu Jan  1 00:00:00 1970"}
		}},
		{"죽은 pid", func(b *peerBox) []string {
			return []string{"HC_PEER_CALL=1", "HC_PEER_OWNER_PID=" + strconv.Itoa(dead.Process.Pid), "HC_PEER_OWNER_START=" + b.starts["lead"]}
		}},
		{"시작 시각 없음", func(b *peerBox) []string {
			return []string{"HC_PEER_CALL=1", "HC_PEER_OWNER_PID=" + strconv.Itoa(b.pids["lead"])}
		}},
		{"동료 표식 없음", func(b *peerBox) []string {
			return []string{"HC_PEER_OWNER_PID=" + strconv.Itoa(b.pids["lead"]), "HC_PEER_OWNER_START=" + b.starts["lead"]}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newPeerBox(t)
			b.session("lead", "")
			b.session("peer", "")
			if rc, e := b.edit("peer", "a.txt", c.env(b)...); rc != 0 {
				t.Fatalf("동료 첫 편집 rc=%d %s", rc, e)
			}
			b.write("a.txt")
			if f := b.owner("a.txt"); len(f) != 7 || strings.Contains(f[4], "via peer") {
				t.Errorf("위조인데 위임 칸을 썼다: %q", f)
			}
			if rc, e := b.edit("lead", "a.txt"); rc != 2 {
				t.Errorf("④ 위조 위임 — 리드 편집 rc=%d(want 2) %s", rc, e)
			}
			if rc, e := b.bash("lead", "git add a.txt"); rc != 2 {
				t.Errorf("④ 위조 위임 — 리드 git add rc=%d(want 2) %s", rc, e)
			}
		})
	}
}

// 옛 7칸 줄은 그대로 읽고(위임 없음), 위임이 없으면 새 판도 7칸을 쓴다(옛 판·hc-fill localsync가 읽는 꼴).
// 위임 줄은 8칸 pid·9칸 시작 시각이 모두 나여야 내 것이고, 상주 부모(language_server)는 위임을 받지 않는다
func TestLeaseLineCompat(t *testing.T) {
	const st = "Wed Dec  9 07:35:25 2026"
	g := &cg{mypid: "22", mystart: st}
	g.setOwner(strings.Join([]string{"s", "11", "st", "", "n", "t", "dir/a b.go"}, us))
	if g.oPID != "11" || g.oPath != "dir/a b.go" || g.oParentPID != "" || g.oParentStart != "" || g.mine() {
		t.Errorf("7칸: pid %q path %q parent %q/%q mine %v", g.oPID, g.oPath, g.oParentPID, g.oParentStart, g.mine())
	}
	g.setOwner(strings.Join([]string{"s", "11", "st", "", "n via peer t1", "t", "a.go", "22", st}, us))
	if g.oPath != "a.go" || g.oParentPID != "22" || g.oParentStart != st || !g.mine() {
		t.Errorf("9칸: path %q parent %q/%q mine %v", g.oPath, g.oParentPID, g.oParentStart, g.mine())
	}
	g.myShared, g.myKindDone = true, true
	if g.mine() {
		t.Error("상주 부모(language_server)가 위임 줄을 자기 것으로 읽었다")
	}
	g = &cg{mypid: "23", mystart: st, psc: map[string]string{"23": "Thu Dec 10 00:00:00 2026"}}
	g.setOwner(strings.Join([]string{"s", "11", "st", "", "n", "t", "a.go", "22", st}, us))
	if g.mine() {
		t.Error("다른 pid(형제 동료)가 위임 줄을 자기 것으로 읽었다")
	}
	g.setOwner(strings.Join([]string{"s", "11", "st", "", "n", "t", "a.go", "23", "Fri Jan  2 00:00:00 2026"}, us))
	if g.mine() {
		t.Error("시작 시각이 다른(pid 재사용) 위임 줄을 자기 것으로 읽었다")
	}
	ld := t.TempDir()
	g = &cg{meDone: true, sid: "s1", mypid: "1", mystart: "x", myname: "claude", stderr: &bytes.Buffer{}, psc: map[string]string{}, ppDone: true}
	if f := strings.Split(strings.TrimRight(g.own(ld, "a.go"), "\n"), us); len(f) != 7 {
		t.Errorf("위임 없는 줄은 7칸이어야: %q", f)
	}
}

// 감사 H1: 동료 편집 → 동료 종료 → 리드 편집 → 외부 세션 편집은 막힌다. 리드가 위임 줄을 이어 고치면 임대 주인을 리드로 다시 쓴다
// (고치기 전: touch만 해 주인이 끝난 동료로 남고, 외부 세션이 끝난 주인으로 읽어 넘겨받았다)
func TestPeerLeadTakesOverAfterPeerExit(t *testing.T) {
	b := newPeerBox(t)
	b.session("lead", "")
	b.session("peer", "")
	b.session("ext", "")
	if rc, e := b.edit("peer", "a.txt", b.delegate("lead")...); rc != 0 {
		t.Fatalf("동료 편집 rc=%d %s", rc, e)
	}
	b.write("a.txt")
	b.end("peer")
	if rc, e := b.edit("lead", "a.txt"); rc != 0 {
		t.Fatalf("리드 편집 rc=%d %s", rc, e)
	}
	if f := b.owner("a.txt"); len(f) != 7 || f[0] != "lead" || f[1] != strconv.Itoa(b.pids["lead"]) {
		t.Errorf("리드 편집 뒤 임대 주인이 리드가 아니다: %q", f)
	}
	if rc, e := b.edit("ext", "a.txt"); rc != 2 || !strings.Contains(e, "고치는 중") {
		t.Errorf("외부 세션 편집 rc=%d(want 2) %s", rc, e)
	}
}
