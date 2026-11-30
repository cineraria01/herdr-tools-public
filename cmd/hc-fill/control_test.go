package main

// hc-fill control handoff(제어 기계 넘기기): 가짜 hc — machine ls는 FAKE_MLS를, ls는 FAKE_LS(터미널 목록)를 찍고, exec는 받는 기계를 FAKE_HOME으로 흉내 내 그 sh를 돌린다.
// FAKE_MODE=corrupt는 묶음 바이트를 바꾸고(크기는 같음), cut은 앞 64바이트만 보내고 끊긴다(255). 지우는 동작이 없는지는 모든 원본 파일의
// sha가 넘긴 뒤에도 두 집 어딘가에 그대로 있는지로 본다

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/lockx"
)

// 입력(-i)은 진짜 hc(0.1.22 실측)처럼 8MB까지만 받고 넘으면 그 오류 글·종료 6. FAKE_XLOG가 있으면 exec마다 「in=<0|1> <받은 바이트>」 한 줄
const ctlFakeHC = `#!/bin/sh
case "$1" in
machine) [ -n "${FAKE_MLS_FAIL-}" ] && exit 1; printf '%s\n' "$FAKE_MLS"; exit 0;;
ls) [ -n "${FAKE_LS_FAIL-}" ] && exit 1; printf '%s\n' "$FAKE_LS"; exit 0;;
exec) [ -n "${FAKE_EXEC_FAIL-}" ] && exit 1;;
*) exit 2;;
esac
in=0; n=0
while [ "$1" != -- ]; do [ "$1" = -i ] && in=1; shift; done; shift
if [ $in = 1 ]; then
  f=$(mktemp) || exit 1; cat >"$f"; n=$(wc -c <"$f" | tr -d ' ')
  if [ "$n" -gt 8388608 ]; then rm -f "$f"; echo '{"error":{"kind":"invalid_params","message":"at most 8 MB piped in"}}' >&2; exit 6; fi
  exec <"$f"; rm -f "$f"
fi
[ -z "${FAKE_XLOG-}" ] || echo "in=$in $n" >>"$FAKE_XLOG"
case "${FAKE_MODE-}" in
corrupt) tr a b | HOME="$FAKE_HOME" "$@";;
cut) head -c 64 | HOME="$FAKE_HOME" "$@" >/dev/null 2>&1; exit 255;;
*) HOME="$FAKE_HOME" exec "$@";;
esac
`

// ctlSetup: 이 기계(here) 집과 받는 기계(ctl1) 집. 이 기계에 대기열 상태·기록·손잡이·일지(회전본 하나)를 둔다
func ctlSetup(t *testing.T) (src, dst string) {
	t.Helper()
	src, dst = t.TempDir(), t.TempDir()
	bin := t.TempDir()
	if err := os.WriteFile(bin+"/hc", []byte(ctlFakeHC), 0o755); err != nil {
		t.Fatal(err)
	}
	// 진짜 launchctl을 부르지 않게(대기열 지킴이 작업이 실렸나 — FAKE_LAUNCHD가 있으면 실림)
	if err := os.WriteFile(bin+"/launchctl", []byte("#!/bin/sh\n[ -n \"${FAKE_LAUNCHD-}\" ] && exit 0\nexit 113\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_HOME", dst)
	t.Setenv("FAKE_MLS", `{"machines":[{"name":"ctl1","state":"connected"},{"name":"w2","state":"connected"}]}`)
	t.Setenv("FAKE_LS", `{"terminals":[]}`)
	ctlAt(t, src, "here")
	for p, body := range map[string]string{
		".local/share/hc-fill/queue.tsv":            "a\tb\tqueued\n",
		".local/share/hc-fill/briefs/added/x.md":    "지시문 aaaa\n",
		".local/share/hc-fill/runs/x-run.md":        "run\n",
		".local/state/hc-fill/watch.log":            "--- 바퀴\n", // 바퀴 로그 — 묶지 않고 이 기계 .moved- 사본에 남는다(ctlSkip)
		".local/state/hc-fill/seen.tsv":             "x\t1\n",
		".local/state/herdr-ops/knobs.tsv":          "idle 20\n",
		".local/state/herdr-tools/journal.jsonl":    "{\"a\":1}\n",
		".local/state/herdr-tools/journal.jsonl.20": "{\"a\":0}\n",
	} {
		ctlWrite(t, filepath.Join(src, p), body)
	}
	return src, dst
}

// ctlAt: 이 프로세스를 그 집의 그 기계로
func ctlAt(t *testing.T, home, local string) {
	t.Helper()
	oh, od, ol := HOME, DATA, LOCAL
	t.Cleanup(func() { HOME, DATA, LOCAL = oh, od, ol })
	HOME, DATA, LOCAL = home, home+"/.local/share/hc-fill", local
	Q, LED, AT = DATA+"/queue.tsv", DATA+"/inbox.tsv", DATA+"/audit.tsv"
	t.Setenv("HERDR_TOOLS_JOURNAL", home+"/.local/state/herdr-tools/journal.jsonl")
}

func ctlWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ctlFiles: 집 아래 보통 파일마다 sha256 → 경로(잠금 파일·일지 새 줄처럼 넘김이 만드는 것은 빼지 않는다 — 원본 sha가 남는지만 본다)
func ctlFiles(t *testing.T, homes ...string) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, h := range homes {
		filepath.Walk(h, func(p string, fi os.FileInfo, err error) error {
			// 지금 일지는 넘김이 줄을 더하는 파일 — 원본이 앞에 그대로 남는지는 ctlJournalKept로 따로 본다
			if err == nil && fi.Mode().IsRegular() && fi.Name() != "journal.jsonl" {
				b, _ := os.ReadFile(p)
				s := sha256.Sum256(b)
				m[hex.EncodeToString(s[:])] = p
			}
			return nil
		})
	}
	return m
}

// ctlJournalKept: 일지 p가 처음 줄({"a":1})로 시작하고 넘김 줄(control handoff want)이 있다
func ctlJournalKept(t *testing.T, p, want string) {
	t.Helper()
	j := ctlRead(t, p)
	if !strings.HasPrefix(j, "{\"a\":1}\n") || !strings.Contains(j, "control handoff") || !strings.Contains(j, want) {
		t.Errorf("일지 %s: %q", p, j)
	}
}

func ctlRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("읽기: %v", err)
	}
	return string(b)
}

// 넘김: 받는 쪽 파일이 같고, 이 기계 사본은 .moved-로 남고, 원본 sha 하나도 사라지지 않는다. 되돌리기(같은 명령을 반대로)도 같은 길
func TestControlHandoffAndBack(t *testing.T) {
	src, dst := ctlSetup(t)
	before := ctlFiles(t, src)
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Fatalf("넘김 종료 %d", rc)
	}
	for r, want := range map[string]string{"state/hc-fill/seen.tsv": "x\t1\n", "state/herdr-ops/knobs.tsv": "idle 20\n"} {
		if got := ctlRead(t, dst+"/.local/"+r); got != want {
			t.Errorf("%s: %q", r, got)
		}
	}
	mv, _ := filepath.Glob(src + "/.local/share/hc-fill.moved-*")
	if len(mv) != 1 {
		t.Fatalf(".moved- 사본: %v", mv)
	}
	for _, r := range []string{"queue.tsv", "briefs/added/x.md", "runs/x-run.md"} {
		if got, want := ctlRead(t, dst+"/.local/share/hc-fill/"+r), ctlRead(t, mv[0]+"/"+r); got != want {
			t.Errorf("%s: 받은 쪽 %q, 이 기계 사본 %q", r, got, want)
		}
	}
	if got := ctlRead(t, dst+"/.local/state/herdr-tools/journal.jsonl.20"); got != "{\"a\":0}\n" {
		t.Errorf("일지 회전본: %q", got)
	}
	ctlJournalKept(t, dst+"/.local/state/herdr-tools/journal.jsonl", "시작") // 넘김 줄은 새 제어 기계 일지에
	// 대기열 자리는 표식 하나만 든 폴더(DATA/handed-off) — 대기열 명령은 입구 ctlGate가 막고(TestControlMarkGate), 다음 할 일(설정 local 줄)을 적는다
	ents, err := os.ReadDir(DATA)
	if err != nil || len(ents) != 1 || ents[0].Name() != "handed-off" {
		t.Fatalf("넘긴 뒤 대기열 자리는 표식만 든 폴더여야: %v %v", ents, err)
	}
	if m := ctlMark(); !strings.Contains(m, "ctl1로 넘겼다") || !strings.Contains(m, "local ctl1") {
		t.Errorf("표식 글: %q", m)
	}
	ctlJournalKept(t, src+"/.local/state/herdr-tools/journal.jsonl.moved-"+strings.TrimPrefix(filepath.Base(mv[0]), "hc-fill.moved-"), "")
	if j := ctlRead(t, src+"/.local/state/herdr-tools/journal.jsonl"); !strings.Contains(j, "sha256") || !strings.Contains(j, "됨") {
		t.Errorf("이 기계 새 일지에 넘김 끝 줄(크기·sha256)이 없다: %q", j) // 감사 atpat2b 낮음 1
	}
	if out := captured(t, func() { ctlStatus() }); !strings.Contains(out, "넘김 표식") {
		t.Errorf("status가 넘김 표식을 안 보인다:\n%s", out)
	}
	if rc := ctlHandoff("ctl1", false); rc != 1 { // 표식 상태에서 다시 넘기기(감사 atpat2b 낮음 2)
		t.Errorf("이미 넘긴 기계에서 다시 넘김 종료 %d, 1이어야", rc)
	}
	// 표식이 있어도 이 기계에서 도는 레인 쪽 파일은 쓴다 — 띄울 때 run 지시문 쓰기(launch2.go)와 같은 sh(감사 atpat2b 중간 1)
	lane := exec.Command("sh", "-c", `d=$HOME/.local/share/hc-fill/runs && mkdir -p "$d" && cat >"$d/y-run.md" && mkdir -p "$HOME/.local/share/hc-fill/verdicts/y" && echo v >"$HOME/.local/share/hc-fill/verdicts/y/v1"`)
	lane.Env, lane.Stdin = append(os.Environ(), "HOME="+src), strings.NewReader("레인\n")
	if out, err := lane.CombinedOutput(); err != nil {
		t.Fatalf("표식이 있는 기계에 레인 쪽 파일을 못 씀: %v %s", err, out)
	}
	after := ctlFiles(t, src, dst)
	for s, p := range before {
		if _, ok := after[s]; !ok {
			t.Errorf("원본 %s의 내용이 두 집 어디에도 없다", p)
		}
	}
	// 되돌리기: 받은 기계에서 같은 명령을 반대로
	t.Setenv("FAKE_HOME", src)
	t.Setenv("FAKE_MLS", `{"machines":[{"name":"here","state":"connected"}]}`)
	ctlAt(t, dst, "ctl1")
	if rc := ctlHandoff("here", false); rc != 0 {
		t.Fatalf("되돌림 종료 %d", rc)
	}
	if got := ctlRead(t, src+"/.local/share/hc-fill/queue.tsv"); got != "a\tb\tqueued\n" {
		t.Errorf("되돌린 대기열: %q", got)
	}
	// 되돌려 받으면 표식은 사라지고(폴더째 .before-), 그동안 쓴 레인 쪽 파일은 새 자리에도
	if _, err := os.Stat(src + "/.local/share/hc-fill/handed-off"); err == nil {
		t.Errorf("되돌려 받았는데 넘김 표식이 남았다")
	}
	if got := ctlRead(t, src+"/.local/share/hc-fill/runs/y-run.md"); got != "레인\n" {
		t.Errorf("되돌려 받은 뒤 그 기계 레인 run 지시문: %q", got)
	}
	if got := ctlRead(t, src+"/.local/share/hc-fill/verdicts/y/v1"); got != "v\n" {
		t.Errorf("되돌려 받은 뒤 그 기계 레인 판정: %q", got)
	}
	back := ctlFiles(t, src, dst)
	for s, p := range before {
		if _, ok := back[s]; !ok {
			t.Errorf("되돌린 뒤 원본 %s의 내용이 없다", p)
		}
	}
	if mv2, _ := filepath.Glob(src + "/.local/share/hc-fill.moved-*"); len(mv2) != 1 {
		t.Errorf("처음 넘긴 이 기계 사본이 그대로여야 한다: %v", mv2)
	}
}

// 대조 실패·도중 끊김: 이 기계 상태는 그대로(이름 안 바꿈), 받는 쪽은 .part만 남고 자리에는 아무것도 없다
func TestControlHandoffBadTransfer(t *testing.T) {
	for _, mode := range []string{"corrupt", "cut"} {
		t.Run(mode, func(t *testing.T) {
			src, dst := ctlSetup(t)
			t.Setenv("FAKE_MODE", mode)
			before := ctlFiles(t, src)
			if rc := ctlHandoff("ctl1", false); rc != 1 {
				t.Fatalf("종료 %d, 1이어야", rc)
			}
			if got := ctlRead(t, DATA+"/queue.tsv"); got != "a\tb\tqueued\n" {
				t.Errorf("이 기계 대기열: %q", got)
			}
			if mv, _ := filepath.Glob(src + "/.local/*/*.moved-*"); len(mv) != 0 {
				t.Errorf("이름을 바꾸면 안 된다: %v", mv)
			}
			if part, _ := filepath.Glob(dst + "/.local/share/hc-fill-handoff/*.tar.part"); len(part) != 1 {
				t.Errorf(".part: %v", part)
			}
			if _, err := os.Stat(dst + "/.local/share/hc-fill"); err == nil {
				t.Errorf("받는 쪽 자리에 풀리면 안 된다")
			}
			now := ctlFiles(t, src)
			for s, p := range before {
				if _, ok := now[s]; !ok {
					t.Errorf("이 기계 %s가 바뀌었다", p)
				}
			}
			ctlJournalKept(t, src+"/.local/state/herdr-tools/journal.jsonl", "실패")
		})
	}
}

// 대기열이 돌면 거절(75), --dry-run은 아무것도 바꾸지 않고 할 일만, 제어 기계가 아니면 1, 기계 목록을 못 읽으면 75, 목록에 없는 기계는 1
func TestControlHandoffRefusals(t *testing.T) {
	src, dst := ctlSetup(t)
	before := ctlFiles(t, src)
	check := func(name string) {
		t.Helper()
		now := ctlFiles(t, src)
		if len(now) != len(before) {
			t.Errorf("%s: 이 기계 파일 수 %d → %d", name, len(before), len(now))
		}
		if ents, _ := os.ReadDir(dst); len(ents) != 0 {
			t.Errorf("%s: 받는 쪽에 무언가 생겼다", name)
		}
	}
	f, busy, err := lockx.TryLock(DATA + "/watch.lock")
	if err != nil || busy {
		t.Fatal(busy, err)
	}
	before = ctlFiles(t, src)
	if rc := ctlHandoff("ctl1", false); rc != 75 {
		t.Errorf("watch가 돌 때 종료 %d, 75여야", rc)
	}
	check("watch 돎")
	f.Close()
	if rc := ctlHandoff("ctl1", true); rc != 0 {
		t.Errorf("dry-run 종료 %d", rc)
	}
	check("dry-run")
	if rc := ctlHandoff("nope", false); rc != 1 {
		t.Errorf("목록에 없는 기계 종료 %d", rc)
	}
	LOCAL = "w2"
	if rc := ctlHandoff("ctl1", false); rc != 1 {
		t.Errorf("제어 기계가 아닐 때 종료 %d", rc)
	}
	LOCAL = "here"
	t.Setenv("FAKE_MLS_FAIL", "1")
	if rc := ctlHandoff("ctl1", false); rc != 75 {
		t.Errorf("기계 목록 모름 종료 %d", rc)
	}
	check("거절들")
	if !strings.Contains(ctlRead(t, DATA+"/queue.tsv"), "queued") {
		t.Error("대기열이 바뀌었다")
	}
}

// 받는 쪽에 이미 대기열 자리(레인 run 지시문 등)가 있으면 덮지 않고 .before-로 이름을 바꾸고, 그 runs/는 새 자리에도 둔다
func TestControlHandoffKeepsTargetState(t *testing.T) {
	_, dst := ctlSetup(t)
	ctlWrite(t, dst+"/.local/share/hc-fill/runs/y-run.md", "그 기계 레인\n")
	ctlWrite(t, dst+"/.local/share/hc-fill/runs/x-run.md", "그 기계 판\n")
	ctlWrite(t, dst+"/.local/share/hc-fill/reports/y.md", "그 기계 보고\n")
	ctlWrite(t, dst+"/.local/share/hc-fill/verdicts/y/v1", "판정\n")
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Fatalf("종료 %d", rc)
	}
	bf, _ := filepath.Glob(dst + "/.local/share/hc-fill.before-*")
	if len(bf) != 1 || ctlRead(t, bf[0]+"/runs/y-run.md") != "그 기계 레인\n" {
		t.Fatalf(".before- 사본: %v", bf)
	}
	if got := ctlRead(t, dst+"/.local/share/hc-fill/runs/y-run.md"); got != "그 기계 레인\n" {
		t.Errorf("그 기계 레인 run 지시문: %q", got)
	}
	if got := ctlRead(t, dst+"/.local/share/hc-fill/runs/x-run.md"); got != "run\n" {
		t.Errorf("겹친 이름은 보낸 쪽 판이어야: %q", got)
	}
	// 그 기계에서 돌던 레인의 보고·판정도 새 자리에(감사 atpasb9 중간 1 — 제어 기계가 그 자리로 읽는다)
	if got := ctlRead(t, dst+"/.local/share/hc-fill/reports/y.md"); got != "그 기계 보고\n" {
		t.Errorf("그 기계 레인 보고: %q", got)
	}
	if got := ctlRead(t, dst+"/.local/share/hc-fill/verdicts/y/v1"); got != "판정\n" {
		t.Errorf("그 기계 레인 판정: %q", got)
	}
}

// 보내는 기계·받는 기계에 떠 있는 줄(그 주소·이름이 터미널 목록에 살아 있는 레인·감사)이 있으면 75로 거절(그 레인 파일 자리가 이름이
// 바뀐다), dry-run은 그 수를 찍는다. 다른 기계에 떠 있는 줄은 넘김을 막지 않는다(감사 atpasb9 중간 1)
func TestControlHandoffLiveLanes(t *testing.T) {
	for m, addr := range map[string]string{"here": "t3", "ctl1": "ctl1/t3"} {
		t.Run(m, func(t *testing.T) {
			src, dst := ctlSetup(t)
			ctlWrite(t, DATA+"/queue.tsv", ctlUp("busy", m, addr)+"\n")
			t.Setenv("FAKE_LS", ctlTerms(addr, "busy"))
			before := ctlFiles(t, src)
			if out := captured(t, func() { ctlHandoff("ctl1", true) }); !strings.Contains(out, "떠 있는 줄 1개(busy)") {
				t.Errorf("dry-run이 떠 있는 줄을 안 찍는다:\n%s", out)
			}
			if rc := ctlHandoff("ctl1", false); rc != 75 {
				t.Fatalf("떠 있는 줄이 있을 때 종료 %d, 75여야", rc)
			}
			now := ctlFiles(t, src) // 잠금 파일(빈 파일)은 새로 생길 수 있다 — 원본 내용이 남는지만
			for s, p := range before {
				if _, ok := now[s]; !ok {
					t.Errorf("이 기계 %s가 바뀌었다", p)
				}
			}
			if _, err := os.Stat(DATA + "/queue.tsv"); err != nil {
				t.Errorf("대기열이 그 자리에 없다: %v", err)
			}
			if ents, _ := os.ReadDir(dst); len(ents) != 0 {
				t.Errorf("받는 쪽에 무언가 생겼다")
			}
		})
	}
	_, _ = ctlSetup(t)
	ctlWrite(t, DATA+"/queue.tsv", ctlUp("far", "w2", "w2/t3")+"\n")
	t.Setenv("FAKE_LS", ctlTerms("w2/t3", "far"))
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Errorf("다른 기계의 떠 있는 줄은 막지 않아야: 종료 %d", rc)
	}
}

// 오래 쓴 대기열: 저장된 상태 칸 up은 레인이 끝나도 남는다(되돌려준 줄은 sent). 터미널이 없거나 그 주소를 다른 이름이 쓰면(재사용된
// 주소) 끝난 줄이라 넘김을 막지 않고, dry-run에 「떠 있는 줄」 줄이 없다(지휘 실측 — 163줄 가운데 떠 있는 것은 1줄). 끝난 감사 줄도 같다
func TestControlHandoffEndedLanes(t *testing.T) {
	src, dst := ctlSetup(t)
	var q []string
	for i := range 6 {
		q = append(q, ctlUp(fmt.Sprintf("done%d", i), "here", fmt.Sprintf("t%d", i)))
	}
	q = append(q, ctlUp("done-there", "ctl1", "ctl1/t7"), strings.Replace(ctlQRow("back", "here", "t8", "-", "-"), "\twait\t", "\tsent\t", 1),
		ctlAudit("audit-x1", "here", "t9", "done0"))
	ctlWrite(t, DATA+"/queue.tsv", strings.Join(q, "\n")+"\n")
	t.Setenv("FAKE_LS", ctlTerms("t0", "someone-else")) // done0의 주소를 남이 쓴다
	if out := captured(t, func() { ctlHandoff("ctl1", true) }); strings.Contains(out, "떠 있는") || strings.Contains(out, "모름") {
		t.Errorf("끝난 줄만 있는데 dry-run이 떠 있는 줄을 찍는다:\n%s", out)
	}
	before := ctlFiles(t, src)
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Fatalf("끝난 줄만 있을 때 종료 %d, 0이어야", rc)
	}
	now := ctlFiles(t, src, dst)
	for s, p := range before {
		if _, ok := now[s]; !ok {
			t.Errorf("원본 %s가 사라졌다", p)
		}
	}
}

// 이 기계에 실제로 떠 있는 줄 1 + 끝난 up 줄 여럿 → 거절(75), 글에는 그 1줄 이름만. 떠 있는 감사 줄도 센다. 많으면 앞 다섯과 「외 N」
func TestControlHandoffLiveAmongEnded(t *testing.T) {
	_, _ = ctlSetup(t)
	var q []string
	for i := range 8 {
		q = append(q, ctlUp(fmt.Sprintf("done%d", i), "here", fmt.Sprintf("t%d", i)))
	}
	q = append(q, ctlUp("live1", "here", "t20"), ctlAudit("audit-x1", "ctl1", "ctl1/t21", "done0"))
	ctlWrite(t, DATA+"/queue.tsv", strings.Join(q, "\n")+"\n")
	t.Setenv("FAKE_LS", ctlTerms("t20", "live1"))
	if out := captured(t, func() { ctlHandoff("ctl1", true) }); !strings.Contains(out, "떠 있는 줄 1개(live1)") || strings.Contains(out, "done") {
		t.Errorf("dry-run은 떠 있는 1줄만:\n%s", out)
	}
	var rc int
	if se := ctlStderr(t, func() { rc = ctlHandoff("ctl1", false) }); rc != 75 || !strings.Contains(se, "떠 있는 줄 1개(live1)") || strings.Contains(se, "done") {
		t.Fatalf("종료 %d(75여야), 글: %s", rc, se)
	}
	t.Setenv("FAKE_LS", `{"terminals":[{"address":"ctl1/t21","name":"audit-x1","status":{"state":"working"}}]}`)
	if rc := ctlHandoff("ctl1", false); rc != 75 {
		t.Fatalf("받는 기계에 떠 있는 감사 줄: 종료 %d, 75여야", rc)
	}
	var ts []string
	for i := range 8 {
		ts = append(ts, fmt.Sprintf(`{"address":"t%d","name":"done%d","status":{"state":"working"}}`, i, i))
	}
	t.Setenv("FAKE_LS", `{"terminals":[`+strings.Join(ts, ",")+`]}`)
	if out := captured(t, func() { ctlHandoff("ctl1", true) }); !strings.Contains(out, "떠 있는 줄 8개(done0,done1,done2,done3,done4 외 3)") {
		t.Errorf("많으면 앞 다섯과 외 N:\n%s", out)
	}
}

// 터미널 목록을 못 읽거나(hc ls 실패) 그 기계 연결을 모르면 떠 있는지 모름 — 떠 있는 것으로 세어 거절하고 「모름 n줄」을 따로 적는다
func TestControlHandoffLiveUnknown(t *testing.T) {
	src, dst := ctlSetup(t)
	ctlWrite(t, DATA+"/queue.tsv", ctlUp("maybe", "here", "t3")+"\n"+ctlUp("far", "ctl1", "ctl1/t4")+"\n")
	t.Setenv("FAKE_LS_FAIL", "1")
	if out := captured(t, func() { ctlHandoff("ctl1", true) }); !strings.Contains(out, "모름 2줄(maybe(hc ls 못 읽음),far(hc ls 못 읽음))") {
		t.Errorf("dry-run이 모름을 안 찍는다:\n%s", out)
	}
	before := ctlFiles(t, src)
	var rc int
	if se := ctlStderr(t, func() { rc = ctlHandoff("ctl1", false) }); rc != 75 || !strings.Contains(se, "모름 2줄") {
		t.Fatalf("모름일 때 종료 %d(75여야), 글: %s", rc, se)
	}
	if ents, _ := os.ReadDir(dst); len(ents) != 0 {
		t.Errorf("받는 쪽에 무언가 생겼다")
	}
	now := ctlFiles(t, src)
	for s, p := range before {
		if _, ok := now[s]; !ok {
			t.Errorf("이 기계 %s가 바뀌었다", p)
		}
	}
}

// ctlUp: 저장된 상태 칸이 up인 대기열 한 줄
func ctlUp(name, mach, addr string) string {
	return strings.Replace(ctlQRow(name, mach, addr, "-", "-"), "\twait\t", "\tup\t", 1)
}

// ctlAudit: 레인 lane의 감사 줄(감사 칸 audit=<레인>, 상태 up)
func ctlAudit(name, mach, addr, lane string) string {
	c := strings.Split(ctlUp(name, mach, addr), "\t")
	c[qAudit-1] = "audit=" + lane
	return strings.Join(c, "\t")
}

// ctlTerms: hc ls --json 꼴 — 그 주소에 그 이름 터미널 하나
func ctlTerms(addr, name string) string {
	return fmt.Sprintf(`{"terminals":[{"address":%q,"name":%q,"status":{"state":"working"}}]}`, addr, name)
}

// ctlStderr: f가 표준 오류에 쓴 글
func ctlStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	f()
	w.Close()
	os.Stderr = old
	return <-done
}

// ctlQRow: 대기열 한 줄(qNF-1칸) — 기계·주소·남긴것·주인만 정한다
func ctlQRow(name, mach, addr, stuck, owner string) string {
	c := make([]string, qNF-1)
	for i := range c {
		c[i] = "-"
	}
	c[qName-1], c[qState-1], c[qMach-1], c[qAddr-1], c[qStuck-1], c[qOwner-1] = name, "wait", mach, addr, stuck, owner // 떠 있는 줄이면 거절된다
	return strings.Join(c, "\t")
}

// 넘길 때 주소 칸(rename.go 표): 접두 없는 주소 → <옛 제어 기계>/…, 받는 기계 것 → 접두 뗌, -·다른 기계·pending:·글 칸은 그대로.
// 이 기계 원본은 바이트 그대로, dry-run은 바뀔 줄 수만 찍고, 되돌리면 처음 바이트로 돌아온다(받는 기계 것은 다시 이 기계 터미널)
func TestControlHandoffOwnerPrefix(t *testing.T) {
	src, dst := ctlSetup(t)
	q := strings.Join([]string{
		ctlQRow("bare", "here", "t9", "here=t7,w2=w2/t3", "t5"),
		ctlQRow("other", "w2", "w2/t1", "-", "w2/t4"),
		ctlQRow("none", "here", "pending:here", "-", "-"),
		ctlQRow("there", "ctl1", "ctl1/t6", "ctl1=ctl1/t6", "ctl1/t2"),
	}, "\n") + "\n"
	rl := "#since\t2026-11-30T00:00:00Z\n" +
		"f1\tlane1\tmain\t보냄\tt8\t2026-11-30T01:00:00Z\tt5\t글 t5\n" +
		"f1\tlane1\tmain\t넣음\tlane1-fix\t2026-11-30T01:01:00Z\t-\t글\n"
	ctlWrite(t, DATA+"/queue.tsv", q)
	ctlWrite(t, DATA+"/reland.tsv", rl)
	ctlWrite(t, DATA+"/onland/x.pending", "") // 빈 파일도 그대로
	if out := captured(t, func() { ctlHandoff("ctl1", true) }); !strings.Contains(out, "queue.tsv 2줄") || !strings.Contains(out, "reland.tsv 1줄") {
		t.Errorf("dry-run 줄 수:\n%s", out)
	}
	if got := ctlRead(t, DATA+"/queue.tsv"); got != q {
		t.Fatalf("dry-run이 대기열을 바꿨다: %q", got)
	}
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Fatalf("넘김 종료 %d", rc)
	}
	want := strings.Join([]string{
		ctlQRow("bare", "here", "here/t9", "here=here/t7,w2=w2/t3", "here/t5"),
		ctlQRow("other", "w2", "w2/t1", "-", "w2/t4"),
		ctlQRow("none", "here", "pending:here", "-", "-"),
		ctlQRow("there", "ctl1", "t6", "ctl1=t6", "t2"),
	}, "\n") + "\n"
	if got := ctlRead(t, dst+"/.local/share/hc-fill/queue.tsv"); got != want {
		t.Errorf("받은 대기열:\n%s\n바라는 것:\n%s", got, want)
	}
	// 보냄 줄의 주소·주인만 — 넣음 줄의 레인 이름 칸(lane1-fix)은 주소가 아니다
	wantRL := strings.Replace(rl, "보냄\tt8\t2026-11-30T01:00:00Z\tt5", "보냄\there/t8\t2026-11-30T01:00:00Z\there/t5", 1)
	if got := ctlRead(t, dst+"/.local/share/hc-fill/reland.tsv"); got != wantRL {
		t.Errorf("받은 다시 맞춤 장부:\n%s", got)
	}
	mv, _ := filepath.Glob(src + "/.local/share/hc-fill.moved-*")
	if len(mv) != 1 || ctlRead(t, mv[0]+"/queue.tsv") != q {
		t.Fatalf("이 기계 사본은 원본 바이트 그대로여야: %v", mv)
	}
	// 되돌리기: ctl1에서 here로 — here/… 은 here의 터미널로 접두가 떼어져 처음 바이트로
	t.Setenv("FAKE_HOME", src)
	t.Setenv("FAKE_MLS", `{"machines":[{"name":"here","state":"connected"}]}`)
	ctlAt(t, dst, "ctl1")
	if rc := ctlHandoff("here", false); rc != 0 {
		t.Fatalf("되돌림 종료 %d", rc)
	}
	if got := ctlRead(t, src+"/.local/share/hc-fill/queue.tsv"); got != q {
		t.Errorf("되돌린 대기열이 처음과 다르다:\n%s", got)
	}
	if got := ctlRead(t, src+"/.local/share/hc-fill/reland.tsv"); got != rl {
		t.Errorf("되돌린 장부가 처음과 다르다:\n%s", got)
	}
}

// 넘김 표식이 있는 기계에서 지은 hc-fill을 친다(입구 ctlGate → 결정표 ctlRule 「넘김 표식」 칸): 제어 기계로 판정되는 동안 대기열 명령은
// 읽기만 하는 것까지 75·표식 글·대기열 그대로, 사용법·--version·--skill·control은 표식 전에
func TestControlMarkGate(t *testing.T) {
	k := newFillKit(t)
	mark := "제어 기계를 ctl1로 넘겼다(20261130T000000). 다음: 설정 x의 local here 줄을 local ctl1로 바꿔 모든 기계에 맞춘다."
	if err := os.WriteFile(k.data+"/handed-off", []byte(mark+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	q := ctlRead(t, k.data+"/queue.tsv")
	bin := filepath.Dir(k.bin)
	run := func(args ...string) (string, string, int) { // 막지 못하면 watch가 끝없이 돈다 — 20초 뒤 죽여 실패로
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, k.bin, args...)
		c.Env = k.env
		var o, e strings.Builder
		c.Stdout, c.Stderr = &o, &e
		_ = c.Run() // 종료 코드는 ProcessState로 본다(죽였으면 -1)
		return o.String(), e.String(), c.ProcessState.ExitCode()
	}
	for _, v := range []struct{ name, hc string }{
		{"모름·이 기계 이름 = local", ""}, // newFillKit의 가짜 hc는 machine ls를 모른다(HC_LANE_MACHINE=here)
		{"예(목록에 local 없음)", "#!/bin/sh\n[ \"$1 $2\" = \"machine ls\" ] && { echo '{\"machines\":[{\"name\":\"ctl1\",\"state\":\"connected\"}]}'; exit 0; }\n[ \"$1 $2\" = \"ls --json\" ] && { echo '{\"terminals\":[]}'; exit 0; }\nexit 1\n"},
	} {
		if v.hc != "" {
			if err := os.WriteFile(bin+"/hc", []byte(v.hc), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, a := range [][]string{{"status"}, {"ls", "--json"}, {"add", "--name", "n1", "--project", "app", "--brief", "/nowhere/n.md"}, {"rm", "lane-a"}, {"watch"}, {"run", "--dry-run"}} {
			_, se, rc := run(a...)
			if rc != 75 || !strings.Contains(se, "제어 기계를 넘겼다") || !strings.Contains(se, "local ctl1") {
				t.Errorf("%s %v: 75·표식 글이어야 — %d %q", v.name, a, rc, se)
			}
		}
		for _, c := range []struct {
			args []string
			rc   int
		}{{[]string{"--help"}, 2}, {[]string{"nope"}, 2}, {[]string{"add", "--help"}, 2}, {[]string{"--version"}, 0}, {[]string{"--skill"}, 0}} {
			if _, se, rc := run(c.args...); rc != c.rc || strings.Contains(se, "넘겼다") {
				t.Errorf("%s %v: 표식보다 먼저 종료 %d여야 — %d %q", v.name, c.args, c.rc, rc, se)
			}
		}
		if out, se, rc := run("control", "status"); rc != 0 || !strings.Contains(out, "넘김 표식") {
			t.Errorf("%s control status: 0·표식 글이어야 — %d %q %q", v.name, rc, out, se)
		}
		if got := ctlRead(t, k.data+"/queue.tsv"); got != q {
			t.Errorf("%s: 막힌 명령이 대기열을 바꿨다:\n%s", v.name, got)
		}
	}
}
