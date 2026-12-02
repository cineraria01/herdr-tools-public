package hclane_test

// ht-lane-stop-first(2026-12-02 사용자 결정 「쓰는 쪽 먼저 멈추기」): 레인이 제출·주차 뒤 자기 세션 안에서 자기 폴더를 hc-lane clean으로
// 지우면, 지우는 동안·지운 뒤에도 그 세션과 자식(OMC 훅·CodeGraph serve --mcp)이 살아 그 자리에 쓴다 — (가) 12-01 lf-pose-sheet:
// 지우는 사이 훅이 .omc/에 써 반쯤 지워짐, (나) 12-02 lf-e2e10: 지운 뒤 CodeGraph가 빈 .codegraph를 다시 만들어 같은 이름 다시 띄움이
// 「워크트리 폴더가 이미 있다」로 거절. 레인 안(HC_TERMINAL_ID·HC_LANE이 그 가지) clean은 지우지 않고 0, 정리는 hc-sweep이 그 터미널을
// 닫아 쓰는 쪽이 끝난 뒤 바깥 clean으로 한다.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func init() { reg(31, "clean-selflane", cleanSelfLaneSec) }

// writer: 레인 세션의 쓰는 쪽 대역 — stop 파일이 생길 때까지 작업 폴더에 쓴다(script의 $1 = 작업 폴더). stop()은 끝남까지 기다린다
type writer struct {
	c    *exec.Cmd
	stop string
}

func (k *K) writer(dir, script string) *writer {
	k.t.Helper()
	w := &writer{stop: filepath.Join(k.T, "writer-stop-"+filepath.Base(dir))}
	w.c = exec.Command("sh", "-c", `while [ ! -e "$2" ]; do `+script+`; sleep 0.02; done`, "writer", dir, w.stop)
	w.c.Dir = dir // 세션·CodeGraph처럼 그 폴더를 cwd로 쥔다(clean holdGate가 lsof로 본다)
	if err := w.c.Start(); err != nil {
		k.t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // 적어도 한 번 쓴 뒤
	return w
}

func (w *writer) halt() {
	os.WriteFile(w.stop, nil, 0o644)
	w.c.Wait()
}

func cleanSelfLaneSec(k *K) {
	k.mk("tsl")
	k.seed(".gitignore", ".omc/\n.codegraph/\n")
	self := func(ln string) []string { return []string{"HC_TERMINAL_ID=t9sl", "HC_LANE=" + ln} }
	outer := func(br string) { k.run("clean", "--repo", k.R, "--branch", br) }

	// (가) lf-pose-sheet 꼴: 세션 훅이 .omc/에 쓰는 동안 레인이 자기 폴더에 clean
	k.land("sl-pose")
	w := k.writer(k.wt, `mkdir -p "$1/.omc/sessions" 2>/dev/null && echo s >"$1/.omc/sessions/s" 2>/dev/null`)
	k.runE(self("sl-pose"), "clean", "--repo", k.R, "--branch", "sl-pose")
	k.check("레인 안 clean(가): 쓰는 중인 자기 폴더를 지우지 않고 0·「deferred」·hc-sweep 안내", k.rc == 0 && k.kept("sl-pose") &&
		k.last(`"clean":"deferred"`) && strings.Contains(k.out, "정리는 hc-sweep이 이 터미널을 닫은 뒤에 한다") && k.regd("sl-pose"))
	w.halt() // hc-sweep이 터미널을 닫음 = 쓰는 쪽 끝남
	outer("sl-pose")
	time.Sleep(150 * time.Millisecond)
	k.check("(가) 쓰는 쪽이 끝난 뒤 바깥 clean → 폴더·가지·등록 없음, 되살아나지 않음", k.rc == 0 && k.last(`"clean":"done"`) && k.gone("sl-pose"))

	// (나) lf-e2e10 꼴: 정리 뒤에도 살아 있는 CodeGraph가 빈 .codegraph를 다시 만든다 — 옛 판은 레인 안 clean이 지우고 되살아난 폴더 때문에
	// 같은 이름 다시 띄움이 「워크트리 폴더가 이미 있다」(종료 11)로 거절됐다(감사 atpdt1b 낮음 3: 바깥 clean 없이 바로 다시 띄워 그 꼴을 그대로)
	k.land("sl-e2e")
	w = k.writer(k.wt, `mkdir -p "$1/.codegraph" 2>/dev/null`)
	k.runE(self("sl-e2e"), "clean", "--repo", k.R, "--branch", "sl-e2e")
	k.check("레인 안 clean(나): 지우지 않고 0", k.rc == 0 && k.kept("sl-e2e") && k.last(`"clean":"deferred"`))
	ops := filepath.Join(k.T, "ops-sl-e2e.tsv")
	k.runE([]string{"HERDR_TOOLS_OPLOG=" + ops}, "--name", "sl-e2e", "--repo", k.R, "--", "true") // 쓰는 쪽(cwd가 그 폴더)이 아직 산다 — clean holdGate가 lsof로 본다
	// 2026-12-03 ht-rm-mid-launch: 일시 넘김은 전용 종료 75(rcHeld — hc-fill이 「실패」가 아니라 「넘김」으로 적고 다음 기계로), 운영 기록의
	// 그 줄은 die가 아니라 refuse(띄우지 않음). 옛 판: 종료 1·die 1
	k.check("(나) 쓰는 쪽이 살아 있는 동안 같은 이름 다시 띄움 → 넘김(종료 75, 거절 11 아님)·폴더 그대로", k.rc == 75 &&
		strings.Contains(k.errf(), "다음 기계로 넘김") &&
		strings.Contains(k.errf(), "아직 쓰는 쪽이 있다") && strings.Contains(k.errf(), "pid "+strconv.Itoa(w.c.Process.Pid)) && k.kept("sl-e2e"))
	k.check("(나) 넘김의 운영 기록 줄은 refuse 75(die·warn 아님)", strings.Contains(read(ops), "\trefuse\t75\t") &&
		strings.Contains(read(ops), "다음 기계로 넘김") && !strings.Contains(read(ops), "\tdie\t"))
	// 그 띄우기가 다른 기계로 가도 이 폴더는 이 기계 hc-sweep의 「다음 바퀴」 정리로 넘어간다(감사 atpdw11 중간 1)
	k.check("(나) 쓰는 쪽에 막힌 띄우기 앞 정리는 그 기계 hc-sweep --later로 넘김(저장소·가지·폴더)", read(k.HCLOG+".later") == k.R+" sl-e2e "+k.wt+"\n" &&
		strings.Contains(k.errf(), "그 기계 hc-sweep이 다음 바퀴에 거둔다"))
	w.halt()
	k.run("--name", "sl-e2e", "--repo", k.R, "--", "true")
	time.Sleep(150 * time.Millisecond)
	k.check("(나) 쓰는 쪽이 끝난 뒤 같은 이름 다시 띄움이 거절 없이 뜸(앞 실행 폴더는 바깥 clean이 거둠)", k.rc == 0 &&
		!strings.Contains(k.errf(), "이미 있다") && strings.Contains(k.errf(), "띄우기 전에 hc-lane clean"))

	// 옛 지시문 호환: 안 들어간·표식 없는 커밋이면 지금처럼 멈춤(종료 1) — 지우지 않고, 「다 됐다」로 속이지 않는다
	k.mklane("sl-unl")
	k.runE(self("sl-unl"), "clean", "--repo", k.R, "--branch", "sl-unl")
	k.check("레인 안 clean: 착지·제출·주차 전 커밋은 지금처럼 멈춤(종료 1)·그대로", k.rc == 1 && k.kept("sl-unl") && k.last(`"clean":"stopped"`))

	// 폴더가 이미 없으면(등록·가지만 남음) 쓰는 쪽이 쓸 자리가 없다 — 지금처럼 그 자리에서 마저 정리
	k.land("sl-nodir")
	k.sh(k.R, `rm -rf "$1"`, k.wt)
	k.runE(self("sl-nodir"), "clean", "--repo", k.R, "--branch", "sl-nodir")
	k.check("레인 안 clean: 폴더가 없으면 등록·가지를 그 자리에서 정리", k.rc == 0 && k.gone("sl-nodir") && k.last(`"clean":"done"`))

	// 다른 레인의 가지(HC_LANE이 다름)·레인 밖 clean은 지금처럼 지운다
	k.land("sl-other")
	k.runE(self("sl-pose"), "clean", "--repo", k.R, "--branch", "sl-other")
	k.check("다른 레인의 가지 clean은 그대로 지움", k.rc == 0 && k.gone("sl-other"))

	// 바깥 clean의 「쓰는 쪽 0」 관문(holdGate — internal/holders, 실제 lsof): 쥔 프로세스가 있거나 모르면 지우지 않고 종료 75·「held」
	k.land("sl-hold")
	sl := exec.Command("sleep", "60")
	sl.Dir = k.wt + "/.omc/state"
	if err := sl.Start(); err != nil {
		k.t.Fatal(err)
	}
	outer("sl-hold")
	k.check("바깥 clean: 쥔 프로세스가 있으면 지우지 않고 종료 75·held·그 pid·명령 이름 알림", k.rc == 75 && k.last(`"clean":"held"`) && k.kept("sl-hold") &&
		strings.Contains(k.errf(), "pid "+strconv.Itoa(sl.Process.Pid)+" sleep "+k.wt+"/.omc/state"))
	// ht-stop-first-gaps: hc-sweep이 닫은 직후 첫 바깥 clean(HC_LANE_CLEAN_TRY=1)의 held는 정상 흐름 — 운영 기록에 warn 아닌 info, 두 번째부터 warn
	for _, c := range []struct{ try, kind, not string }{{"1", "\tinfo\t", "\twarn\t"}, {"2", "\twarn\t", "\tinfo\t"}} {
		ops := filepath.Join(k.T, "ops-held-"+c.try+".tsv")
		k.runE([]string{"HERDR_TOOLS_OPLOG=" + ops, "HC_LANE_CLEAN_TRY=" + c.try}, "clean", "--repo", k.R, "--branch", "sl-hold")
		b := read(ops)
		k.check("바깥 clean held "+c.try+"번째: 운영 기록 종류 "+strings.Trim(c.kind, "\t"), k.rc == 75 && k.kept("sl-hold") &&
			strings.Contains(b, c.kind) && !strings.Contains(b, c.not) && strings.Contains(b, "쥔 프로세스 1개: pid "+strconv.Itoa(sl.Process.Pid)+" sleep "))
	}
	sl.Process.Kill()
	sl.Wait()
	bad := filepath.Join(k.T, "bad-lsof")
	mkdirs(k.t, bad)
	if err := os.WriteFile(bad+"/lsof", []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		k.t.Fatal(err)
	}
	k.runE([]string{"PATH=" + bad + ":" + k.env["PATH"]}, "clean", "--repo", k.R, "--branch", "sl-hold")
	k.check("바깥 clean: 쥔 프로세스를 모르면(lsof 실패) 지우지 않고 종료 75", k.rc == 75 && k.kept("sl-hold") && strings.Contains(k.errf(), "확인하지 못했다"))
	// 감사 atpfgvk 낮음 2: lsof 실패는 정상 흐름이 아니다 — 닫은 직후 첫 clean(TRY=1)이어도 warn
	opsBad := filepath.Join(k.T, "ops-held-lsof.tsv")
	k.runE([]string{"PATH=" + bad + ":" + k.env["PATH"], "HERDR_TOOLS_OPLOG=" + opsBad, "HC_LANE_CLEAN_TRY=1"}, "clean", "--repo", k.R, "--branch", "sl-hold")
	k.check("바깥 clean: lsof 실패의 첫 held도 운영 기록 warn(info 아님)", k.rc == 75 && strings.Contains(read(opsBad), "\twarn\t") && !strings.Contains(read(opsBad), "\tinfo\t"))
	outer("sl-hold")
	k.check("바깥 clean: 쥔 것이 없어지면 지움", k.rc == 0 && k.gone("sl-hold"))

	// 지휘 덧붙임 2 합격 기준: 제출 뒤 hc-sweep 한 바퀴 안의 반송 — hc-fill endClose가 옛 실행 터미널을 닫아 폴더가 남고, 병합기가 큐 표식을
	// refs/merge-failed/<초>-<레인>으로 옮김 → 같은 이름 다시 띄움이 거절 없이 뜨고 반송 커밋은 원격에 그대로
	k.mklane("sl-bounce")
	bounced := k.git(k.wt, "rev-parse", "HEAD")
	k.sh(k.wt, `git push -q origin HEAD:refs/merge-failed/1795000000-sl-bounce && mkdir -p .codegraph`)
	k.run("--name", "sl-bounce", "--repo", k.R, "--", "true")
	k.check("반송 뒤 같은 이름 다시 띄움: 앞 폴더를 「보존됨(반송)」으로 거두고 거절 없이 뜸", k.rc == 0 && strings.Contains(k.errf(), "보존됨(반송)") &&
		!strings.Contains(k.errf(), "이미 있다"))
	k.check("반송 뒤 다시 띄움: 반송 커밋은 원격 refs/merge-failed에 그대로, 새 작업 트리는 기준에서", strings.HasPrefix(
		k.git(k.R, "ls-remote", "origin", "refs/merge-failed/1795000000-sl-bounce"), bounced) && k.git(k.wt, "rev-parse", "HEAD") != bounced)

	// 커밋을 잃는 길은 없다: 어느 표식도 안 쥔 커밋·남의 레인 반송 보관이면 거두지 않고 지금처럼 거절(종료 11), 커밋은 가지에 그대로
	for _, ln := range []string{"sl-lost", "sl-alien"} {
		k.mklane(ln)
		c := k.git(k.wt, "rev-parse", "HEAD")
		if ln == "sl-alien" {
			k.sh(k.wt, `git push -q origin HEAD:refs/merge-failed/1795000001-someone-else`)
		}
		k.run("--name", ln, "--repo", k.R, "--", "true")
		k.check("다시 띄움: "+ln+" — 보존 안 된 커밋이면 거두지 않고 거절(11), 커밋 그대로", k.rc == 11 && k.kept(ln) && k.git(k.R, "rev-parse", ln) == c)
	}

	// dry-run도 레인 안이면 미룸을 알린다(지울 계획을 찍지 않음)
	k.land("sl-dry")
	k.runE(self("sl-dry"), "clean", "--dry-run", "--repo", k.R, "--branch", "sl-dry")
	k.check("레인 안 clean --dry-run: 미룸, 그대로", k.rc == 0 && k.kept("sl-dry") && k.last(`"clean":"deferred"`))
}
