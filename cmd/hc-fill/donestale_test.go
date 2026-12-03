package main

// 「완료」로 멈춘 줄의 끝과 완료 뒤 멈춤 단계(ht-stale-done-rows, 2026-12-03 — 한 프로젝트 줄 둘이 355시간째 「완료」로 남았다)

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/tri"
)

// 판정 하나(rowEndJudge 안의 doneEnd): 완료 sha가 기본 가지에 듦 → 착지(바깥 길), 커밋 없는 완료 + 터미널·임대 없음 → 끝남.
// 터미널이 살아 있거나 모르면·기본 가지에 없거나 모르면·임대가 남으면 지금처럼 기다림. 끝 칸이 이미 있으면 git을 부르지 않는다
func TestDoneEndJudge(t *testing.T) {
	setData(t)
	now := time.Now().Truncate(time.Second)
	add := now.Add(-15 * 24 * time.Hour)
	rid := fmt.Sprintf("r%d-1-1", add.Truncate(time.Minute).Unix())
	done := now.Unix() - 14*24*3600
	r := reRow("land-turn-short", "up", "w", "w/t22", rid, add)
	last := func(sha, msg string) Row {
		return Row{"land-turn-short", "완료", sha, "10:00", msg, "-", "fresh", rid, itoa(done)}
	}
	calls := 0
	in := func(st tri.State) func(string, string) tri.State {
		return func(p, sha string) tri.State {
			calls++
			if p != "app" || sha != "ed8a4b12" {
				t.Errorf("기본 가지 조회 인자: %s %s", p, sha)
			}
			return st
		}
	}
	cases := []struct {
		name, sha, msg, live string
		inMain               tri.State
		quiet                bool
		born                 int64 // 완료 커밋을 만든 때(0 = 모름)
		want                 rowEndV
	}{
		{name: "완료 sha가 main에 듦 — land-turn-short 꼴", sha: "ed8a4b12", msg: "정리 끝 — 워크트리·브랜치 지움(clean --archive)",
			inMain: tri.Yes, want: rowEndV{endLanded, done, "ed8a4b12(바깥 길)"}},
		{name: "main에 듦 — 줄 접수 뒤 만든 커밋", sha: "ed8a4b12", msg: "끝", inMain: tri.Yes, born: add.Unix() + 3600,
			want: rowEndV{endLanded, done, "ed8a4b12(바깥 길)"}},
		// 보고만 한 레인의 「완료 HEAD」 — sha가 줄 접수 전부터 main에 있던 바탕 커밋(감사 atpg8f2 L-1: 「착지(바깥 길)」로 닫고 착지 사건 글까지 냈다)
		{name: "main에 듦 — 줄 접수 전 바탕 커밋 + 터미널·임대 없음", sha: "ed8a4b12", msg: "보고만", inMain: tri.Yes, born: add.Unix() - 3600, quiet: true,
			want: rowEndV{endCleaned, done, "커밋 없는 완료"}},
		{name: "main에 듦 — 줄 접수 전 바탕 커밋 + 임대 남음", sha: "ed8a4b12", msg: "보고만", inMain: tri.Yes, born: add.Unix() - 3600},
		{name: "main에 없음", sha: "ed8a4b12", msg: "끝", inMain: tri.No},
		{name: "main에 들었는지 모름", sha: "ed8a4b12", msg: "끝", inMain: tri.Unknown},
		{name: "main에 들었어도 터미널이 살아 있음", sha: "ed8a4b12", msg: "끝", inMain: tri.Yes, live: "idle"},
		{name: "커밋 없는 완료 + 터미널·임대 없음 — travel-ux-review 꼴", sha: "-", msg: "보고만", quiet: true,
			want: rowEndV{endCleaned, done, "커밋 없는 완료"}},
		{name: "커밋 없는 완료 + 임대 남음·끝남 모름", sha: "-", msg: "보고만"},
		{name: "커밋 없는 완료 + 터미널 살아 있음", sha: "-", msg: "보고만", quiet: true, live: "idle"},
		{name: "커밋 없는 완료 + 터미널 모름", sha: "-", msg: "보고만", quiet: true, live: "?연결 안 됨"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := reFacts()
			f.Last["land-turn-short"] = last(c.sha, c.msg)
			f.Live = func(string, string) string { return c.live }
			f.InMain, f.Quiet = in(c.inMain), func(Row) bool { return c.quiet }
			f.Born = func(p, sha string) int64 { return c.born }
			e, ok := rowEndJudge(r, f)
			if ok != (c.want.Kind != "") || ok && e != c.want {
				t.Fatalf("판정 %+v %v, 바람 %+v", e, ok, c.want)
			}
		})
	}
	// 끝 칸이 이미 있는 줄(옛 「정리 끝」 꼴로 끝남)은 git 없이 — 기본 가지 조회를 부르지 않는다
	calls = 0
	f := reFacts()
	f.Last["land-turn-short"] = last("ed8a4b12", "끝")
	f.InMain = in(tri.Yes)
	if _, ok := rowEndJudge(rowEndSet(r, rowEndV{endCleaned, done, "-"}), f); ok || calls != 0 {
		t.Fatalf("끝 칸 있는 줄에 git: 판정 %v, 조회 %d번", ok, calls)
	}
	// 다른 줄(옛 실행)의 완료는 이 줄 것이 아니다
	f = reFacts()
	f.Last["land-turn-short"] = Row{"land-turn-short", "완료", "-", "10:00", "보고만", "-", "fresh", "r-other", itoa(add.Unix() - 60)}
	f.Quiet = func(Row) bool { return true }
	if _, ok := rowEndJudge(r, f); ok {
		t.Fatal("옛 실행의 완료로 닫음")
	}
}

// 바퀴 하나(rowEndTick — 실제 git 임시 저장소·가짜 hc·hc-lane): 실물 두 줄 꼴이 다음 바퀴에 닫히고, 기본 가지에 없는 완료·임대가 남은
// 커밋 없는 완료·살아 있는 터미널은 그대로
func TestDoneStaleTick(t *testing.T) {
	setData(t)
	ol, of, ofb, oterms, osnap, oconn := LOCAL, FETCHED, FETCHBAD, TERMS, LSSNAP, CONN
	t.Cleanup(func() { LOCAL, FETCHED, FETCHBAD, TERMS, LSSNAP, CONN = ol, of, ofb, oterms, osnap, oconn })
	g := func(dir string, a ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, a...)...)
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", a, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	o, cl := DATA+"/o.git", DATA+"/c"
	g(DATA, "init", "-q", "--bare", "-b", "main", o)
	g(DATA, "clone", "-q", o, cl)
	// 줄 접수(15일 전) 전에 만든 바탕 커밋 — 보고만 한 레인이 「완료 HEAD」로 낸 sha
	old := time.Now().Add(-20 * 24 * time.Hour).Format(time.RFC3339)
	oc := exec.Command("git", "-C", cl, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "옛 바탕")
	oc.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+old, "GIT_AUTHOR_DATE="+old)
	if out, err := oc.CombinedOutput(); err != nil {
		t.Fatalf("옛 바탕: %v %s", err, out)
	}
	oldBase := g(cl, "rev-parse", "HEAD")
	g(cl, "commit", "-q", "--allow-empty", "-m", "바탕")
	g(cl, "push", "-q", "origin", "HEAD:main")
	g(cl, "remote", "set-head", "origin", "main")
	inMain := g(cl, "rev-parse", "HEAD")
	g(cl, "checkout", "-q", "-b", "side")
	g(cl, "commit", "-q", "--allow-empty", "-m", "아직 안 들어간 커밋")
	notMain := g(cl, "rev-parse", "HEAD")

	bin := DATA + "/bin"
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for n, s := range map[string]string{
		"hc": "#!/bin/sh\necho '{\"error\":{\"hint\":\"see hc ls --all\",\"kind\":\"not_found\",\"message\":\"no terminal\"}}'\nexit 3\n",
		"hc-lane": "#!/bin/sh\ncase \"$1\" in report) printf '%s\\n' \"$*\" >>'" + DATA + "/report.log'; exit 0;; esac\n" +
			"case \" $* \" in *\" lease-held \"*) echo '" + inMain + " hc-lane lease lease-held w 2026-11-18T00:00:00Z';; *) echo -;; esac\n",
	} {
		if err := os.WriteFile(bin+"/"+n, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	LOCAL, FETCHED, FETCHBAD = "w", "", ""
	confLines = []string{"repo app w " + cl}

	add := time.Now().Add(-15 * 24 * time.Hour)
	since := add.Truncate(time.Minute).Unix()
	done := itoa(time.Now().Unix() - 14*24*3600)
	var q, last strings.Builder
	put := func(name, addr, i, sha, msg string) {
		rid := fmt.Sprintf("r%d-1-%s", since, i)
		q.WriteString(reRow(name, "up", "w", addr, rid, add).Line() + "\n")
		last.WriteString(strings.Join([]string{name, "완료", sha, "10:00", msg, "-", "fresh", rid, done}, "\t") + "\n")
	}
	put("land-turn-short", "w/t22", "1", head(inMain, 8), "끝")
	put("travel-ux-review", "w/t7pw", "2", "-", "보고만")
	put("not-in-main", "w/t30", "3", head(notMain, 8), "끝")
	put("lease-held", "w/t31", "4", "-", "보고만")
	put("still-live", "w/t32", "5", "-", "보고만")
	put("head-only", "w/t33", "6", head(oldBase, 8), "보고만")
	for f, s := range map[string]string{"queue.tsv": q.String(), "last.tsv": last.String()} {
		if err := os.WriteFile(DATA+"/"+f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	TERMS, LSSNAP, CONN = []Term{{M: "w", Addr: "w/t32", Name: "still-live", Status: "idle"}}, true, []string{"w"}

	rowEndRun(t)
	got := map[string]string{}
	for _, r := range qRows() {
		got[r.F(qName)] = dash(r.F(qEnd)) + " " + dash(r.F(qEndRef))
	}
	want := map[string]string{
		"land-turn-short":  endLanded + " " + head(inMain, 8) + "(바깥 길)",
		"travel-ux-review": endCleaned + " 커밋 없는 완료",
		"head-only":        endCleaned + " 커밋 없는 완료", // 바탕 커밋의 「완료 HEAD」 — 착지 사건 없음(아래 사건은 land-turn-short 한 줄)
		"not-in-main":      "- -", "lease-held": "- -", "still-live": "- -",
	}
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s: 끝 칸 %q, 바람 %q", n, got[n], w)
		}
	}
	// 바깥 길 착지는 운영 사건(이름 hc-fill) 한 줄을 주인에게 — 레인 이름의 착지 사건이 아니라 착지 장부·on-land에 안 든다. 커밋 없는 완료는 없음
	b, _ := os.ReadFile(DATA + "/report.log")
	rep := strings.TrimSpace(string(b))
	wantRep := fmt.Sprintf("report 중간 - land-turn-short 착지(바깥 길) %s — 완료 커밋이 이미 기본 가지에 있어 줄을 닫음(감사·착지·on-land 없이, w/t22) "+
		"--name hc-fill --to m/t1 --key hf:land-turn-short:outland:r%d-1-1:%s", head(inMain, 8), since, head(inMain, 8))
	if rep != wantRep {
		t.Fatalf("사건:\n%q\n바람:\n%q", rep, wantRep)
	}
	before, _ := os.ReadFile(Q)
	rowEndRun(t) // 두 번째 바퀴: 줄도 사건도 그대로
	if after, _ := os.ReadFile(Q); string(after) != string(before) {
		t.Error("두 번째 바퀴가 대기열을 바꿈")
	}
	if b2, _ := os.ReadFile(DATA + "/report.log"); string(b2) != string(b) {
		t.Errorf("두 번째 바퀴에 사건: %q", b2)
	}
}

// 완료 뒤 멈춤 1단계(stallTick): done_stall분에 주인에게 옛 열쇠로 한 번, 그 줄과 알림 시각(완료 + 문턱)을 stall.tsv에 — 올린 단계의
// 재료. 오래돼도 stallTick은 단계를 붙이지 않는다(advise 길이 맡음). 끝 칸이 적힌 줄은 알리지도 적지도 않는다
func TestStallRecord(t *testing.T) {
	sha := "e4e507b4" + strings.Repeat("0", 32) // 가짜 SHA는 실행 중에(비밀 꼴 검사)
	n := "w20"
	setup := func(t *testing.T, ago time.Duration, end bool) string {
		DATA = t.TempDir()
		Q, AT, LOCAL, dry, EVBAD, CONN = DATA+"/queue.tsv", DATA+"/audit.tsv", "m", false, false, nil
		confLines = []string{"done_stall 60", "repo app m " + DATA}
		FETCHED, FETCHBAD, MQP, MQS, MQBAD = "", "", "", nil, ""
		TERMS = []Term{{M: "m", Addr: "m/" + n, Name: n}}
		wr := func(f, s string) {
			if err := os.WriteFile(DATA+"/"+f, []byte(s), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		log := DATA + "/hc-lane.log"
		wr("hc-lane", "#!/bin/sh\nprintf '%s\\n' \"$*\" >>"+log+"\n")
		// 가짜 git: 기본 origin/main, 완료 sha는 클론에 있되 기본 가지에 없음, 병합기 참조 없음
		wr("git", "#!/bin/sh\ncase \" $* \" in\n*\" symbolic-ref \"*) echo origin/main;;\n*\" merge-base \"*) exit 1;;\n"+
			"*\" ls-remote \"*refs/merge-queue/*) exit 2;;\n*\" config \"*) exit 1;;\nesac\nexit 0\n")
		t.Setenv("PATH", DATA+":"+os.Getenv("PATH"))
		row := Row{n, "app", "b", "-", "m", "up", "m", "m/" + n, "-", "t", "-", "-", "normal", "-", "auto", "-", "r1"}
		if end {
			row = rowEndSet(row, rowEndV{endLanded, time.Now().Unix(), "e4e507b4(바깥 길)"})
		}
		wr("queue.tsv", row.Line()+"\n")
		wr("try.tsv", n+"\tr1\tm\t-\t-\tm/"+n+"\t"+n+"@1700000000000\n")
		EV = []string{auTEv(time.Now().Add(-ago).UTC().Format("2006-01-02T15:04:05Z"), "m/"+n, n, "완료", sha, "끝", n+"@1700000000000")}
		stallTick()
		b, _ := os.ReadFile(log)
		return string(b)
	}
	key := "--key hf:w20:stall:" + sha + "\n"
	for _, c := range []struct {
		name string
		ago  time.Duration
		end  bool
		msg  string // 빈 값 = 알리지도 적지도 않음
	}{
		{name: "문턱 전", ago: 50 * time.Minute},
		{name: "문턱 넘음 — 옛 열쇠", ago: 2 * time.Hour, msg: "report 막힘 - w20 완료 뒤 멈춤 — 120분째 감사·착지 없음 (m/w20, 완료 e4e507b4) --name w20 "},
		{name: "12일 — 단계 글 없이 같은 열쇠", ago: 12 * 24 * time.Hour, msg: "report 막힘 - w20 완료 뒤 멈춤 — 17280분째 감사·착지 없음 (m/w20, 완료 e4e507b4) --name w20 "},
		{name: "끝 칸이 적힌 줄", ago: 12 * 24 * time.Hour, end: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := setup(t, c.ago, c.end)
			rec := readRows(stallFile())
			if c.msg == "" {
				if out != "" || len(rec) != 0 {
					t.Fatalf("알림 %q 기록 %q", out, rec)
				}
				return
			}
			if !strings.HasPrefix(out, c.msg) || !strings.HasSuffix(out, key) || strings.Count(out, "\n") != 1 {
				t.Fatalf("알림 꼴: %q", out)
			}
			want := time.Now().Add(-c.ago).Unix() + 3600
			if len(rec) != 1 || rec[0].F(slLane) != n || rec[0].F(slSHA) != sha || int64(num(rec[0].F(slAt))) < want-3 || int64(num(rec[0].F(slAt))) > want+1 {
				t.Fatalf("기록 %q, 알림 시각 바람 %d", rec, want)
			}
		})
	}
}

// 올린 단계는 advise 길(opsstate stallItem — 「막힘 받고도 안 풀림」과 같은 문턱·같은 보내기): 첫 알림 뒤 30분 없음, 91분 2단계 주인에게
// (--to), 241분 3단계 주인 + 프로젝트 대표(--to 없이 13칸 저장소 — watch가 alert_coord@<프로젝트>로). 같은 단계는 되풀이 없음
func TestStallAdviseUp(t *testing.T) {
	ageFx(t)
	git := t.TempDir()
	if out, err := exec.Command("sh", "-c", "git init -q '"+git+"' && git -C '"+git+"' remote add origin git@github.com:Some/App.git").CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	confLines = append([]string{"repo app m " + git}, confLines...)
	now := time.Now()
	akWrite(t, "stall.tsv", "lane-a\t"+strings.Repeat("a", 40)+"\t"+itoa(now.Add(-30*time.Minute).Unix())+"\n")
	stall := func() []string {
		var o []string
		for _, l := range reports(t) {
			if strings.Contains(l, "완료 뒤 멈춤(감사·착지 없음)이 안 풀림: lane-a") {
				o = append(o, l)
			}
		}
		return o
	}
	adviseTick(now)
	if r := stall(); len(r) != 0 {
		t.Fatalf("첫 알림 뒤 30분에 사건: %q", r)
	}
	adviseTick(now.Add(61 * time.Minute))
	r := stall()
	if len(r) != 1 || !strings.Contains(r[0], "--to m/t1") || !strings.Contains(r[0], "2단계") || !has(akKeys(t), "done-stall@2:lane-a") {
		t.Fatalf("91분 2단계(주인): %q 열쇠 %q", r, akKeys(t))
	}
	adviseTick(now.Add(80 * time.Minute))
	if r := stall(); len(r) != 1 {
		t.Fatalf("2단계 되풀이: %q", r)
	}
	adviseTick(now.Add(211 * time.Minute))
	r = stall()
	if len(r) != 3 || !strings.Contains(r[1], "--to m/t1") || !strings.Contains(r[1], "3단계") ||
		strings.Contains(r[2], "--to") || !strings.Contains(r[2], "repo=github.com/some/app") {
		t.Fatalf("241분 3단계(주인 + 대표): %q", r)
	}
	for _, l := range r {
		t.Logf("사건: %s", l)
	}
}
