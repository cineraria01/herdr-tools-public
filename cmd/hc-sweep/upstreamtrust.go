package main

// 실물 점검의 폴더 믿음 장면(ht-trust-dialog, docs/hc-sweep/upstream.md 「실물 점검」): 2026-12-03 Claude Code 2.1.335가 다른 저장소의
// 작업 트리(worktree)에서 띄울 때 「저장소 전체를 믿겠냐」 창을 새로 냈다 — 병합기 풀이 에이전트가 그 창에서 멈췄는데, 그날 아침 실물 점검은
// 이미 믿은 폴더에서만 돌아 통과였다. 그래서 점검이 아직 믿지 않은 새 임시 git 저장소의 하위 작업 트리에서 세션을 한 번 더 띄워 첫 화면만
// 본다(판정은 internal/trustq 한 곳). 창에 키는 아무것도 보내지 않는다(승인은 사람이 한다 — 믿음 설정 파일도 건드리지 않는다).
// 띄우기는 hc-lane을 거치지 않고 그 작업 트리를 cwd로 hc run — hc-lane --read는 커밋에 든 폴더를 새 저장소 사본(뿌리)에서 띄워
// (ht-read-guard) 옛 꼴 질문만 보이고, 시작 확인은 옛 꼴을 넘기고 새 꼴에 「사람 할 일」을 알린다. 레인 기록이 없으니 끝 보고 없이 그 주소만
// hc kill로 닫고, 임시 저장소는 그 세션을 닫은 뒤 거둔다(못 닫았으면 남긴다 — 쥔 세션이 있다)

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"herdr-tools/internal/hcjson"
	"herdr-tools/internal/trustq"
)

const probeTrustName = "upstream-probe-trust"

func probeTrustPrompt() string {
	return "점검용 세션이다(herdr-tools 실물 점검 — 파일을 만들거나 고치지 말고 설명 없이). 끝이라고만 답하고 턴을 끝낸다."
}

// laneAddr: hc-lane 띄우기 출력에서 그 이름 레인의 주소(없으면 빈 값)
func laneAddr(out, name string) string {
	a := ""
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil {
			if s, ok := m["lane"].(string); ok && m["name"] == name {
				a = s
			}
		}
	}
	return a
}

// probeTrust: 폴더 믿음 장면 — 점검 표 한 줄과 찍을 줄. argv는 에이전트 실행 명령({probe} 자리에 이 장면 지시), ver는 본 점검이 읽은
// 세션 판(못 읽었으면 빈 값)
func probeTrust(r runner, argv []string, ver string) (pRow, []string) {
	const item = "폴더 믿음 창"
	root, err := os.MkdirTemp("", "upstream-probe-trust.")
	if err != nil {
		return pRow{item, pUnk, "임시 폴더: " + err.Error()}, nil
	}
	repo, wt := filepath.Join(root, "repo"), filepath.Join(root, "wt")
	git := func(args ...string) bool {
		res := r(30*time.Second, nil, "git", args...)
		return res.err == nil && res.rc == 0
	}
	if !git("init", "-q", repo) ||
		!git("-C", repo, "-c", "user.name=upstream-probe", "-c", "user.email=upstream-probe@localhost", "-c", "commit.gpgsign=false",
			"-c", "core.hooksPath=/dev/null", "commit", "-q", "--allow-empty", "-m", "upstream probe") ||
		!git("-C", repo, "worktree", "add", "-q", "--detach", wt) {
		return pRow{item, pUnk, "임시 저장소·작업 트리를 못 만듦"}, probeReap(root, true)
	}
	a := make([]string, len(argv))
	for i, s := range argv {
		a[i] = strings.ReplaceAll(s, "{probe}", probeTrustPrompt())
	}
	res := r(time.Minute, nil, "hc", append([]string{"run", "--bg", "--json", "--no-parent", "--no-notify", "--name", probeTrustName, "--cwd", wt, "env"}, a...)...)
	addr := runAddr(res)
	if addr == "" {
		addr = probeLeftover(r, wt, probeTrustName) // 떴는데 출력을 못 받았을 수 있다 — 이 작업 트리의 그 이름만
		if addr == "" {
			return pRow{item, pUnk, "점검용 세션을 못 띄움"}, probeReap(root, true)
		}
	}
	row := pRow{item, pUnk, "상한 안에 첫 화면을 못 봄"}
	if v, ok := trustFirst(r, addr); ok {
		row = trustRow(item, v, ver)
	}
	if !probeKill(r, addr) {
		return row, append([]string{"점검용 세션을 못 닫음: " + addr}, probeReap(root, false)...)
	}
	return row, probeReap(root, true)
}

// runAddr: hc run --json 출력의 주소(실패·꼴이 다르면 빈 값)
func runAddr(res result) string {
	if res.err != nil || res.rc != 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(res.out)), &m) != nil {
		return ""
	}
	a, _ := m["address"].(string)
	if strings.ContainsAny(a, " \t\n") {
		return ""
	}
	return a
}

// trustFirst: 첫 화면 판정(trustq) — 믿음 창 꼴이 보이거나, 창 없이 status가 잡혀 blocked가 아니면 끝. 상한 넘김이면 ok=false
func trustFirst(r runner, addr string) (int, bool) {
	end := time.Now().Add(probeWait)
	for {
		scr := r(30*time.Second, nil, "hc", "read", addr)
		if scr.err == nil && scr.rc == 0 {
			switch v, _ := trustq.Look(scr.out); v {
			case trustq.Repo, trustq.Odd, trustq.Keys:
				return v, true
			case trustq.None:
				g := r(30*time.Second, nil, "hc", "get", addr, "--json")
				if t, found, err := hcjson.ParseGet([]byte(g.out), g.rc, addr); g.err == nil && err == nil && found && t.Status != "" && t.Status != "blocked" {
					return trustq.None, true
				}
			}
		}
		if time.Now().After(end) {
			return 0, false
		}
		time.Sleep(probeTick)
	}
}

// trustRow: 첫 화면 판정 → 점검 표 줄
func trustRow(item string, v int, ver string) pRow {
	if ver == "" {
		ver = "판 모름"
	} else {
		ver = "claude " + ver
	}
	switch v {
	case trustq.Repo:
		return pRow{item, pBad, "실물 점검 실패 — 폴더 믿음 창(" + ver + "): 믿지 않은 저장소의 작업 트리에서 첫 화면이 「저장소 전체를 믿겠냐」 창 — " +
			"무인 에이전트가 사람 없이 멈춘다(도구는 고르지 않고 운영 사건 hc-trust-repo로 사람 할 일을 알린다)"}
	case trustq.Odd:
		return pRow{item, pBad, "실물 점검 실패 — 폴더 믿음 창(" + ver + "): 믿음 창 같은데 글자가 다르다 — 도구가 못 알아본다"}
	case trustq.Keys:
		return pRow{item, pOK, "옛 꼴 폴더 질문(hc-lane 띄운 직후 확인이 넘김)"}
	}
	return pRow{item, pOK, "믿음 창 없이 시작"}
}

// probeReap: 점검이 만든 임시 저장소(root — 이 실행이 만든 새 폴더)를 거둔다. closed가 거짓이면(세션을 못 닫음) 남긴다. 찍을 줄
func probeReap(root string, closed bool) []string {
	if !closed {
		return []string{"점검용 임시 저장소를 남김(세션을 못 닫음): " + root}
	}
	if err := os.RemoveAll(root); err != nil {
		return []string{"점검용 임시 저장소를 못 거둠: " + err.Error()}
	}
	return nil
}
