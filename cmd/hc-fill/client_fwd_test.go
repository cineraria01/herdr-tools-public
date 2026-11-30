package main

// 두 기계(aa·bb) 사이 넘김 — 가짜 hc는 exec --on <기계>를 그 기계 몫 HOME·설정·데이터로 돌리고(--env를 싣고) 진짜 hc exec --json 꼴로
// 돌려준다. 재감사 H2: 두 기계의 설정 local이 서로를 가리키면(옮기는 도중) 넘김이 끝없이 오갔고 add --brief는 종료 0인데 안 들어갔다

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fwdFakeHC = `#!/bin/sh
case "$1 $2" in
"machine ls") if [ "$FAKE_ME" = aa ]; then o=bb; else o=aa; fi; echo "{\"machines\":[{\"name\":\"$o\",\"state\":\"connected\"}]}"; exit 0;;
"ls --json") echo '{"terminals":[]}'; exit 0;;
esac
[ "$1" = exec ] || exit 1
echo "$FAKE_ME $*" | cut -c1-200 >>"$FAKE_T/hc.log"
[ "$(wc -l <"$FAKE_T/hc.log")" -le 12 ] || { echo '{"error":{"kind":"x","message":"DEPTH-CAP"}}' >&2; exit 4; }
js=; to=
while [ "$1" != -- ]; do case $1 in --on) to=$2; shift;; --json) js=1;; --env) export "$2"; shift;; esac; shift; done; shift
export FAKE_ME=$to HOME=$FAKE_T/$to HERDR_TOOLS_CONFIG=$FAKE_T/$to/conf HC_FILL_DATA=$FAKE_T/$to/data HC_LANE_MACHINE=$to
[ -n "$js" ] || exec "$@"
o=$(mktemp) e=$(mktemp); "$@" >"$o" 2>"$e"; rc=$?
printf '{"code":%d,"ms":1,"signal":null,"stderr":"%s","stdout":"%s","timed_out":false,"truncated":false}\n' "$rc" "$(base64 <"$e" | tr -d '\n')" "$(base64 <"$o" | tr -d '\n')"
rm -f "$o" "$e"; exit 0
`

// fwdKit: 지은 hc-fill과 두 기계 집(T/aa·T/bb — 각자 설정 local)
type fwdKit struct {
	t      *testing.T
	T, bin string
}

func newFwdKit(t *testing.T, localAA, localBB string) fwdKit {
	t.Helper()
	k := fwdKit{t: t, T: t.TempDir()}
	k.bin = k.T + "/bin/hc-fill"
	if out, err := exec.Command("go", "build", "-o", k.bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("빌드: %v %s", err, out)
	}
	ctlWrite(t, k.T+"/bin/hc", fwdFakeHC)
	os.Chmod(k.T+"/bin/hc", 0o755)
	for m, l := range map[string]string{"aa": localAA, "bb": localBB} {
		ctlWrite(t, k.T+"/"+m+"/conf/hc-fill.tsv", "local "+l+"\nmachine aa 2 - -\nmachine bb 2 - -\nrepo app aa /nowhere/app\nrepo app bb /nowhere/app\n")
		ctlWrite(t, k.T+"/"+m+"/data/queue.tsv", "")
		if err := os.MkdirAll(k.T+"/"+m+"/.local/bin", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(k.bin, k.T+"/"+m+"/.local/bin/hc-fill"); err != nil {
			t.Fatal(err)
		}
	}
	ctlWrite(t, k.T+"/b.md", "# 작은 레인\n할 일\n")
	return k
}

// on: 기계 m에서 hc-fill(60초 상한 — 고치기 전 판은 깊이 상한까지 오간다)
func (k fwdKit) on(m string, args ...string) (out, se string, rc int) {
	k.t.Helper()
	c := exec.Command(k.bin, args...)
	c.Dir = k.T
	c.Env = append(os.Environ(), "FAKE_T="+k.T, "FAKE_ME="+m, "HOME="+k.T+"/"+m, "HERDR_TOOLS_CONFIG="+k.T+"/"+m+"/conf",
		"HC_FILL_DATA="+k.T+"/"+m+"/data", "HC_LANE_MACHINE="+m, "HC_TERMINAL_ID=t0", "PATH="+k.T+"/bin:/usr/bin:/bin",
		"HERDR_TOOLS_OPLOG="+k.T+"/ops.tsv", "HC_FILL_FWD=")
	var o, e strings.Builder
	c.Stdout, c.Stderr = &o, &e
	c.Run()
	return o.String(), e.String(), c.ProcessState.ExitCode()
}

func (k fwdKit) hops() int {
	b, _ := os.ReadFile(k.T + "/hc.log")
	return strings.Count(string(b), "\n")
}

// 설정 local이 엇갈림(aa는 local bb, bb는 local aa): status·add --brief 모두 한 번만 넘어가고 75와 까닭, 줄은 어디에도 조용히 생기지 않는다
func TestFwdCrossedLocal(t *testing.T) {
	k := newFwdKit(t, "bb", "aa")
	for _, args := range [][]string{{"status"}, {"add", "--name", "x1", "--project", "app", "--brief", "b.md"}, {"watch"}} {
		os.Remove(k.T + "/hc.log")
		_, se, rc := k.on("aa", args...)
		if args[0] == "watch" { // 상주는 넘기지 않고 이 기계에서 거절(넘김 없음)
			if rc != 0 || k.hops() != 0 {
				t.Errorf("watch: 종료 %d 넘김 %d — 0·0이어야: %s", rc, k.hops(), se)
			}
			continue
		}
		if rc != 75 || !strings.Contains(se, "설정 local이 두 기계에서 다르다") || k.hops() != 1 {
			t.Errorf("%v: 종료 %d(75여야) 넘김 %d번(1이어야) 글 %q", args, rc, k.hops(), se)
		}
	}
	for _, m := range []string{"aa", "bb"} {
		if b, _ := os.ReadFile(k.T + "/" + m + "/data/queue.tsv"); len(b) != 0 {
			t.Errorf("%s 대기열에 줄이 생겼다: %q", m, b)
		}
	}
}

// 설정이 맞으면(둘 다 local bb) 그대로 넘겨 돈다 — 표식은 받는 쪽에서 「여기서」를 막지 않고, 받은 쪽 자식에게 물려주지 않는다
func TestFwdAligned(t *testing.T) {
	k := newFwdKit(t, "bb", "bb")
	if _, se, rc := k.on("aa", "status"); rc != 0 || k.hops() != 1 {
		t.Fatalf("맞는 설정 status: 종료 %d 넘김 %d: %s", rc, k.hops(), se)
	}
	if b, _ := os.ReadFile(k.T + "/hc.log"); !strings.Contains(string(b), "--env HC_FILL_FWD=aa") {
		t.Errorf("넘김에 보낸 기계 표식이 없다: %s", b)
	}
	if _, err := os.Stat(filepath.Join(k.T, "bb/data/handed-off")); err == nil {
		t.Errorf("표식이 생겼다")
	}
	// status --owner tN은 이 기계 터미널(재감사 L26), 글 인자의 -h는 사용법이 아니라 넘긴다(L25)
	os.Remove(k.T + "/hc.log")
	k.on("aa", "status", "--owner", "t0")
	k.on("aa", "tell", "x1", "-h")
	if b, _ := os.ReadFile(k.T + "/hc.log"); !strings.Contains(string(b), "status --owner aa/t0") || !strings.Contains(string(b), "tell x1 -h") {
		t.Errorf("--owner 접두·-h 넘김:\n%s", b)
	}
}
