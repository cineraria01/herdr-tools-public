package main

// 웹 상황판 2판(2026-11-30 ht-board-fix, docs/ops/web.md): 끝난 레인 나이(last.tsv 9칸)·단계 종류(stStep)·화면 꼴·단위·오늘 착지

import (
	"os"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/rest"
)

// 며칠 전 정리된 레인(지휘 맥 2026-11-30: go-tailscale-heal stage_age_s 184 — last.tsv 시각이 시:분뿐이라 3일 전 06:10이 오늘 06:10으로 읽혔다)은
// 9칸(유닉스 초)으로 재서 끝난 줄 창 밖(hidden). 9칸 없는 옛 줄은 예전처럼 시:분(원인 재현)
func TestStateOldDoneHidden(t *testing.T) {
	stFx(t, `{"machines":[{"name":"w","state":"connected"}]}`)
	now := time.Now()
	old := now.Add(-72*time.Hour - 3*time.Minute) // 시:분은 3분 전과 같다
	add := old.Add(-time.Hour).Format("2006-01-02T15:04")
	row := func(n string) string {
		return strings.Join([]string{n, "app", "b", "-", "-", "up", "w", "w/t9" + n, "-", add, "-", "m/t1", "normal", "-", "-", "-", "r-" + n}, "\t") + "\n"
	}
	ev := func(n, at string) string {
		return n + "\t정리됨\t-\t" + old.Format("15:04") + "\thc-lane clean\t-\tfresh\tr-" + n + at + "\n"
	}
	os.WriteFile(DATA+"/queue.tsv", []byte(row("go-tailscale-heal")+row("legacy")), 0o644)
	os.WriteFile(DATA+"/last.tsv", []byte(ev("go-tailscale-heal", "\t"+itoa(old.Unix()))+ev("legacy", "")), 0o644)
	rowEndRun(t) // 바퀴가 정리됨으로 끝난 줄에 끝 칸(끝 시각 = 9칸, 없으면 그 바퀴 시각)
	s := stateCollect(now)
	age := map[string]int{}
	for _, l := range s.Lanes {
		if l.StageAgeS != nil {
			age[l.Name] = *l.StageAgeS
		}
		if l.Kind != kDone {
			t.Errorf("%s 종류 %q — 끝남이어야", l.Name, l.Kind)
		}
	}
	if a := age["go-tailscale-heal"]; a < 72*3600 {
		t.Fatalf("9칸으로 잰 나이 %d초 — 3일 넘어야", a)
	}
	if a := age["legacy"]; a > 600 {
		t.Fatalf("옛 줄(9칸 없음)은 시:분으로 %d초", a)
	}
	tr := opsstate.Trim(s, 60)
	if tr.Hidden.Lanes != 1 || len(tr.Lanes) != 1 || tr.Lanes[0].Name != "legacy" {
		t.Fatalf("숨김 %d, 남은 줄 %+v", tr.Hidden.Lanes, tr.Lanes)
	}
}

// 감사 atpacy3 중간 1: sysTick만 돈 바퀴(이번 바퀴 부하 조각이 그 기계를 안 읽음)가 대기열 기계의 검증 수(verifies·merge_verifies)를 모름으로
// 덮지 않는다 — 수치만 얹고, 배치 판정이 쓰는 LOADS에는 넣지 않는다
func TestSysTickKeepsVer(t *testing.T) {
	setData(t)
	ol, oc, od, ocf, ols := LOCAL, CONN, dry, confLines, LOADS
	t.Cleanup(func() { LOCAL, CONN, dry, confLines, LOADS = ol, oc, od, ocf, ols })
	LOCAL, dry, CONN = "here", false, nil
	confLines = []string{"local here", "machine here 3 - -", "repo p here /x"}
	LOADS = map[string]mLoad{"here": {L1: 1, Cores: 8, OK: true, Ver: 2, VerOK: true, Gates: 1, GatesOK: true}}
	loadEnd(time.Now()) // 바퀴 1: 부하 조각이 읽음
	LOADS = map[string]mLoad{}
	sysTick() // 바퀴 2: 수치만(이 기계 실제 sh)
	if _, in := LOADS["here"]; in {
		t.Error("sysTick이 배치 판정용 LOADS에 넣음")
	}
	loadEnd(time.Now())
	r := loadRecs()["here"]
	if !r.l.VerOK || r.l.Ver != 2 || !r.l.GatesOK || r.l.Gates != 1 || !r.l.Sys.Got {
		t.Fatalf("바퀴 2 뒤: Ver=%d VerOK=%v Gates=%d GatesOK=%v SysGot=%v", r.l.Ver, r.l.VerOK, r.l.Gates, r.l.GatesOK, r.l.Sys.Got)
	}
}

// 단계 종류는 단계 글과 같은 자리(stStep)에서 — 글의 낱말로 가르지 않는다
func TestStKind(t *testing.T) {
	last := func(st string) Row { return Row{"l", st, "abcd1234", "10:00", "글", "-", "fresh", "r"} }
	for _, c := range []struct {
		in   stIn
		want string
	}{
		{stIn{State: "wait"}, kWait},
		{stIn{State: "wait", Mode: mParked}, kWait},
		{stIn{State: "up", Live: "working"}, kWork},
		{stIn{State: "up", Live: "idle", Rest: rest.Verdict{State: rest.Busy, Sig: "배경 작업 1개 도는 중"}}, kWork},
		{stIn{State: "up", Live: "done", Rest: rest.Verdict{State: rest.Quiet}}, kWork},
		{stIn{State: "up", Live: "done"}, kWork}, // 쉼 모름(바퀴 확인 전 등)
		{stIn{State: "up", Live: "idle", Last: last("완료")}, kAudit},
		{stIn{State: "up", Live: "idle", Aud: "감사 중(1번째)"}, kAudit},
		{stIn{State: "up", Pos: 2}, kMerge},
		{stIn{State: "up", Pos: 0, Last: last("제출")}, kMerge},
		{stIn{State: "up", Last: last("막힘")}, kBlocked},
		{stIn{State: "up", Rev: "꺼져 죽음 — hc-fill revive l"}, kBlocked},
		{stIn{State: "up", Last: last("착지")}, kUnknown}, // 끝 칸 없는 착지 보고는 끝이 아니다(감사 중간 1)
		{stIn{State: "up", End: rowEndV{endLanded, 1795000000, "beef0001"}}, kDone},
		{stIn{State: "up", End: rowEndV{endBounce, 1795000000, "반송됨 → l-2 착지"}}, kDone},
		{stIn{State: "up", End: rowEndV{endCleaned, 1795000000, "-"}, Live: "?끊김"}, kDone}, // 끝 칸이 연결보다 앞선다
		{stIn{State: "up", End: rowEndV{endDead, 1795000000, "-"}}, kBlocked},
		{stIn{State: "up", Bnc: "반송됨(이어 받은 줄 기록 없음)"}, kWait},
		{stIn{State: "up", Live: "?끊김"}, kUnknown},
		{stIn{State: "up"}, kUnknown}, // 터미널 없음 + 끝 칸 없음 = 모름(끝남은 끝 칸만)
	} {
		if k := stKind(c.in); k != c.want {
			t.Errorf("%q: 종류 %q, %q이어야", stStage0(c.in), k, c.want)
		}
	}
}

// 화면 꼴(2판 ht-board-fix → 3판 ht-board-redesign): 끝난 줄은 접고 단추로만 편다 · 결론 줄 「레인 n 진행」은 흐름에서 대기를 뺀 줄(대기는 흐름의
// 접힌 「대기 n줄」) · 단계는 kind로(글 낱말 정규식 없음) · CPU는 봐야 할 것에 안 올림 · 메모리·NAS 2진, SSD 10진 · 오늘 착지는 landed_today ·
// 거르기 단추는 없다(쉬는 기계는 「쉬는 n」 한 줄로 접힘), 정렬은 그 브라우저에 기억
func TestWebPageV2(t *testing.T) {
	for _, want := range []string{
		`const inFlow = (l) => stuck(l.kind) || (l.kind !== "done" && (l.open || !!l.wait));`,
		`const stuck = (k) => k === "blocked" || k === "human";`, // 막힘 둘(지휘 판단·사람 할 일 — ht-stage-who-acts)
		"ended = L.filter((l) => !inFlow(l))", "`끝난 레인 ${ended.length}줄 보기`", `V.ended ? ended.map`,
		`const run = flow.filter((l) => stageOf(l) !== "wait");`, "레인 <b>${run.length - runUnk}</b> 진행", "쉬는 ${rest.length}",
		`const gb = (b) => size(b, 1000), gib = (b) => size(b, 1024);`, "gib(x.mem_free)", "gb(x.disk_free)", "gib(nas.total)",
		"S.landed_today", `put("hb.sort"`, "[hidden] { display: none !important; }", "@media (max-width: 760px)",
	} {
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 %q 없음", want)
		}
	}
	for _, bad := range []string{".test(s)", "/막힘|", `["warn", "CPU`, "x.name + \" CPU", "gb(x.mem_free)", "gb(nas.total)"} {
		if strings.Contains(webPage, bad) {
			t.Errorf("화면에 %q — 남으면 안 됨", bad)
		}
	}
}

// 기계 줄 시간 칸(70px)에는 지금 상태 시간만 — 「· 연 지 8일」이 붙어 옆 CPU 막대를 덮었다(ht-board-age-overlap).
// 연 지는 그 칸 title과 펼친 하는 일 목록(wAge)에. 3판 카드: 하는 일은 둘째 줄 제 칸에서 줄바꿈(옆 칸을 덮지 않음), 가동·막대는 펼친 칸
func TestWebRowAgeNoOverlap(t *testing.T) {
	for _, want := range []string{
		"const wNow = (w, unk) =>", "const wAge = (w, unk) => wNow(w, unk) + wOpened(w);",
		// 줄: 지금 상태만, 연 지는 title · 펼친 목록: 연 지까지
		"`<span class=\"el\" title=\"${esc(wAge(w, \"\"))}\">${esc(wNow(w, \"\"))}</span>`",
		"<span class=\"el\">${esc(wAge(k, \"모름\"))}</span>",
		".mr .doing { grid-row: 2; grid-column: 2 / 4; min-width: 0;", ".mr .el { grid-row: 2; grid-column: 4 / 6;",
		"<li><span class=\"k\">가동</span><span class=\"num\">${dur(x.uptime_s)}</span></li>",
	} {
		if !strings.Contains(webPage, want) {
			t.Errorf("화면에 %q 없음", want)
		}
	}
	for _, bad := range []string{"esc(wAge(w, \"\"))}</span>", "<span class=\"el\">${!off && w ? esc(wAge("} {
		if strings.Contains(webPage, bad) {
			t.Errorf("기계 줄 시간 칸에 연 지가 남음: %q", bad)
		}
	}
	// 줄 시간 칸을 만드는 코드(wNow)에는 「연 지」가 없다
	i := strings.Index(webPage, "const wNow = ")
	if i < 0 {
		t.Fatal("wNow 없음")
	}
	line := webPage[i : i+strings.Index(webPage[i:], "\n")]
	if strings.Contains(line, "연 지") || strings.Contains(line, "opened") {
		t.Errorf("wNow가 연 지를 싣는다: %s", line)
	}
}

// 사람용 줄의 단위: 메모리·NAS 2진(16GiB → 「16GB」, NAS DSM과 같게), SSD 10진
func TestSysNoteUnits(t *testing.T) {
	i := func(v int64) *int64 { return &v }
	at := time.Unix(1700000000, 0)
	m := opsstate.Machine{Name: "w"}
	m.MeasuredAt, m.MemTotal, m.MemFree, m.DiskTotal, m.DiskFree = &at, i(16<<30), i(8<<30), i(245_000_000_000), i(102_000_000_000)
	if s := opsstate.SysNote(m, at); !strings.Contains(s, "메모리 남음 8.0GB/16GB") || !strings.Contains(s, "SSD 남음 102GB/245GB") {
		t.Fatalf("기계 줄: %s", s)
	}
	n := opsstate.NAS{At: &at, Total: i(827276026578), Quota: i(2199023255552)}
	if s := opsstate.NASNote(n); !strings.Contains(s, "사용 770GB / 할당량 2.00TB") {
		t.Fatalf("NAS 줄(지휘 맥 실측 값 → DSM 770GB / 2TB): %s", s)
	}
}

// 오늘 착지: 병합기 일지(끝 시각·「이미 … 에 있음」 정리 뺌)와 레인 스스로 적은 착지, 레인마다 마지막 하나, 이른 차례
func TestLandedOn(t *testing.T) {
	day := time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)
	j := func(lane, end, res, note string) string {
		return strings.Join([]string{"w", "ref", lane, "j", "-", "s", "1", "t0", end, res, "sha", note}, "\t")
	}
	ls := []string{
		j("a", day.Add(-2*time.Hour).UTC().Format(time.RFC3339), "착지", "병합기 착지"),
		j("b", day.Add(-time.Hour).UTC().Format(time.RFC3339), "착지", "병합기 착지, 이미 main 에 있음"),
		j("c", day.Add(-24*time.Hour).UTC().Format(time.RFC3339), "착지", "병합기 착지"), // 어제
		j("d", day.Add(-time.Hour).UTC().Format(time.RFC3339), "추측 기다림", "x"),
		"짧은 줄",
	}
	more := []opsstate.Landed{{Lane: "e", Project: "q", At: day.Add(-3 * time.Hour)}, {Lane: "a", At: day.Add(-30 * time.Minute)}}
	got := opsstate.LandedOn(ls, more, func(l string) string { return map[string]string{"a": "p"}[l] }, day)
	var s []string
	for _, x := range got {
		s = append(s, x.Lane+"/"+x.Project+"/"+x.At.Format("15:04"))
	}
	if strings.Join(s, ",") != "e/q/06:00,a/p/08:30" {
		t.Fatalf("오늘 착지: %v", s)
	}
	if g := opsstate.LandedOn(nil, nil, func(string) string { return "" }, day); g == nil || len(g) != 0 {
		t.Fatalf("없으면 빈 목록(null 아님): %#v", g)
	}
}
