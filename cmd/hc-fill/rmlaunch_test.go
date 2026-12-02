package main

// ht-rm-mid-launch(2026-12-03 「어제 하루 감사」 land M-1): 대기열 바퀴가 줄을 띄우는 동안 지휘가 hc-fill rm 으로 그 줄을 빼면, 띄운 실행이
// 대기열 밖에서 돌다가 감사·PR 거울 없이 착지했다(12-02 web-updates-0138-label — 79분 뒤 감사 없이 main). 대기열은 로그 한 줄
// 「줄 바뀜 … (지휘가 정리)」만 남기고 주인에게 알리지 않았다.
// ① rm 은 「지금 띄우는 중」(시도 기록 try.tsv 의 같은 줄 ID 시도가 주소 미확정 ?)이면 줄을 빼지 않고 종료 2 — 바퀴가 끝나면 up·감사 길.
// ② 그래도 띄운 실행을 줄에 묶지 못하면(다시 넣음 등) 그 줄 주인에게 막힘 사건 한 번(키 = 줄 ID·주소).
// ③ 같은 기계 옛 폴더를 쥔 쪽이 있어 hc-lane 이 다음 기계로 넘기면(종료 75 — cmd/hc-lane rcHeld) 대기열 로그에 「실패」가 아니라 「넘김」.

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var (
	rlBinOnce sync.Once
	rlBin     string
	rlBinErr  string
)

// rlBuild: 이 꾸러미 hc-fill 바이너리(가짜 hc-lane 이 띄우는 도중에 진짜 rm 을 부르게)
func rlBuild(t *testing.T) string {
	t.Helper()
	rlBinOnce.Do(func() {
		d, err := os.MkdirTemp("", "rmlaunch-bin")
		if err != nil {
			rlBinErr = err.Error()
			return
		}
		rlBin = filepath.Join(d, "hc-fill")
		if out, err := exec.Command("go", "build", "-o", rlBin, ".").CombinedOutput(); err != nil {
			rlBinErr = err.Error() + " " + string(out)
		}
	})
	if rlBinErr != "" {
		t.Fatalf("빌드: %s", rlBinErr)
	}
	return rlBin
}

// rlSetup: rejSetup(기계 here·far, 줄 l1 줄 ID r1, 주인 t9) 위에 — 띄우기가 성공하면 주소 JSON 을 내는 가짜 hc-lane(HC_T_RM 이 있으면
// 띄우는 도중에 그 바이너리로 「hc-fill rm l1」을 부르고 출력·종료를 남김), 상태가 잡히는 가짜 hc get, 자동 감사 켬
func rlSetup(t *testing.T) *rejT {
	x := rejSetup(t)
	d := x.d
	rejW(t, d+"/hc-lane", `#!/bin/sh
case "$1" in
report) printf '%s\n' "$*" >>"$HC_T/reports"; exit 0 ;;
coord) echo t0; exit 0 ;;
--print-steps) echo steps; exit 0 ;;
esac
m=here; [ "$1" = --on ] && m=$2
echo "$m" >>"$HC_T/calls"
if [ -n "${HC_T_RM-}" ] && [ ! -e "$HC_T/rm.rc" ]; then
  "$HC_T_RM" rm l1 $HC_T_RM_ARGS >"$HC_T/rm.out" 2>"$HC_T/rm.err"; echo $? >"$HC_T/rm.rc"
fi
if [ -n "${HC_T_REQ-}" ]; then # 띄우는 동안 지휘가 같은 이름을 빼고 다시 넣음(줄 ID 바뀜)
  sed 's/	r1$/	r2/' "$HC_T/queue.tsv" >"$HC_T/q.new" && mv "$HC_T/q.new" "$HC_T/queue.tsv"
fi
eval "rc=\${HC_T_RC_$m:-0}"
if [ "$rc" = 75 ]; then # 같은 기계 옛 폴더를 쥔 쪽 — hc-lane leftClean 의 held(클린 JSON 다음 다음 기계로 넘김 한 줄)
  echo '{"clean":"held","reason":"지우기 직전 이 폴더를 쥔 프로세스가 있다"}' >&2
  echo "hc-lane: 다음 기계로 넘김 — 앞 실행이 남긴 작업 트리 /w/l1 를 아직 쓰는 쪽이 있다(위 clean 출력) — 그 기계 hc-sweep이 다음 바퀴에 거둔다" >&2
  exit 75
fi
[ "$rc" = 0 ] && echo "{\"name\":\"l1\",\"lane\":\"$m/t5\"}"
exit "$rc"
`)
	rejW(t, d+"/hc", `#!/bin/sh
if [ "$1" = get ]; then
  echo "{\"address\":\"$2\",\"name\":\"l1\",\"created_ms\":1700000000000,\"state\":\"live\",\"status\":\"working\",\"cwd\":\"/w/l1\"}"; exit 0
fi
cat >/dev/null; echo /far/runs/l1-run.md
`)
	for _, f := range []string{"hc-lane", "hc"} {
		if err := os.Chmod(d+"/"+f, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	WAIT, POLL = 2, 1
	AUD, ASEC = d+"/audit", "\n## 감사·착지 (hc-fill 자동)\n"
	t.Setenv("HC_FILL_DATA", d)
	t.Setenv("HC_LANE_MACHINE", "here")
	t.Setenv("HERDR_TOOLS_OPLOG", d+"/ops.tsv")
	conf := d + "/conf"
	if err := os.MkdirAll(conf, 0o755); err != nil {
		t.Fatal(err)
	}
	rejW(t, conf+"/hc-fill.tsv", "local here\n"+strings.Join(confLines, "\n")+"\n")
	t.Setenv("HERDR_TOOLS_CONFIG", conf)
	return x
}

// stderrOf: fn 동안 표준 오류
func stderrOf(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	fn()
	os.Stderr = old
	w.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ① 바퀴가 l1 을 띄우는 동안(hc-lane 이 도는 사이) 지휘가 hc-fill rm l1 — 줄은 그대로·「뜨는 중」·종료 2, 바퀴가 끝나면 up·감사 칸 auto.
// 고치기 전: rm 이 줄을 빼고(종료 0) 바퀴는 「줄 바뀜」만 적었다(띄운 실행은 대기열 밖)
func TestRmMidLaunchRefused(t *testing.T) {
	x := rlSetup(t)
	t.Setenv("HC_T_RM", rlBuild(t))
	out := dupCapture(t, x.place)
	rc, rmErr := strings.TrimSpace(x.read("rm.rc")), x.read("rm.err")
	if rc != "2" || !strings.Contains(rmErr, "l1: 지금 here 로 뜨는 중") || !strings.Contains(rmErr, "--force") {
		t.Fatalf("rm 은 띄우는 중인 줄을 빼지 않고 종료 2·「뜨는 중」이어야: rc %q err %q out %q", rc, rmErr, x.read("rm.out"))
	}
	r := qrow("l1")
	if r == nil || r.F(qState) != "up" || r.F(qAddr) != "here/t5" || r.F(qAudit) != "auto" {
		t.Fatalf("바퀴가 끝나면 줄은 up·감사 길(auto)이어야: %v\n%s", r, out)
	}
	if strings.Contains(out, "줄 바뀜") || !strings.Contains(out, "띄움 l1 → here here/t5") {
		t.Fatalf("줄 바뀜 없이 띄움: %q", out)
	}
	if strings.Contains(x.read("reports"), "대기열 밖") {
		t.Fatalf("묶였으면 대기열 밖 알림 없음: %q", x.read("reports"))
	}
	// 바퀴가 끝난 뒤의 rm 은 지금 그대로(떠 있는 줄 — 터미널은 그대로)
	os.Remove(x.d + "/rm.rc")
	c := exec.Command(rlBuild(t), "rm", "l1")
	if o, err := c.CombinedOutput(); err != nil || !strings.Contains(string(o), "뺌 l1 (떠 있는 터미널은 그대로)") || qrow("l1") != nil {
		t.Fatalf("떠 있는 줄 rm 은 그대로: %v %s %v", err, o, qrow("l1"))
	}
}

// ① 판정 한 곳(rmLaunching): 같은 줄 ID 시도가 미확정(?)이면 거절 — 받은 주소(8칸)가 있으면 그 주소로 답한다. 다른 줄 ID(옛 줄의
// 시도)·확정 실패(-)·떠 있는 줄은 그대로 뺀다. --force 는 주차처럼 거절을 넘는다
func TestRmLaunchingRule(t *testing.T) {
	x := rlSetup(t)
	try := func(s string) { rejW(t, DATA+"/try.tsv", s) }
	row := Row{"l1", "p", x.d + "/brief.md", "-", "-", "wait", "-", "-", "-", "t", "-", "t9", "normal", "-", "-", "-", "r1"}
	rm := func(a ...string) (int, string, string) {
		rejW(t, Q, row.Line()+"\n")
		code := -1
		var so string
		se := stderrOf(t, func() { so = dupCapture(t, func() { code = lockCode(func() { rmCmd(a) }) }) })
		return code, so, se
	}
	try("l1\tr1\tfar\t-\t-\t?\t-\tfar/t7\t2\n")
	if c, _, se := rm("l1"); c != 2 || !strings.Contains(se, "지금 far/t7 로 뜨는 중") || qrow("l1") == nil {
		t.Fatalf("미확정 시도(받은 주소 far/t7)면 거절: %d %q %v", c, se, qrow("l1"))
	}
	try("l1\tr1\there\t-\t-\t?\t-\n")
	if c, _, se := rm("l1"); c != 2 || !strings.Contains(se, "지금 here 로 뜨는 중(주소 아직 모름)") {
		t.Fatalf("주소 모르는 미확정도 거절: %d %q", c, se)
	}
	if c, so, _ := rm("l1", "--force"); c != -1 || !strings.Contains(so, "뺌 l1") || qrow("l1") != nil {
		t.Fatalf("--force 는 넘는다: %d %q", c, so)
	}
	for _, s := range []string{"l1\tr0\there\t-\t-\t?\t-\n", "l1\tr1\there\t-\t-\t-\t-\n", "l1\tr1\there\t-\t-\there/t5\tt5@1\n", ""} {
		try(s)
		if c, so, _ := rm("l1"); c != -1 || !strings.Contains(so, "뺌 l1") {
			t.Fatalf("띄우는 중이 아니면 그대로 뺀다(%q): %d %q", s, c, so)
		}
	}
}

// ② 띄우는 동안 지휘가 같은 이름을 빼고 다시 넣음(줄 ID r1 → r2): 띄운 실행은 새 줄에 적지 않고 그 주인에게 막힘 사건 한 번 —
// 실행 주소·「대기열 밖 — 감사·PR 거울 없음」·키(줄 ID·주소). 고치기 전: 로그 한 줄뿐(사건 0)
func TestRmMidLaunchTellsOwner(t *testing.T) {
	x := rlSetup(t)
	t.Setenv("HC_T_REQ", "1")
	out := dupCapture(t, x.place)
	if !strings.Contains(out, "줄 바뀜 l1") {
		t.Fatalf("줄 바뀜: %q", out)
	}
	rep := x.read("reports")
	if strings.Count(rep, "report 막힘") != 1 || !strings.Contains(rep, "here/t5") || !strings.Contains(rep, "대기열 밖 — 감사·PR 거울 없음") ||
		!strings.Contains(rep, "hc-fill add") || !strings.Contains(rep, "--to t9") || !strings.Contains(rep, "--key hf:offq:l1:r1:here/t5") {
		t.Fatalf("주인 t9 에게 막힘 한 번(키 줄 ID·주소): %q", rep)
	}
	if r := qrow("l1"); r == nil || r.F(qRID) != "r2" || r.F(qState) != "wait" {
		t.Fatalf("새 줄은 그대로 wait: %v", r)
	}
}

// ③ here 는 옛 폴더를 쥔 쪽이 있어 넘김(hc-lane 종료 75), far 에 뜸 — 대기열 로그에 「실패」 낱말 없음, 「넘김 … 다음 기계로 넘김」.
// 고치기 전: 「실패 l1 @here: hc-lane: {"clean":"held",…}」(종료 75 는 미확정으로 읽혀 far 에도 안 띄움)
func TestHeldHandsToNextMachine(t *testing.T) {
	x := rlSetup(t)
	t.Setenv("HC_T_RC_here", "75")
	out := dupCapture(t, x.place)
	if got := x.read("calls"); got != "here\nfar\n" {
		t.Fatalf("here 다음 far: %q\n%s", got, out)
	}
	if strings.Contains(out, "실패") || !strings.Contains(out, "넘김 l1 @here: 다음 기계로 넘김(here 옛 폴더를 아직 쥔 쪽 있음 — 그 기계 hc-sweep이 다음 바퀴에 거둠)") {
		t.Fatalf("넘김 문구: %q", out)
	}
	if r := qrow("l1"); r == nil || r.F(qState) != "up" || r.F(qMach) != "far" {
		t.Fatalf("far 에 뜸: %v", r)
	}
}
