package main

// readcopy.go: hc-lane --read 레인의 버리는 사본(docs/hc-lane/read.md — <뿌리>/<6글자>/rc, 객체는 원본 alternates로 읽기만, push 막힘)은
// 검토 커밋이 사본 origin/main보다 앞서 unlanded(cherry +)에 늘 걸린다. 사본에만 있는 것이 없음을 입증할 때만 착지 전 커밋으로 보지
// 않는다 — 닫으면 jobDrop이 그 작업 폴더째 지우니 하나라도 모르면 남긴다

import (
	"os"
	"path/filepath"
	"strings"

	"herdr-tools/internal/gitx"
	"herdr-tools/internal/jobtmp"
)

// readCopyHeld: t의 cwd가 작업 임시 뿌리 root 아래 <6글자>/rc(또는 그 아래) 사본이고, 그 터미널의 표식·사본 흔적이 맞고, 사본에만 있는 것
// (객체·변경·보관물·멈춘 git 작업)이 없고, HEAD가 원본에 있고, 다른 터미널이 안 쓰면 (true, ""). 사본 꼴이 아니면 (false, ""),
// 사본 꼴인데 입증 못 하면(모름 포함) (false, 까닭)
func readCopyHeld(t map[string]any, root string, r runner) (bool, string) {
	job, top := readCopyDirs(str(t, "cwd"), root)
	if top == "" {
		return false, ""
	}
	if _, err := os.Lstat(job); os.IsNotExist(err) { // 작업 폴더가 이미 없음 — 지킬 사본이 없다(지금 규칙 그대로)
		return false, ""
	}
	why := readCopyMarks(t, job, top)
	if why == "" {
		why = readCopyGit(top, r)
	}
	if why == "" {
		why = dirInUse(job, str(t, "address"), r)
	}
	return why == "", why
}

// readCopyDirs: 실제 경로로 cwd가 realpath(root)/<6글자>/rc 이거나 그 아래면 (<6글자> 폴더, rc 폴더), 아니면 빈 값(지우는 중 꼴 <6글자>.rm도)
func readCopyDirs(cwd, root string) (job, top string) {
	if root == "" || !filepath.IsAbs(root) || !filepath.IsAbs(cwd) {
		return "", ""
	}
	rr := realpath(root)
	rest, ok := strings.CutPrefix(realpath(cwd), rr+"/")
	p := strings.SplitN(rest, "/", 3)
	if !ok || len(p) < 2 || p[1] != "rc" {
		return "", ""
	}
	if form, dying := jobtmp.DirName(p[0]); !form || dying {
		return "", ""
	}
	job = filepath.Join(rr, p[0])
	return job, filepath.Join(job, "rc")
}

// readCopyMarks: 사본 흔적(.git 디렉터리·hc-read-orig 정규 파일)과 작업 표식(이 터미널 주소·이름, 이 실행 뒤 초) — 옛 폴더·주소 재사용 거름
func readCopyMarks(t map[string]any, job, top string) string {
	if st, err := os.Lstat(top + "/.git"); err != nil || !st.IsDir() {
		return "사본 .git이 디렉터리 아님 또는 모름"
	}
	if st, err := os.Lstat(top + "/.git/hc-read-orig"); err != nil || !st.Mode().IsRegular() {
		return "사본 생성 흔적(.git/hc-read-orig) 없음"
	}
	addr, name, at, ok := jobtmp.Owner(job)
	created, cok := num(t, "created_ms")
	switch {
	case !ok:
		return "작업 표식 없음·못 읽음"
	case addr != str(t, "address") || name != str(t, "name"):
		return "작업 표식 주인(" + addr + " " + name + ")이 이 터미널 아님"
	case !cok || created <= 0 || at < int64(created)/1000:
		return "작업 표식이 이 실행보다 앞섬 또는 생성 시각 모름"
	}
	return ""
}

// readCopyGit: push 막는 주소, alternates 한 줄(원본 objects), 고유 객체 0, 원본에 HEAD, 변경 0, 멈춘 git 작업·.qa 없음(keepScript)
func readCopyGit(top string, r runner) string {
	git := func(args ...string) (string, bool) {
		res := hcGit(r, top, 20, args...)
		return strings.TrimSpace(res.out), res.err == nil && res.rc == 0
	}
	if u, ok := git("config", "--get", "remote.origin.pushurl"); !ok || u != jobtmp.ReadNoPush {
		return "push 막는 주소가 아님 또는 모름"
	}
	b, err := os.ReadFile(top + "/.git/objects/info/alternates")
	var alt []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "" {
			alt = append(alt, l)
		}
	}
	if err != nil || len(alt) != 1 || !filepath.IsAbs(alt[0]) || filepath.Base(alt[0]) != "objects" {
		return "alternates가 원본 objects 한 줄이 아님 또는 모름"
	}
	if st, err := os.Stat(alt[0]); err != nil || !st.IsDir() {
		return "원본 저장소 없음(" + alt[0] + ")"
	}
	if out, ok := git("count-objects", "-v"); !ok || !zeroObjects(out) {
		return "사본에만 있는 객체 있음 또는 모름(count-objects)"
	}
	h, ok := git("rev-parse", "-q", "--verify", "HEAD^{commit}")
	if !ok || !gitx.ObjID(h) {
		return "사본 HEAD 모름"
	}
	if _, ok := git("--git-dir="+filepath.Dir(filepath.Clean(alt[0])), "cat-file", "-e", h+"^{commit}"); !ok {
		return "원본에 HEAD 커밋 없음 또는 모름"
	}
	if s, ok := git("status", "--porcelain", "--untracked-files=all"); !ok || s != "" {
		return "변경 있음 또는 모름"
	}
	res := hcExec(r, top, 60, "sh", "-c", keepScript)
	switch out := strings.TrimSpace(res.out); {
	case res.err != nil || res.rc != 0 || out == "" || strings.Contains(out, "\n"):
		return "멈춘 git 작업·보관물 확인 못 함"
	case out != "없음":
		return out
	}
	return ""
}

// zeroObjects: git count-objects -v 출력에 count·in-pack·packs·garbage가 모두 있고 모두 0인가
func zeroObjects(out string) bool {
	seen := 0
	for _, l := range strings.Split(out, "\n") {
		switch k, v, _ := strings.Cut(strings.TrimSpace(l), ": "); k {
		case "count", "in-pack", "packs", "garbage":
			if v != "0" {
				return false
			}
			seen++
		}
	}
	return seen == 4
}
