package main

// 레인 작업 트리 찾기·HEAD 읽기 — aOpen(감사할 sha 풀기)과 aDeliver(판정 뒤 새 커밋 가름)가 같이 쓴다

import (
	"regexp"
	"strings"
)

// laneCwd: 레인 작업 트리 — 레인 터미널(주소 la)의 cwd, 없으면 <repo>.wt/<레인> 짐작
func laneCwd(la, p, m, n string) string {
	for _, t := range TERMS {
		if t.Addr == la && t.Cwd != "" && t.Cwd != "-" {
			return t.Cwd
		}
	}
	return strings.TrimSuffix(repoOf(p, m), "/") + ".wt/" + n
}

// auLaneHead: 레인 작업 트리(laneCwd)의 HEAD 40자 — 못 읽거나 꼴이 틀리면 ""(모름 → 지금처럼 막힘)
func auLaneHead() string {
	d := laneCwd(auPa, aproj(auAid), auAm, auLn)
	if d == ".wt/"+auLn { // 터미널 cwd도 저장소도 모름
		return ""
	}
	o, rc := onm(nil, auAm, `git -C "$d" rev-parse --verify -q HEAD`, d)
	if h := sub(o); rc == 0 && sha40Re.MatchString(h) {
		return h
	}
	return ""
}

// auLaneTree: 레인 작업 트리의 HEAD 40자와 바뀐 것이 있나(git status --porcelain — 추적 안 하는 새 파일 포함). ok=false면 모름
func auLaneTree() (h string, dirty, ok bool) {
	d := laneCwd(auPa, aproj(auAid), auAm, auLn)
	if d == ".wt/"+auLn {
		return "", false, false
	}
	o, rc := onm(nil, auAm, `h=$(git -C "$d" rev-parse --verify -q HEAD) && s=$(git -C "$d" status --porcelain) && echo "$h ${s:+dirty}"`, d)
	f := strings.Fields(sub(o))
	if rc != 0 || len(f) == 0 || !sha40Re.MatchString(f[0]) {
		return "", false, false
	}
	return f[0], len(f) > 1, true
}

var sha40Re = regexp.MustCompile(`^[0-9a-f]{40}$`)
