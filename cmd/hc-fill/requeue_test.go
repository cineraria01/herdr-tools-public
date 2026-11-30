package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"herdr-tools/internal/mergerstate"
)

// ht-requeue-merger-row 지킴: TestRequeue의 가짜 병합기 줄은 설정 예시의 merger 줄과 칸 수가 같아야 한다(선택 칸까지 —
// 예시가 칸을 늘리면 시험도 그 꼴로 바꾸게)
func TestRequeueMergerRowShape(t *testing.T) {
	ex, err := os.ReadFile("../../config.example/hc-fill.tsv")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(string(ex), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || f[0] != "#" || f[1] != "merger" {
			continue
		}
		n = 1
		for _, x := range f[2:] {
			if !strings.HasPrefix(strings.TrimPrefix(x, "["), "<") {
				break
			}
			n++
		}
	}
	src, err := os.ReadFile("requeue_test.go")
	if err != nil {
		t.Fatal(err)
	}
	_, row, _ := strings.Cut(string(src), "mrow := \"")
	row, _, _ = strings.Cut(row, "\"")
	if n < 3 || len(strings.Fields(row)) != n {
		t.Fatalf("설정 예시 merger 줄 칸 %d, 시험 가짜 줄 %q 칸 %d — 같은 꼴로", n, row, len(strings.Fields(row)))
	}
}

// rqEv: 병합기 반송 사건 — rlEv 꼴에 다시 넣기 표시 hint를 반송 참조 뒤·로그 앞에(병합기 fail과 같은 자리, 빈 값이면 표시 없음)
func rqEv(tm, lane, n, why, hint string) string {
	return strings.Replace(rlEv(tm, lane, n, why, "t9"), " 는 그대로), 로그 ", " 는 그대로)"+hint+", 로그 ", 1)
}

// knob-test-leak ⑤: requeue — 제출 탓이 아닌 반송(검증 실패, 도구·환경 탓 — 병합기가 다시 넣기 표시를 붙인 것)은 같은 커밋·같은
// 기록(감사 판정)으로 줄 끝에, 표시 없는 반송(충돌·옛 판)·취소된 판정·이미 든 제출·이미 줄에 있음은 거절, dry-run은 옮기지 않음, 일지에 남김
func TestRequeue(t *testing.T) {
	setData(t)
	git := func(dir string, a ...string) string {
		t.Helper()
		c := exec.Command("git", a...)
		c.Dir = dir
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	o, w := DATA+"/o.git", DATA+"/w"
	git(DATA, "init", "-q", "--bare", "-b", "main", o)
	git(DATA, "init", "-q", "-b", "main", w)
	git(w, "commit", "-q", "--allow-empty", "-m", "base")
	git(w, "remote", "add", "origin", o)
	git(w, "push", "-q", "origin", "main")
	// 제출 하나 = 제출 커밋 + 기록 커밋(부모 = 제출, 첫 줄에 verdict·id)
	submit := func(lane, n, verdict string) (string, string) {
		git(w, "checkout", "-q", "-B", "x-"+lane, "main")
		git(w, "commit", "-q", "--allow-empty", "-m", lane)
		s := git(w, "rev-parse", "HEAD")
		rec := git(w, "commit-tree", s+"^{tree}", "-p", s, "-m", "base=main verdict="+verdict+" patch=- id=box-"+lane)
		git(w, "push", "-q", "origin", s+":refs/merge-failed/"+n, rec+":refs/merge-failed-meta/"+n)
		return s, rec
	}
	sA, recA := submit("la", "1000000001-la", "a1")
	submit("lb", "1000000002-lb", "b1")
	submit("lc", "1000000003-lc", "c1")
	sD, _ := submit("ld", "1000000004-ld", "d1")
	git(w, "push", "-q", "origin", sD+":refs/heads/main") // ld는 이미 기본 가지에
	submit("le", "1000000005-le", "e1")
	git(w, "push", "-q", "origin", sA+":refs/merge-queue/1000000099-le") // le는 이미 줄에
	sF, recF := submit("lf", "1000000006-lf", "f1")                      // 도구·환경 탓: 종료 75 일시 실패 세 번 넘음
	sG, recG := submit("lg", "1000000007-lg", "g1")                      // 도구·환경 탓: 병합 쪽 풀이 에이전트를 못 띄움
	submit("lh", "1000000008-lh", "h1")                                  // 옛 병합기 판의 검증 실패 반송(표시 없음)
	submit("li", "1000000009-li", "i1")                                  // 까닭 글(파일 이름) 속에만 표시 흉내
	// 감사 표: c1은 취소됨(superseded)
	row := make([]string, atNF)
	for i := range row {
		row[i] = "-"
	}
	row[atID-1], row[atState-1] = "c1", "superseded"
	os.WriteFile(AT, []byte(strings.Join(row, "\t")+"\n"), 0o644)
	// 가짜 hc-lane events: 병합기 기계 box의 반송 사건
	// 병합기가 쓰는 꼴: 제출 탓이 아닌 반송이면 반송 참조 뒤·로그 앞에 다시 넣기 표시(cmd/hc-merger result.go requeueHint)
	vf := func(lane string) string {
		return " — 거짓 실패(부하·흔들림)면 " + mergerstate.RequeueMark(lane) + ", 진짜 실패면 고쳐 다시 제출"
	}
	env := func(lane string) string {
		return " — 도구·환경 탓(제출 탓 아님): 그 기계를 고친 뒤 " + mergerstate.RequeueMark(lane) + "(같은 커밋 그대로 줄 끝에)"
	}
	ev := strings.Join([]string{
		rqEv("2026-11-24T06:00:00Z", "la", "1000000001-la", "착지 실패(종료 1, 추측 검증 — v1 에서 맨 앞 혼자 기준 aaaaaaaa 위 시험 실패, 첫 실패 「x」)", vf("la")),
		rqEv("2026-11-24T06:00:01Z", "lb", "1000000002-lb", "착지 실패(종료 3, 충돌 a.go)", ""),
		rqEv("2026-11-24T06:00:02Z", "lc", "1000000003-lc", "착지 실패(종료 1)", vf("lc")),
		rqEv("2026-11-24T06:00:03Z", "ld", "1000000004-ld", "착지 실패(종료 1)", vf("ld")),
		rqEv("2026-11-24T06:00:04Z", "le", "1000000005-le", "착지 실패(종료 1)", vf("le")),
		rqEv("2026-11-24T06:00:05Z", "lf", "1000000006-lf", "착지 실패(종료 75, 일시 실패가 3번 넘음)", env("lf")),
		rqEv("2026-11-24T06:00:06Z", "lg", "1000000007-lg", "착지 실패(종료 3, 충돌 a.go) — 병합 쪽 풀이 못 함: 푸는 에이전트를 못 띄움 — 띄울 명령 종료 1(로그 /l/r.log)", env("lg")),
		rqEv("2026-11-24T06:00:07Z", "lh", "1000000008-lh", "착지 실패(종료 1)", ""),
		rqEv("2026-11-24T06:00:08Z", "li", "1000000009-li", "착지 실패(종료 3, 충돌 x"+env("li")+".go)", ""),
	}, "\n") + "\n"
	os.WriteFile(DATA+"/ev", []byte(ev), 0o644)
	// 부른 인자를 적는다 — 병합기 줄의 클론 경로 칸이 --on 기계로 넘어가면 안 된다(ht-requeue-merger-row)
	os.WriteFile(DATA+"/hc-lane", []byte("#!/bin/sh\necho \"$*\" >> "+DATA+"/args\n[ \"$1\" = events ] && cat "+DATA+"/ev\n"), 0o755)
	t.Setenv("PATH", DATA+":"+os.Getenv("PATH"))
	jf := DATA + "/journal.jsonl"
	t.Setenv("HERDR_TOOLS_JOURNAL", jf)
	mrow := "merger app box /srv/clones/app" // 실제 줄 꼴(TestRequeueMergerRowShape가 설정 예시와 견줌)
	confLines = lines("local here\nrepo app here " + w + "\n" + mrow + "\n")
	LOCAL = "here"
	pcRef = map[string]pcRes{}

	refs := func() string { return git(w, "ls-remote", "origin", "refs/merge-*") }
	before := refs()
	if rc := requeue("la", "거짓 반송", true); rc != 0 || refs() != before {
		t.Fatalf("dry-run: rc %d, 원격이 바뀜:\n%s", rc, refs())
	}
	if rc := requeue("la", "거짓 반송", false); rc != 0 {
		t.Fatalf("검증 실패 반송 다시 넣기 rc %d", rc)
	}
	if a, _ := os.ReadFile(DATA + "/args"); strings.TrimSpace(string(a)) != "events --on box\nevents --on box" {
		t.Fatalf("hc-lane 인자 — 병합기 기계 칸만 --on 에, 바람 「events --on box」 두 번:\n%s", a)
	}
	// 병합기가 이 기계면 --on 없이
	os.Remove(DATA + "/args")
	confLines = lines("local box\nrepo app box " + w + "\n" + mrow + "\n")
	LOCAL = "box"
	if _, ok := rqEvent("app", "1000000001-la"); !ok {
		t.Fatal("병합기가 이 기계일 때 사건을 못 읽음")
	}
	if a, _ := os.ReadFile(DATA + "/args"); strings.TrimSpace(string(a)) != "events" {
		t.Fatalf("병합기가 이 기계면 --on 없이, 받은 인자:\n%s", a)
	}
	confLines = lines("local here\nrepo app here " + w + "\n" + mrow + "\n")
	LOCAL = "here"
	after := refs()
	if strings.Contains(after, "1000000001-la") {
		t.Fatalf("반송 참조가 남았다:\n%s", after)
	}
	var q, qm string
	for _, l := range strings.Split(after, "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && strings.HasPrefix(f[1], "refs/merge-queue/") && strings.HasSuffix(f[1], "-la") {
			q = f[0]
			qm = git(w, "ls-remote", "origin", strings.Replace(f[1], "merge-queue/", "merge-queue-meta/", 1))
		}
	}
	if q != sA || !strings.HasPrefix(qm, recA) {
		t.Fatalf("같은 커밋·같은 기록으로 줄에: q=%s 바람 %s, meta=%q 바람 %s\n%s", q, sA, qm, recA, after)
	}
	// 도구·환경 탓 반송(ht-requeue-env): 같은 커밋·같은 기록으로 줄 끝에
	for _, c := range []struct{ lane, n, s, rec string }{{"lf", "1000000006-lf", sF, recF}, {"lg", "1000000007-lg", sG, recG}} {
		out := dupCapture(t, func() {
			if rc := requeue(c.lane, "병합기 기계에 도구를 깔았다", false); rc != 0 {
				t.Errorf("%s: 도구·환경 탓 반송 다시 넣기 rc %d", c.lane, rc)
			}
		})
		if !strings.Contains(out, "다시 넣음 "+c.lane+": refs/merge-failed/"+c.n+" → refs/merge-queue/") {
			t.Errorf("%s: 출력 %q", c.lane, out)
		}
		var cq, cm string
		for _, l := range strings.Split(refs(), "\n") {
			if f := strings.Fields(l); len(f) == 2 && strings.HasSuffix(f[1], "-"+c.lane) {
				switch {
				case strings.HasPrefix(f[1], "refs/merge-queue/"):
					cq = f[0]
				case strings.HasPrefix(f[1], "refs/merge-queue-meta/"):
					cm = f[0]
				case strings.HasPrefix(f[1], "refs/merge-failed"):
					t.Errorf("%s: 반송 참조가 남았다: %s", c.lane, l)
				}
			}
		}
		if cq != c.s || cm != c.rec {
			t.Errorf("%s: 같은 커밋·같은 기록으로 줄에: q=%s 바람 %s, meta=%s 바람 %s", c.lane, cq, c.s, cm, c.rec)
		}
	}
	for lane, want := range map[string]string{"lb": "다시 넣을 반송이 아니다", "lc": "감사 판정 c1 가 취소됐다", "ld": "이미 기본 가지에",
		"le": "이미 줄에 있다", "lz": "원격에 없다", "lh": "다시 넣을 반송이 아니다", "li": "다시 넣을 반송이 아니다"} {
		out := dupCapture(t, func() {
			if rc := requeue(lane, "x", false); rc != 1 {
				t.Errorf("%s: rc %d, 바람 1(거절)", lane, rc)
			}
		})
		if !strings.Contains(out, want) {
			t.Errorf("%s: %q 에 %q 없음", lane, out, want)
		}
	}
	j, _ := os.ReadFile(jf)
	if !strings.Contains(string(j), `"action":"requeue","target":"la","why":"거짓 반송","result":"됨: refs/merge-failed/1000000001-la → refs/merge-queue/`) ||
		!strings.Contains(string(j), `"target":"lb"`) {
		t.Fatalf("일지:\n%s", j)
	}
}
