package main

// 결함 장부 — 고침 레인 착지 잇기(fix_lane): 장부가 스스로 낸 요청의 이름(나누기가 ht-dfx-<열쇠 6자>-<n>으로 채움)으로만 잇는다
// (감사 atpftgr M-1 → 지휘 결정, 감사 atpfv2t M-1). defects_test.go가 600줄을 넘어 나눴다

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// dispatchFix: 나누기(②)가 고침 레인 이름을 다는 자리를 손으로 — 서명 sig 줄을 「레인」으로, 이름 ht-dfx-<열쇠 6자>-1
func dispatchFix(t *testing.T, db, sig string) string {
	t.Helper()
	r := askJSON(t, "SELECT k FROM defects WHERE sig = '"+sig+"'")
	if len(r) != 1 {
		t.Fatalf("%s 한 줄이어야: %v", sig, r)
	}
	name := "ht-dfx-" + r[0]["k"].(string)[:6] + "-1"
	if _, err := sqlRun(nil, db, []string{"UPDATE defects SET status='레인', fix_lane='" + name + "' WHERE sig='" + sig + "';"}, nil); err != nil {
		t.Fatal(err)
	}
	return name
}

// 장부 시작 앞에 같은 이름 요청 레인이 착지했어도(감사 atpftgr M-1 재현) 새 요청은 옛 착지로 닫히지 않는다 — 자가 점검 요청 이름으로는 착지를
// 잇지 않고, 나누기가 단 새 고침 이름은 그 옛 이름과 다르다. 새 고침 이름이 착지해야 착지
func TestDefectOldSameNameLandingNotClosed(t *testing.T) {
	db := setup(t)
	writeFile(t, os.Getenv("HERDR_TOOLS_CONFIG")+"/config", "history.db "+db+"\nselfcheck.host loop\n")
	root, bin := t.TempDir(), t.TempDir()
	writeFile(t, bin+"/hc", fakeHC)
	if err := os.Chmod(bin+"/hc", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_HC_ROOT", root)
	now := time.Now()
	old := now.Add(-10 * 24 * time.Hour).UTC().Format(time.RFC3339)
	req := root + "/loop/.local/state/ht-selfcheck/req.tsv"
	writeFile(t, req, "ht-0c0c0c-hc-fill\t0c0c0c\th1\t"+old+"\t끝\t"+old+"\n")
	ev := func(at, lane, sha string) string {
		return "수집: 1/1대\nctl\t" + fEv + "\t" + at + "\tctl\tt9\t" + lane + "\t착지\t" + sha + "\t착지\t-\t-\t-\t-\t-\n"
	}
	if _, e, rc := call(t, ev(old, "ht-0c0c0c-hc-fill", shaA), "ingest"); rc != 0 {
		t.Fatal(e)
	}
	defectCall(t, "scan") // 장부 시작 — 옛 요청 줄은 안 들어간다
	soon := now.Add(time.Hour).UTC().Format(time.RFC3339)
	writeFile(t, req, "ht-0c0c0c-hc-fill\t0c0c0c\th1\t"+old+"\t끝\t"+old+"\nht-0c0c0c-hc-fill\t0c0c0c\th2\t"+soon+"\t보냄\t-\n")
	st := func() string {
		r := askJSON(t, "SELECT status, hits, fix_sha FROM defects WHERE sig = '0c0c0c'")
		if len(r) != 1 {
			t.Fatalf("한 줄이어야: %v", r)
		}
		return fmt.Sprintf("%s %v %s", r[0]["status"], r[0]["hits"], r[0]["fix_sha"])
	}
	for i := 1; i <= 2; i++ {
		defectCall(t, "scan")
		if g := st(); g != "요청함 1 " {
			t.Fatalf("scan %d: 옛 같은 이름 착지로 착지·닫힘이 되면 안 된다: %q", i, g)
		}
	}
	if o, _, _ := call(t, "", "who", shaA[:12]); strings.Contains(o, "닫은 결함") {
		t.Errorf("옛 착지가 새 결함을 닫은 것처럼 보임: %q", o)
	}
	fix := dispatchFix(t, db, "0c0c0c")
	defectCall(t, "scan")
	if g := st(); g != "레인 1 " {
		t.Fatalf("새 고침 이름이 착지하기 전엔 레인: %q", g)
	}
	if _, e, rc := call(t, ev(now.Add(2*time.Hour).UTC().Format(time.RFC3339), fix, shaB), "ingest"); rc != 0 {
		t.Fatal(e)
	}
	defectCall(t, "scan")
	if g := st(); g != "착지 1 "+shaB {
		t.Fatalf("새 고침 이름 착지 = 착지: %q", g)
	}
}

// 같은 결함의 두 번째 고침 요청(-2)에 앞 고침의 fix_sha·fix_at이 남아 있어도(dispatch는 fix_lane·상태만 바꾼다) 착지 값은 fix_lane에서
// 늘 다시 구한다 — 새 이름이 착지하기 전엔 「레인」, 착지하면 새 sha로 「착지」(감사 atpfv2t M-1)
func TestDefectSecondFixRequest(t *testing.T) {
	db := setup(t)
	t0 := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	land := func(at time.Time, lane, sha string) {
		t.Helper()
		in := "수집: 1/1대\nctl\t" + fEv + "\t" + at.Format(time.RFC3339) + "\tctl\tt9\t" + lane + "\t착지\t" + sha + "\t착지\t-\t-\t-\t-\t-\n"
		if _, e, rc := call(t, in, "ingest"); rc != 0 {
			t.Fatal(e)
		}
	}
	set := func(lane string) {
		t.Helper()
		if _, err := sqlRun(nil, db, []string{"UPDATE defects SET status='레인', fix_lane='" + lane + "' WHERE sig='re';"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	st := func() string {
		r := askJSON(t, "SELECT status, fix_lane, fix_sha FROM defects WHERE sig = 're'")
		return r[0]["status"].(string) + " " + r[0]["fix_lane"].(string) + " " + r[0]["fix_sha"].(string)
	}
	if err := storeDefects(db, []sighting{sight("audit", "re", "o1", t0.Unix())}, t0.Unix()); err != nil {
		t.Fatal(err)
	}
	set("ht-dfx-aaaaaa-1")
	land(t0.Add(time.Hour), "ht-dfx-aaaaaa-1", shaA)
	if err := storeDefects(db, []sighting{sight("audit", "re", "o2", t0.Add(2*time.Hour).Unix())}, t0.Add(2*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if g := st(); g != "구조 필요 ht-dfx-aaaaaa-1 "+shaA {
		t.Fatalf("첫 고침 착지 뒤 다시 봄: %q", g)
	}
	set("ht-dfx-aaaaaa-2") // 사람이 다시 내기 — fix_sha·fix_at은 앞 고침 값 그대로
	if err := storeDefects(db, nil, t0.Add(150*time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	if g := st(); g != "레인 ht-dfx-aaaaaa-2 " {
		t.Fatalf("새 이름 착지 전엔 레인(옛 sha 없음): %q", g)
	}
	land(t0.Add(3*time.Hour), "ht-dfx-aaaaaa-2", shaB)
	if err := storeDefects(db, nil, t0.Add(4*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if g := st(); g != "착지 ht-dfx-aaaaaa-2 "+shaB {
		t.Fatalf("새 이름 착지 = 착지 새 sha: %q", g)
	}
}
