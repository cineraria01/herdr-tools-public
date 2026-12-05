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
