package main

// landlog.go: 착지 로그·실패 알림·rebase 도우미(land.go에서 나눔 — 줄 예산 600)

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"herdr-tools/internal/tri"
)

// ---- 착지 로그: 검증(또는 herdr-land.sh) 출력을 화면 그대로 + 상태 폴더 land-logs/<레인>-<시각>-<pid>.log ----

func llogInit() {
	ld := evdir() + "/land-logs"
	if os.MkdirAll(ld, 0o777) != nil {
		llog = ""
		return
	}
	// ponytail: 14일 지난 것만 지움(find -mtime +14 = 만 15일 이상), 더 오래 둘 일이 생기면 설정으로. 실패 때 남긴 검증 로그 폴더
	// <착지 로그>.qa(keepQa)도 같은 기한에 폴더째
	cutoff := time.Now().Add(-15 * 24 * time.Hour)
	filepath.WalkDir(ld, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != ld && strings.HasSuffix(d.Name(), ".qa") {
			if st, e := os.Lstat(p); e == nil && !st.ModTime().After(cutoff) {
				os.RemoveAll(p)
			}
			return filepath.SkipDir
		}
		if err == nil && strings.HasSuffix(d.Name(), ".log") {
			if st, e := os.Lstat(p); e == nil && !st.ModTime().After(cutoff) {
				os.Remove(p)
			}
		}
		return nil
	})
	ln := os.Getenv("HC_LANE")
	if ln == "" {
		ln, _ = gitOutQ("symbolic-ref", "-q", "--short", "HEAD")
	}
	if ln == "" {
		ln = "land"
	}
	llog = fmt.Sprintf("%s/%s-%s-%d.log", ld, trTo(ln, alnum+"._-"), time.Now().Format("20060102-150405"), os.Getpid())
	if f, err := os.Create(llog); err != nil {
		llog = ""
	} else {
		f.Close()
	}
}

// qadirs: .qa/*/herdr-verify-* 폴더(정렬)
func qadirs() []string {
	m, _ := filepath.Glob(".qa/*/herdr-verify-*")
	var o []string
	for _, p := range m {
		if st, err := os.Lstat(p); err == nil && st.IsDir() {
			o = append(o, p)
		}
	}
	sort.Strings(o)
	return o
}

func appendLog(s string) {
	if f, err := os.OpenFile(llog, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666); err == nil {
		f.WriteString(s)
		f.Close()
	}
}

// lrun: 명령 출력(오류 출력 포함)을 화면(표준 출력)과 로그에. 종료 코드는 명령 것
func lrun(argv ...string) int {
	return lrunF(strings.Join(argv, " "), func(out, errw io.Writer) int {
		return runCmd(cmdOpt{stdout: out, stderr: errw, stdin: os.Stdin}, argv[0], argv[1:]...)
	})
}

// lrunF: lrun의 속 — 함수(fetchr 등)도 받는다. desc는 로그 머리 줄의 명령
func lrunF(desc string, fn func(out, errw io.Writer) int) int {
	if llog == "" {
		return fn(os.Stdout, os.Stderr)
	}
	h, _ := gitOutQ("rev-parse", "--short", "HEAD")
	appendLog(fmt.Sprintf("=== %s HEAD %s: %s\n", time.Now().Format("2006-01-02 15:04:05"), h, desc))
	f, err := os.OpenFile(llog, os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return fn(os.Stdout, os.Stderr)
	}
	defer f.Close()
	w := &syncWriter{w: io.MultiWriter(os.Stdout, f)}
	return fn(w, w)
}

// syncWriter: 표준 출력과 오류 출력을 한 쓰개로(exec가 같은 쓰개면 한 파이프로 묶는다 — 차례가 섞이지 않게)
type syncWriter struct{ w io.Writer }

func (s *syncWriter) Write(p []byte) (int, error) { return s.w.Write(p) }

var failLine = regexp.MustCompile(`--- FAIL:|^FAIL[[:space:]]+[^[:space:]]|panic:|\(fail\)|✗|✖|not ok`)

// 실패 줄 상한(ht-land-fail-logs, 2026-12-01 — 옛 판은 착지 로그 먼저 모두 40줄이라, 통과한 작업 로그의 실패 줄 꼴 잡음과 화면에 찍힌
// 마지막 묶음이 상한을 채워 앞 묶음의 실패가 빠졌다): 모두 failCap줄, 검증 로그 파일 하나에서 failPerLog줄
const (
	failCap    = 120
	failPerLog = 30
	keepMax    = 32 << 20 // 남길 검증 로그 파일 하나의 상한(바이트) — 넘는 것은 빼고 뺀 수를 알린다
)

// lfail: 실패면 실패 줄(failLines)·이번에 생긴 .qa/*/herdr-verify-* 폴더(로그만 상태 폴더에 남긴 자리 — keepQa)·로그 경로, 레인 안이면
// 「중간」 사건에도. 병합기는 이 묶음(「hc-lane land: 실패 줄(」 머리부터 「hc-lane land: 」 줄 앞까지)과 「검증 로그 폴더」 줄을 읽어
// 반송 글에 싣는다(cmd/hc-merger/landlog.go) — 머리 「실패 줄(로그에서」는 hc-fill 반송 절(bounce.go)도 찾는다
func lfail(rc int) {
	if llog == "" {
		return
	}
	old := map[string]bool{}
	for _, l := range lines(qa0) {
		old[l] = true
	}
	var qn []string
	for _, d := range qadirs() {
		if !old[d] {
			qn = append(qn, d)
		}
	}
	eprintf("hc-lane land: 실패 줄(로그에서 — 검증 로그 묶음 먼저 [묶음], 최대 %d줄·묶음마다 %d줄):\n", failCap, failPerLog)
	for _, l := range failLines(qn, llog) {
		eprintf("%s\n", l)
	}
	wd := os.Getenv("PWD")
	for _, d := range qn {
		src := wd + "/" + strings.TrimPrefix(d, "./")
		k, big, err := keepQa(d)
		switch {
		case err != nil:
			eprintf("hc-lane land: 검증 로그 폴더 %s (상태 폴더에 남기지 못함: %v)\n", src, err)
		case big > 0:
			eprintf("hc-lane land: 검증 로그 폴더 %s (로그만 남김, %dMB 넘는 파일 %d개 뺌 — 원래 %s)\n", k, keepMax>>20, big, src)
		default:
			eprintf("hc-lane land: 검증 로그 폴더 %s (로그만 남김 — 원래 %s)\n", k, src)
		}
	}
	eprintf("hc-lane land: 전체 로그 %s\n", llog)
	if os.Getenv("HC_LANE") != "" {
		// 알림의 결과가 실패한 명령의 모름(lastTimeout — die가 75로)을 덮지 않게(4바퀴 lane/R-4M01)
		lt := lastTimeout
		reportCmd(nil, nil, "중간", "-", fmt.Sprintf("land 실패(종료 %d) — 전체 로그 %s", rc, llog))
		lastTimeout = lt
	}
}

// failLines: 서로 다른 실패 줄 — 이번 검증 로그 폴더들(qn)의 *.log를 먼저(「[<폴더 안 경로, .log 뺌>] 」를 붙여 묶음 이름이 보이게,
// 파일마다 failPerLog줄, 같은 이름 .rc가 「0 …」인 통과한 작업 로그는 건너뜀 — 저장소 검증이 작업마다 남기는 <이름>.rc 「<종료> <초>」 꼴), 그다음 착지 로그 lg(앞에서
// 본 줄은 빼고). 모두 failCap줄. 줄 단위로 읽는다(로그 전체를 한 버퍼에 올리지 않는다, gofix L14)
func failLines(qn []string, lg string) []string {
	var out []string
	seen := map[string]bool{}
	pick := func(tag string, lim int) func(string) bool {
		n := 0
		return func(l string) bool {
			loc := failLine.FindStringIndex(l)
			if loc == nil {
				return true
			}
			if len(l) > 400 { // 긴 줄(조각)은 맞은 자리 앞뒤 200바이트만 보인다(R-28)
				l = strings.ToValidUTF8(l[max(0, loc[0]-200):min(len(l), loc[1]+200)], "")
			}
			if !seen[l] {
				seen[l] = true
				if tag != "" {
					l = "[" + tag + "] " + l
				}
				out = append(out, l)
				n++
			}
			return n < lim && len(out) < failCap
		}
	}
	for _, d := range qn {
		filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if len(out) >= failCap {
				return filepath.SkipAll
			}
			if err == nil && e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".log") && !logPassed(p) {
				rel, _ := filepath.Rel(d, p)
				eachLine(p, pick(strings.TrimSuffix(rel, ".log"), failPerLog))
			}
			return nil
		})
	}
	if len(out) < failCap {
		eachLine(lg, pick("", failCap))
	}
	return out
}

// logPassed: 검증 로그 p 곁의 <이름>.rc 첫 칸이 0(그 작업 통과) — 없거나 못 읽으면 false(실패 줄을 찾아 본다)
func logPassed(p string) bool {
	b, err := os.ReadFile(strings.TrimSuffix(p, ".log") + ".rc")
	f := strings.Fields(string(b))
	return err == nil && len(f) > 0 && f[0] == "0"
}

// keepQa: 검증 로그 폴더 d(.qa/<날짜>/herdr-verify-*)의 로그(*.log·*.rc, 파일마다 keepMax까지)를 착지 로그 곁 <착지 로그>.qa/<날짜>/…에
// 베껴 남긴다 — 병합기 착지는 후보 작업 트리에서 돌고 끝나면 그 트리를 .qa째 지워, 로그가 가리킨 폴더를 반송 뒤에 못 찾았다(2026-11-30).
// 브라우저 점검 캡처 같은 큰 증거(1회 수백 MB)는 베끼지 않는다. 정리는 착지 로그와 같은 기한(llogInit). 남긴 폴더·뺀 큰 파일 수
func keepQa(d string) (string, int, error) {
	dst := strings.TrimSuffix(llog, ".log") + ".qa/" + strings.TrimPrefix(strings.TrimPrefix(d, "./"), ".qa/")
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return "", 0, err
	}
	big := 0
	err := filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".log") && !strings.HasSuffix(e.Name(), ".rc") {
			return nil // 못 읽는 하위 폴더는 건너뛰고 나머지를 남긴다
		}
		if st, err := e.Info(); err != nil || st.Size() > keepMax {
			big++
			return nil
		}
		rel, _ := filepath.Rel(d, p)
		return copyLog(p, filepath.Join(dst, rel))
	})
	return dst, big, err
}

// copyLog: 파일 하나를 베낀다(폴더는 만든다)
func copyLog(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("%s 베끼기: %w", from, err)
	}
	return out.Close()
}

// lerr: 오류 출력과 착지 로그에
func lerr(s string) {
	if s == "" {
		return
	}
	eprintf("%s\n", s)
	if llog != "" {
		appendLog(s + "\n")
	}
}

// mainwt: 메인 폴더(첫 작업 트리)
func mainwt() string {
	wl, _ := gitOut("worktree", "list", "--porcelain")
	if l := strings.SplitN(wl, "\n", 2)[0]; strings.HasPrefix(l, "worktree ") {
		return l[len("worktree "):]
	}
	return ""
}

// ---- rebase(rerere 이어 가기 포함) ----

var (
	conflictRe = regexp.MustCompile(`^CONFLICT \([^)]*\): Merge conflict in (.*)$`)
	resolvedRe = regexp.MustCompile(`^Resolved '(.*)' using previous resolution\.$`)
	stagedRe   = regexp.MustCompile(`^Staged '(.*)' using previous resolution\.$`)
)

// rrPaths: LC_ALL=C rebase 출력의 내용 충돌 경로
func rrPaths(out string) []string {
	var o []string
	for _, l := range strings.Split(out, "\n") {
		if m := conflictRe.FindStringSubmatch(l); m != nil {
			o = append(o, m[1])
		}
	}
	return o
}

// rrOK: 멈춘 rebase를 rerere가 다 풀었나 — 커밋 적용 중 멈췄고, 충돌 줄이 모두 내용 충돌이며, 그 경로가 모두 rerere로 풀렸고,
// 미병합·rerere remaining이 비었을 때만
func rrOK(out string) bool {
	if runCmd(cmdOpt{stderr: os.Stderr}, "git", "rev-parse", "-q", "--verify", "REBASE_HEAD") != 0 {
		return false
	}
	ls := strings.Split(out, "\n")
	for _, l := range ls {
		if m := resolvedRe.FindStringSubmatch(l); m != nil {
			if gitRun("add", "--", m[1]) != 0 {
				return false
			}
		}
	}
	rp := rrPaths(out)
	nc := 0
	for _, l := range ls {
		if strings.HasPrefix(l, "CONFLICT ") {
			nc++
		}
	}
	if len(rp) == 0 || nc != countNonEmpty(strings.Join(rp, "\n")) {
		return false
	}
	ok := map[string]bool{}
	for _, l := range ls {
		if m := stagedRe.FindStringSubmatch(l); m != nil {
			ok[m[1]] = true
		} else if m := resolvedRe.FindStringSubmatch(l); m != nil {
			ok[m[1]] = true
		}
	}
	for _, p := range rp {
		if !ok[p] {
			return false
		}
	}
	u, rc := gitOut("diff", "--name-only", "--diff-filter=U")
	if rc != 0 || u != "" {
		return false
	}
	u, rc = gitOut("rerere", "remaining")
	return rc == 0 && u == ""
}

// rebaseMergeFlag: 병합 커밋은 기본 rebase에서 사라진다. fast-forward면 원본을 쓰고(keep), 새 기준에는 자동으로 재현할 수 있는
// 병합만 다시 만든다(--rebase-merges). 종료 75 다시, 2 풀이를 재현 못 함
func rebaseMergeFlag(onto string) (string, int) {
	merges, rc := gitOut("rev-list", "--merges", onto+"..HEAD")
	if rc != 0 {
		return "", 75
	}
	if merges == "" {
		return "", 0
	}
	switch gitRun("merge-base", "--is-ancestor", onto, "HEAD") {
	case 0:
		return "keep", 0
	case 1:
	default:
		return "", 75
	}
	for _, m := range strings.Fields(merges) {
		d, rc := gitOut("show", "--remerge-diff", "--no-ext-diff", "--format=%P", "--name-only", m)
		if rc != 0 {
			return "", 75
		}
		// 부모가 셋 이상이거나, 두 부모를 다시 합친 트리와 다른 경로가 있으면 원래 풀이를 잃을 수 있다
		if strings.Count(d, " ") >= 2 || strings.Contains(d, "\n") {
			lerr(fmt.Sprintf("hc-lane land: 병합 커밋 %s의 풀이를 자동으로 재현할 수 없다. 원본을 보존했다. 새 기준에서 풀이를 확인한 뒤 다시 제출한다", cut(m, 9)))
			return "", 2
		}
	}
	return "--rebase-merges", 0
}

// rb: 승인 대조와 rerere는 같은 기준 커밋에서 수행한다. 종료 코드는 rebase 것
func rb(onto string) int {
	var resolved []string
	if lpid != "" {
		o, rc := gitOut("rev-parse", "--verify", onto+"^{commit}")
		if rc != 0 {
			die("land: 승인 rebase 기준 조회 실패")
		}
		onto = o
		lverdictBeforeRebase(onto)
	}
	flag, rc := rebaseMergeFlag(onto)
	if rc != 0 {
		exit(rc)
	}
	if flag == "keep" {
		return 0
	}
	args := []string{"rebase", "-q", "--reapply-cherry-picks"}
	if flag != "" {
		args = append(args, flag)
	}
	ro, rr := gitWrite2([]string{"LC_ALL=C"}, append(args, onto)...)
	lerr(ro)
	for rr != 0 && rrOK(ro) {
		lerr(fmt.Sprintf("hc-lane land: rerere가 기록한 풀이로 충돌을 다 풀었다(%s) — rebase를 이어 간다", strings.Join(rrPaths(ro), ",")))
		if lpid != "" {
			resolved = append(resolved, rrPaths(ro)...)
		}
		ro, rr = gitWrite2([]string{"LC_ALL=C", "GIT_EDITOR=true"}, "rebase", "--continue")
		lerr(ro)
	}
	// 모든 착지 길에서: 색인 잠금(index.lock)으로 rebase가 시작도 못 했으면(미해결 없음·멈춘 rebase 없음) 다시 할 수 있는 75,
	// 미해결 항목·멈춘 rebase 조회 불능도 75(R-26). 훅 거절 같은 다른 중단은 다시 해도 같으니 3 그대로. 병합기 안은 미해결이 없으면 늘 75
	if rr != 0 {
		un, rc := gitOut("ls-files", "--unmerged")
		if rc != 0 {
			lerr("hc-lane land: rebase 실패. 미해결 항목을 확인하지 못했다(git ls-files 실패) — 같은 줄을 다시")
			exit(75)
		}
		if un == "" {
			if mgx == "1" {
				lerr("hc-lane land: rebase 실패. 미해결 충돌이 확인되지 않아 큐에서 다시 시도한다")
				exit(75)
			}
			switch rebaseStopped() {
			case tri.No:
				if strings.Contains(ro, "index.lock") {
					lerr("hc-lane land: rebase가 시작되지 못했다(내용 충돌 아님 — 색인 잠금). 같은 줄을 다시")
					exit(75)
				}
			case tri.Unknown:
				lerr("hc-lane land: rebase 실패. 멈춘 rebase가 있는지 확인하지 못했다(git rev-parse 실패) — 같은 줄을 다시")
				exit(75)
			case tri.Yes:
			}
		}
	}
	if rr == 0 && len(resolved) > 0 {
		lverdictResolved(resolved, onto)
	}
	return rr
}

// rebaseStopped: 있음 멈춘 rebase가 있음(rebase-merge·rebase-apply), 없음, 모름(git·파일 조회 실패)
func rebaseStopped() tri.State {
	for _, f := range []string{"rebase-merge", "rebase-apply"} {
		gp, r := gitOut("rev-parse", "--git-path", f)
		if r != 0 || gp == "" {
			return tri.Unknown
		}
		if _, err := os.Lstat(gp); err == nil {
			return tri.Yes
		} else if !os.IsNotExist(err) {
			return tri.Unknown
		}
	}
	return tri.No
}
