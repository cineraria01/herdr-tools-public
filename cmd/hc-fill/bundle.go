package main

// 기능 묶음(통합 브랜치 bundle/<이름>) 모드(2026-12-06 사용자 요청 「기능을 변경해서라도 빠르게만 된다면 다하고 싶은대」):
// 같은 기획의 하위 레인들을 --bundle <이름>으로 넣으면 각 하위 레인은 자동 감사·main 병합기를 거치지 않고
// 공유 통합 브랜치 origin/bundle/<이름>에 빠른 단위 검증만으로 즉시 착지한다(여러 컴퓨터가 병렬로 합침).
// 모든 하위 레인이 착지하면 bundleTick이 최종 통합 레인 bundle-<이름>을 한 번만 대기열에 넣어
// 전체 검증(herdr-verify) 1회 + 자동 감사 1회 + main 병합기 착지 1회로 마무리한다.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func init() { register("bundle", bundleCmd) }

func bundleFile() string { return DATA + "/bundle.tsv" }

// bundleCheck: --bundle 값 검사(a-z 0-9 - _ 24자까지 — 최종 통합 레인 bundle-<이름>이 32자 안)
func bundleCheck(b string) {
	if b == "" {
		return
	}
	if !okname(b) || len(b) > 24 {
		die("--bundle은 a-z 0-9 - _ 24자까지: %s", b)
	}
}

// bundleOf <레인>: 그 레인이 속한 번들 이름(없으면 빈 값)
func bundleOf(lane string) string {
	for _, r := range readRows(bundleFile()) {
		if r.F(kvKey) == lane && r.F(kvVal) != "" {
			return r.F(kvVal)
		}
	}
	return ""
}

// bundlePut <레인> <번들>: 기록(빈 값이면 지움)
func bundlePut(lane, b string) error {
	var out []Row
	had := false
	for _, r := range readRows(bundleFile()) {
		if r.F(kvKey) == lane {
			had = true
			continue
		}
		out = append(out, r)
	}
	if !had && b == "" {
		return nil
	}
	if b != "" {
		out = append(out, Row{lane, b})
	}
	if len(out) == 0 {
		if err := os.Remove(bundleFile()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return writeAtomic(bundleFile(), rowsText(out))
}

// bundleAdd: 대기열 잠금 안에서 기록(같은 이름 줄이 이미 있으면 건드리지 않음)
func bundleAdd(lane, b string) {
	if (b == "" && bundleOf(lane) == "") || qHasNameW(lane) {
		return
	}
	if err := bundlePut(lane, b); err != nil {
		die("번들 기록 실패: %v", err)
	}
}

// bundleEnvs <레인>: hc-lane 띄우기에 넘길 번들 환경
func bundleEnvs(lane string) []string {
	if b := bundleOf(lane); b != "" {
		return []string{"HC_LANE_BUNDLE=" + b, "HERDR_BUNDLE_FAST=1"}
	}
	return nil
}

// bundleLaunchEnvs <레인>: 쓰기 레인 띄우기 환경의 쌓음·번들 몫 — 번들 하위 레인은 병합기를 거치지 않으니 쌓음 환경(stackEnvs)을 함께 주지 않는다
func bundleLaunchEnvs(lane string) []string {
	if be := bundleEnvs(lane); be != nil {
		return be
	}
	return stackEnvs()
}

// bundleBase <레인> <기본 가지>: 번들 하위 레인의 선행 판정·rebase 기준 — FR(fetchProj 뒤)에 origin/bundle/<이름>이 있으면 그것,
// 아직 없으면(첫 하위 레인 전·통합 착지 뒤 정리) 기본 가지. 번들 밖 레인은 기본 가지 그대로
func bundleBase(lane, base string) string {
	b := bundleOf(lane)
	if b == "" || FR == "" {
		return base
	}
	if _, rc := run("git", "-C", FR, "rev-parse", "-q", "--verify", "refs/remotes/origin/bundle/"+b+"^{commit}"); rc == 0 {
		return "origin/bundle/" + b
	}
	return base
}

// bundleRm <레인>: rm이 대기열 잠금 안에서 — 하위 레인이면 그 기록을, 통합 레인 bundle-<이름>이면 그 번들 기록 모두를 걷는다
// (빠진 하위 레인을 영영 기다려 통합 레인이 안 들어가거나, 지운 통합 레인을 bundleTick이 다시 넣지 않게)
func bundleRm(lane string) {
	var err error
	switch b, isInt := strings.CutPrefix(lane, "bundle-"); {
	case bundleOf(lane) != "":
		err = bundlePut(lane, "")
	case isInt && len(bundleMembers()[b]) > 0:
		err = bundleDrop(b)
	}
	if err != nil {
		say("경고: 번들 기록 정리 실패: %v", err)
	}
}

// bundleDrop <번들>: 그 번들의 하위 레인 기록을 모두 지운다
func bundleDrop(b string) error {
	for _, ln := range bundleMembers()[b] {
		if err := bundlePut(ln, ""); err != nil {
			return err
		}
	}
	return nil
}

// bundleSec <레인>: 번들 하위 레인 run 지시문 끝 절
func bundleSec(lane string) string {
	b := bundleOf(lane)
	if b == "" {
		return ""
	}
	return fmt.Sprintf("\n## 기능 묶음(번들 %[1]s) 빠른 착지 (hc-fill)\n"+
		"이 레인은 통합 브랜치 `origin/bundle/%[1]s`의 하위 레인이다(환경 HC_LANE_BUNDLE=%[1]s, HERDR_BUNDLE_FAST=1).\n"+
		"1. 구현 뒤 빠른 단위 테스트(HERDR_BUNDLE_FAST=1 bash .claude/herdr-verify.sh 또는 바뀐 패키지 테스트)만 통과하면 바로 `hc-lane land`를 부른다.\n"+
		"2. `hc-lane land`는 main 병합기를 거치지 않고 `origin/bundle/%[1]s`에 rebase·직접 착지하고 끝난다(자동 감사 없음).\n"+
		"3. 모든 하위 레인이 착지하면 `bundle-%[1]s` 통합 레인이 전체 검증·감사 1회 뒤 main에 한 번에 착지한다.\n", b)
}

// bundlePredLanded <기다리는 레인> <선행 레인>: 같은 번들의 선행이 번들 브랜치에 착지했나
func bundlePredLanded(lane, pred string) bool {
	b := bundleOf(lane)
	if b == "" || b != bundleOf(pred) {
		return false
	}
	q := qrow(pred)
	if q == nil {
		return false
	}
	e, ok := rowEnd(q)
	return ok && e.Kind == endLanded
}

// bundleMembers: 번들별 하위 레인 목록(이름순)
func bundleMembers() map[string][]string {
	m := map[string][]string{}
	for _, r := range readRows(bundleFile()) {
		if r.F(kvKey) != "" && r.F(kvVal) != "" {
			m[r.F(kvVal)] = append(m[r.F(kvVal)], r.F(kvKey))
		}
	}
	return m
}

// bundleTick: 모든 하위 레인이 착지한 번들의 최종 통합 레인 bundle-<이름>을 자동으로 대기열에 넣는다
func bundleTick() {
	ms := bundleMembers()
	if len(ms) == 0 {
		return
	}
	var names []string
	for b := range ms {
		names = append(names, b)
	}
	sort.Strings(names)
	for _, b := range names {
		iname := "bundle-" + b
		if q := qrow(iname); q != nil {
			bundleFinish(b, q)
			continue
		}
		lanes := ms[b]
		proj, owner, allDone := "", "-", true
		for _, ln := range lanes {
			q := qrow(ln)
			if q == nil {
				allDone = false
				break
			}
			if proj == "" {
				proj = q.F(qProj)
			}
			if owner == "-" && dash(q.F(qOwner)) != "-" {
				owner = q.F(qOwner)
			}
			e, ok := rowEnd(q)
			if !ok || e.Kind != endLanded {
				allDone = false
				break
			}
		}
		if !allDone || proj == "" {
			continue
		}
		bundleEnqueueFinal(b, iname, proj, owner, lanes)
	}
}

// bundleFinish <번들> <통합 줄>: 통합 레인이 main에 착지한 뒤에만 임시 번들 브랜치를 지우고 번들 기록을 걷는다 — 병합기가 반송하면
// 브랜치를 남겨 그 위에서 다시 잇는다. 그 사이 누가 번들 브랜치를 옮겼으면(lease 불일치)·조회 실패면 지우지 않고 다음 바퀴에
func bundleFinish(b string, q Row) {
	if e, ok := rowEnd(q); !ok || e.Kind != endLanded || dry || fetchProj(q.F(qProj)) != 0 {
		return
	}
	ref := "refs/heads/bundle/" + b
	cur, rc := run("git", "-C", FR, "rev-parse", "-q", "--verify", "refs/remotes/origin/bundle/"+b)
	switch rc {
	case 0:
		if _, prc := run("git", "-C", FR, "push", "-q", "--force-with-lease="+ref+":"+sub(cur), "origin", ":"+ref); prc != 0 {
			say("번들 정리 미룸 %s: origin/bundle/%s 를 지우지 못함 — 다음 바퀴에", b, b)
			return
		}
	case 1: // 이미 없음
	default:
		return
	}
	if withQ(func() {
		if err := bundleDrop(b); err != nil {
			say("경고: 번들 기록 정리 실패: %v", err)
		}
	}) != 0 {
		return
	}
	say("번들 정리 %s: 통합 레인 bundle-%s 이 main에 착지 — origin/bundle/%s 와 번들 기록을 걷음", b, b, b)
}

func bundleEnqueueFinal(b, iname, proj, owner string, lanes []string) {
	if dry {
		say("%s번들 통합 레인 넣을 차례 %s (%s, 하위 %d개 모두 착지)", P, iname, proj, len(lanes))
		return
	}
	bf := DATA + "/briefs/bundle/" + iname + ".md"
	body := fmt.Sprintf("# 레인 %[1]s — 기능 묶음 %[2]s 최종 통합·검증·착지 (hc-fill 자동)\n\n"+
		"하위 레인 %[3]d개(%[4]s)가 통합 브랜치 `origin/bundle/%[2]s`에 모두 착지했다.\n"+
		"이제 main에 한 번에 통합 착지한다.\n\n"+
		"## 할 일\n"+
		"1. `git fetch origin bundle/%[2]s && git reset --hard FETCH_HEAD && git rebase origin/main` — 충돌은 양쪽 내용을 살려 푼다.\n"+
		"2. 전체 저장소 검증 `bash .claude/herdr-verify.sh`를 실행해 통과시킨다(오류가 있으면 고쳐 커밋하고 재검증).\n"+
		"3. 아래 자동 감사·착지 절차대로 `hc-lane report 완료 HEAD \"번들 %[2]s 통합 검증 완료\"` → 감사 통과 뒤 `main`에 착지한다.\n"+
		"4. 임시 번들 브랜치 `origin/bundle/%[2]s`는 지우지 않는다 — 병합기가 반송하면 그 위에서 다시 잇는다. main 착지가 확인되면 hc-fill이 지운다.\n",
		iname, b, len(lanes), strings.Join(lanes, ", "))
	if os.MkdirAll(filepath.Dir(bf), 0o755) != nil || writeAtomic(bf, body) != nil {
		say("번들 통합 보류 %s: 지시문 쓰기 실패", iname)
		return
	}
	if qAdd("", iname, proj, bf, "-", "-", "wait", "-", "-", "-", nowMin(), "-", owner, "high", "-", "-", "-") != 0 {
		say("번들 통합 보류 %s: 대기열 넣기 실패", iname)
		return
	}
	say("번들 통합 넣음 %s (%s, 하위 %d개 완료 → 전체 검증·감사 1회 후 main 착지)", iname, proj, len(lanes))
	hcLaneReport("중간", fmt.Sprintf("번들 %s 하위 %d개 모두 착지 — 최종 통합 레인 %s 자동 투입", b, len(lanes), iname), iname, dash0(owner), "hf:bundle:"+b)
	wakeTouch()
}

func bundleCmd(args []string) {
	if len(args) == 0 {
		bundleStatus("")
		exit(0)
	}
	switch args[0] {
	case "status":
		f := ""
		if len(args) > 1 {
			f = args[1]
		}
		bundleStatus(f)
		exit(0)
	case "land":
		if len(args) != 2 {
			die("사용법: hc-fill bundle status [<이름>] | hc-fill bundle land <이름>")
		}
		b := args[1]
		bundleCheck(b)
		lanes := bundleMembers()[b]
		if len(lanes) == 0 {
			die("번들 %s 에 속한 레인이 없다", b)
		}
		iname := "bundle-" + b
		if qrow(iname) != nil {
			die("통합 레인 %s 이 이미 대기열에 있다", iname)
		}
		proj, owner := "", "-"
		for _, ln := range lanes {
			if q := qrow(ln); q != nil {
				if proj == "" {
					proj = q.F(qProj)
				}
				if owner == "-" && dash(q.F(qOwner)) != "-" {
					owner = q.F(qOwner)
				}
			}
		}
		if proj == "" {
			die("번들 %s 의 프로젝트를 알 수 없다", b)
		}
		bundleEnqueueFinal(b, iname, proj, owner, lanes)
		exit(0)
	default:
		die("사용법: hc-fill bundle status [<이름>] | hc-fill bundle land <이름>")
	}
}

func bundleStatus(filter string) {
	ms := bundleMembers()
	if len(ms) == 0 {
		say("등록된 번들이 없다")
		return
	}
	var names []string
	for b := range ms {
		if filter == "" || filter == b {
			names = append(names, b)
		}
	}
	sort.Strings(names)
	for _, b := range names {
		lanes := ms[b]
		done := 0
		for _, ln := range lanes {
			if q := qrow(ln); q != nil {
				if e, ok := rowEnd(q); ok && e.Kind == endLanded {
					done++
				}
			}
		}
		fin := "미투입"
		if q := qrow("bundle-" + b); q != nil {
			fin = q.F(qState)
			if e, ok := rowEnd(q); ok {
				fin = e.Kind
			}
		}
		say("번들 %-20s  하위 %d/%d 착지  통합(bundle-%s): %s  [%s]", b, done, len(lanes), b, fin, strings.Join(lanes, ", "))
	}
}
