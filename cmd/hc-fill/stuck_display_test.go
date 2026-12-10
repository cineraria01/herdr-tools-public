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
