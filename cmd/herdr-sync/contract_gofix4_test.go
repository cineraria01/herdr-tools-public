package main

// herdr-sync 계약 시험 18: 재감사 바퀴 3(gofix4-sync) — 원격 sh 띄우기 실패의 까닭(ops/R-3A13), 나무 모음 도중 SIGKILL(ops/R-3A22),
// --pull 원격 전송 255(ops/R-3A23). 실제 herdr-sync 진입점으로 본다

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	ct "herdr-tools/internal/clitest"
	"herdr-tools/internal/proc"
)

// fakeTarStall: 진짜 tar를 감싼다. FAKE_TAR_STALL=<파일>이고 목록(-T)이 맥 모음 나무 목록(mc<n>)이면 묶음 40960바이트만 내고
// 시작 표식(<파일>에 자기 pid)을 적은 뒤 시험이 끌 때까지 멈춘다(exec sleep — 같은 pid). 그 밖은 진짜 tar 그대로.
// 멈춤은 시험이 끄는 사건으로 끝난다 — 예전 「sleep 30」은 부하 속에서 시험이 끄기 전에 스스로 끝나 묶음이 닫혔다(2026-12-03 ht-backlog-lane-1203 6번)
const fakeTarStall = `#!/bin/sh
list= prev=
for a; do [ "$prev" = -T ] && list=$a; prev=$a; done
if [ -n "${FAKE_TAR_STALL-}" ]; then case ${list##*/} in mc[0-9]*)
  REALTAR "$@" | head -c 40960; echo $$ > "$FAKE_TAR_STALL"; exec sleep 86400 ;; esac; fi
exec REALTAR "$@"
`

func (s *sx) gofix4() {
	T, M, W1 := s.T, s.MAC, s.W1
	s.run()
	s.ok("gofix4 앞: 깨끗하게 끝남", s.r.RC == 0)

	// ht-machine-os: 「sh 없음 — 건너뜀」은 기계 OS 등록부(internal/machineos)가 Windows라 할 때뿐 — 오류 글은 보지 않는다. hc 띄우기 실패 글이
	// 무엇이든(부재 os error 2 포함 — 옛 판은 이것만 건너뜀으로 짐작했다, ops/R-3A13) 등록부에 Windows가 아니면 연결 실패(종료 1)다
	reg := M + "/.local/state/herdr-tools/machine-os.tsv"
	reg0, regErr := os.ReadFile(reg)
	for _, e := range []string{"Resource temporarily unavailable (os error 35)", "Too many open files (os error 24)", "Permission denied (os error 13)", "No such file or directory (os error 2)"} {
		s.put(W1+"/SPAWN", e)
		s.run("--check")
		s.ok("sh 띄우기 실패 「"+e+"」: --check 종료 1, 다름 (연결)", s.r.RC == 1 && s.has("w1: 다름 (연결)") && !s.contains("w1: 건너뜀"))
		s.run("--pull", "w1:.claude/docs/a.md")
		s.ok("sh 띄우기 실패 「"+e+"」: --pull은 연결 실패로 멈춘다", s.r.RC != 0 && s.contains("w1 연결 실패") && !s.contains("건너뜀 (sh 없음"))
	}
	// ht-dfx-4498a2: --status도 같은 판정 — 띄우기 실패 꼴 오류인데 Windows로 등록되지 않은 기계는 「모름」(건너뜀 아님)
	s.run("--status")
	s.ok("띄우기 실패 꼴, 등록부에 Windows 아님: --status는 모름", s.has("w1: 모름 (닿지 않음·읽지 못함)") && !s.contains("w1: 건너뜀"))
	// 등록부가 Windows라 하면(hc 기계 id 그대로) 건너뜀 — 감사 atpg4my 중간 1: --status도 「건너뜀」 줄(「모름」이면 반쪽 배포 줄의 「판 모름」에 들었다)
	s.put(reg, "w1\tWindows\t\t1\n")
	s.run("--check")
	s.ok("등록부 Windows: 건너뜀, 종료 0", s.r.RC == 0 && s.has("w1: 건너뜀 (sh 없음 — Windows 등)"))
	s.run("--status")
	s.ok("등록부 Windows: --status는 건너뜀 줄", s.has("w1: 건너뜀 (sh 없음 — Windows 등)") && !s.contains("w1: 모름"))
	// hc 기계 id가 바뀌면(같은 이름의 다른 기계) 등록부를 믿지 않고 다시 묻는다 — 답이 없으면 모름 = 연결 실패
	s.put(reg, "w1\tWindows\told-id\t1\n")
	s.runEnv([]string{`HC_FAKE_MACHINES={"name":"w1","id":"new-id"},{"name":"lx"}`}, "--check")
	s.ok("등록부 Windows인데 id 바뀜: 다시 묻고 답 없음 → 다름 (연결)", s.r.RC == 1 && s.has("w1: 다름 (연결)") && !s.contains("w1: 건너뜀"))
	if regErr == nil {
		s.put(reg, string(reg0))
	} else {
		os.Remove(reg)
	}
	os.Remove(W1 + "/SPAWN")
	s.run("--check")
	s.ok("SPAWN 걷은 뒤: 같음", s.r.RC == 0 && s.has("w1: 같음"))

	// ops/R-3A23: --pull의 원격 전송이 255로 끝나면 가져오지 못했다고 알리고 종료 1, 맥 파일·개인 저장소 그대로
	k := ".agents/skills/alpha/SKILL.md"
	mac0, c0 := ct.Read(M+"/"+k), s.corigin("rev-parse", "main")
	s.put(W1+"/"+k, "alpha t255\n")
	s.runEnv([]string{"HC_FAKE_T255=w1"}, "--pull", "w1:"+k)
	s.ok("--pull 원격 전송 255: 종료 1, 「가져오지 못했다」, 맥·개인 저장소 그대로", s.r.RC == 1 && s.contains("가져오지 못했다") &&
		s.contains("보냄 255") && s.is(M+"/"+k, mac0) && s.corigin("rev-parse", "main") == c0 && !s.contains("맥 가져옴 "+k))
	s.run("--take", "w1:"+k)
	s.ok("--pull 255 뒤 --take: 되돌림", s.r.RC == 0 && s.is(W1+"/"+k, mac0))

	// ops/R-202·R-3A22: 나무 모음의 tar가 40960바이트를 낸 사이 herdr-sync를 SIGKILL — 저장소 최종 파일은 옛 값 그대로,
	// 다음 실행 두 번 종료 0·일지 없음·원격에 새 값
	big, rf := s.C+"/beta/big.md", T+"/conf/skills/claude/beta/big.md"
	s.put(big, "old big\n")
	s.run()
	s.ok("나무 모음 SIGKILL 앞: 옛 값을 모았다", s.r.RC == 0 && s.is(rf, "old big\n"))
	nb := string(bytes.Repeat([]byte("0123456789abcde\n"), 8192)) // 131072바이트
	s.put(big, nb)
	real, err := exec.LookPath("tar")
	if err != nil {
		s.t.Fatal(err)
	}
	ft, pidf := T+"/faketar", T+"/tarpid"
	s.putx(ft+"/tar", strings.Replace(fakeTarStall, "REALTAR", real, 2))
	os.Remove(pidf)
	c := exec.Command(s.sync)
	c.Env = append(os.Environ(), "PATH="+ft+":"+os.Getenv("PATH"), "FAKE_TAR_STALL="+pidf)
	if err := c.Start(); err != nil {
		s.t.Fatal(err)
	}
	for i := 0; i < 600 && !ct.Exists(pidf); i++ { // 시작 표식: 가짜 tar가 묶음을 내기 시작함
		time.Sleep(100 * time.Millisecond)
	}
	var tp int
	fmt.Sscanf(ct.Read(pidf), "%d", &tp)
	if tp == 0 {
		c.Process.Kill()
		c.Wait()
		s.t.Fatal("가짜 tar가 나무 모음에서 돌지 않았다")
	}
	// 받는 쪽 tar가 그 40960바이트를 어딘가(준비 폴더 또는 최종 경로)에 쓸 때까지
	wrote := func() bool {
		if !s.is(rf, "old big\n") {
			return true
		}
		fi, err := os.Stat(T + "/conf/.git/herdr-sync-stage/beta/big.md") // 준비 폴더 안은 나무 안 상대 경로(stage.go collectTree)
		return err == nil && fi.Size() > 0
	}
	stop := func() { // herdr-sync를 SIGKILL하고, 자기가 띄운 가짜 tar(sleep — 시험이 끌 때까지 멈춤)만 끈다
		c.Process.Kill()
		c.Wait()
		if p, err := os.FindProcess(tp); err == nil && proc.Alive(tp) {
			p.Kill()
		}
	}
	for i := 0; !wrote(); i++ { // 사건(받는 쪽이 씀)을 기다린다 — 못 보고 끄면 「도중 SIGKILL」을 보지 못한 채 통과한다
		if i == 600 {
			stop()
			s.t.Fatal("받는 tar가 묶음을 60초 지나도 쓰지 않았다")
		}
		time.Sleep(100 * time.Millisecond)
	}
	stop()
	s.ok("나무 모음 도중 SIGKILL: 저장소 최종 파일은 옛 값 그대로", s.is(rf, "old big\n"))
	s.waitOrphansGone(c.Process.Pid)
	jp := M + "/.local/state/herdr-sync/repo-journal.tsv"
	s.run()
	s.ok("SIGKILL 뒤 첫 실행 종료 0", s.r.RC == 0)
	s.run()
	s.ok("SIGKILL 뒤 둘째 실행도 종료 0, 일지 없음, 원격에 새 값", s.r.RC == 0 && !ct.Exists(jp) &&
		s.corigin("show", "main:skills/claude/beta/big.md") == strings.TrimSuffix(nb, "\n") && s.is(rf, nb))
}

// waitOrphansGone: 죽인 실행(pid)이 고아 기록에 적은 자식 무리의 우두머리가 다 사라질 때까지(좀비가 거둬질 때까지) 기다린다 — 여기
// 무리는 우두머리 하나뿐이다(받는 tar, 가짜 tar의 sleep — 그 진짜 tar·head는 이미 끝남).
// 가짜 tar(sleep)를 끄면 받는 tar는 EOF로 저절로 끝나지만, 그 사이(끝나는 중·launchd가 아직 안 거둔 좀비 — 무리 kill은 EPERM)에
// 다음 실행이 돌면 그 무리를 소유를 모르는 채 남은 것으로 세어 75로 미뤘다(2026-11-26 ht-flaky-contract-shards, 다시 돌기 14번).
// 실제 다음 실행은 몇 분 뒤라 무리가 이미 없다 — 시간 대신 그 조건을 기다린다
func (s *sx) waitOrphansGone(pid int) {
	d := proc.RecordDir()
	es, _ := os.ReadDir(d)
	for _, e := range es {
		f := strings.Split(ct.Read(filepath.Join(d, e.Name())), "\t")
		pg, _ := strconv.Atoi(e.Name())
		if pg <= 1 || len(f) < 3 || f[2] != strconv.Itoa(pid) {
			continue
		}
		for i := 0; proc.Alive(pg); i++ {
			if i == 600 {
				s.t.Fatalf("죽인 실행의 자식 무리 %d가 60초 지나도 남았다", pg)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
}
