package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/tri"
)

const triFixBlock = "## 고칠 곳\n- 원인: cmd/x/a.go:12 — 같은 실패를 상한 없이 다시 띄운다\n- 고칠 파일: cmd/x/a.go\n- 실패할 시험: cmd/x/a_test.go — 같은 실패 두 번이면 다시 띄우지 않아야\n"

// 다섯 갈래가 꼴대로 읽히고, 새결함은 「## 고칠 곳」 세 칸을 가져온다
func TestParseTriageKinds(t *testing.T) {
	cases := []struct {
		name, text   string
		kind, sha, r string
	}{
		{"새결함", "본 것: cmd/x/a.go:12\n\n" + triFixBlock + "\n분류: 새결함 — cmd/x/a.go:12 다시 띄움에 상한 없음\n", triNew, "", "cmd/x/a.go:12 다시 띄움에 상한 없음"},
		{"이미고침", "본 것\n분류: 이미고침 2fd5c1ab — 같은 실패는 종료 11로 다시 안 띄움\n\n", triFixed, "2fd5c1ab", "같은 실패는 종료 11로 다시 안 띄움"},
		{"이미고침 40자", "분류: 이미고침 " + strings.Repeat("a", 40) + " — 근거", triFixed, strings.Repeat("a", 40), "근거"},
		{"바깥원인", "분류: 바깥원인 — GitHub 504, 도구는 다음 바퀴에 다시", triExternal, "", "GitHub 504, 도구는 다음 바퀴에 다시"},
		{"옳은거절", "분류: 옳은거절 — 자료 상한 거절, 부른 쪽이 줄일 일", triRefused, "", "자료 상한 거절, 부른 쪽이 줄일 일"},
		{"모름", "분류: 모름 — 종료 1의 까닭이 줄에 없음", triUnknown, "", "종료 1의 까닭이 줄에 없음"},
		{"CRLF", "본 것\r\n분류: 모름 — 까닭\r\n", triUnknown, "", "까닭"},
	}
	for _, c := range cases {
		got, err := parseTriage(c.text)
		if err != nil {
			t.Errorf("%s: 오류 %v", c.name, err)
			continue
		}
		if got.kind != c.kind || got.sha != c.sha || got.reason != c.r {
			t.Errorf("%s: %+v", c.name, got)
		}
		if c.kind == triNew && (got.cause == "" || got.files != "cmd/x/a.go" || !strings.HasPrefix(got.test, "cmd/x/a_test.go")) {
			t.Errorf("%s: 고칠 곳 칸 %+v", c.name, got)
		}
	}
}

// 꼴이 틀린 결과·믿지 않는 글(셸·마크다운 꼴 깨기)은 모두 errTriage — 결정 필요로 간다
func TestParseTriageMalformed(t *testing.T) {
	bad := map[string]string{
		"빈 글":          "",
		"공백만":          " \n\n",
		"마지막 줄 아님":     "분류: 모름 — 까닭\n덧붙인 줄\n",
		"모르는 갈래":       "분류: 고침 — 까닭",
		"근거 없음":        "분류: 모름 — ",
		"대시 없음":        "분류: 모름 까닭",
		"이미고침 sha 없음":  "분류: 이미고침 — 까닭",
		"이미고침 짧은 sha":  "분류: 이미고침 2fd5c1a — 까닭",
		"이미고침 대문자 sha": "분류: 이미고침 2FD5C1AB — 까닭",
		"앞 공백":         " 분류: 모름 — 까닭",
		"새결함 절 없음":     "분류: 새결함 — 까닭",
		"새결함 칸 빠짐":     "## 고칠 곳\n- 원인: a.go:1 — x\n- 고칠 파일: a.go\n분류: 새결함 — 까닭",
		"새결함 꼴 밖 줄":    triFixBlock + "rm -rf ~\n분류: 새결함 — 까닭",
		"새결함 같은 칸 둘":   triFixBlock + "- 원인: b.go:2 — y\n분류: 새결함 — 까닭",
		"백틱 울타리":       triFixBlock + "분류: 새결함 — 까닭 ```\n",
		"칸에 백틱":        strings.Replace(triFixBlock, "cmd/x/a.go\n", "`$(touch /tmp/x)`\n", 1) + "분류: 새결함 — 까닭",
		"제어 문자":        "분류: 모름 — 까닭\x1b[2J",
		"줄 구분 문자":      "분류: 모름 — 까닭 ## 덧붙임",
		"너무 긴 줄":       "분류: 모름 — " + strings.Repeat("가", triMaxLine),
		"UTF-8 아님":     "분류: 모름 — \xff",
	}
	for name, text := range bad {
		if got, err := parseTriage(text); !errors.Is(err, errTriage) {
			t.Errorf("%s: errTriage여야 — %+v, %v", name, got, err)
		}
	}
}

// 표본 시험 자료: 검토가 다시 흘려 넣은 8일 치 자가 점검 요청 30건(진짜 4·틀림 14·모름 12). 값은 범용 값으로 바꿨다
// (기계 → worker-N·mac-a, 계정 경로 → /Users/u). 장부에 넣었을 때 30건 모두 분류로 가는지는 dispatch 시험이 이 자료로 본다
func TestSample30Data(t *testing.T) {
	rows := readSample30(t)
	if len(rows) != 30 {
		t.Fatalf("표본 %d건, 30건이어야", len(rows))
	}
	n := map[string]int{}
	keys := map[string]bool{}
	for _, r := range rows {
		n[r.verdict]++
		if keys[r.key6] {
			t.Errorf("같은 열쇠 둘: %s", r.key6)
		}
		keys[r.key6] = true
		if r.sig == "" || r.sample == "" || r.tool == "" {
			t.Errorf("빈 칸: %+v", r)
		}
	}
	if n["진짜"] != 4 || n["틀림"] != 14 || n["모름"] != 12 {
		t.Errorf("판정 수 %v — 진짜 4·틀림 14·모름 12여야", n)
	}
}

// 위험 영역·구조 필요가 아닌 결함은 분류 레인 하나(동시에 하나 — 결과 전엔 다음을 안 띄움), 요청 0. 띄우기는 hc-lane --read --brief
// (실행 명령 없음 — 설정 lane.run 틀), 이 기계면 --on 없이, 부른 터미널(HC_TERMINAL_ID)을 넘기지 않는다. 지시문은 증거를 인용으로·결과 자리
func TestTriageLaunchOne(t *testing.T) {
	r := newDRig(t)
	t.Setenv("HC_TERMINAL_ID", "t77")
	r.add(man("l1"), man("l2"), man("l3"))
	for i := 0; i < 2; i++ {
		out := r.run()
		if l := r.launches(); len(l) != 1 || len(r.reqs()) != 0 || !strings.Contains(out, "미룸 2") {
			t.Fatalf("부름 %d: 분류 하나·요청 0: %v %v\n%s", i, l, r.reqs(), out)
		}
	}
	l := r.launches()[0]
	name := l[4]
	if strings.Join(l[:2], " ") != "--read --brief" || l[3] != "--name" || !triNameRe.MatchString(name) || strings.Join(l[5:], " ") != "--repo /repo/ht env=" {
		t.Fatalf("띄우기 인자: %q", l)
	}
	b, err := os.ReadFile(l[2])
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"# " + name + ": 결함 장부 ", "> 증거 l", "`~/" + triRel(name) + "`", "**읽기만 한다**", "`분류: 이미고침 <커밋 sha 8~40자> — <근거>`"} {
		if !strings.Contains(string(b), w) {
			t.Errorf("지시문에 %q 없음:\n%s", w, b)
		}
	}
	n := map[string]int{}
	for _, x := range askJSON(t, "SELECT status FROM defects") {
		n[x["status"].(string)]++
	}
	if n["분류"] != 1 || n["열림"] != 2 {
		t.Errorf("장부: %v", n)
	}
	// 결과 없이 triTimeout이 지나면 레인 실패 → 결정 필요, 자리가 비어 다음 분류
	r.sql("UPDATE defect_acts SET at = at - 5*3600 WHERE act LIKE 'tri:%';")
	out := r.run()
	if l := r.launches(); len(l) != 2 || !strings.Contains(out, "결과 없이 4h0m0s 지남") || len(askJSON(t, "SELECT k FROM defects WHERE status = '결정 필요'")) != 1 {
		t.Errorf("시간 넘김: %v\n%s", l, out)
	}
}

// 결과 다섯 갈래(+ 꼴 틀림·믿지 않는 글·레인 실패)가 장부 상태로: 새결함 → 요청 하나(분류 결과 실음), 이미고침 → 닫힘(fix_sha), 바깥원인·
// 옳은거절 → 잡음, 모름·꼴 틀림·띄우기 실패·결과 없이 끝남 → 결정 필요 + 막힘 한 번씩(키 hd:t:<이름>). 다시 불러도 그대로
func TestTriageFiveWays(t *testing.T) {
	r := newDRig(t)
	res := map[string]string{
		"n1": triNewText,
		"f1": "본 것\n분류: 이미고침 2fd5c1ab — 같은 실패는 종료 11로 다시 안 띄움\n",
		"f2": "분류: 이미고침 0badbeef — 지어낸 sha\n",
		"e1": "분류: 바깥원인 — GitHub 504, 도구는 다음 바퀴에 다시\n",
		"o1": "분류: 옳은거절 — 자료 상한 거절\n",
		"u1": "분류: 모름 — 종료 1의 까닭이 줄에 없음\n",
		"b1": triFixBlock + "$(rm -rf ~) `id`\n분류: 새결함 — 까닭\n",
	}
	for _, s := range []string{"n1", "f1", "f2", "e1", "o1", "u1", "b1", "g1"} {
		r.add(man(s))
	}
	r.through(func(sig string) string {
		if sig == "g1" { // 결과 없이 레인이 끝남
			writeFile(t, r.root+"/gone", "")
			return ""
		}
		if err := os.Remove(r.root + "/gone"); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return res[sig]
	})
	r.add(man("x1")) // 띄우기 실패(주소 없음) — 다음 부름에 결정 필요
	writeFile(t, r.root+"/launch-fail", "")
	r.run()
	r.run()
	want := map[string]string{"n1": "레인", "f1": "닫힘", "f2": "결정 필요", "e1": "잡음", "o1": "잡음", "u1": "결정 필요", "b1": "결정 필요", "g1": "결정 필요", "x1": "결정 필요"}
	for s, w := range want {
		if st, _ := r.status(s); st != w {
			t.Errorf("%s: %s (바람 %s)", s, st, w)
		}
	}
	if g := r.reqs(); len(g) != 1 {
		t.Fatalf("새결함만 요청 하나: %v", g)
	}
	if x := askJSON(t, "SELECT fix_sha, fix_at FROM defects WHERE sig = 'f1'"); x[0]["fix_sha"] != "2fd5c1ab" || x[0]["fix_at"].(float64) == 0 {
		t.Errorf("이미고침 닫힘(sha): %v", x)
	}
	var blk []string
	for _, l := range r.lane() {
		if l[1] == "막힘" && strings.Contains(strings.Join(l, " "), "--key hd:t:ht-dtr-") {
			blk = append(blk, l[3])
		}
	}
	j := strings.Join(blk, "\n")
	if len(blk) != 5 || !strings.Contains(j, "모름 — 종료 1의 까닭") || !strings.Contains(j, "꼴 틀림") || !strings.Contains(j, "결과 없이 레인이 끝남") ||
		!strings.Contains(j, "이미고침 0badbeef가 그 저장소 기본 가지 커밋이 아님") ||
		!strings.Contains(j, "띄우기 실패") || strings.Contains(j, "`") {
		t.Errorf("막힘 다섯(모름·꼴 틀림·지어낸 sha·끝남·띄우기 실패) 한 번씩:\n%s", j)
	}
	r.run()
	if len(r.lane()) != len(blk) || len(r.reqs()) != 1 || len(r.launches()) != 9 {
		t.Errorf("다시 불러도 그대로: %d %v %d", len(r.lane()), r.reqs(), len(r.launches()))
	}
}

// 잡음 뒤 7일 안 같은 열쇠는 다시 분류하지 않는다 — 다시 보여도. 크게 늘면(잡음 뒤 noiseSurge번 넘고 앞보다 많음) 예외, 7일이 지나 다시 보이면 다시
func TestTriageNoiseWindow(t *testing.T) {
	r := newDRig(t)
	r.add(man("z1"), man("z2"))
	r.through(func(string) string { return "분류: 바깥원인 — GitHub 504\n" })
	see := func(sig string, n int, at int64) {
		for i := 0; i < n; i++ {
			s := man(sig)
			s.obs, s.at = fmt.Sprintf("again-%d-%d", at, i), at
			r.add(s)
		}
	}
	now := time.Now().Unix()
	see("z1", 3, now+1)
	see("z2", noiseSurge-1, now+1)
	r.run()
	if l := r.launches(); len(l) != 2 {
		t.Fatalf("7일 안·크게 안 늚 — 다시 분류 안 함: %v", l)
	}
	see("z2", 1, now+2) // 잡음 뒤 10번 ≥ 앞 1번
	out := r.run()
	if l := r.launches(); len(l) != 3 || !strings.Contains(out, "7일 안에 크게 늚") || !strings.HasSuffix(l[2][4], "-2") {
		t.Fatalf("크게 늘면 다시 분류(새 이름 -2): %v\n%s", l, out)
	}
	if st, _ := r.status("z2"); st != "분류" {
		t.Errorf("z2: %s", st)
	}
	r.triDone(r.launches()[2][4], "분류: 바깥원인 — 그대로\n")
	r.run()
	r.sql("UPDATE defect_acts SET at = at - 8*86400 WHERE act LIKE 'tri:%' AND k = (SELECT k FROM defects WHERE sig = 'z1');")
	out = r.run()
	if l := r.launches(); len(l) != 4 || !strings.Contains(out, "7일 지남") {
		t.Fatalf("7일 지나 다시 보인 것은 다시 분류: %v\n%s", l, out)
	}
}

// 하루 분류 상한(손잡이 defect_triage_day) — 넘는 것은 열림으로 두고 다음 날
func TestTriageDayCap(t *testing.T) {
	r := newDRig(t)
	writeFile(t, filepath.Join(os.Getenv("HERDR_TOOLS_CONFIG"), "knobs.tsv"), "defect_triage_day 2 # 시험\n")
	r.add(man("c1"), man("c2"), man("c3"))
	r.through(func(string) string { return "분류: 옳은거절 — 정해진 거절\n" })
	if l := r.launches(); len(l) != 2 || len(askJSON(t, "SELECT k FROM defects WHERE status = '열림'")) != 1 {
		t.Fatalf("오늘 둘: %v", l)
	}
	r.yesterday()
	r.run()
	if l := r.launches(); len(l) != 3 {
		t.Fatalf("다음 날 셋째: %v", l)
	}
}

// 분류가 새결함이라 해도 고칠 파일이 위험 영역이면 요청 없이 초안·결정 필요(장부 위험 영역과 같은 길)
func TestTriageRiskFiles(t *testing.T) {
	r := newDRig(t)
	r.add(man("k1"))
	r.through(func(string) string {
		return strings.Replace(triNewText, "고칠 파일: cmd/x/a.go", "고칠 파일: cmd/x/a.go, cmd/hc-merger/run.go", 1)
	})
	if st, _ := r.status("k1"); st != "결정 필요" || len(r.reqs()) != 0 {
		t.Fatalf("결정 필요·요청 0: %s %v", st, r.reqs())
	}
	if l := r.lane(); len(l) != 1 || !strings.Contains(l[0][3], "병합기") {
		t.Errorf("막힘 한 번: %v", l)
	}
}

// 표본 30건(검토가 다시 흘려 넣은 자가 점검 요청)을 후보 파일 꼴로 장부에 넣으면 29뿌리 모두 분류로 가고 요청은 0 — 28·29번은 잘린
// 꼬리(요청 ID)만 다른 같은 「PR 열기 실패」라 한 뿌리다(서명 맞추기 scSigNorm, ht-group-lead-hardening D-1)
func TestTriageSample30(t *testing.T) {
	r := newDRig(t)
	writeFile(t, filepath.Join(os.Getenv("HERDR_TOOLS_CONFIG"), "knobs.tsv"), "defect_triage_day 30 # 시험\n")
	at := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	var b strings.Builder
	b.WriteString("#cand v1\n")
	for _, s := range readSample30(t) {
		fmt.Fprintf(&b, "%s\t%s\t%s\t2\t1\t-\t-\t%s\t%s\t%s\tm1\t%s\n", s.key6, s.sig, s.rule, at, at, s.tool, s.sample) // 실물 12칸(도구·기계)
	}
	ss := selfcheckSightings("loop", b.String(), time.Now().Unix())
	if len(ss) != 30 {
		t.Fatalf("후보 30: %d", len(ss))
	}
	r.add(ss...)
	if n := len(askJSON(t, "SELECT k FROM defects WHERE status = '열림' AND risk = ''")); n != 29 {
		t.Fatalf("열림 29(위험 영역 0): %d", n)
	}
	r.run()
	if l := r.launches(); len(l) != 1 || len(r.reqs()) != 0 {
		t.Fatalf("첫 부름 분류 하나: %v %v", l, r.reqs())
	}
	r.through(func(string) string { return "분류: 모름 — 표본\n" })
	if l := r.launches(); len(l) != 29 || len(r.reqs()) != 0 {
		t.Fatalf("29뿌리 모두 분류·요청 0: %d %v", len(l), r.reqs())
	}
}

// 대기열의 기계 고르기: 빈 자리 있고 그 프로젝트 저장소 줄이 있는 기계 가운데 등급 작은 것, 같은 등급은 코어당 부하 낮은 것
func TestTriagePlace(t *testing.T) {
	r := newDRig(t)
	cfg := os.Getenv("HERDR_TOOLS_CONFIG")
	writeFile(t, cfg+"/hc-fill.tsv", "repo herdr-tools w1 /r/w1\nrepo herdr-tools w2 /r/w2\nrepo herdr-tools w3 /r/w3\nrepo herdr-tools full /r/f\n")
	writeFile(t, r.root+"/machines", `[{"machine":"full","free":0},{"machine":"nore","free":3},{"machine":"w2","free":1,"per_core":0.1},`+
		`{"machine":"w1","free":2,"per_core":0.9},{"machine":"w3","free":1,"per_core":0.05}]`)
	writeFile(t, cfg+"/knobs.tsv", "tier@w3 9 # 시험\n")
	if m, repo, err := triPlace("herdr-tools", time.Now()); err != nil || m != "w2" || repo != "/r/w2" {
		t.Errorf("같은 등급 부하 낮은 w2: %s %s %v", m, repo, err)
	}
	writeFile(t, cfg+"/knobs.tsv", "tier@w1 1 # 시험\n")
	if m, _, _ := triPlace("herdr-tools", time.Now()); m != "w1" {
		t.Errorf("등급 작은 w1: %s", m)
	}
	// 가벼운 일만(light_only@)은 제외, 앞 등급 과부하(tier_busy 초과)는 다음 등급으로 건너뜀(seat_flex@는 CPU 기준이라 제외)
	writeFile(t, cfg+"/knobs.tsv", "tier@w1 1 # 시험\nlight_only@w1 1 # 시험\ntier@w3 9 # 시험\n")
	if m, _, _ := triPlace("herdr-tools", time.Now()); m != "w2" {
		t.Errorf("light_only w1 제외 → w2: %s", m)
	}
	writeFile(t, r.root+"/machines", `[{"machine":"w1","free":2,"per_core":1.5},{"machine":"w2","free":1,"per_core":0.2}]`)
	writeFile(t, cfg+"/knobs.tsv", "tier@w1 1 # 시험\ntier_busy 100 # 시험\n")
	if m, _, _ := triPlace("herdr-tools", time.Now()); m != "w2" {
		t.Errorf("앞 등급 과부하 w1 건너뜀 → w2: %s", m)
	}
	writeFile(t, cfg+"/knobs.tsv", "tier@w1 1 # 시험\ntier_busy 100 # 시험\nseat_flex@w1 1 # 시험\n")
	if m, _, _ := triPlace("herdr-tools", time.Now()); m != "w1" {
		t.Errorf("seat_flex w1은 부하 평균으로 건너뛰지 않음 → w1: %s", m)
	}
	if m, _, err := triPlace("other", time.Now()); m != "" || err != nil {
		t.Errorf("저장소 줄 없음: %s %v", m, err)
	}
	writeFile(t, r.root+"/machines", "아님")
	if _, _, err := triPlace("herdr-tools", time.Now()); err == nil {
		t.Error("못 읽는 출력은 오류")
	}
}

// 「이미고침」 sha 확인(실물 git): 그 기계(이 기계)의 그 프로젝트 저장소 기본 가지(origin/HEAD)에 든 커밋이면 있음. 그 저장소에만 있고
// 착지하지 않은 커밋(레인 작업 트리와 같은 객체 저장소)·없는 sha·저장소 줄 없음은 없음, 저장소를 못 봄은 모름(감사 atpg2hj L-1·L-2)
func TestTriageShaLanded(t *testing.T) {
	setup(t)
	git := func(dir string, a ...string) string {
		t.Helper()
		o, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, a...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", a, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	up, tmp := t.TempDir(), t.TempDir()
	repo := tmp + "/clone"
	git(up, "init", "-q", "-b", "main")
	git(up, "commit", "-q", "--allow-empty", "-m", "a")
	git(tmp, "clone", "-q", up, repo)
	git(repo, "commit", "-q", "--allow-empty", "-m", "b") // 착지 안 한 레인 커밋
	landed, lane := git(up, "rev-parse", "HEAD"), git(repo, "rev-parse", "HEAD")
	writeFile(t, os.Getenv("HERDR_TOOLS_CONFIG")+"/hc-fill.tsv", "repo herdr-tools ctl "+repo+"\nrepo gone ctl "+tmp+"/nowhere\n")
	for _, c := range []struct {
		project, sha string
		want         tri.State
	}{
		{"herdr-tools", landed[:8], tri.Yes}, {"herdr-tools", landed, tri.Yes},
		{"herdr-tools", lane, tri.No}, {"herdr-tools", lane[:8], tri.No}, {"herdr-tools", "0badbeef", tri.No}, {"other", landed, tri.No},
		{"gone", landed, tri.Unknown},
	} {
		if g := triShaLanded("ctl", c.project, c.sha); g != c.want {
			t.Errorf("%s %s: %s (바람 %s)", c.project, c.sha, g, c.want)
		}
	}
}

// 「이미고침」 sha를 확인 못 함(기계가 잠깐 안 닿음)은 결과 읽기 실패처럼 다음 부름에 다시 — triTimeout 안에는 분류 그대로·막힘 없음,
// 지나면 결정 필요 + 막힘 한 번(감사 atpg2hj L-2)
func TestTriageShaUnknownRetries(t *testing.T) {
	r := newDRig(t)
	r.add(man("w1"))
	r.run()
	for n := range r.triOpen() {
		r.triDone(n, "분류: 이미고침 0ff1ab1e — 그 기계에서 본 착지\n")
	}
	for i := 0; i < 2; i++ {
		out := r.run()
		if st, _ := r.status("w1"); st != "분류" || len(r.lane()) != 0 || !strings.Contains(out, "다음에 다시") {
			t.Fatalf("부름 %d: 분류 그대로·막힘 없음: %s %v\n%s", i, st, r.lane(), out)
		}
	}
	r.sql("UPDATE defect_acts SET at = at - 5*3600 WHERE act LIKE 'tri:%';")
	r.run()
	r.run()
	if st, _ := r.status("w1"); st != "결정 필요" || len(r.lane()) != 1 || !strings.Contains(strings.Join(r.lane()[0], " "), "0ff1ab1e 착지를 확인 못 함") {
		t.Errorf("시간 넘김 뒤 결정 필요 + 막힘 한 번: %s %v", st, r.lane())
	}
}

// 틀 문서(docs/hc-history/triage-brief.md)와 코드의 틀은 같다
func TestTriageBriefDoc(t *testing.T) {
	b, err := os.ReadFile("../../docs/hc-history/triage-brief.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != triBriefTmpl {
		t.Error("docs/hc-history/triage-brief.md와 triBriefTmpl이 다르다 — 한쪽을 고치면 다른 쪽도")
	}
}

// 끝 보고(ht-dtr-report, 2026-12-03 실물 ht-dtr-a5a8c3-1 — 결과를 맞게 쓰고도 끝 보고가 없어 watch가 「멈춤 done turn 1」을 보냄): 지시문은 결과
// 파일을 둔 뒤 hc-lane report 완료 한 줄을 시킨다 — 읽기 레인은 완료 뒤 쉼·끝남을 멈춤으로 알리지 않는다(hc-lane stopWhy, TestStopWhy 「완료
// 바로 뒤 쉼」·「읽기 레인 완료 뒤 끝남」). 보고 글은 갈래 낱말과 결과 자리뿐(근거·증거는 믿지 않는 글이라 싣지 않는다). 지시문은 지휘 맥의
// 장부를 부르게 하지 않는다(증거는 지시문에 다 있다 — 장부에 닿지 않는 기계에서도 돈다). 결과 없이 끝나면 지금처럼 결정 필요 하나 + 막힘 하나
func TestTriageEndReport(t *testing.T) {
	r := newDRig(t)
	r.add(man("g1"))
	r.run()
	l := r.launches()
	if len(l) != 1 {
		t.Fatalf("분류 하나: %v", l)
	}
	b, err := os.ReadFile(l[0][2])
	if err != nil {
		t.Fatal(err)
	}
	s, name := string(b), l[0][4]
	end := `hc-lane report 완료 - "분류 <갈래> — 결과 ~/` + triRel(name) + `"`
	mv, at := strings.Index(s, "`mv`로 그 이름에 둔다"), strings.Index(s, end)
	if mv < 0 || at < mv {
		t.Fatalf("결과를 둔 뒤 끝 보고 %q가 없음:\n%s", end, s)
	}
	line := s[strings.LastIndex(s[:at], "\n")+1 : at+len(end)+strings.Index(s[at+len(end):], "\n")]
	for _, w := range []string{"새결함", "이미고침", "바깥원인", "옳은거절", "모름", "근거", "sha"} {
		if !strings.Contains(line, w) {
			t.Errorf("끝 보고 줄에 %q(갈래 다섯·근거·sha는 싣지 않음 안내) 없음: %s", w, line)
		}
	}
	if strings.Contains(s, "판정 줄(`hc-lane report 판정`)은 부르지 않는다") || strings.Contains(s, "hc-history defect show") {
		t.Errorf("옛 안내(끝 보고 없음·장부 조회) 남음:\n%s", s)
	}
	writeFile(t, r.root+"/gone", "") // 결과 없이 레인이 끝남
	r.run()
	if st, _ := r.status("g1"); st != "결정 필요" || len(r.lane()) != 1 || r.lane()[0][1] != "막힘" {
		t.Errorf("결과 없이 끝남: %s %v", st, r.lane())
	}
}

// 위험 영역 결정 필요 알림 글의 까닭(ht-dtr-report 4, 2026-12-03 실물 「위험 영역(0) — 결정 필요」 — 표에 없는 값이 왜 위험 영역인지 글에 없었다):
// 갈래를 정한 자리가 까닭을 넘긴다 — 표(riskarea)가 도구로 가른 것 · 출처가 준 칸(표에 없는 값) · 분류 새결함의 고칠 파일
func TestDispatchRiskWhy(t *testing.T) {
	cases := []struct {
		name string
		s    sighting
		tri  bool
		want []string
	}{
		{"표", sighting{tool: "cmd/hc-merger/culprit.go"}, false, []string{"위험 영역 병합기(도구 cmd/hc-merger/culprit.go)"}},
		{"출처 칸", sighting{source: "selfcheck", risk: "0"}, false, []string{"출처 selfcheck가 준 위험 영역 칸 「0」(위험 영역 표에 없음)"}},
		{"분류", sighting{}, true, []string{"분류 새결함의 고칠 파일이 위험 영역 병합기"}},
	}
	for _, c := range cases {
		r := newDRig(t)
		s := man("w1")
		s.source, s.risk = cmpOr(c.s.source, s.source), c.s.risk
		s.tool = cmpOr(c.s.tool, s.tool)
		r.add(s)
		if c.tri {
			r.through(func(string) string {
				return strings.Replace(triNewText, "고칠 파일: cmd/x/a.go", "고칠 파일: cmd/hc-merger/run.go", 1)
			})
		}
		r.run()
		l := r.lane()
		if st, _ := r.status("w1"); st != "결정 필요" || len(l) != 1 {
			t.Fatalf("%s: 결정 필요 + 막힘 하나: %s %v", c.name, st, l)
		}
		for _, w := range c.want {
			if !strings.Contains(l[0][3], "결정 필요: "+w) {
				t.Errorf("%s: 알림 글에 까닭 %q 없음: %s", c.name, w, l[0][3])
			}
		}
	}
}

type sampleRow struct{ num, rule, verdict, key6, tool, lane, sig, sample string }

func readSample30(t *testing.T) []sampleRow {
	t.Helper()
	f, err := os.Open("testdata/sample30.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []sampleRow
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for first := true; sc.Scan(); first = false {
		if first {
			if !strings.HasPrefix(sc.Text(), "#sample30 v1\t") {
				t.Fatalf("머리 줄 %q", sc.Text())
			}
			continue
		}
		c := strings.Split(sc.Text(), "\t")
		if len(c) != 8 {
			t.Fatalf("칸 %d개: %q", len(c), sc.Text())
		}
		rows = append(rows, sampleRow{c[0], c[1], c[2], c[3], c[4], c[5], c[6], c[7]})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return rows
}
