package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/trustq"
	"herdr-tools/internal/upstream"
)

// ht-trust-dialog: 실물 점검이 아직 믿지 않은 새 임시 git 저장소의 하위 작업 트리에서도 세션을 한 번 띄워 첫 화면을 본다. 창에 키는
// 아무것도 보내지 않고, 점검이 만든 임시 저장소는 그 세션을 닫은 뒤 거둔다.
// ht-trust-probe-pass: Claude Code 2.1.335부터 새 저장소에서는 늘 「저장소 전체를 믿겠냐」 창이 떠 새 판마다 실패였다 — 도구가 알아보는
// 창(trustq.Repo — 무인 에이전트 감시와 같은 판정, 사람 할 일로 알린다)은 통과 「알려진 창」, 모르는 창만 실패

// 실측 화면(2026-12-03 리눅스 워커, Claude Code 2.1.335 — 경로만 가짜)
const trustRepoScr = " Accessing workspace:\n\n /tmp/p/wt\n\n Quick safety check: Is this a project you created or one you trust? (Like your own code)\n\n" +
	" This folder is part of the repository at:\n /tmp/p/repo\n Saying yes trusts that whole repository, including anything added there later, and its settings can run commands.\n\n" +
	" ❯ No, exit\n   Yes, I trust this folder and its repository\n\n Enter to confirm · Esc to cancel\n"

// trustFake: 가짜 git·hc-lane·hc. scr = 점검 세션 화면, st = 그 hc get status(빈 값이면 null). 부른 것은 c에
func trustFake(c *probeCalls, scr, st string) runner {
	return func(_ time.Duration, env []string, name string, args ...string) result {
		switch {
		case name == "git":
			c.add("git " + strings.Join(args, " "))
			return result{}
		case strings.HasSuffix(name, "hc-lane"):
			c.add("hc-lane " + strings.Join(args, " "))
			return result{}
		case name == "hc" && len(args) > 0 && args[0] == "run":
			c.add("hc " + strings.Join(args, " "))
			return result{out: `{"address":"t5","agent":"env","cwd":"/tmp/p/wt","name":"upstream-probe-trust","state":"live","turn":0}` + "\n"}
		case name == "hc" && len(args) > 0 && args[0] == "get":
			s := "null"
			if st != "" {
				s = `{"app":"claude-code","state":"` + st + `"}`
			}
			return result{out: `{"address":"t5","name":"upstream-probe-trust","state":"live","cwd":"/tmp/p/wt","pid":9,"created_ms":1,"status_ms":1,"status":` + s + `}`}
		case name == "hc" && len(args) > 0 && args[0] == "read":
			return result{out: scr}
		case name == "hc" && len(args) > 0 && (args[0] == "keys" || args[0] == "send"):
			c.add("KEYS " + strings.Join(args, " "))
			return result{}
		case name == "hc" && len(args) > 0 && args[0] == "kill":
			c.add("kill " + args[1])
			return result{}
		}
		return result{rc: 127}
	}
}

func TestProbeTrustRepoKnownPasses(t *testing.T) {
	probeQuick(t)
	var c probeCalls
	row, lines := probeTrust(trustFake(&c, trustRepoScr, "blocked"), []string{"agent", "{probe}"}, "2.1.335")
	if row.item != "폴더 믿음 창" || row.res != pOK || row.detail != "통과 — 알려진 창: 저장소 믿음(claude 2.1.335)" {
		t.Fatalf("도구가 알아보는 저장소 믿음 창이면 통과: %+v", row)
	}
	if probeVerdict([]pRow{{"세션 파일", pOK, ""}, row}) != "pass" {
		t.Fatal("판정 pass")
	}
	got := c.all()
	if strings.Contains(got, "KEYS") {
		t.Fatalf("믿음 창에 키를 보내지 않는다:\n%s", got)
	}
	// 새 임시 저장소 → 하위 작업 트리 → 그 작업 트리를 cwd로 hc run(hc-lane --read는 커밋에 든 폴더를 새 저장소 사본 — 뿌리 — 에서 띄워
	// 옛 꼴 질문만 보인다, ht-read-guard) → 그 주소만 닫기. hc-lane을 거치지 않으니 레인 기록도 끝 보고도 없다
	wt := ""
	for _, l := range strings.Split(got, "\n") {
		if p, ok := strings.CutPrefix(l, "git -C "); ok && strings.Contains(p, "worktree add -q --detach ") {
			wt = p[strings.LastIndex(p, " ")+1:]
		}
	}
	for _, w := range []string{"git init -q ", "commit -q --allow-empty", "worktree add -q --detach ",
		"hc run --bg --json --no-parent --no-notify --name upstream-probe-trust --cwd " + wt + " env agent ", "kill t5"} {
		if wt == "" || !strings.Contains(got, w) {
			t.Fatalf("%q 없음:\n%s", w, got)
		}
	}
	if strings.Contains(got, "hc-lane") {
		t.Fatalf("hc-lane(--read 사본·레인 기록)을 거치지 않는다:\n%s", got)
	}
	if strings.Contains(got, "{probe}") {
		t.Fatalf("{probe} 자리는 점검 지시로:\n%s", got)
	}
	// 거둠: 닫은 뒤 임시 저장소 폴더는 없다
	root := ""
	for _, l := range strings.Split(got, "\n") {
		if strings.HasPrefix(l, "git init -q ") {
			root = strings.TrimSuffix(strings.TrimPrefix(l, "git init -q "), "/repo")
		}
	}
	if _, err := os.Stat(root); root == "" || !os.IsNotExist(err) {
		t.Fatalf("임시 저장소를 거둬야: %q %v (%v)", root, err, lines)
	}
}

func TestProbeTrustNoDialogPasses(t *testing.T) {
	probeQuick(t)
	var c probeCalls
	row, _ := probeTrust(trustFake(&c, "> \n", "idle"), []string{"agent", "{probe}"}, "2.1.336")
	if row.res != pOK {
		t.Fatalf("믿음 창 없이 시작하면 통과: %+v", row)
	}
	// 옛 꼴 폴더 질문(hc-lane 띄운 직후 확인이 넘기는 것)도 통과 — 점검은 키를 보내지 않는다
	c = probeCalls{}
	old := "Accessing workspace:\n\n /x\n\n Is this a project you created or one you trust?\n\n ❯ No, exit\n   Yes, I trust this folder\n"
	row, _ = probeTrust(trustFake(&c, old, "blocked"), []string{"agent", "{probe}"}, "2.1.336")
	if row.res != pOK || strings.Contains(c.all(), "KEYS") {
		t.Fatalf("옛 꼴 질문은 통과·키 없음: %+v\n%s", row, c.all())
	}
	// 글자가 다른 믿음 창은 도구가 못 알아본다 — 실패
	c = probeCalls{}
	row, _ = probeTrust(trustFake(&c, "Accessing workspace:\n Do you trust the files?\n ❯ 1. Yes\n", "blocked"), []string{"agent", "{probe}"}, "2.1.336")
	if row.res != pBad {
		t.Fatalf("모르는 믿음 창은 실패: %+v", row)
	}
	// 상한 안에 첫 화면을 못 봄(status 없음·빈 화면) — 못 봄
	c = probeCalls{}
	row, _ = probeTrust(trustFake(&c, "", ""), []string{"agent", "{probe}"}, "")
	if row.res != pUnk || !strings.Contains(c.all(), "kill t5") {
		t.Fatalf("못 봄이어도 닫는다: %+v\n%s", row, c.all())
	}
}

// 임시 저장소를 못 만들면 띄우지 않고 못 봄
func TestProbeTrustGitFail(t *testing.T) {
	probeQuick(t)
	var c probeCalls
	f := trustFake(&c, trustRepoScr, "blocked")
	row, _ := probeTrust(func(d time.Duration, env []string, name string, args ...string) result {
		if name == "git" {
			return result{rc: 128}
		}
		return f(d, env, name, args...)
	}, []string{"agent", "{probe}"}, "2.1.335")
	if row.res != pUnk || strings.Contains(c.all(), "launch") {
		t.Fatalf("저장소를 못 만들면 못 봄·안 띄움: %+v\n%s", row, c.all())
	}
}

// ht-trust-probe-pass: 알려진 창으로 통과해도 운영 기록에 「이 판은 새 저장소에서 믿음 창을 띄움」 — 통과 소식(:up — 감시가 소식으로
// 읽는 열쇠) 한 줄에 붙어 같은 묶음에 한 번. 창 없이 통과한 묶음엔 없음
func TestProbeApplyKnownTrust(t *testing.T) {
	p := filepath.Join(t.TempDir(), "upstream.json")
	id := "claude-2.1.335_hc-0.1.22"
	known := []pRow{{"세션 파일", pOK, ""}, trustRow("폴더 믿음 창", trustq.Repo, "2.1.335")}
	var s sent
	probeApply("w1", p, nil, id, "pass", known, s.rep(true))
	probeApply("w1", p, nil, id, "pass", known, s.rep(true))
	want := "중간|hc-upstream:w1:" + id + ":up|실물 점검 통과(w1): " + id + " — 이 판의 터미널 닫기는 평소대로 — 이 판은 새 저장소에서 믿음 창을 띄움(저장소 믿음(claude 2.1.335) — "
	if len(s) != 1 || !strings.HasPrefix(s[0], want) || loadUp(t, p).Bundles[id].State != upstream.Trusted {
		t.Fatalf("알려진 창은 통과 소식 한 줄에 한 번: %v", s)
	}
	s = nil
	probeApply("w1", p, nil, "claude-2.1.336_hc-0.1.22", "pass", []pRow{trustRow("폴더 믿음 창", trustq.None, "2.1.336")}, s.rep(true))
	if len(s) != 1 || strings.Contains(s[0], "믿음 창을 띄움") {
		t.Fatalf("창 없으면 그 말 없음: %v", s)
	}
}
