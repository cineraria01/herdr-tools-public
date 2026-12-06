package main

// 워커 검증 증명 재사용(2026-12-06): 병합기가 새 추측 검증 일꾼을 띄우기 전에, 후보 트리가 이미 원격 refs/herdr/verified/<트리>에
// 기록돼 있으면(워커가 깨끗한 트리에서 전체 검증을 통과해 올린 증명 포함) 일꾼을 띄우지 않고 즉시 통과(specPass)로 승격한다.
// 최종 착지(hc-lane land verifiedEnv)는 여전히 verified.Lookup으로 트리·검증 스크립트 blob·툴체인 열쇠를 대조하므로 안전성은 그대로다.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"herdr-tools/internal/proc"
	"herdr-tools/internal/verified"
)

func trustWorkerVerify() bool {
	return kenv("merger_trust_worker_verify", "HC_LANE_TRUST_WORKER_VERIFY") != "0"
}

func hasVerifiedRefs(c *specCtx) bool {
	for ref := range c.refs {
		if strings.HasPrefix(ref, verified.Prefix) {
			return true
		}
	}
	return false
}

// specTryVerified: 길의 마지막 자리가 이미 원격 refs/herdr/verified/<후보 트리>를 갖고 있으면
// 검증 기계를 잡거나 일꾼을 띄우지 않고 spec 참조를 올려 즉시 specPass 줄로 돌려준다.
func (m *M) specTryVerified(c *specCtx, st []specStep, now int64) (specRow, bool) {
	if !trustWorkerVerify() || len(st) == 0 || !hasVerifiedRefs(c) {
		return specRow{}, false
	}
	s := st[len(st)-1]
	pc := m.B
	for _, p := range st[:len(st)-1] {
		switch p.row.state {
		case specPass, specRun, specLost, specBusyX:
			pc = p.row.commit
		}
	}
	merges, rc := out(append(append([]string{"rev-list", "-1", "--merges"}, s.g.shas...), "^"+pc)...)
	if rc != 0 || merges != "" {
		return specRow{}, false
	}
	tree := ""
	if len(s.g.shas) == 1 && run("merge-base", "--is-ancestor", pc, s.g.shas[0]) == 0 {
		t, rc := out("rev-parse", "-q", "--verify", s.g.shas[0]+"^{tree}")
		if rc != 0 || t == "" {
			return specRow{}, false
		}
		tree = t
	} else {
		t, ok, built := m.specStack(pc, s.g.shas)
		if !ok || !built {
			return specRow{}, false
		}
		tree = t
	}
	if c.refs[verified.Prefix+tree] == "" {
		return specRow{}, false
	}
	id := specID(s.parent, s.g.key)
	mach := "worker-verified"
	msg := specMsg(s.parent, s.g.key, mach, now, "run")
	cm, ok := commitTree("", tree, pc, msg)
	if !ok {
		return specRow{}, false
	}
	ref := specRefs + id
	if runO("push", "-q", "--force-with-lease="+ref+":", "origin", cm+":"+ref) != 0 {
		fmt.Fprintf(os.Stderr, "hc-lane merger: 워커 검증 재사용 추측 %s 참조를 올리지 못했다 — 일반 검증으로\n", first8(id))
		return specRow{}, false
	}
	fmt.Printf("hc-lane merger: 워커 검증 증명 재사용 — %s (트리 %s, 중복 추측 검증 생략)\n", s.g.lanes, first8(tree))
	return specRow{id: id, commit: cm, tree: tree, parent: s.parent, group: s.g.key, machine: mach, at: now, state: specPass}, true
}

// commitTree: 고정 작성자로 커밋을 만든다(parent가 빈 값이면 부모 없음)
func commitTree(dir, tree, parent, msg string) (string, bool) {
	args := []string{"commit-tree", tree, "-m", msg}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=hc-merger", "GIT_AUTHOR_EMAIL=hc-merger@localhost",
		"GIT_COMMITTER_NAME=hc-merger", "GIT_COMMITTER_EMAIL=hc-merger@localhost")
	var o bytes.Buffer
	c.Stdout, c.Stderr = &o, os.Stderr
	if proc.Code(proc.Run(c)) != 0 {
		return "", false
	}
	return strings.TrimSpace(o.String()), true
}
