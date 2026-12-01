package hclane_test

// hc-lane clean: `git worktree remove`가 반쯤 지우고 등록만 없앤 폴더(2026-12-01 ht-clean-partial-rm).
// git의 remove_dir_recursively는 첫 실패(세션 훅이 그 폴더 .omc/에 쓰는 사이 rmdir ENOTEMPTY)에서 멈추고,
// worktree remove는 그래도 등록은 지운다 — 남은 것에 추적 파일이 섞인다. 이번 실행이 등록을 지운 폴더는
// git(또는 delOnly면 wtLeftovers)이 지우기 바로 전에 검사를 마친 폴더라 그대로 지우고, 지우기 경쟁은 몇 번 다시 한다.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func init() { reg(31, "clean-partial", cleanPartialSec) }

// partialGit: 시험 대역 git — `worktree remove`면 진짜 git을 돌린 뒤 반쯤 지운 꼴(추적 파일 a·.git 파일·.omc/)을 되살리고
// git처럼 실패로 끝낸다(등록은 지워진 채). 그 밖은 진짜 git 그대로.
const partialGit = `#!/bin/sh
case " $* " in *" worktree remove "*) ;; *) exec %[1]q "$@" ;; esac
for a; do last=$a; done
%[1]q "$@"
mkdir -p "$last/.omc/sessions" && echo s >"$last/.omc/sessions/x" && echo a >"$last/a" &&
  echo "gitdir: /nowhere/worktrees/x" >"$last/.git"
echo "error: failed to delete '$last': Directory not empty" >&2
exit 255
`

// raceRm: 시험 대역 rm — $HOME/rm-race 첫 줄의 폴더를 지울 때 둘째 줄 횟수만큼, 진짜 rm 뒤 그 안 .omc/late를 되살리고
// 실패로 끝낸다(세션 훅이 지우는 사이 쓴 꼴). 그 밖은 진짜 rm 그대로.
const raceRm = `#!/bin/sh
m=$HOME/rm-race
for a; do last=$a; done
if [ -f "$m" ] && [ "$last" = "$(sed -n 1p "$m")" ]; then
  n=$(sed -n 2p "$m")
  if [ "$n" -gt 0 ]; then
    %[1]q "$@"
    mkdir -p "$last/.omc" && echo late >"$last/.omc/late"
    printf '%%s\n%%s\n' "$last" $((n - 1)) >"$m"
    echo "rm: cannot remove '$last/.omc': Directory not empty" >&2
    exit 1
  fi
fi
exec %[1]q "$@"
`

// fakeBin: 대역 하나를 새 폴더에 두고 그 폴더를 준다 — fakePath로 PATH 앞에 붙여 clean 한 번에만 먹게
func (k *K) fakeBin(dir, name, tmpl string) string {
	real, err := exec.LookPath(name)
	if err != nil {
		k.t.Fatal(err)
	}
	d := filepath.Join(k.T, dir)
	mkdirs(k.t, d)
	if err := os.WriteFile(filepath.Join(d, name), []byte(fmt.Sprintf(tmpl, real)), 0o755); err != nil {
		k.t.Fatal(err)
	}
	return d
}

func (k *K) fakePath(ds ...string) string {
	return "PATH=" + strings.Join(ds, ":") + ":" + k.env["PATH"]
}

func cleanPartialSec(k *K) {
	k.mk("tp")
	k.seed(".gitignore", ".omc/")
	w := func(n string) string { return k.R + ".wt/" + n }
	fg, fr := k.fakeBin("fake-git", "git", partialGit), k.fakeBin("fake-rm", "rm", raceRm)
	gitP, rmP, bothP := k.fakePath(fg), k.fakePath(fr), k.fakePath(fg, fr)
	clean := func(env, br string) { k.runE([]string{env}, "clean", "--repo", k.R, "--branch", br) }

	// 재현: worktree remove가 반쯤에서 멈추고 등록만 지움 — 남은 추적 파일은 git이 지우기 전에 검사를 마친 것
	k.land("p-half")
	clean(gitP, "p-half")
	k.check("clean: remove가 반쯤 지우고 등록만 없앤 폴더(추적 파일 남음) → 마저 지움, 종료 0", k.rc == 0 && k.gone("p-half") && k.last(`"clean":"done"`))

	// 등록이 처음부터 없던 폴더는 아무도 검사하지 않았다 — 추적 파일이 있으면 지금처럼 멈춘다
	k.land("p-unreg")
	k.sh(k.R, `git worktree remove --force "$1"`, w("p-unreg"))
	write(k.t, w("p-unreg")+"/a", "a\n")
	write(k.t, w("p-unreg")+"/.omc/s", "s\n")
	k.s13clean("p-unreg")
	k.check("clean: 등록 없던 폴더에 추적 파일 → 멈추고 그대로", k.rc == 1 && strings.Contains(k.errf(), "무시되지 않는 것") &&
		strings.Contains(k.errf(), "    a") && s13f(w("p-unreg")+"/a") && k.s13ref("p-unreg"))

	// 짧은 지우기 경쟁(세션 훅이 .omc/에 또 씀): 다시 지워 끝낸다
	k.land("p-race")
	k.sh(k.R, `git worktree remove --force "$1"`, w("p-race"))
	write(k.t, w("p-race")+"/.omc/s", "s\n")
	write(k.t, filepath.Join(k.T, "rm-race"), w("p-race")+"\n2\n")
	clean(rmP, "p-race")
	k.check("clean: 지우기가 경쟁으로 두 번 져도 다시 지워 끝냄, 종료 0", k.rc == 0 && k.gone("p-race"))

	// 끝까지 지면 남은 것 목록과 함께 멈추고, 무시된 것뿐이면 다음 clean이 등록 없는 폴더 검사로 푼다고 알린다
	k.land("p-stuck")
	write(k.t, filepath.Join(k.T, "rm-race"), w("p-stuck")+"\n99\n")
	clean(bothP, "p-stuck")
	k.check("clean: 지우기가 끝까지 지면 멈춤(종료 1)·남은 것 목록·다음 clean 안내", k.rc == 1 && k.last(`"clean":"stopped"`) &&
		strings.Contains(k.errf(), ".omc/late") && strings.Contains(k.errf(), "무시된 것뿐") && !k.regd("p-stuck") && k.s13ref("p-stuck"))
	k.s13clean("p-stuck")
	k.check("clean: 그 뒤 다시 돌리면 등록 없는 폴더로 검사해 지움, 종료 0", k.rc == 0 && k.gone("p-stuck"))
}
