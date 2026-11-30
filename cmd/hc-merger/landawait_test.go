//go:build !windows

package main

// 착지를 기다리는 동안에도 바퀴가 돈다(ht-merger-round-live — landfly.go). 틀은 landFx(landon_test.go)에 LAND_HOLD=v1: 워커 v1의 착지는
// 띄우기만 하고(터미널 살아 있음) 명령은 시험이 release로 돌린다(진짜 hc run --bg처럼 곧 돌아옴). 옛 동기 길이면 바퀴가 착지를 기다리며
// 멈춰 roundT가 실패한다(이 시험들이 옛 코드에서 실패하는 까닭).

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"herdr-tools/internal/mergerstate"
)

func flyFx(t *testing.T) (*sfx, func() []string) {
	s, runs := landFx(t)
	t.Setenv("LAND_HOLD", "v1")
	return s, runs
}

// roundT: 바퀴 하나를 상한 안에서 — 워커 착지를 바퀴 안에서 기다리면 실패
func (s *sfx) roundT(batch int) {
	s.t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); s.round(batch) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		s.t.Fatal("바퀴가 워커 착지가 끝나길 기다리며 멈췄다(20초) — 착지 중에도 바퀴가 돌아야 한다")
	}
}

func (s *sfx) heldName() string {
	n := s.lines(s.dir + "/idle/held.log")
	if len(n) == 0 {
		s.t.Fatal("붙잡아 둔 착지가 없다")
	}
	return n[len(n)-1]
}

// release: 붙잡아 둔 워커 착지를 그 클론에서 끝까지 돌리고 터미널을 끝낸다(--rm)
func (s *sfx) release() {
	s.t.Helper()
	b, err := os.ReadFile(s.dir + "/idle/held.args")
	if err != nil {
		s.t.Fatalf("붙잡아 둔 착지 명령이 없다: %v", err)
	}
	cwd, _ := os.ReadFile(s.dir + "/idle/held.cwd")
	args := strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
	c := exec.Command(args[0], args[1:]...)
	c.Dir = strings.TrimSpace(string(cwd))
	o, err := c.CombinedOutput()
	s.t.Logf("붙잡아 둔 착지를 돌림(%v): %s", err, o)
	os.Remove(s.dir + "/idle/held.args")
	os.Remove(s.dir + "/idle/get-" + s.heldName())
}

// vanish: 붙잡아 둔 착지 터미널이 결과 없이 사라진다(밖에서 끝냄·기계 죽음)
func (s *sfx) vanish() {
	os.Remove(s.dir + "/idle/held.args")
	os.Remove(s.dir + "/idle/get-" + s.heldName())
}

func (s *sfx) flyFile() bool {
	_, err := os.Stat(s.clone + "/.git/hc-merger/landrun")
	return err == nil
}

// ① 맨 앞 착지가 도는 동안 새 제출 → 그 바퀴에 추측(착지 기계 아닌 v2, 부모 = 착지 후보) · 상태 한 장은 land-on ·
// ③ 착지 통과 → 다음 바퀴 뒤 제출은 그 추측 기록으로 검증 건너뜀
func TestLandFlyBehindSpec(t *testing.T) {
	s, runs := flyFx(t)
	s.sub(1000000001, "a", false)
	m0 := s.mainSHA()
	s.roundT(1)
	if len(runs()) != 0 || s.mainSHA() != m0 || !s.has(landClaims+"main") || !s.flyFile() {
		t.Fatalf("① 착지 중: 실행 %v 차례 %v 기록 %v", runs(), s.refs(landClaims), s.flyFile())
	}
	s.sub(1000000002, "b", false)
	s.roundT(1) // 착지 중 바퀴
	d := s.dispatched()
	if len(d) != 1 || d[0][0] != "v2" {
		t.Fatalf("① 착지 중 새 제출 b는 v2에 추측(v1은 착지 중): %v", d)
	}
	if r, err := mergerstate.Read(s.clone + "/.git/hc-merger"); err != nil || r.Phase != mergerstate.LandOn || len(r.Waits) != 1 || r.Waits[0].Machine != "v1" {
		t.Fatalf("① 상태 한 장 land-on(v1): %+v %v", r, err)
	}
	if rc := s.verifyOn(d[0]); rc != 0 {
		t.Fatalf("b 추측 일꾼 종료 %d", rc)
	}
	s.roundT(1) // 아직 착지 중 — 같은 추측을 다시 띄우지 않는다
	if len(s.dispatched()) != 1 || s.mainSHA() != m0 {
		t.Fatalf("① 다시 띄움 %v", s.dispatched())
	}
	s.release()
	s.roundT(1) // 착지 끝 — 판정
	if !s.onMain("a.txt") || s.onMain("b.txt") || len(s.refs(landClaims)) != 0 || s.flyFile() || len(jrows(t, "착지")) != 1 {
		t.Fatalf("③ a 판정: 차례 %v 기록 %v\n%s", s.refs(landClaims), s.flyFile(), jdump())
	}
	s.roundT(1)
	if got := strings.Join(s.lines(s.landlog), " "); got != "verify|a fast|b" || !s.onMain("b.txt") || len(runs()) != 1 {
		t.Fatalf("③ b는 착지 중에 받은 추측으로 검증 건너뜀: %q 실행 %v\n%s", got, runs(), jdump())
	}
}

// ① 착지 스크립트 저장소 — 스크립트가 후보 위에 커밋을 더 얹어 착지 뒤 기준 트리가 후보 트리와 다르니, 착지 중에는 뒤 추측을 짓지
// 않는다(감사 atpbq7h 중간 1 — 쓰이지 못하는 검증이 워커 자리를 쥠). 착지 뒤 바퀴는 지금 규칙대로
func TestLandFlyLandScriptNoBehind(t *testing.T) {
	s, runs := flyFx(t)
	os.WriteFile(s.seed+"/.claude/herdr-land.sh", []byte("#!/bin/sh\nexit 0\n"), 0o777)
	s.git(s.seed, "add", "-A")
	s.git(s.seed, "commit", "-qm", "land script")
	s.git(s.seed, "push", "-q", "origin", "main")
	s.sub(1000000001, "a", false)
	s.roundT(1)
	if !s.flyFile() {
		t.Fatalf("착지 중이어야: 실행 %v", runs())
	}
	s.sub(1000000002, "b", false)
	s.roundT(1)
	if d := s.dispatched(); len(d) != 0 || !s.flyFile() {
		t.Fatalf("착지 스크립트 저장소의 착지 중 바퀴는 뒤 추측을 안 띄운다: %v", d)
	}
	s.release()
	t.Setenv("LAND_HOLD", "")
	s.roundT(1)
	if !s.onMain("a.txt") || s.flyFile() {
		t.Fatalf("a 착지: 실행 %v\n%s", runs(), jdump())
	}
}

// ② 착지 중에 충돌 풀이 결과(못 풂)가 나옴 → 그 바퀴에 다음 걸음(반송) — 착지를 기다리지 않는다
func TestLandFlyResolveNoWait(t *testing.T) {
	s, _ := flyFx(t)
	s.sub(1000000001, "a", false)
	s.roundT(1)
	q, sha, meta, _ := s.submit(1000000002, "b", "보통")
	dir := s.clone + "/.git/hc-merger/resolve/1000000002-b"
	os.MkdirAll(dir, 0o777)
	st := "q\t" + q + "\ns\t" + sha + "\nln\tb\nrec\t" + meta + "\nB\t" + s.mainSHA() + "\nwt\t" + s.dir + "/rwt\nwhy\t착지 실패(종료 3, 충돌 b.txt)\nmode\tagent\nphase\tresolve\n" +
		"t0\t" + strconv.FormatInt(time.Now().Unix(), 10) + "\n"
	os.WriteFile(dir+"/st", []byte(st), 0o666)
	os.WriteFile(dir+"/result", []byte("못 풂 — 시험\n"), 0o666)
	s.roundT(1)
	if !s.has("refs/merge-failed/1000000002-b") || s.onMain("a.txt") || !s.has(landClaims+"main") {
		t.Fatalf("② 착지 중 풀이 다음 걸음: 반송 %v 착지 %v\n%s", s.has("refs/merge-failed/1000000002-b"), s.onMain("a.txt"), jdump())
	}
}

// ④ 맨 앞 착지 실패(반송) → 그 후보를 부모로 지은 뒤 추측은 길 밖(낡음) — 치우고 b는 기준 위에서 다시(검증 건너뜀 없음)
func TestLandFlyFailStalesBehind(t *testing.T) {
	s, runs := flyFx(t)
	s.sub(1000000001, "a", true)
	s.roundT(1)
	s.sub(1000000002, "b", false)
	s.roundT(1)
	d := s.dispatched()
	if len(d) != 1 || d[0][0] != "v2" {
		t.Fatalf("④ b 추측 v2: %v", d)
	}
	s.release()
	t.Setenv("LAND_HOLD", "")
	s.roundT(1) // a 혼자 실패 → 반송
	if !s.has("refs/merge-failed/1000000001-a") || s.onMain("bad.txt") || s.flyFile() {
		t.Fatalf("④ a 반송: %v\n%s", runs(), jdump())
	}
	for i := 0; i < 3 && !s.onMain("b.txt"); i++ {
		s.roundT(1)
	}
	if s.has(specRefs+d[0][1]) || !s.onMain("b.txt") || strings.Contains(strings.Join(s.lines(s.landlog), " "), "fast|b") {
		t.Fatalf("④ 낡은 b 추측 치움·b는 직접 검증: 남음 %v 착지 %v", s.has(specRefs+d[0][1]), s.lines(s.landlog))
	}
}

// ④ 착지 기계 죽음(결과 없이 터미널이 사라짐) → 끊김 길(그 기계를 빼고 차례를 치우고 일지로 판정) — 다음 바퀴 다른 기계에서 다시.
// 기준이 그대로라 다시 지은 후보 트리가 같아, 그 트리를 부모로 받은 b 추측은 그대로 쓰인다(아이디가 같다 — 길 위)
func TestLandFlyWorkerDies(t *testing.T) {
	s, runs := flyFx(t)
	s.sub(1000000001, "a", false)
	s.roundT(1)
	s.sub(1000000002, "b", false)
	s.roundT(1)
	d := s.dispatched()
	if len(d) != 1 || d[0][0] != "v2" || s.verifyOn(d[0]) != 0 {
		t.Fatalf("④ b 추측 v2: %v", d)
	}
	s.vanish()
	s.roundT(1)
	if l := landOnRows(t); len(l) != 2 || !strings.HasPrefix(l[1], "v1 착지 실행 끊김(결과 없이 끝남)") || s.flyFile() || len(s.refs(landClaims)) != 0 || s.onMain("a.txt") {
		t.Fatalf("④ 끊김: %q 기록 %v 차례 %v", l, s.flyFile(), s.refs(landClaims))
	}
	if s.has("refs/merge-failed/1000000001-a") {
		t.Fatal("④ 기계 죽음은 반송이 아니다")
	}
	s.roundT(1) // a 다시(v1은 이 맨 앞에서 뺌)
	s.roundT(1)
	if !s.onMain("a.txt") || !s.onMain("b.txt") || strings.Join(s.lines(s.landlog), " ") != "verify|a fast|b" || len(runs()) > 1 {
		t.Fatalf("④ a 다시 착지·b 건너뜀: %v 실행 %v\n%s", s.lines(s.landlog), runs(), jdump())
	}
}

// ④ 착지 중에 기준이 움직임(다른 push) → 착지는 새 기준에 rebase해 넣고(main CAS), 착지 후보를 부모로 받은 뒤 추측은 트리가 달라 길 밖 —
// b는 직접 검증(검증 건너뜀 없음)
func TestLandFlyBaseMoved(t *testing.T) {
	s, _ := flyFx(t)
	s.sub(1000000001, "a", false)
	s.roundT(1)
	s.sub(1000000002, "b", false)
	s.roundT(1)
	d := s.dispatched()
	if len(d) != 1 || s.verifyOn(d[0]) != 0 {
		t.Fatalf("④ b 추측: %v", d)
	}
	s.git(s.seed, "checkout", "-q", "main")
	s.git(s.seed, "pull", "-q", "--rebase", "origin", "main")
	os.WriteFile(s.seed+"/z.txt", []byte("z\n"), 0o666)
	s.git(s.seed, "add", "-A")
	s.git(s.seed, "commit", "-qm", "z")
	s.git(s.seed, "push", "-q", "origin", "main")
	s.release()
	t.Setenv("LAND_HOLD", "")
	s.roundT(1) // a 판정
	for i := 0; i < 3 && !s.onMain("b.txt"); i++ {
		s.roundT(1)
	}
	if !s.onMain("z.txt") || !s.onMain("a.txt") || !s.onMain("b.txt") || strings.Join(s.lines(s.landlog), " ") != "verify|a verify|b" || s.has(specRefs+d[0][1]) {
		t.Fatalf("④ 기준 움직임 — b 직접 검증·낡은 추측 치움: %v\n%s", s.lines(s.landlog), jdump())
	}
}

// 사건 순서 표(docs/hc-lane/merger.md 「착지 중 바퀴」) — 칸마다 다음 상태와 그것을 보이는 시험. 문서 표 줄과 글자까지 같고, 적은 시험이 이
// 꾸러미에 있어야 한다(「—」는 그 상태에서 일어나지 않는 사건)
func TestLandFlyOrderTable(t *testing.T) {
	events := []string{"착지 끝 통과", "착지 끝 실패", "기계 죽음", "기준 움직임", "병합기 재시작", "새 제출", "추측 끝"}
	table := []struct {
		state string
		cells [7]string
	}{
		{"착지 중", [7]string{
			"판정·완료 → 쉼 또는 다음 맨 앞(착지 중에 받은 추측이 통과면 묶음·미리 검증한 판 그대로 착지 — 혼자 맨 앞도) `TestLandFlyBehindSpec` `TestLandFenceSoloFrontBehindTree`",
			"판정(반송·줄이기·일시 실패) → 다음 맨 앞, 뒤 추측은 길 밖이라 치움 `TestLandFlyFailStalesBehind`",
			"끊김 — 그 기계를 빼고 차례를 치우고 일지로 판정 → 다음 바퀴 다른 기계(같은 기준이면 뒤 추측 그대로), 차례를 못 치우면 착지 중 그대로 `TestLandFlyWorkerDies` `TestLandFenceUnclaimFails` `TestLandFenceLateWorkerAfterUnclaim`",
			"착지 중 그대로(줄 미리 훑기는 착지 중 묶음을 안 봄 — 착지가 새 기준에 rebase, main CAS), 끝난 뒤 뒤 추측은 길 밖 `TestLandFlyBaseMoved` `TestLandFencePrescanSkipsFlight`",
			"착지 중 이어받음 — 그 실행 하나만 판정(기록을 잃었으면 착지 차례에서 다시 세움) `TestLandFlyRestartLandsOnce` `TestLandFenceRestartBeforeSave` `TestLandFenceSaveFail`",
			"착지 중 + 뒤 추측(부모 = 착지 후보, 착지 기계 빼고 — 착지 스크립트 저장소는 짓지 않음) `TestLandFlyBehindSpec` `TestLandFlyLandScriptNoBehind`",
			"착지 중 그대로 — 기록은 착지 뒤 바퀴가 씀 `TestLandFlyBehindSpec`",
		}},
		{"추측 중", [7]string{
			"—", "—",
			"놓고 다른 기계에 다시 맡김(추측 중), 없으면 직접 검증 착지 `TestDeadUnreachMoves`",
			"추측 낡음 — 새 기준에서 다시 `TestSpecMainMovedDiscards`",
			"추측 중 이어 기다림(원격 참조가 일지) `TestFrontWaitUnderCapWaits`",
			"추측 중 + 뒤 추측(맨 앞 무리는 얼림) `TestFreezeNewBehind`",
			"통과 → 검증 건너뛰는 착지, 실패 → 한 번 더·반송·줄이기 `TestSpecChainLandsInOrder` `TestSpecFailRespeculates`",
		}},
		{"풀이 중", [7]string{
			"풀이 중 그대로 — 착지 판정은 착지 중 줄 `TestResolveOthersLand`",
			"풀이 중 그대로 — 착지 판정은 착지 중 줄 `TestResolveOthersLand`",
			"풀이 터미널 멈춤 → 사건 한 번, 상한 넘으면 반송 `TestResolveWatchStuck` `TestResolveTimeout`",
			"풀이 중 그대로 — 다시 넣은 뒤 차례의 착지가 새 기준에 rebase(충돌이면 다시 풀이) `TestResolveFromLanding`",
			"풀이 중 이어 감(상태 파일) `TestResolveAgentLands`",
			"풀이 중 + 나머지 줄은 앞으로 `TestResolveOthersLand`",
			"풀이 중 그대로 — 결과는 그 줄의 칸 `TestResolveOthersLand`",
		}},
		{"쉼", [7]string{
			"—", "—", "—",
			"쉼 — 미리 줄 추측은 낡음 `TestPreSpecBaseMovedVerifies`",
			"쉼 `TestLandFenceIdleRestart`",
			"맨 앞 — 추측 중, 또는 직접 검증 착지(워커면 착지 중) `TestSpecChainLandsInOrder` `TestLandFlyBehindSpec`",
			"쉼 — 미리 줄 기록만(같은 sha 제출이 오면 검증 건너뜀) `TestPreSpecLandsWithoutVerify`",
		}},
	}
	doc, err := os.ReadFile("../../docs/hc-lane/merger.md")
	if err != nil {
		t.Fatal(err)
	}
	_, sec, _ := strings.Cut(string(doc), "## 착지 중 바퀴")
	if want := "| 상태 \\ 사건 | " + strings.Join(events, " | ") + " |"; !strings.Contains(sec, want) {
		t.Errorf("문서 표 머리가 다르다 — 바람 %s", want)
	}
	var src strings.Builder
	fs, _ := os.ReadDir(".")
	for _, f := range fs {
		if strings.HasSuffix(f.Name(), "_test.go") {
			b, _ := os.ReadFile(f.Name())
			src.Write(b)
		}
	}
	for _, r := range table {
		if row := "| " + r.state + " | " + strings.Join(r.cells[:], " | ") + " |"; !strings.Contains(sec, row) {
			t.Errorf("문서 표에 이 줄이 없다:\n%s", row)
		}
		for i, c := range r.cells {
			for _, f := range strings.Split(c, "`")[1:] {
				if strings.HasPrefix(f, "Test") && !strings.Contains(src.String(), "\nfunc "+f+"(t *testing.T)") {
					t.Errorf("%s × %s: 시험 %s 가 없다", r.state, events[i], f)
				}
			}
		}
	}
}

// ⑤ 착지 중 병합기 재시작(바퀴마다 새 일꾼 — 두 바퀴를 새로 띄움) → 이어받아 그 실행 하나만 판정(다시 띄우지 않음·두 번 push 안 함)
func TestLandFlyRestartLandsOnce(t *testing.T) {
	s, runs := flyFx(t)
	s.sub(1000000001, "a", false)
	s.roundT(1)
	m0 := s.mainSHA()
	s.roundT(1)
	s.roundT(1)
	if n := s.lines(s.dir + "/idle/held.log"); len(n) != 1 || s.mainSHA() != m0 {
		t.Fatalf("⑤ 다시 띄움: %v", n)
	}
	s.release()
	s.roundT(1)
	s.roundT(1)
	if !s.onMain("a.txt") || len(runs()) != 1 || len(jrows(t, "착지")) != 1 || len(s.lines(s.dir+"/idle/held.log")) != 1 {
		t.Fatalf("⑤ 한 번만: 실행 %v\n%s", runs(), jdump())
	}
	if n := s.git(s.seed, "--git-dir="+s.origin, "rev-list", "--count", m0+"..main"); n != "1" {
		t.Fatalf("⑤ main에 a 하나: %s", n)
	}
}

// ⑥ 손잡이 merger_land_async 0 → 옛 동기 길: 바퀴가 착지 끝까지 기다리고 같은 바퀴에 판정(착지 중 기록 없음)
func TestLandFlyKnobOffWaits(t *testing.T) {
	s, runs := flyFx(t)
	t.Setenv("HC_LANE_MERGER_LAND_ASYNC", "0")
	s.sub(1000000001, "a", false)
	done := make(chan struct{})
	go func() { defer close(done); s.round(1) }()
	for i := 0; i < 400; i++ {
		if _, err := os.Stat(s.dir + "/idle/held.args"); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("⑥ 손잡이 0인데 바퀴가 착지를 기다리지 않음")
	default:
	}
	if s.flyFile() {
		t.Fatal("⑥ 옛 길은 착지 중 기록을 쓰지 않는다")
	}
	s.release()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("⑥ 풀어 준 뒤에도 바퀴가 안 끝남")
	}
	if !s.onMain("a.txt") || len(runs()) != 1 || len(jrows(t, "착지")) != 1 {
		t.Fatalf("⑥ 같은 바퀴에 판정: %v\n%s", runs(), jdump())
	}
}
