package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestStuckLiveDisplayAndRejectCleanup(t *testing.T) {
	t.Run("stuckLiveNote_filters_status", func(t *testing.T) {
		r := Row{"l1", "p", "b", "-", "-", "wait", "-", "-", "m1=m1/t1,m2=m2/t2", "2026-12-05T03:00", "-", "t9", "normal", "-", "-", "-", "r1"}
		live := func(a, n string) string {
			switch a {
			case "m1/t1":
				return "working"
			case "m2/t2":
				return "-"
			default:
				return ""
			}
		}
		got := stuckLiveNote(r, live)
		if got != "남김 살아남 m1/t1(working) — 지휘가 정리" {
			t.Fatalf("stuckLiveNote() = %q", got)
		}
		if s := stuckLiveNote(r, func(string, string) string { return "?연결 안 됨" }); s != "" {
			t.Fatalf("unknown live must not claim alive: %q", s)
		}
		if s := stuckLiveNote(r.Set(qState, "up"), live); s != "" {
			t.Fatalf("non-wait row must return empty: %q", s)
		}
	})

	t.Run("stViews_prefers_live_stuck_over_stale_reject", func(t *testing.T) {
		x := rejSetup(t)
		now := time.Now()
		old := itoa(now.Add(-2 * time.Hour).Unix())
		row := Row{"l1", "p", x.d + "/brief.md", "-", "-", "wait", "-", "-", "far=far/t1", now.Add(-3 * time.Hour).Format("2006-01-02T15:04"), "-", "t9", "normal", "-", "-", "-", "r1"}
		rejW(t, Q, strings.Join(row, "\t")+"\n")
		rejW(t, DATA+"/reject.tsv", strings.Join([]string{"r1", "l1", "reject", old, old, "hf:l1:reject:r1:" + old, "here", "이미 돎 (@here)", "aaaa1111"}, "\t")+"\n")

		aliveSrc := stSrc{Terms: []lsTerm{{Addr: "far/t1", Status: "done", Name: "l1"}}, TermsOK: true, Conn: []string{"far"}, ConnKnown: true}
		vAlive := stViews([]Row{row}, aliveSrc, now)
		if len(vAlive) != 1 || !strings.Contains(vAlive[0].Stage, "남김 살아남 far/t1(done)") {
			t.Fatalf("alive stuck stage = %+v", vAlive)
		}

		nullSrc := stSrc{Terms: []lsTerm{{Addr: "far/t1", Status: "-", Name: "l1"}}, TermsOK: true, Conn: []string{"far"}, ConnKnown: true}
		vNull := stViews([]Row{row}, nullSrc, now)
		if len(vNull) != 1 || !strings.Contains(vNull[0].Stage, "띄우기 거절 — 이미 돎") {
			t.Fatalf("null stuck stage = %+v", vNull)
		}
	})

	t.Run("dupr_waitRow_still_clears_released_lease_reject", func(t *testing.T) {
		x := rejSetup(t)
		old := itoa(time.Now().Add(-time.Hour).Unix())
		row := Row{"l1", "p", x.d + "/brief.md", "-", "-", "wait", "-", "-", "far=far/t1", "2026-12-05T03:00", "-", "t9", "normal", "-", "-", "-", "r1"}
		rejW(t, Q, strings.Join(row, "\t")+"\n")
		rejW(t, DATA+"/reject.tsv", strings.Join([]string{"r1", "l1", "reject", old, old, "hf:l1:reject:r1:" + old, "here", "이미 돎 (@here)", "aaaa1111"}, "\t")+"\n")
		rejW(t, x.d+"/lease", "-\n") // 임대가 이미 풀림
		rejW(t, x.d+"/hc", "#!/bin/sh\nif [ \"$1\" = get ]; then printf '{\"address\":\"far/t1\",\"name\":\"l1\",\"state\":\"live\",\"status\":{\"state\":\"done\"}}\\n'; exit 0; fi\nexit 0\n")
		if err := os.Chmod(x.d+"/hc", 0o755); err != nil {
			t.Fatal(err)
		}

		origTerms, origConn, origDry := TERMS, CONN, dry
		t.Cleanup(func() { TERMS, CONN, dry = origTerms, origConn, origDry })
		TERMS = []Term{{Addr: "far/t1", Name: "l1", M: "far", Status: "done"}}
		CONN = []string{"far"}
		dry = false

		out := captured(t, func() { waitRow(row) })
		if !strings.Contains(out, "중복 위험 l1 far/t1") {
			t.Fatalf("expected dupr path, got %q", out)
		}
		if w := rejWhy("l1", "r1"); w != "" {
			t.Fatalf("expected released-lease reject cleared under dupr, still got %q", w)
		}
	})

	t.Run("rmCmd_prunes_reject_entry", func(t *testing.T) {
		x := rejSetup(t)
		old := itoa(time.Now().Add(-time.Hour).Unix())
		row := Row{"l1", "p", x.d + "/brief.md", "-", "-", "wait", "-", "-", "far=far/t1", "2026-12-05T03:00", "-", "t9", "normal", "-", "-", "-", "r1"}
		rejW(t, Q, strings.Join(row, "\t")+"\n")
		rejW(t, DATA+"/reject.tsv", strings.Join([]string{"r1", "l1", "reject", old, old, "hf:l1:reject:r1:" + old, "here", "이미 돎 (@here)", "aaaa1111"}, "\t")+"\n")

		captured(t, func() { rmCmd([]string{"l1"}) })
		if b, err := os.ReadFile(DATA + "/reject.tsv"); err != nil {
			t.Fatal(err)
		} else if strings.Contains(string(b), "r1") {
			t.Fatalf("expected rmCmd to prune r1 from reject.tsv, got %q", string(b))
		}
	})
}

// ht-stuck-adopt: 상태 안 잡힘 남김(qStuck)이 하나뿐이고 그것이 이 레인의 유일한 hc-lane 실행으로 살아났으면 「중복 위험」으로 wait에
// 가두지 않고 떠 있음(up)으로 채택한다(engine-v2 — mini-m6-2/t879가 신뢰 창을 지나 살아났는데 줄이 영영 대기였다). 둘 이상·모름이 섞임·
// 같은 이름 다른 레인 터미널·끊긴 기계의 같은 이름·선행 가드에 걸림은 그대로 중복 위험
type stAdopt struct {
	*rejT
	row Row
}

// stAdoptSetup <남김> <살아 있는 주소들>: 대기 줄 l1(줄 ID r1) + 「이미 돎」 거절(알림 끝남) + 다른 기계 시도로 덮인 try.tsv + 연속 실패
// 백오프 기록 + 자동 감사 켜짐. 가짜 hc는 live 주소들에 status 있는 get을 답한다
func stAdoptSetup(t *testing.T, st string, live ...string) *stAdopt {
	x := rejSetup(t)
	confLines = append(confLines, "machine m1 5 -", "machine m2 5 -", "repo p m1 /m1/r", "repo p m2 /m2/r", "repo p mini /mini/r")
	old := itoa(time.Now().Add(-time.Hour).Unix())
	row := Row{"l1", "p", x.d + "/brief.md", "-", "-", "wait", "-", "-", st, "2026-12-05T03:00", "-", "t9", "normal", "-", "-", "-", "r1"}
	rejW(t, Q, strings.Join(row, "\t")+"\n")
	rejW(t, DATA+"/reject.tsv", strings.Join([]string{"r1", "l1", "reject", old, old, "hf:l1:reject:r1:" + old, "mini", "이미 돎 (@mini)", "-"}, "\t")+"\n")
	rejW(t, DATA+"/try.tsv", strings.Join([]string{"l1", "r1", "mini", "-", "auto", "?", "-"}, "\t")+"\n") // 다음 기계 시도가 덮었다
	rejW(t, lfPath(), strings.Join([]string{"l1", "1", old, old, "이미 돎", "r1", old, "-"}, "\t")+"\n")
	fake := "#!/bin/sh\nif [ \"$1\" = get ]; then\n  case \" " + strings.Join(live, " ") + " \" in *\" $2 \"*)\n" +
		"    printf '{\"address\":\"%s\",\"name\":\"l1\",\"created_ms\":1700000000000,\"state\":\"live\",\"cwd\":\"/w\",\"status\":{\"state\":\"working\"}}\\n' \"$2\"; exit 0 ;;\n  esac\n" +
		"  echo '{\"error\":{\"kind\":\"not_found\"}}' >&2; exit 3\nfi\nexit 0\n"
	rejW(t, x.d+"/hc", fake)
	if err := os.Chmod(x.d+"/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	oT, oC, oL, oS, oA, oAT, oE, oEB, oU, oD := TERMS, CONN, LANEADDR, SEENOFF, AUD, AT, EV, EVBAD, UPNOW, dry
	t.Cleanup(func() {
		TERMS, CONN, LANEADDR, SEENOFF, AUD, AT, EV, EVBAD, UPNOW, dry = oT, oC, oL, oS, oA, oAT, oE, oEB, oU, oD
	})
	TERMS = []Term{{M: "far", Addr: "far/t1", Name: "l1", Status: "working", Cwd: "/far/r.wt/l1"}}
	CONN, LANEADDR, SEENOFF, AUD, AT, EV, EVBAD, UPNOW = []string{"far", "mini"}, []string{"far/t1"}, nil, "aud", DATA+"/audit.tsv", nil, false, ""
	return &stAdopt{x, row}
}

func (s *stAdopt) run(t *testing.T) string { return captured(t, func() { waitRow(qrow("l1")) }) }

// kept: 채택 안 함 — 줄은 그대로 대기·남김도 그대로, 「중복 위험」
func (s *stAdopt) kept(t *testing.T, out string) {
	t.Helper()
	q := qrow("l1")
	if !strings.Contains(out, "중복 위험") || strings.Contains(out, "남김 채택") {
		t.Fatalf("중복 위험이어야 함: %q", out)
	}
	if q.F(qState) != "wait" || q.F(qAddr) != "-" || q.F(qStuck) != s.row.F(qStuck) {
		t.Fatalf("줄이 바뀌면 안 됨: %v", q)
	}
}

func TestStuckSoleAdopt(t *testing.T) {
	t.Run("sole_live_lane_adopted_up", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		out := s.run(t)
		q := qrow("l1")
		if q.F(qState) != "up" || q.F(qMach) != "far" || q.F(qAddr) != "far/t1" || q.F(qStuck) != "-" || q.F(qAudit) != "auto" {
			t.Fatalf("up 승격이어야 함: %v\n%s", q, out)
		}
		if strings.Contains(out, "중복 위험") || !strings.Contains(out, "남김 채택 l1: far/t1") {
			t.Fatalf("로그: %q", out)
		}
		if strings.Contains(s.read("reject.tsv"), "r1") {
			t.Fatalf("거절 기록이 남음: %q", s.read("reject.tsv"))
		}
		if lfRow("l1", "r1") != nil {
			t.Fatalf("연속 실패 기록이 남음")
		}
		if rp := s.read("reports"); !strings.Contains(rp, ":reject:r1:") || !strings.Contains(rp, ":up") || !strings.Contains(rp, "far/t1") {
			t.Fatalf("풀림(:up) 알림이 없음: %q", rp)
		}
		if !inlist("l1", UPNOW) {
			t.Fatalf("UPNOW에 없음: %q", UPNOW)
		}
		if tg, ok := tryget("l1", "r1", "far"); !ok || !strings.HasSuffix(tg, "\tauto") {
			t.Fatalf("시도 기록: %q %v", tg, ok)
		}
	})
	t.Run("no_audit_kept", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, Q, strings.Join(s.row.Set(qAudit, "no-audit"), "\t")+"\n")
		s.run(t)
		if q := qrow("l1"); q.F(qState) != "up" || q.F(qAudit) != "no-audit" {
			t.Fatalf("no-audit 그대로 up이어야 함: %v", q)
		}
	})
	t.Run("dry_run_logs_only", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		dry = true
		qb, rb, lb := s.read("queue.tsv"), s.read("reject.tsv"), s.read("try.tsv")
		out := s.run(t)
		if !strings.Contains(out, "남김 채택 l1: far/t1") || strings.Contains(out, "중복 위험") {
			t.Fatalf("로그: %q", out)
		}
		if s.read("queue.tsv") != qb || s.read("reject.tsv") != rb || s.read("try.tsv") != lb || s.read("reports") != "" {
			t.Fatalf("dry-run이 파일을 바꿈")
		}
	})
	t.Run("up_row_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, Q, strings.Join(s.row.Set(qState, "up").Set(qMach, "mini").Set(qAddr, "mini/t3"), "\t")+"\n")
		out := s.run(t)
		if q := qrow("l1"); !strings.Contains(out, "중복 위험") || q.F(qAddr) != "mini/t3" || q.F(qStuck) != "far=far/t1" {
			t.Fatalf("up 줄은 그대로 중복 위험: %v %q", q, out)
		}
	})
	t.Run("unknown_machine_mixed_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "off=off/t2,far=far/t1", "far/t1")
		s.kept(t, s.run(t))
	})
	t.Run("two_live_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "m1=m1/t1,m2=m2/t2", "m1/t1", "m2/t2")
		CONN = []string{"m1", "m2"}
		TERMS = []Term{{M: "m1", Addr: "m1/t1", Name: "l1", Cwd: "/m1/r.wt/l1"}, {M: "m2", Addr: "m2/t2", Name: "l1", Cwd: "/m2/r.wt/l1"}}
		LANEADDR = []string{"m1/t1", "m2/t2"}
		s.kept(t, s.run(t))
	})
	t.Run("other_same_name_lane_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		TERMS = append(TERMS, Term{M: "mini", Addr: "mini/t3", Name: "l1", Cwd: "/mini/r.wt/l1"})
		LANEADDR = append(LANEADDR, "mini/t3")
		s.kept(t, s.run(t))
	})
	t.Run("seenoff_same_name_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		SEENOFF = []Row{{"gone", "l1", "gone/t4"}}
		s.kept(t, s.run(t))
	})
	t.Run("not_in_project_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		TERMS[0].Cwd = "/elsewhere"
		s.kept(t, s.run(t))
	})
	t.Run("not_lane_label_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		LANEADDR = nil
		s.kept(t, s.run(t))
	})
	t.Run("audit_in_progress_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		a := make([]string, atNF)
		for i := range a {
			a[i] = "-"
		}
		a[atID-1], a[atLane-1], a[atState-1] = "a1", "l1", "opening"
		rejW(t, AT, strings.Join(a, "\t")+"\n")
		s.kept(t, s.run(t))
	})
	t.Run("parked_row_adopted_as_resumed", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, Q, strings.Join(setMode(s.row, mParked), "\t")+"\n")
		out := s.run(t)
		if q := qrow("l1"); q.F(qState) != "up" || rowMode(q) != mResumed {
			t.Fatalf("주차 줄은 이어 띄움(resumed)으로 채택: %v %q", q, out)
		}
	})
	t.Run("parked_row_unknown_events_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, Q, strings.Join(setMode(s.row, mParked), "\t")+"\n")
		EV = []string{"모름 far"}
		s.kept(t, s.run(t))
	})
	t.Run("old_report_not_moved", func(t *testing.T) {
		s := stAdoptSetup(t, "here=here/t1", "here/t1")
		TERMS = []Term{{M: "here", Addr: "here/t1", Name: "l1", Cwd: s.d + "/r.wt/l1"}}
		LANEADDR = []string{"here/t1"}
		rejW(t, Q, strings.Join(s.row.Set(qStuck, "here=here/t1").Set(qReply, "box:/x/l1.md"), "\t")+"\n")
		rp := HOME + "/.local/share/hc-fill/reports"
		if err := os.MkdirAll(rp, 0o755); err != nil {
			t.Fatal(err)
		}
		rejW(t, rp+"/l1.md", "결과: 고침 abc\n")
		out := s.run(t)
		if q := qrow("l1"); q.F(qState) != "up" || q.F(qAddr) != "here/t1" {
			t.Fatalf("up이어야 함: %v %q", q, out)
		}
		if b, err := os.ReadFile(rp + "/l1.md"); err != nil || string(b) != "결과: 고침 abc\n" {
			t.Fatalf("보고 파일이 비켜졌다: %v", err)
		}
	})
}

// ht-stuck-adopt-stack(감사 atpub23-a2suo7 중간 1·낮음 1): 쌓아 띄움·먼저 띄움·반송 남김이 다음 기계 시도로 try.tsv가 덮인 뒤 채택되면
// 14칸을 그 실행의 모드로 되살리고, 쌓아 띄운 실행인데 그 줄의 stack.tsv 기록이 없으면 stackHold 관문 없이 감사·제출되지 않게 채택하지
// 않는다(중복 위험 그대로). 덮인 시도 기록에서 autoAudit가 거짓인 갈래는 감사 칸을 auto로 올리지 않는다
var stP = "4ef95cdc" + strings.Repeat("0", 32) // 선행 제출 커밋 P(40자 — 비밀 꼴 검사에 걸리지 않게 실행 중에 만든다)

// stSetTry: 다음 기계(mini) 시도가 덮은 시도 기록 — 4칸 e
func stSetTry(t *testing.T, e string) {
	rejW(t, DATA+"/try.tsv", strings.Join([]string{"l1", "r1", "mini", e, "-", "-", "-"}, "\t")+"\n")
}

// stSetStack: 그 레인의 쌓음 기록(줄 ID rid)
func stSetStack(t *testing.T, rid string) {
	rejW(t, DATA+"/stack.tsv", strings.Join([]string{"l1", rid, "pred", stP, "1-pred", "up", "2026-12-11T00:00:00Z"}, "\t")+"\n")
}

func TestStuckAdoptMode(t *testing.T) {
	t.Run("stacked_overwritten_try_adopted_stacked", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		stSetTry(t, "stacked")
		stSetStack(t, "r1")
		out := s.run(t)
		q := qrow("l1")
		if q.F(qState) != "up" || rowMode(q) != mStacked {
			t.Fatalf("쌓아 띄운 남김은 stacked로 채택: %v\n%s", q, out)
		}
		if r := stackRec("l1"); r == nil || r.F(skRID) != "r1" || r.F(skP) != stP {
			t.Fatalf("stack.tsv 기록이 유지돼야 함: %v", r)
		}
		if stackRef("l1", "origin/main") != stP {
			t.Fatalf("감사 범위가 P부터여야 함: %q", stackRef("l1", "origin/main"))
		}
	})
	t.Run("stacked_inferred_from_stack_record", func(t *testing.T) { // 덮인 기록이 -(옛 판·쌓지 않고 다시 시도)여도 같은 줄의 쌓음 기록이 있으면
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		stSetTry(t, "-")
		stSetStack(t, "r1")
		out := s.run(t)
		if q := qrow("l1"); q.F(qState) != "up" || rowMode(q) != mStacked {
			t.Fatalf("stacked로 채택: %v\n%s", q, out)
		}
	})
	t.Run("stacked_without_stack_record_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		stSetTry(t, "stacked")
		out := s.run(t)
		s.kept(t, out)
		if !strings.Contains(out, "stack.tsv") {
			t.Fatalf("까닭이 보여야 함: %q", out)
		}
	})
	t.Run("stacked_other_rid_stack_record_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		stSetTry(t, "stacked")
		stSetStack(t, "r0")
		s.kept(t, s.run(t))
	})
	t.Run("stacked_exact_try_without_stack_record_stays_dup", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, DATA+"/try.tsv", strings.Join([]string{"l1", "r1", "far", "stacked", "auto", "far/t1", "-"}, "\t")+"\n")
		s.kept(t, s.run(t))
	})
	t.Run("stacked_row_without_stack_record_stays_dup", func(t *testing.T) { // 줄 14칸이 이미 stacked인데 기록이 없음
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, Q, strings.Join(setMode(s.row, mStacked), "\t")+"\n")
		s.kept(t, s.run(t))
	})
	t.Run("early_overwritten_try_adopted_early", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		stSetTry(t, "early")
		out := s.run(t)
		if q := qrow("l1"); q.F(qState) != "up" || rowMode(q) != mEarly {
			t.Fatalf("먼저 띄운 남김은 early로 채택: %v\n%s", q, out)
		}
	})
	// 반송 줄의 waitGate(bounceHold)는 병합기 큐를 읽는다 — 채택 판정만 보려고 stuckAdopt를 바로 부른다
	bounced := func(t *testing.T, try []string) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, Q, strings.Join(setMode(s.row, mBounced), "\t")+"\n")
		rejW(t, DATA+"/try.tsv", strings.Join(try, "\t")+"\n")
		out := captured(t, func() { stuckAdopt(qrow("l1"), &TERMS[0]) })
		if q := qrow("l1"); q.F(qState) != "up" || q.F(qEarly) != "-" {
			t.Fatalf("반송 남김 채택은 14칸 -: %v\n%s", q, out)
		}
	}
	t.Run("bounced_overwritten_try_cleared", func(t *testing.T) {
		bounced(t, []string{"l1", "r1", "mini", "-", "-", "-", "-"})
	})
	t.Run("bounced_exact_try_cleared", func(t *testing.T) { // 같은 기계 시도 기록의 -(반송 다시 띄움 — launchedMode)도 반송 표식을 푼다
		bounced(t, []string{"l1", "r1", "far", "-", "auto", "far/t1", "-"})
	})
}

func TestStuckAdoptAuditOff(t *testing.T) {
	up := func(t *testing.T) {
		t.Helper()
		if q := qrow("l1"); q.F(qState) != "up" || q.F(qAudit) != "-" {
			t.Fatalf("채택하되 감사 칸은 - 그대로: %v", q)
		}
	}
	t.Run("audit_conf_off", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		AUD = ""
		s.run(t)
		up(t)
	})
	t.Run("inbox_without_audit_line", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, Q, strings.Join(s.row.Set(qReply, "box:/x/l1.md"), "\t")+"\n")
		s.run(t)
		up(t)
	})
	t.Run("inbox_brief_missing", func(t *testing.T) {
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, Q, strings.Join(s.row.Set(qReply, "box:/x/l1.md").Set(qBrief, s.d+"/없음.md"), "\t")+"\n")
		s.run(t)
		up(t)
	})
	t.Run("inbox_with_audit_line_auto", func(t *testing.T) { // 대조: 본문이 「hc-fill 감사」를 요구하면 auto
		s := stAdoptSetup(t, "far=far/t1", "far/t1")
		rejW(t, s.d+"/brief.md", "# 일\nhc-fill 감사\n")
		rejW(t, Q, strings.Join(s.row.Set(qReply, "box:/x/l1.md"), "\t")+"\n")
		s.run(t)
		if q := qrow("l1"); q.F(qState) != "up" || q.F(qAudit) != "auto" {
			t.Fatalf("auto여야 함: %v", q)
		}
	})
}

// 띄우기: 쌓아 띄운 실행의 상태가 안 잡혀 남기면 시도 기록 4칸이 stacked이고 stack.tsv에 그 줄 기록이 남는다 — 다음 기계 시도로
// try.tsv가 덮여도 같은 줄의 모드가 남는다(남김 채택이 14칸·stackHold 관문을 되살릴 근거)
func TestPlaceStuckKeepsStack(t *testing.T) {
	x := rejSetup(t)
	rejW(t, x.d+"/hc-lane", `#!/bin/sh
case "$1" in
report) exit 0 ;;
coord) echo t0; exit 0 ;;
--print-steps) echo steps; exit 0 ;;
lease) echo -; exit 0 ;;
esac
m=here; [ "$1" = --on ] && m=$2
echo "$m" >>"$HC_T/calls"
if [ "$m" = here ]; then echo '{"name":"l1","lane":"here/t5"}'; exit 5; fi
echo "hc-lane: git fetch 실패" >&2; exit 1
`)
	rejW(t, x.d+"/herdr-balance", "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(x.d+"/herdr-balance", 0o755); err != nil {
		t.Fatal(err)
	}
	STACK, STREF = "pred@"+stP, "1-pred"
	t.Cleanup(relaunchClear)
	out := captured(t, x.place)
	if q := qrow("l1"); q.F(qState) != "wait" || q.F(qStuck) != "here=here/t5" {
		t.Fatalf("남김이어야 함: %v\n%s", q, out)
	}
	rows := readRows(DATA + "/try.tsv")
	if len(rows) != 1 || rows[0].F(trEarly) != "stacked" {
		t.Fatalf("시도 기록 4칸이 stacked여야 함(덮인 뒤에도): %v\n%s", rows, out)
	}
	if r := stackRec("l1"); r == nil || r.F(skRID) != "r1" || r.F(skPred) != "pred" || r.F(skP) != stP {
		t.Fatalf("stack.tsv 기록: %v\n%s", r, out)
	}
}
