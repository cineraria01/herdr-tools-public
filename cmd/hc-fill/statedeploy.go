package main

// state의 배포 칸(2026-11-24 ops-state): 기계마다 「기록상」 깔린 판 — 배포 기계(deployTarget)의 herdr-sync 배포 기록(~/.local/state/herdr-sync/deploy.tsv,
// docs/herdr-sync/deploy.md)에서 그 기계 결과가 같음·씀인 마지막 줄의 범용 커밋 — 과 origin/main에서 밀린 커밋 수(범용 저장소에서
// git rev-list, fetch 없이 마지막으로 받은 origin/main 기준). 기계에 닿아 실제 바이너리를 보지 않는다(그건 herdr-sync --status) —
// 기록 뒤 기계에서 따로 바뀐 것은 여기서 안 보인다. 기록이 없거나 저장소를 못 읽으면 모름.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"herdr-tools/internal/opsstate"
	"herdr-tools/internal/proc"
)

// deployTarget: 배포 기계(herdr-sync가 돌아 배포 기록·표식이 있는 기계)와 그 기계의 범용 저장소. 설정 on-land 줄 가운데 herdr-sync를
// 부르는 줄(deployHold의 deploys와 같은 규칙)이 `… --on <기계> …`(hc exec --on)이면 그 기계, 아니면 이 기계. 저장소는 이 기계면
// HERDR_TOOLS_REPO, 아니면·없으면 설정 repo <그 줄 프로젝트(없으면 herdr-tools)> <배포 기계> 줄(없으면 빈 값 — 모름). 2026-11-30
// ht-ctl-coord-paths — 대기열을 제어 기계로 넘긴 뒤 배포가 지휘 기계에 남으면 이 기계 기록·박힌 저장소 경로로는 늘 「배포 기록 없음」이었다
func deployTarget() (host, repo string) {
	host, prj := LOCAL, "herdr-tools"
	for _, l := range confLines {
		if f := fields(l); len(f) >= 4 && f[0] == "on-land" && strings.Contains(restAfter(l, 3), "herdr-sync") {
			prj = f[2]
			if i := slices.Index(f, "--on"); i > 3 && i+1 < len(f) {
				host = f[i+1]
			}
			break
		}
	}
	if r := os.Getenv("HERDR_TOOLS_REPO"); r != "" && host == LOCAL {
		return host, r
	}
	return host, repoOf(prj, host)
}

// deployLog: 배포 기계의 배포 기록 줄들, 못 읽으면 빈 값과 까닭(stateDeploy·deployAt이 같은 길로)
func deployLog() ([]string, string) {
	host, _ := deployTarget()
	if host == LOCAL {
		b, ok := readFile(HOME + "/.local/state/herdr-sync/deploy.tsv")
		if !ok {
			return nil, "배포 기록 없음(herdr-sync deploy.tsv) — 이 기계에서 배포한 적 없음"
		}
		return lines(b), ""
	}
	out, rc := onm(nil, host, `[ -f "$d" ] || exit 3; cat "$d"`, "~/.local/state/herdr-sync/deploy.tsv")
	switch rc {
	case 0:
		return lines(out), ""
	case 3:
		return nil, "배포 기록 없음(herdr-sync deploy.tsv) — 배포 기계 " + host + "에서 배포한 적 없음"
	}
	return nil, "배포 기계 " + host + "의 배포 기록을 못 읽음(닿지 않음 — 모름)"
}

// gitAt: 배포 기계의 저장소에서 git(이 기계면 그대로, 아니면 hc exec). 저장소를 모르면 실패
func gitAt(host, repo string, a ...string) (string, int) {
	if repo == "" {
		return "", 1
	}
	if host == LOCAL {
		return run("git", append([]string{"-C", repo}, a...)...)
	}
	return onm(nil, host, `exec git -C "$d" "$@"`, append([]string{repo}, a...)...)
}

// deployMachine: 배포 기록의 기계 이름 — herdr-sync는 이 기계를 설정 local 값으로 적고(sync-local-name), 그 전 기록과 local 줄이 없는
// 기계는 「맥」으로 적었다. 둘을 한 기계(local)로 읽는다(기록은 고쳐 쓰지 않는다)
// 「맥」은 그 기록을 쓴 기계(herdr-sync localOf와 같은 뜻)라 배포 기계(deployTarget)로 읽는다 — 한 대면 LOCAL과 같다(감사 atpbima-7nudeo 중간 2)
func deployMachine(m string) string {
	if m != "맥" {
		return m
	}
	if h, _ := deployTarget(); h != "" {
		return h
	}
	return m
}

// deployInstalled: 배포 기록 줄들 → 기계마다 마지막으로 같음·씀이 된 커밋 12자와 그 줄 시각, 기계 차례(처음 본 차례), 마지막 줄 시각
func deployInstalled(lines []string) (ver map[string]string, order []string, lastAt time.Time) {
	ver = map[string]string{}
	for _, l := range lines {
		f := strings.Split(l, "\t")
		if len(f) < 8 {
			continue
		}
		if t, err := time.Parse(time.RFC3339, f[0]); err == nil {
			lastAt = t
		}
		for _, mr := range strings.Fields(f[7]) {
			m, r, ok := strings.Cut(mr, "=")
			if !ok {
				continue
			}
			m = deployMachine(m)
			if _, seen := ver[m]; !seen {
				order = append(order, m)
				ver[m] = ""
			}
			if (r == "같음" || r == "씀") && f[3] != "?" {
				ver[m] = f[3]
			}
		}
	}
	return ver, order, lastAt
}

// deploySkipOnly: 배포 기록에 결과가 건너뜀뿐인 기계(이 기계 판의 배포 대상이 아님 — ops-state-trim)
func deploySkipOnly(lines []string) map[string]bool {
	o := map[string]bool{}
	for _, l := range lines {
		f := strings.Split(l, "\t")
		if len(f) < 8 {
			continue
		}
		for _, mr := range strings.Fields(f[7]) {
			if m, r, ok := strings.Cut(mr, "="); ok {
				m = deployMachine(m)
				_, seen := o[m]
				o[m] = r == "건너뜀" && (!seen || o[m])
			}
		}
	}
	return o
}

// deployHold: 배포 밀림을 아직 따지지 않을 까닭(opsstate.Facts.DeployHold) — 배포가 지금 돈다(herdr-sync 표식 deploying의 pid가 살아 있음) ·
// 착지 뒤 명령 차례(onland pending·running)가 남음 · 마지막 착지(착지마다 기준 onland/*.head가 바뀐 때, 범용 저장소 클론이 origin/main
// 끝을 처음 본 때(landSeen) 가운데 늦은 것)가 손잡이 deploy_grace분 안. 없으면 빈 값(2026-11-24 지휘 — 착지 뒤 배포가 도는 1~2분에 밀림 사건이 거짓으로 나갔다)
func deployHold(now time.Time) string {
	host, repo := deployTarget()
	// 표식 넷째 칸(그 pid의 시작 시각)이 지금 그 pid의 시작 시각과 다르면 낡은 표식(재부팅 등으로 번호를 다른 프로세스가 받음) — 보류 안 함.
	// 판정은 proc.Same·SameStart 한 곳(배포 기계에서는 셸이 kill -0·ps 값만 가져온다)
	if host != LOCAL {
		if o, rc := onm(nil, host, `[ -f "$d" ] || exit 0; p=$(cut -f1 "$d" | head -n 1); [ "$p" -gt 0 ] 2>/dev/null && kill -0 "$p" 2>/dev/null || exit 0
s=$(head -n 1 "$d" | cut -f4); n=$(LC_ALL=C ps -o lstart= -p "$p" 2>/dev/null); printf '%s\t%s\t%s\n' "$p" "$s" "$n"; exit 0`,
			"~/.local/state/herdr-sync/deploying"); rc == 0 && strings.TrimSpace(o) != "" {
			f := append(strings.Split(strings.TrimRight(o, "\n"), "\t"), "", "")
			if proc.SameStart(f[1], f[2], nil) {
				return "배포 도는 중(" + host + " herdr-sync pid " + strings.TrimSpace(f[0]) + ")"
			}
		}
	} else if b, err := os.ReadFile(HOME + "/.local/state/herdr-sync/deploying"); err == nil {
		f := append(strings.Split(strings.TrimSpace(string(b)), "\t"), "", "", "")
		if pid, _ := strconv.Atoi(f[0]); proc.Same(pid, f[3]) {
			return "배포 도는 중(herdr-sync pid " + f[0] + ")"
		}
	}
	// 착지 뒤 명령은 배포(herdr-sync를 부르는 on-land 줄)만 — 다른 프로젝트의 빌드 등은 배포 밀림과 무관하다(감사 atozuyd 낮음)
	deploys := func(name string) bool { _, c := onlandConf(name); return strings.Contains(c, "herdr-sync") }
	for _, n := range onlandLeft() {
		if deploys(n) {
			return "착지 뒤 배포 차례 남음(" + n + ")"
		}
	}
	g := knobInt("deploy_grace")
	if g == 0 {
		return ""
	}
	var last time.Time
	src := ""
	if hs, err := filepath.Glob(onlandDir() + "/*.head"); err == nil {
		for _, h := range hs {
			if st, err := os.Stat(h); err == nil && st.ModTime().After(last) && deploys(strings.TrimSuffix(filepath.Base(h), ".head")) {
				last, src = st.ModTime(), "착지마다 기준 "+filepath.Base(h)
			}
		}
	}
	if t, s := landSeen(host, repo); t.After(last) {
		last, src = t, s
	}
	if a := now.Sub(last); !last.IsZero() && a < time.Duration(g)*time.Minute { // now 뒤(음수)도 방금 착지
		return fmt.Sprintf("마지막 착지 %d분 전(%s, 손잡이 deploy_grace %d분 안)", max(0, int(a.Minutes())), src, g)
	}
	return ""
}

// landSeen: 범용 저장소 클론이 origin/main의 지금 끝을 처음 본 때와 그 값의 출처 — reflog 맨 위 줄(그 sha가 지금 끝일 때), 없으면
// 참조 파일 고친 때(packed면 없음). 커밋 시각은 착지 시각이 아니다(감사를 거친 커밋은 착지 때 이미 오래됐다 — deploy-hold-landtime).
// FETCH_HEAD는 보지 않는다 — 바퀴마다 fetch가 고쳐 보류가 끝나지 않는다. 모르면 0
func landSeen(host, repo string) (time.Time, string) {
	const ref = "refs/remotes/origin/main"
	tip, rc := gitAt(host, repo, "rev-parse", "-q", "--verify", ref)
	if rc != 0 {
		return time.Time{}, ""
	}
	if out, rc := gitAt(host, repo, "log", "-g", "-1", "--date=unix", "--format=%H %gd", ref); rc == 0 {
		h, gd, _ := strings.Cut(strings.TrimSpace(out), " ")
		if s, err := strconv.ParseInt(strings.TrimSuffix(gd[strings.LastIndex(gd, "{")+1:], "}"), 10, 64); err == nil && h == strings.TrimSpace(tip) {
			return time.Unix(s, 0), "origin/main 끝을 처음 본 때(reflog)"
		}
	}
	// shortcut: 참조 파일 고친 때는 이 기계 저장소만(원격은 reflog만), 배포 기계 reflog가 꺼진 일이 생기면 원격 stat으로
	if host != LOCAL {
		return time.Time{}, ""
	}
	if p, rc := run("git", "-C", repo, "rev-parse", "--path-format=absolute", "--git-path", ref); rc == 0 {
		if st, err := os.Stat(strings.TrimSpace(p)); err == nil {
			return st.ModTime(), "origin/main 참조 파일 고친 때"
		}
	}
	return time.Time{}, ""
}

// deployHoldIf: 밀린 기계가 있을 때만 보류 까닭을 잰다(deployHold), 없으면 빈 값
func deployHoldIf(ds []opsstate.Deploy, now time.Time) string {
	for _, d := range ds {
		if d.Behind != nil && *d.Behind > 0 {
			return deployHold(now)
		}
	}
	return ""
}

// stateDeploy: s.Deploy를 채우고 재료 한 줄을 돌려준다
func stateDeploy(s *opsstate.State, now time.Time) opsstate.Source {
	src := opsstate.Source{Name: "deploy"}
	ls, why := deployLog()
	if why != "" {
		src.Why = why
		return src
	}
	ver, order, at := deployInstalled(ls)
	skip := deploySkipOnly(ls)
	if !at.IsZero() {
		src.AgeS = ptrI(int(now.Sub(at).Seconds()))
	}
	t0 := time.Now()
	behind := map[string]*int{}
	host, repo := deployTarget()
	for _, m := range order {
		d := opsstate.Deploy{Machine: m, Version: ver[m], Why: "배포 기록상 판"}
		if d.Version == "" {
			d.Why = "기록에 깐 판 없음(실패·충돌만)"
			if skip[m] {
				d.Why = opsstate.DeployNotTarget
			}
			s.Deploy = append(s.Deploy, d)
			continue
		}
		n, seen := behind[d.Version]
		if !seen {
			src.Calls++
			if out, rc := gitAt(host, repo, "rev-list", "--count", d.Version+"..origin/main"); rc == 0 {
				if k, err := strconv.Atoi(strings.TrimSpace(out)); err == nil {
					n = ptrI(k)
				}
			}
			behind[d.Version] = n
		}
		if n == nil {
			d.Why = "밀린 커밋 수 모름(범용 저장소 git rev-list 실패)"
		}
		d.Behind = n
		s.Deploy = append(s.Deploy, d)
	}
	src.Secs = time.Since(t0).Seconds()
	return src
}
