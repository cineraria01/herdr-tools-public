package main

// 동료 위임 임대의 리드 표식 — peer ask·spawn --allow-write가 같은 기계의 쓰기 동료에 HC_PEER_OWNER_PID·HC_PEER_OWNER_START·
// HC_PEER_OWNER_TERM을 준다. 편집 가드(herdr-hooks cotenant-guard)는 그 pid가 살아 있고 ps lstart가 같을 때만 동료 임대 줄
// 8·9칸에 리드를 적고, 그 리드만 동료의 미커밋 작업물을 자기 것으로 읽어 Edit·git add·commit한다(형제 동료·외부 세션은 그대로 막힘).
// 리드 pid는 편집 가드가 리드의 임대 주인으로 적는 pid(훅의 부모 = 에이전트 CLI 프로세스)와 같아야 한다(docs/hc-lane/peer.md)

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/proc"
)

// peerOwnerKeys: 리드 표식 환경 이름 — 부른 쪽에 이미 있으면(동료 안에서 다시 부름) 최상위 리드를 그대로 넘긴다
var peerOwnerKeys = []string{"HC_PEER_OWNER_PID", "HC_PEER_OWNER_START", "HC_PEER_OWNER_TERM"}

// peerAgentComm: 조상 가운데 리드로 읽을 에이전트 CLI 실행 이름(ps comm 마지막 경로 조각). Claude는 실행 파일 이름이 판 번호일 수
// 있어(맥) CLAUDE_PID로 찾는다. 안티그레비티 데스크톱 상주 서버(language_server)는 여러 대화를 띄워 리드가 될 수 없다
var peerAgentComm = map[string]bool{"claude": true, "codex": true, "agy": true, "antigravity-cli": true, "grok": true, "cursor-agent": true}

const peerOwnerMaxUp = 16 // 조상을 이만큼까지만 거슬러 오른다

// peerPS: pid의 부모 pid와 실행 이름(LC_ALL=C /bin/ps -o ppid=,comm= -p) — 시험이 바꾼다
var peerPS = func(pid int) (int, string, bool) {
	o, err := proc.OutputMax(peerPSCmd("ppid=,comm=", pid), 5*time.Second)
	if err != nil {
		return 0, "", false
	}
	line, _, _ := strings.Cut(string(o), "\n")
	line = strings.TrimSpace(line)
	f := strings.Fields(line)
	if len(f) < 2 {
		return 0, "", false
	}
	pp, err := strconv.Atoi(f[0])
	if err != nil {
		return 0, "", false
	}
	return pp, strings.TrimSpace(line[len(f[0]):]), true // 맥 comm은 전체 경로라 공백이 들 수 있다
}

// peerLstart: pid의 시작 시각 — 편집 가드 psLstart와 같은 꼴(LC_ALL=C TZ=UTC /bin/ps -o lstart=, 공백 정규화). 모르면 빈 값
var peerLstart = func(pid int) string {
	o, err := proc.OutputMax(peerPSCmd("lstart=", pid), 5*time.Second)
	if err != nil {
		return ""
	}
	return strings.Join(strings.Fields(string(o)), " ")
}

func peerPSCmd(cols string, pid int) *exec.Cmd {
	c := exec.Command("/bin/ps", "-o", cols, "-p", strconv.Itoa(pid))
	c.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC")
	return c
}

// peerOwnerVars: 쓰기 동료에 줄 리드 표식(KEY=값 목록). env에 HC_PEER_OWNER_PID·START가 이미 있으면 그 셋을 그대로(덮지 않음),
// 없으면 이 프로세스의 조상에서 리드 에이전트를 찾아 pid·시작 시각·HC_TERMINAL_ID. 못 찾으면 빈 목록 — 위임 없음(리드가 동료
// 작업물을 남 것으로 읽어 막힐 뿐 남의 파일을 넘겨주지는 않는다)
func peerOwnerVars(env []string) []string {
	m := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	if m["HC_PEER_OWNER_PID"] != "" && m["HC_PEER_OWNER_START"] != "" {
		var out []string
		for _, k := range peerOwnerKeys {
			if v, ok := m[k]; ok {
				out = append(out, k+"="+v)
			}
		}
		return out
	}
	lead := peerLeadPID(os.Getppid(), m["CLAUDE_PID"])
	if lead <= 1 {
		return nil
	}
	st := peerLstart(lead)
	if st == "" {
		return nil
	}
	return []string{"HC_PEER_OWNER_PID=" + strconv.Itoa(lead), "HC_PEER_OWNER_START=" + st, "HC_PEER_OWNER_TERM=" + m["HC_TERMINAL_ID"]}
}

// peerLeadPID: from부터 조상을 거슬러 처음 만나는 에이전트 — CLAUDE_PID(Claude Code가 도구 셸에 주는 자기 pid)와 같은 pid, Claude
// 세션 등록부(<설정>/sessions/<pid>.json — 편집 가드가 임대 주인을 읽는 곳, MCP 서버에는 CLAUDE_PID가 없다)에 있는 pid, 실행
// 이름이 peerAgentComm인 것. 없으면 0
func peerLeadPID(from int, claudePID string) int {
	cfg := os.Getenv("CLAUDE_CONFIG_DIR")
	if cfg == "" {
		cfg = filepath.Join(os.Getenv("HOME"), ".claude")
	}
	for pid, i := from, 0; pid > 1 && i < peerOwnerMaxUp; i++ {
		if s := strconv.Itoa(pid); s == strings.TrimSpace(claudePID) {
			return pid
		} else if _, err := os.Stat(filepath.Join(cfg, "sessions", s+".json")); err == nil {
			return pid
		}
		pp, comm, ok := peerPS(pid)
		if !ok {
			return 0
		}
		if peerAgentComm[filepath.Base(comm)] {
			return pid
		}
		pid = pp
	}
	return 0
}
