//go:build !windows

package main

// ht-balance-remote-add(2026-12-02): 붙일 수 없는 worker(다른 기계·없는·끝난 터미널)가 pending에 남아 --watch가 2초마다 포커스를
// 옮기며 되붙였다. 입구 거절·되붙이기 전 거르기·같은 까닭 상한을 가짜 herdr-app·가짜 hc·임시 HOME으로 본다.

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 가짜 herdr-app(tests/util fakeHerdrApp 꼴): 부른 인자는 한 줄씩 FAKE_HA_LOG. keep은 포커스된 칸 뒤에 넣되, 그 탭과 다른 기계의
// 터미널이면 Herdr처럼 거절한다. do 인자의 terminal이 err_on과 같으면 {"error": "nope"}
const fakeApp = `#!/usr/bin/env python3
import json, os, sys
a = sys.argv[1:]
with open(os.environ["FAKE_HA_LOG"], "a") as f:
    f.write(" ".join(a) + "\n")
p = os.environ["FAKE_HA_STATE"]; st = json.load(open(p))
def find(key, val):
    for tab in st["tabs"]:
        for i, x in enumerate(tab["terminals"]):
            if x[key] == val:
                return tab, i
    return None, None
mach = lambda s: s.split("/")[0] if "/" in s else ""
if a[0] == "ls":
    print(json.dumps({"spaces": [{"name": "s", "tabs": st["tabs"]}]}))
elif a[0] == "status":
    print(json.dumps({"focused_pane": st["focused"]}))
elif a[0] == "do":
    kw = json.loads(a[2]); t = kw.get("terminal")
    if t and t == st.get("err_on"):
        print(json.dumps({"error": "nope"})); sys.exit(0)
    if a[1] == "terminal.park":
        tab, i = find("terminal", t); st["parked"][t] = tab["terminals"].pop(i)
    elif a[1] == "pane.focus":
        st["focused"] = kw["pane"] if "pane" in kw else find("terminal", t)[0]["terminals"][find("terminal", t)[1]]["pane"]
    elif a[1] == "terminal.keep":
        tab, i = find("pane", st["focused"])
        if mach(t) != mach(tab["id"]):
            print(json.dumps({"error": "A terminal's pane must stay on its own machine."})); sys.exit(0)
        x = st["parked"].pop(t, None) or {"terminal": t, "name": None, "app": None}
        st["n"] += 1; x["pane"] = "n%d" % st["n"]
        tab["terminals"].insert(i + 1, x)
    print("{}")
    json.dump(st, open(p, "w"))
`

// 가짜 hc: hc get <주소> --json — FAKE_HC_GONE(빈칸으로 나눈 주소)에 있으면 not_found(종료 3, 오류는 표준 오류), 그 밖은 모름(종료 9)
const fakeHc = `#!/bin/sh
for g in $FAKE_HC_GONE; do
  [ "$1 $2" = "get $g" ] && { echo '{"error":{"kind":"not_found","message":"no terminal"}}' >&2; exit 3; }
done
exit 9
`

// fakeEnv: 임시 HOME·PATH(가짜 herdr-app·hc)·가짜 상태(탭 tabID 하나). 돌려주는 것은 시험 폴더
func fakeEnv(t *testing.T, tabID, terms, errOn string) string {
	t.Helper()
	d := t.TempDir()
	for name, body := range map[string]string{"herdr-app": fakeApp, "hc": fakeHc} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 없음 — 가짜 herdr-app을 못 띄움")
	}
	t.Setenv("HOME", d)
	t.Setenv("PATH", d+":"+filepath.Dir(py)+":/usr/bin:/bin")
	t.Setenv("FAKE_HA_STATE", filepath.Join(d, "state.json"))
	t.Setenv("FAKE_HA_LOG", filepath.Join(d, "ha.log"))
	t.Setenv("FAKE_HC_GONE", "")
	st := `{"n": 0, "focused": "p0", "err_on": "` + errOn + `", "parked": {}, "tabs": [{"id": "` + tabID + `", "terminals": [` + terms + `]}]}`
	if err := os.WriteFile(filepath.Join(d, "state.json"), []byte(st), 0o644); err != nil {
		t.Fatal(err)
	}
	return d
}

func haLog(t *testing.T, d string) string {
	b, _ := os.ReadFile(filepath.Join(d, "ha.log"))
	return string(b)
}

func cut(t *testing.T, d string) { // 그 뒤 호출만 보게 ha.log를 비운다
	if err := os.WriteFile(filepath.Join(d, "ha.log"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// stdout: f가 표준 출력에 쓴 것
func stdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	ch := make(chan string)
	go func() { b, _ := io.ReadAll(r); ch <- string(b) }()
	defer func() { os.Stdout = old }()
	f()
	w.Close()
	return <-ch
}

const lead2 = `{"terminal": "t0", "pane": "p0", "name": "lead", "app": "claude"}, {"terminal": "t1", "pane": "p1", "name": "lane-a", "app": null}`

// 원격 주소 --add: 화면에 손대기 전에 종료 2·한 줄, herdr-app은 ls뿐(pane.focus·park·keep 0번), pending 없음
func TestAddForeignRejected(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "herdr-balance")
	if b, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("빌드: %v %s", err, b)
	}
	d := fakeEnv(t, "tab1", lead2, "")
	c := exec.Command(bin, "--main", "t0", "--add", "t1", "far/t30")
	var se strings.Builder
	c.Stderr = &se
	err := c.Run()
	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	}
	if rc != 2 || strings.Count(se.String(), "\n") != 1 || !strings.Contains(se.String(), "far/t30") ||
		!strings.Contains(se.String(), "다른 기계 터미널은 그 기계 공간에 보인다 — 붙이지 않음") {
		t.Errorf("종료 2·한 줄이어야 (rc=%d err=%q)", rc, se.String())
	}
	if l := haLog(t, d); strings.Contains(l, "do ") || strings.Contains(l, "status") {
		t.Errorf("ls 말고는 herdr-app을 부르지 않아야(pane.focus·park·keep 0번):\n%s", l)
	}
	if _, err := os.Stat(pendingPath("tab1")); err == nil {
		t.Error("pending 파일이 생김")
	}
}

// pending에 붙일 수 없는 worker(다른 기계·hc가 없다고 한 것)가 든 채 --watch 회차 여러 번: 첫 회차에 그 worker를 빼고 맞추고
// pending을 지운다. 그 뒤 회차엔 pane.focus 0번
func TestWatchDropsUnattachablePending(t *testing.T) {
	for _, c := range []struct{ name, w, gone string }{
		{"다른 기계", "far/t30", ""},
		{"없는 터미널", "t7", "t7"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := fakeEnv(t, "tab1", lead2, "")
			t.Setenv("FAKE_HC_GONE", c.gone)
			if err := savePending("tab1", []string{"t1", c.w}); err != nil {
				t.Fatal(err)
			}
			seen, fails := map[string]seenAt{}, map[string]retry{}
			var err error
			out := stdout(t, func() { err = round(context.Background(), nil, seen, fails) })
			if err != nil || !strings.Contains(out, `맞춤 {"tab": "tab1", "main": "t0", "workers": ["t1"]}`) {
				t.Fatalf("첫 회차에 빼고 맞춤이어야 (err=%v out=%q)", err, out)
			}
			if strings.Contains(haLog(t, d), c.w) {
				t.Errorf("%s에 herdr-app을 부름:\n%s", c.w, haLog(t, d))
			}
			if _, err := os.Stat(pendingPath("tab1")); err == nil {
				t.Error("pending이 남음")
			}
			cut(t, d)
			for i := 0; i < 3; i++ {
				stdout(t, func() { err = round(context.Background(), nil, seen, fails) })
			}
			if n := strings.Count(haLog(t, d), "pane.focus"); err != nil || n != 0 {
				t.Errorf("그 뒤 회차에 pane.focus %d번 (err=%v)", n, err)
			}
		})
	}
}

// 같은 까닭으로 reattachTries번 이어 지면 그 탭은 그만 — keep은 그만큼만, 「사람이 볼 것」 한 번, n번째는 처음·10번마다
func TestWatchReattachGivesUp(t *testing.T) {
	d := fakeEnv(t, "tab1", lead2, "t8")
	if err := savePending("tab1", []string{"t1", "t8"}); err != nil {
		t.Fatal(err)
	}
	seen, fails := map[string]seenAt{}, map[string]retry{}
	out := stdout(t, func() {
		for i := 0; i < reattachTries+3; i++ {
			if err := round(context.Background(), nil, seen, fails); err != nil {
				t.Errorf("회차 %d: %v", i, err)
			}
		}
	})
	if n := strings.Count(haLog(t, d), `terminal.keep {"terminal": "t8"`); n != reattachTries {
		t.Errorf("t8 keep %d번 — %d번이어야", n, reattachTries)
	}
	if n := strings.Count(out, "사람이 볼 것"); n != 1 {
		t.Errorf("「사람이 볼 것」 %d번:\n%s", n, out)
	}
	if !strings.Contains(out, "1번째") || !strings.Contains(out, "10번째") || strings.Contains(out, "2번째") {
		t.Errorf("n번째는 처음·10번마다:\n%s", out)
	}
	if _, err := os.Stat(pendingPath("tab1")); err != nil {
		t.Error("pending은 사람이 보게 남아야")
	}
	// 사람이 pending을 지우면 다시 센다
	if err := os.Remove(pendingPath("tab1")); err != nil {
		t.Fatal(err)
	}
	stdout(t, func() { round(context.Background(), nil, seen, fails) })
	if _, ok := fails["tab1"]; ok {
		t.Error("pending이 없어지면 센 것을 지워야")
	}
}

// machineOf·foreign: 주소 앞 「기계/」로 가르고, 탭 id·지휘 주소 어느 하나와 같으면 같은 기계
func TestForeign(t *testing.T) {
	if g := strings.Join(foreign([]string{"t1", "w1/t2"}, "tb5c8", "t34x"), ","); g != "w1/t2" { // 2026-12-02 사고 꼴
		t.Error(g)
	}
	if g := strings.Join(foreign([]string{"w1/t1", "t2", "w2/t3"}, "w1/tab", "w1/t0"), ","); g != "t2,w2/t3" {
		t.Error(g)
	}
	if g := foreign([]string{"t5"}, "tab", "c/t1"); g != nil { // hc-fill이 이 기계 이름을 붙인 지휘 주소로 부름
		t.Error(g)
	}
	if g := foreign([]string{"t9"}, "w9/tab1", "t0"); g != nil { // TestHerdrBalance의 화면 꼴(탭 id만 머리가 있음)
		t.Error(g)
	}
	b, _ := json.Marshal(foreign(nil, "tab", "t0"))
	if string(b) != "null" {
		t.Error(string(b))
	}
}
