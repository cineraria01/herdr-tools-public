package main

// ht-lane-remote-coord(2026-11-30): 대기열(hc-fill)이 제어 기계 cm에서 돌고 지휘 터미널은 지휘 기계(here)에 남는 꼴.
// 지휘 주소가 <기계>/<ID>면 coord --set·--check·--watch는 그 기계에서(지휘 정보·커서·감시는 지휘가 있는 기계에 하나),
// 지휘 기계 watch는 대기열 기계의 레인 기록·대기 수를 사건과 같은 hc exec에서 읽어 합친다.
// 가짜 hc: HCM(없으면 here)이 지금 기계. exec --on cm은 같은 가짜로 HCM=cm·cm의 상태 폴더에서 돌린다(--json이면 hc exec 결과 꼴).

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const remoteFake = `#!/bin/sh
M=${HCM:-here}
[ "$M" = here ] && echo "$1" >>"$D/calls"
echo "$M $*" >>"$D/rcalls"
case $1 in
machine)
  [ -f "$D/nomls" ] && exit 1
  st=connected; [ -f "$D/disc" ] && st=disconnected
  if [ "$M" = here ]; then echo '{"machines":[{"name":"cm","state":"'$st'"}]}'; else echo '{"machines":[]}'; fi; exit 0 ;;
get) cat "$D/body"; exit 0 ;;
ls) if [ "$M" = here ] && [ -f "$D/ls" ]; then cat "$D/ls"; else echo '{"terminals":[]}'; fi; exit 0 ;;
run) echo "$M $*" >>"$D/run"; echo '{"address":"t9"}'; exit 0 ;;
send) [ -f "$D/sendfail" ] && exit 1; printf '%s\t%s\n' "$2" "$3" >>"$D/send"; exit 0 ;;
exec)
  if [ -f "$D/down" ]; then echo '{"error":{"kind":"unreachable","message":"down"}}' >&2; exit 1; fi
  js=; on=
  while [ "$1" != -- ]; do case $1 in --json) js=1 ;; --on) on=$2 ;; esac; shift; done; shift
  if [ "$1" = zsh ]; then shift 2; set -- sh -c "$@"; fi
  HCM=$on XDG_STATE_HOME=$D/$on/st HC_FILL_DATA=$D/$on/fill "$@" >"$D/xo" 2>"$D/xe"; c=$?
  if [ -z "$js" ]; then cat "$D/xo"; cat "$D/xe" >&2; exit $c; fi
  printf '{"code":%d,"signal":null,"stdout":"%s","stderr":"%s","timed_out":false,"truncated":false}\n' $c "$(base64 <"$D/xo" | tr -d '\n')" "$(base64 <"$D/xe" | tr -d '\n')"
  exit 0 ;;
esac
exit 0
`

// remoteEnv: idleEnv(견본 지휘 t8p1의 지휘 정보는 here에) 위에 remoteFake·hc-lane 바이너리·cm 상태 폴더. 지휘 ID를 돌려준다
func remoteEnv(t *testing.T, bin string, here bool) (string, string) {
	t.Helper()
	d := t.TempDir()
	id := idleEnv(t, d, agentSample(t, "4-shell-agent-idle"))
	if !here {
		os.Remove(d + "/st/hc-lane/coord." + ckey(id))
	}
	for _, p := range []string{d + "/cm/st/hc-lane", d + "/fill"} {
		if err := os.MkdirAll(p, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(d+"/bin/hc", []byte(remoteFake), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bin, d+"/bin/hc-lane"); err != nil {
		t.Fatal(err)
	}
	return d, id
}

func coordRun(t *testing.T, bin, d string, args ...string) (int, string) {
	t.Helper()
	c := exec.Command(bin, args...)
	c.Env = idleCmdEnv(d)
	out, err := c.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), string(out)
	} else if err != nil {
		t.Fatal(err)
	}
	return 0, string(out)
}

func readS(p string) string { b, _ := os.ReadFile(p); return string(b) }

// 원격 지휘 주소: 지휘 정보·감시는 그 기계에(hc run 1번 cm·here 0번), 닿지 않음·목록 모름은 2, 목록에 없는 앞마디는 지금처럼 이 기계
func TestRemoteCoord(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	d, id := remoteEnv(t, bin, false)
	co := "cm/" + id
	if rc, out := coordRun(t, bin, d, "coord", "--set", co); rc != 0 {
		t.Fatalf("--set %s: 종료 %d %s", co, rc, out)
	}
	if _, err := os.Stat(d + "/cm/st/hc-lane/coord." + ckey(id)); err != nil {
		t.Errorf("--set: 지휘 정보가 지휘 기계(cm)에 없다: %v", err)
	}
	if _, err := os.Stat(d + "/cm/st/hc-lane/seen." + ckey(id)); err != nil {
		t.Errorf("--set: 새 지휘 커서가 지휘 기계(cm)에 없다: %v", err)
	}
	if m, _ := os.ReadDir(d + "/st/hc-lane"); len(m) != 0 {
		t.Errorf("--set: 이 기계에 지휘 정보·커서를 적었다: %v", m)
	}
	if rc, out := coordRun(t, bin, d, "coord", "--check", co); rc != 0 {
		t.Errorf("--check %s: 종료 %d(바람 0) %s", co, rc, out)
	}
	if rc, out := coordRun(t, bin, d, "coord", "--watch", co); rc != 0 || !strings.Contains(out, "띄움") {
		t.Errorf("--watch %s: 종료 %d %s", co, rc, out)
	}
	r := readS(d + "/run")
	if strings.Count(r, "\n") != 1 || !strings.HasPrefix(r, "cm run ") || !strings.Contains(r, "watch --all --to "+id+"\n") {
		t.Errorf("감시는 지휘 기계에 1번, 이 기계에 0번이어야: %q", r)
	}

	os.WriteFile(d+"/down", nil, 0o644)
	for _, f := range []string{"--watch", "--check", "--set"} {
		if rc, out := coordRun(t, bin, d, "coord", f, co); rc != 2 || !strings.Contains(out, "닿지 못함") {
			t.Errorf("닿지 않음 %s: 종료 %d(바람 2) %s", f, rc, out)
		}
	}
	os.Remove(d + "/down")
	// 연결 안 됨으로 보이는 지휘 기계는 hc exec도 안 부른다(꺼진 기계에 상한만큼 매달리지 않게)
	os.WriteFile(d+"/disc", nil, 0o644)
	n0 := strings.Count(readS(d+"/rcalls"), "here exec")
	if rc, out := coordRun(t, bin, d, "coord", "--watch", co); rc != 2 || strings.Count(readS(d+"/rcalls"), "here exec") != n0 {
		t.Errorf("연결 안 됨: 종료 %d(바람 2)·hc exec를 불렀나 %s", rc, out)
	}
	os.Remove(d + "/disc")
	os.WriteFile(d+"/nomls", nil, 0o644)
	if rc, out := coordRun(t, bin, d, "coord", "--watch", co); rc != 2 {
		t.Errorf("hc machine ls 실패: 종료 %d(바람 2) %s", rc, out)
	}
	if r2 := readS(d + "/run"); r2 != r {
		t.Errorf("닿지 않음·모름에 감시를 띄웠다: %q", r2)
	}

	// 기본 꼴(지휘가 이 기계): / 없는 주소는 기계 목록도 안 보고 지금처럼, 목록에 없는 앞마디도 이 기계에서
	d2, id2 := remoteEnv(t, bin, true)
	if rc, out := coordRun(t, bin, d2, "coord", "--watch", id2); rc != 0 {
		t.Fatalf("이 기계 지휘 --watch: 종료 %d %s", rc, out)
	}
	if r := readS(d2 + "/run"); !strings.HasPrefix(r, "here run ") || strings.Contains(readS(d2+"/rcalls"), "machine") || strings.Contains(readS(d2+"/rcalls"), "exec") {
		t.Errorf("이 기계 지휘가 지금과 다르다: run %q, 부른 것 %q", r, readS(d2+"/rcalls"))
	}
	if rc, out := coordRun(t, bin, d2, "coord", "--set", "zz/"+id2); rc != 1 || strings.Contains(readS(d2+"/rcalls"), "exec") {
		t.Errorf("목록에 없는 앞마디는 이 기계에서(지금 판과 같은 종료 1 — 그 주소 hc get이 견본 주소와 다름): 종료 %d %s", rc, out)
	}
}

// ht-ctl-coord-paths ③: 원격 지휘가 다루는 저장소는 지휘 정보와 같이 지휘 기계에 — coord --repo <기계>/<ID> <저장소>를 그 기계로
// 넘겨 거기서 적는다(레인을 띄우는 기계에는 지휘 정보가 없어 저장소 기록이 안 생겼고, 지휘가 다시 뜨면 프로젝트 대표 후보에서 빠졌다).
// 이 기계 갈래(recordLane의 coordRepoAdd)와 같은 규칙: 지휘 정보는 안 건드리고(다시 등록·시각 바꿈 없음, 감사 atpbima-7nudeo 중간 1),
// 지휘 정보가 없으면 아무것도 안 적는다. 출력 없이 0(레인 띄우기 출력에 섞이지 않게)
func TestRemoteCoordRepo(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	d, id := remoteEnv(t, bin, false)
	co, rid, cf, rf := "cm/"+id, "example.com/o/r", d+"/cm/st/hc-lane/coord."+ckey(id), d+"/cm/st/hc-lane/coordrepo."+ckey(id)
	// 지휘 정보가 없으면 아무것도 안 적는다(지휘로 등록하지도 않는다)
	if rc, out := coordRun(t, bin, d, "coord", "--repo", co, rid); rc != 0 || out != "" || readS(cf) != "" || readS(rf) != "" {
		t.Fatalf("지휘 정보 없음: 종료 %d 출력 %q 지휘 정보 %q 기록 %q", rc, out, readS(cf), readS(rf))
	}
	// 옛 지휘 정보(다른 pid·옛 시각) — 그 파일은 그대로, 저장소는 그 pid로(이 기계 갈래와 같음)
	old := co + "\t99999\told\t100\n"
	os.WriteFile(cf, []byte(old), 0o600)
	if rc, out := coordRun(t, bin, d, "coord", "--repo", co, rid); rc != 0 || out != "" {
		t.Fatalf("--repo: 종료 %d 출력 %q(바람 0·빈 출력)", rc, out)
	}
	if readS(cf) != old || readS(rf) != "99999\t"+rid+"\n" {
		t.Errorf("지휘 정보 %q(바람 그대로 %q)·저장소 기록 %q", readS(cf), old, readS(rf))
	}
	if m, _ := os.ReadDir(d + "/st/hc-lane"); len(m) != 0 {
		t.Errorf("이 기계에 지휘 정보·저장소 기록을 적었다: %v", m)
	}
	coordRun(t, bin, d, "coord", "--repo", co, "BAD") // 틀린 저장소 ID는 안 적음
	if strings.Contains(readS(rf), "BAD") {
		t.Errorf("틀린 저장소 ID를 적었다: %q", readS(rf))
	}

	// recordLane: 이 기계에 주인 지휘 정보가 없고 주인이 원격이면 그 기계로 넘긴다(이 기계 파일은 레인 기록만)
	os.WriteFile(rf, nil, 0o600)
	g := t.TempDir()
	for _, a := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://example.com/o/q.git"}} {
		if o, err := exec.Command("git", append([]string{"-C", g}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", a, err, o)
		}
	}
	for _, kv := range strings.Fields(strings.Join(idleCmdEnv(d), " ")) {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	t.Setenv("HC_LANE_OWNER", co)
	oa, or, orb := addr, repo, read
	t.Cleanup(func() { addr, repo, read = oa, or, orb })
	addr, repo, read = "t5", g, false
	recordLane("", true)
	if got := readS(rf); got != "99999\texample.com/o/q\n" {
		t.Errorf("recordLane 원격 갈래: 지휘 기계 기록 %q", got)
	}
	if m, _ := os.ReadDir(d + "/st/hc-lane"); len(m) != 1 || m[0].Name() != "lanes.tsv" {
		t.Errorf("이 기계에는 레인 기록만: %v", m)
	}
}

// remoteLane: 대기열 기계 cm의 레인 기록·사건·대기열(stopped에 쓸 hc ls는 here에서 본 cm/t5)
func remoteLane(t *testing.T, d, id, state string, events ...string) {
	t.Helper()
	ed := d + "/cm/st/hc-lane"
	if err := os.WriteFile(ed+"/lanes.tsv", []byte("t5\tlane-r\there/"+id+"\tfill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ed+"/events.tsv", []byte(strings.Join(events, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	// 대기열 기계 표시 — cm의 hc-fill 폴더(가짜 exec가 HC_FILL_DATA=d/cm/fill로 돌린다)에 queue.tsv, 안 띄운 요청은 없음
	if err := os.MkdirAll(d+"/cm/fill", 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d+"/cm/fill/queue.tsv", []byte("x\tx\tx\tx\tx\tup\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	js := `{"terminals":[{"address":"cm/t5","name":"lane-r","state":"` + state + `","status":null,"turn":3,"parent":null,"reason":"exited","cwd":"/","labels":{"hc-lane":"1"}}]}`
	if err := os.WriteFile(d+"/ls", []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
}

func startRemoteWatch(t *testing.T, bin, d, id string) *watchRun {
	t.Helper()
	ed := d + "/st/hc-lane"
	c := exec.Command(bin, "watch", "--all", "--to", id)
	ef, err := os.Create(d + "/stderr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ef.Close() })
	c.Stderr = ef
	c.Env = idleCmdEnv(d, "HC_LANE_WATCH_IDLE=600")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	w := &watchRun{cmd: c, send: d + "/send", wlog: ed + "/watch.log", ed: ed, errf: d + "/stderr", done: make(chan error, 1)}
	go func() { w.done <- c.Wait() }()
	t.Cleanup(func() { c.Process.Kill(); <-w.done })
	return w
}

func stopW(w *watchRun) {
	w.cmd.Process.Kill()
	err := <-w.done
	w.done <- err
}

// 레인 기록이 대기열 기계에만 있는 레인이 뜻밖에 끝나면 지휘 기계 watch가 멈춤을 한 번(지금 판은 이 기계 기록만 봐 놓쳤다)
func TestRemoteLaneStop(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 watch를 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	d, id := remoteEnv(t, bin, true)
	now := time.Now().Unix()
	remoteLane(t, d, id, "finished", strings.Join([]string{utcAt(now - 60), "cm", "t5", "lane-r", "중간", "-", "작업 중", "2", "-", "-", "here/" + id}, tab)+"\n")
	w := startRemoteWatch(t, bin, d, id)
	waitFor(t, "멈춤 보냄", func() bool { return w.sendCount("뜻밖의 종료") > 0 })
	ticks(t, d, 3)
	if n := w.sendCount("lane-r 멈춤"); n != 1 {
		t.Fatalf("멈춤 알림 %d번(바람 1): %q", n, w.sends())
	}
	if s := w.sends()[0]; !strings.HasPrefix(s, id+tab) || !strings.Contains(s, "cm/t5") {
		t.Errorf("받는 쪽·레인 주소: %q", s)
	}
}

// fillPart: 대기열 기계의 꼬리만 떼고 사건 부분은 그대로, 대기열 없는 기계(워커)의 출력은 손대지 않음
func TestFillPart(t *testing.T) {
	e := &ev{ed: t.TempDir()}
	ev1 := "a\tb\n"
	if o := e.fillPart("w1", ev1); o != ev1 || e.rwait || len(e.rlanes) != 0 {
		t.Errorf("대기열 없는 기계: %q %v %v", o, e.rwait, e.rlanes)
	}
	o := e.fillPart("cm", ev1+"\n"+fillMark+"\n2\nt5\tl1\there/t1\tfill\nw2/t6\tl2\there/t1\tread\n")
	if o != ev1 || !e.rwait {
		t.Errorf("사건 부분 %q·대기 %v", o, e.rwait)
	}
	if want := "cm/t5\tl1\there/t1\tfill|w2/t6\tl2\there/t1\tread"; strings.Join(e.rlanes, "|") != want {
		t.Errorf("레인 기록 %q, 바람 %q", e.rlanes, want)
	}
	e2 := &ev{ed: t.TempDir()}
	if o := e2.fillPart("cm", fillMark+"\n0\n"); e2.rwait || o != fillMark+"\n0\n" {
		t.Errorf("머리 줄바꿈 없는 꼴은 사건 그대로(evrdFill은 늘 줄바꿈을 앞에 붙인다): %q %v", o, e2.rwait)
	}
	if o := e2.fillPart("cm", "\n"+fillMark+"\n0\n"); o != "" || e2.rwait || len(e2.rlanes) != 0 {
		t.Errorf("빈 대기열: %q %v %v", o, e2.rwait, e2.rlanes)
	}
}

// 지휘 기계가 꺼졌다 켜진 꼴: 감시가 안 도는 동안 대기열 기계에 쌓인 사건은 다시 뜬 watch가 한 번씩 보내고(보내기 실패면 커서에 안 적고
// 다음 바퀴에), 2시간 넘게 묵은 것은 지금 규칙대로 안 보낸다. 다시 띄워도 두 번 안 보낸다
func TestRemoteCoordBacklog(t *testing.T) {
	if testing.Short() {
		t.Skip("바이너리를 빌드해 watch를 돌린다")
	}
	bin := buildLane(t, t.TempDir())
	d, id := remoteEnv(t, bin, true)
	now := time.Now().Unix()
	ow := "here/" + id
	l := func(at int64, lane string) string {
		return strings.Join([]string{utcAt(at), "cm", "t5", lane, "완료", "-", "요약", "1", "-", "-", ow}, tab) + "\n"
	}
	remoteLane(t, d, id, "live", l(now-3*3600, "lane-old"), l(now-50*60, "lane-b1"), l(now-30*60, "lane-b2"), l(now-5*60, "lane-b3"))
	// 꺼지기 전 커서 — 바닥은 4시간 전(그 뒤 사건은 아직 안 봄)
	if err := os.WriteFile(d+"/st/hc-lane/seen."+ckey(id), []byte("#since"+tab+utcAt(now-4*3600)+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(d+"/sendfail", nil, 0o644)
	w := startRemoteWatch(t, bin, d, id)
	ticks(t, d, 3)
	if s := readS(d + "/st/hc-lane/seen." + ckey(id)); strings.Contains(s, "lane-b") {
		t.Fatalf("보내기 실패인데 커서에 적었다: %q", s)
	}
	os.Remove(d + "/sendfail")
	waitFor(t, "밀린 사건 보냄", func() bool { return w.sendCount("lane-b3") > 0 })
	ticks(t, d, 2)
	stopW(w)
	w2 := startRemoteWatch(t, bin, d, id)
	ticks(t, d, 3)
	stopW(w2)
	for _, ln := range []string{"lane-b1", "lane-b2", "lane-b3"} {
		if n := w.sendCount(ln); n != 1 {
			t.Errorf("%s: %d번 보냄(바람 1): %q", ln, n, w.sends())
		}
	}
	if n := w.sendCount("lane-old"); n != 0 {
		t.Errorf("2시간 넘게 묵은 완료를 보냈다: %q", w.sends())
	}
}
