package main

// NAS 단계(nas.go·nasretention.go·nasref.go) — 가짜 rclone(runner 대역: 「fake:<경로>」를 시험 폴더 nas/<경로>로 읽고 쓴다)·가짜 lsof·
// 가짜 hc-lane·가짜 git(문서 참조). 대역이 흉내 내는 실제 꼴(2026-11-29 rclone v1.76 로컬 폴더·git 2.x로 확인): lsjson은 Path·Name·Size·
// ModTime·IsDir 배열, 없는 폴더·파일은 종료 3, hashsum sha256 --download는 「<hex>  <이름>」, delete --files-from-raw는 목록의 없는
// 경로를 넘긴다, git grep -h -o는 「.qa/<날짜>」 줄만(하나도 없으면 종료 1, 틀린 리비전 128)

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeNas struct {
	root          string
	down, corrupt bool
	lsofFail      bool
	guard         []string // 지킴이(hc-launchd-guard 대역)를 부른 인자
	sdrun         []string // systemd-run 대역을 부른 인자
	sdrunRes      result   // 그 대역의 답
	held          []string
	calls         []string
	reports       []string            // 상태|이름|키|글
	grep          map[string][]string // 클론 → 문서가 가리키는 날짜
	gitFail       bool
}

func (f *fakeNas) loc(p string) string {
	if s, ok := strings.CutPrefix(p, "fake:"); ok {
		return filepath.Join(f.root, s)
	}
	return p
}

func (f *fakeNas) run(_ time.Duration, _ []string, name string, args ...string) result {
	switch filepath.Base(name) {
	case "hc-lane": // report <상태> - <글> --name <이름> --key <키>
		f.reports = append(f.reports, args[1]+"|"+args[5]+"|"+args[7]+"|"+args[3])
		return result{}
	case "guard":
		f.guard = append(f.guard, strings.Join(args, " "))
		return result{}
	case "systemd-run":
		f.sdrun = append(f.sdrun, strings.Join(args, " "))
		return f.sdrunRes
	case "lsof":
		if f.lsofFail {
			return result{rc: 1}
		}
		out := fmt.Sprintf("p%d\nfcwd\nn/\n", os.Getpid())
		for _, h := range f.held {
			out += "p1\nfcwd\nn" + h + "\n"
		}
		return result{out: out}
	case "git": // -C <클론> <명령> …
		return f.git(args[1], args[2:])
	case "rclone":
	default:
		return result{rc: 1}
	}
	f.calls = append(f.calls, strings.Join(args, " "))
	if f.down {
		return result{rc: 1, errs: "CRITICAL: Failed to create file system: couldn't initialize SMB"}
	}
	var pos []string
	flags := map[string]string{}
	for i := 1; i < len(args); i++ {
		switch a := args[i]; a {
		case "--exclude", "--max-depth", "--files-from-raw", "--contimeout", "--timeout", "--retries", "--low-level-retries":
			flags[a], i = args[i+1], i+1
		default:
			if strings.HasPrefix(a, "-") {
				flags[a] = "1"
			} else {
				pos = append(pos, a)
			}
		}
	}
	missing := result{rc: 3, errs: "ERROR : error listing: directory not found"}
	switch args[0] {
	case "lsjson":
		return f.lsjson(f.loc(pos[0]), flags)
	case "hashsum":
		b, err := os.ReadFile(f.loc(pos[1]))
		if err != nil {
			return missing
		}
		s := sha256.Sum256(b)
		return result{out: hex.EncodeToString(s[:]) + "  " + filepath.Base(pos[1]) + "\n"}
	case "cat":
		b, err := os.ReadFile(f.loc(pos[0]))
		if err != nil {
			return missing
		}
		return result{out: string(b)}
	case "copyto":
		dst := f.loc(pos[1])
		os.MkdirAll(filepath.Dir(dst), 0o755)
		b, _ := os.ReadFile(pos[0])
		os.WriteFile(dst, b, 0o644)
		return result{}
	case "copy":
		src, dst := pos[0], f.loc(pos[1])
		ents, _ := os.ReadDir(src)
		os.MkdirAll(dst, 0o755)
		for _, e := range ents {
			to := filepath.Join(dst, e.Name())
			if _, err := os.Stat(to); err == nil && flags["--ignore-existing"] != "" {
				continue
			}
			b, _ := os.ReadFile(filepath.Join(src, e.Name()))
			if f.corrupt && strings.HasSuffix(to, ".tar") {
				b[0] ^= 1
			}
			os.WriteFile(to, b, 0o644)
		}
		return result{}
	case "delete":
		b, _ := os.ReadFile(flags["--files-from-raw"])
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			os.Remove(filepath.Join(f.loc(pos[0]), l))
		}
		return result{}
	}
	return result{rc: 1}
}

func (f *fakeNas) lsjson(base string, flags map[string]string) result {
	if _, err := os.Stat(base); err != nil {
		return result{rc: 3, errs: "ERROR : error listing: directory not found"}
	}
	type ent struct {
		Path, Name string
		Size       int64
		ModTime    time.Time
		IsDir      bool
	}
	es := []ent{}
	filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(base, p)
		if err != nil || rel == "." {
			return nil
		}
		if flags["--exclude"] == "/#recycle/**" && strings.HasPrefix(rel, "#recycle") {
			return fs.SkipDir
		}
		st, _ := os.Stat(p)
		if !(flags["--files-only"] != "" && d.IsDir()) {
			es = append(es, ent{filepath.ToSlash(rel), d.Name(), st.Size(), st.ModTime(), d.IsDir()})
		}
		if d.IsDir() && flags["-R"] == "" {
			return fs.SkipDir
		}
		return nil
	})
	b, _ := json.Marshal(es)
	return result{out: string(b)}
}

func (f *fakeNas) git(dir string, args []string) result {
	f.calls = append(f.calls, "git "+dir+" "+strings.Join(args, " "))
	switch args[0] {
	case "fetch":
		if f.gitFail {
			return result{rc: 1, errs: "fatal: unable to access"}
		}
	case "remote":
		return result{out: "git@example.com:x/y.git\n"}
	case "for-each-ref":
		return result{out: "refs/remotes/origin/main\n"}
	case "grep":
		if args[len(args)-1] != "origin/main" {
			return result{rc: 128}
		}
		out := ""
		for _, d := range f.grep[dir] {
			out += ".qa/" + d + "\n"
		}
		if out == "" {
			return result{rc: 1}
		}
		return result{out: out}
	}
	return result{}
}

func newTestNas(t *testing.T) (*nasCtx, *fakeNas, string) {
	T := t.TempDir()
	f := &fakeNas{root: T + "/nas", grep: map[string][]string{}}
	os.MkdirAll(T+"/nas/share", 0o755)
	c := &nasCtx{remote: "fake", share: "share", machine: "m1", host: "m1", repos: []string{"repo"},
		localDays: 7, maxGB: 50, copyDays: 14, qaDays: 60, archiveDays: 180, toolsKeep: 3, quotaGB: 2048, quotaPct: 85,
		now: time.Now(), r: f.run, rclone: "rclone", lane: "hc-lane", state: T + "/state", home: T + "/home", lsofLimit: time.Minute,
		refsRead: true, refRepos: map[string]string{"r": "/clone/r", "s": "/clone/s"}, refs: map[string]map[string]bool{}}
	return c, f, T
}

func putAged(t *testing.T, p, body string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	os.Chtimes(p, at, at)
}

const day = 24 * time.Hour

// oldQA: <home>/work/<repo>/.qa/<date>/ 안에 파일 둘(오래됨)
func oldQA(t *testing.T, c *nasCtx, repo, date string) string {
	d := filepath.Join(c.home, "work", repo, ".qa", date)
	putAged(t, d+"/a.log", "a-"+date, 30*day)
	putAged(t, d+"/sub/b.txt", "b-"+date, 30*day)
	at := time.Now().Truncate(day).Add(-30 * day) // 다시 만들어도 같은 mtime = 같은 tar 체크섬(초 경계를 넘으면 TestNasArchiveNormal이 흔들렸다)
	for _, p := range []string{d + "/a.log", d + "/sub/b.txt", d + "/sub", d} {
		os.Chtimes(p, at, at)
	}
	return d
}

func TestNasArchiveNormal(t *testing.T) {
	c, f, T := newTestNas(t)
	d := oldQA(t, c, "repo", "2026-01-01")
	if c.archiveQA() {
		t.Fatal("실패로 봄")
	}
	nas := T + "/nas/share/qa/repo/m1/"
	for _, n := range []string{"2026-01-01.tar", "2026-01-01.tar.sha256", "2026-01-01.files.sha256"} {
		if _, err := os.Stat(nas + n); err != nil {
			t.Fatalf("NAS에 %s 없음 %v", n, f.calls)
		}
	}
	if exists(d) {
		t.Fatal("로컬을 안 지움")
	}
	// A는 제 등록부(.catalog/hc-sweep-<기계>.tsv)에 한 줄 — C가 읽는 꼴 그대로(옮긴날 오늘, NAS경로는 tar, 체크섬목록은 .files.sha256)
	cat, _ := os.ReadFile(T + "/nas/share/.catalog/hc-sweep-m1.tsv")
	units := map[string]*catUnit{}
	if err := c.parseCatalog("hc-sweep-m1.tsv", string(cat), units); err != nil || !strings.HasPrefix(string(cat), catalogHead+"\n") ||
		units["qa/repo/m1/2026-01-01.tar"] == nil || units["qa/repo/m1/2026-01-01.tar"].sum != "qa/repo/m1/2026-01-01.files.sha256" ||
		!strings.HasSuffix(strings.TrimSpace(string(cat)), "\t"+c.today()) {
		t.Fatalf("등록부: %v %q", err, cat)
	}
	tsv, _ := os.ReadFile(filepath.Join(c.home, "work/repo/.qa/NAS-ARCHIVE.tsv"))
	ls := strings.Split(strings.TrimSpace(string(tsv)), "\n")
	if len(ls) != 2 || !strings.HasPrefix(ls[0], "# 되살리기: rclone copy fake:share/<NAS경로>") ||
		!strings.HasPrefix(ls[1], d+"\tqa/repo/m1/2026-01-01.tar\t") || !strings.HasSuffix(ls[1], "\tqa/repo/m1/2026-01-01.files.sha256\t"+c.today()) {
		t.Fatalf("NAS-ARCHIVE.tsv: %q", tsv)
	}
	// 되살리기: tar.sha256 대조 → tar -xf → files.sha256 대조(진짜 도구로)
	out := filepath.Join(T, "restore")
	os.MkdirAll(out, 0o755)
	sh := "cd " + nas + " && shasum -a 256 -c 2026-01-01.tar.sha256 && tar -xf 2026-01-01.tar -C " + out +
		" && cd " + out + "/2026-01-01 && shasum -a 256 -c " + nas + "2026-01-01.files.sha256"
	if b, err := exec.Command("sh", "-c", sh).CombinedOutput(); err != nil {
		t.Fatalf("되살리기 실패: %v %s", err, b)
	}
	if b, _ := os.ReadFile(out + "/2026-01-01/sub/b.txt"); string(b) != "b-2026-01-01" {
		t.Fatalf("되살린 내용: %q", b)
	}
	// 같은 날짜를 다시 만들어도(앞 바퀴가 올리고 못 지운 꼴) 같은 체크섬이면 덮지 않고 지운다
	d2 := oldQA(t, c, "repo", "2026-01-01")
	if c.archiveQA() || exists(d2) {
		t.Fatal("같은 tar가 이미 있는데 안 지움")
	}
}

// .qa 바로 아래 날짜 아닌 폴더도 한 단위로 — 안쪽 나이만 보고 archive/<기계>/<저장소>/.qa/<이름>.tar로. 낱개 파일은 안 건드림
func TestNasArchiveNonDate(t *testing.T) {
	c, f, T := newTestNas(t)
	qa := filepath.Join(c.home, "work/repo/.qa")
	old := oldQA(t, c, "repo", "_archive")
	fresh := oldQA(t, c, "repo", "archive-lanes")
	putAged(t, fresh+"/new.log", "n", 2*day) // 안쪽이 7일 안
	putAged(t, qa+"/NOTE.txt", "x", 400*day)
	hidden := oldQA(t, c, "repo", ".omc") // 숨은 도구 폴더(2026-11-29 실측에서 한 저장소의 .qa/.omc가 후보에 잡혔다)
	if c.archiveQA() {
		t.Fatalf("실패로 봄: %v", f.calls)
	}
	nas := T + "/nas/share/archive/m1/repo/.qa/"
	for _, n := range []string{"_archive.tar", "_archive.tar.sha256", "_archive.files.sha256"} {
		if !exists(nas + n) {
			t.Fatalf("NAS에 %s 없음: %v", n, f.calls)
		}
	}
	if exists(old) || !exists(fresh) || !exists(qa+"/NOTE.txt") || !exists(hidden) || exists(T+"/nas/share/qa") {
		t.Fatal("날짜 아닌 오래된 폴더만 옮기고, 7일 안 된 폴더·낱개 파일·숨은 폴더는 그대로, qa/에는 안 올림")
	}
	tsv, _ := os.ReadFile(qa + "/NAS-ARCHIVE.tsv")
	if !strings.Contains(string(tsv), old+"\tarchive/m1/repo/.qa/_archive.tar\t") || !strings.Contains(string(tsv), "\tarchive/m1/repo/.qa/_archive.files.sha256\t") {
		t.Fatalf("NAS-ARCHIVE.tsv: %q", tsv)
	}
	if cat, _ := os.ReadFile(T + "/nas/share/.catalog/hc-sweep-m1.tsv"); !strings.Contains(string(cat), "\tshare/archive/m1/repo/.qa/_archive.tar\t") {
		t.Fatalf("날짜 아닌 폴더도 제 등록부에: %q", cat)
	}
	b, _ := os.ReadFile(nas + "_archive.tar.sha256")
	if !strings.HasSuffix(string(b), "  _archive.tar\n") {
		t.Fatalf("tar.sha256 꼴: %q", b)
	}
}

func TestNasArchiveMismatchKeeps(t *testing.T) {
	c, f, _ := newTestNas(t)
	d := oldQA(t, c, "repo", "2026-01-01")
	f.corrupt = true
	c.archiveQA()
	if !exists(d) || len(f.reports) != 1 || !strings.HasPrefix(f.reports[0], "막힘|hc-nas-verify|") {
		t.Fatalf("대조 불일치인데 지움 또는 알림 없음: %v", f.reports)
	}
	// NAS에 다른 내용의 같은 이름이 있으면(이번엔 망가뜨리지 않음) 덮지도 지우지도 않고, 그 후보만 건너뛰고 다음 후보는 올린다(감사 낮음 4)
	f.corrupt = false
	d2 := oldQA(t, c, "repo", "2026-01-02")
	c.archiveQA()
	if !exists(d) || len(f.reports) != 2 || !strings.Contains(f.reports[1], "같은 이름") || exists(d2) {
		t.Fatalf("다른 체크섬의 같은 이름 — 그것만 남기고 다음 후보는 올림: %v 다음 후보 남음=%v", f.reports, exists(d2))
	}
}

// lsof를 못 보면 실패로 세지 않되 그날 표식도 안 쓴다(감사 낮음 5 — 그날 A가 통째로 빠졌다)
func TestNasLsofFailRetry(t *testing.T) {
	c, f, _ := newTestNas(t)
	d := oldQA(t, c, "repo", "2026-01-01")
	f.lsofFail = true
	if c.round() || !exists(d) || c.doneToday("nas-day") {
		t.Fatal("lsof 실패: 실패 아님·안 지움·그날 표식 없음이어야")
	}
	f.lsofFail, c.retry = false, false
	if c.round() || exists(d) || !c.doneToday("nas-day") {
		t.Fatal("다음 바퀴에 올리고 그날 표식")
	}
}

// 쓸기 바퀴는 지킴이로 「self --nas」만 띄우고 기다리지 않는다 — 그날 끝났으면 안 띄움, 지킴이·systemd-run 둘 다 없으면 건너뜀(감사 중간 3)
func TestNasKick(t *testing.T) {
	t.Setenv("HC_LANE_MACHINE", "")
	t.Setenv("HC_SWEEP_TAILSCALE", "off")
	c, f, T := newTestNas(t)
	c.machine = "" // 쓸기 바퀴의 kick은 run() 전이라 이름을 아직 안 구했다(newNasCtx) — 이름을 모르면 「기계 이 기계」 대신 조각을 뺀다
	guard := T + "/bin/guard"
	putAged(t, guard, "#!/bin/sh\n", 0)
	os.Chmod(guard, 0o755)
	for i := 0; i < 3; i++ { // 둘 다 없으면 실패로 세어 세 번째에 hc-nas-fail 한 번(감사 atp9s5y 낮음 3)
		c.kick(T+"/bin/없음", "", "/x/hc-sweep")
	}
	if len(f.reports) != 1 || !strings.Contains(f.reports[0], "|hc-nas-fail|") || !strings.Contains(f.reports[0], "hc-launchd-guard·systemd-run이 곁에 없어") ||
		!strings.Contains(f.reports[0], "NAS 단계(fake:share)가 3번") {
		t.Fatalf("둘 다 없음 알림: %v", f.reports)
	}
	c.kick(guard, "/usr/bin/systemd-run", "/x/hc-sweep")
	want := "--log " + c.state + "/nas.log hc-sweep-nas -- /x/hc-sweep --nas"
	if len(f.guard) != 1 || f.guard[0] != want || len(f.sdrun) != 0 {
		t.Fatalf("지킴이가 있으면 지킴이(systemd-run 안 부름): %q %q", f.guard, f.sdrun)
	}
	c.markToday("nas-day")
	c.kick(guard, "", "/x/hc-sweep")
	if len(f.guard) != 1 || len(f.calls) != 0 {
		t.Fatalf("그날 끝났으면 안 띄움·쓸기 바퀴는 rclone을 안 부름: %v %v", f.guard, f.calls)
	}
}

// 리눅스(systemd 사용자 타이머로 hc-sweep을 돌고 지킴이 없음)는 systemd-run 사용자 단위로 띄운다. 같은 이름 단위가 살아 있어 거절되면
// 지킴이의 「살아 있으면 안 띄움」과 같으니 연속을 건드리지 않는다. 거절 글은 systemd 원본 그대로(종료 1): 새 판 src/core/unit.c
// 「Unit %s was already loaded or has a fragment file.」, 옛 판(v249) dbus-manager.c 「Unit %s already exists.」 — run.c가
// 「Failed to start transient service unit: 」을 앞에 붙인다. 다른 실패는 그 기계에서 늘 같아 센다(감사 atp9yiw 중간 1)
func TestNasKickSystemd(t *testing.T) {
	t.Setenv("HC_LANE_MACHINE", "linux-box")
	c, f, T := newTestNas(t)
	c.machine = "" // kick 갈래 실패 알림도 기계 이름을 구해 싣는다(2026-11-30 ht-alert-smalls — 리눅스 워커에서 「기계 이 기계」)
	sd := "/usr/bin/systemd-run"
	log := c.state + "/nas.log"
	for i := 0; i < 3; i++ {
		c.kick(T+"/bin/없음", sd, "/x/hc-sweep")
	}
	if len(f.sdrun) != 3 || len(f.reports) != 0 || len(f.guard) != 0 ||
		!strings.HasPrefix(f.sdrun[0], "--user --unit=hc-sweep-nas --collect --quiet -p StandardOutput=append:"+log+" -p StandardError=append:"+log+" ") ||
		!strings.Contains(f.sdrun[0], " --setenv=HC_LANE_MACHINE=linux-box ") || !strings.HasSuffix(f.sdrun[0], " /x/hc-sweep --nas") {
		t.Fatalf("systemd-run 인자·실패로 안 셈: %q %v", f.sdrun, f.reports)
	}
	other := result{rc: 1, errs: "Failed to connect to bus: No medium found\n"}
	kick := func(n int, res result) {
		f.sdrunRes = res
		for i := 0; i < n; i++ {
			c.kick(T+"/bin/없음", sd, "/x/hc-sweep")
		}
	}
	kick(1, other) // 다른 실패 하나(연속 1) 뒤 「이미 도는 중」만 이어지면 연속은 그대로(늘지도 줄지도 않음), 그날 표식은 도는 단위가 끝나며 찍는다
	for _, why := range []string{
		"Failed to start transient service unit: Unit hc-sweep-nas.service was already loaded or has a fragment file.",
		"Failed to start transient service unit: Unit hc-sweep-nas.service already exists.",
	} {
		rd, w, _ := os.Pipe()
		o := os.Stdout
		os.Stdout = w
		got := make(chan []byte)
		go func() { b, _ := io.ReadAll(rd); got <- b }()
		kick(3, result{rc: 1, errs: why + "\n"})
		os.Stdout = o
		w.Close()
		out := string(<-got)
		if len(f.reports) != 0 || nasStreak(c) != "1" || c.doneToday("nas-day") || strings.Count(out, "NAS 단계: 이미 도는 중(systemd 사용자 단위 hc-sweep-nas.service") != 3 || strings.Contains(out, "미룸") {
			t.Fatalf("이미 도는 중은 실패로 안 셈·연속 그대로·그날 표식 없음: %q %v 연속=%q %q", why, f.reports, nasStreak(c), out)
		}
	}
	kick(2, other) // 다른 까닭이 (이미 도는 중을 사이에 두고도) 세 번째면 hc-nas-fail 한 번
	if len(f.reports) != 1 || !strings.Contains(f.reports[0], "|hc-nas-fail|") || !strings.Contains(f.reports[0], "systemd-run으로 A·C를 못 띄움: 종료 1 Failed to connect to bus") || len(f.sdrun) != 12 ||
		!strings.Contains(f.reports[0], "NAS 단계(fake:share, 기계 linux-box)가 3번") {
		t.Fatalf("다른 까닭의 실패는 센다: %v %d", f.reports, len(f.sdrun))
	}
}

// nasStreak: 실패 연속 표식(<상태>/nas-fail 「<횟수><탭><처음><탭><보냄>」)의 횟수, 없으면 「」
func nasStreak(c *nasCtx) string {
	b, _ := os.ReadFile(c.state + "/nas-fail")
	return strings.Split(string(b), "\t")[0]
}

// 실패 연속은 실패마다 하나 늘고 A·C가 run()에서 끝까지 성공했을 때만 지운다(지휘 t3yx 결정, 감사 atpa2wj 중간 1 — 「이미 도는 중」이
// 지우면 리눅스에서 오래 도는 단위 안 run() 실패가 영영 1에 머물렀다)
func TestNasStreakRunOnly(t *testing.T) {
	t.Setenv("HC_LANE_MACHINE", "m1")
	c, f, T := newTestNas(t)
	c.host = "" // C 없이 A만
	sd, none := "/usr/bin/systemd-run", T+"/bin/없음"
	alive := result{rc: 1, errs: "Failed to start transient service unit: Unit hc-sweep-nas.service was already loaded or has a fragment file.\n"}
	f.down = true
	for i := 0; i < 3; i++ { // 띄움 → 다음 바퀴 이미 도는 중 → 단위 안 run() 실패
		f.sdrunRes = result{}
		c.kick(none, sd, "/x/hc-sweep")
		f.sdrunRes = alive
		c.kick(none, sd, "/x/hc-sweep")
		oldQA(t, c, "repo", "2026-01-01")
		c.run()
	}
	if len(f.reports) != 1 || !strings.Contains(f.reports[0], "|hc-nas-fail|") || !strings.Contains(f.reports[0], "3번 잇달아 실패(NAS 안 닿음·rclone 실패") {
		t.Fatalf("띄움·이미 도는 중 사이의 run() 실패 세 번 → 알림 한 번: %v 연속=%q", f.reports, nasStreak(c))
	}
	c.kick(none, sd, "/x/hc-sweep") // 이미 도는 중만 계속 — 연속 그대로
	c.kick(none, sd, "/x/hc-sweep")
	f.down, f.lsofFail = false, true // lsof를 못 봐 미룬 바퀴 — 끝까지 성공이 아니라 안 지움(세지도 않음)
	c.run()
	if nasStreak(c) != "3" || len(f.reports) != 1 {
		t.Fatalf("이미 도는 중·미룬 바퀴는 연속 그대로: %q %v", nasStreak(c), f.reports)
	}
	f.lsofFail, c.retry = false, false // run() 성공 한 번 → 연속 0
	c.run()
	if nasStreak(c) != "" || !c.doneToday("nas-day") {
		t.Fatalf("run() 성공이면 연속을 지운다: %q", nasStreak(c))
	}
}

func TestNasArchiveDownKeeps(t *testing.T) {
	c, f, _ := newTestNas(t)
	d := oldQA(t, c, "repo", "2026-01-01")
	f.down = true
	if !c.archiveQA() || !exists(d) {
		t.Fatal("NAS가 안 닿는데 실패로 안 보거나 지움")
	}
}

func TestNasArchiveSkips(t *testing.T) {
	c, f, T := newTestNas(t)
	c.repos = []string{"repo", "other", "wt"}
	young := filepath.Join(c.home, "work/repo/.qa", c.now.AddDate(0, 0, -3).Format("2006-01-02"))
	putAged(t, young+"/x", "x", 30*day) // 이름 날짜가 7일 안
	fresh := oldQA(t, c, "repo", "2026-01-02")
	putAged(t, fresh+"/new.log", "n", 0) // 안쪽이 새로움
	open := oldQA(t, c, "repo", "2026-01-03")
	f.held = []string{open + "/a.log"}
	skipped := oldQA(t, c, "other", "2026-01-04")
	c.skip = []string{"other"}
	wt := oldQA(t, c, "wt", "2026-01-05")
	putAged(t, filepath.Join(c.home, "work/wt/.git"), "gitdir: x", 0)
	c.archiveQA()
	for _, p := range []string{young, fresh, open, skipped, wt} {
		if !exists(p) {
			t.Errorf("건너뛰어야 할 것을 지움: %s", p)
		}
	}
	if es, _ := os.ReadDir(T + "/nas/share/qa"); len(es) != 0 {
		t.Fatalf("올리면 안 되는데 올림: %v", f.calls)
	}
}

func TestNasArchiveDryAndCap(t *testing.T) {
	c, f, _ := newTestNas(t)
	a, b := oldQA(t, c, "repo", "2026-01-01"), oldQA(t, c, "repo", "2026-01-02")
	c.dry = true
	c.archiveQA()
	if !exists(a) || !exists(b) || len(f.calls) != 0 {
		t.Fatalf("dry-run이 rclone을 부르거나 지움: %v", f.calls)
	}
	c.dry, c.maxGB = false, 0 // 상한 0GB — 첫 폴더는 넘어도 올리고 둘째는 다음 날
	c.archiveQA()
	if exists(a) || !exists(b) {
		t.Fatal("상한: 첫 폴더만 올려야 한다")
	}
}

func TestNasCopyExpire(t *testing.T) {
	c, _, _ := newTestNas(t)
	root := filepath.Join(c.home, ".cache/share")
	putAged(t, root+"/old/a", "a", 20*day)
	putAged(t, root+"/new/b", "b", 1*day)
	old := time.Now().Add(-20 * day)
	os.Chtimes(root+"/old", old, old)
	c.dry = true
	c.expireCopies()
	if !exists(root + "/old/a") {
		t.Fatal("dry-run이 지움")
	}
	c.dry = false
	c.expireCopies()
	if exists(root+"/old") || !exists(root+"/new/b") || !exists(root) {
		t.Fatal("오래된 사본·빈 폴더만 지워야 한다")
	}
}

func TestNasRoundOnlyRetentionHost(t *testing.T) {
	c, f, T := newTestNas(t)
	nasTree(t, c, T, "#\n")
	c.repos, c.host = nil, "other"
	if c.round() || len(f.calls) != 0 {
		t.Fatalf("보관 기계가 아닌데 C를 함: %v", f.calls)
	}
	c.host = "m1"
	if c.round() || len(f.calls) == 0 || !c.doneToday("nas-day") {
		t.Fatalf("보관 기계에서 C를 하고 그날 표식: %v", f.calls)
	}
	c2, f2, _ := newTestNas(t)
	f2.down = true
	if !c2.round() || c2.doneToday("nas-day") {
		t.Fatal("실패한 바퀴는 그날 표식을 안 씀(다음 쓸기 바퀴가 다시 띄움)")
	}
}
