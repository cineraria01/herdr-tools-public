//go:build !windows

package main

// 풀이 중인 제출의 충돌 파일을 고치는 뒤 제출은 풀이가 끝날 때까지 착지를 미룬다(ht-merger-resolve-hold — 한 병합기 일지에서 충돌 제출을
// 병합 쪽에서 푸는 동안 뒤 줄 제출 셋이 같은 파일로 먼저 착지해 같은 제출을 네 번 풀었고, 제출 → 착지가 169분이었다). 다른 파일만 고치는 뒤
// 제출은 지금처럼 착지한다. 미루기는 풀이가 끝나면(다시 넣음·반송·시간 넘김) 또는 풀이 에이전트가 손잡이 resolve_stuck분 멈추면 바로 풀린다.

import (
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/mergerstate"
)

// 가짜 줄: 풀이 중 cx(충돌 c.txt) + 같은 파일 c.txt를 고치는 뒤 same + 다른 파일만 고치는 뒤 other
func holdFx(t *testing.T) (r *rfx, qx, qs, qo string) {
	r, qx = resolveFx(t, "none", "pass")
	qs, _ = r.sub2(1000000002, "same", "", "", "c.txt", "same\n", false)
	qo, _ = r.sub2(1000000003, "other", "", "", "other.txt", "other\n", false)
	return
}

func (r *rfx) rdir(q string) string {
	return r.clone + "/.git/hc-merger/resolve/" + strings.TrimPrefix(q, "refs/merge-queue/")
}

// holds: 바퀴가 남긴 미룸 장부를 상태 한 장 쓰기와 같은 길로 읽는다(레인 → 까닭)
func (r *rfx) holds() map[string]string { return r.merger().stHolds() }

func TestResolveHoldSameFile(t *testing.T) {
	r, qx, qs, qo := holdFx(t)
	r.rounds(4)
	if !r.has(qx) || !fileExists(r.rdir(qx)+"/st") {
		t.Fatal("cx는 푸는 중이어야(큐에 그대로)")
	}
	if r.has(qo) || !r.onMain("other.txt") {
		t.Fatal("다른 파일만 고치는 뒤 제출 other는 지금처럼 착지해야")
	}
	if !r.has(qs) || r.mainFile("c.txt") != "main\n" {
		t.Fatalf("같은 충돌 파일 c.txt를 고치는 뒤 제출 same은 풀이가 끝날 때까지 미뤄야: 큐 %v, main c.txt %q", r.has(qs), r.mainFile("c.txt"))
	}
	h := r.holds()
	if w := h["same"]; !strings.Contains(w, "풀이 중인 cx") || !strings.Contains(w, "c.txt") || len(h) != 1 {
		t.Fatalf("상태 한 장의 미룸 까닭 한 줄(same만): %+v", h)
	}
	// 상태 한 장에 실린다(hc-fill status가 읽는 기록)
	m := r.merger()
	m.rs.mu.Lock()
	m.stWrite()
	m.rs.mu.Unlock()
	if rec, err := mergerstate.Read(m.mj); err != nil || rec.Holds["same"] != h["same"] {
		t.Fatalf("기록 holds: %+v %v", rec.Holds, err)
	}
	// 풀이가 끝나면(못 풂 → 반송) 바로 풀린다
	os.WriteFile(r.rdir(qx)+"/result", []byte("못 풂 — 시험\n"), 0o666)
	r.rounds(4)
	if r.has(qs) || r.mainFile("c.txt") != "same\n" {
		t.Fatalf("풀이가 끝나면 same은 착지해야: 큐 %v, main c.txt %q", r.has(qs), r.mainFile("c.txt"))
	}
	if h := r.holds(); len(h) != 0 {
		t.Fatalf("미룸 장부가 비어야: %+v", h)
	}
}

// 상한: 풀이 에이전트가 resolve_stuck분 멈추면(blocked) 풀이는 그대로 두고 미룸만 푼다 — 죽은 풀이에 뒤 제출이 끝없이 서지 않게
func TestResolveHoldStuckReleases(t *testing.T) {
	r, qx, qs, _ := holdFx(t)
	hf := os.Getenv("HCFAKE")
	os.WriteFile(hf+"/get", []byte(hcGetJSON("box:t-merge-cx", "blocked")), 0o666)
	r.rounds(3)
	if !r.has(qs) {
		t.Fatal("멈춤 문턱 전에는 미뤄야")
	}
	os.WriteFile(r.rdir(qx)+"/stuck", []byte("box:t-merge-cx "+strconv.FormatInt(time.Now().Unix()-240, 10)+" 0\n"), 0o666)
	r.rounds(3)
	if r.has(qs) || r.mainFile("c.txt") != "same\n" {
		t.Fatalf("풀이 에이전트가 멈추면 미룸을 풀어 same이 착지해야: 큐 %v, main c.txt %q", r.has(qs), r.mainFile("c.txt"))
	}
	if !fileExists(r.rdir(qx) + "/st") {
		t.Fatal("풀이 자체는 그대로(멈춤 사건·resolve_max가 다룬다)")
	}
}

// 감사 atpbwo1-a0yrwm 중간 1: 미룬 제출 x 위에 쌓인 제출 y는 x와 함께 미룬다 — x만 줄에서 빼면 쌓임 차례(stackOrder)가 「선행 빠짐」으로
// y를 주차(refs/merge-parked)했다(y가 긴급이라 정렬상 풀이 앞이어도). 풀이가 끝나면 x → y 차례로 착지
func TestResolveHoldStackedRides(t *testing.T) {
	r, qx := resolveFx(t, "none", "pass")
	qs, P := r.sub2(1000000002, "x", "v-x", "", "c.txt", "x\n", false)
	qy, _ := r.stackSub(1000000003, "y", "x", P, "긴급", "")
	r.rounds(3)
	if !fileExists(r.rdir(qx)+"/st") || !r.has(qs) {
		t.Fatal("cx 풀이 중·x 미룸이어야")
	}
	py := strings.Replace(qy, "refs/merge-queue/", "refs/merge-parked/", 1)
	if r.has(py) || !r.has(qy) {
		t.Fatalf("y는 주차되지 않고 큐에 남아야: 주차 %v 큐 %v", r.has(py), r.has(qy))
	}
	if w := r.holds()["y"]; !strings.Contains(w, "선행 x") || !strings.Contains(w, "풀이 중인 cx") {
		t.Fatalf("y 미룸 까닭(선행 x와 함께): %+v", r.holds())
	}
	os.WriteFile(r.rdir(qx)+"/result", []byte("못 풂 — 시험\n"), 0o666)
	r.rounds(4)
	if r.has(qs) || r.has(qy) || r.has(py) || !r.onMain("y.txt") || r.mainFile("c.txt") != "x\n" {
		t.Fatalf("풀이가 끝나면 x → y 착지: x 큐 %v, y 큐 %v, y 주차 %v, main y.txt %v", r.has(qs), r.has(qy), r.has(py), r.onMain("y.txt"))
	}
}

// 감사 낮음 1: 미룬 제출이 범인 표식(suspect)이면 표식을 지우지 않는다(풀린 뒤 다시 혼자 묶이게)
func TestResolveHoldKeepsSuspect(t *testing.T) {
	r, qx, _, _ := holdFx(t)
	r.rounds(1)
	if !fileExists(r.rdir(qx) + "/st") {
		t.Fatal("cx 풀이 중이어야")
	}
	sameSha := r.git(r.origin, "rev-parse", "refs/merge-queue/1000000002-same")
	m := r.merger()
	os.WriteFile(m.mj+"/suspect", []byte(sameSha+"\n시험\n"), 0o666)
	r.rounds(2)
	if s, _ := r.merger().suspectRec(); s != sameSha {
		t.Fatalf("미룬 제출의 범인 표식은 남아야: %q", s)
	}
}

// 감사 낮음 3: 차례를 못 읽은 바퀴(queueRank 실패)는 직전 미룸을 그대로 둔다 — 장부를 비우고 「풂」을 찍었다가 다음 바퀴에 다시 서며 깜빡이지 않게
func TestResolveHoldUnknownKeeps(t *testing.T) {
	r, _, qs, _ := holdFx(t)
	r.rounds(3)
	ledger := readS(r.merger().mj + "/" + holdFile)
	if len(r.holds()) != 1 || ledger == "" {
		t.Fatalf("same 미룸: %+v", r.holds())
	}
	// 가짜 git: for-each-ref(제출 우선 읽기 — queueRank)만 실패, 나머지는 진짜 git
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	os.WriteFile(bin+"/git", []byte("#!/bin/sh\n[ \"$1\" = for-each-ref ] && exit 128\nexec '"+real+"' \"$@\"\n"), 0o777)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	out := captureStdout(t, func() { r.rounds(1) })
	if got := readS(r.merger().mj + "/" + holdFile); got != ledger || strings.Contains(out, "미룸 풂") {
		t.Fatalf("모름이면 직전 미룸 그대로(장부·출력): 장부 %q → %q, 출력 %q", ledger, got, out)
	}
	if !r.has(qs) {
		t.Fatal("same은 여전히 큐에")
	}
}

// captureStdout: f가 표준 출력에 쓴 것(병합기 출력 줄)
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = pw
	done := make(chan string)
	go func() { b, _ := io.ReadAll(pr); done <- string(b) }()
	f()
	os.Stdout = old
	pw.Close()
	return <-done
}

// 앞에 선 제출은 같은 파일이어도 미루지 않는다(차례를 지킨다): 줄 앞 ahead가 c.txt를 고치고 그 뒤 cx가 충돌로 풀이 중
func TestResolveHoldOnlyBehind(t *testing.T) {
	r, qx := resolveFx0(t, "none", "pass")
	r.mainC("main\n")
	qa, _ := r.sub2(1000000000, "ahead", "", "", "c.txt", "ahead\n", false)
	r.rounds(1) // 미리 훑기가 cx를 풀이로, ahead는 같은 바퀴에 착지
	if !fileExists(r.rdir(qx) + "/st") {
		t.Fatal("cx는 푸는 중이어야")
	}
	if r.has(qa) || r.mainFile("c.txt") != "ahead\n" {
		t.Fatalf("앞 제출 ahead는 미루지 않고 착지: 큐 %v, main c.txt %q", r.has(qa), r.mainFile("c.txt"))
	}
	if h := r.holds(); len(h) != 0 {
		t.Fatalf("앞 제출은 미룸 장부에 없어야: %+v", h)
	}
}
