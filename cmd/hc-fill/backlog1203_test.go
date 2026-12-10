package main

// ht-backlog-fill-1203(2026-12-03 사용자 「잘못된 부분 찾았으면 수정해야지」): 목록에만 적어 둔 hc-fill 쪽 잘못된 표시·판정 —
// 항목마다 지금 main에 남았는지 먼저 보고, 남은 것은 실패하는 시험 뒤 고침, 이미 된 것은 그 근거를 시험으로 고정

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/journal"
)

// ① (11-27) 기계 줄의 「쉼 n · 대기열 밖 n」이 run --dry-run의 자리 줄에만 나오고 status 기계 줄에 없었다 — 이미 됨(29238cbb
// ht-seat-working-only: 바퀴 기록 load.tsv에 쉼·대기열 밖 수를 적고 status 기계 줄(machineLines)이 whoNote로 읽는다). 바퀴 한 번 뒤
// status가 읽는 기계 줄에 둘 다 보이는지 고정
func TestBacklogStatusMachineWho(t *testing.T) {
	x := swSetup(t, "3", "-")
	x.lane("la", "done")                                   // 쉬는 대기열 레인 — 쉼 1
	x.term("사람", "here/h1", "claude-code", "working", x.d) // 대기열 기록에 없는 에이전트 — 대기열 밖 1
	x.round()
	LOADS = map[string]mLoad{"here": {L1: 1, Cores: 8, OK: true}}
	MWHY = map[string]string{}
	t.Cleanup(func() { LOADS, MWHY = nil, nil })
	dry = false
	loadEnd(time.Now())
	l := strings.Join(machineLines(false), "\n")
	if !strings.Contains(l, " · 쉼 1 · 대기열 밖 1") {
		t.Fatalf("status 기계 줄: %q", l)
	}
}

// ② (11-27) 운영 에이전트 「끝」 사건은 주인 없는 항목이면 저장소 칸 없이 가서 늘 전역 대표에게 갔다 — 그 항목들의 프로젝트가 하나면 13칸
// 저장소(watch가 그 프로젝트 대표를 고른다), 여럿·모르면 전역 대표(저장소 없음). 주인 있는 항목은 전처럼 주인에게(저장소 없음)
func TestBacklogOpsAgentEndProjectRep(t *testing.T) {
	oaFx(t)
	akWrite(t, "hc-lane", "#!/bin/sh\nprintf '%s repo=%s\\n' \"$*\" \"$HC_LANE_REPO_ID\" >>'"+DATA+"/report.log'\n")
	git := t.TempDir()
	if out, err := exec.Command("sh", "-c", "git init -q '"+git+"' && git -C '"+git+"' remote add origin git@github.com:Some/App.git").CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	confLines = append([]string{"repo app " + LOCAL + " " + git, "repo web " + LOCAL + " " + git}, confLines...)
	for _, c := range []struct {
		keys []string
		repo string
	}{
		{[]string{"merge-stall:app", "merger:app"}, "repo=github.com/some/app"}, // 프로젝트 하나 → 그 저장소
		{[]string{"merge-stall:app", "merge-stall:web"}, "repo="},               // 여럿 → 전역 대표
		{[]string{"merge-stall:app", "skew"}, "repo="},                          // 모르는 항목이 섞임 → 전역 대표
	} {
		os.Remove(DATA + "/report.log")
		if !oaEndReport(&oaRun{ID: "x1", Keys: c.keys}, "운영 에이전트 끝: 시험") {
			t.Fatal("보내기 실패")
		}
		rep := reports(t)
		if len(rep) != 1 || strings.Contains(rep[0], "--to") || !strings.Contains(rep[0], "--key "+oaEndKeyPre+"x1:-") || !strings.HasSuffix(rep[0], " "+c.repo) {
			t.Errorf("%v: 끝 사건 %q, 바람 한 건 %s", c.keys, rep, c.repo)
		}
	}
}

// ③ (11-30 09:1x) 띄운 뒤 상태가 안 잡혀 남긴 터미널(줄 9칸 <기계>=<주소>)이 사라진 뒤(hc kill → hc rm)에도 남김이 그대로라 그 기계가
// 그 레인 후보에서 영영 빠졌다 — 후보가 하나(--only)면 갈 곳이 없었다. 연결된 기계 목록에 그 주소가 없으면 거둔다. 연결 안 된 기계의
// 남김(모름)·살아 있는 터미널의 남김은 그대로
func TestBacklogStuckGoneSwept(t *testing.T) {
	x := swSetup(t, "3", "-")
	dry = false
	CONN = []string{"far"}
	confLines = append(confLines, "machine far 3 -", "machine off 3 -", "repo p far "+x.d+"/r", "repo p off "+x.d+"/r")
	row := swRow("ls", x.d+"/brief.md", "here", "wait", "-", "-", "normal", "-", "q-ls")
	f := strings.Split(row, "\t")
	f[qStuck-1] = "here=here/t7,far=far/t3,off=off/t2,far=far/t4"
	x.q = append(x.q, strings.Join(f, "\t"))
	rejW(t, Q, strings.Join(x.q, "\n")+"\n")
	x.term("ls", "far/t4", "claude-code", "idle", x.d) // 남긴 터미널 가운데 살아 있는 것
	r := qrow("ls")
	left, _, _, ok := stuckSweep(r)
	if !ok || left != "off=off/t2,far=far/t4" {
		t.Fatalf("남은 남김 %q ok %v, 바람 off=off/t2,far=far/t4(연결 안 된 off·살아 있는 far/t4)", left, ok)
	}
	if got := qrow("ls").F(qStuck); got != left {
		t.Fatalf("대기열 줄 남김 칸 %q, 바람 %q", got, left)
	}
	stuck = left
	if cands, _, _ := placeCands("ls", "p", "here", false); len(cands) != 1 || cands[0].Name != "here" {
		t.Fatalf("묶인 기계 here가 다시 후보여야: %+v", cands)
	}
	// 다시 불러도 그대로(거둘 것 없음 — 줄을 안 고친다)
	if left2, _, _, ok := stuckSweep(qrow("ls")); !ok || left2 != left {
		t.Fatalf("두 번째: %q %v", left2, ok)
	}
}

// ③ 감사 atpfq4p 중간 1: 남긴 터미널이 늦게 살아나 일을 끝내고(착지) 정리돼 닫혔으면 그 주소에 그 레인 보고가 있다 — 거두면 끝난 일을 처음부터
// 다시 띄운다. 보고가 있거나 그 기계 사건을 못 읽었으면 남김 그대로, 다른 레인 보고·보고 없음은 거둠
func TestBacklogStuckGoneReported(t *testing.T) {
	x := swSetup(t, "3", "-")
	dry = false
	t.Cleanup(func() { EV, EVBAD = nil, false })
	row := swRow("ls", x.d+"/brief.md", "here", "wait", "-", "-", "normal", "-", "q-ls")
	f := strings.Split(row, "\t")
	f[qStuck-1] = "here=here/t7"
	x.q = append(x.q, strings.Join(f, "\t"))
	ev := func(term, lane, st string) string {
		return strings.Join([]string{"2026-12-03T01:00:00Z", "here", term, lane, st, "abcd1234", "끝"}, "\t")
	}
	for _, c := range []struct {
		why   string
		ev    []string
		bad   bool
		swept bool
	}{
		{"그 주소의 착지 보고", []string{ev("here/t7", "ls", "착지")}, false, false},
		{"그 주소의 완료 보고", []string{ev("here/t7", "ls", "완료")}, false, false},
		{"사건 못 읽음", nil, true, false},
		{"그 기계 사건 모름", []string{"모름 here"}, false, false},
		{"다른 레인·다른 주소 보고만", []string{ev("here/t7", "other", "착지"), ev("here/t8", "ls", "착지")}, false, true},
		{"보고 없음", nil, false, true},
	} {
		rejW(t, Q, strings.Join(x.q, "\n")+"\n")
		EV, EVBAD = c.ev, c.bad
		left, _, _, ok := stuckSweep(qrow("ls"))
		if want := map[bool]string{true: "-", false: "here=here/t7"}[c.swept]; !ok || left != want || qrow("ls").F(qStuck) != want {
			t.Errorf("%s: 남김 %q 줄 %q, 바람 %q", c.why, left, qrow("ls").F(qStuck), want)
		}
	}
}

// ③ 감사 atpfrto 중간 1: 남김 판정이 읽는 사건 표(EV)에 남김 기계가 들어와야 한다 — 바퀴 사건 읽기(evTick)는 up 줄·소유 기록·병합기 기계만
// 물어, 남김 기계(far)에 다른 up 줄이 없으면 그 기계 사건을 안 읽고 그 주소의 착지 보고가 있어도 거둬 다시 띄웠다. 가짜 hc-lane events는
// --on far에만 그 주소의 착지 사건을 낸다
func TestBacklogStuckEvTickReadsStuckMachine(t *testing.T) {
	x := swSetup(t, "3", "-")
	dry = false
	CONN, OREC = []string{"far"}, nil
	t.Cleanup(func() { EV, EVBAD, CONN = nil, false, nil })
	confLines = append(confLines, "machine far 3 -", "repo p far "+x.d+"/r")
	rejW(t, x.d+"/hc-lane", "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'"+x.d+"/hclane.log'\ncase \"$*\" in\n"+
		"*'--on far'*) printf '2026-12-03T01:00:00Z\\tfar\\tfar/t7\\tls\\t착지\\tabcd1234\\t끝\\n' ;;\nesac\nexit 0\n")
	row := swRow("ls", x.d+"/brief.md", "far", "wait", "-", "-", "normal", "-", "q-ls")
	f := strings.Split(row, "\t")
	f[qStuck-1] = "far=far/t7"
	x.q = append(x.q, strings.Join(f, "\t"))
	rejW(t, Q, strings.Join(x.q, "\n")+"\n")
	evTick()
	left, _, _, ok := stuckSweep(qrow("ls"))
	if b, _ := readFile(x.d + "/hclane.log"); !ok || left != "far=far/t7" || !strings.Contains(b, "events --on far") {
		t.Fatalf("남김 %q(바람 far=far/t7 — 그 주소 착지 보고), hc-lane 인자 %q, EV %q", left, b, EV)
	}
}

// ⑦(b) (12-01) 웹 상황판 병합기 칸에 「이력에서 누구 것인지 모르는 옛 일지 줄 303개 뺌(…)」이 프로젝트마다 되풀이됐다 — 그 수는 병합기
// 기계 일지 하나의 것이라(같은 기계의 병합기마다 같은 줄을 센다) 그 기계의 첫 병합 줄에만 한 번
func TestBacklogMergeOldOnce(t *testing.T) {
	stMerge(t, "w")
	n := time.Now().Unix()
	rec := `{"v":1,"at":` + itoa(n) + `,"progress_at":` + itoa(n-60) + `,"phase":"round","phase_since":` + itoa(n-60) + `,"hist":{"n":20,"why":"최근 착지 0번","old":303}}`
	var b strings.Builder
	for _, x := range [][2]string{{"app", "w"}, {"web", "w"}, {"zed", "x"}} {
		b.WriteString(strings.Join([]string{x[0], x[1], "alive", itoa(n - 600), "-", "1", "-", itoa(n - 30), "-", "-", "-", "-", rec, "-"}, "\t") + "\n")
	}
	if err := os.WriteFile(DATA+"/merger-alive.tsv", []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	s := stateCollect(time.Now())
	if len(s.Merge) != 3 {
		t.Fatalf("병합 줄: %+v", s.Merge)
	}
	got := map[string]bool{}
	for _, g := range s.Merge {
		got[g.Project] = strings.Contains(g.Why, "옛 일지 줄 303개 뺌")
	}
	if !got["app"] || got["web"] || !got["zed"] {
		t.Fatalf("옛 일지 줄 글: %v, 바람 app(기계 w 첫 줄)·zed(기계 x)에만", got)
	}
}

// ⑧ (12-01 13:32) 제어 기계가 착지 뒤 명령으로 `hc exec --on <지휘 기계> -- herdr-sync`를 부른 배포가 운영 일지에 누가 「사람」으로 찍혔다 —
// hc exec는 부른 쪽 환경을 넘기지 않는다(--env만). 착지 뒤 명령 줄의 hc exec에 누가 둘(HERDR_TOOLS_BY·HERDR_SYNC_BY)을 --env로 싣는다
func TestBacklogOnlandHcExecBy(t *testing.T) {
	d := t.TempDir()
	ran := d + "/ran"
	bin := t.TempDir()
	if err := os.WriteFile(bin+"/hc", []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >>'"+ran+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	onlandEnv(t, d, "hc exec --on boss -- herdr-sync && echo x; hc  exec --json --on boss -- true")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if err := onlandPend("dev", "a", "-", "s1"); err != nil {
		t.Fatal(err)
	}
	if rc := onlandRun("dev"); rc != 0 {
		t.Fatalf("rc %d", rc)
	}
	b, _ := readFile(ran)
	ls := lines(strings.TrimSpace(b))
	env := "exec --env HERDR_TOOLS_BY=hc-fill:착지뒤:dev --env HERDR_SYNC_BY=hc-fill:착지뒤:dev "
	if len(ls) != 2 || ls[0] != env+"--on boss -- herdr-sync" || ls[1] != env+"--json --on boss -- true" {
		t.Fatalf("hc 인자:\n%s", b)
	}
}

// ⑨ (12-03 감사 land L-4) 일지 rm의 누가가 11-19에 끝난 지휘 주소였다. 누가(journal.Who)는 설정 coord를 읽지 않는다 — 환경(HERDR_TOOLS_BY·
// HC_TERMINAL_ID)만 본다. 새는 길은 hc exec: 부른 쪽 환경은 안 넘어가고 받는 기계 코어가 뜰 때의 환경을 물려받는다(코어를 그 지휘 터미널
// 안에서 띄웠으면 그 주소). 제어 기계로 넘기는 hc-fill(ctlExec)이 부른 쪽 터미널 주소가 없으면 빈 값을 실어 코어 것을 덮는다 — 「사람」
func TestBacklogFwdByNotCoreEnv(t *testing.T) {
	k := newFwdKit(t, "bb", "bb")
	ctlWrite(t, k.T+"/bin/hc", strings.Replace(fwdFakeHC, "[ \"$1\" = exec ] || exit 1\n",
		"[ \"$1\" = exec ] || exit 1\nexport HC_TERMINAL_ID=$FAKE_CORE_TID HERDR_TOOLS_BY=$FAKE_CORE_BY\n", 1)) // 받는 코어의 환경(부른 쪽 것이 아님)
	jf := k.T + "/journal.jsonl"
	run := func(env []string, args ...string) {
		t.Helper()
		c := exec.Command(k.bin, args...)
		c.Dir = k.T
		c.Env = append([]string{"FAKE_T=" + k.T, "FAKE_ME=aa", "HOME=" + k.T + "/aa", "HERDR_TOOLS_CONFIG=" + k.T + "/aa/conf", "HC_FILL_DATA=" + k.T + "/aa/data",
			"HC_LANE_MACHINE=aa", "PATH=" + k.T + "/bin:/usr/bin:/bin", "HERDR_TOOLS_OPLOG=" + k.T + "/ops.tsv", "HC_FILL_FWD=",
			journal.Env + "=" + jf, "FAKE_CORE_TID=t8zz", "FAKE_CORE_BY=hc-fill:옛"}, env...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	// 손잡이는 knobBy(HC_TERMINAL_ID만), rm은 jot → journal.Who(HERDR_TOOLS_BY 먼저) — 두 길 모두(감사 atpfq4p 중간 2)
	run(nil, "knob", "set", "advise_every", "7", "--why", "시험")
	run([]string{"HC_TERMINAL_ID=t5"}, "knob", "set", "advise_every", "8", "--why", "시험")
	row := func(n string) string {
		return strings.Join([]string{n, "app", k.T + "/b.md", "-", "-", "wait", "-", "-", "-", "2026-12-03T00:00", "-", "-", "normal", "-", "-", "-", "r-" + n}, "\t") + "\n"
	}
	ctlWrite(t, k.T+"/bb/data/queue.tsv", row("x1")+row("x2"))
	run(nil, "rm", "x1", "--why", "시험")
	run([]string{journal.ByEnv + "=hc-fill:부른쪽"}, "rm", "x2", "--why", "시험")
	b, _ := os.ReadFile(jf)
	var by []string
	for _, l := range lines(strings.TrimSpace(string(b))) {
		var e journal.Entry
		if err := json.Unmarshal([]byte(l), &e); err != nil {
			t.Fatalf("일지 줄: %v %q", err, l)
		}
		by = append(by, e.By)
	}
	if strings.Join(by, ",") != "사람,aa/t5,사람,hc-fill:부른쪽" {
		t.Fatalf("일지 누가 %q, 바람 사람·aa/t5·사람·hc-fill:부른쪽(받는 코어의 옛 주소 t8zz·옛 누가 hc-fill:옛이 아님)\n%s", by, b)
	}
}
