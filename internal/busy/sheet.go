// Package busy: 기계마다 「지금 하는 일 한 장」(Sheet)과 그 한 장을 보는 바쁨 판정 하나(Busy).
//
// 2026-12-03 ht-busy-one-sheet(사용자 「쉬는중이라고 나오면서 90% … 맞지 않지 않나?」 → 「위와 비슷한 부분들 모두 조사후 수정」 → 구조안 「진행 (추천)」).
// 「이 기계가 바쁜가」의 정의가 도구마다 일곱 가지였다(조사 보고서 뿌리 가). 재는 길은 둘이다:
//   - 워커에서 재는 한가함 줄(Probe — `hc-lane merger --spec-idle` 한 줄 「load= cpus= verifies= gates=」). 병합기 검증 기계 고르기와
//     대기열 바퀴의 부하 조각(hc-fill loadSnip)이 같은 명령·같은 읽기(ParseProbe)로 받는다.
//   - 대기열 바퀴가 모으는 나머지(자리·대기열 밖·CPU·메모리·바탕 PC) — hc-fill이 한 장(Sheet)에 채운다.
package busy

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"herdr-tools/internal/verified"
	"herdr-tools/internal/workermac"
)

// Probe: 한 기계의 한가함 재기 — 1분 부하·코어 수·도는 저장소 검증 나무 수(Ver)·그 가운데 병합 검증(Gates — 추측 일꾼·착지 실행).
// GatesKnown 거짓 = 옛 판 꼴(gates 칸 없음)
type Probe struct {
	Load       float64
	Cpus       int
	Ver, Gates int
	GatesKnown bool
}

// String: --spec-idle 한 줄. 꼴은 옛 판 병합기·대기열이 읽는 그대로다 — 칸을 더하면 돌고 있는 옛 병합기가 모든 기계를 「모름」으로 읽는다
func (p Probe) String() string {
	s := fmt.Sprintf("load=%.2f cpus=%d verifies=%d", p.Load, p.Cpus, p.Ver)
	if p.GatesKnown {
		s += fmt.Sprintf(" gates=%d", p.Gates)
	}
	return s
}

// ParseProbe: --spec-idle 한 줄 → 재기. 꼴이 다르면 ok=false(모름) — 병합기(parseIdle)와 대기열(loadParse)이 이 하나로 읽는다
func ParseProbe(s string) (Probe, bool) {
	var p Probe
	f := strings.Fields(s)
	if len(f) != 3 && len(f) != 4 {
		return p, false
	}
	seen := map[string]bool{}
	for _, kv := range f {
		k, v, _ := strings.Cut(kv, "=")
		var err error
		switch k {
		case "load":
			p.Load, err = strconv.ParseFloat(v, 64)
		case "cpus":
			p.Cpus, err = strconv.Atoi(v)
		case "verifies":
			p.Ver, err = strconv.Atoi(v)
		case "gates":
			p.Gates, err = strconv.Atoi(v)
			p.GatesKnown = true
		default:
			return Probe{}, false
		}
		if err != nil || seen[k] {
			return Probe{}, false
		}
		seen[k] = true
	}
	ok := seen["load"] && seen["cpus"] && seen["verifies"] && p.Cpus > 0 && p.Load >= 0 && p.Load == p.Load && p.Ver >= 0 &&
		p.Gates >= 0 && p.Gates <= p.Ver
	if !ok {
		return Probe{}, false
	}
	return p, true
}

// Measure: 이 기계를 잰다(1분 부하·코어 수·ps의 검증 나무). 못 재면 ok=false
func Measure() (Probe, bool) {
	l, ok := workermac.Load1()
	if !ok {
		return Probe{}, false
	}
	o, err := exec.Command("ps", "-A", "-o", "pid=,ppid=,args=").Output()
	if err != nil {
		return Probe{}, false
	}
	return FromPS(string(o), os.Getpid(), l, runtime.NumCPU()), true
}

// FromPS: 「pid ppid args」 표와 부하·코어 수 → 재기(Measure의 계산 — 시험이 같은 입력으로 부른다)
func FromPS(ps string, self int, load float64, cpus int) Probe {
	n, g := VerifyCount(ps, self)
	return Probe{Load: load, Cpus: cpus, Ver: n, Gates: g, GatesKnown: true}
}

// gateMark: 병합 검증 나무의 뿌리 — 병합기가 띄운 추측 일꾼(--spec-verify)·착지 실행(--land-run)
func gateMark(args string) bool {
	f := strings.Fields(args)
	return slices.Contains(f, "--spec-verify") || slices.Contains(f, "--land-run")
}

// verifyMark: 검증 나무의 뿌리 표식 — 명령 줄에 검증 스크립트가 든 것, 또는 검증하는 동안 살아 있는 부모(추측 일꾼 --spec-verify,
// 착지 일꾼 --land-run, hc-lane land). 스크립트가 exec로 다른 실행 파일로 바뀌면 스크립트 경로가 명령 줄에서 사라져 부모로만 잡힌다
// (감사 atp3g05 중간 1). 레인이 스크립트 밖에서 바로 돌리는 무거운 시험·렌더(heavyMark)도 뿌리다.
// ponytail: hc-lane land는 rebase·push 동안도 센다 — 짧아서 그대로, 검증 등록부가 생기면 그것으로
func verifyMark(args string) bool {
	f := strings.Fields(args)
	if strings.Contains(args, verified.Script) || gateMark(args) || heavyMark(f) {
		return true
	}
	return len(f) > 1 && filepath.Base(f[0]) == "hc-lane" && f[1] == "land"
}

// heavyMark: 레인이 검증 스크립트 밖에서 바로 돌리는 무거운 시험·렌더의 뿌리(2026-12-03 ht-busy-sheet-users — 조사 J-3: 02:55 레인 검증 나무가
// CPU 220%인 워커를 병합기가 「검증 0」으로 골랐다). 실행 파일 이름과 첫 인자로만 본다(셸 껍데기 「zsh -c 'go test …'」는 아니고 그 자식이 뿌리).
// 짓기(go build)·가벼운 명령은 안 센다. 늘 떠 있는 감시 모드(watch 하위 명령·--watch…·test:watch)는 검증이 아니다(감사 atpfyf7 낮음 1).
// 실행기(node·python) 앞 플래그는 건너뛰고, uv run 뒤는 그 명령으로 본다. ponytail: 이름 목록 — 새 시험 도구는 여기 한 줄
// shortcut: 값을 따로 받는 실행기 플래그(node -r x)의 값은 건너뛰지 않는다, 그런 꼴이 운영에서 보이면 그때 플래그 표로
func heavyMark(f []string) bool {
	if len(f) == 0 {
		return false
	}
	arg := func(i int) string {
		if i < len(f) {
			return filepath.Base(f[i])
		}
		return ""
	}
	if len(f) > 1 && f[1] == "watch" || slices.ContainsFunc(f[1:], func(a string) bool {
		if a == "--watch" || a == "--watchAll" {
			return true
		}
		return (strings.HasPrefix(a, "--watch=") || strings.HasPrefix(a, "--watchAll=")) && !strings.HasSuffix(a, "=false")
	}) {
		return false
	}
	switch b := arg(0); b {
	case "ffmpeg", "xcodebuild", "pytest", "vitest", "jest":
		return true
	case "go", "bun", "cargo", "swift", "deno", "playwright":
		return arg(1) == "test"
	case "npm", "pnpm", "yarn":
		return arg(1) == "test" || arg(1) == "run" && strings.HasPrefix(arg(2), "test") && !strings.HasSuffix(arg(2), "watch")
	case "uv":
		if arg(1) != "run" {
			return false
		}
		i := 2
		for i < len(f) && strings.HasPrefix(f[i], "-") {
			i++
		}
		return heavyMark(f[i:])
	case "node", "python", "python3":
		i := 1
		for i < len(f) && strings.HasPrefix(f[i], "-") && f[i] != "-m" {
			i++
		}
		return arg(i) == "-m" && arg(i+1) == "pytest" || heavyMark(f[i:]) && arg(i) != "go"
	}
	return false
}

// roundMark: 병합기 바퀴(hc-merger --round · hc-lane merger --round) — 그 아래 검증(병합기 기계의 착지 hc-lane land)은 병합 갈래(K-1 셋째)
func roundMark(f []string) bool {
	switch {
	case len(f) > 1 && filepath.Base(f[0]) == "hc-merger":
		return f[1] == "--round"
	case len(f) > 2 && filepath.Base(f[0]) == "hc-lane":
		return f[1] == "merger" && f[2] == "--round"
	}
	return false
}

// VerifyCount: 「pid ppid args」 표에서 도는 검증 나무 수 — 표식 프로세스 가운데 조상에 표식이 없는 것만(껍데기와 그 자식은 하나).
// 재는 프로세스 self와 그 조상은 빼고 본다(바쁨 기다림 중인 추측 일꾼이 자신을 세지 않게). gates = 그 가운데 병합 검증 — 뿌리가 추측 일꾼·
// 착지 실행이거나 조상에 병합기 바퀴(roundMark — 병합기 기계에서 도는 착지)가 있는 것
func VerifyCount(ps string, self int) (n, gates int) {
	type pr struct {
		pp                int
		mark, gate, round bool
	}
	t := map[int]pr{}
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		pp, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil {
			continue
		}
		args := strings.Join(f[2:], " ")
		t[pid] = pr{pp, verifyMark(args), gateMark(args), roundMark(f[2:])}
	}
	mine := map[int]bool{}
	for p, n := self, 0; p > 1 && n < 256 && !mine[p]; p, n = t[p].pp, n+1 {
		mine[p] = true
	}
	for pid, x := range t {
		if !x.mark || mine[pid] {
			continue
		}
		root, gate := true, x.gate
		for p, k := x.pp, 0; p > 1 && k < 256; p, k = t[p].pp, k+1 {
			if t[p].mark && !mine[p] {
				root = false
				break
			}
			gate = gate || t[p].round
		}
		if root {
			n++
			if gate {
				gates++
			}
		}
	}
	return n, gates
}

// Sheet: 한 기계의 「지금 하는 일 한 장」 — 값마다 잰 때가 따로다(부하·검증은 바퀴의 부하 조각, CPU·메모리·바탕 PC는 2분마다 재는 수치 조각).
// 모름: 정수 -1, CPU -1, *OK 거짓, 잰 때 0
type Sheet struct {
	Lanes, Out int // 대기열이 띄운 살아 있는 쓰기 레인 수(제출된 레인 빼고)·대기열 밖 에이전트 수
	// 도는 검증 나무 — 레인 자신의 검증(VerLane: 레인 검증·hc-lane land)과 병합 검증(VerMerge: 추측·미리·착지 실행). VerOK 거짓 = 모름
	VerLane, VerMerge int
	VerOK             bool
	L1                float64 // 1분 부하·코어 수(LoadOK 거짓 = 모름)·잰 때
	Cores             int
	LoadOK            bool
	LoadAt            int64
	CPU               float64 // 이 기계 CPU %(-1 모름)·메모리 남음(바이트, -1 모름)·잰 때
	MemF              int64
	SysAt             int64
	// 바탕 PC(WSL이 도는 Windows — 2026-12-03 사용자 「재서 판정에만 쓰기」). Host 거짓 = 바탕 없음(WSL 아님). CPU % -1·디스크 -1 = 모름
	Host      bool
	HostCPU   float64
	HostDiskF int64
	// HotSince: 넘침(Over)이 이어진 시작(잰 때, 0 = 넘침 아님) — 부하 여유를 켠 기계의 이어짐 상태
	HotSince int64
}

// Per: 코어당 부하(모름이면 0 — LoadOK를 먼저 본다)
func (s Sheet) Per() float64 {
	if !s.LoadOK || s.Cores <= 0 {
		return 0
	}
	return s.L1 / float64(s.Cores)
}

// Ver: 도는 검증 나무 수(모름이면 0 — VerOK를 먼저 본다)
func (s Sheet) Ver() int { return s.VerLane + s.VerMerge }

// ProbeSheet: 한 기계의 재기(--spec-idle 한 줄) → 한 장(부하·검증 갈래, 잰 때 at). CPU·메모리·바탕은 모름 — 병합기 고르기(hc-merger
// pickState)·코어 업데이트(hc-core-relaunch)가 대기열 배치와 같은 Busy를 이 한 장으로 부른다. 옛 판 3칸 꼴(병합 갈래 모름)은 모두 레인 갈래
func ProbeSheet(p Probe, at int64) Sheet {
	s := Sheet{Lanes: -1, Out: -1, L1: p.Load, Cores: p.Cpus, LoadOK: p.Cpus > 0, LoadAt: at, VerOK: true, VerLane: p.Ver, CPU: -1, MemF: -1, HostCPU: -1, HostDiskF: -1}
	if p.GatesKnown {
		s.VerLane, s.VerMerge = p.Ver-p.Gates, p.Gates
	}
	return s
}
