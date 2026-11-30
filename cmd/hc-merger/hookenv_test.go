//go:build !windows

package main

// ht-merger-hook-env(2026-11-30 — 병합기를 옮긴 뒤 한 웹 저장소의 첫 제출이 병합기 기계에서 `npm: command not found`(127) → 일시 실패
// 세 번 → 반송. 그 기계는 npm·node가 코드 색인 도구와 같은 PATH 폴더에 있었고, 옛 길은 그 폴더를 PATH에서 통째로 뺐다): 준비 훅은
// 세 길(병합기 기계 착지·워커 착지·추측 일꾼) 모두 그 기계의 셸 환경 PATH 그대로 돈다(2026-11-30 사용자 결정으로 색인 도구를 걷어 내
// 병합기는 PATH를 바꾸지 않는다). 병합기 기계의 준비 훅이 명령 없음(127)이면 워커와 같이 기계 문제 — 일시 실패로 세지 않고 반송하지 않는다.

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"herdr-tools/internal/verified"
)

// sharedTools: PATH 맨 앞 한 폴더에 색인 도구와 다른 도구(불리면 $HOME/other-ok)를 함께 — 오늘 사고의 꼴
func sharedTools(t *testing.T, home string) {
	d := home + "/shared"
	os.MkdirAll(d, 0o777)
	os.WriteFile(d+"/codebase-memory-mcp", []byte("#!/bin/sh\nexit 0\n"), 0o777)
	os.WriteFile(d+"/other-tool", []byte("#!/bin/sh\necho ok >>\"$HOME/other-ok\"\n"), 0o777)
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
}

const indexHook = "set -euo pipefail\nother-tool"

// otherToolRan: 색인 도구와 같은 폴더의 다른 도구를 훅이 불렀다
func otherToolRan(t *testing.T, home, where string) {
	t.Helper()
	if b, _ := os.ReadFile(home + "/other-ok"); len(b) == 0 {
		t.Fatalf("%s: 색인 도구와 같은 폴더의 다른 도구를 못 불렀다", where)
	}
}

func TestHookSharedDirMergerMachine(t *testing.T) {
	oldFront(t)
	s := specFx(t) // 착지 실행은 병합기 기계(손잡이 local)
	sharedTools(t, s.dir)
	landHook(s, indexHook)
	s.sub(1000000001, "a", false)
	s.round(1)
	if !s.onMain("a.txt") {
		t.Fatalf("병합기 기계 착지: 같은 폴더의 다른 도구로 준비 훅 통과해야\n%s", jdump())
	}
	otherToolRan(t, s.dir, "병합기 기계")
}

func TestHookSharedDirWorker(t *testing.T) {
	s, runs := landFx(t)
	sharedTools(t, s.dir)
	landHook(s, indexHook)
	s.sub(1000000001, "a", false)
	s.round(1)
	if r := runs(); len(r) != 1 || r[0] != "v1" || !s.onMain("a.txt") {
		t.Fatalf("워커 착지: 실행 %v 사건 %v\n%s", r, s.evs(), jdump())
	}
	otherToolRan(t, s.dir, "워커 착지")
}

func TestHookSharedDirSpec(t *testing.T) {
	oldFront(t)
	s := specFx(t)
	sharedTools(t, s.dir)
	landHook(s, indexHook)
	s.sub(1000000001, "a", false)
	s.sub(1000000002, "b", false)
	s.round(1)
	d := s.dispatched()
	if len(d) != 1 {
		t.Fatalf("B 띄움: %v", d)
	}
	os.Remove(s.dir + "/other-ok") // 앞 착지(병합기 기계)가 남긴 것 — 일꾼 몫만 본다
	if rc := s.verifyOn(d[0]); rc != 0 {
		t.Fatalf("일꾼 종료 %d", rc)
	}
	if v := s.refs(verified.Prefix); len(v) != 1 {
		t.Fatalf("추측 일꾼: 준비 훅 통과해 검증 기록이 있어야: %v", v)
	}
	otherToolRan(t, s.dir, "추측 일꾼")
}

// 병합기 기계 길도 셸 환경: ~/.zshrc만이 PATH에 넣는 도구를 준비 훅이 찾고, 착지(hc-lane land)도 그 셸에서
func TestHookMergerMachineShellEnv(t *testing.T) {
	if _, err := exec.LookPath("zsh"); err != nil {
		t.Skip("zsh 없음 — ~/.zshrc 셸 환경 길은 zsh가 있는 기계 몫")
	}
	s, runs := landFx(t)
	t.Setenv("HC_LANE_MERGER_LAND_ON", "local")
	tools := s.dir + "/shell-only"
	os.MkdirAll(tools, 0o777)
	os.WriteFile(tools+"/only-in-shell", []byte("#!/bin/sh\nexit 0\n"), 0o777)
	os.WriteFile(s.dir+"/.zshrc", []byte("export PATH=\""+tools+":$PATH\"\nexport LANDON_SHELL=zshrc\n"), 0o666)
	landHook(s, "only-in-shell")
	t.Setenv("LAND_ENV_OUT", s.dir+"/land-env")
	// 병합기 기계 착지는 gSelf(가짜 착지)를 바로 부른다 — 그 셸이 본 LANDON_SHELL을 적게
	old, _ := os.ReadFile(gSelf)
	os.WriteFile(gSelf, []byte(strings.Replace(string(old), "#!/bin/sh\n",
		"#!/bin/sh\n[ \"$1\" = land ] && [ -n \"$LAND_ENV_OUT\" ] && echo \"${LANDON_SHELL-}\" >\"$LAND_ENV_OUT\"\n", 1)), 0o777)
	s.sub(1000000001, "a", false)
	s.round(1)
	if len(runs()) != 0 || !s.onMain("a.txt") {
		t.Fatalf("병합기 기계에서 셸 환경의 도구로 통과: 워커 실행 %v\n%s", runs(), jdump())
	}
	if e, _ := os.ReadFile(s.dir + "/land-env"); strings.TrimSpace(string(e)) != "zshrc" {
		t.Fatalf("병합기 기계 착지도 ~/.zshrc를 읽은 셸에서: %q", e)
	}
}

// nocmdEvs: 열쇠 앞머리가 key인 사건 수와 마지막 줄
func nocmdEvs(s *sfx, key string) (n int, line string) {
	for _, e := range s.evs() {
		if strings.Contains(e, key) {
			n, line = n+1, e
		}
	}
	return
}

// 맨 앞 추측 통과(병합기 기계에서 가볍게 착지하는 바퀴)인데 병합기 기계 준비 훅이 127 → 반송·일시 실패 없이 사건 한 번, 다음 바퀴 워커로
func TestHookMergerMachineNoCmdMoves(t *testing.T) {
	s, runs := landFx(t)
	landHook(s, `if [ "$(basename "$LANE_REPO")" = m ]; then nocmd-xyz; fi`) // 병합기 기계 클론(m)에서만 없는 명령
	s.sub(1000000001, "a", false)
	s.sub(1000000002, "b", false)
	s.round(1)
	d := s.dispatched()
	if !s.onMain("a.txt") || len(d) != 1 {
		t.Fatalf("A는 워커 착지, B는 추측: 띄움 %v\n%s", d, jdump())
	}
	if rc := s.verifyOn(d[0]); rc != 0 {
		t.Fatalf("일꾼 종료 %d", rc)
	}
	key := "hc-merger-land-nocmd:box:" + s.git(s.origin, "rev-parse", "refs/merge-queue/1000000002-b")
	s.round(1) // B 맨 앞·추측 통과 → 병합기 기계 → 127
	if s.onMain("b.txt") || !s.has("refs/merge-queue/1000000002-b") || s.has("refs/merge-failed/1000000002-b") || len(jrows(t, jTrans)) != 0 {
		t.Fatalf("병합기 기계 127 — 큐 그대로·반송·일시 실패 아님\n%s", jdump())
	}
	if n, e := nocmdEvs(s, key); n != 1 || !strings.Contains(e, "nocmd-xyz") || !strings.Contains(e, "box") {
		t.Fatalf("사건 한 번(기계·명령): %d %q 사건들 %v", n, e, s.evs())
	}
	n0 := len(runs())
	s.round(1)
	if r := runs(); len(r) != n0+1 || !s.onMain("b.txt") {
		t.Fatalf("다음 바퀴 다른 착지 실행 기계로: 실행 %v\n%s", r, jdump())
	}
	if n, _ := nocmdEvs(s, key); n != 1 {
		t.Fatalf("사건은 한 번: %d", n)
	}
}

// 갈 기계가 없음(손잡이 local) → 줄에 둔 채 기다림, 막힘 사건 한 번(기계·명령) — 일시 실패 상한(3)을 넘겨도 반송하지 않는다.
// 그 기계에 도구가 생기면 그 바퀴에 착지. 대조: 127이 아닌 실패(종료 1)는 지금처럼 일시 실패
func TestHookMergerMachineNoCmdWaits(t *testing.T) {
	s, runs := landFx(t)
	t.Setenv("HC_LANE_MERGER_LAND_ON", "local")
	landHook(s, "nocmd-xyz")
	s.sub(1000000001, "a", false)
	sha := s.git(s.origin, "rev-parse", "refs/merge-queue/1000000001-a")
	for i := 0; i < 5; i++ {
		s.round(1)
	}
	if len(runs()) != 0 || s.onMain("a.txt") || !s.has("refs/merge-queue/1000000001-a") || s.has("refs/merge-failed/1000000001-a") || len(jrows(t, jTrans)) != 0 {
		t.Fatalf("기다림 — 큐 그대로·반송·일시 실패 아님: 실행 %v\n%s", runs(), jdump())
	}
	if n, _ := nocmdEvs(s, "hc-merger-land-nocmd:box:"+sha); n != 1 {
		t.Fatalf("명령 없음 사건 한 번: %d %v", n, s.evs())
	}
	if n, e := nocmdEvs(s, "hc-merger-land-nowhere:"+sha); n != 1 || !strings.Contains(e, "nocmd-xyz") || !strings.Contains(e, "box") {
		t.Fatalf("갈 기계 없음 막힘 사건 한 번(기계·명령): %d %q %v", n, e, s.evs())
	}
	os.WriteFile(s.dir+"/bin/nocmd-xyz", []byte("#!/bin/sh\nexit 0\n"), 0o777)
	s.round(1)
	if !s.onMain("a.txt") {
		t.Fatalf("도구가 생기면 착지\n%s", jdump())
	}
	s.git(s.seed, "pull", "-q", "--ff-only", "origin", "main") // a가 든 main 위에
	landHook(s, "exit 1")
	s.sub(1000000002, "b", false)
	s.round(1)
	if len(jrows(t, jTrans)) != 1 || s.onMain("b.txt") {
		t.Fatalf("대조: 종료 1은 일시 실패(75)\n%s", jdump())
	}
}
