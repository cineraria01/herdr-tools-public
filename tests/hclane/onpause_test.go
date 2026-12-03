package hclane_test

// ht-lane-on-respects-pause(2026-12-03): `hc-lane --on <기계>`도 상황판의 받기 상태(손잡이 pause@<기계> — 1 「이번 일까지만」·2 「뺌」)를 거른다.
// 지휘가 rh-drift를 「이번 일까지만」인 chw-wsl에 --read로 직접 띄운 일 뒤 — 대기열(hc-fill machHold)은 거르는데 직접 띄우기는 안 걸렀다.
// 거절은 아무것도 만들기 전(작업 트리·읽기 사본·임대·터미널 없음), 종료 2, stderr 한 줄에 기계·상태·푸는 법. 대기열이 띄우는 것(HC_LANE_FILL=1 —
// hc-fill이 이미 판정, 같은 기계 감사·병합 검증 포함)·--dry-run·--print-steps·--on 없는 로컬 띄우기는 그대로

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLaunchOnRespectsPause(t *testing.T) {
	withK(t, func(k *K) {
		conf := func(lines ...string) { // 손잡이 설정 파일(정해 둔 값 층)
			write(t, filepath.Join(k.T, ".config/herdr-tools/knobs.tsv"), strings.Join(lines, "\n")+"\n")
		}
		// 손잡이 저장 파일(실행 중 조정 — 상황판·hc-fill machine이 쓰는 층): 이름 값 누가 왜 언제 언제까지 고정
		store := func(lines ...string) {
			write(t, filepath.Join(k.T, ".local/state/herdr-ops/knobs.tsv"),
				"# herdr-tools 손잡이(hc-fill knob) — 이름\t값\t누가\t왜\t언제(초)\t언제까지(초|-)\t고정(1|0)\n"+strings.Join(lines, "\n")+"\n")
		}
		now := time.Now().Unix()
		// nothing: 이번 실행이 터미널(hc run)·임대(lease_core)·작업 트리·읽기 사본을 하나도 안 만들었다
		nothing := func(name string) bool {
			return !k.has("run") && !k.has("hc-lane-lease") && !exists(k.R+".wt/"+name) && !exists(filepath.Join(k.T, ".hctmp.noindex"))
		}
		refused := func(m, word string) bool {
			e := k.errf()
			return k.rc == 2 && strings.Count(strings.TrimRight(e, "\n"), "\n") == 0 && strings.Contains(e, m) && strings.Contains(e, "「"+word+"」") &&
				strings.Contains(e, "pause@"+m) && strings.Contains(e, "받는 중") && strings.Contains(e, "hc-fill machine "+m+" --resume")
		}

		conf("pause@w1 1")
		k.mk("p1")
		os.Remove(k.HCLOG)
		k.run("--name", "pz-1", "--on", "w1", "--repo", k.R, "--", "claude", "-p", "일")
		k.check("이번 일까지만(설정 파일 pause@w1 1): 쓰기 레인 --on w1 거절(종료 2, 한 줄에 기계·상태·푸는 법)", refused("w1", "이번 일까지만") && nothing("pz-1"))
		os.Remove(k.HCLOG)
		k.run("--read", "--name", "pz-r", "--on", "w1", "--repo", k.R, "--", "claude", "-p", "감사")
		k.check("이번 일까지만: --read 레인도 거절(읽기 사본 없음)", refused("w1", "이번 일까지만") && nothing("pz-r"))

		conf()
		store(fmt.Sprintf("pause@w2\t2\tweb:mac\t시험\t%d\t-\t0", now))
		os.Remove(k.HCLOG)
		k.run("--name", "pz-2", "--on", "w2", "--repo", k.R, "--", "claude", "-p", "일")
		k.check("뺌(실행 중 조정 pause@w2 2): 쓰기 레인 거절", refused("w2", "뺌") && nothing("pz-2"))
		os.Remove(k.HCLOG)
		k.run("--read", "--name", "pz-2r", "--on", "w2", "--repo", k.R, "--", "claude", "-p", "감사")
		k.check("뺌: --read 레인도 거절", refused("w2", "뺌") && nothing("pz-2r"))

		// 거르지 않는 것
		k.run("--dry-run", "--name", "pz-d", "--on", "w2", "--repo", k.R, "--", "claude", "-p", "일")
		k.check("--dry-run은 아무것도 안 띄우니 그대로(종료 0)", k.rc == 0 && !exists(k.R+".wt/pz-d"))
		k.run("--print-steps", "--name", "pz-s", "--on", "w2", "--repo", k.R)
		k.check("--print-steps도 그대로(종료 0)", k.rc == 0 && strings.Contains(k.out, "착지·정리"))
		k.mk("p2")
		k.runE([]string{"HC_LANE_FILL=1"}, "--name", "pz-f", "--on", "w2", "--repo", k.R, "--", "claude", "-p", "일")
		k.check("대기열이 띄우는 것(HC_LANE_FILL=1 — hc-fill이 이미 판정)은 그대로 띄움", k.rc == 0 && k.has("run"))
		k.mk("p3")
		k.run("--name", "pz-3", "--on", "w3", "--repo", k.R, "--", "claude", "-p", "일")
		k.check("받는 중인 다른 기계(w3)는 띄움", k.rc == 0 && k.has("run"))
		store(fmt.Sprintf("pause@w2\t2\tweb:mac\t시험\t%d\t%d\t0", now-120, now-60))
		k.mk("p4")
		k.run("--name", "pz-4", "--on", "w2", "--repo", k.R, "--", "claude", "-p", "일")
		k.check("기한이 지난 조정은 안 먹음 — 띄움", k.rc == 0 && k.has("run"))
		store(fmt.Sprintf("pause@w2\t0\tweb:mac\t받기\t%d\t-\t0", now))
		conf("pause@w2 1")
		k.mk("p5")
		k.run("--name", "pz-5", "--on", "w2", "--repo", k.R, "--", "claude", "-p", "일")
		k.check("상황판 「받는 중」(실행 중 조정 0)이 설정 파일 1보다 앞선다 — 띄움(hc-fill machHold와 같은 차례)", k.rc == 0 && k.has("run"))

		// --on 없는 로컬 띄우기는 범위 밖(지휘 기계 자신의 일) — 그대로
		write(t, filepath.Join(k.T, ".config/herdr-tools/hc-fill.tsv"), "local\there\n")
		store()
		conf("pause@here 1")
		k.mk("p6")
		k.run("--name", "pz-6", "--repo", k.R, "--", "claude", "-p", "일")
		k.check("--on 없는 로컬 띄우기는 그대로", k.rc == 0 && k.has("run"))
	})
}
