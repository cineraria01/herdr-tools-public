package main

// ht-audit-fix-1212 N1 감사 1차 보완 — 현장 사례(주소·프로젝트는 중립 값): 먼저 뜬 지휘 X(과거에 프로젝트 P를 맡았고 지금 다른 프로젝트 Q 폴더,
// watch 있음)·뒤에 뜬 프로젝트 R 지휘 Y(watch 없음). R 레인의 주인 없는 사건 — 중간·감사 레인 멈춤(done)·판정·제출·저장소 칸 빈 착지 — 이 모두
// X에게 갔다. 옛 판 길: R 저장소 대표 차례가 비고(Y는 R 기록 없음·watch 없음) 전역 대표 X로, 저장소 칸이 빈 감사 멈춤은 「저장소 모름」으로
// 전역 대표 X로. 이제 모두 Y 몫으로 남고(X 0건), Y의 watch가 뜨면 Y가 한 번씩 받는다. 받는 쪽이 아예 없는 프로젝트 소식은 전역 대표가 묵음 때
// 내용 없이 「못 보낸 소식」 셈에 넣는다(감사 1차 M-1)

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

const fR, fQ = "example.com/team/rproj", "example.com/team/qproj"

// fieldFive: R의 주인 없는 사건 다섯 꼴 — 감사 레인 멈춤(지어낸 7칸)·감사 판정(13칸 빈)·병합기 착지(13칸 빈)는 같은 레인·원 레인에서 저장소를 찾는다
func fieldFive(at time.Time) []string {
	t := at.UTC().Format(time.RFC3339)
	return []string{
		gl(at, "t5", "r-lane", "중간", "알중간", "-", "*", "-", fR),
		strings.Join([]string{t, "m", "t9", "audit-r-lane", "멈춤", "-", "done turn 2"}, tab),
		strings.Join([]string{t, "m", "t9", "audit-r-lane", "판정", "-", "알판정 통과", "2", "-", "t9@1", "*", "-"}, tab),
		gl(at, "t5", "r-lane", "제출", "알제출", "-", "*", "-", fR),
		strings.Join([]string{t, "m", "-", "r-lane", "착지", "abcdef12", "알착지", "-", "-", "-", "*", "-"}, tab),
	}
}

func TestNOneFieldHeldFive(t *testing.T) {
	k := newCwdKit(t)
	q, r := k.repo("q", "https://example.com/team/qproj"), k.repo("r", "git@example.com:team/rproj.git")
	k.n1Coord("tx", 100, q, false, n1P, fQ) // 과거 P·지금 Q
	k.n1Coord("ty", 300, r, false)          // R 폴더, 기록 없음
	ls := fieldFive(time.Now().Add(-time.Minute))
	n1Watch(t, "tx")
	ed := k.d + "/st/hc-lane"
	x := &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx", wsf: ed + "/sent", win: ls, lrepo: laneRepos(ls)}
	if out := x.gate(ls); len(out) != 0 {
		t.Errorf("R 사건이 X에게 감: %v", out)
	}
	for _, l := range ls {
		if v := x.vd[lineKey(l)]; v.to != "ty" || !v.held || v.repo != fR {
			t.Errorf("Y 몫으로 남김(저장소 R): %q → %+v", l, v)
		}
	}
	// Y의 watch가 뜸 → Y가 다섯을 받고 X는 여전히 0
	n1Watch(t, "tx", "ty")
	y := &ev{ed: ed, wto: "ty", cur: k.d + "/cur.ty", wsf: ed + "/sent", win: ls, lrepo: laneRepos(ls)}
	if out := y.gate(ls); len(out) != len(ls) {
		t.Errorf("Y가 다섯을 받아야: %d", len(out))
	}
	x2 := &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx", wsf: ed + "/sent", win: ls, lrepo: laneRepos(ls)}
	if out := x2.gate(ls); len(out) != 0 {
		t.Errorf("Y watch가 뜬 뒤에도 X 0건: %v", out)
	}
	// 판단 필요(감사 판정이 막힘이었다면 — 멈춤 blocked)도 Y 몫 먼저
	blk := strings.Join([]string{time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), "m", "t9", "audit-r-lane", "멈춤", "-", "blocked turn 3"}, tab)
	n1Watch(t, "tx")
	x3 := &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx3", wsf: ed + "/sent", win: append(ls, blk), lrepo: laneRepos(ls)}
	if out := x3.gate([]string{blk}); len(out) != 0 || x3.vd[lineKey(blk)].to != "ty" || x3.vd[lineKey(blk)].note != "tx" {
		t.Errorf("판단 필요도 Y 몫·X는 넘김 때 수만: %v %+v", out, x3.vd[lineKey(blk)])
	}
}

// M-1: 받는 쪽이 아예 없는 프로젝트 소식(그 프로젝트 지휘·저장소 밖 지휘 없음, X는 다른 프로젝트) — 새 소식은 아무도 안 보내고 커서에 안 적음,
// 2시간 넘게 묵으면 전역 대표 X가 기록만(#lost 여섯째 칸 저장소)·커서·watch.log(원문 없음) — X의 「못 보낸 소식」 셈에는 안 듦(ht-isolate-1213)
func TestNOneNobodyStaleCount(t *testing.T) {
	k := newCwdKit(t)
	q := k.repo("q", "https://example.com/team/qproj")
	k.n1Coord("tx", 10, q, false, fQ)
	n1Watch(t, "tx")
	ed := k.d + "/st/hc-lane"
	fresh := gl(time.Now().Add(-time.Minute), "t5", "r-lane", "완료", "새끝", "-", "*", "-", fR)
	x := &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx", wsf: ed + "/sent", win: []string{fresh}, lrepo: laneRepos([]string{fresh})}
	if out := x.gate([]string{fresh}); len(out) != 0 {
		t.Errorf("다른 프로젝트 지휘에게 감: %v", out)
	}
	if b, _ := os.ReadFile(x.cur); strings.Contains(string(b), "새끝") {
		t.Errorf("새 소식을 커서에 적음: %q", b)
	}
	at := time.Now().Add(-3 * time.Hour)
	old := gl(at, "t5", "r-lane", "착지", "옛착지 비밀글", "-", "*", "-", fR)
	x = &ev{ed: ed, wto: "tx", cur: k.d + "/cur.tx", wsf: ed + "/sent", win: []string{old}, lrepo: laneRepos([]string{old})}
	x.gate([]string{old})
	if b, _ := os.ReadFile(x.cur); !strings.Contains(string(b), "옛착지") {
		t.Errorf("전역 대표가 센 뒤 커서에 적어야(두 번 안 셈): %q", b)
	}
	s, _ := os.ReadFile(ed + "/sent")
	if !strings.Contains(string(s), lostMark+tab+"tx"+tab+"착지") || !strings.HasSuffix(strings.TrimSpace(string(s)), tab+fR) {
		t.Errorf("#lost 셈(여섯째 칸 저장소): %q", s)
	}
	if l, _ := os.ReadFile(ed + "/watch.log"); strings.Contains(string(l), "비밀글") || !strings.Contains(string(l), "받는 쪽 없는 rproj 착지") {
		t.Errorf("watch.log는 원문 없이 저장소·상태·시각: %q", l)
	}
	// ht-isolate-1213 사용자 확정: 다른 프로젝트의 만료 셈은 전역 대표 세션에 안 감 — 기록(#lost 여섯째 칸·watch.log)만, 「못 보낸 소식」 0
	if lt := lostTold(ed+"/sent", "tx"); lt.n != 0 || x.lost.n != 0 {
		t.Errorf("다른 프로젝트 만료가 「못 보낸 소식」 셈에 듦: %+v %+v", lt, x.lost)
	}
	if ks := lostKeys(ed + "/sent"); !ks[lostID(lineKey(old))] {
		t.Errorf("여섯째 칸이 있어도 열쇠는 해시: %v", ks)
	}
}

// 현장 사례 실제 바이너리(heldWatch 바꿔 끼우지 않음): X watch만 돈다, Y는 처음 셸만 남음 → X는 Y watch를 안 띄우고 R 사건도 안 보냄 → Y에
// 에이전트가 돌아옴 → X가 hc run으로 Y watch를 띄움(가짜 hc가 그 명령을 실제로 실행) → Y가 네 사건을 한 번씩 받고 X는 0건
func TestNOneFieldRealWatch(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 watch를 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	d := t.TempDir()
	mk := func(p, u string) {
		if out, err := exec.Command("sh", "-c", "git init -q "+p+" && git -C "+p+" remote add origin "+u).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	q, r := d+"/q", d+"/r"
	mk(q, "https://example.com/team/qproj")
	mk(r, "git@example.com:team/rproj.git")
	ed := d + "/st/hc-lane"
	for _, x := range []string{d + "/bin", ed} {
		os.MkdirAll(x, 0o777)
	}
	fake := `#!/bin/sh
case $1 in
get) cat "$D/get.$2"; exit 0 ;;
ls) echo '{"machines":[],"terminals":[]}'; exit 0 ;;
run) while [ $# -gt 0 ]; do a=$1; shift; [ "$a" = --cwd ] && { c=$1; shift; break; }; done
  printf '%s\n' "$@" >>"$D/run"; exit 0 ;;
send) printf '%s\t%s\n' "$2" "$3" >>"$D/send"; exit 0 ;;
esac
exit 0
`
	agent := func(a string, pid int, cwd string, created int) string {
		return `{"address":"` + a + `","cwd":"` + cwd + `","created_ms":` + strconv.Itoa(created) + `,"foreground":{"name":"node","pid":7,"argv":["node","agent"],"cwd":"` +
			cwd + `"},"status":{"app":"x","state":"idle"},"name":"` + a + `","pid":` + strconv.Itoa(pid) + `,"state":"live"}`
	}
	shell := `{"address":"ty","cwd":"` + r + `","created_ms":300,"foreground":{"name":"zsh","pid":1300,"argv":["zsh","-l"],"cwd":"` + r +
		`"},"status":null,"name":"ty","pid":1300,"state":"live"}`
	ls := fieldFive(time.Now().Add(-time.Minute))
	ev4 := strings.Join([]string{ls[0], ls[2], ls[3], ls[4]}, "\n") + "\n" // 지어낸 멈춤은 hc ls가 짓는다 — 바이너리 장면은 넷
	for f, s := range map[string]string{
		d + "/bin/hc":           fake,
		d + "/get.tx":           agent("tx", 1100, q, 100),
		d + "/get.ty":           shell,
		ed + "/coord.tx":        "tx\t1100\ttx\t0\n",
		ed + "/coord.ty":        "ty\t1300\tty\t0\n",
		ed + "/coordrepo.tx":    "1100\t" + n1P + "\n",
		ed + "/events.tsv":      ev4,
		d + "/home/placeholder": "",
	} {
		os.MkdirAll(f[:strings.LastIndex(f, "/")], 0o777)
		if err := os.WriteFile(f, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{"PATH=" + d + "/bin:/usr/bin:/bin", "HOME=" + d + "/home", "XDG_STATE_HOME=" + d + "/st", "D=" + d, "HC_FILL_DATA=" + d + "/fill",
		"HC_LANE_WAIT_TICK=1", "HC_LANE_WATCH_IDLE=600", "HERDR_TOOLS_CONFIG=" + d + "/cfg"}
	c := exec.Command(bin, "watch", "--to", "tx")
	c.Env = env
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Process.Kill()
		c.Wait()
		b, _ := os.ReadFile(d + "/kids") // 가짜 hc가 띄운 Y watch의 pid(서브셸이 exec — 그 pid가 곧 watch)만 끈다
		for _, p := range strings.Fields(string(b)) {
			if n, err := strconv.Atoi(p); err == nil {
				if pr, err := os.FindProcess(n); err == nil {
					pr.Kill()
				}
			}
		}
	})
	t.Cleanup(func() {
		if t.Failed() {
			kb, _ := os.ReadFile(d + "/kids")
			for _, p := range strings.Fields(string(kb)) {
				_, err := os.Stat("/proc/" + p)
				t.Logf("kid %s 살아 있음 %v", p, err == nil)
			}
			des, _ := os.ReadDir(ed)
			for _, de := range des {
				t.Logf("상태 파일 %s", de.Name())
			}
			for _, f := range []string{d + "/run", d + "/kid.log", ed + "/watch.log", d + "/send", ed + "/seen.ty"} {
				b, _ := os.ReadFile(f)
				t.Logf("%s:\n%s", f, b)
			}
		}
	})
	time.Sleep(4 * time.Second)
	if b, _ := os.ReadFile(d + "/run"); len(b) != 0 {
		t.Errorf("셸만 남은 Y에 watch를 띄웠다: %q", b)
	}
	if b, _ := os.ReadFile(d + "/send"); len(b) != 0 {
		t.Errorf("셸만 남은 동안 R 사건이 나감: %q", b)
	}
	os.WriteFile(d+"/get.ty", []byte(agent("ty", 1300, r, 300)), 0o644) // 같은 셸에서 에이전트 복귀
	// hc 코어 노릇: 가짜 hc run이 적은 명령(프로그램 칸부터)을 이 시험이 띄운다 — 실제 hc도 코어가 띄우니 부른 쪽 무리와 함께 끝나지 않는다
	waitFor(t, "X가 Y watch 띄우기를 부름", func() bool { b, _ := os.ReadFile(d + "/run"); return len(b) > 0 })
	rb, _ := os.ReadFile(d + "/run")
	ra := strings.Split(strings.TrimSuffix(string(rb), "\n"), "\n")
	if len(ra) < 2 || ra[0] == "" {
		t.Fatalf("띄울 명령의 프로그램 칸이 비었다: %q", ra)
	}
	kid := exec.Command(ra[0], ra[1:]...)
	kid.Dir, kid.Env = d, env
	if err := kid.Start(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(d+"/kids", []byte(strconv.Itoa(kid.Process.Pid)+"\n"), 0o644)
	go kid.Wait()
	waitFor(t, "Y가 네 사건을 받음", func() bool {
		b, _ := os.ReadFile(d + "/send")
		s := string(b)
		return strings.Contains(s, "알중간") && strings.Contains(s, "알판정") && strings.Contains(s, "알제출") && strings.Contains(s, "알착지")
	})
	time.Sleep(3 * time.Second)
	b, _ := os.ReadFile(d + "/send")
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if !strings.HasPrefix(l, "ty"+tab) {
			t.Errorf("Y 아닌 쪽에 보냄(X 0건이어야): %q", l)
		}
	}
	for _, m := range []string{"알중간", "알판정", "알제출", "알착지"} {
		if n := strings.Count(string(b), m); n != 1 {
			t.Errorf("%s 한 번(커서 한 번): %d번", m, n)
		}
	}
	run, _ := os.ReadFile(d + "/run")
	if want, _ := os.Executable(); !strings.Contains(string(run), "watch\n--all\n--to\nty") || strings.HasPrefix(string(run), "\n") {
		t.Errorf("띄운 명령(프로그램 칸 채움): %q (%s)", run, want)
	}
}
