package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 한 커밋에 여러 레인이 착지한 묶음 노트·옛 한 레인 노트 바꿔 붙이기·프로젝트 빈 착지(ht-history-notes-shared — 2026-12-03 첫 실물에서
// 「달라서 남김 200 · 저장소 모름 199」)

// oldLane1: 이 꼴을 바꾸기 전 판이 lane-1(c1)에 붙인 노트 글 그대로 — 레인 하나 커밋은 이 바이트와 같아야 이미 올린 노트가 「같아서 건너뜀」이다
const oldLane1 = "Lane: lane-1\nCoord: tc1\nWorked-on: m1 unknown/unknown\nAudit: 2 pass 높음 0 중간 0 낮음 1\nMerged-by: unknown\n" +
	"Verified-on: unknown\nBounced: 0\nPR: unknown\nLanded: 2026-12-01T15:30:00Z"

// landMore: 착지 사건을 더 쌓는다 — 레인마다 커밋 sha로 「착지」(ctl, 2026-12-02T01:30:00Z, 13칸 저장소 rid — 빈 값이면 「-」).
// queued면 대기열 줄(프로젝트 proj·지휘 tc9)도 더하고 상태 표를 다시 쌓는다
func (r *notesRig) landMore(sha, rid string, queued bool, lanes ...string) {
	r.t.Helper()
	r.landAt("2026-12-02T01:30:00Z", sha, rid, queued, lanes...)
}

// landAt: landMore를 착지 시각 at으로
func (r *notesRig) landAt(at, sha, rid string, queued bool, lanes ...string) {
	r.t.Helper()
	if rid == "" {
		rid = "-"
	}
	var logs string
	d := os.Getenv("HOME") + "/.local/share/hc-fill"
	qb, _ := os.ReadFile(d + "/queue.tsv")
	q := string(qb)
	for _, l := range lanes {
		logs += strings.Join([]string{"ctl", fEv, at, "ctl", "t-ctl", l, "착지", sha, "착지 " + l, "-", "-", "-", "-", "-", rid}, "\t") + "\n"
		if queued {
			q += strings.Join([]string{l, "proj", "/b.md", "-", "-", "up", "m1", "t1", "-", "1796000000", "-", "tc9", "normal", "-", "auto", "-", "r-" + l}, "\t") + "\n"
		}
	}
	writeFile(r.t, d+"/queue.tsv", q)
	if o, e, rc := call(r.t, logs, "ingest"); rc != 0 {
		r.t.Fatalf("ingest: %d %s %s", rc, o, e)
	}
	if o, e, rc := call(r.t, "", "ingest", "--state"); rc != 0 {
		r.t.Fatalf("ingest --state: %d %s %s", rc, o, e)
	}
}

// state: 표 notes의 그 키 상태(없으면 빈 값)
func noteState(t *testing.T, full string) string {
	t.Helper()
	rows := askJSON(t, "SELECT state FROM notes WHERE full='"+full+"'")
	if len(rows) == 0 {
		return ""
	}
	return rows[0]["state"].(string)
}

// 같은 sha에 레인 셋(lane-2·lane-3·lane-4)이 착지하면 노트 하나에 셋이 다 있고(레인 이름 차례), 경고 0. 레인 하나 커밋(c1)은 옛 노트와
// 바이트까지 같아 「같아서 건너뜀」이다
func TestNotesSharedCommit(t *testing.T) {
	r := newNotesRig(t)
	r.landMore(r.c2, "", true, "lane-4", "lane-3")
	gitIn(t, r.work, "notes", "--ref=hc-local", "add", "-m", oldLane1, r.c1)
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "붙임 1 ") || !strings.Contains(o, "같아서 건너뜀 1") || !strings.Contains(o, "달라서 남김 0") ||
		!strings.Contains(o, "올림 1") || r.opsWarns() != 0 {
		t.Fatalf("notes: %d warn %d\n%s\n%s", rc, r.opsWarns(), o, e)
	}
	if n := r.note(r.c1); n != oldLane1 {
		t.Fatalf("레인 하나 노트가 옛 꼴과 다르다:\n%s", n)
	}
	n2 := r.note(r.c2)
	if !strings.HasPrefix(n2, "Lane: lane-2\n") || strings.Count(n2, "Lane: ") != 3 || strings.Count(n2, "\n\n") != 0 ||
		!(strings.Index(n2, "Lane: lane-2") < strings.Index(n2, "Lane: lane-3") && strings.Index(n2, "Lane: lane-3") < strings.Index(n2, "Lane: lane-4")) ||
		!strings.Contains(n2, "Lane: lane-3\nCoord: tc9\n") {
		t.Fatalf("묶음 노트:\n%s", n2)
	}
	// interpret-trailers가 스물일곱 줄 모두 꼬리말로 읽는다(빈 줄로 가르면 마지막 덩이만 읽는다)
	c := exec.Command("git", "interpret-trailers", "--parse")
	c.Stdin = strings.NewReader("x\n\n" + n2 + "\n")
	if b, err := c.Output(); err != nil || strings.Count(string(b), "\n") != 27 {
		t.Errorf("꼬리말로 못 읽음: %v\n%s", err, b)
	}
	if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "붙임 0") || !strings.Contains(o, "같아서 건너뜀 0") || !strings.Contains(o, "올림 0") {
		t.Fatalf("둘째 부름:\n%s", o)
	}
}

// 한 커밋의 착지 하나라도 상태 표를 기다리면 그 커밋의 착지가 다 기다린다 — 먼저 착지한 lane-3만 반쪽 노트로 붙이지 않는다
func TestNotesSharedWait(t *testing.T) {
	r := newNotesRig(t)
	r.landAt("2026-12-02T00:50:00Z", r.c2, "", true, "lane-3")
	db, _ := dbPath()
	if _, err := sqlRun(nil, db, []string{"UPDATE queue SET seen=" + strconv.FormatInt(time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC).Unix(), 10) + ";"}, nil); err != nil {
		t.Fatal(err)
	}
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "상태 기다림 2") || !strings.Contains(o, "붙임 1 ") || r.note(r.c2) != "" || !strings.Contains(r.note(r.c1), "Lane: lane-1") {
		t.Fatalf("notes: %d\n%s\n%s\nc2 %q", rc, o, e, r.note(r.c2))
	}
	if _, e, rc := call(t, "", "ingest", "--state"); rc != 0 {
		t.Fatal(e)
	}
	if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "붙임 1 ") || strings.Count(r.note(r.c2), "Lane: ") != 2 {
		t.Fatalf("상태를 쌓은 뒤:\n%s\n%s", o, r.note(r.c2))
	}
}

// 자기가 붙인 노트가 지금 묶음의 부분(Lane: 덩이마다 바이트까지 같음)이면 묶음 노트로 바뀐다 — 원격에 이미 올린 노트도 보통 노트 커밋으로
// 바꿔 올린다. late: 첫 레인 노트를 붙여 올린 뒤 같은 커밋의 다른 레인 착지가 다음 ingest에 들면(감사 atpfr50 M-1 — 손 UPDATE 없이 이 판이
// 만든 상태), 또 하나가 들면 둘 → 셋. legacy: 옛 판이 남긴 differ 줄. 남이 쓴 다른 노트는 그대로 + warn 1(다시 불러도 1)
func TestNotesSharedReplace(t *testing.T) {
	for _, mode := range []string{"late", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			r := newNotesRig(t)
			if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "붙임 2") || !strings.Contains(o, "올림 1") {
				t.Fatalf("첫 부름:\n%s", o)
			}
			one := r.note(r.c2)
			r.landMore(r.c2, "", true, "lane-3")
			if mode == "legacy" {
				db, _ := dbPath()
				if _, err := sqlRun(nil, db, []string{"UPDATE notes SET state='differ' WHERE full='" + r.c2 + "';"}, nil); err != nil {
					t.Fatal(err)
				}
			}
			o, e, rc := call(t, "", "notes")
			if rc != 0 || !strings.Contains(o, "바꿔 붙임 1") || !strings.Contains(o, "달라서 남김 0") || !strings.Contains(o, "올림 1") || r.opsWarns() != 0 {
				t.Fatalf("바꿔 붙이기: %d warn %d\n%s\n%s", rc, r.opsWarns(), o, e)
			}
			if n := r.note(r.c2); !strings.HasPrefix(n, one+"\n") || !strings.Contains(n, "Lane: lane-3") || noteState(t, r.c2) != notePushed {
				t.Fatalf("원격 c2 노트(%s):\n%s", noteState(t, r.c2), n)
			}
			if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "바꿔 붙임 0") || !strings.Contains(o, "같아서 건너뜀 0") || !strings.Contains(o, "올림 0") {
				t.Fatalf("셋째 부름:\n%s", o)
			}
			if mode == "legacy" {
				return
			}
			two := r.note(r.c2)
			r.landMore(r.c2, "", true, "lane-4")
			if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "바꿔 붙임 1") || !strings.Contains(o, "올림 1") || r.opsWarns() != 0 ||
				!strings.HasPrefix(r.note(r.c2), two+"\n") || strings.Count(r.note(r.c2), "Lane: ") != 3 {
				t.Fatalf("둘 → 셋: warn %d\n%s\n%s", r.opsWarns(), o, r.note(r.c2))
			}
		})
	}
	t.Run("other", func(t *testing.T) {
		r := newNotesRig(t)
		r.landMore(r.c2, "", true, "lane-3")
		gitIn(t, r.work, "notes", "--ref=hc-local", "add", "-m", "Lane: someone-else", r.c2)
		o, e, rc := call(t, "", "notes")
		if rc != 0 || !strings.Contains(o, "달라서 남김 1") || !strings.Contains(o, "바꿔 붙임 0") || r.opsWarns() != 1 || r.note(r.c2) != "Lane: someone-else" {
			t.Fatalf("남의 노트: %d warn %d\n%s\n%s\n%s", rc, r.opsWarns(), o, e, r.note(r.c2))
		}
		if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "달라서 남김 0") || r.opsWarns() != 1 || noteState(t, r.c2) != noteDiffer {
			t.Fatalf("둘째 부름(다시 셈·warn): warn %d\n%s", r.opsWarns(), o)
		}
		if o, _, _ := call(t, "", "notes", "--dry-run"); !strings.Contains(o, "다시 볼 것(differ) "+r.c2[:12]) {
			t.Fatalf("dry-run:\n%s", o)
		}
		// 남의 노트가 지워지면 다음 부름이 묶음 노트를 붙인다(differ는 조용히 다시 본다)
		gitIn(t, r.work, "notes", "--ref=hc-local", "remove", r.c2)
		if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "붙임 1 ") || !strings.Contains(r.note(r.c2), "Lane: lane-3") {
			t.Fatalf("지운 뒤:\n%s\n%s", o, r.note(r.c2))
		}
	})
}

// 담은 레인 칸(lanes)이 없는 옛 표: 칸을 더하고, 이미 올린 노트(레인 하나)는 다시 보아 「같아서 건너뜀」 — 경고·바꿔 붙임 없이, 다음 부름 0
func TestNotesLegacyTable(t *testing.T) {
	r := newNotesRig(t)
	if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "붙임 2") {
		t.Fatalf("첫 부름:\n%s", o)
	}
	db, _ := dbPath()
	if _, err := sqlRun(nil, db, []string{"ALTER TABLE notes DROP COLUMN lanes;"}, nil); err != nil {
		t.Fatal(err)
	}
	if o, _, rc := call(t, "", "notes", "--dry-run"); rc != 0 || !strings.Contains(o, r.c1[:12]) {
		t.Fatalf("옛 표 dry-run: %d\n%s", rc, o)
	}
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "같아서 건너뜀 2") || !strings.Contains(o, "붙임 0") || !strings.Contains(o, "바꿔 붙임 0") || r.opsWarns() != 0 {
		t.Fatalf("옛 표: %d warn %d\n%s\n%s", rc, r.opsWarns(), o, e)
	}
	if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "같아서 건너뜀 0") || !strings.Contains(o, "올림 0") {
		t.Fatalf("다음 부름:\n%s", o)
	}
}

// 같은 커밋 = 같은 저장소: 프로젝트를 모르는 레인(대기열 밖·저장소 칸 없음)도 같은 커밋의 다른 레인 프로젝트로 묶음에 든다 — 반쪽만 붙고 norepo로
// 빠지지 않는다
func TestNotesSharedProject(t *testing.T) {
	r := newNotesRig(t)
	r.landMore(r.c2, "", false, "lane-7")
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "저장소 모름 0") || !strings.Contains(o, "붙임 2") || !strings.Contains(r.note(r.c2), "Lane: lane-7") ||
		!strings.Contains(r.note(r.c2), "Lane: lane-2") {
		t.Fatalf("notes: %d\n%s\n%s\n%s", rc, o, e, r.note(r.c2))
	}
}

// project 빈 착지(대기열에 없는 레인)는 사건의 저장소 칸(gitx.RepoID)을 설정 repo 줄 저장소의 origin 식별자와 맞춰 프로젝트를 얻는다.
// 못 얻는 착지는 「저장소 모름」을 처음 한 번만 세고(상태 norepo), 나중에 얻으면 그때 붙인다
func TestNotesProjectFromRepo(t *testing.T) {
	r := newNotesRig(t)
	const rid = "example.invalid/o/proj"
	ghost := "abc" + strings.Repeat("0", 37) // 이 저장소에 없는 커밋(비밀 꼴 검사에 걸리지 않게 실행 중에 만든다)
	r.landMore(r.c0[:8], rid, false, "lane-5")
	r.landMore(ghost, "example.invalid/o/other", false, "lane-6")
	o, e, rc := call(t, "", "notes") // origin이 로컬 경로라 식별자가 없다 — 둘 다 모름
	if rc != 0 || !strings.Contains(o, "저장소 모름 2") || !strings.Contains(o, "붙임 2") {
		t.Fatalf("첫 부름: %d\n%s\n%s", rc, o, e)
	}
	if noteState(t, r.c0[:8]) != "norepo" || noteState(t, ghost) != "norepo" {
		t.Fatalf("norepo 줄: %v", askJSON(t, "SELECT * FROM notes"))
	}
	url := "https://" + rid + ".git"
	gitIn(t, r.work, "config", "url."+r.origin+".insteadOf", url)
	gitIn(t, r.work, "remote", "set-url", "origin", url)
	o, e, rc = call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "저장소 모름 0") || strings.Contains(o, "저장소 모름 —") || !strings.Contains(o, "붙임 1 ") ||
		!strings.Contains(o, "올림 1") || !strings.Contains(r.note(r.c0), "Lane: lane-5") {
		t.Fatalf("둘째 부름: %d\n%s\n%s", rc, o, e)
	}
	if noteState(t, r.c0[:8]) != "" || noteState(t, r.c0) != notePushed || noteState(t, ghost) != "norepo" {
		t.Fatalf("표: %v", askJSON(t, "SELECT * FROM notes"))
	}
	if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "저장소 모름 0") || !strings.Contains(o, "붙임 0") {
		t.Fatalf("셋째 부름:\n%s", o)
	}
}
