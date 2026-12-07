package main

// 2026-12-07 전수조사(ht-full-audit-fix) 38~41 실패 시험

import (
	"os"
	"strings"
	"testing"
	"time"
)

// [39] 콜론 없는 오프셋(+0900·-0700, hc-lane 사건 꼴)으로 적힌 착지도 SQLite가 유닉스 초로 읽는다 — 옛 판은 strftime이 NULL이라
// fix_at = 0 → 착지 전에 본 지적 때문에 바로 「구조 필요」였다
func TestDefectFixLandedOffsetNoColon(t *testing.T) {
	db := setup(t)
	t0 := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	if err := storeDefects(db, []sighting{sight("audit", "tz", "o1", t0.Unix())}, t0.Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlRun(nil, db, []string{"UPDATE defects SET status='레인', fix_lane='ht-dfx-tz-1' WHERE sig='tz';"}, nil); err != nil {
		t.Fatal(err)
	}
	at := t0.Add(time.Hour).In(time.FixedZone("KST", 9*3600)).Format("2006-01-02T15:04:05-0700") // 2026-12-02T10:00:00+0900
	in := "수집: 1/1대\nctl\t" + fEv + "\t" + at + "\tctl\tt9\tht-dfx-tz-1\t착지\t" + shaA + "\t착지\t-\t-\t-\t-\t-\n"
	if _, e, rc := call(t, in, "ingest"); rc != 0 {
		t.Fatal(e)
	}
	if err := storeDefects(db, nil, t0.Add(2*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	r := askJSON(t, "SELECT status, fix_at FROM defects WHERE sig='tz'")
	if len(r) != 1 || r[0]["status"] != "착지" || int64(r[0]["fix_at"].(float64)) != t0.Add(time.Hour).Unix() {
		t.Fatalf("+0900 착지: %v (바람 착지·%d)", r, t0.Add(time.Hour).Unix())
	}
	// 감사 스캔 후보(auditCand)도 그 착지를 본다 — 옛 판은 strftime NULL로 빠졌다
	if _, err := sqlRun(nil, db, []string{"INSERT INTO audits(k, src, seen, aid, lane, round, machine) VALUES('a1', 'ctl', 0, 'a1', 'ht-dfx-tz-1', '1', 'ctl');"}, nil); err != nil {
		t.Fatal(err)
	}
	if cs, err := defectRead(db, auditCand); err != nil || len(cs) != 1 || int64(num(cs[0], "at")) != t0.Add(time.Hour).Unix() {
		t.Errorf("감사 후보: %v %v", cs, err)
	}
	// 같은 정규화 식: 콜론 있음·Z·-0700 모두 같은 초
	for _, s := range []string{"2026-12-02T10:00:00+0900", "2026-12-02T10:00:00+09:00", "2026-12-02T01:00:00Z", "2026-12-01T18:00:00-0700"} {
		o, err := sqlRun([]string{"-readonly"}, db, []string{"SELECT CAST(strftime('%s', " + sqlTime("'"+s+"'") + ") AS INTEGER);"}, nil)
		if err != nil || strings.TrimSpace(string(o)) != "1796173200" {
			t.Errorf("%s → %q %v", s, o, err)
		}
	}
}

// [40] 한 묶음에 같은 결함의 옮김이 둘(앞 것은 지금 상태와 안 맞음)이면 맞는 것 하나의 값만 — 옛 판은 조건(EXISTS)은 맞는 줄로 보고 값은
// 첫 줄에서 가져와 「열림」 결함을 엉뚱한 「착지」로 옮겼다
func TestDispatchFlushMatchingRow(t *testing.T) {
	db := setup(t)
	if err := storeDefects(db, []sighting{sight("audit", "mx", "o1", 1796173200)}, 1796173200); err != nil {
		t.Fatal(err)
	}
	k := askJSON(t, "SELECT k FROM defects WHERE sig='mx'")[0]["k"].(string)
	var s stage
	s.move(k, "레인", "착지", "ht-x-1", "")
	s.move(k, "열림", "레인", "", "ht-x-2")
	s.move(k, "구조 필요", "닫힘", "", "ht-x-3")
	if err := (&disp{db: db}).flush(&s); err != nil {
		t.Fatal(err)
	}
	if r := askJSON(t, "SELECT status, fix_lane FROM defects WHERE k='"+k+"'"); r[0]["status"] != "레인" || r[0]["fix_lane"] != "ht-x-2" {
		t.Errorf("옮김: %v (바람 레인·ht-x-2)", r)
	}
}

// [41] 다른 저장소의 두 착지가 커밋 앞 8자만 같으면 노트 묶음을 가른다 — 옛 판은 한 묶음으로 보아 둘째 저장소 착지를 첫 프로젝트로 보냈다
func TestNotesWorkSplitsRepos(t *testing.T) {
	db := setup(t)
	d := os.Getenv("HOME") + "/.local/share/hc-fill"
	var logs, q string
	for _, x := range [][3]string{{"lane-a", "pA", "a"}, {"lane-b", "pB", "b"}} {
		sha := "deadbeef" + strings.Repeat(x[2], 32)
		logs += strings.Join([]string{"ctl", fEv, "2026-12-02T01:30:00Z", "ctl", "t-ctl", x[0], "착지", sha, "착지", "-", "-", "-", "-", "-", "rid-" + x[2]}, "\t") + "\n"
		q += strings.Join([]string{x[0], x[1], "/b.md", "-", "-", "up", "m1", "t1", "-", "1796000000", "-", "tc9", "normal", "-", "auto", "-", "r-" + x[0]}, "\t") + "\n"
	}
	writeFile(t, d+"/queue.tsv", q)
	for _, a := range [][]string{{"ingest"}, {"ingest", "--state"}} {
		if o, e, rc := call(t, logs, a...); rc != 0 {
			t.Fatalf("%v: %d %s %s", a, rc, o, e)
		}
	}
	todo, _, wait, _, err := notesWork(db, "ctl", false, false)
	if err != nil || len(wait) != 0 {
		t.Fatalf("notesWork: %v wait %d", err, len(wait))
	}
	for p, lane := range map[string]string{"pA": "lane-a", "pB": "lane-b"} {
		if rs := todo[p]; len(rs) != 1 || str(rs[0], "lane") != lane {
			t.Errorf("%s 묶음: %v", p, rs)
		}
	}
}

// [41] 백필은 logs가 받는 기록(logTable)을 모두 읽는다 — 옛 판은 runs.tsv·watch.log를 빠뜨려 지난 실행·PR 기록이 안 들어왔다
func TestBackfillCoversLogTable(t *testing.T) {
	have := map[string]bool{}
	for _, f := range bfFiles {
		have[f.label] = true
	}
	for f := range logTable {
		if !have[f] {
			t.Errorf("backfill이 %s를 안 읽는다", f)
		}
	}
}

// [41] 원격 읽기 중 파일이 줄면(넘기기·잘라내기) 전체 실패가 아니라 그때까지 읽은 완전한 줄 — 짧게 온 조각은 다른 판일 수 있어 버린다
func TestRemoteReadShrunk(t *testing.T) {
	setup(t)
	bin, root := t.TempDir(), t.TempDir()
	writeFile(t, bin+"/hc", fakeHC)
	writeFile(t, bin+"/wc", "#!/bin/sh\necho 30\n") // 크기를 본 뒤 줄어든 파일(30바이트였다가 12바이트)
	for _, p := range []string{bin + "/hc", bin + "/wc"} {
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_HC_ROOT", root)
	writeFile(t, root+"/m1/x.log", "l1\nl2\nl3\nl4\n")
	old := chunk
	chunk = 5
	defer func() { chunk = old }()
	b, err := remoteReader{"m1"}.read("x.log")
	if got := strings.Join(completeLines(b), ","); err != nil || got != "l1,l2,l3" {
		t.Errorf("줄어든 파일: %q %v", got, err)
	}
}

// [39] 열쇠가 12바이트보다 짧은(빈 열쇠는 「없음」) 장부 줄도 ls·who 글이 패닉 없이 나온다
func TestDefectShortKeyNoPanic(t *testing.T) {
	db := setup(t)
	if err := storeDefects(db, []sighting{sight("audit", "s", "o1", 1796173200)}, 1796173200); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlRun(nil, db, []string{"UPDATE defects SET k='';"}, nil); err != nil {
		t.Fatal(err)
	}
	if o, e, rc := defectCall(t, "ls"); rc != 0 || !strings.Contains(o, "없음  열림") {
		t.Errorf("ls: %d %q %q", rc, o, e)
	}
	if s := whoText(map[string]any{"defects": []map[string]any{{"k": "", "status": "착지", "title": "t"}}}); !strings.Contains(s, "닫은 결함   없음 착지 — t") {
		t.Errorf("who: %q", s)
	}
}

// [39] 감사 틀의 기계 읽기 목록(```hc-findings, 등급<TAB>파일:줄<TAB>제목)이 있으면 그것을 읽는다 — 사람 글의 절 머리가 틀 밖 꼴이어도
// (판정 요약 굵은 글·「## 판정」 다음 줄·앞 차수 절의 이월 지적). 빈 목록은 지적 없음, 줄 수가 판정과 다르면 못 읽음
func TestParseAuditFindingsBlock(t *testing.T) {
	const fence = "```"
	carried := "# 감사 x (3차)\n\n## 앞 지적 상태 (낮음 2, 그대로)\n- `a/b.go:3` 옛 것\n- `c.ts:9` 또 옛 것\n\n## 판정\n높음 0 · 중간 0 · 낮음 2 (이월)\n\n" +
		fence + "hc-findings\n낮음\ta/b.go:3\t옛 것\n낮음\t-\t또 옛 것\n" + fence + "\n"
	fs, ok := parseAudit(carried)
	var got []string
	for _, f := range fs {
		got = append(got, f.sev+"|"+f.file+"|"+f.title)
	}
	if !ok || strings.Join(got, ",") != "낮음|a/b.go|옛 것,낮음||또 옛 것" {
		t.Errorf("이월 목록: %v %q", ok, got)
	}
	clean := "# 감사 y\n- 판정 요약: **높음 0 · 중간 0 · 낮음 0**\n\n## 1. 앞 차수 지적 2건 반영\n1. **[중간] `x.go:1` — 경합**: **해결 확인**\n\n" + fence + "hc-findings\n" + fence + "\n"
	if fs, ok := parseAudit(clean); !ok || len(fs) != 0 {
		t.Errorf("빈 목록: %v %v", ok, fs)
	}
	if _, ok := parseAudit(strings.Replace(carried, "낮음 2 (이월)", "낮음 3 (이월)", 1)); ok {
		t.Error("목록 줄 수가 판정과 다르면 못 읽음")
	}
	// 목록이 없는 옛 보고서: 「## 판정 요약」 다음 줄의 수도 판정이다
	if fs, ok := parseAudit("# 감사 z\n\n## 판정 요약\n높음 0 · 중간 0 · 낮음 1. 착지 가능.\n\n## 지적\n1. **낮음** · `a/b.go:3` — 끝 줄이 빠진다\n"); !ok || len(fs) != 1 || fs[0].file != "a/b.go" {
		t.Errorf("판정 요약 머리: %v %v", ok, fs)
	}
	if fs, ok := parseAudit("# 감사 w\n- 판정 요약: **높음 0 · 중간 0 · 낮음 0** (지적 없음)\n\n## 확인\n- 됨\n"); !ok || len(fs) != 0 {
		t.Errorf("판정 요약 굵은 글: %v %v", ok, fs)
	}
	// 절 머리 변형(실제 보고서): 대괄호 안 「, 그대로 남음」·「→ 고쳐짐」, 심각도만인 절 「## 낮음」 아래 번호 목록
	fs, ok = parseAudit("판정: 높음 0 · 중간 0 · 낮음 1\n\n## 앞 지적 고침 확인\n### [중간 → 고쳐짐] 띠 — a.go:2\n### [낮음, 그대로 남음] 옛 뜻 — `k.go:64`\n")
	if !ok || len(fs) != 2 || !fs[0].fixed || fs[1].fixed || fs[1].title != "옛 뜻" {
		t.Errorf("대괄호 머리 변형: %v %+v", ok, fs)
	}
	if fs, ok := parseAudit("판정: **높음 0 · 중간 0 · 낮음 2**\n\n## 낮음\n1. **낮음** · `a/b.go:21` · 하나\n2. **낮음** · `c.go:3` · 둘\n"); !ok || len(fs) != 2 || fs[1].file != "c.go" {
		t.Errorf("심각도 절 목록: %v %+v", ok, fs)
	}
}

// [38] ingest --state가 감사·모델을 뒤에 채워 값만 바뀐 자기 노트는 differ가 아니라 바꿔 붙임. 규격 꼴이어도 묶음 밖 레인, 자유 꼴은 남의 노트
func TestNotesOwnStaleNote(t *testing.T) {
	stale := strings.Replace(oldLane1, "Audit: 2 pass 높음 0 중간 0 낮음 1", "Audit: none", 1)
	for _, c := range []struct {
		name, old string
		lanes     []string
		own       bool
	}{
		{"값만 다름", stale, []string{"lane-1"}, true},
		{"묶음의 일부", stale, []string{"lane-1", "lane-2"}, true},
		{"둘 다 자기", stale + "\n" + strings.Replace(stale, "lane-1", "lane-2", 1), []string{"lane-1", "lane-2"}, true},
		{"묶음 밖 레인", strings.Replace(stale, "lane-1", "lane-9", 1), []string{"lane-1"}, false},
		{"한 덩이만 남의 것", stale + "\nLane: lane-2\n사람 메모", []string{"lane-1", "lane-2"}, false},
		{"자유 꼴", "Lane: lane-1\n검토함", []string{"lane-1"}, false},
		{"열쇠 없음", "그냥 메모", []string{"lane-1"}, false},
		{"열쇠 차례 다름", strings.Replace(stale, "Coord: tc1\nWorked-on:", "Worked-on: x\nCoord:", 1), []string{"lane-1"}, false},
	} {
		if got := ownNote(c.old, c.lanes); got != c.own {
			t.Errorf("%s: ownNote %v, 바람 %v", c.name, got, c.own)
		}
	}
	r := newNotesRig(t)
	gitIn(t, r.work, "notes", "--ref=hc-local", "add", "-m", stale, r.c1)
	gitIn(t, r.work, "notes", "--ref=hc-local", "add", "-m", strings.Replace(stale, "lane-1", "lane-9", 1), r.c2)
	o, e, rc := call(t, "", "notes")
	if rc != 0 || !strings.Contains(o, "바꿔 붙임 1") || !strings.Contains(o, "달라서 남김 1") || r.opsWarns() != 1 {
		t.Fatalf("notes: %d warn %d\n%s\n%s", rc, r.opsWarns(), o, e)
	}
	if n := r.note(r.c1); n != oldLane1 {
		t.Errorf("자기 노트가 최신 본문으로 안 바뀜:\n%s", n)
	}
	if n := r.note(r.c2); !strings.HasPrefix(n, "Lane: lane-9\n") {
		t.Errorf("남의 레인 노트를 덮음:\n%s", n)
	}
	// 두 번째 부름: 같아서·이미 differ — 다시 세지 않는다
	if o, _, _ := call(t, "", "notes"); !strings.Contains(o, "바꿔 붙임 0") || !strings.Contains(o, "달라서 남김 0") || r.opsWarns() != 1 {
		t.Errorf("둘째 부름: warn %d\n%s", r.opsWarns(), o)
	}
}
