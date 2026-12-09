package hclane_test

// 읽기 레인 사본(ht-read-guard, docs/hc-lane/read.md): --read는 --repo의 HEAD 커밋으로 만든 버리는 사본에서 띄운다.
// 사본에서 고치고 커밋해도 원래 폴더·가지·참조는 그대로, push는 실패, 원래 폴더가 바뀌면 report 때 알림 한 번.
// 가짜 hc는 실행 명령을 돌리지 않으니, 사본 안의 일은 시험이 그 폴더에서 직접 git·hc-lane report로 흉내 낸다.

import (
	"os"
	"path/filepath"
	"strings"

	"herdr-tools/internal/jobtmp"
)

func init() { reg(97, "readcopy", readCopyLane) }

// readCwdIsCopy: 방금 띄운 --read 레인의 --cwd가 <작업 임시 뿌리>/<6글자>/rc이고 HC_LANE_READ_COPY와 같다
func readCwdIsCopy(k *K) bool {
	l := k.hclog("")
	for i, s := range l {
		if s == "--cwd" && i+1 < len(l) {
			c := l[i+1]
			return filepath.Dir(filepath.Dir(c)) == filepath.Join(k.T, ".hctmp.noindex") && filepath.Base(c) == "rc" && k.has("HC_LANE_READ_COPY="+c)
		}
	}
	return false
}

func readCopyLane(k *K) {
	// arg: hc run이 받은 opt 다음 값, pre로 시작하는 인자(없으면 "")
	arg := func(opt string) string {
		l := k.hclog("")
		for i, s := range l {
			if s == opt && i+1 < len(l) {
				return l[i+1]
			}
		}
		return ""
	}
	envOf := func(pre string) string {
		for _, s := range k.hclog("") {
			if v, ok := strings.CutPrefix(s, pre+"="); ok {
				return v
			}
		}
		return ""
	}
	evf := func() string {
		s := k.env["XDG_STATE_HOME"]
		if s == "" {
			s = filepath.Join(k.T, ".local", "state")
		}
		return read(filepath.Join(s, "hc-lane", "events.tsv"))
	}
	const told = "읽기 레인이 원래 폴더를 바꿈"

	k.mk("rc1")
	// 원래 폴더 = 레인 작업 트리(감사가 보는 자리). 레인 커밋 하나 — 메인 폴더 HEAD와 다르다
	wt := filepath.Join(k.D, "lane-wt")
	k.sh(k.R, `git worktree add -q -b ht-x "$1" && cd "$1" && printf 'z\n' >z && git add z && git commit -qm z`, wt)
	head := k.git(wt, "rev-parse", "HEAD")
	k.run("--read", "--name", "audit-r", "--repo", wt, "--", "claude", "-p", "감사")
	refs0 := k.git(k.R, "for-each-ref") // 띄울 때 fetch·앞당김 뒤
	cp, rc := arg("--cwd"), envOf("HC_LANE_READ_COPY")
	root := filepath.Join(k.T, ".hctmp.noindex")
	k.check("--read: 사본(<작업 임시 뿌리>/<6글자>/rc)에서 띄우고 HC_LANE_READ_COPY = 그 폴더", k.rc == 0 && cp == rc && cp != wt &&
		filepath.Dir(filepath.Dir(cp)) == root && filepath.Base(cp) == "rc")
	k.check("사본 HEAD = --repo 작업 트리의 HEAD 커밋(detach)", head != "" && k.git(cp, "rev-parse", "HEAD") == head &&
		!k.gitOK(cp, "symbolic-ref", "-q", "HEAD"))
	addr, nm, _, ok := jobtmp.Owner(filepath.Dir(cp))
	k.check("띄운 뒤 사본 위 폴더에 작업 표식(주소·이름) — hc-sweep이 거둔다", ok && addr == "t9zz" && nm == "audit-r")
	k.check("사본에서 git log·blame이 된다(원래 객체를 읽음)", k.git(cp, "log", "--format=%s", "-1") == "z" && k.gitOK(cp, "blame", "-s", "z") &&
		k.git(cp, "rev-parse", "origin/main") == k.git(k.R, "rev-parse", "origin/main"))
	k.check("지시문 절에 사본 안내", strings.Contains(k.out, "HC_LANE_READ_COPY"))

	// 사본 안에서 고치고 커밋 — 원래 폴더·가지·참조는 그대로
	k.sh(cp, `printf 'evil\n' >>z && printf 'n\n' >new && git add z new && git commit -qm evil`)
	k.check("사본에서 커밋해도 원래 작업 트리 HEAD·파일·가지·참조 그대로", k.git(wt, "rev-parse", "HEAD") == head &&
		read(filepath.Join(wt, "z")) == "z\n" && !exists(filepath.Join(wt, "new")) && k.git(k.R, "for-each-ref") == refs0 &&
		k.git(wt, "status", "--porcelain") == "")
	org := filepath.Join(k.D, "origin.git")
	o0 := k.git(org, "for-each-ref")
	k.check("사본의 git push origin은 실패", !k.gitOK(cp, "push", "-q", "origin", "HEAD:refs/heads/evil"))
	k.check("주소를 직접 준 git push도 실패(pre-push)", !k.gitOK(cp, "push", "-q", org, "HEAD:refs/heads/evil2"))
	k.check("원격 참조 그대로", k.git(org, "for-each-ref") == o0)
	k.check("사본에서 fetch는 된다", k.gitOK(cp, "fetch", "-q", "origin"))
	rep := filepath.Join(k.T, ".local", "share", "hc-fill", "reports", "audit-r.md")
	k.sh(cp, `mkdir -p "$(dirname "$1")" && printf '보고\n' >"$1"`, rep)
	k.check("사본 밖 보고서 경로에는 쓸 수 있다", read(rep) == "보고\n")

	// 원래 폴더 확인: report 때. 바뀌지 않았으면 알림 없음, 바뀌면 한 번
	lenv := []string{"HC_LANE_READ_COPY=" + cp, "HC_LANE=audit-r", "LANE_REPO=" + k.R}
	k.runIn(cp, lenv, "report", "중간", "-", "읽는 중")
	k.check("원래 폴더가 그대로면 알림 없음", k.rc == 0 && !strings.Contains(evf(), told))
	write(k.t, filepath.Join(wt, "z"), "z\nbypass\n") // 사본을 우회해 원래 폴더를 고침
	k.runIn(cp, lenv, "report", "판정", "-", "감사 완료")
	k.runIn(cp, lenv, "report", "판정", "-", "감사 완료")
	k.check("원래 폴더를 바꾸면 알림 한 번(중간·손으로)", strings.Count(evf(), told) == 1 && strings.Contains(evf(), "손으로"))

	// 감사 보고 올리기(판정)는 원래 저장소(LANE_REPO)에서 — 사본 push가 막혀도 된다
	// 판정 수가 든 판정은 보고서 끝 hc-findings 목록이 맞아야 받힌다(reportaudit.go) — 지적 0이면 빈 울타리
	k.sh(k.T, "mkdir -p \"$1\" && printf '감사\\n\\n```hc-findings\\n```\\n' >\"$1/audit-a1b2.md\"", filepath.Join(k.T, ".local", "share", "hc-fill", "reports"))
	k.runIn(cp, lenv, "report", "판정", head, "감사 완료 a1b2 높음 0·중간 0·낮음 0")
	k.check("판정의 감사 보고는 원래 저장소에서 원격 refs/hc-audit/에 올라간다", k.gitOK(org, "show-ref", "-q", "--verify", "refs/hc-audit/a1b2"))
	k.sh(k.T, `printf '감사2\n' >"$1/audit-b3c4.md"`, filepath.Join(k.T, ".local", "share", "hc-fill", "reports"))
	k.runIn(cp, lenv, "audit-report", "--publish", "b3c4")
	k.check("사본 안 audit-report --publish도 원래 저장소에서 올린다", k.rc == 0 && k.gitOK(org, "show-ref", "-q", "--verify", "refs/hc-audit/b3c4"))

	// 메인 폴더 앞당김(원격 커밋으로 HEAD 이동)은 레인이 바꾼 것이 아니다
	k.mk("rc2")
	k.run("--read", "--name", "audit-m", "--repo", k.R, "--", "claude")
	cp2 := envOf("HC_LANE_READ_COPY")
	k.seed("c", "c")
	k.sh(k.R, `git pull -q --ff-only`)
	k.runIn(cp2, []string{"HC_LANE_READ_COPY=" + cp2, "HC_LANE=audit-m", "LANE_REPO=" + k.R}, "report", "판정", "-", "끝")
	k.check("메인 폴더가 원격 커밋으로 앞당겨진 것은 알리지 않음", k.rc == 0 && cp2 != "" && strings.Count(evf(), told) == 1) // 앞 rc1 것 하나뿐

	// 하위 폴더: 커밋에 있으면 사본의 같은 하위 폴더, 커밋에 없으면(추적 안 됨) 사본 없이 그 폴더
	k.mk("rc3")
	k.seed("sub/f", "f")
	k.sh(k.R, `git pull -q --ff-only && mkdir -p .qa/x`)
	k.run("--read", "--name", "audit-s", "--repo", filepath.Join(k.R, "sub"), "--", "claude")
	k.check("추적되는 하위 폴더 → 사본의 같은 하위 폴더", k.rc == 0 && filepath.Base(arg("--cwd")) == "sub" &&
		filepath.Dir(arg("--cwd")) == envOf("HC_LANE_READ_COPY"))
	k.mk("rc4")
	k.sh(k.R, `mkdir -p .qa/x`)
	qa := filepath.Join(k.R, ".qa", "x")
	k.run("--read", "--name", "audit-q", "--repo", qa, "--", "claude")
	k.check("커밋에 없는 폴더 → 사본 없이 그 폴더(한 줄 알림)", k.rc == 0 && arg("--cwd") == qa && envOf("HC_LANE_READ_COPY") == "" &&
		strings.Contains(k.errf(), "읽기 사본 없이"))

	// 준비 훅: 사본에서 돈다(LANE_REPO = 메인 폴더)
	k.mk("rc5")
	k.seed(".claude/herdr-setup.sh", `printf '%s\n' "$LANE_REPO" >.setup-ran`)
	k.sh(k.R, `git pull -q --ff-only`)
	k.run("--read", "--name", "audit-h", "--repo", k.R, "--", "claude")
	cp5 := arg("--cwd")
	k.check("사본에서 준비 훅(.claude/herdr-setup.sh)이 돈다", k.rc == 0 && read(filepath.Join(cp5, ".setup-ran")) == k.R+"\n")
	// 준비 훅은 쓰기 레인과 같은 길(hook·zx): 터미널 밖 로컬·--on이면 로그인 zsh + ~/.zshrc — hc 코어 PATH에 없고 ~/.zshrc PATH에만 있는
	// 도구(bun 등)도 찾는다(ht-readcopy-setup-path — 리눅스 워커의 bun 쓰는 저장소 감사가 「"bun": executable file not found」로 못 뜸).
	// 가짜 zsh(bash로 같은 꼴 -lc <글> <이름> <인자…>)라 zsh 없는 기계에서도 같다
	k.mk("rc5z")
	lbin, zbin := filepath.Join(k.T, "lbin"), filepath.Join(k.T, "zbin")
	k.sh(k.T, `mkdir -p "$1" "$2" && printf '#!/bin/sh\necho bun-ok\n' >"$1/fakebun" && printf '%s\n' '#!/bin/bash' '[ "$1" = -lc ] || exit 97' 'shift; exec bash -c "$@"' >"$2/zsh" && chmod 755 "$1/fakebun" "$2/zsh" && printf 'export PATH="$HOME/lbin:$PATH"\n' >>"$HOME/.zshrc"`, lbin, zbin)
	k.seed(".claude/herdr-setup.sh", `fakebun >.bun-ran`)
	k.sh(k.R, `git pull -q --ff-only`)
	k.runIn(k.T, []string{"PATH=" + zbin + ":" + k.env["PATH"]}, "--read", "--name", "audit-z", "--repo", k.R, "--", "claude")
	k.check("사본 준비 훅도 ~/.zshrc PATH에만 있는 도구를 찾는다(쓰기 레인과 같은 hook 길)", k.rc == 0 && read(filepath.Join(arg("--cwd"), ".bun-ran")) == "bun-ok\n")
	k.runIn(k.T, []string{"PATH=" + zbin + ":" + k.env["PATH"]}, "--on", "box", "--read", "--name", "audit-zo", "--repo", k.R, "--", "claude")
	k.check("--on 기계에서도 사본 준비 훅이 ~/.zshrc PATH의 도구를 찾는다", k.rc == 0 && k.pair("--on", "box") &&
		read(filepath.Join(arg("--cwd"), ".bun-ran")) == "bun-ok\n")
	k.mk("rc6")
	k.seed(".claude/herdr-setup.sh", `exit 3`)
	k.sh(k.R, `git pull -q --ff-only`)
	k.run("--read", "--name", "audit-f", "--repo", k.R, "--", "claude")
	left, _ := os.ReadDir(root)
	k.check("준비 훅이 실패하면 띄우지 않고 사본을 지운다", k.rc == 1 && !k.has("audit-f") && strings.Contains(k.errf(), "준비 훅") &&
		len(left) == 6) // 앞 rc1·rc2·rc3·rc5·rc5z 둘 사본만

	// 쓰기 레인은 지금과 같다(사본 없음)
	k.mk("rc7")
	k.run("--name", "lane-w", "--repo", k.R, "--", "claude")
	k.check("쓰기 레인: 작업 트리에서, HC_LANE_READ_COPY 없음", k.rc == 0 && strings.HasSuffix(arg("--cwd"), ".wt/lane-w") && envOf("HC_LANE_READ_COPY") == "")
}
