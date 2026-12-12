package main

// 터미널 쓸기: 규칙(R1·R2·R3)·보호·닫기 — 셸 판 lib/hc-sweep/sweep.py와 같다

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"herdr-tools/internal/events"
	"herdr-tools/internal/gitx"
)

func utf8Valid(b []byte) bool { return utf8.Valid(b) }

// tri: 파이썬 판의 True·False·키 없음
type tri int

const (
	missing tri = iota
	yes
	no
)

func triOf(b bool) tri {
	if b {
		return yes
	}
	return no
}

// facts: hc get 밖에서 모은 판정 재료(파이썬 판은 같은 dict에 넣었다)
type facts struct {
	worktree, unlanded tri
	tail               *string
	submitted          bool
	wtwhy              string
	detached           bool     // 분리·깨끗한 읽기 전용 작업 트리(detachedClean) — worker가 아니어도 R2로 본다
	peer               peerFact // 동료 터미널(라벨 hc-peer=1)의 주인이 살아 있나(peer_reap.go) — 동료인데 0값이면 roleOf가 원격 동료(생사 모름)로 본다
	balanced           bool     // herdr-balance가 지휘 옆에 붙인 worker로 입증됨 → worker 갈래(balanced.go). 아니면 balwhy가 where 보호 줄에
	balwhy, copywhy    string   // copywhy: 읽기 사본인데 사본에만 있는 것이 없음을 입증 못 한 까닭 — R2·R3 모두 닫지 않음(readcopy.go)
}

// termRole: 터미널 역할 — roleOf 한 곳에서 서로 배타적인 4갈래로 가른다(감사 atps4rc-nii363 — 동료 규칙과 worker 판정이 따로 놀아
// parent 칸이 있는 원격 동료가 worker R2로 닫혔다). 동료(라벨 hc-peer=1)는 parent·hc-lane 라벨과 상관없이 동료 갈래다
type termRole int

const (
	rolePlain      termRole = iota // 그 밖 일반 터미널: R1 → 작업 트리 → 분리 작업 트리면 R2 → R3
	roleWorker                     // 지휘가 띄운 worker(parent 있음) 또는 hc-lane 레인(라벨 hc-lane=1 — hc-fill 레인은 parent가 없다): 작업 트리 → R2 → R3
	rolePeerLocal                  // 이 기계 주인의 동료(peerRule — 주인 살았거나 모르면 보호, 고아면 R2 문턱. 작업 트리는 리드 것)
	rolePeerRemote                 // 주인 생사를 이 기계 목록으로 모르는 동료(다른 기계 주인·주인 칸 없음): 작업 트리 → R3만
)

// roleOf: t의 역할(p는 peerFacts — 동료가 아니면 0값). 동료인데 주인 사실이 없으면(0값) 생사 모름 쪽(rolePeerRemote — R2로 안 닫음)
func roleOf(t map[string]any, p peerFact) termRole {
	switch {
	case str(obj(t, "labels"), "hc-peer") == "1" && p.owner != "" && !p.remote:
		return rolePeerLocal
	case str(obj(t, "labels"), "hc-peer") == "1":
		return rolePeerRemote
	case truthy(t["parent"]) || str(obj(t, "labels"), "hc-lane") == "1":
		return roleWorker
	}
	return rolePlain
}

// isWorker: worker 갈래인가(terminals.go가 레인 착지 정리·R2 재료를 모을지 가른다 — 동료는 라벨로 먼저 빠지니 동료 사실이 필요 없다)
func isWorker(t map[string]any) bool {
	return roleOf(t, peerFact{}) == roleWorker
}

// wtKept: 작업 트리 때문에 남기는 까닭(모르는 까닭이 있으면 붙인다)
func wtKept(f facts) string {
	if f.wtwhy != "" {
		return "작업 트리 남음 — " + f.wtwhy
	}
	return "작업 트리 남음"
}

// judge: (닫을 규칙 또는 "", 남기는 까닭 — --dry-run이 찍는다)
func judge(t map[string]any, f facts, now float64, keep map[string]bool) (string, string) {
	status, isObj := t["status"].(map[string]any)
	role := roleOf(t, f.peer)
	if role == rolePlain && f.balanced {
		role = roleWorker
	}
	name, labels, worker := str(t, "name"), obj(t, "labels"), role == roleWorker
	st := str(status, "state")
	// 착지로 끝난 keep 셸 레인: hc keep이 켜진 레인 터미널은 에이전트가 끝나면 셸로 바뀌어 status 없이 live로 남는다(2026-11-21
	// mini-m4 land-claim-net 13시간). 레인이 제출·착지로 끝났고 작업 트리가 없으면 상태 없음 보호를 풀어 R2로 본다. 사람 keep 목록·
	// 이름 보호·착지 전 커밋은 아래 그대로 막는다. 실제 hc는 대체 셸로 위 argv도 바꾼다(["/bin/zsh","-l"] — 셸 칸 꼴, R-4C01)라
	// 이 경우는 셸 칸 보호도 푼다. 전경이 터미널 자신(쉬는 셸)일 때만 — 그 셸에서 스크립트·bash -c가 돌면 pid가 다르다(R-4A09)
	endedKeep := t["status"] == nil && t["keep"] == true && worker && f.worktree == no && f.submitted && keepShellIdle(t)
	guards := []struct {
		bad bool
		why string
	}{
		{str(t, "state") != "live" || strings.Contains(str(t, "address"), "/"), "live 아님·다른 기계"},
		{(!isObj || !truthy(status["app"])) && !endedKeep, "에이전트 상태 없음"},
		{isObj && st != "idle" && st != "done", "idle·done 아님"},
		{strings.Contains(name, "loop") || strings.HasSuffix(name, "-proxy"), "보호: 이름(loop·-proxy)"},
		{keep[name] || keep[str(t, "address")], "보호: keep 목록"},
		{strings.HasPrefix(name, "lane-watch-") || str(labels, "hc-lane-watch") == "1", "보호: hc-lane 감시"},
		{(truthy(t["where"]) || truthy(labels["where"])) && role == rolePlain, whereWhy(f.balwhy)}, // worker·동료의 where는 herdr-balance 자리
		{truthy(t["shell"]) && !endedKeep, "보호: 셸 칸"},
	}
	for _, g := range guards {
		if g.bad {
			return "", g.why
		}
	}
	created, changed := now, now
	if v, ok := num(t, "created_ms"); ok && v != 0 {
		created = v
	}
	if v, ok := num(t, "status_ms"); ok && v != 0 {
		changed = v
	}
	if role == rolePeerLocal || role == rolePeerRemote { // 동료는 worker·일반 규칙(R1·R2)으로 떨어지지 않는다(peer_reap.go)
		return peerRule(role, f, now, changed)
	}
	turn, turnOK := num(t, "turn")
	if !worker && turnOK && turn == 0 && changed-created < minute && now-created >= float64(lim.r1)*minute {
		return "R1", ""
	}
	if f.worktree != no { // 남은 워크트리이거나 모름
		return "", wtKept(f)
	}
	idle := int((now - changed) / minute)
	why := "worker 아님"
	if worker && f.copywhy != "" {
		// 입증 못 한 읽기 사본: 닫으면 jobDrop이 작업 폴더째 지우니 R2·R3 모두 닫지 않는다(사본에만 있을 수 있는 자료 — readcopy.go)
		return "", fmt.Sprintf("읽기 사본: %s — 사본에만 있을 수 있는 자료라 닫지 않음(R3도), 쉰 지 %d분", f.copywhy, idle)
	}
	if worker || f.detached {
		wait := float64(lim.r2) * minute
		if f.submitted {
			wait = 0
		}
		switch {
		case now-changed < wait:
			why = fmt.Sprintf("쉰 지 %d분(R2 %d분 전)", idle, lim.r2)
		case f.unlanded != no:
			why = "착지 전 커밋(git cherry +) 또는 모름"
		// 받은편지 레인(hc-fill 대기열 up)이라고 따로 남기지 않는다(ht-ctl-smalls — 2026-11-17 sweep-rename 보호를 지움): 되돌려 주기는
		// 레인 기계의 보고 파일을 읽어(hc-fill inbFix) 터미널이 닫혀도 다 쓴 보고는 그대로 가고, 이 기계 대기열만 봐서 대기열 기계에서 도는
		// 레인에만 먹었다(워커 레인·제어 기계를 넘긴 뒤의 지휘 기계 레인은 못 받음 — 다른 hc-fill 레인과 같은 대우로 맞춘다)
		case f.tail == nil || busyRe.MatchString(*f.tail):
			why = "배경 실행 흔적·화면 못 읽음"
		default:
			return "R2", ""
		}
	}
	if now-changed >= float64(lim.r3)*minute {
		return "R3", ""
	}
	return "", fmt.Sprintf("%s, 쉰 지 %d분(R3 %s 전)", why, idle, lim.r3Text())
}

// keepShellIdle: 전경이 셸이고 터미널 자신인가(hc()가 남긴 foreground.self — 쉬는 keep 대체 셸)
func keepShellIdle(t map[string]any) bool {
	fg := obj(t, "foreground")
	return shellName(str(fg, "name")) && fg["self"] == true
}

// shellName: 전경 프로그램이 셸인가(hc keep이 잃은 프로그램 대신 띄우는 것)
func shellName(n string) bool {
	switch strings.TrimPrefix(filepath.Base(n), "-") {
	case "zsh", "bash", "sh", "fish", "dash", "ksh":
		return true
	}
	return false
}

// linkedWorktree: cwd가 아직 있는 링크된 git 워크트리인가(.git이 파일). 없어진 폴더·일반 폴더·메인 저장소면 false.
// 모르면(cwd 없음·읽기 오류) true(닫지 않는 쪽). 파일 검사만 한다(launchd의 git은 TCC에 멈춘다)
func linkedWorktree(cwd string) bool {
	if !strings.HasPrefix(cwd, "/") {
		return true
	}
	if _, err := os.Stat(cwd); err != nil {
		return !os.IsNotExist(err)
	}
	for d := filepath.Clean(cwd); ; d = filepath.Dir(d) {
		st, err := os.Lstat(filepath.Join(d, ".git"))
		if err == nil {
			return !st.IsDir()
		}
		if !os.IsNotExist(err) {
			return true
		}
		if d == "/" {
			return false
		}
	}
}

// eventRows: hc-lane events.tsv 줄들(이름 붙은 칸 — events.Cols, 칸 수 그대로). 못 읽으면 err
func eventRows(path string) ([]events.Event, error) {
	if path == "" {
		path = filepath.Join(laneDir, "events.tsv")
	}
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	var rows []events.Event
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if !utf8Valid(sc.Bytes()) {
			return nil, fmt.Errorf("UTF-8 아님")
		}
		rows = append(rows, events.Cols(sc.Text()))
	}
	return rows, sc.Err()
}

// submitted: 그 터미널(주소·이름, 실행 키 칸이 있으면 <주소>@<created_ms>)의 마지막 hc-lane 사건(정리됨 빼고)이 「제출」·「착지」·「주차」인가
// (레인이 제 손을 떠남 — 못 읽으면 false). 주차는 2026-12-02 ht-lane-stop-first부터(레인이 스스로 정리하지 않고 턴만 끝낸다)
func submitted(t map[string]any, path string) bool {
	rows, err := eventRows(path)
	if err != nil {
		return false
	}
	name := dash(str(t, "name"))
	last := ""
	for _, r := range rows { // 옛 꼴(실행 키 없음) 줄도 thisRun으로 이 실행에 묶는다(R-01 — 2020년 제출 줄을 새 실행에 쓰지 않게)
		if r.N > 4 && r.Term == str(t, "address") && r.State != "정리됨" && r.Lane == name && thisRun(t, r) {
			last = r.State
		}
	}
	return last == "제출" || last == "착지" || last == "주차"
}

// thisRun: 사건 줄이 이 터미널의 이 실행 것인가(B03 — 이름은 다시 쓰인다). 실행 키 칸(10째)이 있으면 <주소>@<created_ms>와 같아야
// 하고, 없거나 「-」인 옛 꼴이면 같은 주소이고 그 초가 이 터미널이 생긴 초보다 뒤여야 한다(같은 초는 앞뒤 모호 — R-01). 모르면 false(증거 아님)
func thisRun(t map[string]any, row events.Event) bool {
	created, ok := num(t, "created_ms")
	if !ok || created <= 0 {
		return false
	}
	if row.N >= 10 && row.Run != "-" {
		return row.Run == str(t, "address")+"@"+pyStr(t["created_ms"])
	}
	at, err := time.Parse("2006-01-02T15:04:05Z", row.Time)
	return err == nil && row.N > 2 && row.Term == str(t, "address") && afterCreated(at.Unix(), created)
}

// afterCreated: 초 단위 시각 sec이 created_ms가 든 초보다 뒤인가(같은 초면 앞뒤를 모른다)
func afterCreated(sec int64, created float64) bool {
	return created > 0 && sec > int64(created)/1000
}

// unlanded: cwd 저장소에 origin/main에 없는 커밋이 있나(로컬 origin/main, fetch 안 함). cwd 폴더가 없거나(파일로 확인) 저장소가
// 아니면 false, 그 밖에 판정이 안 되면 true(닫지 않는 쪽). 폴더가 있는데 git이 다른 까닭으로 실패하면(문구에 No such file이 들어도) 모름(E07)
func unlanded(cwd string, r runner) bool {
	if cwd == "" {
		return false
	}
	if _, err := os.Stat(cwd); os.IsNotExist(err) {
		return false
	}
	res := hcGit(r, cwd, 20, "cherry", "origin/main", "HEAD")
	if res.err != nil {
		return true
	}
	if res.rc == 0 {
		for _, l := range strings.Split(res.out, "\n") {
			if strings.HasPrefix(l, "+") {
				return true
			}
		}
		return false
	}
	return !strings.Contains(res.errs, "not a git repository")
}

// screenTail: 화면 마지막 비지 않은 6줄. 못 읽거나 빈 화면이면(읽었다는 근거가 없다 — E08) busyRe에 걸리는 값(닫지 않는 쪽)
func screenTail(address string, r runner) string {
	res := r(40*time.Second, nil, "hc", "read", address)
	if res.err != nil || res.rc != 0 {
		return "still running (화면 못 읽음)"
	}
	var keep []string
	for _, l := range strings.Split(res.out, "\n") {
		if strings.TrimSpace(l) != "" {
			keep = append(keep, l)
		}
	}
	if len(keep) == 0 {
		return "still running (빈 화면 — 모름)"
	}
	if len(keep) > 6 {
		keep = keep[len(keep)-6:]
	}
	return strings.Join(keep, "\n")
}

// landedClean: 링크된 작업 트리(cwd)의 레인이 착지했고 깨끗하면 (메인 저장소, 가지, ""), 아니면 ("", "", 까닭).
// 착지 = git cherry origin/main HEAD에 + 없음 + 착지 증거(이 레인 이름의 hc-lane 사건 착지·제출·완료·판정, 없으면 원격
// refs/hc-landed/<가지>/*). 깨끗함 = status --porcelain --untracked-files=all이 빔(실어 보낸 자료뿐이어도 — carriedOnly). hc-sweep(작업 트리 때문에 터미널을 남김)과
// hc-lane gc(터미널 때문에 작업 트리를 남김)가 서로 기다리던 교착을 푼다(2026-11-21 mini-m6-1 16시간). 모르는 값은 남김.
// 착지 전 커밋(cherry +)이어도 이 레인 자신의 제출·주차 표식이 HEAD를 그대로 쥐었으면 같다(markHeld — ht-lane-stop-first: 레인은 제출·주차 뒤
// 턴만 끝내고 정리는 이 쓸기가 닫은 뒤 한다. clean이 같은 표식을 다시 본다)
func landedClean(t map[string]any, r runner, events string) (string, string, string) {
	cwd, name := str(t, "cwd"), str(t, "name")
	git := func(secs int, args ...string) (string, error) {
		res := hcGit(r, cwd, secs, args...)
		if res.err != nil || res.rc != 0 {
			return "", fmt.Errorf("git %s 실패", args[0])
		}
		return res.out, nil
	}
	out, err := git(20, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return "", "", "모름(" + err.Error() + ")"
	}
	if strings.TrimSpace(out) != "" && !carriedOnly(r, cwd, out) {
		return "", "", "커밋 안 된 변경"
	}
	branch, err := git(20, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		return "", "", "모름(" + err.Error() + ")"
	}
	common, err := git(20, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", "", "모름(" + err.Error() + ")"
	}
	cherry, err := git(20, "cherry", "origin/main", "HEAD")
	if err != nil {
		return "", "", "모름(" + err.Error() + ")"
	}
	if strings.Contains("\n"+cherry, "\n+") {
		if why := markHeld(r, cwd, name, strings.TrimSpace(branch)); why != "" {
			return "", "", "착지 전 커밋(git cherry +) — " + why
		}
		return heldRepo(strings.TrimSpace(branch), common)
	}
	// cherry는 병합 커밋을 보지 않는다(R-201): main에 없는 병합이 HEAD에 있으면 그 충돌 풀이가 main에 들었는지 패치로는 모른다 —
	// 사건·패치 같음은 증거가 아니고, HEAD 자체가 main에 든 표식 커밋의 조상일 때만 착지다
	merges, err := git(20, "rev-list", "--merges", "-n", "1", "origin/main..HEAD")
	if err != nil {
		return "", "", "모름(" + err.Error() + ")"
	}
	merges = strings.TrimSpace(merges)
	if merges != "" && !gitx.ObjID(merges) { // 커밋 이름 하나도 빈 출력도 아닌 꼴 = 모름
		return "", "", "모름(git rev-list 출력 꼴)"
	}
	merged := merges != ""
	branch = strings.TrimSpace(branch)
	rows, err := eventRows(events)
	if err != nil && !os.IsNotExist(err) {
		return "", "", "모름(사건 못 읽음)"
	}
	said := false
	for _, row := range rows {
		if row.N > 4 && row.Lane == name && (row.State == "착지" || row.State == "제출" || row.State == "완료" || row.State == "판정") && thisRun(t, row) && !merged {
			said = true
		}
	}
	if !said { // 원격 표식 refs/hc-landed/<가지>/<UTC 초>: 이 터미널이 생긴 뒤 것만(같은 이름의 옛 레인 표식은 증거 아님 — B03)
		out, err := git(30, "ls-remote", "origin", "refs/hc-landed/"+branch+"/*")
		if err != nil {
			return "", "", "모름(" + err.Error() + ")"
		}
		created, _ := num(t, "created_ms")
		for _, l := range strings.Split(out, "\n") {
			f := strings.Fields(l)
			if len(f) != 2 || !strings.HasPrefix(f[1], "refs/hc-landed/"+branch+"/") {
				continue
			}
			s, err := strconv.ParseInt(strings.TrimPrefix(f[1], "refs/hc-landed/"+branch+"/"), 10, 64)
			if err != nil || !afterCreated(s, created) {
				continue
			}
			// 표식 커밋 C(병합기가 main에 넣은 후보)가 origin/main에 들었고 이 가지의 변경을 담았을 때만 증거(R-01 — 관계없는 커밋의
			// 표식 거름). 병합기는 rebase하니 HEAD가 C의 조상이 아닐 수 있다 — 패치로(cherry C HEAD에 + 없음) 본다
			anc := hcGit(r, cwd, 20, "merge-base", "--is-ancestor", f[0], "origin/main")
			if anc.err != nil || (anc.rc != 0 && anc.rc != 1) {
				return "", "", "모름(git merge-base 실패)"
			}
			if anc.rc == 1 {
				continue
			}
			head := hcGit(r, cwd, 20, "merge-base", "--is-ancestor", "HEAD", f[0])
			if head.err != nil || (head.rc != 0 && head.rc != 1) {
				return "", "", "모름(git merge-base 실패)"
			}
			if head.rc == 0 { // HEAD가 그대로 main에 들었다
				said = true
				continue
			}
			if merged { // 재작성된 병합: 결과 보존을 입증할 자료가 없다
				continue
			}
			in, err := git(20, "cherry", f[0], "HEAD")
			if err != nil {
				return "", "", "모름(" + err.Error() + ")"
			}
			if !strings.Contains("\n"+in, "\n+") {
				said = true
			}
		}
		if !said {
			return "", "", "착지 증거 없음(사건·원격 표식)"
		}
	}
	return heldRepo(branch, common)
}

// heldRepo: (메인 저장소, 가지, "") — git 공통 폴더(common)의 부모가 메인 저장소. 가지·저장소를 모르면 까닭
func heldRepo(branch, common string) (string, string, string) {
	mainRepo := filepath.Dir(strings.TrimSpace(common))
	if branch == "" || !strings.HasPrefix(mainRepo, "/") {
		return "", "", "가지·메인 저장소 모름"
	}
	return mainRepo, branch, ""
}

// keepList: ~/.claude-tasks/keep의 이름·주소. 파일이 없으면 빈 목록, 있는데 못 읽으면 ok=false(그 바퀴는 닫지 않는다 — E12)
func keepList() (map[string]bool, bool) {
	keep := map[string]bool{}
	b, err := os.ReadFile(filepath.Join(tasksDir, "keep"))
	if os.IsNotExist(err) {
		return keep, true
	}
	if err != nil {
		return nil, false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "#") {
			keep[strings.TrimSpace(l)] = true
		}
	}
	return keep, true
}

// sameRun: 닫기 직전 다시 본 g가 판정한 t와 같은 실행이고 상태가 그대로인가(B04 — 주소는 다시 쓰인다). 이름·created_ms·status_ms·
// state live와 판정 때의 상태 꼴이 같아야 한다: 상태가 있었으면 idle·done, 없었으면(착지한 keep 셸 R-3M02) 그대로 없음·keep·같은
// 셸 전경. 이 확인과 hc kill 사이의 재사용은 코어가 실행 조건 kill을 주기 전에는 못 막는다(모델 밖)
func sameRun(t, g map[string]any) bool {
	c1, ok1 := num(t, "created_ms")
	c2, ok2 := num(g, "created_ms")
	s1, _ := num(t, "status_ms")
	s2, _ := num(g, "status_ms")
	st := str(obj(g, "status"), "state")
	shape := t["status"] != nil && (st == "idle" || st == "done")
	if t["status"] == nil {
		fg := str(obj(g, "foreground"), "name")
		shape = g["status"] == nil && g["keep"] == true && keepShellIdle(g) && fg == str(obj(t, "foreground"), "name")
	}
	return ok1 && ok2 && c1 == c2 && s1 == s2 && str(g, "name") == str(t, "name") && str(g, "address") == str(t, "address") &&
		str(g, "state") == "live" && shape
}

// laneEvent: 레인 터미널(라벨 hc-lane=1)이면 events.tsv에 「정리됨」 한 줄(8칸 — 셸 판과 같음)을 적는 함수를 준다. kill 전에 파일을
// 열어 두고(못 열면 ok=false — 닫지 않는다: 닫으면 hc-lane wait가 뜻밖의 종료를 놓친다), 끝남을 확인한 뒤에만 적는다(R-36 — kill이
// 실패했는데 정리됨이 남으면 wait가 그 줄을 끝남으로 소비한다). 레인 아님이면 아무것도 안 하는 함수. 첫 부름만 듣는다:
// done(true)는 적고 닫고, done(false)는 적지 않고 닫는다(그 뒤 부름은 true)
func laneEvent(t map[string]any, why string) (done func(write bool) bool, ok bool) {
	if str(obj(t, "labels"), "hc-lane") != "1" {
		return func(bool) bool { return true }, true
	}
	ev, err := laneEventOf(t, why) // 상한을 못 지키는 사건이면 닫지 않는다(kill 전에 안다)
	if err != nil || os.MkdirAll(laneDir, 0o755) != nil {
		return nil, false
	}
	fh, err := os.OpenFile(filepath.Join(laneDir, "events.tsv"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, false
	}
	return func(write bool) bool {
		if fh == nil {
			return true
		}
		f := fh
		fh = nil
		if !write {
			return f.Close() == nil
		}
		ev.Time = events.UTC(time.Now()) // 시각 칸은 꼴이 같아 검사를 다시 할 까닭이 없다
		_, err := f.WriteString(cleanLine(ev) + "\n")
		return f.Close() == nil && err == nil
	}, true
}

// laneEventOf: 「정리됨」 사건(LineN(8)로 8칸 — 셸 판 꼴). report와 같은 길(events.Event)로 — 칸 안 탭·줄바꿈은 빈칸, 빈 칸은 「-」,
// 기계·터미널·레인 64바이트, 줄 1000바이트(events-named-cols: 옛 판은 이 검사 없이 칸을 그대로 이었다). 지킬 수 없으면 오류
func laneEventOf(t map[string]any, why string) (events.Event, error) {
	machine := os.Getenv("HC_LANE_MACHINE")
	if machine == "" {
		h, _ := os.Hostname()
		machine = strings.SplitN(h, ".", 2)[0]
	}
	turn := ""
	if t["turn"] != nil {
		turn = events.Flat(pyStr(t["turn"]))
	}
	e := events.Event{Time: events.UTC(time.Now()), Machine: machine, Term: str(t, "address"), Lane: str(t, "name"), State: "정리됨",
		Msg: "hc-sweep " + why, Turn: turn}
	// 같은 실행(thisRun)의 가장 늦은 사건(11칸 있음)에서 --to·실행·주인·저장소를 싣는다(ht-alert-sources — 한 문이 앞 사건에서 어림하지
	// 않게). 못 얻으면(사건 파일 못 읽음·그 실행 사건 없음) 빈 칸 — cleanLine이 지금처럼 8칸으로 쓴다
	if rows, err := eventRows(""); err == nil {
		for i := len(rows) - 1; i >= 0; i-- {
			if y := rows[i]; y.N >= 11 && y.State != "정리됨" && y.Lane == e.Lane && thisRun(t, y) {
				e.To, e.Run, e.Owner = y.To, y.Run, y.Owner
				if y.N >= 13 {
					e.Repo = y.Repo
				}
				break
			}
		}
	}
	return e, e.Check()
}

// cleanLine: 「정리됨」 줄 — 같은 실행의 주인을 얻었으면 공용 쓰기(Record, 12·13칸), 못 얻었으면 옛 8칸(LineN(8) — 셸 판 꼴)
func cleanLine(e events.Event) string {
	if e.Owner == "" {
		return e.LineN(8)
	}
	return e.Record()
}

// sameOwner: g가 t와 같은 실행(이름·created_ms가 같음)의 행인가 — 주소는 다시 쓰인다(R-02). 칸이 없으면 모름(false)
func sameOwner(t, g map[string]any) bool {
	c1, ok1 := num(t, "created_ms")
	c2, ok2 := num(g, "created_ms")
	return ok1 && ok2 && c1 == c2 && str(g, "name") == str(t, "name")
}

// closeTerm: 닫기. 「닫힘…」이면 닫힌 것이 확인됨(그때만 부른 쪽이 작업 트리를 정리한다), 「남김…」이면 손대지 않음, 그 밖은 실패·모름.
// q는 settle의 쉼 판정 — 쉼이 아니면(0값 포함) 닫지 않는다(닫는 길이 쉼 판정을 건너뛰지 못하게)
func closeTerm(t map[string]any, why string, q rested) string {
	if q.State != restQuiet {
		return "남김(쉼 판정을 거치지 않음 또는 쉼 아님)"
	}
	address, name, cwd, title := str(t, "address"), str(t, "name"), str(t, "cwd"), str(t, "title")
	sid := dash(q.Sid) // 세션 조회(ps)는 settle이 마지막 확인 앞에서 끝냈다(R-02 — 그동안 주소가 바뀔 수 있다)
	event, ok := laneEvent(t, why)
	if !ok {
		record(address, name, why+" 실패(정리됨 못 씀)", cwd, "-", title)
		return "실패(정리됨 못 씀)"
	}
	defer event(false) // 끝남을 확인하지 못한 길: 적지 않고 닫는다
	if g, err := hc("get", address); err != nil || !sameRun(t, g) {
		return "남김(닫기 직전 다시 보니 실행·상태가 바뀜 또는 모름)"
	}
	if err := record(address, name, why, cwd, sid, title); err != nil { // 종료 의도(정리됨은 끝남을 확인한 뒤)
		return "실패(closed.log 못 씀)"
	}
	if _, err := hc("kill", address); err != nil {
		record(address, name, why+" 실패(kill): "+err.Error(), cwd, "-", title)
		return "실패(kill)"
	}
	finished := false
	for i := 0; i < 30 && !finished; i++ {
		g, err := hc("get", address)
		if isNotFound(err) {
			if !event(true) {
				record(address, name, why+" 실패(정리됨 못 씀)", cwd, "-", title)
				return "실패(정리됨 못 씀)"
			}
			return "닫힘(이미 지워짐)" // 감싸는 실행기가 끝날 때 자기 터미널을 지우기도 한다
		}
		if err != nil { // 망·시간 초과·모르는 답: 닫혔는지 모른다 — 작업 트리 정리로 가지 않는다(B05). 다음 바퀴에 다시 본다
			record(address, name, why+" 모름(kill 뒤 hc get 실패): "+err.Error(), cwd, "-", title)
			return "모름(kill 뒤 hc get 실패)"
		}
		if !sameOwner(t, g) { // 그 주소가 다른 실행 행이 됨: 우리 것이 끝났는지·그 행을 지워도 되는지 모른다(R-02)
			record(address, name, why+" 모름(kill 뒤 주소가 다른 실행)", cwd, "-", title)
			return "모름(kill 뒤 주소가 다른 실행)"
		}
		if finished = str(g, "state") == "finished"; !finished {
			time.Sleep(time.Second)
		}
	}
	if !finished {
		record(address, name, why+" 실패(30초 안에 안 끝남)", cwd, "-", title)
		return "실패(안 끝남)"
	}
	if !event(true) {
		record(address, name, why+" 실패(정리됨 못 씀)", cwd, "-", title)
		return "실패(정리됨 못 씀)"
	}
	if _, err := hc("rm", address); err != nil {
		record(address, name, why+" 실패(rm): "+err.Error(), cwd, "-", title)
		return "실패(rm)"
	}
	return "닫힘"
}
