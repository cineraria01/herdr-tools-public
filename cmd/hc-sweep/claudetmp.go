package main

// 작업 폴더를 거둔 뒤 남은 Claude 세션 임시 폴더 지우기(ht-claude-tmp-orphans, docs/hc-sweep/job-tmp.md 「끝나면 지운다」 5).
// 고아 바퀴(jobOrphans)가 표식 없는 작업 폴더 길(jobUnmarked) 옆에서 같은 lsof·나이 안전띠로 부른다

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"herdr-tools/internal/jobtmp"
)

// claudeSlug: Claude Code가 cwd마다 세션 임시 폴더 이름으로 쓰는 꼴 — 영문·숫자가 아닌 글자를 모두 「-」로
func claudeSlug(p string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			return c
		}
		return '-'
	}, p)
}

// claudeJob: 세션 임시 폴더 이름이 작업 폴더 cwd 꼴(<slug(뿌리)>-<6글자>, 그다음은 끝이거나 「-」)이면 그 <6글자>
func claudeJob(name string, slugs []string) (string, bool) {
	for _, s := range slugs {
		tail, ok := strings.CutPrefix(name, s+"-")
		if !ok || len(tail) < 6 || len(tail) > 6 && tail[6] != '-' {
			continue
		}
		if form, dying := jobtmp.DirName(tail[:6]); form && !dying {
			return tail[:6], true
		}
	}
	return "", false
}

// claudeTmpOrphans: 작업 폴더를 거둔 뒤 남은 Claude 세션 임시 폴더 지우기(2026-12-12 워커 SSD 남음 10%: --read 레인·감사 사본
// <뿌리>/<6글자>/rc를 cwd로 쓴 세션의 <TaskRoot>/<slug>/<세션>/scratchpad에 감사가 빌드한 target/이 한 폴더 15GB, 작업 폴더는 거둬졌는데
// 이 폴더는 아무 길도 안 지웠다). taskRoot 바로 아래 이름이 claudeJob 꼴이고, 그 <6글자> 작업 폴더(.rm 꼴 포함)가 디스크에 없고,
// 안쪽 모두가 hours시간(sweep.tmp_hours, 0이면 끔) 넘게 그대로이며, lsof(한 번, 상한 limit)로 그 안을 쓰는 내 프로세스가 없는 것.
// lsof를 못 읽으면 하나도 안 지운다(jobUnmarked와 같은 안전띠). 지운(dry면 지울) 개수
func claudeTmpOrphans(taskRoot, root string, hours float64, limit time.Duration, dry bool, r runner) int {
	if hours <= 0 || root == "" {
		return 0
	}
	ents, err := os.ReadDir(taskRoot)
	if err != nil {
		return 0
	}
	taskRoot = realpath(taskRoot)
	slugs := []string{claudeSlug(root)}
	if rr := realpath(root); rr != root {
		slugs = append(slugs, claudeSlug(rr))
	}
	cutoff := time.Now().Add(-time.Duration(hours * float64(time.Hour)))
	type cand struct {
		p    string
		size int64
	}
	var cands []cand
	for _, e := range ents {
		job, ok := claudeJob(e.Name(), slugs)
		if !ok || lexists(filepath.Join(root, job)) || lexists(filepath.Join(root, job+jobtmp.DyingSuffix)) {
			continue
		}
		p := filepath.Join(taskRoot, e.Name())
		if st, err := os.Lstat(p); err != nil || !st.IsDir() || !mine(st) {
			continue
		}
		if size, aged, err := scan(p, cutoff); err == nil && aged {
			cands = append(cands, cand{p, size})
		} else if dry {
			fmt.Printf("Claude 세션 임시 남김(작업 폴더 없음·%s시간 안에 바뀜): %s\n", pyFloat(hours), p)
		}
	}
	if len(cands) == 0 {
		return 0
	}
	held := openPaths(r, limit)
	if held == nil {
		fmt.Printf("Claude 세션 임시: lsof 실패 — 작업 폴더 없는 것 %d개 지우지 않음(상한 %.0f초 sweep.lsof_secs)\n", len(cands), limit.Seconds())
		return 0
	}
	n := 0
	why := fmt.Sprintf("작업 폴더 없음 — %s시간 그대로·쓰는 프로세스 없음", pyFloat(hours))
	for _, c := range cands {
		busy := false
		for h := range held {
			if under(h, c.p) {
				busy = true
				break
			}
		}
		switch {
		case busy:
			fmt.Println("Claude 세션 임시 남김(쓰는 프로세스 있음):", c.p)
			continue
		case dry:
			fmt.Printf("지울 Claude 세션 임시(%s): %s %s\n", why, c.p, human(c.size))
		default:
			if err := removeTree(c.p); err != nil {
				fmt.Printf("Claude 세션 임시 못 지움: %s %v\n", c.p, err)
				continue
			}
			fmt.Printf("지운 Claude 세션 임시(%s): %s %s\n", why, c.p, human(c.size))
			record("임시:"+c.p, "-", "Claude 세션 임시 지움("+why+")", c.p, "-", human(c.size))
		}
		n++
	}
	return n
}
