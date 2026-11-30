package hclane_test

// 레인 작업 트리 코드 색인(CodeGraph, 2026-11-30 ht-codegraph-lane, 문서 docs/hc-lane/launch.md 「코드 색인 복제」): PATH 앞의 가짜 codegraph·cp·uname으로
// (가) 메인 폴더를 실제로 앞당긴 뒤 codegraph sync <메인 폴더>, (나) 작업 트리를 만든 직후 메인 폴더 .codegraph 복제 + codegraph sync <작업 트리>를
// 정확한 인자로 한 번씩 부르는지, 없으면 안 부르는지, 실패·시간 넘김이면 작업 트리 .codegraph를 지우고 레인은 띄우는지, init은 한 번도 안 부르는지 본다.

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func init() { reg(132, "codegraph", codegraphSec) }

// 가짜 codegraph: 「인자|T=텔레메트리|D=DO_NOT_TRACK」을 $CGLOG에. CG_FAIL_WT면 작업 트리(.wt/) sync만 종료 7, CG_SLEEP이면 그만큼 잔다
// (장면마다 지우지 않는 누적 기록 $CGALL에도 — init 단언용)
const fakeCodegraph = `#!/bin/sh
printf '%s|T=%s|D=%s\n' "$*" "${CODEGRAPH_TELEMETRY-}" "${DO_NOT_TRACK-}" >>"$CGLOG"
printf '%s\n' "$*" >>"$CGALL"
[ -z "${CG_SLEEP-}" ] || sleep "$CG_SLEEP"
case "$*" in *.wt/*) [ -z "${CG_FAIL_WT-}" ] || { echo "fake sync boom" >&2; exit 7; } ;; esac
exit 0
`

// 가짜 cp: 인자를 $CPLOG에 적고 -c·--reflink=auto를 뺀 나머지로 진짜 cp(맥 -c·리눅스 --reflink는 서로 모름)
const fakeCp = `#!/bin/sh
printf '%s\n' "$*" >>"$CPLOG"
n=$#; i=0
while [ $i -lt $n ]; do a=$1; shift; i=$((i+1)); case $a in -c|--reflink=auto) ;; *) set -- "$@" "$a" ;; esac; done
exec /bin/cp "$@"
`

// 가짜 uname: -s만 $FAKE_UNAME(없으면 Linux), 그 밖은 진짜
const fakeUname = `#!/bin/sh
if [ "$*" = -s ]; then echo "${FAKE_UNAME:-Linux}"; exit 0; fi
exec /usr/bin/env -i PATH=/usr/bin:/bin uname "$@"
`

func codegraphSec(k *K) {
	bin := filepath.Join(k.T, "bin")
	cglog, cplog := filepath.Join(k.T, "cg.log"), filepath.Join(k.T, "cp.log")
	for n, s := range map[string]string{"codegraph": fakeCodegraph, "cp": fakeCp, "uname": fakeUname} {
		if err := os.WriteFile(filepath.Join(bin, n), []byte(s), 0o755); err != nil {
			k.t.Fatal(err)
		}
	}
	cgall := filepath.Join(k.T, "cg-all.log")
	k.set("CGLOG="+cglog, "CPLOG="+cplog, "CGALL="+cgall, "HC_TERMINAL_ID=t1zz") // hc 터미널 안 로컬(코어 문맥은 아래 따로)
	cg := func() []string { return lines(read(cglog)) }
	cps := func() []string { return lines(read(cplog)) }
	tel := "|T=0|D=1"
	// cpw: 그 작업 트리로 베낀 cp 줄(항목마다 — codegraph.db·codegraph.db-wal만)
	cpw := func(flag, w string) string {
		return flag + " -R " + k.R + "/.codegraph/codegraph.db " + w + "/.codegraph/\n" + flag + " -R " + k.R + "/.codegraph/codegraph.db-wal " + w + "/.codegraph/"
	}

	// 메인 폴더 색인(CodeGraph 기본 .gitignore 그대로 — 그 파일 자체는 무시되지 않는다)과, 메인 데몬이 살아 있을 때의 실행 중 파일
	k.mk("cg1")
	write(k.t, k.R+"/.codegraph/codegraph.db", "db1\n")
	write(k.t, k.R+"/.codegraph/codegraph.db-wal", "wal1\n")
	write(k.t, k.R+"/.codegraph/.gitignore", "# CodeGraph data files — local to each machine, not for committing.\n*\n!.gitignore\n")
	for _, f := range []string{"codegraph.db-shm", "daemon.pid", "daemon.log", "writer.pid", "rebuild.pid", "codegraph.lock", "x.tmp"} {
		write(k.t, k.R+"/.codegraph/"+f, "run\n")
	}
	sock := unixSock(k, k.R+"/.codegraph/daemon.sock") // 소켓 노드(못 만들면 빈 값 — 그 단언만 건너뜀)

	// 1. 앞당김이 일어나는 첫 띄우기: (가) 메인 폴더 sync → (나) 복제 + 작업 트리 sync
	k.run("--name", "cg-a", "--repo", k.R, "--", "true")
	wa := k.R + ".wt/cg-a"
	k.check("색인: 레인은 뜬다(종료 0·hc run)", k.rc == 0 && k.has("run"))
	k.check("색인 (가)·(나): codegraph는 sync <메인 폴더>·sync <작업 트리> 차례로 한 번씩(텔레메트리 끔)",
		strings.Join(cg(), "\n") == "sync "+k.R+tel+"\nsync "+wa+tel)
	k.check("색인 (나) 리눅스: 항목마다 cp --reflink=auto -R <메인>/.codegraph/<항목> <작업 트리>/.codegraph/ — db·-wal만",
		strings.Join(cps(), "\n") == cpw("--reflink=auto", wa))
	k.check("색인 (나): 작업 트리에 메인 폴더 색인 사본(db·-wal)", read(wa+"/.codegraph/codegraph.db") == "db1\n" && read(wa+"/.codegraph/codegraph.db-wal") == "wal1\n")
	k.check("색인 (나): 실행 중 파일·-shm·소켓은 베끼지 않음(감사 atpbdfe-uwjiah 중간 1) — 사본은 db·-wal·.gitignore뿐",
		strings.Join(dirNames(wa+"/.codegraph"), " ") == ".gitignore codegraph.db codegraph.db-wal")
	if sock == "" {
		k.t.Log("소켓 노드를 못 만들어 소켓 갈래는 파일 이름으로만 봄")
	}
	k.check("색인 잠금: 공용 git 폴더 hc-lane-codegraph.lock을 썼고 끝나면 풂(바로 잡힘)",
		exists(k.R+"/.git/hc-lane-codegraph.lock") && unlocked(k.R+"/.git/hc-lane-codegraph.lock"))
	k.check("색인 (나): 사본 .gitignore는 「*」 한 줄(local-only — .codegraph 전체가 무시돼 git status·clean에 안 걸림)",
		read(wa+"/.codegraph/.gitignore") == "*\n" && k.git(wa, "status", "--porcelain", "--untracked-files=all") == "")
	k.check("색인: 메인 폴더 .gitignore는 손대지 않음", strings.Contains(read(k.R+"/.codegraph/.gitignore"), "!.gitignore"))
	k.check("색인: 결과 한 줄(표준 출력)", strings.Contains(k.out, "코드 색인"))

	// 2. 두 번째 띄우기 — 메인 폴더가 이미 최신(앞당김 없음)이면 (가)는 안 부른다
	os.Remove(cglog)
	os.Remove(cplog)
	k.run("--name", "cg-b", "--repo", k.R, "--", "true")
	wb := k.R + ".wt/cg-b"
	k.check("색인 (가): 메인 폴더가 최신이면 메인 sync 없음 — 작업 트리 sync 한 번만", k.rc == 0 && strings.Join(cg(), "\n") == "sync "+wb+tel)

	// 2.5 사본이 든 작업 트리도 hc-lane clean이 멈추지 않고 지운다(.codegraph 전체가 무시됨)
	k.run("clean", "--repo", k.R, "--branch", "cg-b")
	k.check("색인 사본 든 작업 트리: clean이 지움(멈추지 않음)", k.rc == 0 && k.last(`"clean":"done"`) && !exists(wb))

	// 3. 맥 갈래: cp -c -R(APFS 복제)
	os.Remove(cplog)
	k.runE([]string{"FAKE_UNAME=Darwin"}, "--name", "cg-c", "--repo", k.R, "--", "true")
	wc := k.R + ".wt/cg-c"
	k.check("색인 (나) 맥: 항목마다 cp -c -R <메인>/.codegraph/<항목> <작업 트리>/.codegraph/", k.rc == 0 && strings.Join(cps(), "\n") == cpw("-c", wc))

	// 4. 작업 트리 sync 실패: 사본을 지우고 한 줄 경고, 레인은 띄운다
	os.Remove(k.HCLOG)
	k.runE([]string{"CG_FAIL_WT=1"}, "--name", "cg-d", "--repo", k.R, "--", "true")
	wd := k.R + ".wt/cg-d"
	k.check("색인 sync 실패: 레인은 뜬다", k.rc == 0 && k.has("run") && isDir(wd))
	k.check("색인 sync 실패: 작업 트리 .codegraph를 지움", !exists(wd+"/.codegraph"))
	k.check("색인 sync 실패: 한 줄 경고(까닭 포함)", strings.Count(k.errf(), "코드 색인") == 1 && strings.Contains(k.errf(), "fake sync boom"))

	// 5. 시간 넘김: 상한(HC_LANE_CODEGRAPH_SEC)을 넘기면 멈추고 지우고 경고, 레인은 띄운다
	os.Remove(k.HCLOG)
	k.runE([]string{"CG_SLEEP=5", "HC_LANE_CODEGRAPH_SEC=1"}, "--name", "cg-t", "--repo", k.R, "--", "true")
	wt := k.R + ".wt/cg-t"
	k.check("색인 시간 넘김: 레인은 뜬다·사본 지움·「시간 넘김」 경고",
		k.rc == 0 && k.has("run") && !exists(wt+"/.codegraph") && strings.Contains(k.errf(), "시간 넘김"))

	// 5.5 잠금(감사 atpbdfe-uwjiah 중간 2·atpbeva-f62xsc 중간 1 — 파일 잠금, 맥 lockf·리눅스 flock): 다른 주인(이 시험 프로세스가
	// flock을 쥠)이 쥐고 있으면 베끼지 않고 상한의 절반만 기다려 「색인 잠금」 경고 — 레인은 뜬다
	lk := k.R + "/.git/hc-lane-codegraph.lock"
	hold, err := os.OpenFile(lk, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		k.t.Fatal(err)
	}
	if err := syscall.Flock(int(hold.Fd()), syscall.LOCK_EX); err != nil {
		k.t.Fatal(err)
	}
	os.Remove(cplog)
	k.runE([]string{"HC_LANE_CODEGRAPH_SEC=4"}, "--name", "cg-l", "--repo", k.R, "--", "true")
	k.check("색인 잠금 다른 주인: 베끼지 않음·「색인 잠금」 경고(시간 넘김 아님)·레인은 뜸",
		k.rc == 0 && k.has("run") && len(cps()) == 0 && !exists(k.R+".wt/cg-l/.codegraph") && strings.Contains(k.errf(), "색인 잠금") &&
			!strings.Contains(k.errf(), "시간 넘김"))
	// 주인이 놓으면(끝나거나 KILL·재부팅으로 죽으면 커널이 푼다 — pid 넘겨받기 없음) 다음 띄우기가 잡는다
	hold.Close()
	os.Remove(cplog)
	k.run("--name", "cg-m", "--repo", k.R, "--", "true")
	k.check("색인 잠금 주인이 놓은 뒤: 잡아 복제하고 끝나면 풂", k.rc == 0 && strings.Join(cps(), "\n") == cpw("--reflink=auto", k.R+".wt/cg-m") && unlocked(lk))

	// 6. --read 레인: 작업 트리가 없으니 (나) 없음
	os.Remove(cglog)
	os.Remove(cplog)
	k.run("--read", "--name", "cg-r", "--repo", k.R, "--", "true")
	k.check("색인 --read: 복제·작업 트리 sync 없음", k.rc == 0 && len(cps()) == 0 && !strings.Contains(read(cglog), ".wt/"))

	// 7. 코어 문맥(hc 터미널 밖 — launchd hc-fill): hc exec --timeout <상한>으로 그 기계 셸 환경에서
	os.Remove(cglog)
	os.Remove(k.HCLOG + ".exec")
	k.unset("HC_TERMINAL_ID")
	k.run("--name", "cg-k", "--repo", k.R, "--", "true")
	k.set("HC_TERMINAL_ID=t1zz")
	ex := read(k.HCLOG + ".exec")
	k.check("색인 코어 문맥: hc exec --timeout 60 으로, 작업 트리 sync 한 번",
		k.rc == 0 && strings.Contains(ex, "--timeout\n60\n") && strings.Contains(ex, "codegraph sync") &&
			strings.Join(cg(), "\n") == "sync "+k.R+".wt/cg-k"+tel)

	// 8. --dry-run: 단계 한 줄, 아무것도 안 부름
	os.Remove(cglog)
	k.run("--dry-run", "--name", "cg-y", "--repo", k.R, "--", "true")
	k.check("색인 --dry-run: 단계 줄만", k.rc == 0 && strings.Contains(k.out, "codegraph sync") && len(cg()) == 0)

	// 9. 메인 폴더에 .codegraph가 없으면 아무것도 안 부름(끄는 법)
	os.Remove(cglog)
	os.Remove(cplog)
	k.mk("cg2")
	k.run("--name", "cg-n", "--repo", k.R, "--", "true")
	k.check("색인 없음: codegraph·cp 안 부름, 사본 없음, 경고 없음",
		k.rc == 0 && len(cg()) == 0 && len(cps()) == 0 && !exists(k.R+".wt/cg-n/.codegraph") && !strings.Contains(k.errf(), "코드 색인"))
	// 코어 문맥(hc 터미널 밖)이어도 색인이 없으면 hc exec를 부르지 않는다(「--on 없으면 hc exec 안 씀」 계약 — s01-07)
	os.Remove(k.HCLOG + ".exec")
	k.unset("HC_TERMINAL_ID")
	k.run("--name", "cg-nk", "--repo", k.R, "--", "true")
	k.set("HC_TERMINAL_ID=t1zz")
	k.check("색인 없음·코어 문맥: hc exec 안 씀", k.rc == 0 && !exists(k.HCLOG+".exec"))

	// 10. codegraph 명령이 없으면 아무것도 안 부름(이 기계 PATH에 진짜 codegraph가 있으면 그 갈래는 볼 수 없다)
	k.mk("cg3")
	write(k.t, k.R+"/.codegraph/codegraph.db", "db3\n")
	os.Remove(filepath.Join(bin, "codegraph"))
	os.Remove(cplog)
	if _, err := exec.LookPath("codegraph"); err != nil {
		k.run("--name", "cg-x", "--repo", k.R, "--", "true")
		k.check("색인 명령 없음: 복제 안 함, 사본 없음, 경고 없음",
			k.rc == 0 && len(cps()) == 0 && !exists(k.R+".wt/cg-x/.codegraph") && !strings.Contains(k.errf(), "코드 색인"))
	} else {
		k.t.Log("이 기계 PATH에 진짜 codegraph가 있어 「명령 없음」 갈래는 건너뜀")
	}

	// init은 어느 장면에서도 부르지 않는다(장면마다 지우지 않은 누적 기록으로 — 감사 atpbdfe-uwjiah 낮음 2)
	all := read(cgall)
	k.check("색인: codegraph init은 한 번도 안 부름(누적 기록에 sync 여럿, init 0)",
		strings.Count(all, "sync ") >= 8 && !grep(all, `(^|\s)init(\s|$)`) && !strings.Contains(cgScriptText(k), "codegraph init"))
}

// cgScriptText: 코어 문맥 장면이 hc exec로 넘긴 기록(셸 조각 원문 — init이 없어야 한다)
func cgScriptText(k *K) string { return read(k.HCLOG + ".exec") }

// unlocked: 잠금 파일 p를 아무도 안 쥐었나(기다리지 않고 바로 잡히면 참 — 잡은 것은 바로 놓는다)
func unlocked(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
}

// dirNames: 폴더 안 이름들(정렬)
func dirNames(d string) []string {
	es, err := os.ReadDir(d)
	if err != nil {
		return nil
	}
	var n []string
	for _, e := range es {
		n = append(n, e.Name())
	}
	return n
}

// unixSock: p에 유닉스 소켓 노드를 둔다 — 짧은 임시 경로에서 만들고(경로 길이 상한 104·108바이트) 같은 파일 시스템이면 옮긴다.
// 못 하면 빈 값과 보통 파일(이름 갈래만 시험)
func unixSock(k *K, p string) string {
	d, err := os.MkdirTemp("", "s")
	if err == nil {
		defer os.RemoveAll(d)
		if l, err := net.Listen("unix", d+"/s"); err == nil {
			l.(*net.UnixListener).SetUnlinkOnClose(false)
			l.Close()
			if os.Rename(d+"/s", p) == nil {
				return p
			}
		}
	}
	write(k.t, p, "sock\n")
	return ""
}

// lines: 줄 목록(빈 글은 빈 목록)
func lines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
