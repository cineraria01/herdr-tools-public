package main

// 레인 정리: 쓰는 쪽을 먼저 멈추고 폴더를 거둔다(ht-lane-stop-first, 2026-12-02 사용자 결정 「쓰는 쪽 먼저 멈추기」 — 같은 뿌리 두 번째:
// 12-01 lf-pose-sheet 지우는 사이 훅이 .omc/에 써 반쯤 지워짐, 12-02 lf-e2e10 지운 뒤 CodeGraph가 빈 .codegraph를 다시 만들어 같은 이름
// 다시 띄움 거절). 레인은 제출·주차·착지 뒤 턴만 끝내고(레인 안 hc-lane clean은 지우지 않는다 — cmd/hc-lane cleanDefer), 이 쓸기가
// 닫기(closeTerm — kill → finished 확인) → 바깥 hc-lane clean(laneClean) 한 길로 거둔다. 그 폴더를 쓰는 터미널·쥔 프로세스 0은 clean이 지우기
// 직전 본다(termGate·holdGate — 쥔 프로세스 판정은 internal/holders 하나, 다른 기계 clean은 그 기계의 `hc-sweep --holders`). 같은 clean을 같은 이름 다시
// 띄우기(반송·주차 이어 띄우기 — hc-fill endClose·parkClose가 닫은 터미널의 폴더)도 띄우기 전에 부른다(cmd/hc-lane launchresume.go leftClean).
// 닫았는데 정리가 일시 오류(hc 연결·코어 재시작·시간 넘김 — clean 결과 줄이 없음)나 쓰는 쪽(종료 75)으로 미뤄지면 closed.log에 「작업 트리 정리 다음
// 바퀴」 한 줄을 남기고 다음 바퀴가 그 줄로(터미널 없이) 다시 한다(retryCleans — 지휘 덧붙임 12-02: 03:07 lf-e2e10 닫은 뒤 clean이 코어 재시작으로
// 실패했는데 터미널이 닫혀 다시 볼 길이 없었다). 새 목록 파일 대신 이미 쓰는 closed.log 한 곳. clean이 스스로 멈춘 것(종료 1 — 남길 변경·
// 표식 없음)은 다시 하지 않고 지금처럼 「… 실패」 한 줄 — 그 폴더는 같은 이름 다시 띄우기 앞 clean·hc-lane gc·지휘가 본다.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/holders"
	"herdr-tools/internal/landing"
)

// stopFirstTries: 「다음 바퀴」 줄이 잇달아 이만큼(5분 바퀴로 한 시간) 쌓이면 그만두고 「그만둠」 한 줄 — 쥔 프로세스가 끝나지 않는 폴더를 바퀴마다 붙잡지 않게
const stopFirstTries = 12

var (
	queueTell = regexp.MustCompile(`^refs/merge-queue/[0-9]+-(.+)$`) // hc-lane clean의 cleanSubmitTell과 같은 꼴
	sha40     = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// markHeld: cwd 작업 트리의 HEAD를 이 레인 자신의 제출(큐 refs/merge-queue/<초>-<레인>)·주차(refs/park/<레인>) 원격 표식이 그대로 쥐었나 —
// hc-lane clean mergedCheck가 보는 표식과 같다(레인 이름은 터미널 이름·가지·가지 설정 branch.<가지>.hcLane). 쥐었으면 "", 아니면 까닭(모름 포함).
// 반송돼 큐에서 빠진 제출·표식 없는 커밋은 쥐지 않음 — 닫지 않는다(그 터미널은 hc-fill 반송 맡김이 깨운다)
func markHeld(r runner, cwd, name, branch string) string {
	head := hcGit(r, cwd, 20, "rev-parse", "-q", "--verify", "HEAD^{commit}")
	h := strings.TrimSpace(head.out)
	if head.err != nil || head.rc != 0 || !sha40.MatchString(h) {
		return "모름(git rev-parse HEAD)"
	}
	names := []string{}
	for _, n := range []string{name, branch} {
		if n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	switch c := hcGit(r, cwd, 20, "config", "--get", "branch."+branch+".hcLane"); {
	case c.err == nil && c.rc == 0:
		if v := strings.TrimSpace(c.out); v != "" && !slices.Contains(names, v) {
			names = append(names, v)
		}
	case c.err != nil || c.rc != 1:
		return "모름(git config branch." + branch + ".hcLane)"
	}
	args := []string{"ls-remote", "origin", "refs/merge-queue/*"}
	for _, n := range names {
		args = append(args, "refs/park/"+n, "refs/merge-done/"+n)
	}
	ls := hcGit(r, cwd, 30, args...)
	if ls.err != nil || ls.rc != 0 {
		return "모름(git ls-remote)"
	}
	for _, l := range strings.Split(ls.out, "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		if n, ok := strings.CutPrefix(f[1], "refs/merge-done/"); ok && slices.Contains(names, n) && sha40.MatchString(f[0]) {
			if doneHolds(r, cwd, f[0], f[1], n, h) {
				return ""
			}
			continue
		}
		if f[0] != h {
			continue
		}
		if m := queueTell.FindStringSubmatch(f[1]); m != nil && slices.Contains(names, m[1]) {
			return ""
		}
		if n, ok := strings.CutPrefix(f[1], "refs/park/"); ok && slices.Contains(names, n) {
			return ""
		}
	}
	return "제출·주차·완료 표식이 HEAD를 쥐지 않음"
}

// doneHolds: 병합기 완료 기록(refs/merge-done/<레인> = 커밋 rc)이 HEAD h의 원본을 쥐나 — hc-lane clean kept의 「착지됨」과 같은 판정:
// 그 기록의 「%P %s」가 「<h> merge-queue lane=<레인> … orig=<h> …」(병합기가 rebase해 넣어 patch가 바뀌면 cherry는 +로 남고 큐 표식은 거둬진다 —
// 감사 atpdt1b 중간 1). 기록 커밋이 없으면 그 참조만 받아 온다(clean과 같음). 모르면 false(남김)
func doneHolds(r runner, cwd, rc, ref, lane, h string) bool {
	if e := hcGit(r, cwd, 20, "cat-file", "-e", rc+"^{commit}"); e.err != nil || e.rc != 0 {
		if f := hcGit(r, cwd, 60, "fetch", "-q", "--no-tags", "--no-write-fetch-head", "origin", ref); f.err != nil || f.rc != 0 {
			return false
		}
	}
	s := hcGit(r, cwd, 20, "show", "-s", "--format=%P %s", rc)
	info := strings.TrimSpace(s.out)
	return s.err == nil && s.rc == 0 && landing.ReceiptHolds(info, lane, h)
}

// carriedOnly: 커밋 안 된 변경(status --porcelain 출력, 저장소 뿌리 기준 경로)이 hc-fill이 실어 보낸 자료(--carry — 작업 트리 git 폴더의 hc-carry
// 목록 「<cksum><탭><경로>」)의 새 파일뿐인가. 그 파일은 레인 산출물이 아니고 바깥 clean이 거둔다(carryDrop — 바뀐 것은 남겨 clean이 멈춘다).
// 레인 안 clean이 거두던 일을 지우기 길이 바깥 하나가 된 뒤에도 막히지 않게. 모르면 false(남김)
func carriedOnly(r runner, cwd, st string) bool {
	gd := hcGit(r, cwd, 20, "rev-parse", "--absolute-git-dir")
	if gd.err != nil || gd.rc != 0 || !strings.HasPrefix(strings.TrimSpace(gd.out), "/") {
		return false
	}
	lst := hcExec(r, cwd, 20, "cat", strings.TrimSpace(gd.out)+"/hc-carry")
	if lst.err != nil || lst.rc != 0 {
		return false
	}
	carried := map[string]bool{}
	for _, l := range strings.Split(lst.out, "\n") {
		if _, p, ok := strings.Cut(l, "\t"); ok && p != "" {
			carried[p] = true
		}
	}
	for _, l := range strings.Split(strings.TrimRight(st, "\n"), "\n") {
		if p, ok := strings.CutPrefix(l, "?? "); !ok || !carried[p] {
			return false
		}
	}
	return true
}

// folderHolders: top 폴더(또는 그 아래)를 cwd·열린 파일로 쥔 프로세스(internal/holders.Check — hc-lane clean holdGate와 같은 판정)를
// 이 쓸기의 실행기·상한(sweep.lsof_secs)으로 읽는다
func folderHolders(top string, except map[string]bool, r runner, wait time.Duration) (why string, unknown bool) {
	limit := lsofLimit(conf("sweep.lsof_secs", "60"))
	return holders.Check(top, except, func() map[string][]string { return openBy(r, limit) }, wait)
}

// holdersMain: hc-sweep --holders <폴더> [--except <pid>,…] — 다른 기계(--on)의 hc-lane clean이 그 기계에서 묻는 「쥔 프로세스 0」(이 기계
// clean은 internal/holders를 직접 쓴다 — 판정은 한 곳). 명령 종료 코드: 0 쥔 것 없음, 1 있음(한 줄), 3 확인 못 함(lsof 실패, 한 줄), 2 사용 오류
func holdersMain(args []string) int {
	if len(args) != 1 && (len(args) != 3 || args[1] != "--except") || !strings.HasPrefix(args[0], "/") {
		fmt.Fprintln(os.Stderr, "hc-sweep: 사용법: hc-sweep --holders <절대 경로 폴더> [--except <pid>,…]")
		return 2
	}
	except := map[string]bool{strconv.Itoa(os.Getpid()): true} // 자기 자신(그 폴더 안에서 불렸어도)
	if len(args) == 3 {
		for _, p := range strings.Split(args[2], ",") {
			except[p] = true
		}
	}
	why, unknown := folderHolders(args[0], except, run, 2*time.Second)
	switch {
	case why == "":
		return 0
	case unknown:
		fmt.Println(why)
		return 3
	}
	fmt.Println(why)
	return 1
}

// quiesceMain: hc-sweep --quiesce-cg <작업 트리> — 다른 기계(--on)의 hc-lane clean이 터미널 0 뒤·--holders 앞에 그 기계에서 부른다. 그 작업 트리
// 전용 CodeGraph 데몬에만 SIGTERM(internal/holders.StopCodegraph — 이 기계 clean의 cgStopWorktree와 같은 판정), 결과 한 줄을 찍는다.
// 실패해도 종료 0(쥔 프로세스 0은 --holders가 본다), 사용 오류만 2
func quiesceMain(args []string) int {
	if len(args) != 1 || !strings.HasPrefix(args[0], "/") {
		fmt.Fprintln(os.Stderr, "hc-sweep: 사용법: hc-sweep --quiesce-cg <절대 경로 작업 트리>")
		return 2
	}
	if msg := holders.StopCodegraph(args[0]); msg != "" {
		fmt.Println(msg)
	}
	return 0
}

// runKey: 그 레인 실행의 열쇠 — 레인 환경의 HC_LANE_JOB(hc get argv의 「HC_LANE_JOB=…」 — 감사 판정 파일·사건이 이 값을 쓴다, hc-fill asEnv와 같음),
// 없으면 <주소>@<created_ms>(hc-lane lvmyrun과 같은 꼴)
func runKey(t map[string]any) string {
	if j := str(t, "lane_job"); j != "" {
		return j
	}
	argv, _ := t["argv"].([]any)
	for _, a := range argv {
		if s, ok := a.(string); ok {
			if j, ok := strings.CutPrefix(s, "HC_LANE_JOB="); ok && j != "" {
				return j
			}
		}
	}
	return str(t, "address") + "@" + pyStr(t["created_ms"])
}

// laneClean: 닫은 레인의 작업 트리·가지를 바깥 hc-lane clean으로(teardown → worktree remove → branch -D). 레인 실행(이름·<주소>@<created_ms>)을
// HC_LANE·HC_LANE_JOB로 넘긴다(HC_TERMINAL_ID는 뺀다 — 레인 안 clean으로 읽혀 미뤄지지 않게): clean이 그 실행의 끝난 감사 터미널을 닫는다.
// 그 폴더를 쓰는 터미널·쥔 프로세스가 남았는지는 clean이 지우기 직전 본다(termGate·holdGate — 있으면 종료 75 「held」).
// try: 이 폴더 정리의 몇 번째 시도(닫은 직후 1, 「다음 바퀴」 n번째 뒤 n+1) — HC_LANE_CLEAN_TRY로 넘겨 첫 held는 운영 기록에 warn이 아니게(clean heldNote).
// 쥔 프로세스로 멈추면 그 줄(「그 폴더를 쥔 프로세스 n개: pid <pid> <명령 이름> <경로>, …」)을 한 줄 뒤에 싣는다 — 누가 쥐었는지 closed.log·화면에
// 남게(ht-stop-first-gaps: 첫 줄만 남겨 12-02 held 48번 모두 누가 쥐었는지 몰랐다).
// (성공, 한 줄, 일시 — 종료 75이거나 clean 결과 줄({"clean":…})이 없음: 쓰는 쪽 남음·못 띄움·시간 넘김·hc 연결·코어 재시작)
func laneClean(mainRepo, branch, lane, run string, try int, r runner) (ok bool, msg string, transient bool) {
	a := []string{"exec", "--cwd", mainRepo, "--timeout", "300", "--", "env", "-u", "HC_TERMINAL_ID"}
	if lane != "" && run != "" {
		a = append(a, "HC_LANE="+lane, "HC_LANE_JOB="+run)
	}
	a = append(a, "HC_LANE_CLEAN_TRY="+strconv.Itoa(try))
	res := r(340*time.Second, nil, "hc", append(a, filepath.Join(binDir, "hc-lane"), "clean", "--repo", mainRepo, "--branch", branch)...)
	if res.err != nil {
		return false, cutRunes(res.err.Error(), 200), true
	}
	msg, held := "", ""
	for _, l := range strings.Split(res.errs+res.out, "\n") {
		switch t := strings.TrimSpace(l); {
		case msg == "" && t != "":
			msg = cutRunes(l, 200)
		case held == "" && res.rc == 75 && strings.HasPrefix(t, "그 폴더를 쥔 프로세스"):
			held = " — " + cutRunes(t, 400)
		}
	}
	return res.rc == 0, dash(msg) + held, res.rc == 75 || !strings.Contains(res.out, `{"clean":"`)
}

// stopFirstClean: 닫힌 레인(또는 「다음 바퀴」 줄)의 작업 트리 top을 바깥 clean으로 거둔다(쓰는 쪽 0은 clean이 본다 — try는 laneClean). 결과를 closed.log
// 한 줄(작업 트리 정리 …(hc-lane clean <가지>) · … 실패 · 다음 바퀴 …)과 화면 한 줄로
func stopFirstClean(addr, lane, run, repo, branch, top string, try int, r runner) {
	key := "(hc-lane clean " + branch + ")"
	ok, msg, transient := laneClean(repo, branch, lane, run, try, r)
	switch {
	case ok:
		record(addr, lane, "작업 트리 정리"+key, repo, "-", msg)
		fmt.Printf("작업 트리 정리: %s %s — %s\n", repo, branch, msg)
	case transient:
		record(addr, lane, "작업 트리 정리 다음 바퀴"+key+" — "+msg, repo, dash(run)+" "+treeStamp(top), top)
		fmt.Printf("작업 트리 정리 다음 바퀴: %s %s — %s\n", repo, branch, msg)
	default:
		record(addr, lane, "작업 트리 정리"+key+" 실패", repo, "-", msg)
		fmt.Printf("작업 트리 정리 실패: %s %s — %s\n", repo, branch, msg)
	}
}

// pendingClean: closed.log의 「다음 바퀴」 줄 — 마지막 줄의 칸과 잇단 횟수. 세션 칸은 「<실행 열쇠|-> <작업 트리 표식|->」
type pendingClean struct {
	addr, lane, run, stamp, repo, branch, top string
	n                                         int
}

// treeStamp: 그 자리의 작업 트리 표식 — <폴더>/.git 파일의 수정 시각(나노초, worktree add가 만들고 바꾸지 않는다). 같은 이름으로 다시 띄우면
// 같은 자리에 새 작업 트리(새 .git 파일)가 생긴다 — 앞 실행의 「다음 바퀴」 정리가 새 실행의 폴더에 clean을 부르지 않게(감사 atpdw11 낮음 1).
// 없으면 「-」(폴더가 이미 반쯤 없어짐 — 견주지 않는다). 파일 검사만(launchd의 git은 TCC에 멈춘다)
func treeStamp(top string) string {
	st, err := os.Lstat(filepath.Join(top, ".git"))
	if err != nil || st.IsDir() {
		return "-"
	}
	return strconv.FormatInt(st.ModTime().UnixNano(), 10)
}

// laterMain: hc-sweep --later <메인 저장소> <가지> <작업 트리> — 이 기계의 그 작업 트리 정리를 「다음 바퀴」로 넘긴다. 이 쓸기가 닫지 않은 터미널의
// 폴더는 다시 볼 길이 없어서다: 같은 이름 다시 띄우기 앞 clean(hc-lane leftClean)이 옛 실행의 쓰는 쪽에 막혀(종료 75) 띄우기가 다른 기계로 감(감사
// atpdw11 중간 1), 대기열이 주차·반송된 옛 실행 터미널을 닫음(hc-fill endLater — ht-stop-first-gaps). 종료 0 적음, 1 못 적음, 2 사용 오류
func laterMain(args []string) int {
	if len(args) != 3 || !strings.HasPrefix(args[0], "/") || !strings.HasPrefix(args[2], "/") || args[1] == "" || strings.ContainsAny(args[1], " ()\t\n") {
		fmt.Fprintln(os.Stderr, "hc-sweep: 사용법: hc-sweep --later <메인 저장소 절대 경로> <가지> <작업 트리 절대 경로>")
		return 2
	}
	why := "작업 트리 정리 다음 바퀴(hc-lane clean " + args[1] + ") — 닫힌 터미널의 폴더(대기열이 닫음·같은 이름 다시 띄우기 앞 clean이 막힘)"
	if err := record("-", args[1], why, args[0], "- "+treeStamp(args[2]), args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "hc-sweep: closed.log 못 씀:", err)
		return 1
	}
	fmt.Println(why)
	return 0
}

// cleanKey: closed.log 까닭 칸이 작업 트리 정리 줄이면 (가지, 다음 바퀴인가, true). 「작업 트리 정리(hc-lane clean <가지>)[ 실패]」·
// 「작업 트리 정리 다음 바퀴(hc-lane clean <가지>) — <까닭>」·「작업 트리 정리 그만둠(hc-lane clean <가지>) — …」
func cleanKey(why string) (branch string, pending, ok bool) {
	rest, ok := strings.CutPrefix(why, "작업 트리 정리")
	if !ok {
		return "", false, false
	}
	pending = strings.HasPrefix(rest, " 다음 바퀴(")
	rest = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(rest, " 다음 바퀴"), " 그만둠"), "(hc-lane clean ")
	if i := strings.Index(rest, ") — "); i >= 0 {
		rest = rest[:i]
	} else {
		rest = strings.TrimSuffix(strings.TrimSuffix(rest, " 실패"), ")")
	}
	if rest == "" || strings.ContainsAny(rest, " ()") {
		return "", false, false // 분리 작업 트리 정리(「작업 트리 정리(분리·깨끗, …)」) 등 다른 줄
	}
	return rest, pending, true
}

// pendingCleans: closed.log(path)에서 아직 끝나지 않은 「다음 바퀴」 정리들 — 저장소·가지마다 마지막 정리 줄이 「다음 바퀴」인 것. 못 읽으면 nil
func pendingCleans(path string) []pendingClean {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	m := map[string]*pendingClean{}
	var order []string
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 7 {
			continue
		}
		br, pending, ok := cleanKey(f[3])
		if !ok {
			continue
		}
		k := f[4] + "\t" + br
		if !pending {
			delete(m, k)
			continue
		}
		p := m[k]
		if p == nil {
			p = &pendingClean{}
			m[k] = p
			order = append(order, k)
		}
		run, stamp, _ := strings.Cut(f[5], " ")
		if run == "-" {
			run = ""
		}
		*p = pendingClean{addr: f[1], lane: f[2], run: run, stamp: stamp, repo: f[4], branch: br, top: f[6], n: p.n + 1}
	}
	var out []pendingClean
	for _, k := range order {
		if p, ok := m[k]; ok && !slices.ContainsFunc(out, func(q pendingClean) bool { return q.repo == p.repo && q.branch == p.branch }) {
			out = append(out, *p)
		}
	}
	return out
}

// retryCleans: 앞 바퀴가 「다음 바퀴」로 남긴 정리를 다시 한다(터미널은 이미 닫혔다). 잇단 횟수가 stopFirstTries면 「그만둠」 한 줄
func retryCleans(dry bool, r runner) {
	for _, p := range pendingCleans(filepath.Join(tasksDir, "closed.log")) {
		key := "(hc-lane clean " + p.branch + ")"
		switch {
		case dry:
			fmt.Printf("다시 정리할 것: %s %s (%d번째) %s\n", p.repo, p.branch, p.n+1, p.top)
		case p.n >= stopFirstTries:
			record(p.addr, p.lane, fmt.Sprintf("작업 트리 정리 그만둠%s — 다음 바퀴 %d번 넘김(hc-lane gc·지휘가 본다)", key, p.n), p.repo, "-", p.top)
			fmt.Printf("작업 트리 정리 그만둠: %s %s — 다음 바퀴 %d번\n", p.repo, p.branch, p.n)
		case !strings.HasPrefix(p.repo, "/") || !strings.HasPrefix(p.top, "/"):
			record(p.addr, p.lane, "작업 트리 정리 그만둠"+key+" — 저장소·폴더 칸을 못 읽음", dash(p.repo), "-", dash(p.top))
		case p.stamp != "" && p.stamp != "-" && treeStamp(p.top) != "-" && treeStamp(p.top) != p.stamp:
			record(p.addr, p.lane, "작업 트리 정리 그만둠"+key+" — 같은 자리에 새 작업 트리(같은 이름 새 실행)", p.repo, "-", p.top)
			fmt.Printf("작업 트리 정리 그만둠: %s %s — 같은 자리에 새 작업 트리\n", p.repo, p.branch)
		default:
			stopFirstClean(p.addr, p.lane, p.run, p.repo, p.branch, p.top, p.n+1, r)
		}
	}
}
