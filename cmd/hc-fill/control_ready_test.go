package main

// 받는 기계 준비 점검(control handoff --dry-run·control status, docs/ops/control-host.md 「받는 기계 준비」): 가짜 집 두 벌 —
// 이 기계(here)는 설정을 갖고, 받는 기계(ctl1)는 가짜 hc exec가 HOME을 바꿔 흉내 낸다. 받는 쪽에 착지 뒤 명령·토큰·틀·폴더가
// 없으면 그 줄마다 「받는 기계 준비 안 됨」, 다 있으면 한 줄, 설정이 없으면(기계 하나 기본) 아무 줄도 없다

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// ctlReadySetup: ctlSetup 위에 점검할 설정(on-land·pr_token_cmd·ops_agent_launch·손잡이 pr_human me·nas_retention_host here·sweep.nas_ref_repo).
// PATH는 가짜 bin과 시스템 폴더만(이 기계에 깔린 진짜 도구가 찾히지 않게), gh는 그 집의 .gh-login을 찍는다
func ctlReadySetup(t *testing.T) (src, dst string) {
	t.Helper()
	src, dst = ctlSetup(t)
	hc, err := exec.LookPath("hc")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Dir(hc)
	ctlExe(t, bin+"/gh", "#!/bin/sh\ncat \"$HOME/.gh-login\" 2>/dev/null\n")
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("HOME", src)
	t.Setenv("HERDR_TOOLS_CONFIG", "") // 비면 두 쪽 모두 그 집의 ~/.config/herdr-tools
	cfg := src + "/.config/herdr-tools"
	ctlWrite(t, cfg+"/knobs.tsv", "pr_human\tme,carol\nnas_retention_host\there\n")
	ctlWrite(t, cfg+"/config", "sweep.nas_ref_repo tools ~/work/tools-ref\n")
	ctlWrite(t, src+"/.gh-login", "alice\n")
	knobOnce, knobES = sync.Once{}, nil
	oc := confLines
	t.Cleanup(func() { confLines = oc; knobOnce, knobES = sync.Once{}, nil })
	confLines = []string{
		"local here",
		"repo tools here " + src + "/work/tools",
		"repo tools ctl1 ~/work/tools",
		"on-land deploy tools FOO=1 tooldeploy --landed",
		`pr_token_cmd cat "$HOME/.config/bot/token"`,
		`ops_agent_launch "$HOME/.local/bin/agentrun" --name "$HC_FILL_AGENT_NAME"`, // 변수 든 첫 낱말은 그 기계에서 펼쳐 본다(감사 atpbd7b 낮음 1)
	}
	return src, dst
}

func ctlExe(t *testing.T, p, body string) {
	t.Helper()
	ctlWrite(t, p, body)
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

// ctlLinesWith: 출력에서 want를 모두 담은 줄 수
func ctlLinesWith(out string, want ...string) int {
	n := 0
	for _, l := range strings.Split(out, "\n") {
		ok := true
		for _, w := range want {
			ok = ok && strings.Contains(l, w)
		}
		if ok {
			n++
		}
	}
	return n
}

// 받는 쪽에 아무것도 없으면 다섯 갈래(폴더·명령·토큰·틀·NAS 클론)와 pr_human me가 모두 줄로 나오고, 받는 쪽에는 아무것도 안 생긴다.
// 다 갖추면 「모두 있음」 한 줄뿐
func TestControlReadyDryRun(t *testing.T) {
	_, dst := ctlReadySetup(t)
	ctlWrite(t, dst+"/.gh-login", "bob\n")
	before := ctlFiles(t, dst)
	out := captured(t, func() {
		if rc := ctlHandoff("ctl1", true); rc != 0 {
			t.Errorf("dry-run 종료 %d", rc)
		}
	})
	t.Logf("받는 쪽이 비었을 때 dry-run:\n%s", out)
	for _, want := range [][]string{
		{"받는 기계 준비 안 됨", "on-land deploy", "~/work/tools", "폴더"},
		{"받는 기계 준비 안 됨", "on-land deploy", "tooldeploy"},
		{"받는 기계 준비 안 됨", "pr_token_cmd"},
		{"받는 기계 준비 안 됨", "ops_agent_launch", "agentrun"},
		{"받는 기계 준비 안 됨", "ops-agent.md"},
		{"받는 기계 준비 안 됨", "sweep.nas_ref_repo", "~/work/tools-ref"},
		{"받는 기계 준비 안 됨", "pr_human", "bob", "alice", "pr_human alice,carol"},
	} {
		if ctlLinesWith(out, want...) != 1 {
			t.Errorf("%q 줄이 하나여야:\n%s", want, out)
		}
	}
	if now := ctlFiles(t, dst); len(now) != len(before) {
		t.Errorf("dry-run 점검이 받는 쪽에 파일을 만들었다: %d → %d", len(before), len(now))
	}

	ctlExe(t, dst+"/.local/bin/tooldeploy", "#!/bin/sh\n")
	ctlExe(t, dst+"/.local/bin/agentrun", "#!/bin/sh\n")
	ctlWrite(t, dst+"/.config/bot/token", "tok-secret\n")
	ctlWrite(t, dst+"/.config/herdr-tools/ops-agent.md", "틀\n")
	ctlWrite(t, dst+"/.gh-login", "alice\n")
	for _, d := range []string{"/work/tools", "/work/tools-ref"} {
		if err := os.MkdirAll(dst+d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out = captured(t, func() { ctlHandoff("ctl1", true) })
	if strings.Contains(out, "준비 안 됨") || ctlLinesWith(out, "받는 기계 준비: 점검 7개 모두 있음") != 1 {
		t.Errorf("다 갖춘 받는 쪽:\n%s", out)
	}
	if strings.Contains(out, "tok-secret") {
		t.Error("토큰 값이 출력에 나왔다")
	}
}

// 실제 넘김 끝도 dry-run과 같은 줄 — 살아 있는 손잡이(상태 knobs.tsv)로 둔 pr_human·nas_retention_host는 넘김이 그 파일을 옮긴 뒤에도
// 읽혀야 한다(감사 atpbd7b 중간 1: 캐시가 빈 CLI에서는 끝에서 처음 읽어 기본 「-」로 빠졌다)
func TestControlReadyLiveKnobsAfterHandoff(t *testing.T) {
	src, dst := ctlReadySetup(t)
	ctlWrite(t, src+"/.config/herdr-tools/knobs.tsv", "")
	ctlWrite(t, src+"/.local/state/herdr-ops/knobs.tsv",
		"pr_human\tme,carol\t지휘\t시험\t1\t-\t0\nnas_retention_host\there\t지휘\t시험\t1\t-\t0\n")
	ctlWrite(t, dst+"/.gh-login", "bob\n")
	for _, dry := range []bool{true, false} {
		knobOnce, knobES = sync.Once{}, nil // CLI 한 번처럼 손잡이 캐시가 빈 채로
		out := captured(t, func() {
			if rc := ctlHandoff("ctl1", dry); rc != 0 {
				t.Errorf("dry=%v 종료 %d", dry, rc)
			}
		})
		if ctlLinesWith(out, "받는 기계 준비 안 됨", "pr_human alice,carol") != 1 || ctlLinesWith(out, "받는 기계 준비 안 됨", "sweep.nas_ref_repo") != 1 {
			t.Errorf("dry=%v: 살아 있는 손잡이 줄이 빠졌다:\n%s", dry, out)
		}
	}
}

// 받는 기계에 닿지 않으면 모름 한 줄(넘김을 막지는 않는다 — dry-run 종료 0)
func TestControlReadyUnknown(t *testing.T) {
	ctlReadySetup(t)
	t.Setenv("FAKE_EXEC_FAIL", "1")
	out := captured(t, func() {
		if rc := ctlHandoff("ctl1", true); rc != 0 {
			t.Errorf("dry-run 종료 %d", rc)
		}
	})
	if ctlLinesWith(out, "받는 기계 준비: 모름") != 1 || strings.Contains(out, "준비 안 됨") {
		t.Errorf("닿지 않을 때:\n%s", out)
	}
}

// 점검할 설정이 하나도 없으면(본보기 설정) 준비 줄도 launchd 줄도 없다 — 지금과 같은 출력
func TestControlReadyNoConfig(t *testing.T) {
	ctlSetup(t)
	oc := confLines
	t.Cleanup(func() { confLines = oc })
	confLines = []string{"local here"}
	out := captured(t, func() { ctlHandoff("ctl1", true); ctlStatus() })
	if strings.Contains(out, "준비") || strings.Contains(out, "launchd") {
		t.Errorf("설정 없는 기본에 준비·launchd 줄:\n%s", out)
	}
}

// status는 이 기계(제어 기계)에서 같은 점검을 돌린다 — 이 기계 몫이라 pr_human me는 견주지 않는다
func TestControlReadyStatus(t *testing.T) {
	src, _ := ctlReadySetup(t)
	out := captured(t, func() { ctlStatus() })
	if ctlLinesWith(out, "이 기계 준비 안 됨", "tooldeploy") != 1 || ctlLinesWith(out, "이 기계 준비 안 됨", "pr_token_cmd") != 1 || strings.Contains(out, "pr_human") {
		t.Errorf("status 준비 줄:\n%s", out)
	}
	ctlExe(t, src+"/.local/bin/tooldeploy", "#!/bin/sh\n")
	if out := captured(t, func() { ctlStatus() }); ctlLinesWith(out, "tooldeploy") != 0 {
		t.Errorf("이 기계에 깐 뒤에도 tooldeploy 줄:\n%s", out)
	}
}

// 넘긴 뒤 이 기계 launchd에 대기열 지킴이가 실려 있으면 경고(내리지 않으면 60초마다 hc-fill-watch를 띄웠다 닫는다) — dry-run·실제 넘김·넘긴 뒤 status
func TestControlLaunchdWarn(t *testing.T) {
	ctlSetup(t)
	t.Setenv("FAKE_LAUNCHD", "1")
	if out := captured(t, func() { ctlStatus() }); strings.Contains(out, "launchctl") {
		t.Errorf("넘기기 전 status에 launchd 경고(제어 기계에서는 실려 있는 것이 맞다):\n%s", out)
	}
	for _, dry := range []bool{true, false} { // 차례대로 — 넘긴 뒤에는 dry-run이 「이미 넘겼다」로 끝난다
		if out := captured(t, func() { ctlHandoff("ctl1", dry) }); ctlLinesWith(out, "launchctl bootout gui/", "com.herdr-tools.hc-fill") != 1 {
			t.Errorf("dry=%v: launchd 경고가 하나여야:\n%s", dry, out)
		}
	}
	if out := captured(t, func() { ctlStatus() }); ctlLinesWith(out, "launchctl bootout gui/") != 1 {
		t.Errorf("넘긴 뒤 status에 launchd 경고가 없다:\n%s", out)
	}
	t.Setenv("FAKE_LAUNCHD", "")
	if out := captured(t, func() { ctlStatus() }); strings.Contains(out, "launchctl") {
		t.Errorf("내린 뒤에도 경고:\n%s", out)
	}
}
