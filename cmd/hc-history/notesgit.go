package main

// notes의 git 쪽 — 받기·합치기·올리기(notes.go에서 나눔: 600줄 한도). 쓰는 참조는 이 기계 refs/notes/hc-local·refs/notes/hc-remote와
// origin refs/notes/hc뿐이다. 받기는 늘 --refmap=(설정된 노트 받기가 그 김에 다른 참조를 고치지 않게).
// hc-local은 원격에 같은 이름이 없어 받기가 덮지 못하지만, 사람의 update-ref -d·노트 지우기, 그리고 fetch --prune(또는 fetch.prune=true)을
// 노트 받기 와일드카드 설정과 함께 쓰면 통째로 지워진다(감사 atpfmy1 L-8) — 그때는 reconcileNoted가 다시 붙이고 mergeRemote가 새로 합친다

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"

	"herdr-tools/internal/gitx"
)

// pushNotes: git push origin refs/notes/hc-local:refs/notes/hc. 거절되면(받은 뒤 다른 쪽이 끼어들어 올림) 원격을 다시 받아 합친 뒤
// 한 번 더. lost는 합치기에서 원격 쪽을 남긴 커밋(mergeRemote)
func pushNotes(repo string) (lost []string, err error) {
	var e bytes.Buffer
	up := noteLocal + ":" + noteRef
	if gitx.Run(repo, nil, &e, "push", "-q", "origin", up) == 0 {
		return nil, nil
	}
	first := oneLine(e.String())
	if lost, err = fetchMerge(repo); err != nil {
		return lost, fmt.Errorf("올리기 거절(%s) 뒤 %w", first, err)
	}
	e.Reset()
	if gitx.Run(repo, nil, &e, "push", "-q", "origin", up) != 0 {
		return lost, fmt.Errorf("올리기 거절(%s) 뒤 다시 올리기 실패: %s", first, oneLine(e.String()))
	}
	return lost, nil
}

// pullNotes: 붙이기 전에 원격 refs/notes/hc를 받아 hc-local에 합친다(쓰기 전에 받기 — 감사 atpfmy1 M-1). 원격에 노트 참조가 없으면 건너뜀
func pullNotes(repo string) ([]string, error) {
	_, st := gitx.LsRemote(repo, "origin", nil, noteRef)
	switch st {
	case gitx.No:
		return nil, nil
	case gitx.Yes:
		return fetchMerge(repo)
	default:
		return nil, errors.New("git ls-remote origin " + noteRef + " 실패")
	}
}

// fetchMerge: 원격 refs/notes/hc → refs/notes/hc-remote → hc-local에 합침
func fetchMerge(repo string) ([]string, error) {
	var e bytes.Buffer
	if gitx.Run(repo, nil, &e, "fetch", "-q", "--no-tags", "--refmap=", "origin", "+"+noteRef+":refs/notes/hc-remote") != 0 {
		return nil, fmt.Errorf("원격 노트 받기 실패: %s", oneLine(e.String()))
	}
	return mergeRemote(repo)
}

// mergeRemote: refs/notes/hc-remote를 hc-local에 합친다 — 노트 합치기 -s theirs: 같은 커밋에 두 쪽이 다른 노트를 가지면 원격(공유 기록) 쪽을
// 남긴다(지시문 3 「다르면 덮지 않는다」 — cat_sort_uniq은 두 노트를 줄 단위로 섞었다, 감사 atpfmy1 M-1). 한쪽만 바꾼 노트는 그대로 든다.
// 돌려주는 것: 이 기계 노트가 원격 쪽으로 바뀐 커밋(합치기 전 이 기계 노트 ≠ 원격, 뒤 = 원격). hc-local이 없으면 원격 값으로 시작
func mergeRemote(repo string) ([]string, error) {
	remote, local := notesList(repo, "hc-remote"), notesList(repo, "hc-local")
	var e bytes.Buffer
	if _, rc := gitx.Out(repo, nil, "rev-parse", "-q", "--verify", noteLocal); rc != 0 {
		if gitx.Run(repo, nil, &e, "update-ref", noteLocal, "refs/notes/hc-remote") != 0 {
			return nil, fmt.Errorf("hc-local 만들기 실패: %s", oneLine(e.String()))
		}
		return nil, nil
	}
	if gitx.Run(repo, nil, &e, "notes", localOpt, "merge", "-q", "-s", "theirs", "hc-remote") != 0 {
		return nil, fmt.Errorf("노트 합치기 실패: %s", oneLine(e.String()))
	}
	post := notesList(repo, "hc-local")
	var lost []string
	for c, b := range local {
		if rb, ok := remote[c]; ok && rb != b && post[c] == rb {
			lost = append(lost, c)
		}
	}
	sort.Strings(lost)
	return lost, nil
}

// notesList: 그 노트 참조의 커밋 → 노트 개체(git notes list). 참조가 없거나 못 읽으면 빈 표
func notesList(repo, ref string) map[string]string {
	m := map[string]string{}
	o, rc := gitx.Out(repo, nil, "notes", "--ref="+ref, "list")
	if rc != 0 {
		return m
	}
	for _, l := range strings.Split(o, "\n") {
		if n, c, ok := strings.Cut(l, " "); ok && gitx.ObjID(n) && gitx.ObjID(c) {
			m[c] = n
		}
	}
	return m
}

// commitProject: 커밋이 정확히 한 저장소에만 있으면 그 프로젝트, 둘 이상이거나 없으면 빈 값(norepo로 남는다). 받기 없이 이 기계에 있는
// 개체만 본다 — 짧은 sha가 모호하거나 꼴이 아니면 resolve가 빈 값이라 없음으로 친다
func commitProject(dirs []projDir, sha string) string {
	found := ""
	for _, d := range dirs {
		if resolve(d.dir, sha) == "" {
			continue
		}
		if found != "" {
			return ""
		}
		found = d.project
	}
	return found
}
