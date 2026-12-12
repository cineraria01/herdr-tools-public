package main

// gc(셸 판 lib/hc-lane/gc.sh): 끝난 레인의 작업 폴더·가지와 원격 중간 참조를 정리한다. 하나라도 맞지 않으면 「남김 <대상> <까닭>」,
// 지우지 않는다. 마지막 줄 「지움 n · 남김 m」, 오류(확인 못 함)가 있었으면 종료 1

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/proc"
)

func init() { register("gc", gcMain, nil) }

var (
	gcDn, gcKn int
	gcErr      bool
	gcNow      int64
	gcKeep     []string
	gcP        string
)

// 착지한 레인의 옛 자리(ginLane): 레인 → 착지 커밋 C(없거나 모르면 "") · 패치가 같아 거둔 레인(차례대로 — 원격 레인·주차 가지를 놓는다)
var (
	gcMarks     map[string]string
	gcSameLanes []string
	gcPidSets   map[string]map[string]bool // 범위 → 커밋 patch-id 집합(nil은 모름)
)

func gcKeepf(t, why string) { fmt.Printf("%s남김 %s %s\n", gcP, t, why); gcKn++ }
func gcGone(t, what string) { fmt.Printf("%s지움 %s %s\n", gcP, t, what); gcDn++ }

// jdg: 들어갔고(레인 가지면 ginLane) --min-age보다 오래됐으면 true. 아니면 「남김」을 찍는다
func jdg(t, lane, c string, ts int64) bool {
	switch gn, r := ginLane(lane, c); r {
	case 0:
	case 1:
		d, _ := xout("git", "-C", repo, "show", "-s", "--format=%cs", c)
		gcKeepf(t, "안 들어감 "+gn+"개 · 마지막 "+d)
		return false
	default:
		gcKeepf(t, "들어갔는지 확인하지 못함")
		gcErr = true
		return false
	}
	if gcNow-ts < gcSecs {
		gcKeepf(t, fmt.Sprintf("새것(%d시간)", (gcNow-ts)/3600))
		return false
	}
	return true
}

// posixClass: 셸 case 무늬의 [:이름:] 묶음(Go 정규식도 같은 이름을 [ ] 안에서 받는다)
var posixClass = map[string]bool{"alnum": true, "alpha": true, "blank": true, "cntrl": true, "digit": true, "graph": true,
	"lower": true, "print": true, "punct": true, "space": true, "upper": true, "xdigit": true}

// uniClass: UTF-8 로캘 셸이 보는 묶음(한글 등 ASCII 밖 글자 포함). digit·xdigit·blank·cntrl은 로캘과 상관없이 ASCII 그대로
var uniClass = map[string]string{"alpha": `\p{L}\p{M}`, "alnum": `\p{L}\p{M}\p{N}`, "upper": `\p{Lu}`, "lower": `\p{Ll}`,
	"punct": `\p{P}\p{S}`, "graph": `\p{L}\p{M}\p{N}\p{P}\p{S}`, "print": `\p{L}\p{M}\p{N}\p{P}\p{S}\p{Zs}`, "space": `\s\p{Z}`}

// globRe: 셸 case 무늬(* ? [..] \)를 정규식으로 — 글자(룬) 단위, * 는 / 도 맞는다. [ ] 안은 ! ^ 부정, 맨 앞 ] 는 글자,
// [:digit:] 같은 묶음(C 로캘 꼴, ASCII). 해석할 수 없는 무늬(닫히지 않은 [·모르는 묶음)는 오류 — 부르는 쪽은 지우지 않고 멈춘다(gofix L02)
func globRe(p string) (*regexp.Regexp, error) { return globRex(p, false) }

// globRex: uni면 [:alpha:] 같은 묶음을 UTF-8 로캘 꼴(유니코드)로
func globRex(p string, uni bool) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	rs := []rune(p)
	for i := 0; i < len(rs); i++ {
		switch c := rs[i]; c {
		case '*':
			b.WriteString("(?s:.*)")
		case '?':
			b.WriteString("(?s:.)")
		case '\\':
			if i+1 < len(rs) {
				i++
			}
			b.WriteString(regexp.QuoteMeta(string(rs[i])))
		case '[':
			j := i + 1
			b.WriteString("[")
			if j < len(rs) && (rs[j] == '!' || rs[j] == '^') {
				b.WriteString("^")
				j++
			}
			closed := false
			for first := true; j < len(rs); j, first = j+1, false {
				r := rs[j]
				if r == ']' && !first {
					closed = true
					break
				}
				if r == '[' && j+1 < len(rs) && rs[j+1] == ':' {
					k := j + 2
					for k+1 < len(rs) && !(rs[k] == ':' && rs[k+1] == ']') {
						k++
					}
					if k+1 >= len(rs) || !posixClass[string(rs[j+2:k])] {
						return nil, fmt.Errorf("모르는 문자 묶음: %s", p)
					}
					if u, ok := uniClass[string(rs[j+2:k])]; uni && ok {
						b.WriteString(u)
					} else {
						b.WriteString("[:" + string(rs[j+2:k]) + ":]")
					}
					j = k + 1
					continue
				}
				if strings.ContainsRune(`\[]^`, r) {
					b.WriteString(`\`)
				}
				b.WriteRune(r)
			}
			if !closed {
				return nil, fmt.Errorf("닫히지 않은 [: %s", p)
			}
			b.WriteString("]")
			i = j
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// gcKeepRe: 무늬마다 C 로캘 꼴과 UTF-8 로캘 꼴 둘 — 기준 셸의 로캘을 모르니 어느 쪽이든 맞으면 남긴다(보호 쪽으로, R-05)
var gcKeepRe []*regexp.Regexp

func kept(br string) bool {
	for _, re := range gcKeepRe {
		if re.MatchString(br) {
			return true
		}
	}
	return false
}

// rgc: 원격 <접두>* 가운데 들어갔고 커밋이 오래된 것을 ls-remote 때 값 그대로일 때만 지운다(refs/heads면 기본·남길 목록 빼고)
func rgc(prefix string) {
	ls, r := xout("git", "-C", repo, "ls-remote", "origin", prefix+"*")
	if r != 0 {
		die("gc: git ls-remote 실패: %s", repo)
	}
	type ref struct{ s, r string }
	var refs []ref
	for _, ln := range strings.Split(ls, "\n") {
		s, rf, ok := strings.Cut(ln, "\t")
		if ok && strings.HasPrefix(rf, prefix) && !strings.HasSuffix(rf, "^{}") {
			refs = append(refs, ref{s, rf})
		}
	}
	var miss []string
	for _, x := range refs {
		if b, ok := strings.CutPrefix(x.r, "refs/heads/"); ok && (b == base || kept(b)) {
			continue
		}
		if xrun(nil, nil, "git", "-C", repo, "cat-file", "-e", x.s+"^{commit}") != 0 {
			miss = append(miss, x.r)
		}
	}
	if len(miss) > 0 && xfetch(repo, append([]string{"-q", "--no-write-fetch-head", "--refmap=", "origin"}, miss...)...) != 0 {
		die("gc: 원격 참조 커밋을 받지 못했다")
	}
	for _, x := range refs {
		if b, ok := strings.CutPrefix(x.r, "refs/heads/"); ok {
			if b == base {
				continue
			}
			if kept(b) {
				gcKeepf(x.r, "남길 목록(gc.keep_branches)")
				continue
			}
		}
		cts, r := xout("git", "-C", repo, "show", "-s", "--format=%ct", x.s)
		ct, err := strconv.ParseInt(cts, 10, 64)
		if r != 0 || !isDigits(cts) || err != nil {
			gcKeepf(x.r, "커밋 시각을 읽지 못함")
			gcErr = true
			continue
		}
		if !jdg(x.r, "", x.s, ct) {
			continue
		}
		if dry {
			gcGone(x.r, x.s)
			continue
		}
		// 값이 ls-remote 때 그대로일 때만 지운다. 되돌리기: git push origin <sha>:<참조>
		if xrun(os.Stderr, os.Stderr, "git", "-C", repo, "push", "-q", "--force-with-lease="+x.r+":"+x.s, "origin", ":"+x.r) != 0 {
			gcKeepf(x.r, "push 지우기 실패")
			gcErr = true
			continue
		}
		gcGone(x.r, x.s)
	}
}

const gcAgeScript = `m=$1; shift; for f; do [ -e "$f" ] || continue; o=$(find "$f" -prune -mmin -"$m") || exit 2
        [ -z "$o" ] || exit 1; done`

const gcProgScript = `for s in rebase-merge rebase-apply MERGE_HEAD CHERRY_PICK_HEAD REVERT_HEAD BISECT_LOG; do
        [ ! -e "$1/$s" ] || echo "$s"; done`

const gcAttScript = `c=$(git -C "$1" rev-parse --path-format=absolute --git-common-dir) || exit 0
    cat "$c"/rebase-*/head-name "$c"/worktrees/*/rebase-*/head-name 2>/dev/null; exit 0`

var (
	reflogTS = regexp.MustCompile(`\A[^\n]*@\{([0-9]+)\}\z`) // reflog -1 --date=unix --format=%gd 한 줄
)

func short12(s string) string { return s[:min(12, len(s))] }

// gcMain: 단계 함수는 gcsteps.go — 차례(시작 확인 → 작업 폴더 → 남은 로컬 가지 → 원격 참조 → prune)는 여기 한 곳
func gcMain(args []string) int {
	startSetup()
	rest := parseStart("gc", args)
	checkArgs("gc", rest)
	resolveRepo("gc")
	gcP = dryP()
	gcNow = now()
	gcKeep = strings.Fields(cfg("gc.keep_branches", ""))
	gcKeepRe, gcMarks, gcSameLanes, gcPidSets = nil, map[string]string{}, nil, map[string]map[string]bool{}
	res, err := gcKeepPatterns(gcKeep)
	if err != nil {
		die("gc: 설정 gc.keep_branches 무늬를 읽지 못했다(%v) — 아무것도 지우지 않았다", err)
	}
	gcKeepRe = res
	ps, cur, wl := gcStart()
	recs := gcRecs(wl)
	for _, x := range recs {
		if x.p == "" || x.p == repo {
			continue
		}
		gcWorktree(x, ps, cur)
	}

	// 작업 폴더 없이 남은 로컬 가지: 기본·현재 HEAD·작업 폴더에 붙은 가지(멈춘 rebase의 가지 포함)는 빼고 같은 판정
	att := gcAttached(recs)
	bl, r := xout("git", "-C", repo, "for-each-ref", "--format=%(refname)%09%(objectname)%09%(committerdate:unix)", "refs/heads")
	if r != 0 {
		die("gc: git for-each-ref 실패: %s", repo)
	}
	for _, ln := range strings.Split(bl, "\n") {
		gcBranch(ln, att, cur)
	}

	gcRemotes()
	gcLandedRelease()
	leaseReap()
	gcPrune()
	fmt.Printf("%s지움 %d · 남김 %d\n", gcP, gcDn, gcKn)
	if gcErr {
		return 1
	}
	return 0
}

// ginLane: gin과 같되 「안 들어감」(1)인 레인 가지 c가 그 레인이 착지한 몫과 패치가 같으면 들어감(0)으로 — 착지 때 rebase·풀이로 커밋이 달라져
// (문맥이 바뀌어 커밋마다의 patch-id --verbatim이 다름) 옛 자리가 24시간 뒤에도 「안 들어감」으로 영영 남았다(ht-stop-first-gaps, 감사 land L-2 —
// 다른 기계로 옮겨 착지한 레인의 작업 트리·로컬 가지). 셋을 다 볼 때만: ① 원격 착지 표식 refs/hc-landed/<레인>/<초>(직접 착지·병합기 모두 —
// 착지 커밋 C, 가장 늦은 것) ② 이 기계 대기열(hc-fill queue.tsv — hc-fill이 gc를 부르는 기계)에 그 레인의 끝나지 않은 줄이 없음(끝 칸이
// 착지·반송끝·되돌려줌·끝남, 또는 줄 없음 — 대기열 파일이 없으면 모름) ③ gcSamePatch. 하나라도 아니거나 모르면 gin 그대로(남김)
func ginLane(lane, c string) (string, int) {
	n, r := gin(c)
	if r != 1 || lane == "" || !remote || !gcQueueEnded(lane) {
		return n, r
	}
	C := gcLandedMark(lane)
	if C == "" || !gcSamePatch(c, C) {
		return n, r
	}
	fmt.Printf("%s착지와 패치 같음 %s %s (refs/hc-landed/%s/… = %s) — 안 들어감 %s개지만 거둔다\n", gcP, lane, short12(c), lane, short12(C), n)
	if !slices.Contains(gcSameLanes, lane) {
		gcSameLanes = append(gcSameLanes, lane)
	}
	return "0", 0
}

// gcQueueEnded: 이 기계 hc-fill 대기열에 그 레인 이름의 끝나지 않은 줄이 없나(19칸 끝 — hc-fill rowend.go. 죽음은 다시 띄우기를 기다리니 안 끝남).
// 대기열 파일을 못 읽으면 false(모름 — 남김)
func gcQueueEnded(lane string) bool {
	d := os.Getenv("HC_FILL_DATA")
	if d == "" {
		d = os.Getenv("HOME") + "/.local/share/hc-fill"
	}
	ls, err := readLines(d + "/queue.tsv")
	if err != nil {
		return false
	}
	for _, l := range ls {
		if f := strings.Split(l, tab); f[0] == lane && !slices.Contains([]string{"착지", "반송끝", "되돌려줌", "끝남"}, at(f, 18)) {
			return false
		}
	}
	return true
}

// gcLandedMark: 레인의 가장 늦은 착지 표식 refs/hc-landed/<레인>/<초>의 커밋(이 클론에 없으면 받아 온다). 없거나 모르면 ""(실행에 한 번)
func gcLandedMark(lane string) string {
	if v, ok := gcMarks[lane]; ok {
		return v
	}
	c, best, pre := "", int64(-1), "refs/hc-landed/"+lane+"/"
	if ls, r := xout("git", "-C", repo, "ls-remote", "origin", pre+"*"); r == 0 {
		for _, ln := range strings.Split(ls, "\n") {
			s, rf, _ := strings.Cut(ln, tab)
			sec, ok := strings.CutPrefix(rf, pre)
			if n, err := strconv.ParseInt(sec, 10, 64); ok && err == nil && isDigits(sec) && gitx.ObjID(s) && n > best {
				c, best = s, n
			}
		}
	}
	if c != "" && xrun(nil, nil, "git", "-C", repo, "cat-file", "-e", c+"^{commit}") != 0 &&
		xfetch(repo, "-q", "--no-write-fetch-head", "--refmap=", "origin", pre+strconv.FormatInt(best, 10)) != 0 {
		c = ""
	}
	gcMarks[lane] = c
	return c
}

// gcSamePatch: c의 레인 몫(F = merge-base(c, C), F..c — 병합 커밋이 끼면 모름)의 커밋마다 patch-id가 착지 쪽(F..C) 커밋들의 patch-id 집합에
// 모두 있는가. 커밋마다 견준다 — 착지 커밋 C 위에는 착지 훅의 접기 커밋·같은 묶음의 다른 레인 커밋이 얹혀 「C의 마지막 k커밋」 누적 비교는 실물에서
// 늘 달랐다(감사 atpfgvk 중간 1). patch-id는 -U0 --binary 차이의 --verbatim 값이라 문맥만 바뀐 rebase는 같고 공백만 다른 변경은 다르다
// (「들어감」 gin과 같은 공백 규칙 — ht-audit-fix-1212 K5: --stable은 공백을 지워 공백만 고친 커밋의 가지·작업 트리를 지울 수 있었다).
// c가 C의 조상이면(몫 없음) 참, 빈 커밋은 잃을 것이 없어 셈에서 빠진다. 착지 뒤 더 고친 커밋이 하나라도 있으면 거짓(남김). 모르면 거짓
func gcSamePatch(c, C string) bool {
	fork, r := xout("git", "-C", repo, "merge-base", c, C)
	if r != 0 || !gitx.ObjID(fork) {
		return false
	}
	if m, r := xout("git", "-C", repo, "rev-list", "--merges", fork+".."+c); r != 0 || m != "" {
		return false
	}
	lane, ok := gcPids(fork + ".." + c)
	if !ok {
		return false
	}
	landed, ok := gcPids(fork + ".." + C)
	if !ok {
		return false
	}
	for p := range lane {
		if !landed[p] {
			return false
		}
	}
	return true
}

// gcPids: 범위 rng의 병합 아닌 커밋마다 patch-id 집합(대상 기계의 `git log -p -U0 --binary` 한 번 → 이 기계 `git patch-id --verbatim` — 커밋마다의
// `diff -U0 --binary <부모> <커밋>`과 같은 값). 실행에 한 번(같은 갈래점의 레인 가지·주차 가지가 착지 쪽을 다시 읽지 않게). 모르면 (nil, false)
func gcPids(rng string) (map[string]bool, bool) {
	if s, ok := gcPidSets[rng]; ok {
		return s, s != nil
	}
	gcPidSets[rng] = nil
	lp, r := xoutQ("git", "-C", repo, "log", "-p", "-U0", "--binary", "--no-color", "--no-ext-diff", "--no-merges", "--format=commit %H", rng, "--")
	if r != 0 {
		return nil, false
	}
	set := map[string]bool{}
	if lp != "" {
		c := exec.Command("git", "patch-id", "--verbatim") // 공백까지(--stable은 공백을 지워 공백만 고친 커밋을 같다고 본다 — K5)
		c.Stdin, c.Stderr = strings.NewReader(lp+"\n"), os.Stderr
		b, err := proc.Output(c)
		if err != nil {
			return nil, false
		}
		if s := strings.TrimSpace(string(b)); s != "" {
			for _, ln := range strings.Split(s, "\n") {
				f := strings.Fields(ln)
				if len(f) != 2 || !gitx.ObjID(f[0]) {
					return nil, false // 잘린·다른 꼴 출력은 모름
				}
				set[f[0]] = true
			}
		}
	}
	gcPidSets[rng] = set
	return set, true
}

// gcLandedRelease: ginLane이 거둔 레인의 원격 레인 가지 refs/heads/<레인>·주차 가지 refs/park/<레인>도 착지 몫과 패치가 같을 때만(gcSamePatch),
// ls-remote 때 값 그대로일 때만 지운다. 착지 뒤 더 고친 것(패치 다름)은 남긴다. 되돌리기: git push origin <sha>:<참조>
func gcLandedRelease() {
	for _, lane := range gcSameLanes {
		C := gcMarks[lane]
		ls, r := xout("git", "-C", repo, "ls-remote", "origin", "refs/heads/"+lane, "refs/park/"+lane)
		if r != 0 {
			gcKeepf("원격 "+lane, "레인·주차 가지를 읽지 못함")
			gcErr = true
			continue
		}
		for _, ln := range strings.Split(ls, "\n") {
			s, rf, ok := strings.Cut(ln, tab)
			if !ok || !gitx.ObjID(s) || rf == "refs/heads/"+base {
				continue
			}
			if xrun(nil, nil, "git", "-C", repo, "cat-file", "-e", s+"^{commit}") != 0 &&
				xfetch(repo, "-q", "--no-write-fetch-head", "--refmap=", "origin", rf) != 0 {
				gcKeepf(rf, "커밋을 받지 못함")
				gcErr = true
				continue
			}
			switch {
			case !gcSamePatch(s, C):
				gcKeepf(rf, "착지("+short12(C)+")와 패치가 다름 — 착지 뒤 더 고친 것")
			case dry:
				gcGone(rf, s)
			case xrun(os.Stderr, os.Stderr, "git", "-C", repo, "push", "-q", "--force-with-lease="+rf+":"+s, "origin", ":"+rf) != 0:
				gcKeepf(rf, "push 지우기 실패")
				gcErr = true
			default:
				gcGone(rf, s)
			}
		}
	}
}
