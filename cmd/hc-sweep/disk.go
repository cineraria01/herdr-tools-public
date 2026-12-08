package main

// 디스크 쓸기: 임시 찌꺼기(go-build*·Test*), 오래 안 쓴 Go 빌드 캐시, 디스크 부족 알림 hc-disk-low

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/atomic"
	"herdr-tools/internal/jobtmp"
	"herdr-tools/internal/opsstate"
)

const gb = 1e9

var hexDir = regexp.MustCompile(`^[0-9a-f]{2}$`)

// hexDDir: Go 캐시 <두 자리 16진>/ 아래 실행 파일 캐시 폴더(<해시>-d — go run·go tool이 만든 실행 파일이 그 안에 든다)
var hexDDir = regexp.MustCompile(`^[0-9a-f]+-d$`)

func lexists(p string) bool { _, err := os.Lstat(p); return err == nil }

// inJob: TMPDIR이 작업별 임시 폴더(표식 .hc-job — 레인·감사·병합기 일꾼 안에서 부름)
func inJob() bool {
	t := os.Getenv("TMPDIR")
	return t != "" && lexists(filepath.Join(t, jobtmp.Marker))
}

// tmpDir: 사용자 임시 폴더. TMPDIR이 작업별 임시 폴더(inJob)면 그 바깥 운영체제 자리
func tmpDir(r runner) string {
	t := os.Getenv("TMPDIR")
	job := inJob()
	if t != "" && !job {
		return t
	}
	// launchd 작업에는 TMPDIR가 없을 수 있다. go는 터미널의 TMPDIR(= 이 값)를 쓴다
	if res := r(10*time.Second, nil, "getconf", "DARWIN_USER_TEMP_DIR"); res.err == nil && res.rc == 0 &&
		strings.HasPrefix(strings.TrimSpace(res.out), "/") {
		return strings.TrimSpace(res.out)
	}
	if job {
		return "/tmp"
	}
	return os.TempDir()
}

var errNewer = fmt.Errorf("새 항목")

// scan: (바이트, 오래됨). 하나라도 cutoff보다 새로우면 오래됨 false로 바로 끝. 못 읽는 곳은 오류(건너뜀)
func scan(path string, cutoff time.Time) (int64, bool, error) {
	var size int64
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if st.ModTime().After(cutoff) {
			return errNewer
		}
		size += blocks(st)
		return nil
	})
	if err == errNewer {
		return size, false, nil
	}
	return size, err == nil, err
}

// removeTree: go 모듈 캐시를 품은 t.TempDir는 폴더가 0555라 그냥은 못 지운다 — 쓰기 막힌 폴더를 u+rwx로 연 뒤 지운다
func removeTree(path string) error {
	filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			if st, err := os.Lstat(p); err == nil && st.Mode().Perm()&0o200 == 0 {
				os.Chmod(p, st.Mode().Perm()|0o700)
			}
		}
		return nil
	})
	return os.RemoveAll(path)
}

// sweepTmp: 임시 찌꺼기 한 바퀴. lsofFailed = 지울 후보가 있었는데 lsof로 열린 경로를 몰라 건너뜀. limit = lsof 한 번의 상한
func sweepTmp(base string, hours float64, limit time.Duration, dry bool, r runner) (asked, lsofFailed bool) {
	ents, err := os.ReadDir(base)
	if err != nil {
		return
	}
	base = realpath(base)
	cutoff := time.Now().Add(-time.Duration(hours * float64(time.Hour)))
	type cand struct {
		p    string
		size int64
	}
	var old []cand
	for _, e := range ents {
		name := e.Name()
		p := filepath.Join(base, name)
		if !strings.HasPrefix(name, "go-build") && !strings.HasPrefix(name, "Test") {
			continue
		}
		st, err := os.Lstat(p)
		if err != nil || !st.IsDir() || !mine(st) {
			continue
		}
		if size, aged, err := scan(p, cutoff); err == nil && aged {
			old = append(old, cand{p, size})
		}
	}
	if len(old) == 0 {
		return
	}
	t0 := time.Now()
	held := openPaths(r, limit)
	if held == nil {
		fmt.Printf("임시 찌꺼기: lsof 실패 — 건너뜀(%.1f초, 상한 %.0f초 sweep.lsof_secs)\n", time.Since(t0).Seconds(), limit.Seconds())
		return true, true
	}
	if dry {
		fmt.Printf("임시 찌꺼기: 후보 %d개 lsof %.1f초\n", len(old), time.Since(t0).Seconds())
	}
	asked = true
	n, total := 0, int64(0)
	for _, c := range old {
		busy := false
		for h := range held {
			if under(h, c.p) {
				busy = true
				break
			}
		}
		if busy {
			continue
		}
		if !dry {
			if err := removeTree(c.p); err != nil {
				fmt.Printf("임시 찌꺼기 못 지움: %s %v\n", c.p, err)
				continue
			}
		}
		n, total = n+1, total+c.size
		if dry {
			fmt.Println("지울 임시:", c.p)
		} else {
			fmt.Println("지운 임시:", c.p)
		}
	}
	if n > 0 && !dry {
		record("임시:"+base, "-", "임시 찌꺼기 지움("+pyFloat(hours)+"시간 넘음)", base, "-", fmt.Sprintf("%d개 %.1fGB", n, float64(total)/gb))
	}
	if n > 0 {
		word := "지움"
		if dry {
			word = "지울 것"
		}
		fmt.Printf("임시 찌꺼기: %s %d개(%.1fGB)\n", word, n, float64(total)/gb)
	}
	return
}

// tmpSkipAlert: lsof 건너뜀이 n바퀴(sweep.tmp_skip_alert) 잇달면 사건 hc-sweep-tmp-skip 한 번 — 임시 폴더 정리가 사실상 꺼졌다는 것을
// 지휘가 알게. 표식 <상태>/hc-sweep/tmp-skip「<횟수><탭><처음 시각><탭><보냄 0|1>」, lsof가 되면 지워 다음 연속을 새로 센다.
// 키는 처음 시각 — 보낸 뒤 표식을 못 고쳐 다시 보내도 hc-lane이 같은 키를 거른다. dry-run·n<=0이면 아무것도 안 함
func tmpSkipAlert(state string, failed bool, n int, dry bool, lane string, r runner) {
	streakAlert(state, failed, n, dry, lane, "hc-sweep-tmp-skip", "임시 찌꺼기 건너뜀", func(count int, first string) string {
		return fmt.Sprintf("임시 찌꺼기 쓸기가 %d바퀴 잇달아 건너뜀(lsof 실패·상한 넘김, %s부터) — 이 기계의 임시 폴더 정리가 꺼진 셈", count, first)
	}, r)
}

// streakAlert: 같은 실패가 n바퀴 잇달면 사건 name 한 번(tmpSkipAlert 꼴 — NAS 단계 실패 hc-nas-fail도 쓴다). what은 화면 줄 머리
func streakAlert(state string, failed bool, n int, dry bool, lane, name, what string, text func(count int, first string) string, r runner) {
	if dry || n <= 0 {
		return
	}
	if !failed {
		os.Remove(state)
		return
	}
	count, first, sent := 0, "", false
	if b, err := os.ReadFile(state); err == nil {
		if f := strings.Split(strings.TrimSpace(string(b)), "\t"); len(f) == 3 {
			if c, err := strconv.Atoi(f[0]); err == nil && f[1] != "" {
				count, first, sent = c, f[1], f[2] == "1"
			}
		}
	}
	if first == "" { // 없거나 잘린 표식은 새 연속으로
		count, first, sent = 0, time.Now().Format("2006-01-02T15:04:05"), false
	}
	count++
	if count >= n && !sent {
		msg := text(count, first)
		if sent = laneReport(r, lane, name, msg, name+":"+first); sent {
			fmt.Println(what+" 알림:", msg)
		} else {
			fmt.Println(what + " 알림 실패(hc-lane report) — 다음 바퀴에 같은 키로 다시")
		}
	}
	mark := "0"
	if sent {
		mark = "1"
	}
	if os.MkdirAll(filepath.Dir(state), 0o755) == nil {
		atomic.WriteFile(state, []byte(fmt.Sprintf("%d\t%s\t%s\n", count, first, mark)), 0o644)
	}
}

// gocacheDirs: 이 기계의 Go 빌드 캐시 자리들 — GOCACHE, 병합기 기본 ~/.cache/go-build, macOS 기본 ~/Library/Caches/go-build.
// 없는 곳은 빼고, 같은 곳(링크·GOCACHE가 둘 중 하나)은 한 번만. only(--only-under, 시험용)가 있으면 그 아래 것만 — 시험은
// GOCACHE를 진짜 캐시로 물려받으니 하루 정리(여유와 상관없이 돎)가 시험마다 진짜 캐시를 통째로 훑지 않게
func gocacheDirs(only string) []string {
	seen := map[string]bool{}
	var dirs []string
	for _, p := range []string{os.Getenv("GOCACHE"), filepath.Join(home, ".cache", "go-build"), filepath.Join(home, "Library", "Caches", "go-build")} {
		if st, err := os.Stat(p); p == "" || err != nil || !st.IsDir() || seen[realpath(p)] {
			continue
		}
		if only != "" && !strings.HasPrefix(realpath(p)+"/", strings.TrimRight(realpath(only), "/")+"/") {
			continue
		}
		seen[realpath(p)] = true
		dirs = append(dirs, p)
	}
	return dirs
}

// trimGocache: Go 빌드 캐시 자리들의 <두 자리 16진>/<파일>과 <두 자리 16진>/<해시>-d/<파일> 항목 가운데 hours시간 넘게 안 쓴(mtime) 것만 지운다(부르는 쪽이 여유 문턱
// 갈래·하루 정리 갈래 가운데 짧은 나이로). go는 쓰는 항목의 mtime을 1시간마다 새로 하니 go가 돌아도 쓰는 항목은 남는다 — Go 자체 정리(5일)와 같은 꼴, 지우기 바로
// 앞에 본 mtime으로 고른다. 통째 비우기(go clean -cache)는 하지 않는다(도는 빌드가 깨진다). <해시>-d 안을 지워 비게 되면 그 폴더도
// 지운다(파일이 남았으면 os.Remove가 실패해 남는다). -d 실행 파일은 go가 안쪽 파일이 아니라 <해시>-d 폴더의 mtime을 새로 하니(markUsed·
// trimSubdir와 같은 꼴) 폴더 mtime도 함께 보고, 폴더와 안쪽 파일이 둘 다 오래됐을 때만 지운다. 지운(dry면 지울) 개수·바이트와 훑은 자리
func trimGocache(hours float64, dry bool, only string) (n int, freed int64, dirs []string) {
	cutoff := time.Now().Add(-time.Duration(hours * float64(time.Hour)))
	dirs = gocacheDirs(only)
	for _, dir := range dirs {
		emptied := map[string]bool{} // 안의 파일을 지운 <해시>-d 폴더
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return nil
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			ddir := len(parts) == 3 && hexDir.MatchString(parts[0]) && hexDDir.MatchString(parts[1])
			if !(len(parts) == 2 && hexDir.MatchString(parts[0])) && !ddir {
				return nil
			}
			st, err := os.Lstat(p)
			if err != nil || !st.Mode().IsRegular() || st.ModTime().After(cutoff) {
				return nil
			}
			if ddir { // 쓰는 -d 실행 파일은 폴더 mtime만 새것 — 폴더를 못 보면 건너뛴다
				if dst, err := os.Lstat(filepath.Dir(p)); err != nil || dst.ModTime().After(cutoff) {
					return nil
				}
			}
			if !dry && os.Remove(p) != nil {
				return nil
			}
			if !dry && ddir {
				emptied[filepath.Dir(p)] = true
			}
			n, freed = n+1, freed+blocks(st)
			return nil
		})
		for d := range emptied {
			os.Remove(d) // 비었을 때만 지워진다 — 새 파일이 남은 폴더는 실패해 그대로
		}
	}
	return
}

func du(path string, r runner) string {
	res := r(300*time.Second, nil, "du", "-sk", path)
	if f := strings.Fields(res.out); res.err == nil && len(f) > 0 {
		if k, err := strconv.ParseFloat(f[0], 64); err == nil {
			return fmt.Sprintf("%.1fGB", k*1024/gb)
		}
	}
	if exists(path) {
		return "?"
	}
	return "없음"
}

// pendingMark: 부족 표식 첫 칸 — 「보내는 중」(보고가 받아들여졌는지 아직 모름). 보낸 뒤 「<시각><탭><글>」로 바꾼다(E06).
// 중단·실패 뒤 다음 바퀴는 표식의 시각으로 만든 같은 키로 다시 보낸다(hc-lane이 같은 키는 한 번만 적는다 — 두 바퀴 겹쳐도 한 건, B07).
const pendingMark = "대기"

// readMark: 표식 (있음, 대기 중이면 그 시각). 못 읽으면 있음·대기 아님(다시 보내지 않는 쪽). 비었거나 잘린 표식(빈 파일·첫 줄에
// 탭 없음·「대기」인데 시각 빔 — 쓰다 끊김)은 보냈는지 모르니 없는 것으로 본다(R-21 — 같은 부족을 다시 확인해 보낸다)
func readMark(state string) (bool, string) {
	if !lexists(state) {
		return false, ""
	}
	b, err := os.ReadFile(state)
	if err != nil {
		return true, ""
	}
	f := strings.SplitN(strings.SplitN(string(b), "\n", 2)[0], "\t", 3)
	switch {
	case len(f) >= 2 && f[0] == pendingMark && f[1] != "":
		return true, f[1]
	case len(f) >= 2 && f[0] != "" && f[0] != pendingMark: // 「<시각><탭><글>」 = 보냄(셸 판 표식도 같은 꼴)
		return true, ""
	}
	return false, ""
}

// diskAlert: 부족 알림 한 바퀴(free·used = diskUsage, lv = 정리 뒤 SSD 등급 opsstate.SSDLevel, th = 문턱 글, gc = Go 캐시 정리 한 마디 — 괄호 안).
// 위험이면 한 번 보내고, 주의로 내려와도 표식은 그대로(다시 안 보냄), 낮지 않으면 표식을 지워 다음 위험에 다시 — 위험과 주의 사이가 되풀이 막이(옛 문턱 1.5배 자리).
// 보냈으면(dry면 보낼 것이면) 그 한 줄, 아니면 ""
func diskAlert(free, used float64, lv, th, state, base, gc string, dry bool, lane string, r runner) string {
	if lv == "" {
		if lexists(state) && !dry {
			os.Remove(state)
		}
		return ""
	}
	marked, pendingAt := readMark(state)
	if marked && pendingAt == "" {
		return "" // 이번 부족은 이미 보냄
	}
	if lv != opsstate.LvCrit && !marked {
		return ""
	}
	short := func(p string) string {
		if strings.HasPrefix(p, home+"/") {
			return "~" + p[len(home):]
		}
		return p
	}
	var sizes []string
	paths := []string{base, filepath.Join(home, "Library/Caches/go-build"), filepath.Join(home, ".cache/go-build")}
	if jobRootDir != "" { // 작업별 임시 폴더 뿌리(살아 있는 작업 것만 있어야 한다 — docs/hc-sweep/job-tmp.md)
		paths = append(paths, jobRootDir)
	}
	for _, p := range paths {
		sizes = append(sizes, short(strings.TrimRight(p, "/"))+" "+du(p, r))
	}
	total := used + free
	if total == 0 {
		total = 1
	}
	msg := fmt.Sprintf("디스크 여유 %.1fGB(사용 %.0f%%) < 문턱 %s — 자동 정리 뒤에도 낮음, 사람이 정한다 — %s (임시 찌꺼기는 hc-sweep이 지움, %s)",
		free/gb, 100*used/total, th, strings.Join(sizes, " · "), gc)
	if dry {
		return msg
	}
	// 대기 표식을 먼저 쓴다. 디스크가 차서 못 쓰면 날짜 키로 보내 hc-lane이 그날 두 번 적지 않게 한다
	at := pendingAt
	if at == "" {
		// 키 글자(hc-lane report --key: A-Za-z0-9_.:/-). 초 아래까지 — 회복 뒤 같은 초의 새 부족이 같은 키로 걸러지지 않게
		at = time.Now().Format("2006-01-02T15:04:05.000000")
		if os.MkdirAll(filepath.Dir(state), 0o755) != nil || atomic.WriteFile(state, []byte(pendingMark+"\t"+at+"\t"+msg+"\n"), 0o644) != nil {
			at = time.Now().Format("2006-01-02")
		}
	}
	if !laneReport(r, lane, "hc-disk-low", msg, "hc-disk-low:"+at) {
		fmt.Println("디스크 부족 알림 실패(hc-lane report) — 다음 바퀴에 같은 키로 다시")
		return ""
	}
	if lexists(state) { // 보냄: 대기 표식을 「보냄」으로 원자 저장(못 바꾸면 다음 바퀴가 같은 키로 한 번 더 — hc-lane이 거른다)
		if err := atomic.WriteFile(state, []byte(at+"\t"+msg+"\n"), 0o644); err != nil {
			fmt.Println("디스크 부족 표식을 「보냄」으로 못 바꿈 — 다음 바퀴에 같은 키로 한 번 더:", err)
		}
	}
	return msg
}

// laneReport: 터미널 밖 사건 한 줄(hc-lane report 중간 - <msg> --name <name> [--key <key>]). 터미널 표식은 뗀다(이 터미널 사건이 되지 않게)
func laneReport(r runner, lane, name, msg, key string) bool {
	return laneReportAs(r, lane, "중간", name, msg, key)
}

// laneReportAs: laneReport와 같되 상태(중간·막힘)를 고른다
func laneReportAs(r runner, lane, st, name, msg, key string) bool {
	return laneReportOn(r, lane, "", st, name, msg, key)
}

// laneReportOn: term이 있으면 그 터미널의 사건으로(HC_TERMINAL_ID=term — 실행 칸도 그 터미널, 물려받은 HC_LANE_JOB은 뗀다)
func laneReportOn(r runner, lane, term, st, name, msg, key string) bool {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=") // = 없는 항목도 패닉 없이(L5)
		if k != "HC_TERMINAL_ID" && k != "HC_LANE" && k != "HC_LANE_OWNER" && (term == "" || k != "HC_LANE_JOB") {
			env = append(env, kv)
		}
	}
	if term != "" {
		env = append(env, "HC_TERMINAL_ID="+term)
	}
	if !executable(lane) {
		lane = "hc-lane"
		if p, err := exec.LookPath("hc-lane"); err == nil {
			lane = p
		}
	}
	args := []string{"report", st, "-", msg, "--name", name}
	if key != "" {
		args = append(args, "--key", key)
	}
	res := r(60*time.Second, env, lane, args...)
	return res.err == nil && res.rc == 0
}

// gocacheDailyDue: 하루 정리 표식(마지막으로 훑은 RFC3339 시각 한 줄)이 없거나·깨졌거나·하루 넘었거나·앞날이면 훑을 차례
func gocacheDailyDue(mark string, now time.Time) bool {
	b, err := os.ReadFile(mark)
	if err != nil {
		return true
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	return err != nil || t.After(now) || now.Sub(t) >= 24*time.Hour
}

// diskRun: 디스크 쓸기 한 바퀴. 설정을 못 읽으면 그 쓸기는 건너뛴다. only = --only-under(시험용, Go 캐시 자리를 그 아래로 좁힘), kv = 이번 쓸기 손잡이.
// SSD 낮음(손잡이 web_ssd_* — 화면·attention과 같은 opsstate.SSDLevel, disklow.go)이면 있는 정리를 차례로: 안 쓴 Go 캐시 → 밀린 임시 폴더 →
// NAS 보관 한 번(그날 표식과 상관없이 — 참을 돌려주면 부른 쪽 nasSweep이 띄운다). 정리 뒤에도 위험이면 hc-disk-low. 옛 키 sweep.disk_free_gb는 0(끔)만 먹는다
func diskRun(dry bool, r runner, only string, kv map[string]string) (nasForce bool, err error) {
	numConf := func(key, def string) float64 { // 숫자가 아니면 그 키만 끈다
		v, ok := conf(key, def)
		if !ok {
			return 0
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			fmt.Printf("디스크 쓸기: %s 값이 숫자가 아님(%s) — 그 쓸기만 끔\n", key, v)
			return 0
		}
		return f
	}
	base := tmpDir(r)
	if hours := numConf("sweep.tmp_hours", "3"); hours > 0 {
		if asked, failed := sweepTmp(base, hours, lsofLimit(conf("sweep.lsof_secs", "60")), dry, r); asked {
			tmpSkipAlert(filepath.Join(stateHome(), "hc-sweep", "tmp-skip"), failed, int(numConf("sweep.tmp_skip_alert", "3")), dry,
				filepath.Join(binDir, "hc-lane"), r)
		}
	}
	// 옛 문턱 키: 0(또는 숫자 아님)이면 SSD 낮음 정리·알림을 끈다(시험·기계별 끔). 다른 값은 문턱이 아니다 — 문턱은 손잡이 web_ssd_* 하나
	ssdOn := numConf("sweep.disk_free_gb", "10") > 0
	th := diskTh(kv)
	// Go 캐시 하루 정리: 여유와 상관없이 idle시간 넘게 안 쓴 항목(2026-11-29 사용자 「Go 캐시 하루 넘은 것 상시 정리 (추천)」 — 10대 Go
	// 캐시 326GB가 여유가 넉넉한 동안 쌓였다). 캐시를 통째로 훑으니(파일 수백만) 하루 한 번 — 표식 <상태>/hc-sweep/gocache-daily
	idle := numConf("sweep.gocache_idle_hours", "24")
	dayMark := filepath.Join(stateHome(), "hc-sweep", "gocache-daily")
	daily := idle > 0 && gocacheDailyDue(dayMark, time.Now())
	if !ssdOn && !daily {
		return false, nil
	}
	free, used, err := diskUsage(home)
	if err != nil {
		return false, err
	}
	lv := ""
	if ssdOn {
		lv = opsstate.SSDLevel(int64(free), int64(free+used), th)
		if dry {
			fmt.Println("SSD 판정:", ssdNote(free, used, lv, th))
		}
	}
	var did []string // 이번 바퀴에 한 정리(처리 한 줄 disk-act)
	// Go 빌드 캐시: SSD가 낮으면(알림·화면과 같은 판정) N시간 넘게 안 쓴 항목만 지운다(2026-11-26 mini-m4 ~/.cache/go-build 48GB)
	hours := numConf("sweep.gocache_hours", "6")
	gc := "Go 캐시 정리는 꺼짐(sweep.gocache_hours 0) — 쓰는 곳이 없을 때만 손으로"
	if hours > 0 {
		gc = fmt.Sprintf("%g시간 넘게 안 쓴 Go 캐시는 hc-sweep이 지움 — 남은 것은 쓰는 중, 통째로 비우지 말 것", hours)
	}
	low := hours > 0 && lv != ""
	if low || daily {
		age, why := hours, fmt.Sprintf("%g시간 넘게 안 씀", hours) // 둘 다 해당하면 짧은 쪽 — 짧은 나이가 긴 나이 몫도 덮는다
		if !low || (daily && idle < hours) {
			age, why = idle, fmt.Sprintf("하루 정리, %g시간 넘게 안 씀", idle)
		}
		n, freed, dirs := trimGocache(age, dry, only)
		if daily && !dry && len(dirs) > 0 { // 훑었으면(짧은 나이로 덮었어도) 하루 표식. 못 쓰면 다음 바퀴가 다시 훑을 뿐
			if os.MkdirAll(filepath.Dir(dayMark), 0o755) != nil || atomic.WriteFile(dayMark, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o644) != nil {
				fmt.Println("Go 캐시 하루 정리 표식을 못 씀 — 다음 바퀴에 다시 훑음:", dayMark)
			}
		}
		if n > 0 {
			word := "지움"
			if dry {
				word = "지울 것"
			} else if free, used, err = diskUsage(home); err != nil {
				return false, err
			}
			msg := fmt.Sprintf("%s 항목 %d개 %.1fGB(%s) · 남은 여유 %.1fGB", strings.Join(dirs, " "), n, float64(freed)/gb, why, free/gb)
			gc += fmt.Sprintf(" · 이번 바퀴 Go 캐시 %d개 %.1fGB %s", n, float64(freed)/gb, word)
			did = append(did, fmt.Sprintf("Go 캐시 %.1fGB 줄임", float64(freed)/gb))
			if dry {
				fmt.Println("Go 캐시 줄이기 (할 것):", msg)
			} else {
				fmt.Println("Go 캐시 줄이기:", msg)
				record("go-cache:"+home, "-", "Go 캐시 줄임("+why+")", strings.Join(dirs, " "), "-", msg)
			}
		}
	}
	if !ssdOn {
		return false, nil
	}
	if lv != "" && !dry { // Go 캐시로 풀렸으면 다음 정리는 안 한다
		lv = opsstate.SSDLevel(int64(free), int64(free+used), th)
	}
	if lv != "" { // 둘째·셋째 정리(disklow.go) — 있는 함수만, 새로 지우는 종류는 없다
		if d := tmpBacklogLow(dry, r); d != "" {
			did = append(did, d)
		}
		if nasForce = nasLowDue(kv, dry); nasForce {
			did = append(did, "NAS 보관 한 번 띄움")
		}
		if !dry {
			if free, used, err = diskUsage(home); err != nil {
				return nasForce, err
			}
			lv = opsstate.SSDLevel(int64(free), int64(free+used), th)
		}
	}
	state := filepath.Join(stateHome(), "hc-sweep", "disk-low")
	msg := diskAlert(free, used, lv, thNote(th), state, base, gc, dry, filepath.Join(binDir, "hc-lane"), r)
	if msg != "" {
		if dry {
			fmt.Println("디스크 부족 알림 (보낼 것):", msg)
		} else {
			fmt.Println("디스크 부족 알림:", msg)
		}
	}
	diskAct(free, used, lv, did, nasForce, dry)
	return nasForce, nil
}
