//go:build !windows

package main

// ht-merger-record-one(2026-11-30): 한 기계의 병합기들이 일지 하나를 함께 쓰니 일지 줄 13칸에 그 병합기의 기록 폴더를 적고, hc-merger
// --state가 내보낼 때 그 병합기 줄만으로 일지 요약(hist)을 붙인다 — hc-fill state·status·hc-lane merger --why가 병합기가 어느 기계든 이
// 한 길로 읽는다. 고치기 전 코드에는 13칸·hist가 없어 실패한다.

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/mergerstate"
)

// 일지 줄 13칸 = 그 병합기의 기록 폴더
func TestJlineCloneCol(t *testing.T) {
	o := gEvdir
	gEvdir = t.TempDir()
	t.Cleanup(func() { gEvdir = o })
	m := &M{mj: "/x/clone/.git/hc-merger"}
	if !m.jline(meta{id: "i1"}, "1795000000-a", "a", "착지", "c1", "병합기 착지", 1795000010, 1795000060, "1") {
		t.Fatal("일지를 못 씀")
	}
	b, _ := os.ReadFile(gEvdir + "/merger-journal.tsv")
	c := strings.Split(strings.TrimSuffix(string(b), "\n"), "\t")
	if len(c) != 13 || c[mergerstate.CloneCol] != m.mj || c[11] != "병합기 착지" {
		t.Fatalf("일지 줄 %d칸: %q", len(c), c)
	}
}

// hjl: 일지 한 줄 — dir이 빈 값이면 옛 12칸
func hjl(at time.Time, lane, res, cand, why, dir string, sec int) string {
	u := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	c := []string{u(at), "1795000000-" + lane, lane, "id-" + lane, "-", u(at.Add(-time.Duration(sec+60) * time.Second)), "1",
		u(at.Add(-time.Duration(sec) * time.Second)), u(at), res, cand, why}
	if dir != "" {
		c = append(c, dir)
	}
	return strings.Join(c, "\t")
}

// stateOut: stateMain 출력(종료 0)을 기록으로
func stateOut(t *testing.T, clone string) mergerstate.Rec {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	o := os.Stdout
	os.Stdout = w
	rc := stateMain([]string{clone})
	os.Stdout = o
	w.Close()
	b, _ := io.ReadAll(r)
	if rc != 0 {
		t.Fatalf("--state 종료 %d", rc)
	}
	var rec mergerstate.Rec
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("출력 %q: %v", b, err)
	}
	return rec
}

// 두 병합기가 한 기계 일지를 함께 씀: --state는 그 병합기 줄만 센다. 13칸 없는 옛 줄은 이 기계 병합기가 하나(HC_MERGER_ALONE=1)일 때만
// 그 병합기 것으로, 아니면 뺀 수만. 최근 착지 수는 HC_MERGER_HIST_N
func TestStateMainHist(t *testing.T) {
	o := gEvdir
	gEvdir = t.TempDir()
	t.Cleanup(func() { gEvdir = o })
	mk := func() (string, string) {
		d := t.TempDir()
		if out, err := exec.Command("git", "init", "-q", d).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
		mj := filepath.Join(d, ".git", "hc-merger")
		os.MkdirAll(mj, 0o777)
		if err := mergerstate.Write(mj, mergerstate.Rec{Phase: mergerstate.Idle}); err != nil {
			t.Fatal(err)
		}
		p, err := physical(mj)
		if err != nil {
			t.Fatal(err)
		}
		return d, p
	}
	a, amj := mk()
	b, bmj := mk()
	if out, err := exec.Command("git", "-C", a, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "c").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	aSha, err := exec.Command("git", "-C", a, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Hour)
	ls := []string{
		// 옛 12칸(재감사 병합기 낮음 1·2): 후보가 a 클론에 있음 → a 것 · 어느 클론에도 없음 → 남의 저장소(안 셈) · SHA 없고 내 큐·레인도 없음 → 모름
		hjl(now.Add(-50*time.Minute), "old1", "착지", strings.TrimSpace(string(aSha)), "병합기 착지", "", 60),
		hjl(now.Add(-48*time.Minute), "old2", "착지", strings.Repeat("f", 40), "병합기 착지", "", 60),
		hjl(now.Add(-46*time.Minute), "old3", "돌려보냄", "-", "반송", "", 0),
		hjl(now.Add(-40*time.Minute), "a1", "착지", "c1", "병합기 착지, 미리 검증한 판 그대로 착지(검증 통과 abcd1234 · w)", amj, 120),
		hjl(now.Add(-30*time.Minute), "b1", "착지", "c2", "병합기 착지, 직접 검증(추측 없음)", bmj, 600),
		hjl(now.Add(-20*time.Minute), "a2", "착지", "c3", "병합기 착지, 직접 검증(추측 없음)", amj, 300),
		hjl(now.Add(-10*time.Minute), "a3", "추측 기다림", "-", "추측 검증 기다림, 검증 맡김(w) 60초 — 구성원 a3", amj, 60),
	}
	if err := os.WriteFile(gEvdir+"/merger-journal.tsv", []byte(strings.Join(ls, "\n")+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HC_MERGER_ALONE", "")
	t.Setenv("HC_MERGER_HIST_N", "")
	h := stateOut(t, a).Hist
	if h == nil || h.N != 20 || h.Lands != 3 || h.Skipped != 1 || h.Delegated != 1 || h.Old != 1 || h.VerifyS == nil || *h.VerifyS != 300 ||
		len(h.Runs) != 3 || h.Last != now.Add(-10*time.Minute).Unix() || !strings.HasPrefix(h.Why, "최근 착지 3번: 미리 검증 그대로 1 · 직접 검증 1(추측 없음 1)") {
		t.Fatalf("병합기 a 요약: %+v", h)
	}
	if hb := stateOut(t, b).Hist; hb == nil || hb.Lands != 1 || hb.Skipped != 0 || hb.Old != 1 || !strings.HasPrefix(hb.Why, "최근 착지 1번") {
		t.Fatalf("병합기 b 요약(남의 옛 착지 안 셈): %+v", hb)
	}
	// 이 기계 병합기가 a 하나 — 착지는 클론으로 가른 그대로, 클론에 없는 SHA 줄 old2는 gc된 제 것일 수 있어 모름에 더 센다(감사 atpbzlx 낮음 3)
	t.Setenv("HC_MERGER_ALONE", "1")
	if h := stateOut(t, a).Hist; h.Lands != 3 || h.Old != 2 {
		t.Fatalf("하나일 때: %+v", h)
	}
	t.Setenv("HC_MERGER_HIST_N", "1")
	if h := stateOut(t, a).Hist; h.N != 1 || h.Lands != 1 || !strings.HasPrefix(h.Why, "최근 착지 1번") {
		t.Fatalf("N=1: %+v", h)
	}
	// 일지가 없으면 빈 요약(착지 0번 — 모름이 아니다), 일지가 폴더라 못 읽으면 Err
	os.Remove(gEvdir + "/merger-journal.tsv")
	if h := stateOut(t, a).Hist; h.Lands != 0 || h.Err != "" || h.Last != 0 || !strings.HasPrefix(h.Why, "최근 착지 0번") {
		t.Fatalf("일지 없음: %+v", h)
	}
	os.Mkdir(gEvdir+"/merger-journal.tsv", 0o777)
	if h := stateOut(t, a).Hist; !strings.Contains(h.Err, "병합기 일지 못 읽음") {
		t.Fatalf("못 읽음: %+v", h)
	}
}

// 재감사 병합기 낮음 7: 「최근 착지 N번」 옆의 얼림·맡김 수는 그 N번 동안만 — 일지 전체를 셌다(실제 일지 「착지 20번·얼림 41」)
func TestWhySummaryWindow(t *testing.T) {
	now := time.Now()
	ev := func(m int, lane, res, cand, why string) string {
		return hjl(now.Add(time.Duration(m)*time.Minute), lane, res, cand, why, "", 60)
	}
	ls := []string{
		ev(1, "f1", jFreeze, "-", "얼림 1"), ev(2, "f2", jFreeze, "-", "얼림 2"),
		ev(3, "w1", jSpecWait, "-", "추측 검증 기다림, 검증 맡김(v) — 1"),
		ev(4, "a", "착지", strings.Repeat("a", 40), "병합기 착지, 직접 검증(추측 없음)"),
		ev(5, "f3", jFreeze, "-", "얼림 3"),
		ev(6, "w2", jSpecWait, "-", "추측 검증 기다림, 검증 맡김(v) — 2"),
		ev(7, "b", "착지", strings.Repeat("b", 40), "병합기 착지, 직접 검증(추측 없음)"),
		ev(8, "w3", jSpecWait, "-", "추측 검증 기다림, 검증 맡김(v) — 3"),
	}
	if got := whySummary(ls, 1); !strings.Contains(got, "검증 맡김 2번") || !strings.HasSuffix(got, " · 얼림 1") {
		t.Errorf("N=1 — 앞 착지(a) 뒤만: %q", got)
	}
	if got := whySummary(ls, 2); !strings.Contains(got, "검증 맡김 3번") || !strings.HasSuffix(got, " · 얼림 3") {
		t.Errorf("N=2 — 착지 다 듦, 모두: %q", got)
	}
}
