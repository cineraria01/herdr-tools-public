package main

// cotenant-guard 셸 낱말 가르기 — sed -i·git 하위 명령 판정 (cgtok.go에서 옮김, awk 원문 그대로)

import (
	"os"
	"regexp"
	"strings"
)

var (
	awkSedI      = regexp.MustCompile(`^-[A-Za-z]*i`)
	awkMirror    = regexp.MustCompile(`(?s)^remote\..*\.mirror=`)
	awkMirrorOff = regexp.MustCompile(`=(false|no|off|0)$`)
	awkPushPlus  = regexp.MustCompile(`(?s)^remote\..*\.push=\+`)
	awkAlias     = regexp.MustCompile(`^alias\.[^=]+=`)
	awkShortOpt  = regexp.MustCompile(`(?s)^-[^-]`)
	awkAmend     = regexp.MustCompile(`^--am(e(n(d)?)?)?$`)
	awkCommitVal = regexp.MustCompile(`^--(message|file|author|date|fixup|squash|cleanup|trailer|template|reuse-message|reedit-message|pathspec-from-file)$`)
	awkTopColon  = regexp.MustCompile(`^:(/|\(top\))?$`)
	awkLeaseCAS  = regexp.MustCompile(`^--force-with-lease=[^:]*:`)
	awkForce     = regexp.MustCompile(`^--(force|force-with-lease|mirror)(=|$)`)
	awkAnyOpt    = regexp.MustCompile(`(?s)^-.`)
	awkPlusOpt   = regexp.MustCompile(`(?s)^\+.`)
	awkSq        = regexp.MustCompile(`^[A-Za-z0-9_./:=@%+,-]+$`)
	awkSkipWord  = regexp.MustCompile(`^(if|then|else|elif|do|while|until|time|!|\{|\}|exec|command|nohup|sudo|builtin)$`)
	awkAssign    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	awkXargsV    = regexp.MustCompile(`^-[IJLnPsEd]$`)
	awkShellC    = regexp.MustCompile(`^-[A-Za-z]*c[A-Za-z]*$`)
	awkShells    = regexp.MustCompile(`^(bash|sh|zsh|dash|ksh)$`)
)

func (k *cgTok) sedi(at int) {
	ip := false
	for j := at + 1; j <= k.nt; j++ {
		if awkSedI.MatchString(k.t[j]) || strings.HasPrefix(k.t[j], "--in-place") {
			ip = true
		}
	}
	if !ip {
		return
	}
	script := true
	for j := at + 1; j <= k.nt; j++ {
		a := k.t[j]
		if a == "-e" || a == "-f" || a == "--expression" || a == "--file" {
			j++
			script = false
			continue
		}
		if strings.HasPrefix(a, "-") || a == "" {
			continue
		}
		if script {
			script = false
			continue
		}
		k.emit("WRITE", k.cwd, k.tilde(a))
	}
}

func (k *cgTok) git(at int) {
	d := k.cwd
	j := at + 1
	k.al = map[string]string{}
	for j <= k.nt && strings.HasPrefix(k.t[j], "-") {
		o := k.t[j]
		if o == "-C" {
			d = awkJoin(d, k.tilde(k.tt(j+1)))
			j += 2
			continue
		}
		if o == "-c" {
			x := k.tt(j + 1)
			if (awkMirror.MatchString(x) && !awkMirrorOff.MatchString(x)) || awkPushPlus.MatchString(x) {
				k.emit("FORCEPUSH", d, "git -c "+x)
				return
			}
			if awkAlias.MatchString(x) {
				an := x[6:]
				if e := strings.IndexByte(an, '='); e >= 0 {
					an = an[:e]
				}
				k.al[asciiLower(an)] = x[strings.IndexByte(x, '=')+1:]
			}
		}
		if o == "-c" || o == "--git-dir" || o == "--work-tree" || o == "--namespace" || o == "--config-env" {
			j += 2
			continue
		}
		j++
	}
	if j > k.nt {
		return
	}
	s := k.t[j]
	if ab, ok := k.al[asciiLower(s)]; ok {
		x := "git " + ab
		if strings.HasPrefix(ab, "!") {
			x = ab[1:]
		}
		for a := j + 1; a <= k.nt; a++ {
			x += " " + awkSqWord(k.t[a])
		}
		k.emit("SUB", d, x)
		return
	}
	dd, ps, ne, tr := false, 0, 0, 0
	switch s {
	case "add":
		if k.subnext || k.viax {
			if k.viax {
				k.emit("DYN", d, "git add (xargs)")
			} else {
				k.emit("DYN", d, "git add $(…)")
			}
		}
		for a := j + 1; a <= k.nt; a++ {
			o := k.t[a]
			if !dd && o == "--" {
				dd = true
				continue
			}
			if !dd && strings.HasPrefix(o, "-") {
				if o == "--all" || o == "--update" || o == "--no-ignore-removal" || (awkShortOpt.MatchString(o) && strings.ContainsAny(o, "Au")) {
					k.emit("ADDALL", d, "git add "+o)
				}
				k.psFile(o, d, "add")
				continue
			}
			if o == "." || o == "*" || awkTopColon.MatchString(o) {
				k.emit("ADDALL", d, "git add "+o)
			} else {
				k.emit("ADD", d, k.tilde(o))
			}
			ps, ne = psTally(o, ps, ne)
		}
		k.psExclOnly(ps, ne, "ADDALL", d, "git add")
	case "commit":
		all, np := false, 0
		for a := j + 1; a <= k.nt; a++ {
			o := k.t[a]
			if !dd && o == "--" {
				dd = true
				continue
			}
			if !dd && strings.HasPrefix(o, "--") {
				if o == "--all" {
					all = true
					k.emit("COMMITALL", d, "git commit --all")
				}
				if awkAmend.MatchString(o) {
					k.emit("AMEND", d, "git commit --amend")
				}
				if awkCommitVal.MatchString(o) {
					a++
				}
				continue
			}
			if !dd && awkAnyOpt.MatchString(o) {
				for q := 1; q < len(o); q++ {
					c2 := o[q]
					if c2 == 'a' {
						all = true
						k.emit("COMMITALL", d, "git commit "+o)
						break
					}
					if strings.IndexByte("mFCct", c2) >= 0 {
						if q == len(o)-1 {
							a++
						}
						break
					}
				}
				continue
			}
			np++
			k.emit("ADD", d, k.tilde(o))
			ps, ne = psTally(o, ps, ne)
		}
		if !all && np == 0 {
			k.emit("COMMITSTAGED", d, "git commit")
		}
		k.psExclOnly(ps, ne, "COMMITALL", d, "git commit")
	case "checkout":
		for a := j + 1; a <= k.nt; a++ {
			o := k.t[a]
			if o == "--" {
				k.emit("DISCARD", d, "git checkout --")
				return
			}
			if strings.HasPrefix(o, "-") {
				if o == "-f" || o == "--force" || o == "-p" || o == "--patch" {
					k.emit("DISCARD", d, "git checkout "+o)
				}
				if o == "-b" || o == "-B" || o == "--orphan" {
					k.emit("LAND", d, "checkout "+o)
					a++
				}
				k.psFile(o, d, "checkout")
				continue
			}
			if o == "." {
				k.emit("DISCARD", d, "git checkout .")
				continue
			}
			k.emit("DISCARDPATH", d, k.tilde(o))
			k.emit("LAND", d, "checkout "+o)
			if ps+ne == 0 && k.coTreeish(at, j, d, o) { // 첫 피연산자는 tree-ish일 수 있다(git checkout HEAD ':!x' — 감사 atpxkcs 낮음)
				tr = 1
			}
			ps, ne = psTally(o, ps, ne)
		}
		k.psExclOnly(ps-tr, ne, "DISCARD", d, "git checkout") // -- 없는 빼기만도 git checkout .처럼 트리 전체(감사 atpxhk7 낮음 2)
	case "switch":
		for a := j + 1; a <= k.nt; a++ {
			if o := k.t[a]; o == "-f" || o == "--force" || o == "--discard-changes" {
				k.emit("DISCARD", d, "git switch "+o)
				return
			}
		}
		k.emit("LAND", d, "switch")
	case "restore":
		st, wt := false, false
		for a := j + 1; a <= k.nt; a++ {
			o := k.t[a]
			if o == "--" {
				break
			}
			if o == "--staged" {
				st = true
			} else if o == "--worktree" {
				wt = true
			} else if awkShortOpt.MatchString(o) {
				if strings.Contains(o, "S") {
					st = true
				}
				if strings.Contains(o, "W") {
					wt = true
				}
			}
		}
		if wt || !st {
			k.emit("DISCARD", d, "git restore")
		}
	case "stash":
		a := j + 1
		for a <= k.nt && strings.HasPrefix(k.t[a], "-") {
			a++
		}
		x := k.tt(a)
		if x != "list" && x != "show" {
			if x == "" {
				k.emit("STASH", d, "git stash")
			} else {
				k.emit("STASH", d, "git stash "+x)
			}
		}
	case "reset":
		for a := j + 1; a <= k.nt; a++ {
			if k.t[a] == "--hard" {
				k.emit("RESETHARD", d, "git reset --hard")
			}
		}
	case "clean":
		dry := false
		for a := j + 1; a <= k.nt; a++ {
			if k.t[a] == "--dry-run" || (awkShortOpt.MatchString(k.t[a]) && strings.Contains(k.t[a], "n")) {
				dry = true
			}
		}
		if !dry {
			k.emit("CLEAN", d, "git clean")
		}
	case "rebase", "merge", "pull", "am", "cherry-pick", "revert", "apply":
		k.gitLand(j, d, s)
	case "rm", "mv":
		k.gitRmMv(j, d, s)
	case "push":
		lz, fi := false, ""
		for a := j + 1; a <= k.nt; a++ {
			o := k.t[a]
			if awkLeaseCAS.MatchString(o) {
				lz = true
				continue
			}
			if o == "--force-if-includes" {
				fi = o
				continue
			}
			if awkForce.MatchString(o) {
				k.emit("FORCEPUSH", d, "git push "+o)
				return
			}
			if o == "-o" || o == "--push-option" || o == "--repo" || o == "--receive-pack" || o == "--exec" {
				a++
				continue
			}
			if awkShortOpt.MatchString(o) {
				for q := 1; q < len(o); q++ {
					c2 := o[q]
					if c2 == 'f' {
						k.emit("FORCEPUSH", d, "git push "+o)
						return
					}
					if c2 == 'o' {
						if q == len(o)-1 {
							a++
						}
						break
					}
				}
				continue
			}
			if strings.HasPrefix(o, "+") {
				k.emit("FORCEPUSH", d, "git push … "+o)
				return
			}
		}
		if fi != "" && !lz {
			k.emit("FORCEPUSH", d, "git push "+fi+" (기대값 적은 --force-with-lease 없이)")
		}
	}
}

// gitLand: 작업 트리 전체를 옮기거나 섞는 하위 명령 — rebase·merge·pull(셸 판 그대로)과 am·cherry-pick·revert·apply(H2: 패치·
// 커밋을 남의 미커밋 파일 위에 얹는다)는 LAND. --abort·--quit는 되돌리기라, apply의 --check·--stat·--numstat·--summary는
// (--apply 없이) 읽기만이라 뺀다
func (k *cgTok) gitLand(j int, d, s string) {
	ro, ap := false, false
	for a := j + 1; a <= k.nt; a++ {
		switch o := k.t[a]; {
		case o == "--abort" || o == "--quit", s == "am" && strings.HasPrefix(o, "--show-current-patch"): // 마지막은 읽기만(감사 atpxhk7 낮음 4)
			return
		case s == "apply" && (o == "--check" || o == "--stat" || o == "--numstat" || o == "--summary"):
			ro = true
		case s == "apply" && o == "--apply":
			ap = true
		}
	}
	switch {
	case ro && !ap:
	case s == "rebase" || s == "merge" || s == "pull":
		k.emit("LAND", d, s)
	default:
		k.emitX("LAND", d, s)
	}
}

// gitRmMv: git rm·mv의 피연산자는 셸 rm·mv처럼 WRITE(셸 판 그대로). git rm의 피연산자는 pathspec이라(H1) 마법(:…)은 git이 고르는
// 집합으로 DISCARDPATH(bashGit이 마법을 푼다)도, 빼기만이면 트리 전체 DISCARD, 목록 파일(--pathspec-from-file)은 DYN.
// git mv는 마법을 읽지 않는다(실측: git mv ':/a' z → bad source)
func (k *cgTok) gitRmMv(j int, d, s string) {
	x := k.cwd
	k.cwd = d
	k.nonopt(j, false)
	k.cwd = x
	if s != "rm" {
		return
	}
	dd, ps, ne := false, 0, 0
	for a := j + 1; a <= k.nt; a++ {
		o := k.t[a]
		if !dd && o == "--" {
			dd = true
			continue
		}
		if !dd && strings.HasPrefix(o, "-") {
			k.psFile(o, d, "rm")
			continue
		}
		if ps, ne = psTally(o, ps, ne); strings.HasPrefix(o, ":") {
			k.emitX("DISCARDPATH", d, k.tilde(o))
		}
	}
	k.psExclOnly(ps, ne, "DISCARD", d, "git rm")
}

// psFile: --pathspec-from-file는 고를 경로가 파일 안이라 미리 알 수 없다(DYN — H1)
func (k *cgTok) psFile(o, d, s string) {
	if strings.HasPrefix(o, "--pathspec-from-file") {
		k.emitX("DYN", d, "git "+s+" --pathspec-from-file")
	}
}

// coTreeish: git checkout의 첫 피연산자 o(뒤에 피연산자가 더 있고 -- 없음)를 tree-ish로 볼까 — git 2.43 parse_branchname_arg
// 실측대로: rev로 풀리는 o가 지금 폴더에 파일·폴더로도 있으면 git은 「ambiguous argument … both revision and filename」로
// 아무것도 하지 않고, rev가 아니면 경로다. 그래서 지금 폴더(d)에 글자 그대로 있는 경로만 tree-ish가 아니다(감사 낮음 —
// `git checkout a.txt ':!b.txt'`를 트리 전체로 막던 과탐). 그 겹침 검사는 git이 지금 폴더를 work tree로 볼 때만 하므로
// --git-dir·--work-tree·core.worktree·명령 줄의 GIT_·훅 환경의 GIT_DIR·GIT_WORK_TREE가 있으면 하지 않고(실측 — 바깥 폴더의
// HEAD 파일로는 멈추지 않았다), 글롭·변수·~는 글자 그대로의 이름이 아니라 모른다 — 모두 tree-ish 쪽(막는 쪽).
// `:`로 시작하면 pathspec 마법이지만 `:/글`은 메시지로 찾는 커밋이라 tree-ish다(실측 `git checkout ':/i' ':!x'`가 트리 전체를
// 되돌림 — 작업 중 발견해 함께 고침). 빼기로 시작하면 경로로 읽어야 더 넓다(빼기만 = 트리 전체)
func (k *cgTok) coTreeish(at, j int, d, o string) bool {
	if strings.HasPrefix(o, ":") {
		return strings.HasPrefix(o, ":/") && !parsePathspec(o).excl
	}
	// 훅 시점의 파일 존재는 git이 실행 때 보는 상태와 같을 때만 증거다 — 줄의 단독 명령이 아니면(앞 rm·mv, 명령 치환, 조건부, 함께 도는
	// 명령, bash -c·eval의 하위 줄) 옛 규칙 그대로 tree-ish(감사 atpxp4u 중간 1: `rm dup && git checkout dup ':!b.txt'`를 놓쳤다)
	if !k.alone() || o == "" || strings.HasPrefix(o, "~") || strings.ContainsAny(o, "$`*?[\\") {
		return true
	}
	for a := at + 1; a < j; a++ {
		x := asciiLower(k.t[a])
		if strings.HasPrefix(x, "--git-dir") || strings.HasPrefix(x, "--work-tree") || strings.HasPrefix(x, "--bare") || strings.HasPrefix(x, "core.worktree") {
			return true
		}
	}
	if strings.Contains(string(k.ch), "GIT_") || os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" {
		return true
	}
	_, err := os.Lstat(awkJoin(d, o))
	return err != nil
}

// psExclOnly: 빼기 pathspec만 적은 명령은 「트리 전체(하위 폴더에서도 뿌리부터)에서 그것을 뺀 것」이다(실측 git 2.43 — H1).
// 그때 kind(ADDALL·COMMITALL·DISCARD)를 낸다
func (k *cgTok) psExclOnly(ps, ne int, kind, d, s string) {
	if ne > 0 && ps == 0 {
		k.emitX(kind, d, s+" (빼기 pathspec만 — 트리 전체)")
	}
}
