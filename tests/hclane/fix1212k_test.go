package hclane_test

// ht-audit-fix-1212 묶음 K(hc-lane 착지·gc·쌓아 띄움·이어 띄우기·싣기)의 회귀 시험 — 진짜 git, 가짜 hc.
// K1 직접 착지는 추적 안 된 새 파일이 있으면 멈춘다(검증은 작업 트리를 보는데 커밋에는 없다) · K2 gc도 지우기 직전 쥔 프로세스를 본다 ·
// K6 gc.keep_branches는 작업 폴더에 붙은 가지도 지킨다 · K7 쌓아 띄움의 완료 표식 조회 실패는 일시 실패(1)지 거절(11)이 아니다 ·
// K4 --revive는 지금 작업 트리보다 먼저 있던(같은 이름 앞 실행의) 대화를 잇지 않는다 · G1-3 --carry는 작업 트리에 이미 있는 파일을 덮지 않는다

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKLandUntracked(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("k1")
		k.seed(".gitignore", ".omc/")
		k.seed(".claude/herdr-verify.sh", `[ -f need.txt ]`)
		k.mklane("k1-a")
		write(t, k.wt+"/need.txt", "x\n")
		k.lndE([]string{"HC_LANE_MGON_WAITS=0"}, k.wt, "main")
		k.check("K1 직접 착지: 추적 안 된 새 파일이 있으면 검증·push 없이 멈춤(그 파일 이름을 보임)",
			k.rc == 1 && k.otop() != "k1-a" && strings.Contains(k.errf(), "need.txt") && strings.Contains(k.errf(), "추적 안 된"))
		k.sh(k.wt, `git add -- need.txt && git commit -qm need -- need.txt`)
		k.lndE([]string{"HC_LANE_MGON_WAITS=0"}, k.wt, "main")
		k.check("K1 직접 착지: 커밋한 뒤에는 착지", k.rc == 0 && k.otop() == "need")
	})
}

// 감사 1차 K1: --carry로 실은 .qa 자료(레인 산출물 아님, 바뀌지 않음)·검증 기록(.qa/<날짜>/herdr-verify-*)은 착지를 막지 않는다 —
// .qa를 무시하지 않는 저장소. 실은 파일을 레인이 고쳤으면 여전히 멈추고, 안내는 실은 자료를 커밋하지 말라고 한다
func TestKCarryLand(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("ka")
		k.seed(".gitignore", ".omc/")
		k.seed(".claude/herdr-verify.sh", "exit 0")
		tp := s25tar(k, map[string]string{".qa/d/data.txt": "chief-data\n"})
		k.run("--carry", tp, "--name", "ca-a", "--repo", k.R, "--", "true")
		k.wt = k.R + ".wt/ca-a"
		write(t, k.wt+"/.qa/20261212/herdr-verify-1/log", "앞 검증 기록\n")
		k.sh(k.wt, `echo x >x.txt && git add -- x.txt && git commit -qm lanework -- x.txt`)
		write(t, k.wt+"/.qa/d/data.txt", "레인이 고침\n")
		k.lndE([]string{"HC_LANE_MGON_WAITS=0"}, k.wt, "main")
		k.check("K1 실은 파일을 레인이 고쳤으면 멈춤·실은 자료는 커밋하지 말라는 안내", k.rc == 1 && k.otop() != "lanework" &&
			strings.Contains(k.errf(), ".qa/d/data.txt") && strings.Contains(k.errf(), "커밋하지 말"))
		write(t, k.wt+"/.qa/d/data.txt", "chief-data\n")
		k.lndE([]string{"HC_LANE_MGON_WAITS=0"}, k.wt, "main")
		k.check("K1 바뀌지 않은 실은 자료·검증 기록만 남은 작업 트리는 착지", k.rc == 0 && k.otop() == "lanework")
	})
}

// 감사 2차 K1: 빈칸·따옴표·한글이 든 이름(맥 스크린샷 「Screen Shot 1.png」 꼴)의 실은 자료·검증 기록도 착지를 막지 않는다 —
// porcelain v1은 그런 경로를 따옴표로 싸서 냈다(-z로 읽음). 빈칸 든 레인 새 파일은 여전히 막는다
func TestKCarrySpaceName(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("kz")
		k.seed(".gitignore", ".omc/")
		k.seed(".claude/herdr-verify.sh", "exit 0")
		tp := s25tar(k, map[string]string{".qa/d/Screen Shot 1.png": "img\n", ".qa/d/따옴\"표.txt": "q\n", ".qa/d/화면 기록.mov": "mov\n"})
		k.run("--carry", tp, "--name", "cz-a", "--repo", k.R, "--", "true")
		k.wt = k.R + ".wt/cz-a"
		write(t, k.wt+"/.qa/20261212/herdr-verify-1/a log", "기록\n")
		k.sh(k.wt, `echo x >x.txt && git add -- x.txt && git commit -qm lanework -- x.txt`)
		write(t, k.wt+"/새 파일 1.txt", "레인\n")
		k.lndE([]string{"HC_LANE_MGON_WAITS=0"}, k.wt, "main")
		k.check("K1 빈칸 든 레인 새 파일은 여전히 멈춤(이름 그대로 보임)", k.rc == 1 && strings.Contains(k.errf(), "새 파일 1.txt") && !strings.Contains(k.errf(), "Screen Shot"))
		os.Remove(k.wt + "/새 파일 1.txt")
		k.lndE([]string{"HC_LANE_MGON_WAITS=0"}, k.wt, "main")
		k.check("K1 빈칸·따옴표·한글 이름의 실은 자료·검증 기록만 남으면 착지", k.rc == 0 && k.otop() == "lanework")
	})
}

// 감사 2차 K2: gc는 지우기 직전 터미널 재확인을 CodeGraph 데몬 끄기보다 먼저 한다(clean과 같은 차례) — 판정 사이 그 폴더에 붙은 터미널이
// 있으면 남기고 그 터미널이 쓰는 데몬을 끄지 않는다. --on box: 첫 터미널 목록은 비고, 작업 트리 git status 뒤 목록에는 그 폴더를 쓰는 터미널
func TestKGcTermFirst(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("kt")
		k.seed(".gitignore", ".omc/")
		k.land("kt-a")
		wt := k.wt
		fb := k.T + "/wrap"
		flag, qlog := k.T+"/status-seen", k.T+"/quiesce.log"
		busy := `{"machines":[{"name":"box","state":"connected"}],"terminals":[{"address":"box/t9","agent":"claude-code","cwd":"` + wt + `","state":"live"}]}`
		write(t, fb+"/hc", "#!/bin/sh\ncase \" $* \" in *\" status \"*--untracked-files=all*) : >\""+flag+"\" ;; esac\n"+
			"if [ \"$1\" = ls ] && [ -e \""+flag+"\" ]; then export HC_FAKE_LS='"+busy+"'; fi\nexec \""+k.T+"/bin/hc\" \"$@\"\n")
		write(t, fb+"/hc-sweep", "#!/bin/sh\nif [ \"$1\" = --quiesce-cg ]; then printf '%s\\n' \"$2\" >>\""+qlog+"\"; exit 0; fi\nexec \""+k.T+"/bin/hc-sweep\" \"$@\"\n")
		for _, f := range []string{"/hc", "/hc-sweep"} {
			if err := os.Chmod(fb+f, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		k.runE([]string{"PATH=" + fb + ":" + k.env["PATH"]}, "gc", "--on", "box", "--repo", k.R, "--min-age", "0")
		k.check("K2 gc: 판정 사이 붙은 터미널이 있으면 남기고 그 폴더의 CodeGraph 데몬은 끄지 않음", k.rc == 0 && isDir(wt) &&
			s19lineHas(k, "남김 "+wt, "지우기 직전 살아 있는 터미널") && !exists(qlog))
	})
}

// 감사 1차 K2: gc가 쥔 프로세스를 확인하지 못하면(lsof 실패) 지우지 않고 남김·종료 1
func TestKGcLsofFail(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("kl")
		k.seed(".gitignore", ".omc/")
		k.land("kl-a")
		fb := k.T + "/fakelsof"
		write(t, fb+"/lsof", "#!/bin/sh\necho 시험-lsof-실패 >&2\nexit 1\n")
		if err := os.Chmod(fb+"/lsof", 0o755); err != nil {
			t.Fatal(err)
		}
		k.runE([]string{"PATH=" + fb + ":" + k.env["PATH"]}, "gc", "--repo", k.R, "--min-age", "0")
		k.check("K2 lsof 실패면 남김(확인하지 못함)·종료 1", k.rc == 1 && isDir(k.R+".wt/kl-a") && k.regd("kl-a") &&
			s19lineHas(k, "남김 "+k.R+".wt/kl-a", "쥔 프로세스를 확인하지 못함"))
	})
}

func TestKGcHeld(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("k2")
		k.seed(".gitignore", ".omc/")
		k.land("k2-a")
		wt := k.wt
		c := exec.Command("sleep", "60")
		c.Dir = wt
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		done := false
		stop := func() {
			if !done {
				c.Process.Kill()
				c.Wait()
				done = true
			}
		}
		defer stop()
		k.run("gc", "--repo", k.R, "--min-age", "0")
		k.check("K2 gc: 그 폴더를 cwd로 쥔 프로세스가 있으면 지우지 않고 남김(쥔 프로세스, 오류 아님)",
			k.rc == 0 && isDir(wt) && k.regd("k2-a") && s19lineHas(k, "남김 "+wt, "쥔 프로세스"))
		stop()
		k.run("gc", "--repo", k.R, "--min-age", "0")
		k.check("K2 gc: 쥔 프로세스가 끝나면 지움", k.rc == 0 && k.gone("k2-a"))
	})
}

func TestKGcKeepAttached(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("k6")
		k.seed(".gitignore", ".omc/")
		k.conf("gc.keep_branches keep-*")
		k.land("keep-a")
		k.land("drop-a")
		k.run("gc", "--repo", k.R, "--min-age", "0")
		k.check("K6 gc: 남길 목록 가지에 붙은 작업 폴더는 지워도 가지는 남김",
			k.rc == 0 && !exists(k.R+".wt/keep-a") && s19gbr(k, "keep-a") && s19lineHas(k, "남김 가지 keep-a", "gc.keep_branches"))
		k.check("K6 gc: 목록 밖 가지는 그대로 지움", k.gone("drop-a"))
	})
}

func TestKStackDoneLsFail(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("k7")
		o := k.D + "/origin.git"
		main := k.git(o, "rev-parse", "main")
		k.git(o, "update-ref", "refs/heads/lane/sd-a", main) // 앞 레인의 옛 제출(완료 커밋 C가 아님)
		cTree := k.git(o, "rev-parse", "main^{tree}")
		c := k.git(o, "commit-tree", cTree, "-p", main, "-m", "sd-a: 완료")
		k.git(o, "update-ref", "refs/herdr/stack-done/sd-a", c)
		real, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		fb := filepath.Join(k.T, "fakegit")
		write(t, fb+"/git", "#!/bin/sh\ncase \" $* \" in *\" ls-remote \"*refs/herdr/stack-done/*) echo 'fatal: 시험 망 끊김' >&2; exit 128 ;; esac\nexec '"+real+"' \"$@\"\n")
		if err := os.Chmod(fb+"/git", 0o755); err != nil {
			t.Fatal(err)
		}
		stk := "HC_LANE_STACK=sd-a@" + c
		k.runE([]string{stk, "PATH=" + fb + ":" + k.env["PATH"]}, "--name", "sd-b", "--repo", k.R, "--", "true")
		k.check("K7 쌓아 띄움: 완료 표식 조회(ls-remote) 실패는 일시 실패(종료 1) — 거절(11, 대기열이 멈춤)이 아님, 아무것도 안 만듦",
			k.rc == 1 && !exists(k.R+".wt/sd-b") && strings.Contains(k.errf(), "읽지 못했다"))
		k.runE([]string{stk}, "--name", "sd-b", "--repo", k.R, "--", "true")
		k.check("K7 쌓아 띄움: 조회가 되면 완료 표식 위에서 뜸", k.rc == 0 && k.git(k.R+".wt/sd-b", "rev-parse", "HEAD") == c)
	})
}

func TestKReviveOldSession(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("k4")
		bf := k.T + "/rv.md"
		write(t, bf, "# 시험 지시문\n")
		run := func(args ...string) {
			k.runE(nil, append(append([]string{"--brief", bf}, args...), "--", "claude", "{brief} 를 읽고 진행하라")...)
		}
		run("--name", "rv-a", "--repo", k.R)
		wt := k.R + ".wt/rv-a"
		k.check("준비: 띄움", k.rc == 0 && isDir(wt))
		pd := k.T + "/.claude/projects/" + s27proj(wt) + "/"
		user := func(c string) string { return `{"type":"user","message":{"role":"user","content":"` + c + `"}}` + "\n" }
		write(t, pd+"old-1.jsonl", user(k.T+"/rv-run.md 지시문을 읽고 진행하라."))
		old := time.Now().Add(-time.Hour) // 같은 이름 앞 실행(지금 작업 트리를 만들기 전)의 대화
		if err := os.Chtimes(pd+"old-1.jsonl", old, old); err != nil {
			t.Fatal(err)
		}
		os.Remove(k.HCLOG)
		run("--revive", "--name", "rv-a", "--repo", k.R)
		k.check("K4 --revive: 지금 작업 트리보다 먼저 있던 대화(같은 이름 앞 실행)는 잇지 않음", k.rc == 0 && !strings.Contains(read(k.HCLOG), "HC_LANE_CONTINUE"))
		write(t, pd+"new-1.jsonl", user(k.T+"/rv-run.md 지시문을 읽고 진행하라. 너는 worker다."))
		nt := time.Now().Add(time.Minute)
		if err := os.Chtimes(pd+"new-1.jsonl", nt, nt); err != nil {
			t.Fatal(err)
		}
		os.Remove(k.HCLOG)
		run("--revive", "--name", "rv-a", "--repo", k.R)
		k.check("K4 --revive: 지금 작업 트리의 대화는 이음", k.rc == 0 && k.has("HC_LANE_CONTINUE="+"--resume="+"new-1"))
	})
}

func TestKCarryKeepsCommitted(t *testing.T) {
	withK(t, func(k *K) {
		k.mk("kc")
		k.seed(".qa/keep.txt", "committed")
		tp := s25tar(k, map[string]string{".qa/keep.txt": "carried\n", ".qa/new.txt": "new\n"})
		for _, on := range []string{"", "box"} {
			name, args := "c-l", []string{}
			if on != "" {
				name, args = "c-r", []string{"--on", on}
			}
			args = append(args, "--carry", tp, "--name", name, "--repo", k.R, "--", "true")
			k.run(args...)
			wt := k.R + ".wt/" + name
			k.check("G1-3 --carry "+on+": 저장소가 커밋한 같은 경로 파일은 덮지 않고 새 파일만 풂(추적 파일 변경 없음)",
				k.rc == 0 && read(wt+"/.qa/keep.txt") == "committed\n" && read(wt+"/.qa/new.txt") == "new\n" &&
					k.git(wt, "status", "--porcelain", "--untracked-files=no") == "" && strings.Contains(k.errf(), ".qa/keep.txt"))
			gd := k.git(wt, "rev-parse", "--absolute-git-dir")
			k.check("G1-3 --carry "+on+": 실은 파일 목록에 풀지 않은 파일은 없음", strings.Contains(read(gd+"/hc-carry"), ".qa/new.txt") && !strings.Contains(read(gd+"/hc-carry"), "keep.txt"))
		}
	})
}
