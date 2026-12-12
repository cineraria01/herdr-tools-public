package main

// ht-audit-fix-1212 N1 감사 1차 H-1: 남겨 둔 지휘의 watch 띄우기(heldWake → watchFor)를 실제 watch 프로세스에서 — heldWatch를 바꿔 끼우지
// 않는다. watch 진입은 startSetup을 안 불러 selfPath가 빈 채 `hc run … "" watch …`가 나갔고 watch.log에는 띄움으로 남았다. 또 부른 쪽 watch
// 터미널이 parent가 되어 그 watch가 끝나면 같이 끝났다 — 그 지휘(--parent <지휘>, 레인 띄우기 꼴)에 묶는다

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNOneHeldWakeRealRun(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 watch를 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	want, err := filepath.EvalSymlinks(bin)
	if err != nil {
		t.Fatal(err)
	}
	d := t.TempDir()
	p := d + "/p"
	if out, err := exec.Command("sh", "-c", "git init -q "+p+" && git -C "+p+" remote add origin https://example.com/team/proj").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	ed := d + "/st/hc-lane"
	for _, x := range []string{d + "/bin", ed} {
		if err := os.MkdirAll(x, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	fake := `#!/bin/sh
case $1 in
get) cat "$D/get.$2"; exit 0 ;;
ls) echo '{"machines":[],"terminals":[]}'; exit 0 ;;
run) for a in "$@"; do printf '%s\n' "$a"; done >"$D/run"; exit 0 ;;
send) printf '%s\t%s\n' "$2" "$3" >>"$D/send"; exit 0 ;;
esac
exit 0
`
	body := func(a string, pid int, cwd string, created int) string {
		return `{"address":"` + a + `","cwd":"` + cwd + `","created_ms":` + strconv.Itoa(created) + `,"foreground":{"name":"node","pid":7,"argv":["node","agent"],"cwd":"` +
			cwd + `"},"status":{"app":"x","state":"idle"},"name":"` + a + `","pid":` + strconv.Itoa(pid) + `,"state":"live"}`
	}
	files := map[string]string{
		d + "/bin/hc":    fake,
		d + "/get.tw":    body("tw", 1100, d, 100), // 도는 watch의 지휘(다른 곳)
		d + "/get.ta":    body("ta", 1200, p, 200), // 지금 P 폴더 지휘 — watch 없음
		ed + "/coord.tw": "tw\t1100\ttw\t0\n",
		ed + "/coord.ta": "ta\t1200\tta\t0\n",
		ed + "/events.tsv": strings.Join([]string{utcNow(), "m", "t5", "lane-p", "완료", "-", "끝", "1", "-", "t5@1", "*", "-",
			"example.com/team/proj"}, tab) + "\n",
	}
	for f, s := range files {
		if err := os.WriteFile(f, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c := exec.Command(bin, "watch", "--to", "tw")
	c.Env = []string{"PATH=" + d + "/bin:/usr/bin:/bin", "HOME=" + d, "XDG_STATE_HOME=" + d + "/st", "D=" + d, "HC_FILL_DATA=" + d + "/fill",
		"HC_LANE_WAIT_TICK=1", "HC_LANE_WATCH_IDLE=600"}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { c.Process.Kill(); c.Wait() }()
	waitFor(t, "hc run", func() bool { b, _ := os.ReadFile(d + "/run"); return len(b) > 0 })
	b, _ := os.ReadFile(d + "/run")
	args := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	i := -1
	for k, a := range args {
		if a == "watch" {
			i = k
		}
	}
	if i < 1 || args[i-1] != want || strings.Join(args[i:], " ") != "watch --all --to ta" {
		t.Errorf("프로그램 칸이 이 hc-lane 경로여야(%s): %q", want, args)
	}
	par := ""
	for k, a := range args {
		if a == "--parent" && k+1 < len(args) {
			par = args[k+1]
		}
	}
	if par != "ta" {
		t.Errorf("띄운 watch의 parent는 그 지휘 ta여야(부른 watch 터미널에 묶이지 않게): %q", args)
	}
	time.Sleep(time.Second)
	if s, _ := os.ReadFile(d + "/send"); len(s) != 0 {
		t.Errorf("ta 몫 소식을 tw에게 보냄: %q", s)
	}
}
