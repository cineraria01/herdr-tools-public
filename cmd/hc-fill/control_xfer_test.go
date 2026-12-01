package main

// 넘기기 보내기(controlxfer.go, 재감사 H1): 가짜 hc는 진짜처럼 -i 입력을 8MB까지만 받는다(control_test.go ctlFakeHC). 8MB 넘는 상태가
// 조각(7MB 이하)으로 가서 받는 쪽에서 크기·sha256이 맞고, 바퀴 로그는 묶지 않으며(이 기계 .moved- 사본에 남음), dry-run이 크기·조각 수·한도를 찍는다

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"herdr-tools/internal/lockx"
)

// ctlBig: n바이트 파일(꼴이 매번 같은 가짜 내용)
func ctlBig(t *testing.T, p string, n int) {
	t.Helper()
	b := bytes.Repeat([]byte("0123456789abcdef"), n/16+1)[:n]
	ctlWrite(t, p, string(b))
}

func TestControlHandoffChunks(t *testing.T) {
	src, dst := ctlSetup(t)
	xlog := t.TempDir() + "/x.log"
	t.Setenv("FAKE_XLOG", xlog)
	ctlBig(t, DATA+"/runs/big.md", 20<<20) // 묶음 하나로는 실제 hc 한도(8MB)를 넘는다
	ctlBig(t, src+"/.local/state/hc-fill/gc.log", 3<<20)
	want := sha256.Sum256([]byte(ctlRead(t, DATA+"/runs/big.md")))
	out := captured(t, func() { ctlHandoff("ctl1", true) })
	if !strings.Contains(out, "조각 3개로 보냄(hc exec -i 한 번 한도 7340032바이트") || !strings.Contains(out, "묶음: ") {
		t.Errorf("dry-run이 묶음 크기·조각 수·한도를 안 찍는다:\n%s", out)
	}
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Fatalf("넘김 종료 %d", rc)
	}
	if got := sha256.Sum256([]byte(ctlRead(t, dst+"/.local/share/hc-fill/runs/big.md"))); got != want {
		t.Errorf("받은 큰 파일 sha가 다르다")
	}
	var chunks int
	for _, l := range strings.Split(strings.TrimSpace(ctlRead(t, xlog)), "\n") {
		var in, n int
		fmt.Sscanf(l, "in=%d %d", &in, &n)
		if in == 1 {
			chunks++
			if n > carryMax {
				t.Errorf("조각 %d바이트 — 한도 %d를 넘는다", n, carryMax)
			}
		}
	}
	if chunks != 3 {
		t.Errorf("조각 %d번 보냄, 3번이어야:\n%s", chunks, ctlRead(t, xlog))
	}
	// 바퀴 로그는 안 가고 이 기계 .moved- 사본에 그대로
	if _, err := os.Stat(dst + "/.local/state/hc-fill/gc.log"); err == nil {
		t.Errorf("바퀴 로그가 묶음에 들었다")
	}
	mv, _ := filepath.Glob(src + "/.local/state/hc-fill.moved-*")
	if len(mv) != 1 || len(ctlRead(t, mv[0]+"/gc.log")) != 3<<20 {
		t.Errorf("바퀴 로그가 이 기계 사본에 없다: %v", mv)
	}
}

// 가운데 조각이 끊기면(가짜 hc가 두 번째 -i에서 255) 받는 쪽은 .part뿐, 이 기계는 그대로(1)
func TestControlHandoffChunkCut(t *testing.T) {
	src, dst := ctlSetup(t)
	ctlBig(t, DATA+"/runs/big.md", 10<<20)
	bin := filepath.Dir(ctlHCPath(t))
	cnt := t.TempDir() + "/n"
	wrap := "#!/bin/sh\ncase \" $* \" in *' -i '*) echo x >>" + cnt + "; [ \"$(wc -l <" + cnt + ")\" -ge 2 ] && { cat >/dev/null; exit 255; };; esac\nexec " + bin + "/hc.real \"$@\"\n"
	if err := os.Rename(bin+"/hc", bin+"/hc.real"); err != nil {
		t.Fatal(err)
	}
	ctlWrite(t, bin+"/hc", wrap)
	os.Chmod(bin+"/hc", 0o755)
	before := ctlFiles(t, src)
	if rc := ctlHandoff("ctl1", false); rc != 1 {
		t.Fatalf("끊긴 넘김 종료 %d, 1이어야", rc)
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
}

// 넘긴 직후 설정을 바꾸기 전(두 기계 모두 local here — 받은 ctl1은 클라이언트로 판정)에 안내대로 ctl1에서 control handoff here →
// 되돌아가고 주소 칸은 처음 바이트로(재감사 M14). 받은 적 없는 클라이언트는 여전히 거절(1)
func TestControlHandoffBackBeforeConf(t *testing.T) {
	src, dst := ctlSetup(t)
	q := ctlQRow("bare", "here", "t9", "-", "t5") + "\n" + ctlQRow("there", "ctl1", "ctl1/t6", "-", "ctl1/t2") + "\n"
	ctlWrite(t, DATA+"/queue.tsv", q)
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Fatalf("넘김 종료 %d", rc)
	}
	if m := ctlMark(); !strings.Contains(m, "설정 local을 바꾸기 전이면 그것뿐") {
		t.Errorf("표식 글에 되돌리기 갈래가 없다: %q", m)
	}
	// ctl1: 설정 그대로(local here), 그 기계 목록에 here가 있다 → 클라이언트
	t.Setenv("FAKE_HOME", src)
	t.Setenv("FAKE_MLS", `{"machines":[{"name":"here","state":"connected"}]}`)
	t.Setenv("HC_LANE_MACHINE", "ctl1")
	ctlAt(t, dst, "here")
	if out := captured(t, func() { ctlStatus() }); !strings.Contains(out, "제어 기계가 아니다") || !strings.Contains(out, "넘겨받은 대기열 상태가 있다") {
		t.Errorf("받은 클라이언트의 status:\n%s", out)
	}
	if out := captured(t, func() { ctlHandoff("here", true) }); !strings.Contains(out, "설정은 그대로 둔다") || !strings.Contains(out, "접두 없는 주소 → ctl1/") {
		t.Errorf("되돌려 보냄 dry-run:\n%s", out)
	}
	if rc := ctlHandoff("here", false); rc != 0 {
		t.Fatalf("설정 바꾸기 전 되돌림 종료 %d", rc)
	}
	if got := ctlRead(t, src+"/.local/share/hc-fill/queue.tsv"); got != q {
		t.Errorf("되돌린 대기열이 처음과 다르다:\n%s", got)
	}
	if _, err := os.Stat(src + "/.local/share/hc-fill/handed-off"); err == nil {
		t.Errorf("되돌려 받았는데 here에 넘김 표식이 남았다")
	}
	if m := ctlMark(); !strings.Contains(m, "돌려보냈다") || !strings.Contains(m, "바꿀 것 없다") {
		t.Errorf("ctl1 표식: %q", m)
	}
	// 받은 적 없는 클라이언트(w2 흉내 — 새 집)는 거절
	ctlAt(t, t.TempDir(), "here")
	os.MkdirAll(DATA, 0o755)
	if rc := ctlHandoff("here", false); rc != 1 {
		t.Errorf("받은 적 없는 클라이언트 종료 %d, 1이어야", rc)
	}
}

// 시도 기록의 미확정 표시 「?」는 넘겨도 그대로(재감사 M15 — 「aa/?」가 되면 새 제어 기계의 미확정 시도 기다림이 못 알아본다)
func TestControlAddrKeepsUnsure(t *testing.T) {
	ctlAt(t, t.TempDir(), "aa")
	ctlWrite(t, DATA+"/try.tsv", "lane1\trid1\tcc\t-\t-\t?\t-\tcc/t9\t2\nlane2\trid2\taa\t-\t-\tt5\tt5@1\n")
	b, n, ok, err := ctlFixed(DATA+"/try.tsv", ctlMap{from: "aa", to: "bb"})
	if err != nil || !ok {
		t.Fatalf("try.tsv는 표에 있어야: %v %v", ok, err)
	}
	if want := "lane1\trid1\tcc\t-\t-\t?\t-\tcc/t9\t2\nlane2\trid2\taa\t-\t-\taa/t5\tt5@1\n"; string(b) != want || n != 1 {
		t.Errorf("고친 try.tsv(%d줄):\n%q\n바라는 것:\n%q", n, b, want)
	}
	if v := ctlAddrVal("?", rnAddr, "aa", "bb"); v != "?" {
		t.Errorf("?: %q", v)
	}
}

// 넘기면 안 되는 때(재감사 운영 2-다·2-라·대기열 L28): 착지 뒤 명령 실행기가 잠금을 쥠·걷은 묶음 .running이 남음·운영 에이전트 실행의
// 터미널이 살아 있음·반송됨 대기 줄의 옛 실행이 살아 있음 → dry-run이 찍고 실제는 75, 이 기계·받는 쪽 그대로. 끝난 것은 막지 않는다
func TestControlHandoffBusyData(t *testing.T) {
	bounced := func() string {
		c := strings.Split(ctlQRow("bn", "-", "-", "-", "-"), "\t")
		c[qEarly-1], c[qRID-1] = mBounced.val(), "rid9"
		return strings.Join(c, "\t") + "\n"
	}
	for _, v := range []struct {
		name, want, ls string
		set            func(t *testing.T) func()
	}{
		{"실행기 잠금", "착지 뒤 deploy(실행기 돎)", "", func(t *testing.T) func() {
			f, busy, err := lockx.TryLock(DATA + "/onland/deploy.lock")
			if err != nil || busy {
				t.Fatal(busy, err)
			}
			return func() { f.Close() }
		}},
		{"걷은 묶음", "착지 뒤 deploy(걷은 묶음 .running)", "", func(t *testing.T) func() {
			ctlWrite(t, DATA+"/onland/deploy.running", "lane\tt1\tsha\n")
			return func() {}
		}},
		{"운영 에이전트", "운영 에이전트(t7)", ctlTerms("t7", "hc-fill-agent"), func(t *testing.T) func() {
			ctlWrite(t, DATA+"/ops-agent/state.json", `{"run":{"id":"oa1","addr":"t7","mode":"조치","deadline":9999999999},"keys":{}}`)
			return func() {}
		}},
		{"반송 전 실행", "bn(반송 전 실행)", ctlTerms("t3", "bn"), func(t *testing.T) func() {
			ctlWrite(t, DATA+"/queue.tsv", bounced())
			ctlWrite(t, DATA+"/try.tsv", "bn\trid9\there\t-\t-\tt3\tt3@1\n")
			return func() {}
		}},
	} {
		t.Run(v.name, func(t *testing.T) {
			src, dst := ctlSetup(t)
			ctlWrite(t, DATA+"/onland/deploy.lock", "")
			if v.ls != "" {
				t.Setenv("FAKE_LS", v.ls)
			}
			done := v.set(t)
			defer done()
			if out := captured(t, func() { ctlHandoff("ctl1", true) }); !strings.Contains(out, v.want) {
				t.Errorf("dry-run이 %q를 안 찍는다:\n%s", v.want, out)
			}
			before := ctlFiles(t, src)
			var rc int
			if se := ctlStderr(t, func() { rc = ctlHandoff("ctl1", false) }); rc != 75 || !strings.Contains(se, v.want) {
				t.Fatalf("종료 %d(75여야), 글: %s", rc, se)
			}
			now := ctlFiles(t, src)
			for s, p := range before {
				if _, ok := now[s]; !ok {
					t.Errorf("이 기계 %s가 바뀌었다", p)
				}
			}
			if ents, _ := os.ReadDir(dst); len(ents) != 0 {
				t.Errorf("받는 쪽에 무언가 생겼다")
			}
		})
	}
	// 끝난 것은 막지 않는다: 잠금 파일만 남음 · 운영 에이전트 실행이 남았지만 터미널 없음 · 반송 전 실행 터미널 없음
	_, _ = ctlSetup(t)
	ctlWrite(t, DATA+"/onland/deploy.lock", "")
	ctlWrite(t, DATA+"/ops-agent/state.json", `{"run":{"id":"oa1","addr":"t7","mode":"조치","deadline":9999999999},"keys":{}}`)
	ctlWrite(t, DATA+"/queue.tsv", bounced())
	ctlWrite(t, DATA+"/try.tsv", "bn\trid9\there\t-\t-\tt3\tt3@1\n")
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Errorf("끝난 것만 있을 때 종료 %d, 0이어야", rc)
	}
}

// 한 번의 넘김(됨·실패)에 「같은 조치 2번째」가 붙지 않는다(재감사 운영 2-아 — 시작 줄과 결과 줄, .moved- 사본을 같은 조치로 셌다)
func TestControlHandoffNoFalseRepeat(t *testing.T) {
	for _, mode := range []string{"", "corrupt"} {
		t.Run("mode="+mode, func(t *testing.T) {
			ctlSetup(t)
			t.Setenv("FAKE_MODE", mode)
			se := ctlStderr(t, func() { ctlHandoff("ctl1", false) })
			if strings.Contains(se, "번째") {
				t.Errorf("거짓 되풀이 알림: %s", se)
			}
		})
	}
}

// 입구를 지난 뒤 잠금을 기다리던 대기열 쓰기가 넘김 끝(표식) 뒤에 잠금을 얻으면 바꾸지 않고 75(재감사 L31), 잠금 기다림 기본은 넘김 상한보다 짧다(L30)
func TestControlLateWriter(t *testing.T) {
	ctlSetup(t)
	if rc := ctlHandoff("ctl1", false); rc != 0 {
		t.Fatalf("넘김 종료 %d", rc)
	}
	ran := false
	if rc := withQ(func() { ran = true }); rc != 75 || ran {
		t.Errorf("표식 뒤 대기열 쓰기: 종료 %d 돎=%v — 75·안 돎이어야", rc, ran)
	}
	if _, err := os.Stat(DATA + "/queue.tsv"); err == nil {
		t.Errorf("표식 폴더에 새 대기열이 생겼다")
	}
	t.Setenv("HC_FILL_THEN_WAIT", "")
	if w := thenWait(); w.Seconds() >= ctlFwdSec {
		t.Errorf("잠금 기다림 기본 %v — 넘김 상한 %d초보다 짧아야", w, ctlFwdSec)
	}
}

// ctlHCPath: PATH 앞의 가짜 hc(ctlSetup이 둔 것)
func ctlHCPath(t *testing.T) string {
	t.Helper()
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if b, err := os.ReadFile(d + "/hc"); err == nil && strings.Contains(string(b), "FAKE_MLS") {
			return d + "/hc"
		}
	}
	t.Fatal("가짜 hc 없음")
	return ""
}
