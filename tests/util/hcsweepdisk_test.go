package util_test

// 옛 tests/hc-sweep-disk.test.sh: hc-sweep 디스크 쓸기. 가짜 $TMPDIR에 오래된·새·열린·다른 이름·링크·쓰기 막힌 항목을 두고
// hc-sweep 한 바퀴(가짜 hc — 터미널 없음)가 정리 대상만 지우는지, 디스크 부족 알림(hc-lane report → 시험 HOME의
// events.tsv)이 같은 상태에서 한 번만 나가고 회복 뒤 다시 나가는지 본다.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestHcSweepDisk(t *testing.T) { run1(t, testHcSweepDisk) }

// cfg의 가짜 줄: SSD 늘 위험 · 늘 낮지 않음
const ssdLow, ssdOK = "#ssd-low", "#ssd-ok"

func testHcSweepDisk(t *testing.T, T string, e Env) {
	SWEEP := tool(t, "hc-sweep")
	var out string
	c := checker{t: t, out: &out}
	mkdirs(t, T+"/bin", T+"/badbin", T+"/home", T+"/cfg", T+"/tmp", T+"/outside/keep")
	script(t, T+"/bin/hc", T, "#!/bin/sh\n[ \"$1\" = ls ] && { echo '{\"terminals\": []}'; exit 0; }\nexit 1\n")
	script(t, T+"/badbin/lsof", T, "#!/bin/sh\nexit 1\n")
	// 열린 경로는 가짜 lsof로 — 진짜 lsof는 기계마다 느리기가 달라(볼륨·프로세스가 많은 기계는 몇 분) 이 시험이 그 속도에 기대게 된다.
	// 받은 인자를 @T@/lsof-args에 적고, 부른 프로세스(hc-sweep, $PPID) 기록과 @T@/lsof-held의 경로를 다른 pid가 연 것으로 찍는다
	script(t, T+"/bin/lsof", T, "#!/bin/sh\necho \"$*\" >> @T@/lsof-args\nprintf 'p%s\\nfcwd\\nn/\\n' \"$PPID\"\n"+
		"[ -f @T@/lsof-held ] && while read -r p; do printf 'p1\\nfcwd\\nn%s\\n' \"$p\"; done < @T@/lsof-held\nexit 0\n")
	G, OLD, DOT := T+"/gocache", T+"/home/Library/Caches/go-build", T+"/home/.cache/go-build"
	// GOCACHE도 시험 폴더로: 병합기는 GOCACHE=~/.cache/go-build를 물려준다 — 그대로면 문턱을 크게 둔 바퀴가 진짜 Go 캐시를 훑고 줄인다
	e = e.With("PATH="+T+"/bin:"+e["PATH"], "HOME="+T+"/home", "HERDR_TOOLS_CONFIG="+T+"/cfg", "TMPDIR="+T+"/tmp", "GOCACHE="+G)
	// SSD 낮음 문턱은 손잡이 web_ssd_*(ht-auto-handle — 화면과 같은 판정, 설정 폴더 knobs.tsv로). 줄 ssdLow는 늘 위험(남은 % < 100),
	// 그 밖은 문턱을 모두 0(늘 낮지 않음) — 진짜 디스크 여유에 기대지 않는다. sweep.disk_free_gb 0은 SSD 정리·알림 끔(옛 키는 0만 먹는다)
	cfg := func(ls ...string) {
		k := "web_ssd_crit_pct 0\nweb_ssd_crit_gb 0\nweb_ssd_warn_pct 0\n"
		var c []string
		for _, l := range ls {
			switch l {
			case ssdLow:
				k = "web_ssd_crit_pct 100\n"
			case ssdOK:
			default:
				c = append(c, l)
			}
		}
		write(t, T+"/cfg/config", strings.Join(c, "\n")+"\n")
		write(t, T+"/cfg/knobs.tsv", k)
	}
	sweepEnv := func(env Env, args ...string) {
		out, _ = run(T, env, SWEEP, append([]string{"--only-under", T}, args...)...)
	}
	sweep := func(args ...string) { sweepEnv(e, args...) }
	EV := T + "/home/.local/state/hc-lane/events.tsv"
	LOG := T + "/home/.claude-tasks/closed.log"
	old := time.Now().Add(-5 * time.Hour).Format("200601021504.05")
	age := func(ps ...string) { // find … -exec touch -h: 링크는 링크 자체, 폴더는 안쪽까지
		bash(t, T, e, `o=$1; shift; find "$@" -exec touch -h -t "$o" {} +`, append([]string{old}, ps...)...)
	}

	X := T + "/tmp"
	for _, d := range []string{"go-build111/b001", "TestFoo222/001", "TestRO333/001/mod", "go-buildnew/b001",
		"TestOpen444/001", "other-old", "TestMixed555/001", "node-compile-cache"} {
		write(t, X+"/"+d+"/f", strings.Repeat("\x00", 4096))
	}
	write(t, X+"/TestFile.txt", "x")
	os.Symlink(T+"/outside/keep", X+"/go-buildlink")
	age(X+"/go-build111", X+"/TestFoo222", X+"/TestRO333", X+"/TestOpen444", X+"/other-old", X+"/TestMixed555",
		X+"/node-compile-cache", X+"/TestFile.txt", X+"/go-buildlink", T+"/outside")
	for _, d := range []string{"TestRO333/001/mod", "TestRO333/001", "TestOpen444/001"} { // go 모듈 캐시 꼴(쓰기 막힘)
		os.Chmod(X+"/"+d, 0o555)
	}
	now := time.Now()
	os.Chtimes(X+"/TestMixed555/001/f", now, now)    // 안쪽 하나만 새로움
	write(t, T+"/lsof-held", X+"/TestOpen444/001\n") // 다른 프로세스가 cwd로 쥔 폴더
	age(X+"/TestOpen444", X+"/TestRO333")            // 위 chmod가 바꾼 시각을 다시 오래되게

	// lsof 실패면 아무것도 안 지움
	cfg("sweep.disk_free_gb 0")
	sweepEnv(e.With("PATH=" + T + "/badbin:" + e["PATH"]))
	c.ok("lsof 실패면 건너뜀", exists(X+"/go-build111") && exists(X+"/TestFoo222") && strings.Contains(out, "lsof 실패"))

	// 끔(sweep.tmp_hours 0), 숫자 아닌 값은 그 쓸기만 끔(알림은 돈다)
	cfg("sweep.tmp_hours 0", "sweep.disk_free_gb 0")
	sweep()
	c.ok("tmp_hours 0이면 끔", exists(X+"/go-build111"))
	cfg("sweep.tmp_hours 3h", ssdLow)
	sweep("--dry-run")
	c.ok("숫자 아닌 tmp_hours는 그 쓸기만 끄고 알림은 돈다",
		exists(X+"/go-build111") && ordered(out, "sweep.tmp_hours 값이 숫자가 아님", "디스크 부족 알림 (보낼 것)"))

	// dry-run은 찍기만
	cfg("sweep.disk_free_gb 0")
	sweep("--dry-run")
	c.ok("dry-run은 찍기만", exists(X+"/go-build111") && strings.Contains(out, "지울 임시: "+X+"/go-build111"))

	sweep()
	allGone := true
	for _, d := range []string{"go-build111", "TestFoo222", "TestRO333"} {
		if _, err := os.Lstat(X + "/" + d); err == nil {
			allGone = false
			t.Errorf("FAIL - 안 지움 %s", d)
		}
	}
	c.ok("오래되고 안 열린 go-build*·Test*(쓰기 막힌 것 포함) 지움", allGone)
	kept := true
	for _, d := range []string{"go-buildnew", "TestOpen444", "other-old", "TestMixed555", "node-compile-cache", "TestFile.txt", "go-buildlink", "outside/keep"} {
		p := X + "/" + d
		if d == "outside/keep" {
			p = T + "/outside/keep"
		}
		if !exists(p) {
			kept = false
			t.Errorf("FAIL - 지우면 안 되는 것을 지움 %s", d)
		}
	}
	c.ok("새·열린·안쪽이 새·다른 이름·파일·링크(와 그 대상)는 남김", kept)
	fi, err := os.Stat(X + "/TestOpen444/001")
	c.ok("남긴 열린 폴더의 권한은 그대로", err == nil && fi.Mode().Perm() == 0o555)
	c.ok("closed.log에 한 줄(3개)", grep(read(LOG), `임시 찌꺼기 지움\(3.0시간 넘음\).*3개`))
	c.ok("문턱 0이면 알림 없음", read(EV) == "")
	// 진짜 lsof에 닿지 않고 가짜가 좁힌 인자를 그대로 받았다(-b: 멈출 수 있는 stat 피함, -u: 내 프로세스만)
	c.ok("가짜 lsof가 -b·-u <uid>를 받음", grep(read(T+"/lsof-args"), fmt.Sprintf(`(^| )-b( .*)? -u %d( |$)`, os.Getuid())))

	// 디스크 부족 알림: 문턱을 아주 크게 → 부족. 두 바퀴에도 한 번만, dry-run은 안 보냄
	cfg(ssdLow)
	sweep("--dry-run")
	c.ok("dry-run은 알림을 찍기만", read(EV) == "" && strings.Contains(out, "보낼 것"))
	sweep()
	sweep()
	ev := read(EV)
	c.ok("같은 상태에서 한 번만 알림", grepc(ev, "hc-disk-low") == 1)
	line := ""
	for _, l := range strings.Split(ev, "\n") {
		if strings.Contains(l, "hc-disk-low") {
			line = l
		}
	}
	c.ok("알림 줄: 중간·여유·사용률·세 곳 크기", ordered(line, "\t중간\t", "디스크 여유", "GB(사용 ", "%) < 문턱 위험 100% 또는 25GB", "사람이 정한다",
		"~/Library/Caches/go-build 없음", "~/.cache/go-build 없음"))
	// Go 캐시를 「안 쓰는 옛 캐시」로 짐작하지 않는다(disk-low-machine — mini-m4에서 지운 뒤 다시 찼다)
	c.ok("Go 캐시 문구는 사실대로", !strings.Contains(line, "옛 캐시") && strings.Contains(line, "6시간 넘게 안 쓴 Go 캐시는 hc-sweep이 지움"))
	// 기계 칸(둘째)은 이 기계 이름(HC_LANE_MACHINE, 없으면 hostname) — watch가 터미널 없는 사건 끝 괄호에 이 칸을 보인다
	mach := e["HC_LANE_MACHINE"]
	if mach == "" {
		h, _ := exec.Command("hostname", "-s").Output()
		mach = strings.TrimSpace(string(h))
	}
	f := strings.Split(line, "\t")
	c.ok("알림 사건의 기계 칸 = 이 기계", len(f) > 1 && f[1] == mach)
	// 회복(여유 ≥ 문턱의 1.5배) 뒤 다시 부족이면 또 한 번
	cfg(ssdOK)
	sweep()
	// 알림 키는 초 단위 시각(hc-disk-low:<시각>) — 첫 알림과 같은 초면 hc-lane이 같은 키로 거른다. 바퀴는 몇 분 간격이라 실제로는 안 겹친다
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
	cfg(ssdLow)
	sweep()
	c.ok("회복 뒤 다시 부족이면 다시 알림", grepc(read(EV), "hc-disk-low") == 2)

	// launchd PATH(/usr/sbin 없음)에서 lsof 찾기는 진짜 lsof를 띄워야 보이니 단위 시험(cmd/hc-sweep TestLsofPathFallback)이 찾기만 본다

	// Go 빌드 캐시(2026-11-26 mini-m4 ~/.cache/go-build 48GB — 옛 상한 방식은 go가 늘 돌아 건너뛰었다): 여유가 문턱 아래면 그 기계의
	// Go 캐시 자리 셋(GOCACHE·~/.cache/go-build·~/Library/Caches/go-build)에서 sweep.gocache_hours(기본 6)시간 넘게 안 쓴 항목만 지운다.
	// go가 돌아도 — 쓰는 항목은 go가 1시간마다 mtime을 새로 한다. 통째 비우기는 없다(~/Library/Caches/go-build는 macOS 기본 GOCACHE)
	cfg(ssdLow, "sweep.tmp_hours 0")
	sweep()
	c.ok("Go 캐시: 캐시 폴더 없으면 조용히 넘어감", !strings.Contains(out, "Go 캐시"))
	z := strings.Repeat("\x00", 4096)
	put := func(p string, h float64) {
		write(t, p, z)
		m := time.Now().Add(-time.Duration(h * float64(time.Hour)))
		os.Chtimes(p, m, m)
	}
	put(G+"/00/old-a", 7)
	put(G+"/01/new-a", 5)
	put(OLD+"/02/old-d", 30)
	put(OLD+"/03/new-d", 0)
	put(DOT+"/04/old-a", 7)
	put(G+"/README", 30) // 두 자리 16진 폴더 밖은 캐시 항목이 아니다
	put(G+"/trim.txt", 30)
	left := func() string {
		var l []string
		for _, root := range []string{G, OLD, DOT} {
			filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
				if err == nil && !fi.IsDir() {
					l = append(l, strings.TrimPrefix(p, T+"/"))
				}
				return nil
			})
		}
		sort.Strings(l)
		return strings.Join(l, " ")
	}
	all := left()
	// 아래 여유 문턱 갈래 시험은 하루 정리 갈래(sweep.gocache_idle_hours)를 끄고 본다 — 하루 정리는 이 절 끝에서
	cfg(ssdOK, "sweep.tmp_hours 0", "sweep.gocache_idle_hours 0")
	sweep()
	c.ok("Go 캐시: 문턱 위면 안 건드림", left() == all && !strings.Contains(out, "Go 캐시"))
	cfg(ssdLow, "sweep.gocache_hours 0", "sweep.tmp_hours 0", "sweep.gocache_idle_hours 0")
	sweep()
	c.ok("Go 캐시: 손잡이 0이면 끔(알림에 꺼짐)", left() == all && strings.Contains(out, "Go 캐시 정리는 꺼짐(sweep.gocache_hours 0)"))
	cfg(ssdLow, "sweep.tmp_hours 0", "sweep.gocache_idle_hours 0")
	sweep("--dry-run")
	c.ok("Go 캐시: dry-run은 찍기만", left() == all && strings.Contains(out, "Go 캐시 줄이기 (할 것)") && strings.Contains(out, "항목 3개"))
	os.Remove(T + "/home/.local/state/hc-sweep/disk-low") // 지운 뒤에도 문턱 아래면 알림 — 새 부족으로 보게 표식을 뗀다
	sweep()
	c.ok("Go 캐시: 문턱 아래면 6시간 넘은 항목만 세 자리 모두에서 지움",
		left() == "gocache/01/new-a gocache/README gocache/trim.txt "+strings.TrimPrefix(OLD, T+"/")+"/03/new-d")
	c.ok("Go 캐시: closed.log에 지운 크기·남은 여유", grep(read(LOG), `Go 캐시 줄임\(6시간 넘게 안 씀\).*항목 3개 0\.0GB.*남은 여유 [0-9.]+GB`))
	ev = read(EV)
	c.ok("Go 캐시: 지워도 문턱 아래면 알림에 지운 크기", grepc(ev, "hc-disk-low") == 4 && grep(ev, `디스크 여유.*이번 바퀴 Go 캐시 3개 0\.0GB 지움`))
	cfg(ssdLow, "sweep.tmp_hours 0", "sweep.gocache_idle_hours 0")
	sweep() // 남은 항목은 모두 6시간 안
	c.ok("Go 캐시: 지울 것이 없으면 조용함", !strings.Contains(out, "Go 캐시 줄이기"))

	// 하루 정리(2026-11-29 사용자 「Go 캐시 하루 넘은 것 상시 정리 (추천)」 — 10대 Go 캐시 326GB가 여유가 넉넉한 동안 쌓였다): 여유와
	// 상관없이 sweep.gocache_idle_hours(기본 24, 0이면 끔)시간 넘게 안 쓴 항목을 지운다. 통째로 훑으니 하루 한 번(표식 gocache-daily)
	DAY := T + "/home/.local/state/hc-sweep/gocache-daily"
	unday := func() { os.Remove(DAY) }
	put(G+"/05/day-old", 30)
	put(G+"/06/day-new", 20)
	unday()
	cfg(ssdOK, "sweep.tmp_hours 0", "sweep.gocache_idle_hours 0")
	sweep()
	c.ok("하루 정리: 손잡이 0이면 끔", exists(G+"/05/day-old") && !strings.Contains(out, "Go 캐시"))
	cfg(ssdOK, "sweep.tmp_hours 0") // 손잡이 없음 = 기본 24
	sweep("--dry-run")
	c.ok("하루 정리: dry-run은 찍기만(표식도 안 씀)", exists(G+"/05/day-old") && !exists(DAY) &&
		ordered(out, "Go 캐시 줄이기 (할 것)", "항목 1개", "하루 정리, 24시간 넘게 안 씀"))
	sweep()
	c.ok("하루 정리: 여유가 넉넉해도 24시간 넘은 항목은 지우고 안 된 항목은 남김",
		!exists(G+"/05/day-old") && exists(G+"/06/day-new") && exists(G+"/01/new-a") && exists(DAY))
	c.ok("하루 정리: closed.log에 자리·개수·크기·남은 여유",
		grep(read(LOG), `Go 캐시 줄임\(하루 정리, 24시간 넘게 안 씀\).*gocache.*항목 1개 0\.0GB.*남은 여유 [0-9.]+GB`))
	put(G+"/07/day-old2", 30)
	sweep()
	c.ok("하루 정리: 같은 날 두 번째 바퀴는 안 훑음", exists(G+"/07/day-old2") && !strings.Contains(out, "Go 캐시"))
	write(t, DAY, time.Now().Add(-25*time.Hour).Format(time.RFC3339)+"\n")
	sweep()
	c.ok("하루 정리: 표식이 하루 넘으면 다시 훑음", !exists(G+"/07/day-old2") && exists(G+"/06/day-new"))
	put(G+"/07/day-old3", 30)
	write(t, DAY, "깨진 표식\n")
	cfg("sweep.disk_free_gb 0", "sweep.tmp_hours 0") // 부족 알림을 꺼도 하루 정리는 돈다(여유와 상관없이)
	sweep()
	c.ok("하루 정리: 깨진 표식은 없는 것으로, 부족 알림을 꺼도 돎", !exists(G+"/07/day-old3"))
	// 여유 문턱 갈래와 겹치면 짧은 쪽: 문턱 갈래 6시간이 짧으면 그 나이로(하루치도 함께 덮으니 표식을 쓴다)
	unday()
	put(G+"/08/mid", 10)
	cfg(ssdLow, "sweep.tmp_hours 0")
	sweep()
	c.ok("하루 정리: 문턱 갈래와 겹치면 짧은 쪽(6시간)", !exists(G+"/08/mid") && !exists(G+"/06/day-new") &&
		exists(G+"/01/new-a") && exists(DAY) && grep(read(LOG), `Go 캐시 줄임\(6시간 넘게 안 씀\).*항목 2개`))
	// 하루 정리 나이가 짧으면 그 나이로
	unday()
	put(G+"/09/four", 4)
	cfg(ssdLow, "sweep.tmp_hours 0", "sweep.gocache_idle_hours 3")
	sweep()
	c.ok("하루 정리: 하루 정리 나이가 짧으면 그쪽(3시간)", !exists(G+"/09/four") && !exists(G+"/01/new-a") &&
		exists(OLD+"/03/new-d") && grep(read(LOG), `Go 캐시 줄임\(하루 정리, 3시간 넘게 안 씀\).*항목 2개`))
	// --only-under(시험용)면 그 아래 캐시 자리만 — 다른 hc-sweep 시험은 GOCACHE를 진짜 캐시로 물려받는다(하루 정리가 그걸 훑으면 안 된다)
	unday()
	put(G+"/0a/outside", 30)
	put(DOT+"/0b/inside", 30)
	cfg("sweep.disk_free_gb 0", "sweep.tmp_hours 0")
	sweep("--only-under", T+"/home")
	c.ok("하루 정리: --only-under 밖의 캐시 자리(GOCACHE)는 안 훑음", exists(G+"/0a/outside") && !exists(DOT+"/0b/inside"))
}
