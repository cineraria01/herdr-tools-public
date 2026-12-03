package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// ops| 뒤가 비거나 공백뿐인 서명에서 strings.Fields(rest+" ")[0] 패닉이 나지 않고 selfcheck로 떨어져야 한다.
func TestScToolOpsEmptyRestNoPanic(t *testing.T) {
	for _, sig := range []string{"ops|", "ops|   ", "ops|\t\n"} {
		if got := scTool(sig, ""); got != "selfcheck" {
			t.Errorf("scTool(%q) = %q (바람 selfcheck)", sig, got)
		}
	}
}

// provenance.sha(40자 또는 직접 착지 8자)와 defects.fix_sha(8자 또는 40자) 길이가 달라도
// hc-history who가 닫은 결함을 빠뜨리지 않고 붙여야 한다.
func TestWhoAttachDefectsShortVsFullSHA(t *testing.T) {
	setup(t)
	fixtureState(t)
	ingestAll(t)
	db, err := dbPath()
	if err != nil {
		t.Fatal(err)
	}
	// 직접 착지(8자 sha) 사건 하나 더 추가
	shortLand := "fedcba98"
	fullLand := shortLand + strings.Repeat("0", 32)
	line := "2026-12-02T01:00:00Z\tm1\tt9\tlane-direct\t착지\t" + shortLand + "\t직접 착지\t1\t-\t-\ttc1\t-\t-\tlane"
	rows, err := readLogs(strings.NewReader("m1\t.local/state/hc-lane/events.tsv\t"+line+"\n"), time.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store(db, rows, time.Now().Unix(), 0); err != nil {
		t.Fatal(err)
	}
	// 결함 1: provenance는 40자(shaA), fix_sha는 8자(decide fixed)
	o1, e1, rc := call(t, "", "defect", "add", "--tool", "hc-fill", "--title", "short-fix-on-full-prov")
	if rc != 0 {
		t.Fatalf("defect add 1: %d %s %s", rc, o1, e1)
	}
	k1 := strings.Fields(o1)[1]
	if o, e, rc := call(t, "", "defect", "decide", k1[:12], "fixed", shaA[:8], "--why", "fixed"); rc != 0 {
		t.Fatalf("decide 1: %d %s %s", rc, o, e)
	}
	// 결함 2: provenance는 8자(shortLand), fix_sha는 40자(fullLand)
	o2, e2, rc := call(t, "", "defect", "add", "--tool", "hc-lane", "--title", "full-fix-on-short-prov")
	if rc != 0 {
		t.Fatalf("defect add 2: %d %s %s", rc, o2, e2)
	}
	k2 := strings.Fields(o2)[1]
	if o, e, rc := call(t, "", "defect", "decide", k2[:12], "fixed", fullLand, "--why", "fixed"); rc != 0 {
		t.Fatalf("decide 2: %d %s %s", rc, o, e)
	}

	for _, tc := range []struct {
		arg, wantTitle string
	}{
		{shaA[:12], "short-fix-on-full-prov"},
		{"lane-direct", "full-fix-on-short-prov"},
	} {
		o, e, rc := call(t, "", "who", "--json", tc.arg)
		if rc != 0 {
			t.Fatalf("who %s: %d %s", tc.arg, rc, e)
		}
		var rs []map[string]any
		if err := json.Unmarshal([]byte(o), &rs); err != nil || len(rs) != 1 {
			t.Fatalf("who %s json: %v %s", tc.arg, err, o)
		}
		ds, _ := rs[0]["defects"].([]any)
		if len(ds) != 1 {
			t.Fatalf("who %s: 결함이 안 붙음(%d개): %s", tc.arg, len(ds), o)
		}
		m, _ := ds[0].(map[string]any)
		if m["title"] != tc.wantTitle {
			t.Errorf("who %s: 제목 %v (바람 %s)", tc.arg, m["title"], tc.wantTitle)
		}
	}
}

// 직접 착지로 provenance.sha가 8자일 때, 고침 레인이 「결과: 고침 <40자 sha>」를 내도
// 요청 전 이미 착지한 커밋으로 판정해 「닫힘」을 돌려줘야 한다.
func TestDispatchVerdictLongShaMatchesShortProvenance(t *testing.T) {
	setup(t)
	db, err := dbPath()
	if err != nil {
		t.Fatal(err)
	}
	shortLand := "abcdef12"
	fullLand := shortLand + strings.Repeat("0", 32)
	line := "2026-12-02T01:00:00Z\tm1\tt9\tlane-prev\t착지\t" + shortLand + "\t직접 착지\t1\t-\t-\ttc1\t-\t-\tlane"
	rows, err := readLogs(strings.NewReader("m1\t.local/state/hc-lane/events.tsv\t"+line+"\n"), time.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store(db, rows, time.Now().Unix(), 0); err != nil {
		t.Fatal(err)
	}
	d := &disp{db: db}
	reqAt := time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC).Unix()
	got, err := d.verdict("결과: 고침 "+fullLand, "ht-dfx-111111-1", reqAt)
	if err != nil {
		t.Fatal(err)
	}
	if got != "닫힘" {
		t.Fatalf("verdict(40자 vs 8자 provenance) = %q (바람 닫힘)", got)
	}
}
