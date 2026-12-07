package machineos

// 기계 OS 등록부 시험 — 가짜 hc(PATH 앞)만 쓴다. 기계 상태는 $FAKE/m/<기계>/ 파일: uname(있으면 그 글로 uname -s 종료 0, 없으면 sh·uname을
// 못 띄운 꼴 종료 1), ver(있으면 cmd /c ver 출력 종료 0, 없으면 종료 1), down(있으면 모든 exec가 닿지 않은 꼴 종료 1).
// 기계 목록은 $FAKE/machines.json, 부른 exec는 $FAKE/calls에 「기계 명령」 한 줄씩

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fakeHC = `#!/bin/sh
S=$FAKE
case "$1" in
  machine) cat "$S/machines.json" ;;
  exec) shift; m=
    while [ "$1" != -- ]; do case $1 in --on) m=$2; shift ;; --timeout) shift ;; esac; shift; done; shift
    echo "$m $*" >>"$S/calls"
    d=$S/m/$m
    [ -e "$d/down" ] && { echo '{"error":{"hint":"","kind":"connect_failed","message":"connection refused"}}' >&2; exit 1; }
    case "$*" in
      "uname -s") [ -f "$d/uname" ] && { cat "$d/uname"; exit 0; } ;;
      "cmd /c ver") [ -f "$d/ver" ] && { cat "$d/ver"; exit 0; } ;;
    esac
    printf '{"error":{"hint":"check the program","kind":"spawn_failed","message":"cannot start %s: program not found"}}\n' "$1" >&2; exit 1 ;;
  *) echo "fake hc: $*" >&2; exit 2 ;;
esac
`

type fake struct {
	t   *testing.T
	dir string
}

func newFake(t *testing.T) *fake {
	t.Helper()
	d, bin := t.TempDir(), t.TempDir()
	put(t, filepath.Join(bin, "hc"), fakeHC, 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE", d)
	t.Setenv("HOME", t.TempDir())
	f := &fake{t, d}
	f.machines(`{"machines":[]}`)
	negMu.Lock()
	neg = map[string]time.Time{} // 실패 기억은 프로세스 안 — 시험마다 새로
	negMu.Unlock()
	t.Cleanup(func() { negNow = time.Now })
	return f
}

func put(t *testing.T, p, s string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), mode); err != nil {
		t.Fatal(err)
	}
}

func (f *fake) machines(js string) { put(f.t, f.dir+"/machines.json", js+"\n", 0o644) }
func (f *fake) set(m, k, v string) { put(f.t, filepath.Join(f.dir, "m", m, k), v, 0o644) }
func (f *fake) unset(m, k string)  { os.Remove(filepath.Join(f.dir, "m", m, k)) }
func (f *fake) resetCalls()        { os.Remove(f.dir + "/calls") }
func (f *fake) calls() string      { b, _ := os.ReadFile(f.dir + "/calls"); return string(b) }
func (f *fake) callsOn(m string) int {
	n := 0
	for _, l := range strings.Split(f.calls(), "\n") {
		if strings.HasPrefix(l, m+" ") {
			n++
		}
	}
	return n
}

func registry(t *testing.T) string {
	t.Helper()
	p, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	return string(b)
}

var bg = context.Background()

// uname이 Darwin·Linux면 그 OS — 등록부에 기계·OS·hc 기계 id를 적고, 다음에는 묻지 않는다
func TestOfUname(t *testing.T) {
	f := newFake(t)
	f.machines(`{"machines":[{"name":"mac","id":"i-mac"},{"name":"lx","id":"i-lx"}]}`)
	f.set("mac", "uname", "Darwin\n")
	f.set("lx", "uname", "Linux\n")
	if got := Of(bg, "mac"); got != Darwin {
		t.Fatalf("mac: %q", got)
	}
	if got := Of(bg, "lx"); got != Linux {
		t.Fatalf("lx: %q", got)
	}
	r := registry(t)
	if !strings.Contains(r, "mac\tDarwin\ti-mac\t") || !strings.Contains(r, "lx\tLinux\ti-lx\t") {
		t.Fatalf("등록부:\n%s", r)
	}
	f.resetCalls()
	f.unset("lx", "uname") // 등록부에 있으면 다시 묻지 않는다(지금 uname이 못 떠도)
	if got := Of(bg, "lx"); got != Linux || f.calls() != "" {
		t.Fatalf("등록부를 안 봤다: %q, 부름:\n%s", got, f.calls())
	}
}

// uname을 못 띄우고 cmd /c ver가 Microsoft Windows면 Windows
func TestOfWindows(t *testing.T) {
	f := newFake(t)
	f.machines(`{"machines":[{"name":"win","id":"i-win"}]}`)
	f.set("win", "ver", "\r\nMicrosoft Windows [Version 10.0.26100.4349]\r\n")
	if got := Of(bg, "win"); got != Windows {
		t.Fatalf("win: %q\n%s", got, f.calls())
	}
	if c := f.calls(); !strings.Contains(c, "win uname -s") || !strings.Contains(c, "win cmd /c ver") {
		t.Fatalf("묻는 차례:\n%s", c)
	}
	if r := registry(t); !strings.Contains(r, "win\tWindows\ti-win\t") {
		t.Fatalf("등록부:\n%s", r)
	}
}

// 둘 다 답이 없으면(닿지 않음) 모름 — 적지 않고, 다음에 다시 묻는다. 꼴이 다른 답(cmd 있는데 Windows 글이 아님·uname 다른 OS)도 모름
func TestOfUnknownNotRecorded(t *testing.T) {
	f := newFake(t)
	f.machines(`{"machines":[{"name":"off","id":"i-off"},{"name":"odd","id":"i-odd"}]}`)
	f.set("off", "down", "")
	f.set("odd", "uname", "MINGW64_NT-10.0\n")
	f.set("odd", "ver", "something else\n")
	for _, m := range []string{"off", "odd", "nolist"} {
		if got := Of(bg, m); got != Unknown {
			t.Fatalf("%s: %q", m, got)
		}
	}
	if r := registry(t); r != "" {
		t.Fatalf("모름을 적었다:\n%s", r)
	}
	f.resetCalls()
	negNow = func() time.Time { return time.Now().Add(negTTL) } // 실패 기억(TestOfNegativeCache)이 지난 뒤
	Of(bg, "off")
	if f.callsOn("off") != 2 {
		t.Fatalf("다음에 다시 묻지 않았다:\n%s", f.calls())
	}
	if got := Of(bg, ""); got != Unknown {
		t.Fatalf("빈 이름: %q", got)
	}
}

// hc 기계 id가 바뀌면(같은 이름의 다른 기계) 다시 묻는다 — 등록부의 옛 OS를 믿지 않는다
func TestOfIDChangedReprobes(t *testing.T) {
	f := newFake(t)
	f.machines(`{"machines":[{"name":"box","id":"i-1"}]}`)
	f.set("box", "ver", "Microsoft Windows [Version 10.0.1]\n")
	if got := Of(bg, "box"); got != Windows {
		t.Fatalf("처음: %q", got)
	}
	f.machines(`{"machines":[{"name":"box","id":"i-2"}]}`)
	f.set("box", "uname", "Linux\n")
	f.resetCalls()
	if got := Of(bg, "box"); got != Linux || f.callsOn("box") != 1 {
		t.Fatalf("id가 바뀌었는데: %q\n%s", got, f.calls())
	}
	if r := registry(t); !strings.Contains(r, "box\tLinux\ti-2\t") || strings.Contains(r, "Windows") {
		t.Fatalf("등록부:\n%s", r)
	}
	// id가 바뀌었는데 이번에 답이 없으면 모름(옛 OS로 판단하지 않는다)
	f.machines(`{"machines":[{"name":"box","id":"i-3"}]}`)
	f.set("box", "down", "")
	if got := Of(bg, "box"); got != Unknown {
		t.Fatalf("id 바뀜 + 닿지 않음: %q", got)
	}
}

// 옛 herdr-sync 기억(~/.local/state/herdr-sync/machine-os.tsv, 「기계<TAB>OS」)은 읽어 넘긴다 — Known에 보이고, 적을 때 새 등록부로 옮긴다
func TestOldFileMigrated(t *testing.T) {
	f := newFake(t)
	h, _ := os.UserHomeDir()
	put(t, h+"/.local/state/herdr-sync/machine-os.tsv", "lx\tLinux\nmac\tDarwin\nbroken\nodd\tPlan9\n", 0o644)
	k := Known()
	if k["lx"] != Linux || k["mac"] != Darwin || len(k) != 2 {
		t.Fatalf("옛 기억: %v", k)
	}
	f.machines(`{"machines":[{"name":"w","id":"i-w"}]}`)
	if err := Note(bg, map[string]string{"w": Darwin, "bad": "Plan9"}); err != nil {
		t.Fatal(err)
	}
	r := registry(t)
	if !strings.Contains(r, "lx\tLinux\t\t") || !strings.Contains(r, "w\tDarwin\ti-w\t") || strings.Contains(r, "Plan9") {
		t.Fatalf("새 등록부:\n%s", r)
	}
	// 옛 줄은 id가 없다 — 지금 id가 있으면 Of는 한 번 다시 묻는다(양성 확인)
	f.machines(`{"machines":[{"name":"lx","id":"i-lx"}]}`)
	f.set("lx", "uname", "Linux\n")
	f.resetCalls()
	if got := Of(bg, "lx"); got != Linux || f.callsOn("lx") != 1 {
		t.Fatalf("옛 줄: %q\n%s", got, f.calls())
	}
	if r := registry(t); !strings.Contains(r, "lx\tLinux\ti-lx\t") {
		t.Fatalf("다시 물은 뒤 등록부:\n%s", r)
	}
}

// 기계 목록을 못 읽어도(hc 실패) 등록부의 id 빈 줄은 그대로 쓰고, Note는 id 없이 적는다
func TestMachineListFails(t *testing.T) {
	f := newFake(t)
	put(t, f.dir+"/machines.json", "not json", 0o644)
	if err := Note(bg, map[string]string{"lx": Linux}); err != nil {
		t.Fatal(err)
	}
	f.resetCalls()
	if got := Of(bg, "lx"); got != Linux || f.calls() != "" {
		t.Fatalf("%q\n%s", got, f.calls())
	}
}

// hc machine ls가 연결 끊김(disconnected)으로 알린 미등록 기계에는 60초 묻기(exec)를 붙이지 않고 바로 모름
func TestOfDisconnectedSkipsAsk(t *testing.T) {
	f := newFake(t)
	f.machines(`{"machines":[{"name":"gone","id":"i-gone","state":"disconnected"}]}`)
	f.set("gone", "down", "")
	if got := Of(bg, "gone"); got != Unknown {
		t.Fatalf("disconnected: %q", got)
	}
	if f.callsOn("gone") != 0 {
		t.Fatalf("연결 끊긴 기계에 exec 묻기를 호출했다:\n%s", f.calls())
	}
}
