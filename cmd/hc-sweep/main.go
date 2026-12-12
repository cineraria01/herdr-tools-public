// hc-sweep: 끝났는데 안 닫힌 hc 에이전트 터미널을 닫고, 레인이 남긴 고아 프로세스·임시 찌꺼기를 쓴다
// (2026-11-21 사용자 「모두 고로 옮기고 싶어」 — 옛 셸·파이썬 판은 2026-11-22 go-shell-remove로 걷었다). 규칙·출력·기록 꼴
// (closed.log·events.tsv·disk-low 표식·sweep.lock)은 옛 판 그대로다.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/atomic"
	"herdr-tools/internal/lockx"
	"herdr-tools/internal/proc"
	"herdr-tools/internal/upstream"
	"herdr-tools/internal/version"
)

const minute = 60 * 1000.0 // ms

var (
	home     = os.Getenv("HOME")
	tasksDir = filepath.Join(home, ".claude-tasks")
	laneDir  = filepath.Join(stateHome(), "hc-lane")
	binDir   = findBinDir()
	busyRe   = regexp.MustCompile(`still running|·\s*\d+\s+(?:shell|monitor)s?\b`)
	shells   = map[string]bool{"zsh": true, "bash": true, "sh": true, "fish": true, "dash": true, "ksh": true}
)

func stateHome() string {
	if s := os.Getenv("XDG_STATE_HOME"); s != "" {
		return s
	}
	return filepath.Join(os.Getenv("HOME"), ".local", "state")
}

// findBinDir: herdr-tools-config·hc-lane이 있는 폴더 = 이 바이너리 곁(링크를 따른 실제 폴더 — 도구는 모두 한 폴더에 깔린다).
// 실행 파일을 환경 변수로 바꿔 끼우는 길(옛 HERDR_BIN_DIR)은 없다
func findBinDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.Dir(exe)
}

// result: 외부 명령 결과. err는 띄우지 못했거나 상한 시간을 넘김(파이썬 판의 예외)
type result struct {
	out, errs string
	rc        int
	err       error
}

type runner func(timeout time.Duration, env []string, name string, args ...string) result

// run: 띄우고(표준 입력 /dev/null) 기다린다. env가 nil이면 물려받은 환경. 자식은 따로 무리로 띄워 proc에 올린다(R-11·R-32):
//   - 상한 시간이면 그 무리째 TERM → proc.Grace → KILL(포장이 한 번 더 띄운 손자까지), 결과는 모름(출력은 읽지 않는다)
//   - 자식이 끝났는데 출력 관을 쥔 자손이 남으면(3초 뒤 ErrWaitDelay) 모름, 남은 무리는 release가 거둔다
//   - 이 쓸기가 TERM·INT·HUP을 받으면 proc가 그 무리를 거두고, SIGKILL로 죽으면 다음 회차가(proc 고아 기록 — pid·시작 시각) 거둔다
//
// ponytail: 무리를 따로 만든(setsid) 자손은 거두지 못한다 — 부르는 것(hc·ps·lsof·du·sqlite3·getconf·포장)은 그러지 않는다
func run(timeout time.Duration, env []string, name string, args ...string) result {
	c := exec.Command(name, args...)
	var o, e bytes.Buffer
	c.Stdout, c.Stderr, c.Env = &o, &e, env
	c.WaitDelay = 3 * time.Second
	proc.Group(c)
	release, err := proc.Start(c)
	if err != nil {
		return result{rc: -1, err: err}
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	tm := time.NewTimer(timeout)
	defer tm.Stop()
	select {
	case err = <-done:
		release() // 우두머리가 끝났는데 무리에 남은 것(출력 관을 쥔 자손 등)을 거둔다
	case <-tm.C:
		proc.StopGroup(c.Process.Pid, proc.Grace)
		select { // KILL 뒤 관이 닫히길 잠깐 — 안 닫혀도(커널 대기) 출력은 읽지 않으니 놓아 둔다
		case <-done:
		case <-time.After(proc.Grace + 5*time.Second):
		}
		release()
		return result{rc: -1, err: fmt.Errorf("%s: 시간 초과", name)}
	}
	r := result{out: o.String(), errs: e.String()}
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		r.rc = ee.ExitCode()
		if r.rc < 0 {
			r.rc, r.err = -1, err
		}
	case err != nil: // 못 띄움·출력 관 기다림 넘김(ErrWaitDelay) — 모름
		r.rc, r.err = -1, err
	}
	return r
}

// hcError: hc가 실패함. notFound = 그 터미널이 없다고 코어가 답함(error.kind not_found) — 그 밖(망·시간 초과·모르는 답)은 모름
type hcError struct {
	msg      string
	notFound bool
}

func (e *hcError) Error() string { return e.msg }

func isNotFound(err error) bool {
	var he *hcError
	return errors.As(err, &he) && he.notFound
}

// notFoundIn: hc가 찍은 오류 JSON(줄마다) 가운데 error.kind(또는 kind)가 not_found인 것이 있나
func notFoundIn(s string) bool {
	for _, l := range strings.Split(s, "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(l)), &m) != nil {
			continue
		}
		if str(obj(m, "error"), "kind") == "not_found" || str(m, "kind") == "not_found" {
			return true
		}
	}
	return false
}

// hc <인자…> --json: 결과 JSON(대상이 객체면 argv는 셸 칸 판정에만 쓰고 버린다 — 자격증명이 섞여 있다)
func hc(args ...string) (map[string]any, error) {
	r := run(2*time.Minute, nil, "hc", append(args, "--json")...)
	if r.err != nil || r.rc != 0 {
		first := "hc 실패"
		if l := strings.Split(strings.TrimSpace(r.errs), "\n"); l[0] != "" {
			first = l[0]
		} else if r.err != nil {
			first = r.err.Error()
		}
		return nil, &hcError{msg: cutRunes(first, 200), notFound: r.err == nil && notFoundIn(r.errs+"\n"+r.out)}
	}
	if strings.TrimSpace(r.out) == "" {
		return map[string]any{"shell": false}, nil
	}
	var v any
	if err := json.Unmarshal([]byte(r.out), &v); err != nil {
		return nil, fmt.Errorf("hc %s: JSON 아님: %v", args[0], err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("hc %s: 객체 아님", args[0])
	}
	argv, _ := m["argv"].([]any)
	var sv []string
	for _, a := range argv {
		s, _ := a.(string)
		sv = append(sv, s)
	}
	if len(sv) == 0 {
		sv = []string{""}
	}
	m["shell"] = isShellPane(sv)
	m["task_arg"] = taskArg(sv) // 첫 작업을 인자로 받고 명령으로 띄운 칸인가(balanced.go — argv는 아래서 버린다)
	// argv는 자격증명 때문에 아래서 버리지만 runKey(stopfirst.go)가 쓰는 HC_LANE_JOB 값 하나만 미리 챙긴다
	for _, s := range sv {
		if j, ok := strings.CutPrefix(s, "HC_LANE_JOB="); ok && j != "" {
			m["lane_job"] = j
			break
		}
	}
	delete(m, "argv")
	delete(m, "env")
	if fg := obj(m, "foreground"); fg != nil { // 전경은 이름과 「터미널 자신인가」만(착지한 keep 셸 판정 R-3M02·R-4A09 — argv·pid 값은 버린다)
		fp, ok1 := num(fg, "pid")
		tp, ok2 := num(m, "pid")
		m["foreground"] = map[string]any{"name": str(fg, "name"), "self": ok1 && ok2 && fp != 0 && fp == tp}
	} else {
		delete(m, "foreground")
	}
	return m, nil
}

// taskArg: 셸 칸이 아닌 명령으로 띄웠고 마지막 인자가 첫 작업 글(옵션 아님·빈칸 든 글)인가 — `hc run … -- <에이전트> … "<지시>"` 꼴.
// 사람이 인자 없이 연 에이전트 창(`hc run --name x -- claude`)·셸 칸은 아니다
func taskArg(argv []string) bool {
	if len(argv) < 2 || isShellPane(argv) {
		return false
	}
	last := argv[len(argv)-1]
	return !strings.HasPrefix(last, "-") && strings.ContainsAny(strings.TrimSpace(last), " \t\n")
}

// isShellPane: 사람이 연 셸 칸인가. -c(-lc 등)나 스크립트 인자를 받은 셸은 명령 실행기라 아니다
func isShellPane(argv []string) bool {
	if !shells[strings.TrimLeft(filepath.Base(argv[0]), "-")] {
		return false
	}
	for _, a := range argv[1:] {
		if !strings.HasPrefix(a, "-") || (!strings.HasPrefix(a, "--") && strings.Contains(a, "c")) {
			return false
		}
	}
	return true
}

// 파이썬 판과 같은 값 읽기(JSON은 map[string]any)
func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }
func obj(m map[string]any, k string) map[string]any {
	o, _ := m[k].(map[string]any)
	return o
}
func num(m map[string]any, k string) (float64, bool) { f, ok := m[k].(float64); return f, ok }
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case float64:
		return x != 0
	case map[string]any:
		return len(x) > 0
	case []any:
		return len(x) > 0
	}
	return true
}

// pyStr: 파이썬 str()과 같은 꼴(None·정수 float·True)
func pyStr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// pyFloat: 파이썬 str(float) 꼴(3.0, 0.5, 1e-06)
func pyFloat(f float64) string {
	a := f
	if a < 0 {
		a = -a
	}
	if a != 0 && (a < 1e-4 || a >= 1e16) {
		s := strconv.FormatFloat(f, 'e', -1, 64)
		if i := strings.Index(s, "e"); i > 0 && len(s) == i+3 { // e-6 → e-06
			s = s[:i+2] + "0" + s[i+2:]
		}
		return s
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func flat(s string) string { return strings.NewReplacer("\t", " ", "\n", " ").Replace(s) }

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// record: ~/.claude-tasks/closed.log 한 줄(시각·주소·이름·까닭·cwd·sessionId·제목)
func record(address, name, why, cwd, sid, title string) error {
	if err := os.MkdirAll(tasksDir, 0o755); err != nil {
		return err
	}
	f := []string{time.Now().Format("2006-01-02T15:04:05-0700"), address, dash(name), why, dash(cwd), sid, dash(title)}
	for i := range f {
		f[i] = flat(f[i])
	}
	return appendLine(filepath.Join(tasksDir, "closed.log"), strings.Join(f, "\t"))
}

func appendLine(path, line string) error { return atomic.Append(path, 0o644, line+"\n") }

// conf: 설정 값(herdr-tools-config get <키> <기본값>). 설정 도구가 곁에 없으면 기본값, 있는데 실패하면 ok=false(끄지 않음)
func conf(key, def string) (string, bool) {
	return confWith(filepath.Join(binDir, "herdr-tools-config"), key, def)
}

func confWith(tool, key, def string) (string, bool) {
	if !executable(tool) {
		return def, true
	}
	r := run(20*time.Second, nil, tool, "get", key, def)
	if r.err != nil || r.rc != 0 {
		return "", false
	}
	return strings.TrimSpace(r.out), true
}

// sweepLock: 두 판(Go·셸) 공통 잠금 <상태>/hc-sweep/sweep.lock(flock 배타, 쥔 프로세스가 죽으면 커널이 푼다). 둘이 함께 돌면 같은
// 터미널을 두 번 닫고 디스크 알림을 두 번 보낸다(B07). 남이 쥐면 busy
func sweepLock() (f *os.File, busy bool, err error) {
	d := filepath.Join(stateHome(), "hc-sweep")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return nil, false, fmt.Errorf("잠금 폴더: %w", err)
	}
	return lockx.TryLock(filepath.Join(d, "sweep.lock"))
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(version.String("hc-sweep"))
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--skill" { // 에이전트 안내(skill.go)
		fmt.Print(skillText)
		return
	}
	if len(os.Args) >= 3 && os.Args[1] == "--rest" && !slices.Contains(os.Args[2:], "") { // 쉼 묻기(rest.go — 쓸기 잠금·쓸기와 따로, 읽기만, 주소 여럿이면 주소마다 한 줄)
		os.Exit(restMain(os.Args[2:]...))
	}
	if len(os.Args) > 1 && os.Args[1] == "--holders" { // 그 폴더를 쥔 프로세스(stopfirst.go — hc-lane clean이 지우기 직전 묻는다, 읽기만)
		os.Exit(holdersMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "--quiesce-cg" { // 그 작업 트리 전용 CodeGraph 데몬 정상 종료(stopfirst.go — 다른 기계 hc-lane clean이 holdGate 앞에 부른다)
		os.Exit(quiesceMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "--later" { // 그 작업 트리 정리를 다음 바퀴로(stopfirst.go — 같은 이름 다시 띄우기 앞 clean이 막혔을 때)
		os.Exit(laterMain(os.Args[2:]))
	}
	if len(os.Args) == 2 && os.Args[1] == "--upstream" { // 판 기록 보기(upstream.go — 읽기만)
		os.Exit(upstreamPrint(upstream.Path()))
	}
	if len(os.Args) == 2 && os.Args[1] == "--nas" { // NAS 단계 A·C(nas.go — 쓸기 잠금과 따로, nas.lock)
		os.Exit(nasMain(run))
	}
	if len(os.Args) > 1 && os.Args[1] == "--upstream-probe" { // 실물 점검(upstreamprobe.go — 쓸기 잠금과 따로)
		os.Exit(probeMain(os.Args[2:]))
	}
	os.Exit(sweepMain(os.Args[1:]))
}

func sweepMain(args []string) int {
	fs := flag.NewFlagSet("hc-sweep", flag.ExitOnError)
	dry := fs.Bool("dry-run", false, "닫을 것과 이유만 출력")
	self := fs.Bool("self-test", false, "가짜 기록으로 규칙 판정 확인")
	minAge := fs.Float64("min-age", 10, "고아 최소 나이(분, 기본 10)")
	only := fs.String("only-under", "", "이 폴더 아래 작업 트리만(시험용)")
	backlog := fs.Float64("tmp-backlog", 0, "이미 쌓인 임시 찌꺼기 한 번 치우기: 이 시간 넘게 안 바뀌고 아무도 안 연 맨 위 항목(--dry-run이면 종류별 개수·크기와 --only 한 줄)")
	pick := fs.String("only", "", "--tmp-backlog로 지울 종류(dry-run이 보인 종류 글자 그대로, 쉼표로) — --dry-run 없이 지울 때는 꼭 있어야 한다")
	health := fs.Bool("health", false, "이 기계의 마지막 건강 점검 결과(잠자기 끔·키체인)만 찍고 끝(재지 않음, 0 좋음·1 나쁨·3 모름)")
	for _, a := range args { // 위치 인자를 받지 않으니 끝표시 「--」도 사용 오류(셸 판 argparse와 같게, R-39 — flag가 삼켜 0으로 돌았다)
		if a == "--" {
			fmt.Fprintln(os.Stderr, "hc-sweep: 모르는 인자: --")
			fs.Usage()
			return 2
		}
	}
	fs.Parse(args)
	if fs.NArg() > 0 { // 셸 판 argparse와 같게 쓸기 전에 사용 오류(B02 — flag는 첫 위치 인자에서 멈춰 뒤의 --dry-run을 놓친다)
		fmt.Fprintf(os.Stderr, "hc-sweep: 모르는 인자: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	picked := onlySet(*pick)
	if *pick != "" && *backlog <= 0 {
		fmt.Fprintln(os.Stderr, "hc-sweep: --only는 --tmp-backlog와 함께만 쓴다")
		return 2
	}
	if *backlog > 0 && !*dry && picked == nil { // 운영체제 것 빼기 목록을 끝없이 늘리는 대신 사람이 본 종류만 지운다(ht-tmp-backlog-only)
		fmt.Fprintln(os.Stderr, "hc-sweep: 한 번 치우기는 --only '<종류>,…'로 고른 종류만 지운다 — 먼저 --dry-run으로 종류를 보고 그 끝 줄을 붙여라")
		return 2
	}
	if *backlog > 0 && !*dry && inJob() { // 레인이 실연하다 바깥 운영체제 자리(실제 사용자 임시 폴더)를 지웠다(2026-11-27) — 지우기는 지휘 몫
		fmt.Fprintln(os.Stderr, "hc-sweep: 레인 안(TMPDIR이 작업 임시 폴더)에서는 한 번 치우기로 지우지 않는다 — --dry-run만, 지우기는 지휘가")
		return 2
	}
	if *health {
		return healthPrint(healthState(), time.Now())
	}
	if *self {
		if err := selfTest(); err != nil {
			fmt.Fprintln(os.Stderr, "hc-sweep self-test 실패:", err)
			return 1
		}
		fmt.Println("ok")
		return 0
	}
	if !*dry {
		lk, busy, err := sweepLock()
		if busy {
			fmt.Fprintln(os.Stderr, "hc-sweep: 다른 쓸기가 도는 중(sweep.lock) — 이번 바퀴는 건너뜀")
			return 75
		}
		if err != nil { // 잠금을 실제로 얻지 못하면 바꾸는 회차를 시작하지 않는다(R-06 — 다른 판이 쥐었는지 모른다)
			fmt.Fprintln(os.Stderr, "hc-sweep: 잠금을 못 잡음(sweep.lock) — 쓸지 않음:", err)
			return 1
		}
		defer lk.Close()
	}
	if *backlog > 0 { // 쓸기 바퀴와 따로 — 지휘가 기계마다 dry-run을 보고 돌린다(docs/hc-sweep/job-tmp.md)
		rc, _, _ := backlogRun(*backlog, *dry, picked, run)
		return rc
	}
	// 디스크 쓸기·Tailscale·건강 점검은 따로: hc ls 실패와 상관없이 돌고, 실패해도 서로·터미널·고아 쓸기를 막지 않는다
	jobRootDir = jobRoot()     // 작업별 임시 폴더(jobtmp.go): 디스크 부족 글의 크기, 닫은 터미널 것은 닫자마자, 주인 없는 것은 hc ls 뒤 바퀴가
	kv := knobVals(time.Now()) // 손잡이는 쓸기마다 한 번(SSD 문턱·닫는 문턱·상주 판 점검 유예)
	nasForce, err := diskRun(*dry, run, *only, kv)
	if err != nil {
		fmt.Println("디스크 쓸기 실패:", err)
	}
	tailscaleRun(*dry, run)
	healthRun(*dry, run, graceFrom(kv), knobMinutes(kv, "sweep_test_orphan"))
	egoRun(*dry, run, knobMinutes(kv, "sweep_ego_idle")) // 주인 없이 남은 ego 작업 공간(ego.go)
	leakRun(*dry, run, kv)                               // 메모리 새는 보조 프로세스(leak.go — 손잡이 sweep_leak_procs, 기본 끔)
	wtReapRun(*dry, run, kv)                             // 주인 없는 레인 작업 트리 거두기(wtreap.go — 손잡이 sweep_wt_reap, 기본 끔)
	defer nasSweep(*dry, run, kv, nasForce)              // NAS 단계(nas.go): 바퀴 끝에 B만 그 자리에서, A·C는 hc-sweep --nas로 띄우고 안 기다림(SSD 낮음이면 그날 표식과 상관없이 한 번)
	ls, err := hc("ls")
	if err != nil {
		fmt.Fprintln(os.Stderr, "hc-sweep: hc ls 실패:", err)
		return 1
	}
	terms := ls["terminals"]
	lim = limitsFrom(kv) // 닫는 문턱 손잡이(knobs.go)
	failed := sweepTerminals(terms, *dry)
	jobOrphans(ls, *dry)
	if _, err := sweepOrphans(terms, *dry, *minAge*60, *only); err != nil {
		return 1 // 셸 판처럼 고아 판정 실패(ps 등)는 종료 코드에(B23). 줄은 sweepOrphans가 찍었다
	}
	if failed > 0 { // 닫기 실패·모름(R-36)
		return 1
	}
	return 0
}
