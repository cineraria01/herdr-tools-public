package main

// localsync.go: 제어 기계 메인 폴더 늘 맞추기(ht-cross-model-bus 4절, 2026-12-07 사용자 승인 — docs/hc-fill/round.md 「이 기계 메인 폴더 맞추기」). 병합기·레인이
// 다른 기계에서 돌아도 이 기계(LOCAL)의 설정 「repo <프로젝트> <LOCAL> <경로>」 메인 폴더가 origin/<기본>과 맞게, 바퀴마다 쿨다운
// (localSyncEvery, 착지 장부가 바뀌면 바로) 뒤 fetch하고 — 기본 브랜치·진행 중 merge/rebase 없음·추적 파일 깨끗·살아 있는 임대의 미커밋
// 파일 없음일 때만 — ① 뒤처짐(↓N)은 ff-only 앞당김 ② 로컬 커밋이 원격에 다 들어간 갈라짐(git cherry에 + 없음)은 백업 참조
// refs/hc-local-merged/<초>를 남기고 reset --keep ③ 원격에 없는 로컬 커밋(+)은 유예(localSyncGrace) 뒤 원격 백업 가지 push와 출고 레인
// <프로젝트>-auto-land-<sha8> 투입. 커밋은 버리지 않는다. 자동 투입을 못 하면 localsync.tsv 경보 → 손댈 것 local-ahead(opsstate)

import (
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/proc"
)

const (
	localSyncEvery = 150 * time.Second
	localSyncGrace = 15 * time.Minute // 마지막 로컬 커밋 뒤 — 방금 사람이 만드는 커밋은 건드리지 않는다
)

func localSyncStamp() string  { return DATA + "/localsync.at" }  // 「<마지막 초>\t<착지 장부 crc>」
func localSyncAlerts() string { return DATA + "/localsync.tsv" } // 경보 줄 「프로젝트\t폴더\t개수\t까닭\t뒤처짐\t미커밋」(옛 판은 앞 4칸)

// localSyncTick: 바퀴마다 — 쿨다운이 지났거나 착지 장부가 바뀌었으면 이 기계 repo 줄의 메인 폴더를 하나씩 맞추고 경보를 다시 쓴다
func localSyncTick(now time.Time) {
	if dry {
		return
	}
	led, _ := readFile(landedFile())
	crc := strconv.FormatUint(uint64(crc32.ChecksumIEEE([]byte(led))), 10)
	last, lastCRC := int64(0), ""
	if s, ok := readFile(localSyncStamp()); ok {
		a, b, _ := strings.Cut(strings.TrimSpace(s), "\t")
		last, lastCRC = atoi64(a), b
	}
	if now.Unix()-last < int64(localSyncEvery/time.Second) && crc == lastCRC {
		return
	}
	if err := writeAtomic(localSyncStamp(), fmt.Sprintf("%d\t%s\n", now.Unix(), crc)); err != nil {
		say("로컬 맞춤: 시각을 못 적음(%v) — 이번 바퀴는 건너뜀", err)
		return
	}
	var al []string
	seen := map[string]bool{}
	for _, f := range confRows("repo") {
		if len(f) < 4 || f[2] != LOCAL || seen[f[1]] {
			continue
		}
		seen[f[1]] = true
		msg, a := localSyncRepo(f[1], repoOf(f[1], LOCAL), now)
		if msg != "" {
			say("로컬 맞춤 %s: %s", f[1], msg)
		}
		if a != nil {
			al = append(al, strings.Join([]string{a.Project, a.Dir, strconv.Itoa(a.N), flatTab(a.Why), strconv.Itoa(a.Behind), strconv.Itoa(a.Dirty)}, "\t"))
		}
	}
	text := ""
	if len(al) > 0 {
		text = strings.Join(al, "\n") + "\n"
	}
	if err := writeAtomic(localSyncAlerts(), text); err != nil {
		say("로컬 맞춤: 경보를 못 적음(%v)", err)
	}
}

func flatTab(s string) string { return strings.NewReplacer("\t", " ", "\n", " ").Replace(s) }

func atoi64(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

// localAheadLoad: 상태 한 장 손댈 것 재료(경보 줄 — 옛 판 4칸 줄은 뒤처짐·미커밋 0)
func localAheadLoad() []opsstate.LocalAhead {
	var o []opsstate.LocalAhead
	for _, l := range readLines(localSyncAlerts()) {
		f := strings.Split(l, "\t")
		if len(f) != 4 && len(f) != 6 {
			continue
		}
		a := opsstate.LocalAhead{Project: f[0], Dir: f[1], Why: f[3]}
		a.N, _ = strconv.Atoi(f[2])
		if len(f) == 6 {
			a.Behind, _ = strconv.Atoi(f[4])
			a.Dirty, _ = strconv.Atoi(f[5])
		}
		o = append(o, a)
	}
	return o
}

// localSyncRepo: 메인 폴더 하나. msg는 한 일(조용히 넘긴 것은 빈 값), 경보는 ③을 자동으로 못 했을 때
func localSyncRepo(p, dir string, now time.Time) (string, *opsstate.LocalAhead) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", nil
	}
	g := func(args ...string) (string, int) {
		o, rc := run("git", append([]string{"-C", dir}, args...)...)
		return strings.TrimSpace(o), rc
	}
	if _, rc := g("fetch", "-q", "origin"); rc != 0 {
		return fmt.Sprintf("건너뜀: git fetch 실패(종료 %d)", rc), nil
	}
	remote, b, rc := gitx.DefaultBase(func(quiet bool, args ...string) (string, int) { return g(args...) })
	if rc != 0 || !remote {
		return "", nil
	}
	gd, rc := g("rev-parse", "--absolute-git-dir")
	if rc != 0 {
		return "건너뜀: git 폴더를 못 찾음", nil
	}
	if h, _ := g("symbolic-ref", "-q", "--short", "HEAD"); h != b {
		return "", nil // 기본 브랜치가 아닌 체크아웃 — 사람이 일하는 가지는 건드리지 않는다
	}
	for _, f := range []string{"MERGE_HEAD", "rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD", "REVERT_HEAD"} {
		if _, err := os.Stat(filepath.Join(gd, f)); err == nil {
			return "", nil
		}
	}
	st, rc := g("status", "--porcelain", "--untracked-files=no")
	if rc != 0 {
		return "건너뜀: git status 실패(작업 트리를 모름)", nil
	}
	clean := st == ""
	cnt, rc := g("rev-list", "--left-right", "--count", "HEAD...origin/"+b)
	ab := strings.Fields(cnt)
	if rc != 0 || len(ab) != 2 {
		return "건너뜀: 앞섬·뒤처짐을 못 셈", nil
	}
	ahead, behind := atoi64(ab[0]), atoi64(ab[1])
	if ahead == 0 && behind == 0 {
		return "", nil
	}
	cg, _ := run("git", "-C", dir, "rev-parse", "--git-common-dir")
	if why := localLeaseBusy(dir, absTo(dir, strings.TrimSpace(cg))); why != "" {
		return "", nil // 살아 있는 에이전트가 미커밋 파일을 쥐고 있다 — 다음 바퀴에
	}
	plus := 0
	if ahead > 0 {
		ch, rc := g("cherry", "origin/"+b, "HEAD")
		if rc != 0 {
			return "건너뜀: git cherry 실패", nil
		}
		plus = strings.Count("\n"+ch, "\n+")
	}
	switch {
	case ahead == 0 && clean: // ①
		return localFF(dir, b, g), nil
	case plus == 0 && clean && behind > 0: // ② 로컬 커밋이 모두 원격에 들어갔다(출고 레인 등)
		h, _ := g("rev-parse", "HEAD")
		ref := fmt.Sprintf("refs/hc-local-merged/%d", now.Unix())
		if _, rc := g("update-ref", ref, h); rc != 0 {
			return "건너뜀: 백업 참조를 못 남김", nil
		}
		if o, rc := g("reset", "-q", "--keep", "origin/"+b); rc != 0 {
			return "건너뜀: reset --keep 거절 — " + firstLine(o), nil
		}
		return fmt.Sprintf("이미 원격에 든 로컬 커밋 %d개 정리 — origin/%s 로 맞춤(되돌리기 git -C %s reset --keep %s)", ahead, b, dir, ref), nil
	case plus == 0 || ahead == 0: // 추적 파일 변경이 있어 앞당기지 않음 — 오래 그대로면 손댈 것으로 알린다
		if behind > 0 {
			return "", localDirtyBehind(p, dir, int(behind), g, now)
		}
		return "", nil
	}
	return localShip(p, dir, b, plus, clean, g, now)
}

// localDirtyBehind: 뒤처졌는데 추적 파일 미커밋 변경 때문에 못 앞당김 — 변경 파일의 마지막 수정(지운 파일은 그 폴더 수정 시각)이 유예보다 오래면
// 경보(폴더는 건드리지 않는다), 유예 안이면 조용히(사람이 일하는 중). 변경 목록을 못 읽으면 다음 바퀴에
func localDirtyBehind(p, dir string, behind int, g func(...string) (string, int), now time.Time) *opsstate.LocalAhead {
	top, rc := g("rev-parse", "--show-toplevel")
	if rc != 0 {
		return nil
	}
	o, rc := g("diff", "--name-only", "--no-renames", "-z", "HEAD")
	if rc != 0 {
		return nil
	}
	n, last := 0, time.Time{}
	for _, f := range strings.Split(o, "\x00") {
		if f == "" {
			continue
		}
		n++
		st, err := os.Stat(filepath.Join(top, f))
		if err != nil {
			st, err = os.Stat(filepath.Dir(filepath.Join(top, f)))
		}
		if err == nil && st.ModTime().After(last) {
			last = st.ModTime()
		}
	}
	if n == 0 || now.Sub(last) < localSyncGrace {
		return nil
	}
	when := "모름"
	if !last.IsZero() {
		when = last.Format("2006-01-02 15:04")
	}
	return &opsstate.LocalAhead{Project: p, Dir: dir, Behind: behind, Dirty: n,
		Why: fmt.Sprintf("추적 파일 미커밋 변경 %d개(마지막 수정 %s)로 origin 앞당김을 건너뜀 — 커밋하거나 치우면 자동으로 앞당김", n, when)}
}

// localShip: ③ 원격에 없는 로컬 커밋 — 유예 뒤 백업 push와 출고 레인 투입(못 하면 경보)
func localShip(p, dir, b string, plus int, clean bool, g func(...string) (string, int), now time.Time) (string, *opsstate.LocalAhead) {
	alert := func(why string) (string, *opsstate.LocalAhead) {
		return "", &opsstate.LocalAhead{Project: p, Dir: dir, N: plus, Why: why}
	}
	ct, rc := g("log", "-1", "--format=%ct", "HEAD")
	if rc != 0 {
		return alert("마지막 커밋 시각을 못 읽음")
	}
	if now.Sub(time.Unix(atoi64(ct), 0)) < localSyncGrace {
		return "", nil
	}
	if !clean {
		return alert("추적 파일에 커밋 안 된 변경이 섞여 자동 출고하지 않음")
	}
	h, _ := g("rev-parse", "HEAD")
	if len(h) < 8 {
		return alert("HEAD를 못 읽음")
	}
	name := localLaneName(p, h[:8])
	for _, r := range qRows() {
		if r.F(qProj) != p || !strings.Contains(r.F(qName), "-auto-land-") {
			continue
		}
		if e := r.F(qEnd); e == "" || e == "-" {
			return "", nil // 출고 레인이 아직 도는 중
		}
		if r.F(qName) == name {
			return alert("출고 레인 " + name + " 이 끝났는데(" + r.F(qEnd) + ") 커밋이 아직 원격에 없다")
		}
	}
	br := "lane/" + p + "-local-ahead-" + h[:8]
	if o, rc := run("git", "-C", dir, "push", "-q", "origin", "HEAD:refs/heads/"+br); rc != 0 {
		return alert("백업 가지 push 실패 — " + firstLine(o))
	}
	log, _ := g("log", "--reverse", "--format=%H %s", "--cherry-pick", "--right-only", "origin/"+b+"...HEAD")
	bf := DATA + "/briefs/auto-land/" + name + ".md"
	if err := os.MkdirAll(filepath.Dir(bf), 0o755); err != nil {
		return alert("출고 지시문 폴더를 못 만듦")
	}
	if err := writeAtomic(bf, localBrief(p, dir, b, br, log)); err != nil {
		return alert("출고 지시문을 못 씀")
	}
	if o, rc := run(SELF, "add", "--name", name, "--project", p, "--brief", bf, "--priority", "높음"); rc != 0 {
		return alert("출고 레인을 대기열에 못 넣음 — " + firstLine(o))
	}
	return fmt.Sprintf("원격에 없는 로컬 커밋 %d개 — 백업 %s push, 출고 레인 %s 투입", plus, br, name), nil
}

var laneBad = regexp.MustCompile(`[^a-z0-9_-]+`)

// localLaneName: <프로젝트>-auto-land-<sha8> — 레인 이름 꼴(a-z 0-9 _ -, 32자)에 맞게 프로젝트 쪽을 줄인다
func localLaneName(p, sha8 string) string {
	q := strings.Trim(laneBad.ReplaceAllString(strings.ToLower(p), "-"), "-")
	if n := 32 - len("-auto-land-") - len(sha8); len(q) > n {
		q = q[:n]
	}
	return q + "-auto-land-" + sha8
}

func firstLine(s string) string { l, _, _ := strings.Cut(strings.TrimSpace(s), "\n"); return l }

func absTo(dir, p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(dir, p)
}

// localFF: ① 뒤처짐만 — ff-only 앞당김, 됐으면 코드 색인(.codegraph·codegraph가 있으면 짧은 상한)
func localFF(dir, b string, g func(...string) (string, int)) string {
	a, _ := g("rev-parse", "--short", "HEAD")
	o, rc := Cmd{Name: "git", Args: []string{"-C", dir, "merge", "--ff-only", "--no-squash", "--no-overwrite-ignore", "-q", "origin/" + b},
		Err: errMerge, Max: 10 * time.Minute}.Run()
	if rc != 0 {
		return "건너뜀: git이 앞당김을 거절 — " + firstLine(o)
	}
	n, _ := g("rev-parse", "--short", "HEAD")
	if _, err := os.Stat(dir + "/.codegraph"); err == nil {
		if _, err := exec.LookPath("codegraph"); err == nil {
			Cmd{Name: "codegraph", Args: []string{"sync", dir}, Max: 30 * time.Second}.Run()
		}
	}
	return "앞당김 " + a + "→" + n
}

// localLeaseBusy: git 공용 폴더 agent-leases(herdr-hooks 편집 가드)의 임대 가운데 주인이 살아 있고(leaseOwnerAlive) 그 파일에 미커밋 변경(추적 안 됨
// 포함)이 있는 것 — 까닭, 없으면 빈 값. 임대 폴더를 못 읽으면 바쁨으로 본다(건드리지 않는 쪽)
func localLeaseBusy(dir, gd string) string {
	es, err := os.ReadDir(gd + "/agent-leases")
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		return "임대 폴더를 못 읽음"
	}
	for _, e := range es {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(gd + "/agent-leases/" + e.Name() + "/owner")
		if err != nil {
			continue
		}
		f := strings.Split(strings.TrimRight(string(b), "\n"), "\x1f") // sid·pid·시작·aid·이름·때·경로[·리드pid·리드시작](cmd/herdr-hooks own)
		if len(f) < 7 || !leaseOwnerAlive(f) {
			continue
		}
		if o, rc := run("git", "-C", dir, "status", "--porcelain", "--", f[6]); rc != 0 || strings.TrimSpace(o) != "" {
			return "살아 있는 임대 " + f[6]
		}
	}
	return ""
}

// leaseOwnerAlive <임대 칸>: herdr-hooks ownerAlive와 같은 규칙 — 주인(1칸 pid·2칸 시작)이 그 프로세스로 살았거나, 위임 줄(8·9칸)이면
// 맡긴 리드(7칸 pid·8칸 시작)가 살았다. 리드 시작이 빈 줄은 pid 재사용을 못 가려 주인만 본다
func leaseOwnerAlive(f []string) bool {
	if leasePidAlive(f[1], f[2]) {
		return true
	}
	return len(f) >= 9 && f[7] != "" && f[8] != "" && leasePidAlive(f[7], f[8])
}

// leasePidAlive <pid> <시작>: pid가 있고 기록한 때 시작한 그 프로세스인가(herdr-hooks cg.alive·startIs와 같은 판정). 시작 칸은 편집 가드가
// 적는 꼴 — 숫자만이면 리눅스 시작 틱(/proc/<pid>/stat 22칸, 리눅스 Claude 등록부 procStart), 아니면 UTC ps lstart 글자(맥 등록부·psLstart·
// hc-lane 리드 표식)라 이 기계 시간대로 옮겨 proc.StartTime과 견준다. 빈 칸(옛 줄)·ps를 못 읽음은 산 것(임대를 지킨다), 못 푸는 글자는 다름
func leasePidAlive(p, st string) bool {
	pid, err := strconv.Atoi(strings.TrimSpace(p))
	if err != nil || pid <= 1 || !proc.Alive(pid) {
		return false
	}
	st = strings.Join(strings.Fields(st), " ")
	if st == "" {
		return true
	}
	if strings.Trim(st, "0123456789") == "" {
		if t, ok := leaseStartTicks(pid); ok {
			return t == st
		}
	}
	now, err := proc.StartTime(pid)
	if err != nil {
		return true
	}
	loc := proc.FromUTC(st)
	return loc != "" && proc.SameStart(loc, now, nil)
}

// leaseStartTicks: /proc/<pid>/stat의 시작 틱 — comm(2칸)에 공백·괄호가 들 수 있어 마지막 ')' 뒤로 센다(3칸이 첫째라 20번째).
// 못 읽으면(맥·없는 pid·권한) ok=false
func leaseStartTicks(pid int) (string, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", false
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return "", false
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 20 || f[19] == "" || strings.Trim(f[19], "0123456789") != "" {
		return "", false
	}
	return f[19], true
}

// localBrief: 출고 레인 지시문 — 레인 작업 트리(origin/<기본> 기준)에 백업 가지의 미반영 커밋을 차례로 cherry-pick
func localBrief(p, dir, b, br, log string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# 로컬 미출고 커밋 자동 출고 — %s\n\n", p)
	fmt.Fprintf(&sb, "보고는 한국어로 작성한다. 무인 레인이므로 사용자 질문 도구를 호출하지 않는다. 새 hc-fill 대기열 레인을 만들지 않는다.\n\n")
	fmt.Fprintf(&sb, "제어 기계 메인 폴더(%s)의 기본 브랜치 %s 에 원격에 없는 로컬 커밋이 남아 hc-fill이 원격 백업 가지 `%s` 로 올리고 이 레인을 넣었다.\n", dir, b, br)
	sb.WriteString("메인 폴더는 고치지 않는다 — 출고가 착지하면 hc-fill이 다음 바퀴에 그 폴더를 원격에 맞춘다.\n\n## 할 일\n")
	fmt.Fprintf(&sb, "1. `git fetch origin refs/heads/%s` 뒤, 아래 커밋을 차례대로(위가 먼저) `git cherry-pick -x <sha>` 한다.\n", br)
	sb.WriteString("2. 충돌은 양쪽 내용을 살려 푼다. 이미 원격에 같은 변경이 있으면 그 커밋은 `git cherry-pick --skip` 하고 보고에 적는다.\n")
	sb.WriteString("3. 저장소 검증(`.claude/herdr-verify.sh`가 있으면 그것)을 통과시킨 뒤 완료를 보고한다. 커밋을 버리거나 강제 push하지 않는다.\n\n## 커밋(원격 미반영)\n")
	for _, l := range lines(log) {
		fmt.Fprintf(&sb, "- %s\n", l)
	}
	return sb.String()
}
