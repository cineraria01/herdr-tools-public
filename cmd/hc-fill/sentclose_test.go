package main

// ht-return-1213: 변경 없이 「막힘」(넘김)으로 반납한 받은편지 레인의 터미널이 끝 칸 「되돌려줌」 뒤에도 남았다(mini-m6-2 t8wy·t8x8·t8x9·t8xk,
// mini-m4 t15xf·t15y3·t15ys — 8시간+). 레인 기계 hc-sweep은 반납을 몰라 「착지 증거 없음」으로 영구 보존했다. 대기열이 반납 확정 + 고유
// 작업 없음을 보고 endLater 길로 닫는다. 지켜 둠(못 읽음 포함)·미병합 커밋·변경·30분 안·보고 뒤 다시 씀·안 끝난 줄·다른 마지막 보고·
// 일하는 중·닫기 직전 바뀐 실행은 남긴다

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/hcjson"
)

// 막힘 보고 시각·지금 쉼이 시작된 때(보고 10초 뒤)·결과를 되돌려 준 때(보고 1분 뒤) — 실측 7건처럼 모두 몇 시간 전
var (
	scRep  = time.Now().Add(-8 * time.Hour).Truncate(time.Minute)
	scIdle = scRep.Add(10 * time.Second).UnixMilli()
	scSent = scRep.Add(time.Minute).Unix()
)

// scTerm: 가짜 hc의 터미널 한 줄(주소 이름 created_ms 상태 cwd status_ms turn)
func scTerm(created int64, status, cwd string, statusMs int64, turn int) string {
	return strings.Join([]string{"m/t1", "pk", strconv.FormatInt(created, 10), status, cwd, strconv.FormatInt(statusMs, 10), strconv.Itoa(turn)}, "\t") + "\n"
}

// scSetup: 레인 pk(주소 m/t1)의 마지막 보고 report·상태 status, 대기열 줄은 받은편지 sent + 끝 칸 되돌려줌(ended=false면 up·끝 칸 없음).
// 작업 트리 <DATA>/repo.wt/pk는 진짜 git(원격 origin.git의 main에서 가지 pk, 커밋 없음·깨끗). 가짜 hc get은 실측 칸(status_ms·turn)을 낸다
func scSetup(t *testing.T, status, report string, ended bool) *clsT {
	k := plSetup(t, report)
	g := func(dir string, a ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, a...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	g(DATA, "init", "-q", "--bare", "-b", "main", "origin.git")
	g(DATA, "clone", "-q", DATA+"/origin.git", "repo")
	g(DATA+"/repo", "commit", "-q", "--allow-empty", "-m", "바탕")
	g(DATA+"/repo", "push", "-q", "origin", "main")
	g(DATA+"/repo", "remote", "set-head", "origin", "main")
	g(DATA+"/repo", "worktree", "add", "-q", "-b", "pk", DATA+"/repo.wt/pk", "origin/main")
	k.wt = DATA + "/repo.wt/pk"
	k.wr("hc", "#!/bin/sh\nd='"+DATA+"'\nprintf '%s\\n' \"$*\" >>\"$d/hc.log\"\ncase \"$1\" in\n"+
		"get) awk -F'\\t' -v a=\"$2\" '$1==a{printf \"{\\\"address\\\":\\\"%s\\\",\\\"name\\\":\\\"%s\\\",\\\"created_ms\\\":%s,\\\"state\\\":\\\"live\\\",\\\"cwd\\\":\\\"%s\\\",\\\"status_ms\\\":%s,\\\"turn\\\":%s,\\\"status\\\":{\\\"app\\\":\\\"claude-code\\\",\\\"state\\\":\\\"%s\\\"}}\\n\",$1,$2,$3,$5,$6,$7,$4; f=1} END{exit !f}' \"$d/terms.tsv\" && exit 0\n"+
		"  echo '{\"error\":{\"kind\":\"not_found\",\"message\":\"없음\"}}'; exit 3;;\n"+
		"kill) awk -F'\\t' -v a=\"$2\" '$1!=a' \"$d/terms.tsv\" >\"$d/terms.new\" && mv \"$d/terms.new\" \"$d/terms.tsv\";;\n"+
		"*) exit 2;;\nesac\n")
	k.wr("terms.tsv", scTerm(1700000000000, status, k.wt, scIdle, 3))
	TERMS = []Term{{"m", "m/t1", "claude-code", "pk", status, k.wt}}
	EV = []string{auTEv(scRep.Format(time.RFC3339), "m/t1", "pk", report, "-", "결과: 넘김 — 이미 해결", "t1@1700000000000")}
	r := qRows()[0].Set(qState, "up")
	if ended {
		r = rowEndSet(r.Set(qState, "sent").Set(qReply, "req:/in/done/pk.md#rtest-abcdef"), rowEndV{endSent, scSent, "-"})
	}
	k.wr("queue.tsv", r.Line()+"\n")
	os.Remove(DATA + "/hc.log")
	return k
}

// scTimes: 막힘 보고 시각·지금 쉼 시작(status_ms)·되돌려 준 시각(끝 칸 At — 장부처럼 분 아래를 버린 값)을 바꾼다
func scTimes(k *clsT, rep time.Time, idleMs, sentAt int64) {
	k.wr("terms.tsv", scTerm(1700000000000, "done", k.wt, idleMs, 3))
	EV = []string{auTEv(rep.UTC().Format(time.RFC3339), "m/t1", "pk", "막힘", "-", "결과: 넘김 — 이미 해결", "t1@1700000000000")}
	r := qRows()[0]
	k.wr("queue.tsv", rowEndSet(r, rowEndV{endSent, sentAt, "-"}).Line()+"\n")
}

func TestSentCloseReturnedClean(t *testing.T) {
	k := scSetup(t, "done", "막힘", true)
	sentCloseTick()
	if k.pcKills() != 1 {
		t.Fatalf("반납 확정·고유 작업 없는 막힘 터미널을 닫아야\n%s", k.read("hc.log"))
	}
	// 지휘 실측 7건(KST, status_ms → 장부 inbox.tsv 바꾼 시각 — 분 아래 버림): 쉼이 그 분 안에 시작된 5건도 닫는다
	kst := time.FixedZone("KST", 9*3600)
	at := func(h, m, s int) time.Time { return time.Date(2026, 12, 1, h, m, s, 0, kst) } // 시각만 실측(날은 시험 기계 시계보다 앞이게)
	for _, c := range []struct {
		id         string
		idle, sent time.Time
	}{
		{"83f94d51", at(15, 32, 43), at(15, 32, 0)}, {"4cbc6a41", at(16, 0, 14), at(16, 0, 0)}, {"69fa16aa", at(15, 58, 47), at(16, 0, 0)},
		{"a25e3296", at(16, 23, 41), at(16, 23, 0)}, {"bc79b382", at(13, 34, 39), at(13, 35, 0)}, {"d71f0660", at(15, 23, 45), at(15, 23, 0)},
		{"c7fb650f", at(16, 23, 55), at(16, 23, 0)},
	} {
		k := scSetup(t, "done", "막힘", true)
		scTimes(k, c.idle.Add(-10*time.Second), c.idle.UnixMilli(), c.sent.Unix())
		if gone, why := endLaterIf("pk", "m/t1", "m", sentGate("m", "pk", c.sent.Unix()), "막힘"); !gone || k.pcKills() != 1 {
			t.Fatalf("실측 %s(쉼 %s·되돌려 줌 %s): 닫아야: %v %q", c.id, c.idle.Format("15:04:05"), c.sent.Format("15:04"), gone, why)
		}
	}
	// 그 분이 지난 뒤(장부 분 + 60초 이상) 쉼이 시작됐으면 되돌려 준 뒤 다시 쓴 터미널 — 남김
	k = scSetup(t, "done", "막힘", true)
	sent := at(15, 32, 0)
	scTimes(k, sent.Add(-30*time.Second), sent.Add(time.Minute).UnixMilli(), sent.Unix())
	if gone, why := endLaterIf("pk", "m/t1", "m", sentGate("m", "pk", sent.Unix()), "막힘"); gone || !strings.Contains(why, "보고 뒤 다시 씀") {
		t.Fatalf("되돌려 준 분이 지난 뒤 바뀐 쉼은 남겨야: %v %q", gone, why)
	}
	k = scSetup(t, "done", "막힘", true)
	sentCloseTick()
	if got, want := strings.TrimSpace(k.read("sweep.log")), "--later "+DATA+"/repo pk "+DATA+"/repo.wt/pk"; got != want {
		t.Fatalf("작업 트리를 그 기계 hc-sweep 다음 바퀴로 넘기지 않음:\n받음 %q\n바람 %q", got, want)
	}
}

func TestSentCloseKeeps(t *testing.T) {
	keep := func(s string) func(k *clsT) {
		return func(k *clsT) {
			os.MkdirAll(DATA+"/.claude-tasks", 0o755)
			k.wr(".claude-tasks/keep", s)
		}
	}
	idleAt := func(ms int64) func(k *clsT) {
		return func(k *clsT) { k.wr("terms.tsv", scTerm(1700000000000, "done", k.wt, ms, 3)) }
	}
	for _, c := range []struct {
		name string
		prep func(k *clsT)
		why  string
	}{
		{"keep 목록 이름", keep("# 사람이 지켜 둠\n  pk  \n"), "보호: keep 목록"},
		{"keep 목록 주소", keep("t1"), "보호: keep 목록"},
		{"keep 목록 못 읽음", func(k *clsT) { os.MkdirAll(DATA+"/.claude-tasks/keep", 0o755) }, "모름(레인 기계 확인 종료 3)"},
		{"미병합 커밋", func(k *clsT) {
			c := exec.Command("git", "-C", k.wt, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "고유")
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		}, "착지 전 커밋"},
		{"새 파일", func(k *clsT) { os.WriteFile(k.wt+"/남은.txt", []byte("x"), 0o644) }, "커밋 안 된 변경"},
		{"멈춘 rebase", func(k *clsT) {
			p, _ := exec.Command("git", "-C", k.wt, "rev-parse", "--git-path", "rebase-merge").Output()
			d := strings.TrimSpace(string(p))
			if !strings.HasPrefix(d, "/") {
				d = k.wt + "/" + d
			}
			os.MkdirAll(d, 0o755)
		}, "멈춘 git 작업"},
		{"멈춘 cherry-pick 묶음(sequencer)", func(k *clsT) {
			p, _ := exec.Command("git", "-C", k.wt, "rev-parse", "--absolute-git-dir").Output()
			os.MkdirAll(strings.TrimSpace(string(p))+"/sequencer", 0o755)
		}, "멈춘 git 작업(sequencer)"},
		{"무시된 .qa 보관물", func(k *clsT) {
			p, _ := exec.Command("git", "-C", k.wt, "rev-parse", "--git-common-dir").Output()
			d := strings.TrimSpace(string(p))
			if !strings.HasPrefix(d, "/") {
				d = k.wt + "/" + d
			}
			os.MkdirAll(d+"/info", 0o755)
			os.WriteFile(d+"/info/exclude", []byte(".qa/\n"), 0o644)
			os.MkdirAll(k.wt+"/sub/.qa/run1", 0o755)
			os.WriteFile(k.wt+"/sub/.qa/run1/a.png", []byte("x"), 0o644)
		}, "보관물 .qa 있음"},
		{"작업 트리 없음", func(k *clsT) { os.RemoveAll(k.wt) }, "모름"},
		{"30분 안", idleAt(time.Now().Add(-10 * time.Minute).UnixMilli()), "쉰 지 10분"},
		{"status_ms 없음", idleAt(0), "모름(status_ms 없음)"},
		{"보고 뒤 다시 씀", idleAt(scRep.Add(2 * time.Hour).UnixMilli()), "보고 뒤 다시 씀"},
		{"쉼이 보고보다 앞섬", idleAt(scRep.Add(-time.Hour).UnixMilli()), "막힘 보고보다 앞섬"},
	} {
		k := scSetup(t, "done", "막힘", true)
		c.prep(k)
		gone, why := endLaterIf("pk", "m/t1", "m", sentGate("m", "pk", scSent), "막힘")
		if gone || !strings.Contains(why, c.why) || k.pcKills() != 0 || k.read("sweep.log") != "" {
			t.Fatalf("%s: 남겨야(%q): %v %q\n%s", c.name, c.why, gone, why, k.read("hc.log"))
		}
		sentCloseTick()
		if k.pcKills() != 0 {
			t.Fatalf("%s: 바퀴도 닫으면 안 된다\n%s", c.name, k.read("hc.log"))
		}
	}
}

// 반납 확정 아님(끝 칸 없는 up 줄)·마지막 보고가 막힘 아님·일하는 중은 닫지 않는다 — 단순 막힘만으로 풀지 않는다
func TestSentCloseNeedsReturnAndBlocked(t *testing.T) {
	for _, c := range []struct {
		status, report string
		ended          bool
	}{{"done", "막힘", false}, {"done", "중간", true}, {"done", "완료", true}, {"working", "막힘", true}} {
		k := scSetup(t, c.status, c.report, c.ended)
		sentCloseTick()
		if k.pcKills() != 0 {
			t.Fatalf("%+v: 닫으면 안 된다\n%s", c, k.read("hc.log"))
		}
	}
}

// 종료 직전 재확인: 문(gate)을 묻는 사이 그 주소에 새 실행(created_ms)이 뜨거나 일을 시작하거나 턴·쉼 시각·cwd가 바뀌면 닫지 않는다
func TestSentCloseRecheckBeforeKill(t *testing.T) {
	for _, c := range []struct {
		name  string
		after func(wt string) string
	}{
		{"새 실행", func(wt string) string { return scTerm(1700000099999, "done", wt, scIdle, 3) }},
		{"일 시작", func(wt string) string { return scTerm(1700000000000, "working", wt, scIdle, 3) }},
		{"턴 늚", func(wt string) string { return scTerm(1700000000000, "done", wt, scIdle, 4) }},
		{"쉼 시각 바뀜", func(wt string) string { return scTerm(1700000000000, "done", wt, scIdle+5000, 3) }},
		{"cwd 바뀜", func(wt string) string { return scTerm(1700000000000, "done", wt+"/sub", scIdle, 3) }},
	} {
		k := scSetup(t, "done", "막힘", true)
		gone, why := endLaterIf("pk", "m/t1", "m", func(hcjson.Terminal, string) string {
			k.wr("terms.tsv", c.after(k.wt))
			return ""
		}, "막힘")
		if gone || !strings.Contains(why, "닫기 직전") || k.pcKills() != 0 {
			t.Fatalf("%s: 닫기 직전 바뀐 실행을 닫음: %v %q\n%s", c.name, gone, why, k.read("hc.log"))
		}
	}
}

// 감사 atpxwmn-bbi2z1 중간 1: 지켜 둔 반납 줄을 1분 바퀴마다 hc get 2번 + 원격 git·find로 영구히 다시 물었다. 남긴 줄은 sentRecheck(5분) 안에
// hc get·원격 0, 남김 줄은 까닭이 바뀔 때 한 번. 그 뒤엔 다시 판정해 보호가 풀렸으면 닫는다(영구 차단 없음)
func TestSentCloseKeptRowCost(t *testing.T) {
	k := scSetup(t, "done", "막힘", true)
	os.MkdirAll(DATA+"/.claude-tasks", 0o755)
	k.wr(".claude-tasks/keep", "pk\n")
	gets := func() int { return strings.Count(k.read("hc.log"), "get m/t1") }
	out := captureOut(t, sentCloseTick)
	if gets() == 0 || !strings.Contains(out, "남김 m/t1 (pk): 보호: keep 목록") || k.pcKills() != 0 {
		t.Fatalf("첫 바퀴는 판정하고 남김 한 줄: get %d\n%s", gets(), out)
	}
	first := gets()
	for i := 0; i < 5; i++ {
		if out := captureOut(t, sentCloseTick); out != "" || gets() != first {
			t.Fatalf("%d번째 바퀴: 남긴 줄을 다시 물음(get %d→%d) 또는 남김 줄 반복\n%s", i+2, first, gets(), out)
		}
	}
	// 5분이 지남(기억의 본 초를 앞당김) + 보호가 풀림 → 다시 판정해 닫는다
	m := strings.Split(strings.TrimSpace(k.read("sentclose.tsv")), "\t")
	if len(m) != 5 {
		t.Fatalf("기억 줄 꼴: %q", k.read("sentclose.tsv"))
	}
	m[3] = strconv.FormatInt(time.Now().Add(-sentRecheck-time.Second).Unix(), 10)
	k.wr("sentclose.tsv", strings.Join(m, "\t")+"\n")
	if out := captureOut(t, sentCloseTick); strings.Contains(out, "남김") || gets() == first { // 같은 까닭이면 다시 찍지 않는다
		t.Fatalf("5분 뒤 다시 판정해야(같은 까닭은 줄 없음): get %d\n%s", gets(), out)
	}
	os.Remove(DATA + "/.claude-tasks/keep")
	m[3] = strconv.FormatInt(time.Now().Add(-sentRecheck-time.Second).Unix(), 10)
	k.wr("sentclose.tsv", strings.Join(m, "\t")+"\n")
	if out := captureOut(t, sentCloseTick); k.pcKills() != 1 || !strings.Contains(out, "닫음") {
		t.Fatalf("보호가 풀린 뒤 다시 판정해 닫아야\n%s\n%s", out, k.read("hc.log"))
	}
	if strings.TrimSpace(k.read("sentclose.tsv")) != "" {
		t.Fatalf("닫은 줄은 기억에서 빠져야: %q", k.read("sentclose.tsv"))
	}
}

// 감사 낮음 1(종료 안전성 우선 — 문턱은 그대로): 되돌려 준 분 뒤에 턴이 끝난 레인은 남기되 조용히 남지 않는다 — 운영 바퀴에도 남김 한 줄
func TestSentCloseKeptVisible(t *testing.T) {
	k := scSetup(t, "done", "막힘", true)
	k.wr("terms.tsv", scTerm(1700000000000, "done", k.wt, scRep.Add(2*time.Hour).UnixMilli(), 3))
	if out := captureOut(t, sentCloseTick); !strings.Contains(out, "남김 m/t1 (pk): 보고 뒤 다시 씀") || k.pcKills() != 0 {
		t.Fatalf("남김 까닭이 운영 바퀴에도 한 번 보여야\n%s", out)
	}
}

func TestKeepHas(t *testing.T) {
	for _, c := range []struct {
		out        string
		hit, known bool
	}{
		{"NOKEEP\nOK", false, true},
		{"OK", false, false},                                // 표식 없음(앞줄 잘림 등) — 모름
		{"warn\nKEEP\n", false, false},                      // 끝을 못 봄 — 모름
		{"KEEP\r\npk\r\n\r\nENDKEEP\r\nOK\r\n", true, true}, // 줄 끝 CR
		{"KEEP\nx\n\nENDKEEP\nOK", false, true},
		{"KEEP\n pk \n\nENDKEEP\nOK", true, true},
		{"KEEP\nt1\n\nENDKEEP\nOK", true, true},
		{"KEEP\n# pk\n\nENDKEEP\nOK", false, true},
		{"KEEP\nNOKEEP\npk\n\nENDKEEP\nOK", true, true},  // 목록 안의 NOKEEP 줄은 표식이 아님
		{"KEEP\nENDKEEP\npk\n\nENDKEEP\nOK", true, true}, // 목록 안의 ENDKEEP 줄은 끝이 아님
	} {
		if hit, known := keepHas(c.out, "pk", "t1"); hit != c.hit || known != c.known {
			t.Errorf("%q: %v·%v(바람 %v·%v)", c.out, hit, known, c.hit, c.known)
		}
	}
}
