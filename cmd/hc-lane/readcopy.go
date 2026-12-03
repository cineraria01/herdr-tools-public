package main

// readcopy.go: --read 레인은 버리는 사본에서 띄운다(ht-read-guard, docs/hc-lane/read.md — 업계 「최소 권한 + 버리는 사본」).
// 사본은 --repo 폴더의 HEAD 커밋을 detach로 꺼낸 로컬 저장소다(객체는 원래 저장소를 alternates로 읽기만 — git log·blame 됨, 새 객체는
// 사본 안에만). 자리는 작업 임시 뿌리 아래 <6글자>/rc이고, hc run 뒤 그 <6글자>에 jobtmp 표식을 써서 hc-sweep이 터미널이 끝나면
// 거둔다(docs/hc-sweep/job-tmp.md 「끝나면 지운다」 — 새 정리 길 없음). 사본의 push는 막고(pushurl·pre-push), 레인이 hc-lane report를
// 부를 때 원래 폴더가 띄울 때와 다르면 지휘에 한 번 알린다(사본을 우회한 경우의 그물).

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"herdr-tools/internal/jobtmp"
	"herdr-tools/internal/proc"
)

const (
	readCopyEnv  = "HC_LANE_READ_COPY"                   // 레인 환경: 사본 저장소 맨 위
	readOrigFile = "hc-read-orig"                        // 사본 .git 안: 첫 줄 원래 폴더, 나머지 origSig 출력(띄울 때)
	readToldFile = "hc-read-orig.told"                   // 알림을 한 번 보냈다
	readNoPush   = "/dev/null/hc-lane-read-copy-no-push" // 사본 origin pushurl — 닿지 않는 자리
)

// origSig: 원래 폴더(cwd)의 가지·HEAD·추적 파일 상태(sh). HEAD가 원격 추적 참조에 든 커밋이면 「remote」 — 메인 폴더 앞당김(ffmain)은
// 레인이 바꾼 것이 아니다(레인이 만든 커밋은 원격에 없다). --no-optional-locks: 원래 폴더 색인을 고쳐 쓰지 않는다
const origSig = `b=$(git symbolic-ref -q HEAD || echo -); h=$(git rev-parse -q --verify HEAD || echo -);
if [ "$h" != - ] && [ -n "$(git for-each-ref --count=1 --contains "$h" refs/remotes 2>/dev/null)" ]; then h=remote; fi;
printf '%s %s\n' "$b" "$h"; git --no-optional-locks status --porcelain=v1 --untracked-files=no`

// readCopySh: sh -c <이것> hc-lane <원래 폴더> <뿌리> <origSig>. 준비 훅은 여기서 돌리지 않는다 — readCopySetup이 쓰기 레인과 같은 hook으로. 출력 「copy」·사본 맨 위·하위 폴더 꼬리(없으면 빈 줄),
// 또는 「skip <까닭>」(커밋에 없는 폴더 — 지킬 커밋 내용이 없다). 실패면 만든 것을 지우고 종료 1(까닭은 표준 오류)
const readCopySh = `o=$1 r=$2 sig=$3;
case $r in "~") r=$HOME ;; "~/"*) r=$HOME/${r#"~/"} ;; esac;
cd "$o" || exit 1;
s=$(git rev-parse -q --verify 'HEAD^{commit}') || { echo "skip 커밋이 없다(HEAD 없음)"; exit 0; };
p=$(git rev-parse --show-prefix) || exit 1;
git cat-file -e "$s:$p" 2>/dev/null || { echo "skip 이 폴더가 커밋 $s 에 없다(추적 안 되는 폴더)"; exit 0; };
g=$(git rev-parse --path-format=absolute --git-common-dir) || exit 1;
if [ "$r" = off ]; then d=$(mktemp -d "${TMPDIR:-/tmp}/hc-read.XXXXXX") || exit 1;
else { [ -d "$r" ] || { mkdir -p "$r" && chmod 700 "$r"; }; } && d=$(mktemp -d "$r/XXXXXX") || exit 1; fi;
c=$d/rc;
f() { echo "읽기 사본: $1" >&2; rm -rf "${d:?}"; exit 1; };
git init -q "$c" || f "git init 실패";
printf '%s\n' "$g/objects" >"$c/.git/objects/info/alternates" || f "alternates 실패";
git for-each-ref --format='%(if)%(symref)%(then)%(else)update %(refname) %(objectname)%(end)' refs/heads refs/remotes refs/tags | sed '/^$/d' | git -C "$c" update-ref --stdin || f "참조 복사 실패";
git for-each-ref --format='%(if)%(symref)%(then)%(refname) %(symref)%(end)' refs/remotes | sed '/^$/d' | while read -r x y; do git -C "$c" symbolic-ref "$x" "$y" || exit 1; done || f "원격 HEAD 복사 실패";
if u=$(git config --get remote.origin.url); then git -C "$c" remote add origin "$u" && git -C "$c" config remote.origin.pushurl "$NOPUSH" || f "origin 설정 실패"; fi;
mkdir "$c/.git/hc-hooks" && printf '%s\n' '#!/bin/sh' 'echo "hc-lane: 읽기 레인 사본 — push 막힘(원래 폴더·원격은 바꾸지 않는다)" >&2' 'exit 1' >"$c/.git/hc-hooks/pre-push" && chmod 755 "$c/.git/hc-hooks/pre-push" && git -C "$c" config core.hooksPath "$c/.git/hc-hooks" || f "push 막기 실패";
git -C "$c" -c advice.detachedHead=false checkout -q --detach "$s" || f "체크아웃 실패($s)";
{ printf '%s\n' "$o" && sh -c "$sig"; } >"$c/.git/hc-read-orig" || f "원래 폴더 상태를 못 적음";
printf 'copy\n%s\n%s\n' "$c" "$p"`

var readCopyDir string // 만든 사본 맨 위(<뿌리>/<6글자>/rc), 없으면 빈 값

// readCopyPlan: readCopySh 출력 → 사본 맨 위·cwd. skip이면 까닭. 꼴이 틀리면 ok false
func readCopyPlan(out string) (top, dir, skip string, ok bool) {
	if s, found := strings.CutPrefix(out, "skip "); found {
		return "", "", s, true
	}
	l := strings.Split(out, "\n")
	if len(l) < 2 || l[0] != "copy" || !filepath.IsAbs(l[1]) || filepath.Base(l[1]) != "rc" {
		return "", "", "", false
	}
	top = l[1]
	dir = top
	if len(l) > 2 && l[2] != "" {
		dir = filepath.Join(top, l[2])
	}
	return top, dir, "", true
}

// readCopy: --read 레인의 cwd를 rdir의 HEAD로 만든 사본으로(전역 cwd·readCopyDir). 저장소가 아닌 폴더·Windows·커밋에 없는 폴더는 그대로
func readCopy(rdir string) {
	if !read || norepo || jobtmp.Windows(rdir) {
		return
	}
	root := cfg(jobtmp.Key, jobtmp.Default)
	if dry {
		fmt.Printf("[dry-run] 읽기 사본: %s%s 의 HEAD 커밋을 %s/XXXXXX/rc 에 detach로(객체는 alternates, push 막음, .claude/herdr-setup.sh 있으면 돌림) — 그 폴더에서 띄움\n", onc(), q(rdir), root)
		return
	}
	out, e, r := xoutHcE("env", "NOPUSH="+readNoPush, "sh", "-c", readCopySh, "hc-lane", rdir, root, origSig)
	if r != 0 {
		if e != "" {
			os.Stderr.WriteString(e + "\n")
		}
		die("읽기 레인 사본을 만들지 못했다(%s%s, 종료 %d) — 띄우지 않았다", onc(), rdir, r)
	}
	top, dir, skip, ok := readCopyPlan(out)
	switch {
	case !ok:
		die("읽기 레인 사본 출력을 읽지 못했다(%s) — 띄우지 않았다: %s", rdir, out)
	case skip != "":
		errf("hc-lane: 읽기 사본 없이 그 폴더에서 띄움 — %s\n", skip)
	default:
		readCopySetup(top)
		readCopyDir, cwd = top, dir
	}
}

// readCopySetup: 사본에 .claude/herdr-setup.sh가 있으면 쓰기 레인과 같은 hook("setup")으로 돌린다 — 터미널 밖 로컬·--on이면 로그인 zsh와
// ~/.zshrc(zx, hc 코어 PATH에는 bun 등이 없다). 작업 폴더(wt)만 사본으로, LANE_BRANCH는 빈 값(읽기 레인은 가지가 없다). 실패하면
// 기록 끝을 보이고 사본(<뿌리>/<6글자>)을 지우고 띄우지 않는다(쓰기 레인 makeWorktree와 같은 실패 처리)
func readCopySetup(top string) {
	if !xtest("-f", top+"/.claude/herdr-setup.sh") {
		return
	}
	wt = top
	r, log := hook("setup")
	wt = ""
	if r == 0 {
		return
	}
	tailLog(log)
	if xrun(nil, os.Stderr, "rm", "-rf", "--", filepath.Dir(top)) != 0 {
		errf("hc-lane: 경고 — 실패한 읽기 사본을 못 지웠다(%s%s) — hc-sweep 고아 길이 거둔다\n", onc(), filepath.Dir(top))
	}
	die("읽기 사본 준비 훅 .claude/herdr-setup.sh 실패(%s%s, 종료 %d) — 띄우지 않았다", onc(), top, r)
}

// readCopyEnvs: 레인 환경에 더할 것
func readCopyEnvs() []string {
	if readCopyDir == "" {
		return nil
	}
	return []string{readCopyEnv + "=" + readCopyDir}
}

// readCopyOwn: 띄운 뒤 사본 위 <6글자>에 jobtmp 표식(주소·이름·초) — hc-sweep이 그 터미널이 끝나면 거둔다. 못 쓰면 표식 없는 작업 폴더로
// 남아 hc-sweep 고아 길(sweep.tmp_hours)이 거둔다 — 알림만
func readCopyOwn() {
	if readCopyDir == "" || addr == "" {
		return
	}
	d := filepath.Dir(readCopyDir)
	if xrun(nil, os.Stderr, "sh", "-c", `{ printf '%s\n%s\n' "$2" "$3" && date +%s; } >"$1/`+jobtmp.Marker+`"`, "hc-lane", d, lastSeg(addr), name) != 0 {
		errf("hc-lane: 경고 — 읽기 사본에 작업 표식을 못 썼다(%s%s) — hc-sweep 고아 길이 늦게 거둔다\n", onc(), d)
	}
}

// readOrigCheck: 읽기 사본 레인 안에서(hc-lane report 때) 원래 폴더가 띄울 때와 다르면 지휘에 한 번 알린다(중간 사건, 「손으로」 — 바로 감)
func readOrigCheck() {
	c := os.Getenv(readCopyEnv)
	if c == "" {
		return
	}
	g := filepath.Join(c, ".git")
	told := filepath.Join(g, readToldFile)
	if _, err := os.Lstat(told); err == nil {
		return
	}
	b, err := os.ReadFile(filepath.Join(g, readOrigFile))
	if err != nil {
		errf("hc-lane report: 경고 — 읽기 사본의 원래 폴더 기록을 못 읽음: %v\n", err)
		return
	}
	orig, was, _ := strings.Cut(string(b), "\n")
	cmd := exec.Command("sh", "-c", origSig)
	cmd.Dir = orig
	nb, err := proc.Output(cmd)
	if err != nil {
		errf("hc-lane report: 경고 — 원래 폴더 %s 상태를 못 읽음: %v\n", orig, err)
		return
	}
	now := string(nb)
	if now == was {
		return
	}
	// 먼저 표시(O_EXCL) — 아래 report 자식도 이 길을 지나니 한 번만 보낸다
	f, err := os.OpenFile(told, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if !errors.Is(err, os.ErrExist) {
			errf("hc-lane report: 경고 — 알림 표시를 못 씀: %v\n", err)
		}
		return
	}
	f.Close()
	h0, _, _ := strings.Cut(was, "\n")
	h1, _, _ := strings.Cut(now, "\n")
	msg := fmt.Sprintf("읽기 레인이 원래 폴더를 바꿈 — 손으로 확인: %s (띄울 때 %s, 추적 변경 %d줄 → 지금 %s, %d줄)",
		orig, h0, strings.Count(was, "\n")-1, h1, strings.Count(now, "\n")-1)
	if reportCmd(os.Stdout, os.Stderr, "중간", "-", msg) != 0 {
		errf("hc-lane report: 경고 — 원래 폴더 바뀜 알림을 못 적음: %s\n", msg)
	}
}

// readPushRepo: 도구가 원격에 올릴 때 쓸 저장소 — 읽기 사본 안이면 원래 메인 폴더(LANE_REPO, 사본은 push가 막혔다), 아니면 지금 폴더
func readPushRepo() string {
	if os.Getenv(readCopyEnv) != "" {
		return os.Getenv("LANE_REPO")
	}
	return ""
}
