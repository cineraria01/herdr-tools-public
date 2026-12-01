package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/events"
)

// ht-bounce-msg-tail(2026-12-01, 문서가 많은 저장소의 쌓인 레인): 쌓인 제출 충돌 반송 글이 충돌 파일 16개를 상한 없이 두 번 넣어 사건 한 줄 상한에서
// 잘렸고, 끝의 refs/merge-failed/<n> 이 빠져 hc-fill 다시 맞춤이 그 반송을 건너뛰었다. 반송 글의 꼬리(반송 참조·다시 넣기·로그)는 까닭이
// 어디서 왔든 늘 남는다(m.fail 한 곳에서 까닭만 줄인다)

// hc-fill 다시 맞춤이 사건 글에서 읽는 꼴 — cmd/hc-fill/reland.go 30·31줄 글자 그대로
var (
	tailRelandRe  = regexp.MustCompile(`^병합기: 착지 실패\(종료 3, 충돌 (.*?)\) — `)
	tailRelandQRe = regexp.MustCompile(`refs/merge-failed/([0-9]+-[a-z0-9_-]+) `)
)

// conflict30: 긴 경로 파일 30개가 기준과 부딪히는 쌓인 제출 — 선행 P(main 위 pred.txt) 위에서 30개를 고치고, main도 같은 30개를 고친다.
// 같은 커밋을 레인마다 다른 큐 이름으로 낸다(반송마다 큐 표식 하나가 옮겨지니)
func (f *fx) conflict30(lanes ...string) (sha, P string, qs, recs []string) {
	f.t.Helper()
	names := make([]string, 30)
	for i := range names {
		names[i] = fmt.Sprintf("docs/아주/긴/경로/구간-%02d/문서-이름이-꽤-긴-설계-기록-%02d.md", i, i)
		os.MkdirAll(f.seed+"/"+names[i][:strings.LastIndex(names[i], "/")], 0o777)
		os.WriteFile(f.seed+"/"+names[i], []byte("base\n"), 0o666)
	}
	f.git(f.seed, "add", "-A")
	f.git(f.seed, "commit", "-qm", "30 files")
	f.git(f.seed, "checkout", "-q", "-B", "l-pred", "main")
	os.WriteFile(f.seed+"/pred.txt", []byte("pred\n"), 0o666)
	f.git(f.seed, "add", "-A")
	f.git(f.seed, "commit", "-qm", "pred")
	P = f.git(f.seed, "rev-parse", "HEAD")
	f.git(f.seed, "checkout", "-q", "-B", "l-stk", P)
	for _, n := range names {
		os.WriteFile(f.seed+"/"+n, []byte("lane\n"), 0o666)
	}
	f.git(f.seed, "commit", "-qam", "lane")
	sha = f.git(f.seed, "rev-parse", "HEAD")
	f.git(f.seed, "checkout", "-q", "main")
	for _, n := range names {
		os.WriteFile(f.seed+"/"+n, []byte("main\n"), 0o666)
	}
	f.git(f.seed, "commit", "-qam", "main moves")
	f.git(f.seed, "push", "-q", "origin", "main")
	et := f.git(f.seed, "hash-object", "-t", "tree", "-w", "/dev/null")
	for i, ln := range lanes {
		meta := f.git(f.seed, "commit-tree", et, "-p", sha, "-m",
			fmt.Sprintf("merge-queue lane=%s id=box-%s orig=%s fork=%s base=main host=box term=- owner=t30x owner_run=1764550000000 job=- created_ms=- priority=보통", ln, ln, sha, P))
		name := fmt.Sprintf("%d-%s", 1796088904+i, ln)
		qs, recs = append(qs, "refs/merge-queue/"+name), append(recs, meta)
		f.git(f.seed, "push", "-q", "origin", sha+":refs/merge-queue/"+name, meta+":refs/merge-queue-meta/"+name, sha+":refs/heads/lane/"+ln)
	}
	f.git(f.clone, "fetch", "-q", "origin", "main", "+refs/merge-queue/*:refs/hc-merger/q/*", "+refs/merge-queue-meta/*:refs/hc-merger/meta/*")
	return
}

// reportedMsg: 가짜 hc-lane이 받은 그 레인 반송(막힘) 사건의 한 줄 글(report <상태> <sha> <글> --name <레인> …)
func (f *fx) reportedMsg(ln string) string {
	f.t.Helper()
	b, _ := os.ReadFile(f.events)
	for _, l := range strings.Split(string(b), "\n") {
		if a := strings.Split(l, "|"); len(a) > 5 && a[0] == "report" && a[1] == "막힘" && a[4] == "--name" && a[5] == ln {
			return a[3]
		}
	}
	f.t.Fatalf("%s 반송 사건이 없다: %s", ln, b)
	return ""
}

// asWritten: hc-lane report가 그 글로 적을 사건 줄(events.Record)에 실제로 남는 한 줄 칸 — 운영 꼴의 다른 칸(지휘 맥 병합기 터미널·
// 발행 실행·키)과 함께
func asWritten(m *M, n, ln, msg string) (string, string) {
	e := events.Event{Time: events.UTC(time.Now()), Machine: m.mme, Term: "w5vkq2", Lane: ln, State: "막힘", SHA: "-", Msg: msg,
		Turn: "1234", To: "t30x", Run: "w5vkq2@1764560000000", Owner: "t30x@1764550000000", Key: "hc-merger-fail:" + n}
	l := e.Record()
	return l, events.Cols(l).Msg
}

func TestBounceTailSurvivesLongWhy(t *testing.T) {
	f := newFx(t)
	t.Setenv("HC_TERMINAL_ID", "w5vkq2")
	lanes := []string{"l-stack", "l-solo", "l-pre", "l-long"}
	sha, P, qs, recs := f.conflict30(lanes...)
	m := f.merger()
	m.B = f.git(f.clone, "rev-parse", "origin/main")
	m.stk = map[string]stackRec{sha: {pred: "l-pred", p: P}}
	whys := []string{
		m.stackConflictWhy(entry{s: sha}),          // 쌓인 제출 충돌(candidate.go)
		"착지 실패(종료 3, 충돌 " + m.conflicts(sha) + ")", // 혼자 충돌(judge.go)
		"착지 실패(종료 3, 충돌 " + m.conflicts(sha) + ") — 미리 훑기(차례 전) — 병합 쪽 풀이 안 함: 손잡이 conflict=reject(설정)", // prescan.go
		"착지 실패(종료 3, 충돌 " + m.conflicts(sha) + ") — 병합 쪽 풀이 못 함: 에이전트 「" + strings.Repeat("양쪽 뜻이 부딪힘 — 문서 둘이 서로 다른 결정을 적음 ", 60) + "」",
	}
	for i, ln := range lanes {
		if !m.fail(qs[i], sha, ln, recs[i], "/l/merger.log", whys[i]) {
			t.Fatalf("%s: 반송을 다음 바퀴로 미뤘다", ln)
		}
		n := strings.TrimPrefix(qs[i], "refs/merge-queue/")
		msg := f.reportedMsg(ln)
		line, got := asWritten(m, n, ln, msg)
		if len(line) > events.MaxLine {
			t.Errorf("%s: 사건 줄 %d바이트(상한 %d)", ln, len(line), events.MaxLine)
		}
		if got != msg {
			t.Errorf("%s: 사건 쓰기가 반송 글을 잘랐다(%d → %d바이트) — 끝: %q", ln, len(msg), len(got), got[max(0, len(got)-80):])
		}
		if q := tailRelandQRe.FindStringSubmatch(got); q == nil || q[1] != n {
			t.Errorf("%s: 사건 글에 반송 참조 refs/merge-failed/%s 없음: %q", ln, n, got)
		}
		if !tailRelandRe.MatchString(got) {
			t.Errorf("%s: 사건 글이 다시 맞춤 머리 꼴이 아니다: %q", ln, got)
		}
		if !strings.HasSuffix(got, ", 로그 /l/merger.log") {
			t.Errorf("%s: 로그 경로가 끝에 없다: %q", ln, got)
		}
	}
	// 쌓인 제출: 충돌 목록은 한 번(conflicts와 같은 상한)이고 다시 맞추기 안내는 남는다
	st := f.reportedMsg("l-stack")
	if c := strings.Count(st, "문서-이름이-꽤-긴-설계-기록-00.md"); c != 1 {
		t.Errorf("쌓인 제출 반송 글의 충돌 목록이 %d번: %q", c, st)
	}
	if !strings.Contains(st, ". 다시 맞추기: git rebase --onto origin/main "+first8(P)+" 로 자기 커밋만 옮겨 풀고 --verdict 없이 다시 낸다 — 원본 ") {
		t.Errorf("쌓인 제출 반송 글에 다시 맞추기 안내가 온전히 없다: %q", st)
	}
	if fs := tailRelandRe.FindStringSubmatch(st)[1]; fs != m.conflicts(sha) {
		t.Errorf("쌓인 제출 충돌 목록이 conflicts 상한과 다르다: %q", fs)
	}
	// 긴 까닭은 줄였다는 표시(「 …」)를 남기고 꼬리 앞에서 끝난다
	if lg := f.reportedMsg("l-long"); !strings.Contains(lg, " … — 원본 "+first8(sha)+", ") {
		t.Errorf("긴 까닭을 줄인 표시가 꼬리 앞에 없다: %q", lg)
	}
}

// 짧은 반송 글은 바뀌지 않는다 — 옛 꼴 글자 그대로
func TestBounceTailShortUnchanged(t *testing.T) {
	f := newFx(t)
	q, sha, rec, _ := f.submit(1000000001, "l-short", "보통")
	f.git(f.clone, "fetch", "-q", "origin", "+refs/merge-queue/*:refs/hc-merger/q/*", "+refs/merge-queue-meta/*:refs/hc-merger/meta/*")
	m := f.merger()
	m.B = f.git(f.clone, "rev-parse", "origin/main")
	if !m.fail(q, sha, "l-short", rec, "/l/merger.log", "착지 실패(종료 3, 충돌 a.go)") {
		t.Fatal("반송을 다음 바퀴로 미뤘다")
	}
	want := "병합기: 착지 실패(종료 3, 충돌 a.go) — 원본 " + first8(sha) + ", 기준 " + first8(m.B) +
		", 제출 ID box-l-short (갈래점 " + first8(m.B) + "), refs/merge-failed/1000000001-l-short 로 옮김(lane/l-short 는 그대로), 로그 /l/merger.log"
	if got := f.reportedMsg("l-short"); got != want {
		t.Fatalf("짧은 반송 글이 바뀌었다:\n got %q\nwant %q", got, want)
	}
}
