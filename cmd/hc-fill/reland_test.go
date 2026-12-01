package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// 옛 판 다시 맞춤 줄 이름(<바탕>-reland, -reland<k>)은 읽기만 — 그 줄의 반송은 장부에 바탕이 없으면 이름에서 바탕을 찾는다
// (ht-bounce-one-owner C: -reland 새 줄은 더 만들지 않는다)
func TestRelandOldNameBase(t *testing.T) {
	for in, want := range map[string]string{"fill-gc-reland": "fill-gc", "fill-gc-reland2": "fill-gc", "fill-gc": "fill-gc", "a-reland-x": "a-reland-x"} {
		if got := relandSuf.ReplaceAllString(in, ""); got != want {
			t.Errorf("%q → %q, 바람 %q", in, got, want)
		}
	}
}

// rlEv: 병합기 기계 box가 적은 반송 사건(cmd/hc-merger fail()의 글 꼴)
func rlEv(tm, lane, n, why, to string) string {
	msg := "병합기: " + why + " — 원본 aaaaaaaa, 기준 bbbbbbbb, 제출 ID box-" + lane + ", refs/merge-failed/" + n + " 로 옮김(lane/" + lane + " 는 그대로), 로그 /s/merger-logs/" + lane + ".log"
	return strings.Join([]string{tm, "box", "-", lane, "막힘", "-", msg, "-", to, "-", "-", "-"}, "\t")
}

// rlPush: 기본 가지에 없는 반송 커밋 하나를 refs/merge-failed/<n>에(bnRepo 위 — 작업 클론은 origin/main으로 되돌린다)
func rlPush(t *testing.T, w string, git func(string, ...string), n string) {
	t.Helper()
	if err := os.WriteFile(w+"/"+n+".txt", []byte(n+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(w, "add", "--", n+".txt")
	git(w, "commit", "-q", "-m", n+": 일")
	git(w, "push", "-q", "origin", "HEAD:refs/merge-failed/"+n)
	git(w, "reset", "-q", "--hard", "origin/main")
}

// rlUp: 반송됨 대기 줄을 다시 띄운 것처럼(같은 줄 ID로 떠 있음·새 주소)
func rlUp(t *testing.T, lane, addr string) {
	t.Helper()
	r := qrow(lane)
	if r == nil || qset(true, r.F(qRID), lane, "up", "here", addr, "-", "-", "") != 0 {
		t.Fatalf("다시 띄운 줄로 못 바꿈: %v", r)
	}
}

// noReland: 대기열에 -reland 줄이 없다(장면마다)
func noReland(t *testing.T) {
	t.Helper()
	for _, r := range qRows() {
		if relandSuf.MatchString(r.F(qName)) {
			t.Fatalf("-reland 줄이 생김: %v", qRows())
		}
	}
}

// 장면 4·6(원래 실행 없음 · 다시 반송): rebase 충돌 반송도 그 레인 줄을 같은 이름·같은 줄 ID의 반송됨 대기로(충돌 절 — 충돌 파일·좁은 확인·
// --verdict 없이 다시 냄), 새 줄 0. 줄 없음·since 앞·원격에 없음·병합기 기계 아님은 띄우지 않는다. 다시 띄운 실행이 또 반송되면 같은 줄로
// 횟수+1, reland_max(2)를 넘으면 주인 지휘에 막힘 한 번. 같은 반송은 두 번 다루지 않는다. 모든 장면에서 고치는 실행 0~1
func TestRelandTick(t *testing.T) {
	w, git := bnRepo(t)
	for _, n := range []string{"100-l-a", "200-l-c", "300-l-a", "400-l-a", "500-l-b"} {
		rlPush(t, w, git, n)
	}
	os.Remove(DATA + "/reland.tsv")
	row := bnRow(t, "l-a")
	conflict := "착지 실패(종료 3, 충돌 a.go b.go)"
	EV = []string{rlEv("2026-11-22T00:00:00Z", "l-a", "100-l-a", conflict, "t9")}
	relandTick() // 첫 바퀴: 기록 파일만 만든다(그 앞 반송은 안 봄)
	if r := qrow("l-a"); r.F(qState) != "up" || !isFile(DATA+"/reland.tsv") {
		t.Fatalf("첫 바퀴는 기록 파일만: %v", r)
	}
	os.WriteFile(DATA+"/reland.tsv", []byte("#since\t2026-11-22T00:00:00Z\n"), 0o644)
	// 줄 없음(대기열 밖·검증 실패) · 원격에 없음 · since 앞 · 병합기 기계 아님
	EV = append(EV,
		rlEv("2026-11-22T00:01:00Z", "l-c", "200-l-c", "착지 실패(종료 1)", "t9"),
		rlEv("2026-11-22T00:02:00Z", "l-d", "250-l-d", conflict, "t9"),
		rlEv("2026-11-21T23:00:00Z", "l-b", "500-l-b", conflict, "t9"),
		strings.Replace(rlEv("2026-11-22T00:03:00Z", "l-e", "260-l-e", conflict, "-"), "\tbox\t", "\tother\t", 1),
	)
	MQP, MQS, MQBAD = "", nil, ""
	relandTick()
	r := qrow("l-a")
	if r == nil || r.F(qState) != "wait" || rowMode(r) != mBounced || r.F(qRID) != row.F(qRID) || r.F(qAudit) != "auto" || len(qRows()) != 1 {
		t.Fatalf("충돌 반송 → 같은 줄 반송됨 대기, 새 줄 없음: %v", qRows())
	}
	noReland(t)
	sec := bounceSec("l-a")
	for _, s := range []string{"git fetch origin refs/merge-failed/100-l-a ", "### 충돌 파일(병합기가 3자 합침으로 본 것)\na.go b.go", "/s/merger-logs/l-a.log",
		"머리 l-a:", "--abort 금지", "푼 파일 둘레의 빌드·시험만", "--verdict 없이", "이 반송을 고치는 실행은 이것 하나"} {
		if !strings.Contains(sec, s) {
			t.Errorf("반송 절에 %q 없음:\n%s", s, sec)
		}
	}
	if strings.Contains(sec, "### 실패 줄") {
		t.Errorf("충돌 반송 절에 실패 줄 묶음:\n%s", sec)
	}
	rep, _ := readFile(DATA + "/reports")
	if !strings.Contains(rep, "report|중간|-|반송 다시 띄움 l-a — ") || !strings.Contains(rep, "--to|t9|--key|hf:reland:100-l-a|") || strings.Count(rep, "\n") != 1 {
		t.Fatalf("주인 알림 한 번: %q", rep)
	}
	if k := fixers(t, "100-l-a", "l-a"); k != 1 {
		t.Fatalf("고치는 실행 %d개", k)
	}
	MQP, MQS, MQBAD = "", nil, ""
	relandTick() // 같은 반송을 다시 보지 않는다
	if rep2, _ := readFile(DATA + "/reports"); rep2 != rep || len(qRows()) != 1 {
		t.Fatalf("두 번 다룸: %q %v", rep2, qRows())
	}
	// 다시 띄운 실행이 또 반송 → 같은 줄로 둘째, 그것도 반송 → 상한(2) 넘어 막힘(줄은 떠 있는 그대로)
	rlUp(t, "l-a", "here/t6")
	EV = append(EV, rlEv("2026-11-22T01:00:00Z", "l-a", "300-l-a", conflict, "t9"))
	MQP, MQS, MQBAD = "", nil, ""
	relandTick()
	if r := qrow("l-a"); r.F(qState) != "wait" || !strings.Contains(bounceSec("l-a"), "refs/merge-failed/300-l-a ") || fixers(t, "300-l-a", "l-a") != 1 {
		t.Fatalf("다시 반송 → 같은 줄 반송됨 대기: %v", r)
	}
	rlUp(t, "l-a", "here/t7")
	EV = append(EV, rlEv("2026-11-22T02:00:00Z", "l-a", "400-l-a", conflict, "t9"))
	MQP, MQS, MQBAD = "", nil, ""
	relandTick()
	rep, _ = readFile(DATA + "/reports")
	if r := qrow("l-a"); r.F(qState) != "up" || len(qRows()) != 1 || !strings.Contains(rep, "report|막힘|-|l-a 병합기 rebase 충돌로 또 반송 — 자동 다시 맞춤 2번 넘음") {
		t.Fatalf("상한 막힘(줄 그대로): %v %q", qRows(), rep)
	}
	noReland(t)
	rl, _ := readFile(DATA + "/reland.tsv")
	for _, s := range []string{"250-l-d\tl-d\tl-d\t없음", "200-l-c\tl-c\tl-c\t줄 없음", "100-l-a\tl-a\tl-a\t다시 띄움\tl-a\t", "300-l-a\tl-a\tl-a\t다시 띄움\tl-a\t", "400-l-a\tl-a\tl-a\t상한"} {
		if !strings.Contains(rl, s) {
			t.Errorf("기록에 %q 없음:\n%s", s, rl)
		}
	}
	// 끔(reland_max 0) — 원격에 실제 있는 새 반송이어도 대기열·처리 장부·주인 알림이 모두 그대로(R-31)
	confLines = append(confLines, "reland_max 0")
	rlPush(t, w, git, "600-l-f")
	bnRow(t, "l-f")
	EV = append(EV, rlEv("2026-11-22T03:00:00Z", "l-f", "600-l-f", conflict, "t9"))
	snap := func() string {
		q, _ := readFile(Q)
		rl, _ := readFile(DATA + "/reland.tsv")
		rp, _ := readFile(DATA + "/reports")
		return q + "\x00" + rl + "\x00" + rp
	}
	before := snap()
	MQP, MQS, MQBAD = "", nil, ""
	relandTick()
	if after := snap(); after != before {
		t.Fatalf("reland_max 0이면 끔 — 바뀜:\n전 %q\n뒤 %q", before, after)
	}
}

// rlFakeGit: PATH 앞(DATA)에 git 대역 — refs/merge-failed/ 조회만 DATA/lsmode에 따라 꾸미고(part: 「deadbeef」 한 낱말·0,
// empty0: 빈 출력·0, fail: 128, trail: 진짜 응답 뒤 꼴 틀린 줄), 나머지는 진짜 git. 조회 인자는 DATA/lsr.log에
func rlFakeGit(t *testing.T) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	sh := "#!/bin/sh\ncase \"$*\" in *refs/merge-failed/*)\n  echo \"$*\" >>" + DATA + "/lsr.log\n" +
		"  case $(cat " + DATA + "/lsmode 2>/dev/null) in\n" +
		"    part) echo deadbeef; exit 0 ;;\n    empty0) exit 0 ;;\n    fail) exit 128 ;;\n" +
		"    trail) \"" + real + "\" \"$@\"; echo garbage; exit 0 ;;\n  esac ;;\nesac\nexec \"" + real + "\" \"$@\"\n"
	if err := os.WriteFile(DATA+"/git", []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
}

// R-15: 원격 참조 조회는 「<40/64자 16진>\trefs/merge-failed/<n>」 줄만 있을 때 있음, --exit-code 종료 2·빈 출력일 때만 없음,
// 나머지(한 낱말·빈 출력+0·실패·꼴 틀린 줄)는 모름 — 모름이면 장부·대기열을 안 바꾸고 다음 바퀴에 다시 본다
func TestRelandFindStrict(t *testing.T) {
	w, git := bnRepo(t)
	rlPush(t, w, git, "100-l-a")
	rlFakeGit(t)
	for _, c := range []struct{ mode, n, want string }{
		{"part", "100-l-a", "모름"}, {"empty0", "100-l-a", "모름"}, {"fail", "100-l-a", "모름"}, {"trail", "100-l-a", "모름"},
		{"part", "900-l-z", "모름"}, {"empty0", "900-l-z", "모름"},
		{"real", "100-l-a", "있음"}, {"real", "900-l-z", "없음"},
	} {
		os.WriteFile(DATA+"/lsmode", []byte(c.mode), 0o644)
		if p, st := relandFind(c.n); st != c.want || (st == "있음") != (p == "app") {
			t.Errorf("%s %s: %q %q, 바람 %s", c.mode, c.n, p, st, c.want)
		}
	}
	if l, _ := readFile(DATA + "/lsr.log"); !strings.Contains(l, "ls-remote --exit-code origin refs/merge-failed/") {
		t.Errorf("--exit-code로 묻지 않음: %q", l)
	}
	// 빈 출력+0 뒤 다음 바퀴에 정상 응답 — 첫 바퀴는 받아 적기(옴)만 하고 판정하지 않고, 둘째 바퀴에 같은 이름 다시 띄움
	bnRow(t, "l-a")
	EV = []string{rlEv("2026-11-22T00:01:00Z", "l-a", "100-l-a", "착지 실패(종료 3, 충돌 a.go)", "t9")}
	os.WriteFile(DATA+"/lsmode", []byte("empty0"), 0o644)
	MQP, MQS, MQBAD = "", nil, ""
	relandTick()
	if b, _ := bnOf(bnNow(), "100-l-a"); b.St != bsCame || b.What != "옴" || qrow("l-a").F(qState) != "up" {
		t.Fatalf("모름이면 옴 그대로(판정 없음): %+v %v", b, qRows())
	}
	os.WriteFile(DATA+"/lsmode", []byte("real"), 0o644)
	MQP, MQS, MQBAD = "", nil, ""
	relandTick()
	if r := qrow("l-a"); r.F(qState) != "wait" || rowMode(r) != mBounced {
		t.Fatalf("복구 뒤 다시 띄우지 않음: %v", qRows())
	}
	noReland(t)
}

// R-17: 기능을 켠 첫 정상 바퀴(사건 0개여도)에 #since를 적고, 그 뒤 도착한 반송은 처리한다.
// 사건을 못 읽은 바퀴·병합기 기계가 연결 안 된 바퀴는 기준을 적지 않는다(그 사이 반송을 앞 이력으로 버리지 않게)
func TestRelandSinceFirst(t *testing.T) {
	w, git := bnRepo(t)
	os.Remove(DATA + "/reland.tsv")
	EV, CONN = nil, nil // box 연결 안 됨 — 그 기계의 사건을 못 봤다
	relandTick()
	if isFile(DATA + "/reland.tsv") {
		t.Fatal("병합기 기계 사건을 못 본 바퀴에 기준을 적음")
	}
	CONN, EVBAD = []string{"box"}, true
	relandTick()
	EVBAD = false
	if isFile(DATA + "/reland.tsv") {
		t.Fatal("사건을 못 읽은 바퀴에 기준을 적음")
	}
	relandTick() // 첫 정상 바퀴, 사건 0개
	rl, _ := readFile(DATA + "/reland.tsv")
	if !strings.HasPrefix(rl, "#since\t") {
		t.Fatalf("첫 정상 바퀴에 기준 없음: %q", rl)
	}
	rlPush(t, w, git, "100-l-a")
	bnRow(t, "l-a")
	EV = []string{rlEv(strings.TrimPrefix(lines(rl)[0], "#since\t"), "l-a", "100-l-a", "착지 실패(종료 3, 충돌 a.go)", "t9")}
	MQP, MQS, MQBAD = "", nil, ""
	relandTick()
	if r := qrow("l-a"); r.F(qState) != "wait" || rowMode(r) != mBounced {
		t.Fatalf("켠 뒤 도착한 반송을 처리하지 않음: %v", qRows())
	}
}

// 장면 9 · R-18(옛 판과 섞임): 옛 판이 넣은 31자 바탕의 -reland 줄이 또 반송되면 그 줄 이름 그대로 반송됨 대기(새 -reland2 없음), 바탕은
// 장부의 바탕을 잇고(잘린 이름에서 새 바탕을 만들지 않는다) 옛 넣음도 횟수에 든다 — 둘째 반송에서 상한(2)
func TestRelandLongChain(t *testing.T) {
	w, git := bnRepo(t)
	long := "abcdefghij-abcdefghij-abcdefghi" // 31자
	old := "abcdefghij-abcdefghij-abc-reland"
	conflict := "착지 실패(종료 3, 충돌 a.go)"
	appendLine(DATA+"/reland.tsv", "100-x1\t"+long+"\t"+long+"\t넣음\t"+old+"\t2026-11-22T00:30:00Z\tt9\t자동 다시 맞춤 넣음\t-")
	appendLine(DATA+"/reland.tsv", "100-x1\t"+long+"\t"+long+"\t알림\t넣음\t2026-11-22T00:30:00Z")
	bnRow(t, old)
	for i, n := range []string{"200-x2", "300-x3"} {
		rlPush(t, w, git, n)
		EV = append(EV, rlEv("2026-11-22T0"+string(rune('1'+i))+":00:00Z", old, n, conflict, "t9"))
		MQP, MQS, MQBAD = "", nil, ""
		relandTick()
		if len(qRows()) != 1 {
			t.Fatalf("줄을 더하지 않는다: %v", qRows())
		}
		if i == 0 {
			if r := qrow(old); r.F(qState) != "wait" || rowMode(r) != mBounced {
				t.Fatalf("옛 -reland 줄은 그 이름으로 반송됨 대기: %v", r)
			}
			rlUp(t, old, "here/t6")
		}
	}
	rl, _ := readFile(DATA + "/reland.tsv")
	for _, s := range []string{"200-x2\t" + old + "\t" + long + "\t다시 띄움\t" + old + "\t", "300-x3\t" + old + "\t" + long + "\t상한"} {
		if !strings.Contains(rl, s) {
			t.Errorf("기록에 %q 없음:\n%s", s, rl)
		}
	}
}

// R-19: 등록과 알림을 따로 적는다 — 알림이 실패하면(종료 3) 다음 바퀴에 같은 키로 다시, 된 뒤에는 다시 안 보낸다
func TestRelandNotifyRetry(t *testing.T) {
	w, git := bnRepo(t)
	os.WriteFile(DATA+"/hc-lane", []byte("#!/bin/sh\nprintf '%s|' \"$@\" >>"+DATA+"/reports\necho >>"+DATA+"/reports\n"+
		"[ ! -e "+DATA+"/report-fail ] || exit 3\n"), 0o755)
	rlPush(t, w, git, "100-l-a")
	bnRow(t, "l-a")
	EV = []string{rlEv("2026-11-22T00:01:00Z", "l-a", "100-l-a", "착지 실패(종료 3, 충돌 a.go)", "t9")}
	os.WriteFile(DATA+"/report-fail", nil, 0o644)
	relandTick()
	if r := qrow("l-a"); r.F(qState) != "wait" {
		t.Fatalf("등록 안 됨: %v", qRows())
	}
	os.Remove(DATA + "/report-fail")
	for i := 0; i < 2; i++ {
		MQP, MQS, MQBAD = "", nil, ""
		relandTick()
	}
	rep, _ := readFile(DATA + "/reports")
	key := "--key|hf:reland:100-l-a|"
	if strings.Count(rep, "\n") != 2 || strings.Count(rep, key) != 2 || len(qRows()) != 1 {
		t.Fatalf("알림 재시도(실패 1·성공 1, 같은 키): %q %v", rep, qRows())
	}
}
