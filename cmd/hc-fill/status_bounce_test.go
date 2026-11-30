package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
)

// ht-smalls-1129: 장부가 다른 줄이 이어 받음·이미 main을 적은 반송 줄은 끝난 줄 — 「반송됨 → <이어 받은 줄>」·「반송됨 — 이미 main」. 장부에 줄이
// 없는 반송(옛 줄·방금 반송돼 처리 전·다시 맞춤 꺼짐)은 글만 「반송됨(이어 받은 줄 기록 없음)」이고 끝난 줄로 세지도 숨기지도 않는다(지휘 결정 —
// 감사 atp82fg 중간 1). 살아서 고치는 줄·다시 제출한 줄·원격을 못 읽음은 지금 글 그대로. 고치기 전은 모두 「감사 통과 — 대기열이 제출함」
func TestStatusBounceEnd(t *testing.T) {
	setData(t)
	HOME, LOCAL = t.TempDir(), "here"
	bin := t.TempDir()
	lsr := filepath.Join(bin, "ls-remote.txt")
	for n, body := range map[string]string{
		"git": "#!/bin/sh\n[ -f '" + bin + "/remote-bad' ] && exit 128\nfor a; do [ \"$a\" = ls-remote ] && exec cat '" + lsr + "'; done\nexit 1\n",
		"hc":  "#!/bin/sh\n[ \"$1\" = ls ] && echo '{\"terminals\":[{\"address\":\"t-alive\",\"name\":\"alive\",\"status\":\"idle\"}]}' && exit 0\nexit 1\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, n), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	confLines = []string{"repo app here " + bin}
	defer func() { confLines = nil }()

	now := time.Now().Truncate(time.Minute)
	at := func(m int) time.Time { return now.Add(time.Duration(-m) * time.Minute) }
	row := func(name string) Row {
		r := make(Row, qNF)
		for i := range r {
			r[i] = "-"
		}
		return r.Set(qName, name).Set(qProj, "app").Set(qMach, "here").Set(qAddr, "t-"+name).Set(qState, "up").Set(qOwner, "t9").
			Set(qAdded, at(300).Format("2006-01-02T15:04")).Set(qRID, fmt.Sprintf("r%d-1-1", at(300).Unix())).Set(qAudit, "auto")
	}
	names := []string{"rl", "im", "old", "alive", "resub", "stale", "fresh"}
	var q, au, last strings.Builder
	for _, n := range names {
		q.WriteString(row(n).Line() + "\n")
		au.WriteString(strings.Join([]string{"a-" + n, n, "1", "x", "s", "here", "t-" + n, "taken", "0", "pass", "0", "0", "-", "-", "0", "asub,asubok", "-"}, "\t") + "\n")
		if n != "alive" {
			last.WriteString(strings.Join([]string{n, "정리됨", "-", "10:00", "-", "-", "fresh", "-"}, "\t") + "\n")
		}
	}
	fs := func(m int, lane string) string { return fmt.Sprintf("%d-%s", at(m).Unix(), lane) }
	utc := func(m int) string { return at(m).UTC().Format("2006-01-02T15:04:05Z") }
	// 장부에 줄이 없는 반송 둘 — old(200분 전, 옛 줄)·fresh(30분 전, 바퀴가 아직 처리 전). 둘 다 끝남이 아니다(지휘 결정 — 감사 atp82fg 중간 1)
	ledger := "#since\t" + utc(10000) + "\n" +
		strings.Join([]string{fs(50, "rl"), "rl", "rl", "넣음", "rl-reland", utc(40), "t9", "자동 다시 맞춤 넣음 rl-reland"}, "\t") + "\n" +
		strings.Join([]string{fs(50, "rl"), "rl", "rl", "알림", "넣음", utc(40)}, "\t") + "\n" +
		// ht-bounce-one-owner B: 넣음만으로는 끝이 아니다 — 그 -reland 줄이 착지해 bounceEndTick이 끝을 적어야 끝난 줄
		strings.Join([]string{fs(50, "rl"), "rl", "rl", "끝", "착지 rl-reland", utc(40)}, "\t") + "\n" +
		strings.Join([]string{fs(45, "im"), "im", "im", "이미 main", "-", utc(42)}, "\t") + "\n" +
		strings.Join([]string{fs(400, "stale"), "stale", "stale", "넣음", "stale-reland", utc(390)}, "\t") + "\n" // 이 줄 접수 전의 옛 반송
	remote := fmt.Sprintf("aaaaaaaaaa11\trefs/merge-failed/%s\nbbbbbbbbbb22\trefs/merge-failed/%s\ncccccccccc33\trefs/merge-failed/%s\n"+
		"dddddddddd44\trefs/merge-failed/%s\neeeeeeeeee55\trefs/merge-failed/%s\nffffffffff66\trefs/merge-queue/%d-resub\n"+
		"1212121212aa\trefs/merge-failed/%s\n",
		fs(50, "rl"), fs(45, "im"), fs(200, "old"), fs(50, "alive"), fs(40, "resub"), at(20).Unix(), fs(30, "fresh"))
	for p, s := range map[string]string{Q: q.String(), AT: au.String(), DATA + "/last.tsv": last.String(), DATA + "/reland.tsv": ledger, lsr: remote} {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	call := func(args ...string) string {
		return captured(t, func() {
			qHeld = true
			defer func() {
				qHeld = false
				if e, ok := recover().(lockExit); !ok || e.code != 0 {
					t.Fatalf("종료 0이어야: %v", e)
				}
			}()
			statusCmd(args)
		})
	}
	nolog := "반송됨(이어 받은 줄 기록 없음)"
	line := func(out, name string) string {
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, name+" ") {
				return l
			}
		}
		return ""
	}
	rowEndRun(t)  // run 바퀴가 반송 끝을 끝 칸에 적은 뒤(rowend.go — 화면은 그 칸만 읽는다)
	out := call() // 기본 표(숨김 규칙이 먹는다)
	for n, want := range map[string]string{
		"rl":    "반송됨 → rl-reland 착지",
		"im":    "반송됨 — 이미 main",
		"old":   nolog, // 옛 줄 — 글만 사실대로, 숨기지 않음
		"fresh": nolog, // 반송 직후 장부 처리 전 — 같은 글, 숨기지 않음
	} {
		if l := line(out, n); !strings.Contains(l, want) || strings.Contains(l, "제출함") {
			t.Errorf("%s: %q, 바람 %q", n, l, want)
		}
	}
	// 넣은 뒤는 지금까지(초 단위 반올림이라 5h00m·5h01m — 끝난 줄처럼 반송 시각 200분 전에서 멈추면 1h40m)
	if strings.Contains(out, "숨김") || !strings.Contains(line(out, "old"), " 5h0") {
		t.Errorf("장부에 줄이 없는 반송은 끝난 줄이 아니다(숨기지 않고 넣은 뒤도 지금까지):\n%s", out)
	}
	if l := line(out, "rl"); !strings.Contains(l, "4h20m") {
		t.Errorf("넣은 뒤는 끝난 때(넣음 시각)까지: %q", l)
	}
	if l := line(out, "alive"); !strings.Contains(l, asubAud) || strings.Contains(l, "반송됨") {
		t.Errorf("살아서 고치는 줄은 그대로: %q", l)
	}
	if l := line(out, "resub"); !strings.Contains(l, "제출됨(병합기 줄 맨 앞 · 제출 순)") || strings.Contains(l, "반송됨") {
		t.Errorf("다시 제출한 줄은 그대로: %q", l)
	}
	if l := line(out, "stale"); strings.Contains(l, "반송됨") {
		t.Errorf("이 줄 접수 전의 옛 반송 기록은 안 본다: %q", l)
	}
	// 끝난 줄의 한 정의는 줄의 끝 칸 — 반송 끝 둘만 끝 칸(반송끝), 상태 한 장도 같은 줄만 끝남(Done). 글로는 끝을 읽지 않는다
	ends := map[string]string{}
	for _, r := range qRows() {
		if e, ok := rowEnd(r); ok {
			ends[r.F(qName)] = e.Kind
		}
	}
	if fmt.Sprint(ends) != fmt.Sprint(map[string]string{"im": endBounce, "rl": endBounce}) {
		t.Errorf("끝 칸: %v", ends)
	}
	for _, l := range stateCollect(time.Now()).Lanes {
		if l.Done != (ends[l.Name] != "") {
			t.Errorf("상태 한 장 %s Done %v — 끝 칸과 달라", l.Name, l.Done)
		}
	}
	if opsstate.Ended(opsstate.Lane{Stage: "반송됨 → rl-reland 착지"}) {
		t.Error("끝 칸 없이 단계 글만으로 끝남")
	}
	// 두 번째 실행 — 같은 답
	if again := call(); again != out {
		t.Errorf("두 번째 실행이 다르다:\n%s\n---\n%s", out, again)
	}
	// 다시 맞춤 꺼짐(장부 없음) → 같은 글·안 숨김
	if err := os.Remove(DATA + "/reland.tsv"); err != nil {
		t.Fatal(err)
	}
	if o := call(); !strings.Contains(line(o, "old"), nolog) || !strings.Contains(line(o, "fresh"), nolog) || strings.Contains(o, "숨김") {
		t.Errorf("장부 없음:\n%s", o)
	}
	// 장부가 넣음을 적은 뒤(옛 판 — 그 -reland 줄이 대기열에 기다림) → 다시 맞춤 중(끝 아님 — 넣은 뒤도 지금까지), 그 줄 착지로 끝을 적은 뒤 → 끝남
	// (넣은 뒤는 끝 시각까지). 그 줄이 대기열에 없으면 「빠짐」 — TestStatusBounceOldReland
	if err := appendLine(Q, row("fresh-reland").Set(qState, "wait").Set(qAddr, "-").Line()); err != nil {
		t.Fatal(err)
	}
	led2 := ledger + strings.Join([]string{fs(30, "fresh"), "fresh", "fresh", "넣음", "fresh-reland", utc(5)}, "\t") + "\n"
	if err := os.WriteFile(DATA+"/reland.tsv", []byte(led2), 0o644); err != nil {
		t.Fatal(err)
	}
	if l := line(call(), "fresh"); !strings.Contains(l, "반송됨 — fresh-reland 가 다시 맞춤 중") || !strings.Contains(l, " 5h0") {
		t.Errorf("장부가 넣음을 적은 뒤: %q", l)
	}
	led2 += strings.Join([]string{fs(30, "fresh"), "fresh", "fresh", "끝", "착지 fresh-reland", utc(5)}, "\t") + "\n"
	if err := os.WriteFile(DATA+"/reland.tsv", []byte(led2), 0o644); err != nil {
		t.Fatal(err)
	}
	if l := line(call("--all"), "fresh"); strings.Contains(l, "반송됨 → fresh-reland 착지") {
		t.Errorf("바퀴가 끝 칸을 적기 전에는 끝이 아니다: %q", l)
	}
	rowEndRun(t)
	if l := line(call("--all"), "fresh"); !strings.Contains(l, "반송됨 → fresh-reland 착지") || !strings.Contains(l, "4h55m") {
		t.Errorf("장부가 끝을 적은 뒤: %q", l)
	}
	// 원격을 못 읽음 → 끝 칸이 적힌 줄은 그대로 끝, 아닌 줄은 반송 글 없음(모름)
	if err := os.WriteFile(bin+"/remote-bad", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	bad := call("--all")
	for n, end := range map[string]bool{"rl": true, "im": true, "old": false, "fresh": true} {
		if l := line(bad, n); strings.Contains(l, "반송됨") != end || l == "" {
			t.Errorf("원격 모름(%s): %q", n, l)
		}
	}
}

// 옛 판 장부가 남은 대기열(지휘 t3yx 조사, ht-bounce-one-owner C): 끝은 bounceEnd 한 곳 — status는 같은 착지가 두는 착지 표식을 그 함수에 넘긴다.
// ① 장부 마지막이 넣음인데 그 -reland 줄이 rm됐거나 실행이 없으면(셸만 남음) 「다시 맞춤 중」이 아니다 — 그 줄 이름으로 착지했으면 끝, 아니면
// 「빠짐」·「실행 없음」(끝 아님). ② 장부에 없는 반송이 옛 -reland 줄로 착지했으면 끝(표식 없음·main 모름은 지금처럼 「이어 받은 줄 기록 없음」)
func TestStatusBounceOldReland(t *testing.T) {
	setData(t)
	for _, n := range []string{"x1", "x2", "x3", "x4", "x5", "x2-reland"} {
		os.WriteFile(DATA+"/"+n+".md", []byte("# "+n+"\n"), 0o644)
		if err := appendLine(Q, pad16(n, "app", DATA+"/"+n+".md", "-", "-", "up", "here", "t-"+n, "-", "2026-11-22T00:00", "-", "t9", "normal", "-", "auto").Line()); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := sinceOf(qrow("x1"))
	b := int64(num(s)) + 10 // 줄 접수 뒤 반송
	n := func(l string) string { return fmt.Sprintf("%d-%s", b, l) }
	tm := time.Unix(b, 0).UTC().Format("2006-01-02T15:04:05Z")
	var led []Row
	for _, l := range []string{"x1", "x2", "x3"} {
		led = append(led, splitRow(strings.Join([]string{n(l), l, l, "넣음", l + "-reland", tm, "t9", "자동 다시 맞춤 넣음", "-"}, "\t")))
	}
	alive := map[string]string{}
	see := stSee{Marks: map[string]stMark{"x3-reland": {b + 60, "abcdef1234567890"}, "x4-reland": {b + 120, "1234567890abcdef"}, "x5-reland": {b - 60, "ffff"}},
		Alive: func(a, nm string) string { return alive[a+" "+nm] }}
	last := splitRow("x\t정리됨\t-\t10:00\t-\t-\tfresh\t-")
	failed := map[string]int64{"x4": b, "x5": b}
	for _, c := range []struct {
		lane, want string
		end        bool
	}{
		{"x1", "반송됨 — x1-reland 빠짐(대기열에서 지움 — 고칠 실행 없음)", false}, // ① rm된 -reland
		{"x2", "반송됨 — x2-reland 실행 없음(고칠 실행 없음)", false},         // ① 줄은 있는데 실행 없음(셸만 남음)
		{"x3", "반송됨 → x3-reland 착지", true},                       // ① rm됐지만 그 줄 이름으로 착지
		{"x4", "반송됨 → x4-reland 착지", true},                       // ② 장부 없음 + 옛 -reland 줄로 착지
		{"x5", "반송됨(이어 받은 줄 기록 없음)", false},                      // ② 착지 표식이 반송 앞 — 끝 아님
	} {
		got, end, done := stBounce(qrow(c.lane), 0, led, failed, last, "", see)
		if got != c.want || done != c.end || done && end == 0 {
			t.Errorf("%s: %q 끝 %v(%d), 바람 %q %v", c.lane, got, done, end, c.want, c.end)
		}
	}
	alive["t-x2-reland x2-reland"] = "working" // 실행이 있으면 지금처럼
	if got, _, done := stBounce(qrow("x2"), 0, led, failed, last, "", see); got != "반송됨 — x2-reland 가 다시 맞춤 중" || done {
		t.Errorf("실행 있음: %q %v", got, done)
	}
}
