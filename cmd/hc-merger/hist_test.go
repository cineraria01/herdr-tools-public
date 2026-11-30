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
	now := time.Now().Add(-time.Hour)
	ls := []string{
		hjl(now.Add(-50*time.Minute), "old1", "착지", "c0", "병합기 착지", "", 60), // 옛 12칸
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
	if h == nil || h.N != 20 || h.Lands != 2 || h.Skipped != 1 || h.Delegated != 1 || h.Old != 1 || h.VerifyS == nil || *h.VerifyS != 300 ||
		len(h.Runs) != 2 || h.Last != now.Add(-10*time.Minute).Unix() || !strings.HasPrefix(h.Why, "최근 착지 2번: 미리 검증 그대로 1 · 직접 검증 1(추측 없음 1)") {
		t.Fatalf("병합기 a 요약: %+v", h)
	}
	if hb := stateOut(t, b).Hist; hb == nil || hb.Lands != 1 || hb.Skipped != 0 || !strings.HasPrefix(hb.Why, "최근 착지 1번") {
		t.Fatalf("병합기 b 요약: %+v", hb)
	}
	t.Setenv("HC_MERGER_ALONE", "1") // 이 기계 병합기가 a 하나 — 옛 줄도 a 것
	if h := stateOut(t, a).Hist; h.Lands != 3 || h.Old != 0 {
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
