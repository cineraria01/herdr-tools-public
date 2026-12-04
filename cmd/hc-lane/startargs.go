package main

// 띄우기·clean·gc 인자 읽기·저장소 정하기(hc-lane-go-start, land·guard·lease·fetch는 args.go) — 셸 판 bin/hc-lane의 while 줄·검사·저장소 블록과 같은 순서·같은 글

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

var (
	gcSecs      int64
	gcMins      int64
	nameCharsOK = func(s string) bool {
		for _, c := range s {
			if !(c == '_' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z') {
				return false
			}
		}
		return true
	}
)

func valS(args []string) string {
	if len(args) < 2 {
		dieArg("%s 값이 없다", args[0])
	}
	return args[1]
}

// startKnown: 띄우기·clean·gc·fetch가 받는 인자(모르는 인자 권함용)
var startKnown = []string{"--on", "--branch", "--name", "--repo", "--brief", "--agent", "--carry", "--start-wait", "--min-age", "--verdict", "--read", "--direct",
	"--resume", "--revive", "--continue-from", "--dry-run", "--print-steps", "--integ", "--remote-branches", "--archive"}

// parseStart: 옵션을 전역에 읽고, 남은 것(-- 뒤 실행 명령, fetch의 참조)을 돌려준다
func parseStart(cmd string, args []string) []string {
	die := dieArg // 여기의 멈춤은 모두 인자 오류(운영 기록 usage — argerr.go)
	cmdName = cmd
	for len(args) > 0 {
		a := args[0]
		switch a {
		case "--on":
			on = valS(args)
			args = args[2:]
			continue
		case "--branch":
			branch = valS(args)
			args = args[2:]
			continue
		case "--name":
			name = valS(args)
			args = args[2:]
			continue
		case "--repo":
			repo = valS(args)
			args = args[2:]
			continue
		case "--brief":
			brief = valS(args)
			args = args[2:]
			continue
		case "--agent":
			v := valS(args)
			if cmd != "launch" {
				die("--agent는 레인 띄우기에서만 쓴다")
			}
			if !okAgentName(v) {
				die("--agent 프로필 이름(a-z 0-9 _): %s", v)
			}
			agentProf = v
			args = args[2:]
			continue
		case "--continue-from":
			contFrom = valS(args)
			args = args[2:]
			continue
		case "--carry":
			carry = valS(args)
			args = args[2:]
			continue
		case "--start-wait":
			swarg = valS(args)
			args = args[2:]
			continue
		case "--min-age":
			minage = valS(args)
			args = args[2:]
			continue
		case "--verdict":
			v := valS(args)
			if cmd != "land" {
				die("--verdict는 land에서만 쓴다")
			}
			if v == "" || strings.Trim(v, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-") != "" {
				die("--verdict 판정 ID 글자: %s", v)
			}
			_ = v // --verdict는 land 몫(이 판은 검사만)
			args = args[2:]
			continue
		case "--read":
			read = true
		case "--direct":
			direct = true
		case "--resume":
			resume = true
		case "--revive":
			revive = true
		case "--dry-run":
			dry = true
		case "--print-steps":
			steps = true
		case "--integ":
			integ = "refs/integ/"
		case "--remote-branches":
			rbFlag = true
		case "--archive":
			archive = true
		case "-h", "--help":
			usage()
		case "--":
			return args[1:]
		default:
			if strings.HasPrefix(a, "--integ=") {
				integ = strings.TrimPrefix(a, "--integ=")
				if integ == "" {
					die("--integ= 뒤에 접두가 없다")
				}
			} else if strings.HasPrefix(a, "-") {
				unknownArg(a, "", startKnown...)
			} else {
				if cmd == "fetch" {
					return args
				}
				dieArg("알 수 없는 인자: %s (실행 명령 앞에는 -- 를 둔다)", a)
			}
		}
		args = args[1:]
	}
	return nil
}

// checkArgs: 셸 판의 인자 검사(띄우기·clean·gc 몫)
func checkArgs(cmd string, rest []string) {
	die := dieArg // 여기의 멈춤은 모두 인자 오류(운영 기록 usage — argerr.go)
	launch := cmd == "launch"
	if !launch && brief+swarg != "" {
		die("--brief·--start-wait는 레인을 띄울 때만 쓴다")
	}
	if !launch && direct {
		die("--direct는 레인을 띄울 때만 쓴다")
	}
	if !(launch && !read) && resume {
		die("--resume은 쓰기 레인을 띄울 때만 쓴다")
	}
	if !(launch && !read) && carry != "" {
		die("--carry는 쓰기 레인을 띄울 때만 쓴다(작업 트리에 푼다)")
	}
	if revive && (!launch || read || resume || carry != "") {
		die("--revive는 있는 작업 트리에 쓰기 레인을 이어 띄울 때만 쓴다(--read·--resume·--carry와 함께 쓰지 않는다)")
	}
	if contFrom != "" && (!revive || brief != "") {
		die("--continue-from은 --brief 없이 --revive와만 쓴다(이미 둔 run 지시문 사본 — hc-fill revive)")
	}
	if revive && !steps && brief == "" && contFrom == "" {
		die("--revive에는 --brief <지시문>(사본에 「재시동 뒤 이어 가기」 절을 붙인다)이나 --continue-from <이미 둔 사본>이 있어야 한다")
	}
	if read && direct {
		argFail(2, "--read와 --direct는 함께 쓰지 않는다(--direct는 쓰기 레인만)")
	}
	switch cmd {
	case "clean":
		if repo == "" || name+branch == "" {
			usage()
		}
		if read || steps || len(rest) > 0 {
			die("clean에는 --read·--print-steps·실행 명령을 쓰지 않는다")
		}
	case "gc":
		if repo == "" {
			usage()
		}
		if name+branch != "" || read || steps || len(rest) > 0 {
			die("gc에는 --on·--repo·--dry-run·--integ·--min-age·--remote-branches만 쓴다")
		}
		switch {
		case integ == "":
		case strings.HasPrefix(integ, "refs/heads/"), strings.HasPrefix(integ, "refs/tags/"), strings.HasPrefix(integ, "refs/claims/"), strings.HasPrefix(integ, "refs/remotes/"):
			die("--integ 접두로 가지·태그·선점 참조는 쓰지 않는다: %s", integ)
		case strings.Trim(integ, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789/_.-") != "":
			die("--integ 접두에 쓸 수 없는 글자가 있다: %s", integ)
		case strings.HasPrefix(integ, "refs/") && strings.HasSuffix(integ, "/") && len(integ) > len("refs//"):
		default:
			die("--integ 접두는 refs/<이름>/ 꼴: %s", integ)
		}
		m := minage
		if m == "" {
			m = "24h"
		}
		k, u := m, "h"
		if n := len(m); n > 0 && strings.ContainsRune("smhd", rune(m[n-1])) {
			k, u = m[:n-1], m[n-1:]
		}
		if k == "" || strings.Trim(k, "0123456789") != "" {
			die("--min-age는 숫자에 s·m·h·d(단위 없으면 시간): %s", m)
		}
		// 셸 판 $((k))처럼 0으로 시작하면 8진(08은 오류 — 0이 되지 않는다), 넘침은 오류(gofix L03)
		n, err := strconv.ParseInt(k, 0, 64)
		mul := map[string]int64{"s": 1, "m": 60, "d": 86400}[u]
		if mul == 0 {
			mul = 3600
		}
		if err != nil || n > (math.MaxInt64-59)/mul {
			die("--min-age를 읽지 못했다(숫자·넘침): %s", m)
		}
		gcSecs = n * mul
		gcMins = (gcSecs + 59) / 60
	case "launch":
		if name == "" || repo == "" {
			usage()
		}
	}
	if cmd != "clean" && archive {
		die("--archive는 clean에서만 쓴다")
	}
	if cmd != "gc" && (integ+minage != "" || rbFlag) {
		die("--integ·--min-age·--remote-branches는 gc에서만 쓴다")
	}
	if !nameCharsOK(name) {
		die("--name은 a-z 0-9 - _ 만 쓴다(hc 규칙): %s", name)
	}
	if len(name) > 32 {
		die("--name은 32자까지: %s", name)
	}
	if launch && !steps && len(rest) == 0 && brief == "" && agentProf == "" {
		die("-- 뒤에 실행 명령이 없다")
	}
}

// resolveRepo: --read 폴더(rdir)·메인 폴더(top)·원격·기본 가지·작업 폴더 자리를 정한다. 돌려준 값은 --read 폴더
func resolveRepo(cmd string) string {
	rdir := ""
	if cmd == "launch" && read {
		d, r := xoutHc("sh", "-c", `cd "$1" && pwd -P`, "hc-lane", repo)
		if r != 0 || d == "" {
			die("폴더가 없다: %s%s", repo, onNote())
		}
		rdir = d
		if xrun(nil, nil, "git", "-C", rdir, "rev-parse", "--git-dir") != 0 {
			norepo = true
		}
	}
	if norepo {
		repo, remote, base, bref, blab = rdir, false, "", "", ""
		return rdir
	}
	// hc 실패면 그 한 줄로 끝(저장소 탓이 아니다). git 글은 LC_ALL=C — 「저장소 아님」을 글로 가른다
	wl, ge, _ := xoutHcE("env", "LC_ALL=C", "git", "-C", repo, "worktree", "list", "--porcelain")
	top = ""
	if first, _, _ := strings.Cut(wl, "\n"); strings.HasPrefix(first, "worktree ") {
		top = strings.TrimPrefix(first, "worktree ")
	}
	if top == "" {
		i := strings.LastIndex(ge, "\n") + 1
		if gl := ge[i:]; gl != "" && !strings.Contains(gl, "not a git repository") {
			os.Stderr.WriteString(ge[:i]) // 끝 줄 앞(hint 등)은 그대로 화면에 — 끝 줄은 아래 글에 싣는다
			die("저장소를 읽지 못했다: %s%s — %s", repo, onNote(), gl)
		}
		if ge != "" {
			os.Stderr.WriteString(ge + "\n") // 저장소 아님: git 원문 그대로(고치기 전과 같다)
		}
		die("git 저장소가 아니다: %s%s", repo, onNote())
	}
	if ge != "" {
		os.Stderr.WriteString(ge + "\n")
	}
	repo = top
	var ok bool
	if remote, base, ok = repoDefaults(repo); !ok {
		die("원격·기본 브랜치 조회 실패: %s", repo)
	}
	if remote {
		bref, blab = "refs/remotes/origin/"+base, "origin/"+base
	} else {
		bref, blab = "refs/heads/"+base, "로컬 "+base
	}
	if !plain(base) {
		die("기본 브랜치 이름에 쓸 수 없는 글자가 있다: %s", base)
	}
	if cmd != "gc" {
		if branch == "" {
			branch = name
		}
		if !plain(branch) || xrun(nil, nil, "git", "-C", repo, "check-ref-format", "--branch", branch) != 0 {
			die("브랜치 이름이 올바르지 않다(영문·숫자·/ _ . - 만): %s", branch)
		}
		i := strings.LastIndex(repo, "/")
		wt = repo[:i] + "/" + repo[i+1:] + ".wt/" + strings.ReplaceAll(branch, "/", "-")
		rx = ""
		if on != "" {
			rx = "hc exec --on " + on + " -- "
		}
		undo = fmt.Sprintf("%sgit -C %s worktree remove --force %s && %sgit -C %s branch -d %s", rx, q(repo), q(wt), rx, q(repo), branch)
	}
	return rdir
}

func onNote() string {
	if on != "" {
		return " (기계 " + on + ")"
	}
	return ""
}

func dryP() string {
	if dry {
		return "[dry-run] "
	}
	return ""
}
