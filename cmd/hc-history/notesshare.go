package main

// notes — 커밋 하나에 노트 하나(ht-history-notes-shared, 2026-12-03 첫 실물: 문서 접기 착지처럼 한 커밋에 레인 여럿이 착지하면 첫 레인 노트만
// 붙고 나머지는 「달라서 남김」이었다)와 프로젝트 빈 착지(대기열에 없는 레인 — 사건의 저장소 칸으로 프로젝트를 찾는다). notes.go에서 나눔(600줄 한도)

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"herdr-tools/internal/gitx"
)

const noteNoRepo = "norepo" // 이 기계 저장소를 모름 — 처음 한 번만 세고 알린다, 부를 때마다 조용히 다시 본다(repo 줄이 생기면 붙인다)

// attachAll: 한 저장소의 착지를 커밋(전체 sha)마다 모아 노트 하나씩 붙인다. 커밋이 없으면 처음 한 번만 git fetch origin
func attachAll(repo string, rows []map[string]any, c *noteCount, out io.Writer) []noteMark {
	var order []string
	group := map[string][]map[string]any{}
	fetched := false
	for _, r := range rows {
		sha := str(r, "sha")
		full := resolve(repo, sha)
		if full == "" && !fetched {
			fetched = true
			var e bytes.Buffer
			// 가지만 받는 명시 refspec — 설정된 받기(노트 받기 +refs/notes/hc:refs/notes/hc가 있을 수 있다)를 따르면 방금 붙인 노트를
			// 원격 값으로 덮는다(감사 atpfj2p M-1)
			if gitx.Run(repo, nil, &e, "fetch", "-q", "--no-tags", "--refmap=", "origin", "+refs/heads/*:refs/remotes/origin/*") != 0 {
				fmt.Fprintf(out, "받기 실패 %s: %s\n", repo, oneLine(e.String()))
			}
			full = resolve(repo, sha)
		}
		if full == "" {
			c.nocommit++
			fmt.Fprintf(out, "커밋 없음 %s %s(%s) — 다음 부름에\n", short(sha), str(r, "lane"), repo)
			continue
		}
		if group[full] == nil {
			order = append(order, full)
		}
		group[full] = append(group[full], r)
	}
	var ms []noteMark
	for _, full := range order {
		if m, ok := attachOne(repo, full, group[full], c, out); ok {
			ms = append(ms, m)
		}
	}
	return ms
}

// attachOne: 커밋 하나의 판정 — 한 곳. 이 기계 hc-local(원격을 합친 뒤)의 노트가
//   - 없으면 묶음 노트를 붙인다
//   - 묶음 노트와 같으면 건너뜀(올리기는 함)
//   - 자기 노트(Lane: 덩이마다 noteBody 규격 열쇠뿐이고 그 레인이 묶음 안 — ownNote)면 묶음 노트로 바꿔 붙인다: 옛 판이 첫 레인만 붙인 것,
//     같은 커밋의 다른 레인 착지가 늦게 든 것(감사 atpfr50 M-1), ingest --state가 모델·추론·감사를 뒤에 채운 것. 보통 노트 커밋이라 올리기도 빨리 감기
//   - 그 밖이면 남의 노트 — 덮지 않고 differ. 세고 warn은 differ로 처음 들 때만(이미 differ였던 커밋은 조용히 다시 본다)
func attachOne(repo, full string, rs []map[string]any, c *noteCount, out io.Writer) (noteMark, bool) {
	body, lanes := noteBundle(rs)
	who := strings.Join(lanes, ",")
	add := []string{"notes", localOpt, "add", "-m", body, full}
	if old, rc := gitx.Out(repo, nil, "notes", localOpt, "show", full); rc == 0 {
		switch old = strings.TrimSpace(old); {
		case old == body:
			c.same++
			return noteMark{full, noteNoted, lanes}, true
		case !ownNote(old, lanes):
			if !slices.ContainsFunc(rs, func(r map[string]any) bool { return str(r, "prev") == noteDiffer }) {
				c.differ++
				warn(out, fmt.Sprintf("노트가 이미 있고 다르다 — 덮지 않음: %s %s(%s)", short(full), who, repo))
			}
			return noteMark{full, noteDiffer, lanes}, true
		}
		add = []string{"notes", localOpt, "add", "-f", "-m", body, full}
	}
	var e bytes.Buffer
	if gitx.Run(repo, nil, &e, add...) != 0 {
		c.failed++
		warn(out, fmt.Sprintf("노트 붙이기 실패 %s %s(%s): %s", short(full), who, repo, oneLine(e.String())))
		return noteMark{}, false
	}
	if slices.Contains(add, "-f") {
		c.replaced++
	} else {
		c.added++
	}
	return noteMark{full, noteNoted, lanes}, true
}

// ownNote: 노트 글이 이 도구가 쓴 노트인가 — `Lane: ` 줄에서 나눈 덩이마다 noteBody 규격(같은 열쇠가 같은 차례로)이고 그 레인이 lanes(지금
// 묶음) 안. 값은 견주지 않는다: ingest --state가 모델·추론·감사 횟수를 뒤에 채우면 같은 레인 노트도 값이 바뀐다(옛 판은 바이트 일치만 보아
// 자기 노트를 differ로 남겼다). 사람·다른 도구가 쓴 자유 꼴 노트는 열쇠가 어긋나 남의 노트다
func ownNote(old string, lanes []string) bool {
	var keys []string
	for _, l := range strings.Split(noteBody(map[string]any{}), "\n") {
		k, _, _ := strings.Cut(l, ": ")
		keys = append(keys, k)
	}
	var blocks [][]string
	for _, l := range strings.Split(old, "\n") {
		if strings.HasPrefix(l, "Lane: ") || len(blocks) == 0 {
			blocks = append(blocks, nil)
		}
		blocks[len(blocks)-1] = append(blocks[len(blocks)-1], l)
	}
	for _, b := range blocks {
		if len(b) != len(keys) {
			return false
		}
		for i, l := range b {
			k, v, ok := strings.Cut(l, ": ")
			if !ok || k != keys[i] || (i == 0 && !slices.Contains(lanes, v)) {
				return false
			}
		}
	}
	return true
}

// noteBundle: 그 커밋으로 착지한 레인마다 noteBody(아홉 줄)를 레인 이름 차례로 빈 줄 없이 잇는다 — 빈 줄로 가르면 git interpret-trailers가
// 마지막 덩이만 꼬리말로 읽는다. 레인이 하나면 noteBody 그대로(옛 판 노트와 바이트까지 같다)
func noteBundle(rs []map[string]any) (body string, lanes []string) {
	var parts []string
	for _, r := range rs {
		parts = append(parts, noteBody(r))
		lanes = append(lanes, val(r, "lane"))
	}
	sort.Strings(parts)
	sort.Strings(lanes)
	parts, lanes = slices.Compact(parts), slices.Compact(lanes)
	return strings.Join(parts, "\n"), lanes
}

// groupProject: 한 커밋 착지들의 프로젝트 — 같은 커밋 = 같은 저장소라 하나다. 찾는 차례: 착지가 아는 첫 프로젝트 → 사건 저장소 칸으로 찾은
// 첫 것 → 그 커밋이 정확히 한 저장소에만 있으면 그 프로젝트(commitProject — 저장소 칸까지 빈 옛 착지, ht-history-notes-norepo). 그래도
// 없으면 빈 값. 후보(repoProjects)는 부름마다 처음 필요할 때 한 번
func groupProject(db, here string, g []map[string]any, idx **repoIndex) (string, error) {
	for _, r := range g {
		if p := str(r, "project"); p != "" {
			return p, nil
		}
	}
	if *idx == nil {
		x, err := repoProjects(db, here)
		if err != nil {
			return "", err
		}
		*idx = x
	}
	sha, blank := "", true
	for _, r := range g {
		if p := (*idx).byID[str(r, "repo")]; p != "" {
			return p, nil
		}
		blank = blank && val(r, "repo") == "unknown" // 빈 값·「-」
		if s := str(r, "sha"); len(s) > len(sha) {
			sha = s
		}
	}
	if !blank { // 저장소 칸이 이 기계에 없는 저장소를 가리킨다 — 다른 저장소의 같은 커밋으로 붙이지 않는다
		return "", nil
	}
	return commitProject((*idx).dirs, sha), nil
}

// notesLanes: 표 notes에 담은 레인 칸(lanes)이 있나. 이 칸 전 판의 표면 칸을 더한다 — 그 판의 줄은 lanes가 비어 한 번씩 다시 보고(자기 노트면
// 「같아서 건너뜀」) 레인을 적는다. --dry-run은 더하지 않고 없는 것으로 본다
func notesLanes(db string, have, dry bool) (bool, error) {
	if !have {
		return false, nil
	}
	o, err := sqlRun([]string{"-readonly"}, db, []string{"SELECT count(*) FROM pragma_table_info('notes') WHERE name='lanes';"}, nil)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(string(o)) == "1" {
		return true, nil
	}
	if dry {
		return false, nil
	}
	if _, err := sqlRun(nil, db, nil, []byte("ALTER TABLE notes ADD COLUMN lanes TEXT NOT NULL DEFAULT '';")); err != nil {
		return false, err
	}
	return true, nil
}

// noRepo: 이 기계 저장소를 모르는 착지 — norepo로 처음 드는 것만 세고 한 줄 알린다. 표 열쇠는 사건의 sha(전체 sha를 모른다 — 꼴이 아니면 못 적어
// 다음 부름에 또 센다)
func noRepo(p, here string, rows []map[string]any, c *noteCount, out io.Writer) []noteMark {
	var ms []noteMark
	n := 0
	for _, r := range rows {
		if str(r, "prev") != noteNoRepo {
			n++
		}
		if sha := str(r, "sha"); shaArgRe.MatchString(sha) {
			ms = append(ms, noteMark{sha, noteNoRepo, []string{str(r, "lane")}})
		}
	}
	c.norepo += n
	if n > 0 {
		fmt.Fprintf(out, "저장소 모름 — 프로젝트 %q의 이 기계(%s) repo 줄이 없다(사건 저장소 칸·커밋으로도 못 찾음): 착지 %d개 — 다시 세지 않고, 줄이 생기면 붙인다\n", p, here, n)
	}
	return ms
}

// repoIndex: 프로젝트 빈 착지의 프로젝트 찾기 후보 — byID 사건 저장소 칸 → 프로젝트, dirs 커밋 찾기 후보(저장소마다 하나)
type repoIndex struct {
	byID map[string]string
	dirs []projDir
}

type projDir struct{ project, dir string }

// repoProjects: 후보는 DB가 아는 프로젝트(대기열·착지 장부)마다 이 기계 repo 줄 저장소. 사건 저장소 칸(gitx.RepoID — hc-lane 사건 13칸)은
// 그 저장소 origin 주소의 같은 식별자와 맞춘다(hc-fill projRepoID와 같은 길). 두 프로젝트가 같은 저장소(origin 식별자, 없으면 폴더)면 이름
// 차례 앞의 것 — 커밋 찾기에서 한 저장소가 두 번 세여 「둘 이상」이 되지 않게 dirs에도 한 번만
func repoProjects(db, here string) (*repoIndex, error) {
	rows, err := sqlJSON(db, "SELECT DISTINCT project FROM (SELECT project FROM queue UNION SELECT project FROM landed) WHERE project NOT IN ('','-') ORDER BY project;")
	if err != nil {
		return nil, err
	}
	x := &repoIndex{byID: map[string]string{}}
	seen := map[string]bool{}
	for _, r := range rows {
		p := str(r, "project")
		dir, err := repoFor(p, here)
		if err != nil {
			return nil, err
		}
		if dir == "" {
			continue
		}
		key := "dir " + dir
		u, rc := gitx.Out(dir, nil, "config", "--get", "remote.origin.url")
		if id := gitx.RepoID(u); rc == 0 && id != "" {
			key = id
			if x.byID[id] == "" {
				x.byID[id] = p
			}
		}
		if !seen[key] {
			seen[key] = true
			x.dirs = append(x.dirs, projDir{p, dir})
		}
	}
	return x, nil
}
