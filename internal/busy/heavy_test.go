package busy

import (
	"strings"
	"testing"

	"herdr-tools/internal/verified"
)

// J-3: 레인이 검증 스크립트 밖에서 바로 돌리는 무거운 시험·렌더도 「검증 중」(레인 갈래)이다 — 12-03 02:55 한 워커는 레인의
// 검증 나무(node 51개)가 CPU 220%인데 병합기가 「검증 0」으로 골랐다. 시험 자식(go test가 띄운 .test)은 그 뿌리 하나로 센다
func TestVerifyCountLaneHeavy(t *testing.T) {
	ps := strings.Join([]string{
		"  100     1 /u/.local/bin/claude --model x",
		"  101   100 /bin/zsh -c source /u/.claude/shell-snapshots/s.sh && eval 'go test ./... -count=1'",
		"  102   101 go test ./... -count=1",
		"  103   102 /tmp/go-build1/b001/opsstate.test -test.count=1",
		"  110   100 /bin/zsh -c ffmpeg -y -i a.mov out.mp4",
		"  111   110 ffmpeg -y -i a.mov out.mp4",
		"  120   100 /opt/homebrew/bin/bun test",
		"  130   100 /usr/bin/python3 -m pytest -q",
		"  140   100 node /u/app/node_modules/.bin/vitest run",
		"  150   100 /bin/zsh -c git status",  // 가벼운 일 — 안 센다
		"  151   100 go build ./cmd/x",        // 짓기 — 안 센다(짧다)
		"  160     1 bash " + verified.Script, // 스크립트 검증(아래 go test는 그 나무)
		"  161   160 go test ./...",
	}, "\n")
	n, g := VerifyCount(ps, 999)
	if n != 6 || g != 0 {
		t.Fatalf("레인 무거운 일 5(go test·ffmpeg·bun test·pytest·vitest) + 검증 스크립트 1 = 6, 병합 0: n=%d g=%d", n, g)
	}
	if p := FromPS(ps, 999, 1, 8); p.String() != "load=1.00 cpus=8 verifies=6 gates=0" {
		t.Fatalf("줄 꼴은 옛 판 그대로: %q", p)
	}
}

// 감사 atpfyf7 낮음 1: 늘 떠 있는 감시 모드는 검증이 아니고, 실행기 앞 플래그·uv run 뒤의 시험은 검증이다 — 명령 줄 하나만으로 본다
func TestHeavyMarkWatchAndWrappers(t *testing.T) {
	for args, want := range map[string]bool{
		"vitest":                              true, // 비대화(레인 Bash)에서는 한 번 돈다
		"vitest run":                          true,
		"vitest --watch":                      false,
		"vitest watch":                        false,
		"jest --watch":                        false,
		"jest --watchAll":                     false,
		"jest --watch=false":                  true,
		"jest --watchAll=false":               true,
		"jest --watchman=false":               true,
		"jest --watchPathIgnorePatterns=dist": true,
		"pytest tests/watch":                  true,
		"npm run test:watch":                  false,
		"node /u/a/.bin/vitest --watch":       false,
		"node --max-old-space-size=4096 /u/a/.bin/vitest run": true,
		"python3 -u -m pytest -q":                             true,
		"uv run pytest -q":                                    true,
		"uv run --frozen pytest -q":                           true,
		"uv run --no-sync pytest":                             true,
		"uv run ruff check":                                   false,
		"node --inspect server.js":                            false,
	} {
		if got := heavyMark(strings.Fields(args)); got != want {
			t.Errorf("heavyMark(%q) = %v, 기대 %v", args, got, want)
		}
	}
}

// K-1 셋째: 병합기 기계의 착지 검증(hc-merger --round 아래 hc-lane land → 검증 스크립트)은 「병합」 갈래다 — 12-03 02:44~02:57 착지를
// 돌리는 그 기계가 「검증 1(병합 0)」으로 하는 일이 비었다
func TestVerifyCountMergerRoundLand(t *testing.T) {
	ps := strings.Join([]string{
		"  200     1 /u/.local/bin/hc-merger",
		"  201   200 /u/.local/bin/hc-merger --round 200 /u/q main /u/mj /u/mw /u/ml box 1",
		"  202   201 /u/.local/bin/hc-lane land main",
		"  203   202 bash " + verified.Script,
		"  300     1 /u/.local/bin/hc-lane land main", // 레인이 스스로 착지 — 레인 갈래
	}, "\n")
	n, g := VerifyCount(ps, 999)
	if n != 2 || g != 1 {
		t.Fatalf("병합기 바퀴 아래 착지 = 병합 1, 레인 착지 = 레인 1: n=%d g=%d", n, g)
	}
}

// 같은 재기 → 같은 한 장 → 같은 단계: 병합기 고르기(hc-merger pickState)와 대기열 배치(hc-fill busyLv)가 같은 ProbeSheet·Busy를 쓴다
func TestProbeSheetLevel(t *testing.T) {
	p, ok := ParseProbe("load=2.00 cpus=10 verifies=2 gates=1")
	if !ok {
		t.Fatal("꼴")
	}
	s := ProbeSheet(p, 500)
	if !s.LoadOK || s.LoadAt != 500 || !s.VerOK || s.VerLane != 1 || s.VerMerge != 1 || s.L1 != 2 || s.Cores != 10 || s.CPU != -1 {
		t.Fatalf("한 장: %+v", s)
	}
	if lv, why := Busy(s, Th{Load: 3, Now: 500}); lv != Verifying || why != "검증 2(레인 1 · 병합 1)" {
		t.Fatalf("검증 중: %v %q", lv, why)
	}
	old, _ := ParseProbe("load=2.00 cpus=10 verifies=2") // 옛 판 3칸 — 병합 갈래 모름이면 모두 레인 갈래로(검증 수는 앎)
	if s := ProbeSheet(old, 500); !s.VerOK || s.VerLane != 2 || s.VerMerge != 0 {
		t.Fatalf("옛 판: %+v", s)
	}
}
