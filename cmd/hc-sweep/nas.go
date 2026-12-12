package main

// NAS 공용 자료 정리(2026-11-29 ht-nas-lifecycle, docs/hc-sweep/nas-lifecycle.md) — 세 단계:
//   A 기계 쪽 보관(하루 한 번): 저장소 .qa/<날짜>/ 가운데 오래된 것을 tar로 묶어 NAS qa/<저장소>/<기계>/에 올리고, NAS에서 다시 읽어
//     tar sha256이 맞을 때만 로컬을 지우고 .qa/NAS-ARCHIVE.tsv에 한 줄
//   B 받은 사본 만료(쓸기 바퀴마다, 그 자리에서): ~/.cache/<공유 폴더> 아래 오래된 파일·빈 폴더
//   C NAS 보관 기한(한 기계만, 하루 한 번 — nasretention.go)
// A·C는 올리기·되읽기가 길어 쓸기 잠금 밖 따로 된 실행 hc-sweep --nas(잠금 nas.lock)로 돈다 — 쓸기 바퀴는 hc-launchd-guard로 그 터미널을
// (리눅스는 systemd-run 사용자 단위로) 띄우고(살아 있으면 안 띄움) 기다리지 않는다(감사 atp9pkh 중간 3 — 올리는 동안 5분 쓸기가 멈췄다).
// 원격·공유 폴더·보관 기계·저장소 이름은 개인 값이라 손잡이(기본 「-」 = 끔). NAS가 안 닿거나 rclone이 실패한 바퀴는 아무것도 안 지운다

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/atomic"
	"herdr-tools/internal/lockx"
)

type nasCtx struct {
	remote, share, machine, host                      string
	repos, skip                                       []string
	localDays, maxGB, copyDays                        int
	qaDays, archiveDays, toolsKeep, quotaGB, quotaPct int
	dry, force                                        bool // force: 그날 표식과 상관없이 A·C를 띄움(SSD 낮음)
	now                                               time.Time
	r                                                 runner
	rclone, lane, state, home                         string
	lsofLimit                                         time.Duration              // 0이면 A가 처음 쓸 때 설정 sweep.lsof_secs에서
	refsRead                                          bool                       // 아래 둘을 읽었나(C가 처음 물을 때 — loadRefs)
	retry                                             bool                       // 이번엔 못 봤으니(lsof 실패) 그날 표식을 쓰지 않고 다음에 다시 — 실패로 세지는 않음
	refRepos                                          map[string]string          // 저장소 → 문서 참조를 볼 클론(sweep.nas_ref_repo, nasref.go)
	refErr                                            string                     // 그 설정을 못 읽음·꼴이 틀림 — 모든 저장소 qa를 지킴
	refs                                              map[string]map[string]bool // 이 바퀴에 물은 저장소의 가리킨 날짜(nil = 모름)
	vals                                              map[string]string          // 손잡이(작업 트리 후보의 거두기 입력을 처음 쓸 때 만든다)
	wt                                                *wtEnv                     // 작업 트리 .qa 후보를 가를 거두기 입력(wtQACands — nil이면 vals에서)
}

// newNasCtx: 손잡이만 읽는다 — 개인 설정(herdr-tools-config 하위 프로세스)은 쓰는 단계에서만(감사 낮음 8: 꺼진 기계가 바퀴마다 부름)
func newNasCtx(dry bool, r runner, vals map[string]string) *nasCtx {
	first := func(name string) string {
		if l := knobList(vals, name); len(l) > 0 {
			return l[0]
		}
		return ""
	}
	return &nasCtx{
		refs:   map[string]map[string]bool{},
		remote: first("nas_remote"), share: first("nas_share"), host: first("nas_retention_host"),
		repos: knobList(vals, "nas_qa_repos"), skip: knobList(vals, "nas_archive_skip"),
		localDays: knobInt(vals, "nas_qa_local_days"), maxGB: knobInt(vals, "nas_archive_max_gb"), copyDays: knobInt(vals, "nas_copy_days"),
		qaDays: knobInt(vals, "nas_qa_days"), archiveDays: knobInt(vals, "nas_archive_days"), toolsKeep: knobInt(vals, "nas_tools_keep"),
		quotaGB: knobInt(vals, "nas_quota_gb"), quotaPct: knobInt(vals, "nas_quota_pct"),
		dry: dry, now: time.Now(), r: r, rclone: rclonePath(), lane: filepath.Join(binDir, "hc-lane"),
		state: filepath.Join(stateHome(), "hc-sweep"), home: home, vals: vals,
	}
}

const nasTerm = "hc-sweep-nas" // A·C를 도는 따로 된 실행의 터미널 이름·리눅스 systemd 사용자 단위 이름(살아 있으면 안 띄운다)

// nasSweep: 쓸기 바퀴의 NAS 몫 — B는 그 자리에서(로컬·짧음), A·C는 그날 안 끝났으면 hc-sweep --nas를 띄우고 바로 돌아온다(kick —
// 쓸기 잠금 안에서 기다리지 않는다). --dry-run은 A·C도 그 자리에서 찍기만(읽기만이라 짧다)
// force: SSD 낮음(disklow.go nasLowDue) — 그날 A·C가 끝났어도 한 번 더 띄운다
func nasSweep(dry bool, r runner, vals map[string]string, force bool) {
	c := newNasCtx(dry, r, vals)
	c.force = force
	if c.shareBad() { // 한 칸 이름이 아닌 nas_share — B도 A·C도 안 함(P2, 2026-12-12 ht-audit-fix-1212)
		return
	}
	if c.share != "" {
		c.expireCopies()
	}
	if c.remote == "" || c.share == "" {
		return
	}
	if dry {
		c.run()
		return
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Println("NAS 단계 건너뜀: 이 실행 파일 경로를 모름:", err)
		return
	}
	sdrun, _ := exec.LookPath("systemd-run") // 없으면 「」
	c.kick(filepath.Join(binDir, "hc-launchd-guard"), sdrun, self)
}

// kick: 그날 A·C가 안 끝났으면 「self --nas」를 기다리지 않고 띄운다 — 지킴이가 있으면 터미널 nasTerm에(살아 있으면 지킴이가 안 띄움), 없고
// systemd-run이 있으면(리눅스 — systemd 사용자 타이머로 도는 기계) 사용자 단위 nasTerm.service로(살아 있으면 systemd가 거절)
func (c *nasCtx) kick(guard, sdrun, self string) {
	if !c.force && c.doneToday("nas-day") {
		return
	}
	log := filepath.Join(c.state, "nas.log")
	tool, args := guard, []string{"--log", log, nasTerm, "--"}
	if !executable(guard) {
		if sdrun == "" { // 실패로 센다 — 켜 두고 영영 안 도는데 알림이 없었다(감사 atp9s5y 낮음 3)
			fmt.Println("NAS 단계 건너뜀: hc-launchd-guard·systemd-run이 곁에 없음 — 손으로는 hc-sweep --nas")
			c.streak(true, "hc-launchd-guard·systemd-run이 곁에 없어 A·C를 못 띄움")
			return
		}
		tool, args = sdrun, []string{"--user", "--unit=" + nasTerm, "--collect", "--quiet", "-p", "StandardOutput=append:" + log, "-p", "StandardError=append:" + log}
		for _, k := range []string{"PATH", "HC_LANE_MACHINE", "HERDR_TOOLS_CONFIG", "XDG_STATE_HOME"} { // 단위는 부른 쪽 환경을 안 물려받는다
			if v, ok := os.LookupEnv(k); ok {
				args = append(args, "--setenv="+k+"="+v)
			}
		}
	}
	// 같은 이름 단위가 있어 거절(종료 1, systemd 원본 새 판·옛 판 글 — TestNasKickSystemd)은 「살아 있으면 안 띄움」(--collect라 끝난 단위는 안 남음) — 연속은 안 건드림
	switch res := c.r(2*time.Minute, nil, tool, append(args, self, "--nas")...); {
	case tool == sdrun && res.err == nil && res.rc == 1 && (strings.Contains(res.errs, " was already loaded or has a fragment file") || strings.Contains(res.errs, " already exists.")):
		fmt.Println("NAS 단계: 이미 도는 중(systemd 사용자 단위 " + nasTerm + ".service — 멈추기 systemctl --user stop " + nasTerm + ")")
	case !rcOK(res):
		fmt.Println("NAS 단계 띄우기 미룸("+filepath.Base(tool)+" — 다음 바퀴에 다시):", rcWhy(res))
		if tool == sdrun { // systemd-run 실패(버스 못 닿음·옛 systemd)는 그 기계에서 늘 같아 조용히 영영 안 돈다 — 센다(감사 atp9yiw 중간 1)
			c.streak(true, "systemd-run으로 A·C를 못 띄움: "+rcWhy(res))
		}
	default:
		fmt.Println("NAS 단계: 따로 된 실행으로 넘김(" + filepath.Base(tool) + " " + nasTerm + ", 기록 " + log + ")")
	}
}

// nasMain: hc-sweep --nas — A·C 한 번. NAS 잠금 nas.lock 하나로 겹침만 막는다(남이 쥐면 75, 쓸기 잠금은 안 쥐고 쓸기 바퀴도 이것을 안 기다린다)
func nasMain(r runner) int {
	d := filepath.Join(stateHome(), "hc-sweep")
	if err := os.MkdirAll(d, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "hc-sweep --nas: 상태 폴더:", err)
		return 1
	}
	lk, busy, err := lockx.TryLock(filepath.Join(d, "nas.lock"))
	if busy {
		fmt.Fprintln(os.Stderr, "hc-sweep --nas: 다른 NAS 단계가 도는 중(nas.lock) — 건너뜀")
		return 75
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "hc-sweep --nas: 잠금을 못 잡음(nas.lock):", err)
		return 1
	}
	defer lk.Close()
	c := newNasCtx(false, r, knobVals(time.Now()))
	if c.remote == "" || c.share == "" {
		fmt.Println("NAS 단계: 꺼짐(손잡이 nas_remote·nas_share 없음)")
		return 0
	}
	if c.shareBad() {
		return 1
	}
	t0 := time.Now()
	c.run()
	fmt.Printf("NAS 단계 끝: %.0f초\n", time.Since(t0).Seconds())
	return 0
}

// run: A·C 한 번. 실패 연속(nas-fail)은 실패마다 하나 늘고 A·C가 여기서 끝까지 성공했을 때만 지운다(띄우기 성공·이미 도는 중·lsof를 못 봐 미룬 바퀴는 안 지움 — 감사 atpa2wj)
func (c *nasCtx) run() {
	if c.machine = nasMachine(c.r); c.machine == "" {
		fmt.Println("NAS 단계 건너뜀: 이 기계 이름을 모름(HC_LANE_MACHINE·Tailscale 이름)")
		return
	}
	if failed := c.round(); failed || !c.retry {
		c.streak(failed, "NAS 안 닿음·rclone 실패")
	}
}

// streak: 실패가 sweep.nas_fail_alert번(기본 3) 잇달면 사건 hc-nas-fail 한 번(why는 글의 까닭), 실패가 아니면 연속을 지운다(부르는 곳은 run 성공뿐)
func (c *nasCtx) streak(failed bool, why string) {
	n, _ := strconv.Atoi(func() string { v, _ := conf("sweep.nas_fail_alert", "3"); return v }())
	m := c.machineNote(failed)
	streakAlert(filepath.Join(c.state, "nas-fail"), failed, n, c.dry, c.lane, "hc-nas-fail", "NAS 단계 실패", func(count int, first string) string {
		return fmt.Sprintf("NAS 단계(%s:%s%s)가 %d번 잇달아 실패(%s, %s부터) — 그동안 기계 쪽·NAS 쪽 모두 아무것도 안 지움",
			c.remote, c.share, m, count, why, first)
	}, c.r)
}

// round: A(저장소가 있으면)·C(보관 기계면). 둘 다 실패 없이 끝났으면(lsof를 못 봐 미룬 것도 없으면) 그날 표식 nas-day — 쓸기 바퀴는
// 그날 더 띄우지 않는다. 실패하면 표식을 안 써 다음 쓸기 바퀴가 다시 띄운다
func (c *nasCtx) round() (failed bool) {
	if len(c.repos) > 0 {
		failed = c.archiveQA()
	}
	if c.host == c.machine {
		failed = c.retention() || failed
	}
	if !failed && !c.retry {
		c.markToday("nas-day")
	}
	return failed
}

func (c *nasCtx) today() string { return c.now.Format("2006-01-02") }

func (c *nasCtx) doneToday(mark string) bool {
	b, err := os.ReadFile(filepath.Join(c.state, mark))
	return err == nil && strings.TrimSpace(string(b)) == c.today()
}

func (c *nasCtx) markToday(mark string) {
	if c.dry || os.MkdirAll(c.state, 0o755) != nil {
		return
	}
	atomic.WriteFile(filepath.Join(c.state, mark), []byte(c.today()+"\n"), 0o644)
}

func rclonePath() string {
	if p, err := exec.LookPath("rclone"); err == nil {
		return p
	}
	for _, p := range []string{"/opt/homebrew/bin/rclone", "/usr/local/bin/rclone", "/usr/bin/rclone"} {
		if executable(p) {
			return p
		}
	}
	return ""
}

// rcloneFlags: 개인 실행기 nas와 같은 짧은 시간 제한(연결 10초·응답 30초·재시도 2) — NAS가 안 닿으면 오래 매달리지 않게
var rcloneFlags = []string{"--contimeout", "10s", "--timeout", "30s", "--retries", "2", "--low-level-retries", "2"}

func (c *nasCtx) rc(limit time.Duration, args ...string) result {
	if c.rclone == "" {
		return result{rc: -1, err: errors.New("rclone이 없다")}
	}
	return c.r(limit, nil, c.rclone, append(args, rcloneFlags...)...)
}

// at: 공유 폴더 안 경로 p의 rclone 주소
func (c *nasCtx) at(p string) string { return c.remote + ":" + path.Join(c.share, p) }

func rcOK(res result) bool { return res.err == nil && res.rc == 0 }

func rcWhy(res result) string {
	if res.err != nil {
		return res.err.Error()
	}
	l := strings.Split(strings.TrimSpace(res.errs), "\n")
	return cutRunes(fmt.Sprintf("종료 %d %s", res.rc, l[len(l)-1]), 200)
}

// remoteSum: NAS 파일을 내려받아 계산한 sha256(SMB는 해시를 주지 않는다)
func (c *nasCtx) remoteSum(p string) (string, error) {
	res := c.rc(6*time.Hour, "hashsum", "sha256", "--download", c.at(p))
	if !rcOK(res) {
		return "", fmt.Errorf("NAS에서 다시 읽기 실패(%s): %s", p, rcWhy(res))
	}
	if f := strings.Fields(res.out); len(f) > 0 && len(f[0]) == 64 {
		return f[0], nil
	}
	return "", fmt.Errorf("NAS에서 다시 읽은 체크섬 꼴이 틀림(%s)", p)
}

func (c *nasCtx) alert(st, name, msg, key string) {
	if !laneReportAs(c.r, c.lane, st, name, msg, key) {
		fmt.Println(name + " 알림 실패(hc-lane report) — 다음 바퀴에 같은 키로 다시")
	}
}

// ---- A 기계 쪽 보관 ----

type qaCand struct {
	repo, qa, date, dir string // date = 묶음 이름(.qa 아래 폴더 이름, 작업 트리는 <폴더>-<작업 트리 이름>), qa = 안내 줄을 둘 메인 폴더 .qa
	size                int64
}

// findRepos: 저장소 이름의 폴더(홈 아래 한두 단계, .qa가 있는 것) — 같은 실제 폴더는 한 번
func (c *nasCtx) findRepos(name string) []string {
	var out []string
	for _, g := range []string{filepath.Join(c.home, "*", name), filepath.Join(c.home, "*", "*", name)} {
		ms, _ := filepath.Glob(g)
		for _, m := range ms {
			if st, err := os.Stat(filepath.Join(m, ".qa")); err == nil && st.IsDir() {
				out = append(out, m)
			}
		}
	}
	return out
}

// qaCands: 올릴 후보 — 이름 날짜와 안쪽 가장 새 항목이 모두 nas_qa_local_days일 넘은 날짜 폴더. 옛 날부터
func (c *nasCtx) qaCands() []qaCand {
	skip := map[string]bool{}
	for _, s := range c.skip {
		skip[s] = true
	}
	seen := map[string]bool{}
	day0, _ := time.ParseInLocation("2006-01-02", c.today(), time.Local)
	cutoff := c.now.Add(-time.Duration(c.localDays) * 24 * time.Hour)
	var out []qaCand
	for _, name := range c.repos {
		if skip[name] {
			fmt.Printf("NAS 보관: %s는 nas_archive_skip — 건너뜀\n", name)
			continue
		}
		for _, repo := range c.findRepos(name) {
			if seen[realpath(repo)] {
				continue
			}
			seen[realpath(repo)] = true
			if st, err := os.Lstat(filepath.Join(repo, ".git")); err == nil && !st.IsDir() {
				fmt.Printf("NAS 보관: %s는 작업 트리(.git 파일) — 건너뜀\n", repo)
				continue
			}
			qa := filepath.Join(repo, ".qa")
			ents, _ := os.ReadDir(qa)
			for _, e := range ents {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") { // 낱개 파일(NAS-ARCHIVE.tsv 등)·링크·숨은 도구 폴더(.omc 등 — 증거가 아님)는 안 건드림
					continue
				}
				// 날짜 폴더는 이름 날짜도 봄. 날짜 아닌 폴더(_archive 등 — 2026-11-29 사용자 「.qa 날짜 아닌 폴더도 NAS로」)는 안쪽 나이만
				if day, err := time.ParseInLocation("2006-01-02", e.Name(), time.Local); err == nil && int(day0.Sub(day).Hours()/24) <= c.localDays {
					continue
				}
				dir := filepath.Join(qa, e.Name())
				if size, aged, err := scan(dir, cutoff); err == nil && aged {
					out = append(out, qaCand{name, qa, e.Name(), dir, size})
				}
			}
		}
	}
	out = append(out, c.wtQACands()...) // 거두기 판정이 「보관 뒤 거둘 것」인 작업 트리의 .qa(wtqa.go)
	sort.Slice(out, func(i, j int) bool {
		if out[i].date != out[j].date {
			return out[i].date < out[j].date
		}
		return out[i].dir < out[j].dir
	})
	return out
}

// archiveQA: A 한 바퀴. failed = NAS 안 닿음·rclone 실패(그 바퀴는 거기서 멈추고 더 지우지 않음)
func (c *nasCtx) archiveQA() (failed bool) {
	cands := c.qaCands()
	if len(cands) == 0 {
		return false
	}
	if c.lsofLimit == 0 {
		c.lsofLimit = lsofLimit(conf("sweep.lsof_secs", "60"))
	}
	held := openPaths(c.r, c.lsofLimit)
	if held == nil {
		fmt.Println("NAS 보관: lsof 실패 — 이번엔 건너뜀(연 프로세스를 모름, 그날 표식 없이 다음에 다시)")
		c.retry = true
		return false
	}
	var todo []qaCand
	var total int64
	for _, q := range cands {
		busy := false
		for h := range held {
			busy = busy || under(h, q.dir)
		}
		if busy {
			fmt.Println("NAS 보관: 연 프로세스가 있어 건너뜀:", q.dir)
			continue
		}
		if len(todo) > 0 && total+q.size > int64(c.maxGB)*gb {
			fmt.Printf("NAS 보관: 한 바퀴 상한 %dGB(nas_archive_max_gb) — 나머지는 다음 날\n", c.maxGB)
			break
		}
		todo, total = append(todo, q), total+q.size
	}
	if c.dry {
		for _, q := range todo {
			fmt.Printf("NAS 보관 (할 것): %s %.2fGB → %s\n", q.dir, float64(q.size)/gb, c.at(c.qaRel(q)+"/"+q.date+".tar"))
		}
		if len(todo) > 0 {
			fmt.Printf("NAS 보관 (할 것): %d개 %.2fGB 올리고 대조 뒤 로컬 지움\n", len(todo), float64(total)/gb)
		}
		return false
	}
	if len(todo) == 0 {
		return false
	}
	if res := c.rc(2*time.Minute, "lsjson", "--max-depth", "1", c.at("")); !rcOK(res) {
		fmt.Println("NAS 보관: NAS가 안 닿음 — 아무것도 안 지움:", rcWhy(res))
		return true
	}
	tmp := filepath.Join(c.state, "nas-tmp") // nas.lock 안이라(--nas만 여기 온다) 다른 실행과 겹치지 않는다 — 끊긴 실행의 찌꺼기는 여기서 비운다
	removeTree(tmp)
	defer removeTree(tmp)
	n, sent := 0, int64(0)
	for _, q := range todo {
		size, err := c.archiveOne(q, filepath.Join(tmp, q.repo+"-"+q.date))
		removeTree(filepath.Join(tmp, q.repo+"-"+q.date)) // 후보마다 비운다 — 실패한 tar가 바퀴 끝까지 디스크를 쥐지 않게(P4)
		var le *localErr
		var me *mismatchErr
		switch {
		case err == nil:
			n, sent = n+1, sent+size
			fmt.Printf("NAS 보관: %s → %s (%.2fGB, 대조 맞음, 로컬 지움)\n", q.dir, c.qaRel(q), float64(size)/gb)
			continue
		case errors.As(err, &le):
			fmt.Println("NAS 보관: 건너뜀 —", err)
			continue
		case errors.As(err, &me):
			fmt.Println("NAS 보관: 대조 실패 — 지우지 않음:", err)
			c.alert("막힘", "hc-nas-verify", fmt.Sprintf("NAS 보관 대조 실패(기계 %s) — %v. 로컬 %s는 그대로 둠", c.machine, err, q.dir),
				"hc-nas-verify:"+c.machine+":"+q.repo+":"+q.date)
			if !me.after { // 이미 있던 같은 이름 — 이 후보만 건너뜀(감사 낮음 4: 맨 앞 하나가 날마다 바퀴를 막았다)
				continue
			}
		default:
			fmt.Println("NAS 보관: rclone 실패 — 이번 바퀴는 멈춤:", err)
			failed = true
		}
		break
	}
	if n > 0 {
		record("nas-qa:"+c.machine, "-", "NAS 보관(.qa → NAS, 대조 맞음)", "-", "-", fmt.Sprintf("올림·로컬 지움 %d개 %.2fGB", n, float64(sent)/gb))
	}
	return failed
}

type localErr struct{ error }

// mismatchErr: 대조 틀림. after = 올린 뒤 되읽기가 틀림(전송·NAS가 의심스러워 그 바퀴를 멈춤), 아니면 NAS에 이미 다른 같은 이름
type mismatchErr struct {
	error
	after bool
}

// qaRel: 단위를 둘 NAS 폴더 — 날짜 폴더는 qa/<저장소>/<기계>, 날짜 아닌 폴더는 archive/<기계>/<저장소>/.qa(묶음 이름이 아니라 폴더 이름으로 가른다)
func (c *nasCtx) qaRel(q qaCand) string {
	if _, err := time.Parse("2006-01-02", filepath.Base(q.dir)); err != nil {
		return path.Join("archive", c.machine, q.repo, ".qa")
	}
	return path.Join("qa", q.repo, c.machine)
}

// archiveOne: 한 날짜 폴더 — 묶기 → 올리기(이미 있는 이름은 덮지 않음) → NAS에서 다시 읽어 대조 → 안내 줄 → 로컬 지움. 올린 tar 크기
func (c *nasCtx) archiveOne(q qaCand, dir string) (int64, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, &localErr{err}
	}
	before, err := qaRoom(q.dir, dir, diskTh(c.vals)) // 남은 공간 확인(P4)·묶기 전 모습(P3) — nastar.go
	if err != nil {
		return 0, err
	}
	sum, err := writeQATar(q.dir, q.date, dir)
	if err != nil {
		return 0, &localErr{fmt.Errorf("묶기 실패 %s: %w", q.dir, err)}
	}
	tarName := q.date + ".tar"
	st, err := os.Stat(filepath.Join(dir, tarName))
	if err != nil {
		return 0, &localErr{err}
	}
	rel := c.qaRel(q)
	ls := c.rc(2*time.Minute, "lsjson", "--files-only", c.at(rel))
	var have []struct{ Path string }
	switch {
	case rcOK(ls):
		if json.Unmarshal([]byte(ls.out), &have) != nil {
			return 0, fmt.Errorf("NAS 목록 꼴이 틀림(%s)", rel)
		}
	case ls.err == nil && ls.rc == 3: // 폴더 없음(뿌리는 방금 닿았다) — 처음 올림
	default:
		return 0, fmt.Errorf("NAS 목록 실패(%s): %s", rel, rcWhy(ls))
	}
	for _, h := range have {
		if h.Path != tarName {
			continue
		}
		got, err := c.remoteSum(rel + "/" + tarName)
		if err != nil {
			return 0, err
		}
		if got != sum {
			return 0, &mismatchErr{c.sameNameErr(q, rel, tarName), false}
		}
	}
	if res := c.rc(6*time.Hour, "copy", "--ignore-existing", dir, c.at(rel)); !rcOK(res) {
		return 0, fmt.Errorf("올리기 실패(%s): %s", rel, rcWhy(res))
	}
	got, err := c.remoteSum(rel + "/" + tarName)
	if err != nil {
		return 0, err
	}
	if got != sum {
		return 0, &mismatchErr{fmt.Errorf("올린 뒤 NAS에서 다시 읽은 %s/%s 체크섬이 다름", rel, tarName), true}
	}
	// 등록부(nascatalog.go)에 한 줄 — C는 등록된 것만 지운다. 못 적으면 NAS 실패로 보고 로컬을 안 지운다(등록 안 된 NAS 사본은 영영 안 지워져 안전)
	if err := c.appendNAS(c.catalogFile(), catalogHead, c.catalogLine(q, rel, st.Size())); err != nil {
		return 0, fmt.Errorf("등록부에 못 적음 — 로컬 안 지움: %w", err)
	}
	if err := c.noteArchive(q, rel, st.Size()); err != nil {
		return 0, &localErr{fmt.Errorf("NAS-ARCHIVE.tsv 못 씀 — 로컬 안 지움 %s: %w", q.dir, err)}
	}
	if err := qaSame(q.dir, before); err != nil {
		return 0, err
	}
	if err := removeTree(q.dir); err != nil {
		return 0, &localErr{fmt.Errorf("올리고 대조했으나 로컬 지우기 실패 %s: %w", q.dir, err)}
	}
	if d := filepath.Dir(q.dir); d != q.qa { // 작업 트리 .qa — 다 옮겼을 때만 비어 지워진다(남은 폴더가 있으면 실패가 맞다)
		if top, err := os.Stat(filepath.Dir(d)); err == nil && os.Remove(d) == nil { // 맨 위 mtime(거두기 나이)은 그대로 — 다음 바퀴에 거둔다
			os.Chtimes(filepath.Dir(d), top.ModTime(), top.ModTime())
		}
	}
	return st.Size(), nil
}

// noteArchive: .qa/NAS-ARCHIVE.tsv 한 줄(원래경로·NAS경로·크기바이트·체크섬목록 NAS경로·옮긴날), 없으면 되살리기 주석 머리부터
func (c *nasCtx) noteArchive(q qaCand, rel string, size int64) error {
	p := filepath.Join(q.qa, "NAS-ARCHIVE.tsv")
	if err := os.MkdirAll(q.qa, 0o755); err != nil { // 작업 트리 후보는 메인 폴더 .qa가 아직 없을 수 있다
		return err
	}
	if !lexists(p) {
		head := "# 되살리기: rclone copy " + c.remote + ":" + c.share + "/<NAS경로> <폴더> 뒤 sha256sum -c 로 대조하고 tar -xf"
		if err := appendLine(p, head); err != nil {
			return err
		}
	}
	return appendLine(p, strings.Join([]string{q.dir, rel + "/" + q.date + ".tar", strconv.FormatInt(size, 10),
		rel + "/" + q.date + ".files.sha256", c.today()}, "\t"))
}

// writeQATar: src(날짜 폴더)를 out/<date>.tar(압축 없음, 안의 이름 <date>/…)로 묶고 out/<date>.files.sha256(파일별, 날짜 폴더 기준
// 상대 경로)·out/<date>.tar.sha256(tar 자체)을 sha256sum 꼴로 쓴다. tar의 sha256
func writeQATar(src, date, out string) (string, error) {
	f, err := os.Create(filepath.Join(out, date+".tar"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	tw := tar.NewWriter(io.MultiWriter(f, h))
	var lines []string
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		info, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = date + "/" + filepath.ToSlash(rel)
		if rel == "." {
			hdr.Name = date
		}
		if d.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil || !info.Mode().IsRegular() {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		fh := sha256.New()
		if _, err := io.Copy(tw, io.TeeReader(in, fh)); err != nil {
			return err
		}
		lines = append(lines, hex.EncodeToString(fh.Sum(nil))+"  "+filepath.ToSlash(rel)+"\n")
		return nil
	})
	if err == nil {
		err = tw.Close()
	}
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if err := os.WriteFile(filepath.Join(out, date+".files.sha256"), []byte(strings.Join(lines, "")), 0o644); err != nil {
		return "", err
	}
	return sum, os.WriteFile(filepath.Join(out, date+".tar.sha256"), []byte(sum+"  "+date+".tar\n"), 0o644)
}
