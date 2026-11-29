package main

// 등록된 묶음 지키기 — KEEP과 문서 참조(nasretention.go가 부른다, 2026-11-29 지휘 둘의 합의):
//   KEEP 무늬는 묶음 경로(끝 / 없이)와 그 파일 모두에 맞춰 본다 — 하나라도 걸리면 묶음째 지킴(qa/<저장소>/*/<날짜>* 꼴 — * 는 경로 조각 하나)
//   문서 참조: 저장소 문서(PRD·감사·이슈 등)가 .qa/<이름>/…을 근거로 가리키면 그 묶음을 지우지 않는다 — 묶음이 qa/<저장소>/<기계>/<이름>(.tar)
//     또는 archive/<기계>/<저장소>/.qa/<이름>(.tar)일 때(그 밖의 묶음은 문서 참조를 안 본다). 개인 설정 sweep.nas_ref_repo
//     「<저장소> <이 기계의 클론 경로> …」(쌍을 빈칸으로)의 클론에서 git fetch 뒤 origin/<기본 브랜치>를 git grep. 설정이 없는 저장소·
//     fetch·grep 실패는 그 저장소 묶음을 하나도 지우지 않고 알림 한 번(모름은 지킴). 할당량 지킴에서도 같다

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"herdr-tools/internal/gitx"
)

var qaRefRe = regexp.MustCompile(`\.qa/([A-Za-z0-9_.-]+)`)

// refHit: 문서가 .qa/<name>을 가리키나 — 모은 조각이 name으로 시작하면 가리킴으로 본다(「.qa/_archive.」처럼 뒤에 붙은 글자도 지키는 쪽)
func refHit(refs map[string]bool, name string) bool {
	for s := range refs {
		if strings.HasPrefix(s, name) {
			return true
		}
	}
	return false
}

// refKey: 문서 참조를 볼 묶음이면 그 저장소와 .qa 아래 이름 — qa/<저장소>/<기계>/<이름>(.tar)·archive/<기계>/<저장소>/.qa/<이름>(.tar)
func refKey(p string) (repo, name string, ok bool) {
	f := strings.Split(p, "/")
	switch {
	case len(f) == 4 && f[0] == "qa":
		return f[1], strings.TrimSuffix(f[3], ".tar"), true
	case len(f) == 5 && f[0] == "archive" && f[3] == ".qa":
		return f[2], strings.TrimSuffix(f[4], ".tar"), true
	}
	return "", "", false
}

// unitHeld: 등록된 묶음을 지키나 — KEEP(묶음 경로나 그 파일 하나라도), 문서 참조, 참조를 모르는 저장소. why는 「KEEP」·「문서」·「모름」
func (c *nasCtx) unitHeld(u *catUnit, keep []string) (bool, string) {
	if u.unknown {
		return true, "모름"
	}
	if kept(keep, u.path) {
		return true, "KEEP"
	}
	for _, p := range u.ps {
		if kept(keep, p) {
			return true, "KEEP"
		}
	}
	repo, name, ok := refKey(u.path)
	if !ok {
		return false, ""
	}
	refs, known := c.refsOf(repo)
	if !known {
		return true, "모름"
	}
	if refHit(refs, name) {
		return true, "문서"
	}
	return false, ""
}

// parseRefRepos: sweep.nas_ref_repo 값(「<저장소> <클론 경로>」 쌍들, ~ 는 집) — 꼴이 틀리면 오류(모든 저장소 묶음을 지킴)
func parseRefRepos(v, home string) (map[string]string, error) {
	f := strings.Fields(v)
	if len(f)%2 != 0 {
		return nil, fmt.Errorf("sweep.nas_ref_repo는 「<저장소> <클론 경로>」 쌍이다: %q", v)
	}
	m := map[string]string{}
	for i := 0; i < len(f); i += 2 {
		p := f[i+1]
		if p == "~" || strings.HasPrefix(p, "~/") {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
		m[f[i]] = p
	}
	return m, nil
}

// refsOf: 저장소 repo의 문서가 가리키는 .qa 아래 이름들. ok=false = 모름(설정 없음·fetch·grep 실패) — 그 저장소 묶음은 하나도 안 지운다.
// 실행에 저장소마다 한 번 묻고(c.refs에 둠), 모름이면 알림 한 번(키는 저장소·날)
func (c *nasCtx) refsOf(repo string) (map[string]bool, bool) {
	if r, ok := c.refs[repo]; ok {
		return r, r != nil
	}
	names, why := c.grepRefs(repo)
	c.refs[repo] = names
	if names == nil {
		msg := fmt.Sprintf("NAS 보관 기한: %s의 문서 참조를 모름(%s) — 그 저장소 묶음은 기한·할당량 모두 하나도 안 지움", repo, why)
		fmt.Println(msg)
		if !c.dry {
			c.alert("막힘", "hc-nas-unknown", msg, "hc-nas-unknown:ref:"+repo+":"+c.today())
		}
	}
	return names, names != nil
}

// loadRefs: 개인 설정 sweep.nas_ref_repo를 한 번(C가 처음 물을 때만 — 보관 기계 밖에서는 안 부른다)
func (c *nasCtx) loadRefs() {
	if c.refsRead {
		return
	}
	c.refsRead = true
	v, ok := conf("sweep.nas_ref_repo", "")
	refs, err := parseRefRepos(v, c.home)
	switch {
	case !ok:
		c.refErr = "개인 설정 sweep.nas_ref_repo를 못 읽음"
	case err != nil:
		c.refErr = err.Error()
	}
	c.refRepos = refs
}

func (c *nasCtx) grepRefs(repo string) (map[string]bool, string) {
	c.loadRefs()
	if c.refErr != "" {
		return nil, c.refErr
	}
	dir, ok := c.refRepos[repo]
	if !ok {
		return nil, "개인 설정 sweep.nas_ref_repo에 이 저장소 클론이 없음"
	}
	git := func(limit time.Duration, args ...string) result {
		return c.r(limit, nil, "git", append([]string{"-C", dir}, args...)...)
	}
	if res := git(5*time.Minute, "fetch", "--quiet", "origin"); !rcOK(res) {
		return nil, "git fetch 실패 " + dir + ": " + rcWhy(res)
	}
	remote, base, rc := gitx.DefaultBase(func(_ bool, args ...string) (string, int) {
		res := git(time.Minute, args...)
		if res.err != nil {
			return "", -1
		}
		return strings.TrimSpace(res.out), res.rc
	})
	if rc != 0 || !remote {
		return nil, "기본 브랜치를 모름(origin) " + dir
	}
	res := git(5*time.Minute, "grep", "-h", "-o", "-E", `\.qa/[A-Za-z0-9_.-]+`, "origin/"+base)
	if res.err != nil || res.rc > 1 { // 1 = 하나도 안 가리킴
		return nil, "git grep 실패 " + dir + ": " + rcWhy(res)
	}
	names := map[string]bool{}
	for _, m := range qaRefRe.FindAllStringSubmatch(res.out, -1) {
		names[m[1]] = true
	}
	return names, ""
}
