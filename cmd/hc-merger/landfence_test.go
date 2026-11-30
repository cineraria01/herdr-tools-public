//go:build !windows

package main

// 착지 중의 펜스(ht-merger-fly-fence — 형식 검증 분석 MC-1·MC-2·T-1~4·CR-1·CR-3·CR-7). 원격의 착지 차례(refs/hc-merger/land/<기본>)가
// 사실이고 착지 중 기록(landrun)은 그 사본이다: 기록을 잃은 바퀴(쓰기 실패·띄운 뒤 죽음·일시 git 실패·끊김 뒤 차례 못 지움)도 일지를
// 버리지 않고 차례에서 착지 중을 다시 세워, 살아 있던 워커가 넣으면 그 바퀴가 판정(일지 「착지」 줄·레인 알림)한다.
// 틀은 flyFx(landawait_test.go — 워커 v1의 착지를 붙잡아 둠).

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func (s *sfx) jdir() string { return s.clone + "/.git/hc-merger" }

// claimSHA: 원격 착지 차례(없으면 빈 값)
func (s *sfx) claimSHA() string {
	o, _ := exec.Command("git", "--git-dir="+s.origin, "rev-parse", "-q", "--verify", landClaims+"main").Output()
	return strings.TrimSpace(string(o))
}

// gitFault: 병합기의 git 앞에 끼우는 가짜 — $GITFAULT/<이름> 파일이 있으면 그 호출만 실패시킨다
//   - revparse: 「rev-parse -q --verify <x>^」(착지 차례의 부모 읽기) 한 번 종료 128(일시 실패 — 없음 1이 아님)
//   - unclaim: 병합기의 차례 지우기(--atomic 없는 「push … origin :refs/hc-merger/land/main」) 종료 1 — 워커의 원자 착지 push는 그대로
func (s *sfx) gitFault() string {
	s.t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		s.t.Fatal(err)
	}
	dir := s.dir + "/gitfault"
	os.MkdirAll(dir, 0o777)
	w := fmt.Sprintf(`#!/bin/sh
if [ -f %[1]q/revparse ]; then case "$*" in "rev-parse -q --verify "*^) rm -f %[1]q/revparse; echo "fatal: 시험 일시 실패" >&2; exit 128;; esac; fi
if [ -f %[1]q/unclaim ]; then case " $* " in *" --atomic "*) ;; *" push "*" origin :%[2]smain "*) echo "시험: 차례 지우기 실패" >&2; exit 1;; esac; fi
exec %[3]q "$@"
`, dir, landClaims, real)
	if err := os.WriteFile(s.dir+"/bin/git", []byte(w), 0o777); err != nil {
		s.t.Fatal(err)
	}
	return dir
}

// landrunSet: 착지 중 기록의 n번째 줄(0 머리)을 고친다 — 머리 줄이면 그 칸(i)을
func (s *sfx) landrunSet(line, field int, v string) {
	s.t.Helper()
	p := s.jdir() + "/landrun"
	b, err := os.ReadFile(p)
	if err != nil {
		s.t.Fatalf("착지 중 기록 없음: %v", err)
	}
	ls := strings.Split(string(b), "\n")
	if line == 0 {
		h := strings.Fields(ls[0])
		h[field] = v
		ls[0] = strings.Join(h, " ")
	} else {
		ls[line] = v
	}
	os.WriteFile(p, []byte(strings.Join(ls, "\n")), 0o666)
}

func (s *sfx) landrunLine(n int) string {
	b, _ := os.ReadFile(s.jdir() + "/landrun")
	ls := strings.Split(string(b), "\n")
	if n >= len(ls) {
		return ""
	}
	return ls[n]
}

// landedOnce: a가 main에 한 번(제출 하나만)·일지 「착지」 한 줄·차례·착지 중 기록이 남지 않음
func (s *sfx) landedOnce(m0, what string) {
	s.t.Helper()
	if n := s.git(s.seed, "--git-dir="+s.origin, "rev-list", "--count", m0+"..main"); n != "1" || !s.onMain("a.txt") {
		s.t.Fatalf("%s: main에 a 한 번이어야(커밋 %s)\n%s", what, n, jdump())
	}
	if r := jrows(s.t, "착지"); len(r) != 1 || r[0][2] != "a" {
		s.t.Fatalf("%s: 일지 「착지」 줄 하나(a)가 있어야 — 넣었는데 기록이 빠짐(고아 착지)\n%s", what, jdump())
	}
	if s.claimSHA() != "" || s.flyFile() {
		s.t.Fatalf("%s: 차례 %q·착지 중 기록 %v 가 남음", what, s.claimSHA(), s.flyFile())
	}
	if _, err := os.Stat(s.jdir() + "/cur"); err == nil {
		s.t.Fatalf("%s: 일지(cur)가 남음", what)
	}
}

// T-4 · E1: 착지 중 기록을 못 씀 → 다음 바퀴는 차례에서 착지 중을 다시 세움(일지를 버리지 않음) → 붙잡힌 워커가 넣음 → 그 바퀴가 판정
func TestLandFenceSaveFail(t *testing.T) {
	s, runs := flyFx(t)
	s.sub(1000000001, "a", false)
	m0 := s.mainSHA()
	os.MkdirAll(s.jdir()+"/landrun.tmp/x", 0o777) // writeVia가 <기록>.tmp를 못 연다 — 쓰기 실패
	s.roundT(1)
	if s.flyFile() || s.claimSHA() == "" || len(runs()) != 0 {
		t.Fatalf("E1 준비: 기록 %v 차례 %q 실행 %v", s.flyFile(), s.claimSHA(), runs())
	}
	s.roundT(1) // 기록 없음·일지·차례 있음 — 옛 길: recover가 일지를 버리고 landPrep이 차례를 기다림
	if _, err := os.Stat(s.jdir() + "/cur"); err != nil {
		t.Fatalf("E1: 살아 있는 차례가 있는데 일지를 버림\n%s", jdump())
	}
	s.release() // 워커가 넣는다(차례 lease 그대로 — 넣으며 지움)
	s.roundT(1)
	s.roundT(1)
	if n := s.lines(s.dir + "/idle/held.log"); len(n) != 1 {
		t.Fatalf("E1: 다시 띄움 %v", n)
	}
	s.landedOnce(m0, "E1")
	if !strings.Contains(jdump(), "\t착지\t") {
		t.Fatal("E1: 레인 알림 줄")
	}
}

// E2: 워커를 띄운 뒤 기록을 쓰기 전에 병합기가 죽음(재시작) — 차례·일지만 남은 상태에서 새 병합기가 이어받는다. 두 번째 바퀴는 다시
// 세운 기록을 그대로 읽는다(또 세우지 않음). 옛 판이 남긴 상태(옛 동기 길이 기다리다 죽음 E0)와 같은 꼴
func TestLandFenceRestartBeforeSave(t *testing.T) {
	s, runs := flyFx(t)
	s.sub(1000000001, "a", false)
	m0 := s.mainSHA()
	s.roundT(1)
	cm := s.claimSHA()
	if cm == "" || !s.flyFile() {
		t.Fatal("E2 준비: 착지 중이어야")
	}
	os.Remove(s.jdir() + "/landrun") // 기록 쓰기 전에 죽음과 같은 상태
	s.roundT(1)
	if !s.flyFile() || s.claimSHA() != cm || len(runs()) != 0 {
		t.Fatalf("E2: 차례에서 착지 중을 다시 세워야: 기록 %v 차례 %q→%q\n%s", s.flyFile(), cm, s.claimSHA(), jdump())
	}
	if h := strings.Fields(s.landrunLine(0)); len(h) != 4 || h[0] != cm || h[1] != "v1" || s.landrunLine(1) != s.dir+"/v1" {
		t.Fatalf("E2: 다시 세운 기록은 차례 커밋 글(기계·경로) 그대로: %q / %q", s.landrunLine(0), s.landrunLine(1))
	}
	s.landrunSet(2, 0, s.dir+"/sentinel.log")
	s.roundT(1) // 두 번째 — 기록을 읽어 이어 감(다시 세우면 착지 로그 칸이 새 값)
	if s.landrunLine(2) != s.dir+"/sentinel.log" {
		t.Fatalf("E2: 두 번째 바퀴가 착지 중을 또 세움: %q", s.landrunLine(2))
	}
	s.release()
	s.roundT(1)
	if n := s.lines(s.dir + "/idle/held.log"); len(n) != 1 {
		t.Fatalf("E2: 다시 띄움 %v", n)
	}
	s.landedOnce(m0, "E2")
}

// T-3 · E3: 착지 중 바퀴의 rev-parse가 일시 실패(종료 1 아님) — 「안 맞음」으로 읽어 기록을 지우지 않고 쉰다
func TestLandFenceRevParseTransient(t *testing.T) {
	s, _ := flyFx(t)
	fd := s.gitFault()
	s.sub(1000000001, "a", false)
	m0 := s.mainSHA()
	s.roundT(1)
	if !s.flyFile() {
		t.Fatal("E3 준비: 착지 중이어야")
	}
	h0 := s.landrunLine(0)
	os.WriteFile(fd+"/revparse", nil, 0o666)
	s.roundT(1)
	if !s.flyFile() || s.landrunLine(0) != h0 {
		t.Fatalf("E3: 일시 git 실패로 착지 중 기록을 버림(남아 있어야): %q\n%s", s.landrunLine(0), jdump())
	}
	if _, err := os.Stat(s.jdir() + "/cur"); err != nil {
		t.Fatal("E3: 일지를 버림")
	}
	s.release()
	s.roundT(1)
	s.landedOnce(m0, "E3")
}

// E4 · 끊김 선언 뒤 돌아온 워커: 시간 넘김으로 끊김 → 차례 지우기 실패 → 기록을 지우지 않는다(다음 바퀴도 그 실행을 읽음). 그사이 워커가
// 넣으면 판정, 차례를 지운 뒤 돌아온 워커는 넣지 못한다(차례 lease)
func TestLandFenceUnclaimFails(t *testing.T) {
	s, runs := flyFx(t)
	fd := s.gitFault()
	s.sub(1000000001, "a", false)
	m0 := s.mainSHA()
	s.roundT(1)
	if !s.flyFile() {
		t.Fatal("E4 준비: 착지 중이어야")
	}
	os.WriteFile(fd+"/unclaim", nil, 0o666)
	s.landrunSet(0, 2, "1000") // 띄운 지 오래 — 시간 넘김(워커는 실제로 살아 있음)
	s.roundT(1)
	if !s.flyFile() || s.claimSHA() == "" {
		t.Fatalf("E4: 차례를 못 지웠는데 착지 중 기록을 지움: 기록 %v 차례 %q\n%s", s.flyFile(), s.claimSHA(), jdump())
	}
	s.roundT(1) // 옛 길: 기록이 없어 recover가 일지를 버림
	if _, err := os.Stat(s.jdir() + "/cur"); err != nil {
		t.Fatalf("E4: 차례가 남았는데 일지를 버림\n%s", jdump())
	}
	s.release() // 끊김을 두 번 선언했지만 워커는 살아 있었다 — 차례 lease가 그대로라 넣는다
	s.roundT(1)
	if len(runs()) != 1 {
		t.Fatalf("E4: 실행 %v", runs())
	}
	s.landedOnce(m0, "E4")
}

// E4 뒤 — 차례 지우기가 다음 바퀴에 성공 → 처음부터(다른 기계) · 늦게 돌아온 v1은 차례가 바뀌어 넣지 못한다(두 번 넣기 없음·쓰는 실행 하나)
func TestLandFenceLateWorkerAfterUnclaim(t *testing.T) {
	s, runs := flyFx(t)
	fd := s.gitFault()
	s.sub(1000000001, "a", false)
	m0 := s.mainSHA()
	s.roundT(1)
	cm := s.claimSHA()
	os.WriteFile(fd+"/unclaim", nil, 0o666)
	s.landrunSet(0, 2, "1000")
	s.roundT(1) // 끊김 — 차례 못 지움, 기록 둠
	os.Remove(fd + "/unclaim")
	s.roundT(1) // 끊김 — 차례 지움 → 일지로 판정(안 넣었음 → 처음부터)
	if s.claimSHA() != "" || s.flyFile() {
		t.Fatalf("E4: 차례 %q 기록 %v", s.claimSHA(), s.flyFile())
	}
	t.Setenv("LAND_HOLD", "")
	s.roundT(1) // v1은 이 맨 앞에서 뺌 — v2에서 착지
	if !s.onMain("a.txt") || s.claimSHA() != "" {
		t.Fatalf("E4: 다른 기계로 다시 착지: 실행 %v\n%s", runs(), jdump())
	}
	s.release() // 늦게 돌아온 v1(차례 cm) — 차례가 없어 착지하지 않는다
	if n := s.git(s.seed, "--git-dir="+s.origin, "rev-list", "--count", m0+"..main"); n != "1" {
		t.Fatalf("E4: 두 번 넣음(차례 %s): %s", first8(cm), n)
	}
	if r := runs(); len(r) != 2 || r[0] != "v2" || r[1] != "v1" { // 붙잡힌 v1은 풀어 줄 때 처음 돈다
		t.Fatalf("E4: 실행 %v", r)
	}
	if len(jrows(t, "착지")) != 1 {
		t.Fatalf("E4: 착지 한 줄\n%s", jdump())
	}
}

// 다시 세운 착지 중 × 워커 죽음 — 끊김 길(그 기계를 빼고 차례를 치우고 일지로 판정) → 다음 바퀴 다른 기계에서 한 번
func TestLandFenceRebuiltWorkerDies(t *testing.T) {
	s, runs := flyFx(t)
	s.sub(1000000001, "a", false)
	m0 := s.mainSHA()
	s.roundT(1)
	os.Remove(s.jdir() + "/landrun")
	s.vanish()
	s.roundT(1)
	if s.flyFile() || s.claimSHA() != "" || s.onMain("a.txt") {
		t.Fatalf("다시 세움 × 죽음: 끊김 길이어야 — 기록 %v 차례 %q\n%s", s.flyFile(), s.claimSHA(), jdump())
	}
	if l := landOnRows(t); len(l) != 2 || !strings.HasPrefix(l[1], "v1 착지 실행 끊김(결과 없이 끝남)") {
		t.Fatalf("끊김 줄: %q", l)
	}
	t.Setenv("LAND_HOLD", "")
	s.roundT(1)
	if r := runs(); len(r) != 1 || r[0] != "v2" {
		t.Fatalf("v2에서 한 번: %v", r)
	}
	s.landedOnce(m0, "다시 세움 × 죽음")
}

// 바깥 가정: 차례 커밋 글이 옛 꼴·깨짐이면 다시 세우지 않고 지금처럼(일지 정리 → landPrep이 「차례 꼴 모름」으로 기다림). 부모가 후보가
// 아닌 차례(다른 후보의 것)도 다시 세우지 않는다
func TestLandFenceClaimUnreadable(t *testing.T) {
	for _, c := range []struct{ name, msg string }{{"깨짐", "hc-merger-land 옛꼴"}, {"남의 부모", ""}} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := flyFx(t)
			s.sub(1000000001, "a", false)
			s.roundT(1)
			cm := s.claimSHA()
			os.Remove(s.jdir() + "/landrun")
			tree := s.git(s.clone, "rev-parse", cm+"^{tree}")
			par := s.git(s.clone, "rev-parse", cm+"^")
			msg := c.msg
			if msg == "" { // 글은 맞고 부모가 다른 커밋(기준)
				msg = s.git(s.clone, "log", "-1", "--format=%s", cm)
				par = s.mainSHA()
			}
			nc := s.git(s.clone, "commit-tree", tree, "-p", par, "-m", msg)
			s.git(s.clone, "push", "-q", "--force", "origin", nc+":"+landClaims+"main")
			s.roundT(1)
			// 다시 세우지 않음 — 지금처럼 일지 정리 → landPrep(깨짐: 「차례 꼴 모름」 기다림, 남의 부모: 그 터미널 없음 → 치우고 새 착지)
			if h := strings.Fields(s.landrunLine(0)); len(h) > 0 && h[0] == nc {
				t.Fatalf("%s: 그 차례로 착지 중을 다시 세움", c.name)
			}
			if c.msg != "" && (s.flyFile() || s.claimSHA() != nc) {
				t.Fatalf("%s: 차례 꼴 모름은 기다림(차례 그대로): 기록 %v 차례 %q", c.name, s.flyFile(), s.claimSHA())
			}
			if c.msg == "" && (!s.flyFile() || s.claimSHA() == nc) {
				t.Fatalf("%s: 남의 차례는 치우고 새 착지: 기록 %v 차례 %q\n%s", c.name, s.flyFile(), s.claimSHA(), jdump())
			}
		})
	}
}

// CR-7: 일지의 제출 기록 객체가 이 클론에 없으면(받기 전) recover가 쉬기만 하지 않고 받아서 정리한다
func TestLandFenceJournalMetaFetch(t *testing.T) {
	s := specFx(t)
	q, sha, meta, _ := s.submit(1000000001, "a", "보통") // 원격에만 있는 제출 기록(병합기 클론은 아직 안 받음)
	if exec.Command("git", "-C", s.clone, "cat-file", "-e", meta).Run() == nil {
		t.Skip("이미 받은 기록 — 시험 전제가 안 맞음")
	}
	os.MkdirAll(s.jdir(), 0o777)
	os.WriteFile(s.jdir()+"/cur", []byte("a "+s.mainSHA()+" "+sha+"\n"+q+" "+sha+" a "+meta+"\n"), 0o666)
	s.round(1)
	if _, err := os.Stat(s.jdir() + "/cur"); err == nil {
		t.Fatalf("CR-7: 제출 기록을 받지 않아 일지가 그대로(스스로 안 풀림)\n%s", jdump())
	}
}

// T-2 · CR-3: 착지 중 바퀴의 줄 미리 훑기는 착지 중 묶음을 건드리지 않는다 — 기준이 밖에서 움직여 a가 충돌해도 반송·풀이로 넘기지 않고
// (기준 m.B도 그대로) 착지 결과로 한 번만 판정한다
func TestLandFencePrescanSkipsFlight(t *testing.T) {
	s, _ := flyFx(t)
	s.sub(1000000001, "a", false)
	s.roundT(1)
	if !s.flyFile() {
		t.Fatal("T-2 준비: 착지 중이어야")
	}
	b0 := strings.Fields(s.landrunLine(0))
	s.git(s.seed, "checkout", "-q", "main")
	s.git(s.seed, "pull", "-q", "--rebase", "origin", "main")
	os.WriteFile(s.seed+"/a.txt", []byte("밖에서 바꿈\n"), 0o666) // a와 같은 파일 — a는 새 기준에서 충돌
	s.git(s.seed, "add", "-A")
	s.git(s.seed, "commit", "-qm", "outside a.txt")
	s.git(s.seed, "push", "-q", "origin", "main")
	s.roundT(1) // 착지 중 바퀴 — 줄 미리 훑기
	if s.has("refs/merge-failed/1000000001-a") || !s.has("refs/merge-queue/1000000001-a") {
		t.Fatalf("T-2: 넣는 중인 제출을 미리 훑기가 반송\n%s", jdump())
	}
	if _, err := os.Stat(s.jdir() + "/resolve/1000000001-a"); err == nil {
		t.Fatal("T-2: 넣는 중인 제출을 풀이로 넘김")
	}
	if !s.flyFile() || strings.Fields(s.landrunLine(0))[0] != b0[0] {
		t.Fatalf("T-2: 착지 중이 그대로여야: %q", s.landrunLine(0))
	}
	t.Setenv("HC_LANE_MERGER_CONFLICT", "reject")
	s.release() // 워커 착지가 새 기준에 rebase — 충돌(종료 3) → 착지 결과로 반송 한 번
	s.roundT(1)
	if !s.has("refs/merge-failed/1000000001-a") || s.flyFile() {
		t.Fatalf("T-2: 착지 결과(충돌)로 반송\n%s", jdump())
	}
	if r := jrows(t, "돌려보냄"); len(r) != 1 || strings.Contains(r[0][11], "미리 훑기") {
		t.Fatalf("T-2: 반송은 착지 결과 한 번(「차례 전」 아님):\n%s", jdump())
	}
	if b, _ := os.ReadFile(s.jdir() + "/landdead"); strings.Contains(string(b), "v1") {
		t.Fatalf("T-2: 착지 실패를 기계 죽음으로 셈: %s", b)
	}
}

// T-1: 쌓이지 않은 혼자 맨 앞(제출이 옛 기준 위)의 착지 중 바퀴가 뒤 무리 추측을 착지가 넣을 트리(기준 위에 얹은 맨 앞) 위에 짓는다 —
// 손잡이 0(옛 동기 길)과 착지 로그가 같다
func TestLandFenceSoloFrontBehindTree(t *testing.T) {
	logOf := func(async bool) string {
		s, _ := flyFx(t)
		t.Setenv("HC_LANE_MERGER_LAND_ASYNC", "1")
		if !async {
			t.Setenv("HC_LANE_MERGER_LAND_ASYNC", "0")
			t.Setenv("LAND_HOLD", "")
		}
		verified := map[string]bool{}
		drive := func(lane string) {
			held := 0
			for i := 0; i < 12 && !s.onMain(lane+".txt"); i++ {
				s.roundT(1)
				for _, d := range s.dispatched() {
					if !verified[d[1]] {
						verified[d[1]] = true
						s.verifyOn(d)
					}
				}
				if _, err := os.Stat(s.dir + "/idle/held.args"); err == nil {
					if held++; held > 1 { // 착지 중 바퀴를 한 번 돈 뒤에 풀어 준다
						s.release()
						held = 0
					}
				}
			}
		}
		s.sub(1000000001, "a", false)
		drive("a")
		// b·c는 옛 기준(a 전) 위 제출 — 맨 앞 b의 후보 가지는 제출 원본(쌓이지 않은 혼자), 착지 전 바퀴가 c 추측을 b를 기준 위에 얹은
		// 트리 위에 짓는다
		s.sub(1000000002, "b", false)
		s.sub(1000000003, "c", false)
		drive("c")
		if !s.onMain("c.txt") {
			t.Fatalf("async=%v: c까지 못 넣음\n%s", async, jdump())
		}
		return strings.Join(s.lines(s.landlog), " ")
	}
	sync := logOf(false)
	async := logOf(true)
	if sync != async {
		t.Fatalf("T-1: 착지 중 바퀴가 손잡이 0보다 퇴행 — 동기 %q · 비동기 %q", sync, async)
	}
	t.Logf("착지 로그 %q", strconv.Quote(sync))
}

// CR-2: 착지 중 표식이 빠지면(landMark 실패 등) 착지 중 바퀴가 다시 올린다 — 재제출 안내 계약(새 커밋 종료 2)이 착지 내내 선다
func TestLandFenceRemark(t *testing.T) {
	s, _ := flyFx(t)
	s.sub(1000000001, "a", false)
	s.roundT(1)
	mk := "refs/herdr/landing/1000000001-a"
	if !s.has(mk) {
		t.Fatal("CR-2 준비: 착지 중 표식")
	}
	s.git(s.seed, "push", "-q", "origin", ":"+mk) // 표식이 없는 착지 중(띄운 바퀴의 landMark 실패와 같은 상태)
	s.roundT(1)
	if !s.has(mk) || !s.flyFile() {
		t.Fatalf("CR-2: 착지 중 바퀴가 표식을 다시 올려야: 표식 %v 기록 %v", s.has(mk), s.flyFile())
	}
}

// CR-4: 착지 중 기록이 검증 길의 추측 아이디·기계를 싣는다(판정 일지 글이 손잡이 0과 같게). 옛 판 기록(네 줄)도 읽는다
func TestLandFenceFlightText(t *testing.T) {
	f := &flight{cm: strings.Repeat("c", 40), mach: "v1", path: "/x/v1", t0: 7, miss: 0, lgf: "/l.log", why: "통과", vid: "abcd1234", vmach: "v2"}
	g, ok := parseFlight(f.text())
	if !ok || *g != *f {
		t.Fatalf("되읽기: %+v %v", g, ok)
	}
	old, ok := parseFlight(strings.Repeat("c", 40) + " v1 7 0\n/x/v1\n/l.log\n직접\n")
	if !ok || old.why != "직접" || old.vid != "" || old.vmach != "" {
		t.Fatalf("옛 판 기록: %+v %v", old, ok)
	}
}

// CR-5: 착지 중 바퀴에 맨 앞 추측 일꾼이 끊기면 일지 다음 길은 「착지 중」(「모름 — 그 자리의 모름 길」이 아님)
func TestLandFenceDeadJournalFly(t *testing.T) {
	f := newFx(t)
	m := f.merger()
	m.b = []entry{{q: "refs/merge-queue/1000000001-a", s: strings.Repeat("a", 40), l: "a", m: "-"}}
	m.dead = []deadNote{{commit: strings.Repeat("d", 40), lanes: "a", why: "v1, 일꾼 터미널 없음", front: true}}
	m.deadJournal(specFly, 100)
	if n := jcount(jDead, "→ 착지 중(맨 앞은 착지 결과로 판정)"); n != 1 {
		t.Fatalf("CR-5: 일지 다음 길:\n%s", jdump())
	}
}

// T-5: 쉼 × 병합기 재시작 — 착지가 끝나 쉬는 병합기를 다시 띄워도(새 일꾼 두 바퀴) 착지 중을 세우거나 다시 착지하지 않는다
func TestLandFenceIdleRestart(t *testing.T) {
	s, runs := flyFx(t)
	t.Setenv("LAND_HOLD", "")
	s.sub(1000000001, "a", false)
	s.roundT(1)
	m1 := s.mainSHA()
	s.roundT(1)
	s.roundT(1)
	if !s.onMain("a.txt") || s.mainSHA() != m1 || len(runs()) != 1 || s.flyFile() || s.claimSHA() != "" || len(jrows(t, "착지")) != 1 {
		t.Fatalf("T-5: 쉼 그대로: 실행 %v 기록 %v 차례 %q\n%s", runs(), s.flyFile(), s.claimSHA(), jdump())
	}
}
